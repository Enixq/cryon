package core

import (
	"Cryon2/internal/store/sqlite"
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPlaybackSessionRejectsDelayedCheckpoint(t *testing.T) {
	s := sqlite.OpenPath(filepath.Join(t.TempDir(), "session.db"))
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a := &App{store: s}
	h := a.APIHandler()
	for _, stamp := range []int{200, 100} {
		body, _ := json.Marshal(map[string]any{"session": map[string]any{"queue": []map[string]string{{"id": "local:one", "title": "One"}}, "currentIndex": 0, "position": float64(stamp), "savedAt": stamp}})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/playback/session", bytes.NewReader(body)))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	raw, _, _ := s.SettingGet(context.Background(), "player.session")
	var saved map[string]any
	json.Unmarshal([]byte(raw), &saved)
	if saved["savedAt"] != float64(200) {
		t.Fatal("stale checkpoint replaced current queue", raw)
	}
}
