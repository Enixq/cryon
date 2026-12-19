package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const presenceTTL = 25 * time.Second

type connectTrack struct {
	Service  string   `json:"service"`
	TrackID  string   `json:"trackId"`
	Title    string   `json:"title"`
	CoverURL string   `json:"coverUrl,omitempty"`
	Artists  []string `json:"artists"`
	Duration float64  `json:"duration"`
}
type connectSnapshot struct {
	Queue    []connectTrack `json:"queue"`
	Index    int            `json:"index"`
	Position float64        `json:"position"`
	Playing  bool           `json:"playing"`
	Volume   float64        `json:"volume"`
	Shuffle  bool           `json:"shuffle"`
	Repeat   string         `json:"repeat"`
}
type connectArguments struct {
	Value    float64          `json:"value"`
	Snapshot *connectSnapshot `json:"snapshot,omitempty"`
}
type connectCommandRequest struct {
	ID            uuid.UUID        `json:"id"`
	Target        uuid.UUID        `json:"targetDeviceId"`
	Kind          string           `json:"kind"`
	Arguments     connectArguments `json:"arguments"`
	OwnerRevision int64            `json:"ownerRevision"`
}
type connectCommand struct {
	ID            uuid.UUID        `json:"id"`
	Sender        uuid.UUID        `json:"senderDeviceId"`
	Target        uuid.UUID        `json:"targetDeviceId"`
	Kind          string           `json:"kind"`
	Arguments     connectArguments `json:"arguments"`
	Status        string           `json:"status"`
	Result        string           `json:"result"`
	OwnerRevision int64            `json:"ownerRevision"`
	Created       time.Time        `json:"createdAt"`
	Expires       time.Time        `json:"expiresAt"`
}

var connectCapabilities = map[string]bool{"play": true, "pause": true, "toggle": true, "next": true, "previous": true, "seek": true, "volume": true, "state": true, "handoff": true, "shuffle": true, "repeat": true}

