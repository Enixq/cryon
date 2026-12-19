package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

var preferenceKeys = map[string]bool{"playback.crossfade": true, "playback.normalizeVolume": true, "playback.selectionPreferences": true, "recommendations.adventure": true, "intelligence.ranking.weights": true, "intelligence.behavior.weights": true}

// Protocol 1 clients keep seeing favorites only. Opt-in history is filtered at
// the server, so disabled clients never download its contents in the first place.
func syncSelection(r *http.Request) (bool, bool) {
	return r.URL.Query().Get("protocol") == "2", r.URL.Query().Get("history") == "true"
}

func validSyncEvent(e event) bool {
	if e.EventID == uuid.Nil || e.Service == "" || e.TrackID == "" || len(e.Service) > 64 || len(e.TrackID) > 2048 || len(e.Payload) > 32768 {
		return false
	}
	if e.EntityType == "favorite" {
		return e.Operation == "add" || e.Operation == "remove" || e.Operation == "import"
	}
	if e.Operation != "upsert" && e.Operation != "remove" || e.Service != "meta" {
		return false
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(e.Payload, &p) != nil {
		return false
	}
	var version int
	if json.Unmarshal(p["version"], &version) != nil || version != 1 {
		return false
	}
	fields := "version "
	switch e.EntityType {
	case "playlist":
		fields += "id title description created_at sort_order"
	case "playlist_item":
		fields += "playlist_id service track_id added_at title artists_json album duration_ms playable_kind"
	case "history":
		fields += "cloud_id played_at service track_id title artists_json album duration_ms playable_kind"
	case "preference":
		fields += "key value"
	case "taste_signal":
		fields += "key score name"
	case "taste_behavior":
		fields += "id row_json"
	default:
		return false
	}
	allowed := map[string]bool{}
	for _, f := range strings.Fields(fields) {
		allowed[f] = true
	}
	for k := range p {
		if !allowed[k] {
			return false
		}
	}
	stringValue := func(k string) string { var v string; _ = json.Unmarshal(p[k], &v); return v }
	switch e.EntityType {
	case "taste_signal":
		var score int
		if json.Unmarshal(p["score"], &score) != nil || score < -1 || score > 1 || stringValue("key") != e.TrackID || !strings.Contains(e.TrackID, "|") || len(stringValue("name")) > 1000 {
			return false
		}
	case "taste_behavior":
		if stringValue("id") != e.TrackID || len(e.TrackID) > 128 {
			return false
		}
		var row struct {
			Event struct {
				RecommendationID string    `json:"recommendation_id,omitempty"`
				Name             string    `json:"name"`
				ID               string    `json:"id"`
				SessionID        string    `json:"session_id"`
				PlanID           string    `json:"plan_id"`
				TrackID          string    `json:"track_id"`
				Kind             string    `json:"kind"`
				PlayedMS         int       `json:"played_ms"`
				DurationMS       int       `json:"duration_ms"`
				At               time.Time `json:"at"`
			} `json:"event"`
			Track struct {
				ISRC       string   `json:"isrc,omitempty"`
				Album      string   `json:"album,omitempty"`
				ID         string   `json:"id"`
				Title      string   `json:"title"`
				Artists    []string `json:"artists"`
				Tags       []string `json:"tags"`
				DurationMS int      `json:"duration_ms"`
			} `json:"track"`
		}
		decoder := json.NewDecoder(bytes.NewBufferString(stringValue("row_json")))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&row) != nil || row.Event.ID != e.TrackID || row.Track.ID == "" || strings.HasPrefix(row.Track.ID, "local:") || len(row.Track.ID) > 2048 || row.Event.At.IsZero() || row.Event.PlayedMS < 0 || row.Event.PlayedMS > 86400000 || !map[string]bool{"like": true, "dislike": true, "skip": true, "completed": true, "replay": true, "track_candidate_found": true, "track_recommended": true, "track_queued": true, "playback_started": true, "shown": true, "unlike": true, "favorite_added": true, "favorite_removed": true, "artist_opened": true, "album_opened": true, "playback_error": true}[row.Event.Kind] {
			return false
		}
	case "playlist":
		if stringValue("id") != e.TrackID || len(stringValue("title")) > 1000 {
			return false
		}
		if !validPlaylistID(e.TrackID) {
			return false
		}
	case "playlist_item":
		if !validPlaylistID(stringValue("playlist_id")) {
			return false
		}
		key, _ := json.Marshal([]string{stringValue("playlist_id"), stringValue("service"), stringValue("track_id")})
		if string(key) != e.TrackID {
			return false
		}
	case "history":
		if stringValue("cloud_id") != e.TrackID {
			return false
		}
		if _, err := uuid.Parse(e.TrackID); err != nil {
			return false
		}
	case "preference":
		if stringValue("key") != e.TrackID || !preferenceKeys[e.TrackID] {
			return false
		}
		if len(stringValue("value")) > 16384 {
			return false
		}
	}
	if e.EntityType == "playlist_item" || e.EntityType == "history" {
		if service := stringValue("service"); service == "" || service == "local" || len(service) > 64 {
			return false
		}
		if id := stringValue("track_id"); id == "" || len(id) > 2048 {
			return false
		}
		var artists []string
		if json.Unmarshal([]byte(stringValue("artists_json")), &artists) != nil || len(artists) > 100 {
			return false
		}
		for _, artist := range artists {
			if len(artist) > 1000 {
				return false
			}
		}
		if len(stringValue("title")) > 2000 || len(stringValue("album")) > 2000 {
			return false
		}
	}
	// Every required field must exist; null is allowed only for optional SQL metadata.
	for _, f := range strings.Fields(fields) {
		if _, ok := p[f]; !ok {
			return false
		}
	}
	for _, f := range []string{"id", "playlist_id", "service", "track_id", "cloud_id", "key", "value", "row_json", "name", "title", "description", "artists_json", "album", "playable_kind"} {
		if raw, ok := p[f]; ok {
			if string(raw) == "null" && (f == "album" || f == "title" || f == "artists_json" || f == "description" || f == "playable_kind") {
				continue
			}
			var value string
			if string(raw) == "null" || json.Unmarshal(raw, &value) != nil {
				return false
			}
		}
	}
	for _, f := range []string{"created_at", "added_at", "played_at", "duration_ms", "sort_order"} {
		if raw, ok := p[f]; ok && string(raw) != "null" {
			var n int64
			if json.Unmarshal(raw, &n) != nil || n < 0 {
				return false
			}
		}
	}
	return true
}

func projectionKeyPayload(e event, key string) string {
	var p map[string]json.RawMessage
	_ = json.Unmarshal(e.Payload, &p)
	var v string
	_ = json.Unmarshal(p[key], &v)
	return v
}

func validPlaylistID(id string) bool {
	if _, err := uuid.Parse(id); err == nil {
		return true
	}
	if !strings.HasPrefix(id, "pl_") || len(id) > 64 {
		return false
	}
	for _, c := range strings.TrimPrefix(id, "pl_") {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(id) > 3
}
