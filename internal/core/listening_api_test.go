package core

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"Cryon2/internal/store/sqlite"
)

func TestListeningAPIWithSQLite(t *testing.T) {
	s := sqlite.OpenPath(filepath.Join(t.TempDir(), "api.db"))
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a := &App{store: s}
	handler := a.APIHandler()
	call := func(method, path string, body any, want int) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(raw)))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	e := store.ListeningEvent{ID: "event", Track: domain.Track{ID: "one", Service: domain.ServiceLocal, Title: "Тест", Artists: []string{"Артист"}, Genre: "Рок", PlayableKind: domain.PlayableStream}, StartedAtMs: time.Now().Add(-time.Minute).UnixMilli(), HeardMs: 35000, DurationMs: 180000, State: "completed"}
	call("POST", "/v1/listening/events", e, 204)
	call("POST", "/v1/listening/events", e, 204)
	var stats store.ListeningStats
	if err := json.Unmarshal(call("GET", "/v1/listening/stats?offsetMinutes=420", nil, 200), &stats); err != nil || stats.Plays != 1 || stats.HeardMs != 35000 {
		t.Fatal(stats, err)
	}
	var history []store.ListeningRow
	if err := json.Unmarshal(call("GET", "/v1/listening/history?search=%D1%82%D0%B5%D1%81%D1%82", nil, 200), &history); err != nil || len(history) != 1 {
		t.Fatal(history, err)
	}
	d := store.SmartCollection{Title: "Мои треки", Match: "all", Rules: []store.SmartRule{{Field: "artist", Operator: "equals", Value: "артист"}}}
	var result store.SmartResult
	if err := json.Unmarshal(call("POST", "/v1/library/smart/preview", d, 200), &result); err != nil || result.Count != 1 {
		t.Fatal(result, err)
	}
	var saved store.SmartCollection
	json.Unmarshal(call("POST", "/v1/library/smart", d, 200), &saved)
	if saved.ID == "" {
		t.Fatal("missing collection id")
	}
	call("DELETE", "/v1/library/smart?id="+saved.ID, nil, 204)
	var reports []listeningReport
	json.Unmarshal(call("POST", "/v1/listening/reports", map[string]any{"title": "Апрель", "filter": store.HistoryFilter{}, "offsetMinutes": 420}, 200), &reports)
	if len(reports) != 1 || reports[0].Stats.Plays != 1 {
		t.Fatal(reports)
	}
	call("GET", "/v1/listening/reports", nil, 200)
	call("DELETE", "/v1/listening/reports?id="+reports[0].ID, nil, 200)
	call(http.MethodPut, "/v1/listening/events", nil, 405)
	e.HeardMs = -1
	call("POST", "/v1/listening/events", e, 400)
}
