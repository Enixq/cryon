package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"testing"
)

func TestSyncCurrentBehaviorKinds(t *testing.T) {
	for _, kind := range []string{"track_candidate_found", "track_recommended", "track_queued", "playback_started", "shown", "like", "unlike", "favorite_added", "favorite_removed", "artist_opened", "album_opened", "dislike", "skip", "completed", "replay", "playback_error", "unknown"} {
		id := uuid.NewString()
		row, _ := json.Marshal(map[string]any{"event": map[string]any{"id": id, "recommendation_id": "r1", "kind": kind, "at": "2026-12-16T12:00:00Z", "played_ms": 0}, "track": map[string]any{"id": "youtube:test", "title": "Test", "album": "Test album", "isrc": "TEST123"}})
		payload, _ := json.Marshal(map[string]any{"version": 1, "id": id, "row_json": string(row)})
		e := event{EventID: uuid.New(), EntityType: "taste_behavior", Service: "meta", TrackID: id, Operation: "upsert", Payload: payload}
		if got := validSyncEvent(e); got != (kind != "unknown") {
			t.Errorf("kind=%s accepted=%v", kind, got)
		}
	}
}