func validCoverURL(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 2048 {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, domain := range []string{"ytimg.com", "youtube.com", "yandex.net", "scdn.co", "sndcdn.com", "userapi.com", "vkuserphoto.ru", "mzstatic.com"} {
		if h == domain || strings.HasSuffix(h, "."+domain) {
			return true
		}
	}
	return false
}

func validConnectSnapshot(s connectSnapshot) bool {
	if len(s.Queue) > 200 || s.Index < 0 || (len(s.Queue) > 0 && s.Index >= len(s.Queue)) || math.IsNaN(s.Position) || math.IsInf(s.Position, 0) || s.Position < 0 || s.Position > 86400 || s.Volume < 0 || s.Volume > 100 || (s.Repeat != "off" && s.Repeat != "all" && s.Repeat != "one") {
		return false
	}
	for _, t := range s.Queue {
		if !validCoverURL(t.CoverURL) || !map[string]bool{"youtube": true, "yandex": true, "vk": true, "soundcloud": true, "spotify": true}[t.Service] || len(t.TrackID) == 0 || len(t.TrackID) > 2048 || len(t.Title) > 512 || len(t.Artists) > 20 || t.Duration < 0 || t.Duration > 86400 {
			return false
		}
		for _, a := range t.Artists {
			if len(a) > 256 {
				return false
			}
		}
	}
	return true
}

func (s *server) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RemoteEnabled bool            `json:"remoteEnabled"`
		Capabilities  []string        `json:"capabilities"`
		Snapshot      connectSnapshot `json:"snapshot"`
		Name          string          `json:"name"`
		Version       string          `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validConnectSnapshot(in.Snapshot) || len(in.Capabilities) > len(connectCapabilities) || len(in.Name) > 100 || len(in.Version) > 32 {
		write(w, 422, nil)
		return
	}
	for _, c := range in.Capabilities {
		if !connectCapabilities[c] {
			write(w, 422, nil)
			return
		}
	}
	uid, did := r.Context().Value(userKey{}).(uuid.UUID), r.Context().Value(deviceKey{}).(uuid.UUID)
	data, _ := json.Marshal(in.Snapshot)
	caps, _ := json.Marshal(in.Capabilities)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO player_presence(device_id,user_id,remote_enabled,capabilities,snapshot) VALUES($1,$2,$3,$4,$5) ON CONFLICT(device_id) DO UPDATE SET remote_enabled=excluded.remote_enabled,capabilities=excluded.capabilities,snapshot=excluded.snapshot,seen_at=now()`, did, uid, in.RemoteEnabled, caps, data)
	if err != nil {
		write(w, 503, nil)
		return
	}
	_, err = tx.Exec(r.Context(), `UPDATE devices SET last_seen_at=now(),name=CASE WHEN $3='' OR name_custom THEN name ELSE $3 END,app_version=$4 WHERE id=$1 AND user_id=$2`, did, uid, in.Name, in.Version)
	if err == nil && in.Snapshot.Playing {
		_, err = tx.Exec(r.Context(), `INSERT INTO playback_owners(user_id,device_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, uid, did)
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		write(w, 503, nil)
		return
	}
	var owner *uuid.UUID
	var revision int64
	_ = s.db.QueryRow(r.Context(), `SELECT device_id,revision FROM playback_owners WHERE user_id=$1`, uid).Scan(&owner, &revision)
	write(w, 200, map[string]any{"deviceId": did, "ownerDeviceId": owner, "ownerRevision": revision, "onlineTimeoutSeconds": 25})
}

func (s *server) players(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	rows, err := s.db.Query(r.Context(), `SELECT d.id,d.name,d.platform,d.app_version,d.status,p.remote_enabled,p.capabilities,p.snapshot,p.seen_at FROM devices d JOIN player_presence p ON p.device_id=d.id WHERE d.user_id=$1 AND d.status='active' ORDER BY p.seen_at DESC LIMIT 100`, uid)
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var name, platform, version, status string
		var remote bool
		var caps, snapshot []byte
		var seen time.Time
		if rows.Scan(&id, &name, &platform, &version, &status, &remote, &caps, &snapshot, &seen) != nil {
			write(w, 503, nil)
			return
		}
		online := status == "active" && time.Since(seen) < presenceTTL
		item := map[string]any{"id": id, "name": name, "platform": platform, "version": version, "online": online, "remoteEnabled": remote && status == "active", "lastSeenAt": seen, "capabilities": json.RawMessage(caps)}
		// Offline snapshots are historical, never presented as current playback.
		if online {
			item["snapshot"] = json.RawMessage(snapshot)
		}
		out = append(out, item)
	}
	if rows.Err() != nil {
		write(w, 503, nil)
		return
	}
	write(w, 200, out)
}

func (s *server) createPlayerCommand(w http.ResponseWriter, r *http.Request) {
	var in connectCommandRequest
	if !decode(w, r, &in) {
		return
	}
	if in.ID == uuid.Nil || in.Target == uuid.Nil || !connectCapabilities[in.Kind] || math.IsNaN(in.Arguments.Value) || math.IsInf(in.Arguments.Value, 0) || ((in.Kind == "shuffle" || in.Kind == "repeat") && (in.Arguments.Value != math.Trunc(in.Arguments.Value) || in.Arguments.Value < 0 || in.Arguments.Value > map[string]float64{"shuffle": 1, "repeat": 2}[in.Kind])) || (in.Kind == "seek" && (in.Arguments.Value < 0 || in.Arguments.Value > 86400)) || (in.Kind == "volume" && (in.Arguments.Value < 0 || in.Arguments.Value > 100)) || (in.Kind == "handoff" && (in.Arguments.Snapshot == nil || len(in.Arguments.Snapshot.Queue) == 0 || !validConnectSnapshot(*in.Arguments.Snapshot))) || (in.Kind != "handoff" && in.Arguments.Snapshot != nil) {
		write(w, 422, nil)
		return
	}
	uid, did := r.Context().Value(userKey{}).(uuid.UUID), r.Context().Value(deviceKey{}).(uuid.UUID)
	if in.Target == did && in.Kind != "handoff" {
		write(w, 422, map[string]string{"error": "select another player"})
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `SELECT id FROM users WHERE id=$1 FOR UPDATE`, uid); err != nil {
		write(w, 503, nil)
		return
	}
	args, _ := json.Marshal(in.Arguments)
	var exists bool
	_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM player_commands WHERE id=$1)`, in.ID).Scan(&exists)
	if exists {
		var matches bool
		err = tx.QueryRow(r.Context(), `SELECT user_id=$2 AND sender_device_id=$3 AND target_device_id=$4 AND kind=$5 AND arguments=$6::jsonb AND owner_revision=$7 FROM player_commands WHERE id=$1`, in.ID, uid, did, in.Target, in.Kind, args, in.OwnerRevision).Scan(&matches)
		if err != nil || !matches {
			write(w, 409, map[string]string{"error": "command id conflict"})
			return
		}
		write(w, 200, map[string]any{"id": in.ID})
		return
	}
	var status string
	var seen *time.Time
	var remote *bool
	var caps []byte
	err = tx.QueryRow(r.Context(), `SELECT d.status,p.seen_at,p.remote_enabled,p.capabilities FROM devices d LEFT JOIN player_presence p ON p.device_id=d.id WHERE d.id=$1 AND d.user_id=$2`, in.Target, uid).Scan(&status, &seen, &remote, &caps)
	if err != nil {
		write(w, 404, nil)
		return
	}
	commandStatus := "pending"
	if status != "active" {
		commandStatus = "device_revoked"
	} else if seen == nil || time.Since(*seen) >= presenceTTL {
		commandStatus = "target_offline"
	} else if remote == nil || !*remote {
		write(w, 403, map[string]string{"error": "remote control disabled"})
		return
	}
	var capabilities []string
	_ = json.Unmarshal(caps, &capabilities)
	supports := false
	for _, c := range capabilities {
		supports = supports || c == in.Kind
	}
	if commandStatus == "pending" && !supports {
		write(w, 422, map[string]string{"error": "unsupported command"})
		return
	}
	var pending int
	_ = tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM player_commands WHERE user_id=$1 AND target_device_id=$2 AND status IN ('pending','delivered','executing') AND expires_at>now()`, uid, in.Target).Scan(&pending)
	if pending >= 32 {
		write(w, 429, nil)
		return
	}
	if in.Kind == "handoff" && commandStatus == "pending" {
		_, err = tx.Exec(r.Context(), `INSERT INTO playback_owners(user_id,device_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, uid, did)
		if err != nil {
			write(w, 503, nil)
			return
		}
		var revision int64
		var busy bool
		_ = tx.QueryRow(r.Context(), `SELECT revision FROM playback_owners WHERE user_id=$1`, uid).Scan(&revision)
		_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM player_commands WHERE user_id=$1 AND kind='handoff' AND status IN ('pending','delivered','executing') AND expires_at>now())`, uid).Scan(&busy)
		if revision != in.OwnerRevision || busy {
			write(w, 409, map[string]string{"error": "playback ownership changed"})
			return
		}
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO player_commands(id,user_id,sender_device_id,target_device_id,kind,arguments,status,owner_revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, in.ID, uid, did, in.Target, in.Kind, args, commandStatus, in.OwnerRevision)
	if err != nil || tx.Commit(r.Context()) != nil {
		write(w, 503, nil)
		return
	}
	write(w, 200, map[string]any{"id": in.ID})
}

func (s *server) pollPlayerCommands(w http.ResponseWriter, r *http.Request) {
	uid, did := r.Context().Value(userKey{}).(uuid.UUID), r.Context().Value(deviceKey{}).(uuid.UUID)
	_, _ = s.db.Exec(r.Context(), `UPDATE player_commands SET status='expired',updated_at=now() WHERE user_id=$1 AND target_device_id=$2 AND expires_at<=now() AND status IN ('pending','delivered','executing')`, uid, did)
	// Fence a delayed source pause (and queued old controls) after a newer
	// ownership transfer. It must never stop a subsequent playback owner.
	_, _ = s.db.Exec(r.Context(), `UPDATE player_commands c SET status='failed',result='stale',updated_at=now() WHERE c.user_id=$1 AND c.target_device_id=$2 AND c.status IN ('pending','delivered') AND c.owner_revision < (SELECT revision FROM playback_owners WHERE user_id=$1)`, uid, did)
	rows, err := s.db.Query(r.Context(), `UPDATE player_commands SET status='delivered',updated_at=now() WHERE user_id=$1 AND target_device_id=$2 AND status IN ('pending','delivered','executing') AND expires_at>now() AND EXISTS(SELECT 1 FROM player_presence WHERE device_id=$2 AND remote_enabled=true) RETURNING id,sender_device_id,target_device_id,kind,arguments,status,result,owner_revision,created_at,expires_at`, uid, did)
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer rows.Close()
	out := []connectCommand{}
	for rows.Next() {
		var c connectCommand
		var raw []byte
		if rows.Scan(&c.ID, &c.Sender, &c.Target, &c.Kind, &raw, &c.Status, &c.Result, &c.OwnerRevision, &c.Created, &c.Expires) != nil {
			write(w, 503, nil)
			return
		}
		_ = json.Unmarshal(raw, &c.Arguments)
		out = append(out, c)
	}
	if rows.Err() != nil {
		write(w, 503, nil)
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	write(w, 200, out)
}

func (s *server) playerCommandStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		write(w, 400, nil)
		return
	}
	uid, did := r.Context().Value(userKey{}).(uuid.UUID), r.Context().Value(deviceKey{}).(uuid.UUID)
	var status, result string
	err = s.db.QueryRow(r.Context(), `SELECT CASE WHEN d.status<>'active' THEN 'device_revoked' WHEN c.expires_at<=now() AND c.status IN ('pending','delivered','executing') THEN 'expired' ELSE c.status END,c.result FROM player_commands c JOIN devices d ON d.id=c.target_device_id WHERE c.id=$1 AND c.user_id=$2 AND (c.sender_device_id=$3 OR c.target_device_id=$3)`, id, uid, did).Scan(&status, &result)
	if err != nil {
		write(w, 404, nil)
		return
	}
	write(w, 200, map[string]string{"id": id.String(), "status": status, "result": result})
}

func (s *server) ackPlayerCommand(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		write(w, 400, nil)
		return
	}
	var in struct {
		Status string `json:"status"`
		Result string `json:"result"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !map[string]bool{"executing": true, "completed": true, "failed": true}[in.Status] || !map[string]bool{"": true, "ok": true, "service_unavailable": true, "interrupted": true, "execution_failed": true, "stale": true, "timeout": true}[in.Result] {
		write(w, 422, nil)
		return
	}
	uid, did := r.Context().Value(userKey{}).(uuid.UUID), r.Context().Value(deviceKey{}).(uuid.UUID)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `SELECT id FROM users WHERE id=$1 FOR UPDATE`, uid)
	if err != nil {
		write(w, 503, nil)
		return
	}
	var kind, status string
	var rev int64
	var expires time.Time
	err = tx.QueryRow(r.Context(), `SELECT kind,status,owner_revision,expires_at FROM player_commands WHERE id=$1 AND user_id=$2 AND target_device_id=$3 FOR UPDATE`, id, uid, did).Scan(&kind, &status, &rev, &expires)
	if err != nil {
		write(w, 404, nil)
		return
	}
	if status == "completed" || status == "failed" {
		write(w, 200, map[string]string{"status": status})
		return
	}
	if time.Now().After(expires) {
		write(w, 409, map[string]string{"error": "command expired"})
		return
	}
	if kind == "handoff" && in.Status == "completed" {
		var source *uuid.UUID
		var current int64
		err = tx.QueryRow(r.Context(), `SELECT device_id,revision FROM playback_owners WHERE user_id=$1 FOR UPDATE`, uid).Scan(&source, &current)
		if err != nil || current != rev {
			write(w, 409, map[string]string{"error": "stale handoff"})
			return
		}
		_, err = tx.Exec(r.Context(), `UPDATE playback_owners SET device_id=$2,revision=revision+1 WHERE user_id=$1`, uid, did)
		if err == nil && source != nil && *source != did {
			_, err = tx.Exec(r.Context(), `INSERT INTO player_commands(id,user_id,sender_device_id,target_device_id,kind,arguments,owner_revision) VALUES($1,$2,$3,$4,'pause','{}',$5)`, uuid.New(), uid, did, *source, current+1)
		}
		if err != nil {
			write(w, 503, nil)
			return
		}
	}
	_, err = tx.Exec(r.Context(), `UPDATE player_commands SET status=$2,result=$3,updated_at=now() WHERE id=$1`, id, in.Status, in.Result)
	if err != nil || tx.Commit(r.Context()) != nil {
		write(w, 503, nil)
		return
	}
	write(w, 200, map[string]string{"status": in.Status})
}
