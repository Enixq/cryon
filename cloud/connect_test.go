package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testCloudDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("CRYON_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CRYON_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "connect_test_" + uuid.NewString()[:8]
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, initialSchema+connectSchema+accountSchema+extendedSchema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); admin.Close() })
	return db
}

func TestConnectIsolationDeliveryHandoffAndRevocation(t *testing.T) {
	db := testCloudDatabase(t)
	s := &server{db: db}
	r := chi.NewRouter()
	r.Post("/register", s.register)
	r.Post("/login", s.login)
	r.With(s.auth).Post("/heartbeat", s.heartbeat)
	r.With(s.auth).Get("/players", s.players)
	r.With(s.auth).Post("/commands", s.createPlayerCommand)
	r.With(s.auth).Get("/commands", s.pollPlayerCommands)
	r.With(s.auth).Get("/commands/{id}", s.playerCommandStatus)
	r.With(s.auth).Post("/commands/{id}/ack", s.ackPlayerCommand)
	r.With(s.auth).Delete("/devices/{id}", s.revokeDevice)
	call := func(method, path, token string, input, output any) int {
		t.Helper()
		data, _ := json.Marshal(input)
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if output != nil && rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code
	}
	register := func(login string) authResponse {
		var a authResponse
		if n := call("POST", "/register", "", credentials{Login: login, Email: login + "@example.com", Password: "password1", Device: login}, &a); n != 200 {
			t.Fatal("register", n)
		}
		return a
	}
	a, b := register("owner"), register("other")
	var phone authResponse
	if n := call("POST", "/login", "", credentials{Login: "owner", Password: "password1", Device: "phone"}, &phone); n != 200 {
		t.Fatal(n)
	}
	snapshot := connectSnapshot{Queue: []connectTrack{{Service: "youtube", TrackID: "song", Title: "Song", Artists: []string{"Artist"}, Duration: 200, CoverURL: "https://i.ytimg.com/vi/song/hqdefault.jpg"}}, Playing: true, Position: 42, Volume: 50, Repeat: "off"}
	heartbeat := func(token string, enabled bool) {
		if n := call("POST", "/heartbeat", token, map[string]any{"remoteEnabled": enabled, "snapshot": snapshot, "name": "Player", "version": "test", "capabilities": []string{"pause", "toggle", "handoff", "volume", "shuffle", "repeat"}}, nil); n != 200 {
			t.Fatal("heartbeat", n)
		}
	}
	heartbeat(a.AccessToken, true)
	heartbeat(phone.AccessToken, true)
	heartbeat(b.AccessToken, true)
	var players []map[string]any
	if n := call("GET", "/players", a.AccessToken, nil, &players); n != 200 || len(players) != 2 {
		t.Fatal("presence isolation", n, len(players))
	}
	for _, kind := range []string{"shuffle", "repeat", "volume"} {
		value := float64(1)
		if kind == "volume" {
			value = 73
		}
		c := connectCommandRequest{ID: uuid.New(), Target: a.DeviceID, Kind: kind, Arguments: connectArguments{Value: value}}
		if n := call("POST", "/commands", phone.AccessToken, c, nil); n != 200 {
			t.Fatal("typed control", kind, n)
		}
		var delivered []connectCommand
		if n := call("GET", "/commands", a.AccessToken, nil, &delivered); n != 200 || len(delivered) != 1 || delivered[0].Arguments.Value != value {
			t.Fatal("typed control delivery", kind, n)
		}
		if n := call("POST", "/commands/"+c.ID.String()+"/ack", a.AccessToken, map[string]string{"status": "completed", "result": "ok"}, nil); n != 200 {
			t.Fatal("typed ACK", n)
		}
		c.ID = uuid.New()
		c.Arguments.Value = 101.5
		if n := call("POST", "/commands", phone.AccessToken, c, nil); n != 422 {
			t.Fatal("invalid control accepted", kind, n)
		}
	}
	command := connectCommandRequest{ID: uuid.New(), Target: a.DeviceID, Kind: "toggle"}
	if n := call("POST", "/commands", phone.AccessToken, command, nil); n != 200 {
		t.Fatal("send", n)
	}
	if n := call("POST", "/commands", phone.AccessToken, command, nil); n != 200 {
		t.Fatal("replay", n)
	}
	changed := command
	changed.Kind = "pause"
	if n := call("POST", "/commands", phone.AccessToken, changed, nil); n != 409 {
		t.Fatal("modified replay accepted", n)
	}
	command.ID = uuid.New()
	command.Target = b.DeviceID
	if n := call("POST", "/commands", phone.AccessToken, command, nil); n != 404 {
		t.Fatal("cross-account target", n)
	}
	var commands []connectCommand
	if n := call("GET", "/commands", a.AccessToken, nil, &commands); n != 200 || len(commands) != 1 {
		t.Fatal("delivery", n, len(commands))
	}
	id := commands[0].ID.String()
	if n := call("POST", "/commands/"+id+"/ack", b.AccessToken, map[string]string{"status": "completed", "result": "ok"}, nil); n != 404 {
		t.Fatal("foreign ack", n)
	}
	if n := call("POST", "/commands/"+id+"/ack", a.AccessToken, map[string]string{"status": "completed", "result": "ok"}, nil); n != 200 {
		t.Fatal("ack", n)
	}
	if n := call("GET", "/commands", a.AccessToken, nil, &commands); n != 200 || len(commands) != 0 {
		t.Fatal("completed redelivered", n)
	}
	handoff := connectCommandRequest{ID: uuid.New(), Target: phone.DeviceID, Kind: "handoff", Arguments: connectArguments{Snapshot: &snapshot}, OwnerRevision: 0}
	if n := call("POST", "/commands", a.AccessToken, handoff, nil); n != 200 {
		t.Fatal("handoff", n)
	}
	second := handoff
	second.ID = uuid.New()
	if n := call("POST", "/commands", a.AccessToken, second, nil); n != 409 {
		t.Fatal("concurrent handoff accepted", n)
	}
	if n := call("GET", "/commands", phone.AccessToken, nil, &commands); n != 200 || len(commands) != 1 {
		t.Fatal("handoff delivery", n)
	}
	for i := 0; i < 2; i++ {
		if n := call("POST", "/commands/"+handoff.ID.String()+"/ack", phone.AccessToken, map[string]string{"status": "completed", "result": "ok"}, nil); n != 200 {
			t.Fatal("handoff ack", n)
		}
	}
	var owner uuid.UUID
	var revision int64
	if err := db.QueryRow(context.Background(), `SELECT device_id,revision FROM playback_owners WHERE user_id=$1`, a.UserID).Scan(&owner, &revision); err != nil || owner != phone.DeviceID || revision != 1 {
		t.Fatal("ownership", owner, revision, err)
	}
	if n := call("GET", "/commands", a.AccessToken, nil, &commands); n != 200 || len(commands) != 1 || commands[0].Kind != "pause" {
		t.Fatal("source was not paused exactly once", n, commands)
	}
	if _, err := db.Exec(context.Background(), `UPDATE player_presence SET seen_at=now()-interval '1 minute' WHERE device_id=$1`, phone.DeviceID); err != nil {
		t.Fatal(err)
	}
	command = connectCommandRequest{ID: uuid.New(), Target: phone.DeviceID, Kind: "pause"}
	if n := call("POST", "/commands", a.AccessToken, command, nil); n != 200 {
		t.Fatal(n)
	}
	var state map[string]string
	call("GET", "/commands/"+command.ID.String(), a.AccessToken, nil, &state)
	if state["status"] != "target_offline" {
		t.Fatal("stale presence accepted", state)
	}
	heartbeat(phone.AccessToken, true)
	if n := call("DELETE", "/devices/"+phone.DeviceID.String(), a.AccessToken, nil, nil); n != 204 {
		t.Fatal(n)
	}
	players = nil
	if n := call("GET", "/players", a.AccessToken, nil, &players); n != 200 || len(players) != 1 {
		t.Fatal("revoked presence still visible", n, len(players))
	}
	if n := call("GET", "/commands", phone.AccessToken, nil, nil); n != 401 {
		t.Fatal("revoked device polling", n)
	}
	if n := call("POST", "/heartbeat", phone.AccessToken, map[string]any{}, nil); n != 401 {
		t.Fatal("revoked heartbeat", n)
	}
}

