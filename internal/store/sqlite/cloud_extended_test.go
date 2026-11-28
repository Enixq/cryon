package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
)

func cloudTestStore(t *testing.T) *Store {
	t.Helper()
	s := OpenPath(filepath.Join(t.TempDir(), "data.db"))
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestExtendedCloudRoundTripPrivacyTombstonesAndReplay(t *testing.T) {
	ctx := context.Background()
	a, b := cloudTestStore(t), cloudTestStore(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	playlist, err := a.PlaylistCreate(ctx, "Collection", "Description")
	check(err)
	track := domain.Track{Service: "youtube", ID: "song", Title: "Song", Artists: []string{"Artist"}, PlayableKind: domain.PlayableStream, ExternalURL: "never copy", ArtworkURL: "never copy"}
	check(a.PlaylistAddTrack(ctx, playlist.ID, track))
	other := track
	other.ID = "other"
	check(a.PlaylistAddTrack(ctx, playlist.ID, other))
	check(a.PlaylistReorder(ctx, playlist.ID, []store.PlaylistTrackKey{{Service: "youtube", TrackID: "other"}, {Service: "youtube", TrackID: "song"}}))
	check(a.SettingSet(ctx, "playback.crossfade", "1"))
	check(a.SettingSet(ctx, "youtube.apiKey", "never upload"))
	check(a.SettingSet(ctx, "local.path", "C:/private"))
	check(a.HistoryAdd(ctx, track))
	check(a.FavoriteAdd(ctx, domain.Track{Service: "local", ID: "C:/private/song.mp3"}))
	drain := func() {
		t.Helper()
		events, err := a.CloudOutboxList(ctx, 100)
		check(err)
		for _, e := range events {
			if e.EntityType == "history" {
				t.Fatal("history sent without opt-in")
			}
			if e.Service == "local" || e.TrackID == "youtube.apiKey" {
				t.Fatal("private data queued")
			}
			check(b.ApplyExtendedCloudEvent(ctx, e))
			check(b.ApplyExtendedCloudEvent(ctx, e))
			check(a.CloudOutboxAck(ctx, e.EventID))
		}
		n, err := a.CloudPendingCount(ctx)
		check(err)
		if n != 0 {
			t.Fatalf("ack did not clear UUIDs: %d", n)
		}
	}
	drain()
	list, err := b.PlaylistList(ctx)
	check(err)
	if len(list) != 1 || list[0].Title != "Collection" {
		t.Fatal(list)
	}
	tracks, err := b.PlaylistTracks(ctx, playlist.ID)
	check(err)
	if len(tracks) != 2 || tracks[0].ID != "other" || tracks[0].ExternalURL != "" || tracks[0].ArtworkURL != "" {
		t.Fatal(tracks)
	}
	n, err := b.CloudPendingCount(ctx)
	check(err)
	if n != 0 {
		t.Fatal("pull echoed into outbox")
	}
	value, _, err := b.SettingGet(ctx, "playback.crossfade")
	check(err)
	if value != "1" {
		t.Fatal(value)
	}
	check(a.PlaylistDelete(ctx, playlist.ID))
	drain()
	list, err = b.PlaylistList(ctx)
	check(err)
	if len(list) != 0 {
		t.Fatal("playlist resurrected")
	}
	// Replaying the log after a history opt-in cannot temporarily resurrect a
	// deleted playlist or its items: already-applied UUIDs are retained locally.
	oldEvents, err := a.db.QueryContext(ctx, `SELECT event_id,entity_type,service,track_id,operation,payload_json FROM cloud_outbox ORDER BY rowid`)
	check(err)
	var replay []CloudEvent
	for oldEvents.Next() {
		var e CloudEvent
		var raw string
		check(oldEvents.Scan(&e.EventID, &e.EntityType, &e.Service, &e.TrackID, &e.Operation, &raw))
		e.Payload = json.RawMessage(raw)
		replay = append(replay, e)
	}
	check(oldEvents.Err())
	oldEvents.Close()
	for _, e := range replay {
		check(b.ApplyExtendedCloudEvent(ctx, e))
	}
	list, err = b.PlaylistList(ctx)
	check(err)
	if len(list) != 0 {
		t.Fatal("replay resurrected deleted playlist")
	}
	check(a.CloudHistoryEnabled(ctx, true))
	check(b.CloudHistoryEnabled(ctx, true))
	check(a.HistoryAdd(ctx, track))
	events, err := a.CloudOutboxList(ctx, 100)
	check(err)
	if len(events) != 1 || events[0].EntityType != "history" {
		t.Fatal(events)
	}
	check(b.ApplyExtendedCloudEvent(ctx, events[0]))
	check(b.ApplyExtendedCloudEvent(ctx, events[0]))
	history, err := b.HistoryList(ctx, 100)
	check(err)
	if len(history) != 1 {
		t.Fatal("duplicate history", history)
	}
	check(a.CloudHistoryEnabled(ctx, false))
	n, err = a.CloudPendingCount(ctx)
	check(err)
	if n != 0 {
		t.Fatal("opt-out left unsent history")
	}
}

func TestCloudTasteMergesIndependentSignalsAndRemoval(t *testing.T) {
	ctx := context.Background()
	a, b := cloudTestStore(t), cloudTestStore(t)
	set := func(s *Store, raw string) {
		t.Helper()
		if err := s.SettingSet(ctx, "reco.feedback", raw); err != nil {
			t.Fatal(err)
		}
	}
	set(a, `{"tracks":{"artist|one":1},"artists":{"artist":1},"names":{"artist":"Artist"},"rev":1}`)
	set(b, `{"tracks":{"other|two":-1},"artists":{"other":-1},"names":{"other":"Other"},"rev":1}`)
	exchange := func(from, to *Store) {
		t.Helper()
		events, err := from.CloudOutboxList(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if err := from.CloudOutboxAck(ctx, e.EventID); err != nil {
				t.Fatal(err)
			}
			if err := to.ApplyExtendedCloudEvent(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	exchange(a, b)
	exchange(b, a)
	for _, s := range []*Store{a, b} {
		raw, _, _ := s.SettingGet(ctx, "reco.feedback")
		var p struct {
			Tracks map[string]int `json:"tracks"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil || len(p.Tracks) != 2 {
			t.Fatal(raw)
		}
	}
	set(a, `{"tracks":{"other|two":-1},"artists":{"other":-1},"names":{"other":"Other"},"rev":3}`)
	exchange(a, b)
	raw, _, _ := b.SettingGet(ctx, "reco.feedback")
	var p struct {
		Tracks map[string]int `json:"tracks"`
	}
	_ = json.Unmarshal([]byte(raw), &p)
	if len(p.Tracks) != 1 || p.Tracks["other|two"] != -1 {
		t.Fatal(raw)
	}
}

func TestConnectReceiptsDoNotExecuteTwiceOrChangeTerminalOutcome(t *testing.T) {
	ctx := context.Background()
	s := cloudTestStore(t)
	first, _, _, err := s.BeginCloudCommand(ctx, "command")
	if err != nil || !first {
		t.Fatal(err)
	}
	first, status, _, err := s.BeginCloudCommand(ctx, "command")
	if err != nil || first || status != "executing" {
		t.Fatal(first, status, err)
	}
	if err = s.FinishCloudCommand(ctx, "command", "completed", "ok"); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishCloudCommand(ctx, "command", "failed", "timeout"); err == nil {
		t.Fatal("terminal outcome changed")
	}
	first, status, _, err = s.BeginCloudCommand(ctx, "command")
	if err != nil || first || status != "completed" {
		t.Fatal(first, status, err)
	}
}

func TestCloudBehaviorAppendsWithoutReplacingOtherDevice(t *testing.T) {
	ctx := context.Background()
	a, b := cloudTestStore(t), cloudTestStore(t)
	raw := `[{"event":{"name":"","id":"behavior-1","session_id":"","plan_id":"","track_id":"youtube:song","kind":"completed","played_ms":180000,"duration_ms":180000,"at":"2026-11-28T00:00:00Z"},"track":{"id":"youtube:song","title":"Song","artists":["Artist"],"tags":[],"duration_ms":180000}}]`
	if err := a.SettingSet(ctx, "intelligence.private.reactions", raw); err != nil {
		t.Fatal(err)
	}
	events, err := a.CloudOutboxList(ctx, 10)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	var p map[string]json.RawMessage
	if err = json.Unmarshal(events[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	var row string
	if err = json.Unmarshal(p["row_json"], &row); err != nil {
		t.Fatalf("behavior row not a string: %s", events[0].Payload)
	}
	if err = b.ApplyExtendedCloudEvent(ctx, events[0]); err != nil {
		t.Fatal(err)
	}
	if err = b.ApplyExtendedCloudEvent(ctx, events[0]); err != nil {
		t.Fatal(err)
	}
	saved, _, _ := b.SettingGet(ctx, "intelligence.private.reactions")
	var rows []json.RawMessage
	if json.Unmarshal([]byte(saved), &rows) != nil || len(rows) != 1 {
		t.Fatal(saved)
	}
}

func TestCloudPendingSurvivesRestartAndLocalResetDoesNotDeleteRemoteData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "restart.db")
	s := OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaylistCreate(ctx, "Offline", ""); err != nil {
		t.Fatal(err)
	}
	events, err := s.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	id := events[0].EventID
	s.Close()
	s = OpenPath(path)
	defer s.Close()
	if err = s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	events, err = s.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 1 || events[0].EventID != id {
		t.Fatal(events, err)
	}
	if err = s.ResetAllData(ctx); err != nil {
		t.Fatal(err)
	}
	events, err = s.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 0 {
		t.Fatal("local reset generated remote mutations", events, err)
	}
	if _, err = s.PlaylistCreate(ctx, "After reset", ""); err != nil {
		t.Fatal(err)
	}
	events, err = s.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 1 {
		t.Fatal("triggers remained suppressed", events, err)
	}
}
