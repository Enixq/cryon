package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestExtendedSyncCompatibilityPrivacyAndIsolation(t *testing.T) {
	s := &server{db: testCloudDatabase(t)}
	h := s.routes()
	a := cloudRegister(t, h, "syncowner", nil)
	b := cloudRegister(t, h, "syncother", nil)
	makeEvent := func(kind, key string, p any) event {
		raw, _ := json.Marshal(p)
		return event{EventID: uuid.New(), EntityType: kind, Service: "meta", TrackID: key, Operation: "upsert", Payload: raw}
	}
	playlistID := uuid.NewString()
	historyID := uuid.NewString()
	entries := []event{
		makeEvent("playlist", playlistID, map[string]any{"version": 1, "id": playlistID, "title": "My playlist", "description": "", "created_at": 1, "sort_order": 0}),
		makeEvent("preference", "playback.crossfade", map[string]any{"version": 1, "key": "playback.crossfade", "value": "1"}),
		makeEvent("history", historyID, map[string]any{"version": 1, "cloud_id": historyID, "played_at": 1, "service": "youtube", "track_id": "song", "title": "Song", "artists_json": "[]", "album": nil, "duration_ms": 1, "playable_kind": "stream"}),
		makeEvent("taste_signal", "artist|song", map[string]any{"version": 1, "key": "artist|song", "score": 1, "name": "Artist"}),
	}
	for _, e := range entries {
		if !validSyncEvent(e) {
			t.Fatalf("invalid fixture: %s", e.EntityType)
		}
	}
	push := func(events []event, want int) {
		t.Helper()
		code, _ := cloudCall(t, h, "POST", "/api/v1/sync/push", a.AccessToken, map[string]any{"events": events})
		if code != want {
			t.Fatal("push", code, want)
		}
	}
	push(entries, 200)
	push(entries, 200)
	checkPull := func(token, query string, want int) {
		t.Helper()
		code, data := cloudCall(t, h, "GET", "/api/v1/sync/pull?cursor=0"+query, token, nil)
		var out struct {
			Events []event `json:"events"`
		}
		if code != 200 || json.Unmarshal(data, &out) != nil || len(out.Events) != want {
			t.Fatal("pull", code, len(out.Events), want)
		}
	}
	checkPull(a.AccessToken, "", 0)
	checkPull(a.AccessToken, "&protocol=2", 3)
	checkPull(a.AccessToken, "&protocol=2&history=true", 4)
	checkPull(b.AccessToken, "&protocol=2&history=true", 0)
	invalid := makeEvent("preference", "youtube.apiKey", map[string]any{"version": 1, "key": "youtube.apiKey", "value": "secret"})
	push([]event{invalid}, 422)
	invalid = entries[0]
	invalid.EventID = uuid.New()
	invalid.Payload = json.RawMessage(fmt.Sprintf(`{"version":1,"id":%q,"title":"x","description":"","created_at":1,"sort_order":0,"token":"secret"}`, playlistID))
	push([]event{invalid}, 422)
	checkPull(a.AccessToken, "&protocol=2&history=true", 4)
}

func TestLongPollPostgresLatencyAndBoundedConcurrentClients(t *testing.T) {
	db := testCloudDatabase(t)
	s := &server{db: db}
	h := s.routes()
	a := cloudRegister(t, h, "latency", nil)
	const clients = 32
	tokens := make([]string, clients)
	for i := range tokens {
		did := uuid.New()
		if _, err := db.Exec(context.Background(), `INSERT INTO devices(id,user_id,name,platform) VALUES($1,$2,'test','test')`, did, a.UserID); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		s.issue(w, httptest.NewRequest("POST", "/", nil), a.UserID, did)
		var issued authResponse
		if json.Unmarshal(w.Body.Bytes(), &issued) != nil || w.Code != 200 {
			t.Fatal("issue")
		}
		tokens[i] = issued.AccessToken
	}
	network := httptest.NewServer(h)
	defer network.Close()
	httpClient := &http.Client{Timeout: 4 * time.Second}
	defer httpClient.CloseIdleConnections()
	var wg sync.WaitGroup
	elapsed := make(chan time.Duration, clients)
	failures := make(chan string, clients)
	started := time.Now()
	for _, token := range tokens {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			r, _ := http.NewRequest("GET", network.URL+"/api/v1/sync/wait?cursor=0", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			response, err := httpClient.Do(r)
			if err != nil {
				failures <- err.Error()
				return
			}
			defer response.Body.Close()
			if response.StatusCode != 200 {
				failures <- fmt.Sprint(response.StatusCode)
				return
			}
			var out struct {
				Cursor int64 `json:"cursor"`
			}
			if json.NewDecoder(response.Body).Decode(&out) != nil || out.Cursor == 0 {
				failures <- "missing cursor"
				return
			}
			elapsed <- time.Since(started)
		}(token)
	}
	// Wait until all long polls have registered, without relying on a long sleep.
	deadline := time.Now().Add(2 * time.Second)
	for len(syncWatchSlots) < clients && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	startedPush := time.Now()
	track := event{EventID: uuid.New(), EntityType: "favorite", Service: "youtube", TrackID: "latency", Operation: "add", Payload: json.RawMessage(`{"id":"latency","service":"youtube"}`)}
	code, _ := cloudCall(t, h, "POST", "/api/v1/sync/push", a.AccessToken, map[string]any{"events": []event{track}})
	if code != 200 {
		t.Fatal(code)
	}
	wg.Wait()
	close(elapsed)
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
	maxLatency := time.Duration(0)
	count := 0
	for latency := range elapsed {
		count++
		sincePush := latency - startedPush.Sub(started)
		if sincePush > maxLatency {
			maxLatency = sincePush
		}
	}
	t.Logf("PostgreSQL notification: clients=%d max_after_commit_request=%s", count, maxLatency)
	if count != clients || maxLatency > 3*time.Second {
		t.Fatal("foreground notification target missed")
	}
}