func TestConnectSnapshotValidation(t *testing.T) {
	s := connectSnapshot{Repeat: "off", Volume: 50}
	if !validConnectSnapshot(s) {
		t.Fatal("empty snapshot rejected")
	}
	s.Queue = []connectTrack{{Service: "local", TrackID: "C:/private/song.mp3"}}
	if validConnectSnapshot(s) {
		t.Fatal("local files exposed")
	}
	s.Queue = []connectTrack{{Service: "youtube", TrackID: "x"}}
	s.Index = 1
	if validConnectSnapshot(s) {
		t.Fatal("out of range queue index accepted")
	}
	_ = time.Second
	_ = http.MethodGet
}

func TestConnectPublicArtwork(t *testing.T) {
	for _, value := range []string{"https://avatars.yandex.net/album/1000x1000", "https://i.ytimg.com/vi/example/hqdefault.jpg", ""} {
		if !validCoverURL(value) {
			t.Fatalf("public image rejected: %s", value)
		}
	}
	for _, value := range []string{"file:///private.png", "http://127.0.0.1/a", "https://user:secret@avatars.yandex.net/a", "https://avatars.yandex.net/a?token=secret", "https://avatars.yandex.net.evil.example/a"} {
		if validCoverURL(value) {
			t.Fatal("private/untrusted image accepted")
		}
	}
}
