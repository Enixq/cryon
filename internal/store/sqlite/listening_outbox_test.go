package sqlite

import (
	"Cryon2/internal/store"
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestListeningJournalRecoveryAndSequences(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "recovery.db")
	s := openTestStore(t, path)
	e := listeningEvent("recover", time.Now().Add(-time.Minute), 18000)
	e.Sequence = 3
	e.SessionID = "session"
	// This committed journal represents death between journal and history commits.
	raw, _ := json.Marshal(e)
	if _, err := s.db.Exec(`INSERT INTO listening_outbox VALUES(?,?)`, e.ID, string(raw)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.ListeningHistory(ctx, store.HistoryFilter{})
	if err != nil || len(rows) != 1 || rows[0].HeardMs != 18000 || rows[0].State != "interrupted" {
		t.Fatal(rows, err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM listening_outbox`).Scan(&n)
	if n != 0 {
		t.Fatal("unacknowledged journal retained")
	}
	e.ID = "ordered"
	e.Sequence = 10
	e.State = "paused"
	e.HeardMs = 35000
	if err = s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Sequence = 2
	e.State = "playing"
	e.HeardMs = 5000
	if err = s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.ListeningHistory(ctx, store.HistoryFilter{})
	if rows[0].HeardMs != 35000 || rows[0].State != "paused" {
		t.Fatal(rows)
	}
}

func TestListeningConcurrentCumulativeUpdates(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "parallel.db"))
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := listeningEvent("same", time.Now().Add(-time.Hour).Truncate(time.Hour), int64(i*1000))
			e.Sequence = int64(i)
			if err := s.RecordListening(context.Background(), e); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	rows, err := s.ListeningHistory(context.Background(), store.HistoryFilter{})
	if err != nil || len(rows) != 1 || rows[0].HeardMs != 20000 {
		t.Fatal(rows, err)
	}
}
