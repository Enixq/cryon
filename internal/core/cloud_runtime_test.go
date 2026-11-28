package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/profiles"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
)

func TestActiveClientsSyncWithoutManualButton(t *testing.T) {
	var mu sync.Mutex
	var events []sqlite.CloudEvent
	var offline atomic.Bool
	var loseResponse atomic.Bool
	notify := make(chan struct{}, 1)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/v1/sync/push":
			var in struct {
				Events []sqlite.CloudEvent `json:"events"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			ids := []string{}
			for _, e := range in.Events {
				exists := false
				for _, old := range events {
					if old.EventID == e.EventID {
						exists = true
						break
					}
				}
				if !exists {
					events = append(events, e)
				}
				ids = append(ids, e.EventID.String())
			}
			mu.Unlock()
			if len(ids) > 0 && loseResponse.Swap(false) {
				w.WriteHeader(503)
				return
			}
			if len(ids) > 0 {
				select {
				case notify <- struct{}{}:
				default:
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": ids})
		case "/api/v1/sync/pull":
			cursor, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"events": events[cursor:], "nextCursor": len(events), "hasMore": false})
		case "/api/v1/sync/wait":
			cursor, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
			mu.Lock()
			current := len(events)
			mu.Unlock()
			if current <= cursor {
				select {
				case <-r.Context().Done():
					return
				case <-notify:
				case <-time.After(100 * time.Millisecond):
				}
			}
			mu.Lock()
			current = len(events)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"cursor": current})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	previous := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = previous }()
	newClient := func() *App {
		dir := t.TempDir()
		m, err := profiles.Open(filepath.Join(dir, "profiles.json"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := m.Add("same-account", false)
		if err != nil {
			t.Fatal(err)
		}
		if err = m.Select(p.ID); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		db := sqlite.OpenPath(filepath.Join(dir, "db"))
		if err = db.Init(ctx); err != nil {
			t.Fatal(err)
		}
		if err = db.SaveCloudSession(ctx, srv.URL, "account", "access", "refresh"); err != nil {
			t.Fatal(err)
		}
		a := &App{ctx: ctx, store: profiled.New(db), profiles: m, platform: nullHost{}}
		a.startCloudSync(ctx)
		// Starting twice must not install competing loops.
		a.startCloudSync(ctx)
		t.Cleanup(func() { a.cloudCancel(); a.cloudWorkers.Wait(); a.store.Close() })
		return a
	}
	a, b := newClient(), newClient()
	track := domain.Track{Service: domain.ServiceYouTube, ID: "automatic", Title: "automatic"}
	wait := func(client *App, want int, start time.Time) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			tracks, err := client.ListFavorites()
			if err != nil {
				t.Fatal(err)
			}
			if len(tracks) == want {
				t.Logf("automatic propagation: %s", time.Since(start))
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("automatic sync did not update SQLite within 3 seconds")
	}
	started := time.Now()
	if err := a.AddFavorite(track); err != nil {
		t.Fatal(err)
	}
	wait(b, 1, started)
	started = time.Now()
	if err := b.RemoveFavorite("youtube", track.ID); err != nil {
		t.Fatal(err)
	}
	wait(a, 0, started)
	// Offline commits survive process-level workers, then foreground/network
	// wakeup retries with the original UUID. No manual sync button is used.
	offline.Store(true)
	track.ID = "offline"
	if err := a.AddFavorite(track); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	offline.Store(false)
	loseResponse.Store(true)
	a.CloudResume()
	b.CloudResume()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tracks, _ := b.ListFavorites()
		if len(tracks) == 1 && tracks[0].ID == "offline" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("offline mutation or lost-response retry did not converge")
}

func TestCloudGuestNeverPushesAndManualSyncRefuses(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
	defer srv.Close()
	dir := t.TempDir()
	m, err := profiles.Open(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	db := sqlite.OpenPath(filepath.Join(dir, "db"))
	ctx := context.Background()
	if err = db.Init(ctx); err != nil {
		t.Fatal(err)
	}
	// Even a stale stored endpoint/session must not make a guest a Cloud sender.
	if err = db.SaveCloudSession(ctx, srv.URL, "old-user", "access", "refresh"); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, store: profiled.New(db), profiles: m, platform: nullHost{}}
	a.startCloudSync(ctx)
	defer func() { a.cloudCancel(); a.cloudWorkers.Wait(); a.store.Close() }()
	if err = a.CloudSyncOnce(); err == nil {
		t.Fatal("guest manual sync accepted")
	}
	a.CloudResume()
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("guest sent Cloud requests")
	}
}

func TestPullDoesNotEraseUnsentLocalMutation(t *testing.T) {
	ctx := context.Background()
	db := sqlite.OpenPath(filepath.Join(t.TempDir(), "db"))
	if err := db.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	track := domain.Track{Service: domain.ServiceYouTube, ID: "local", Title: "local"}
	if err := db.FavoriteAdd(ctx, track); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyCloudEvent(ctx, track.Service, track.ID, "remove", track); err != nil {
		t.Fatal(err)
	}
	tracks, err := db.FavoriteList(ctx)
	if err != nil || len(tracks) != 1 {
		t.Fatalf("unacknowledged mutation overwritten: %+v %v", tracks, err)
	}
	queue, err := db.CloudOutboxList(ctx, 100)
	if err != nil || len(queue) != 1 {
		t.Fatalf("mutation lost: %+v %v", queue, err)
	}
}
