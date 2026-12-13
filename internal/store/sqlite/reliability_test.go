package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"Cryon2/internal/domain"
)

func openTestStore(t testing.TB, path string) *Store {
	t.Helper()
	s := OpenPath(path)
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestConcurrentLibrarySurvivesReopen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "reliability.db")
	s := openTestStore(t, path)
	before := runtime.NumGoroutine()
	started := time.Now()
	const workers, perWorker = 8, 100
	errors := make(chan error, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				id := fmt.Sprintf("%d-%d", worker, i)
				track := domain.Track{ID: id, Service: domain.ServiceYouTube, Title: id, Artists: []string{"Artist"}, PlayableKind: domain.PlayableStream}
				if err := s.FavoriteAdd(ctx, track); err != nil {
					errors <- err
					return
				}
				if err := s.SettingSet(ctx, fmt.Sprintf("worker-%d", worker), id); err != nil {
					errors <- err
					return
				}
				if _, err := s.FavoriteList(ctx); err != nil {
					errors <- err
					return
				}
				if i%2 == 0 {
					if err := s.FavoriteRemove(ctx, track.Service, id); err != nil {
						errors <- err
						return
					}
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	favorites, err := s.FavoriteList(ctx)
	if err != nil || len(favorites) != workers*perWorker/2 {
		t.Fatalf("lost or resurrected entries: count=%d err=%v", len(favorites), err)
	}
	for worker := 0; worker < workers; worker++ {
		value, ok, err := s.SettingGet(ctx, fmt.Sprintf("worker-%d", worker))
		if err != nil || !ok || value != fmt.Sprintf("%d-99", worker) {
			t.Fatalf("lost setting: %q %v", value, err)
		}
	}
	var integrity string
	if err := s.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %q %v", integrity, err)
	}
	var tombstones int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM library_entries WHERE deleted=1").Scan(&tombstones); err != nil || tombstones != workers*perWorker/2 {
		t.Fatalf("lost deletion records: %d %v", tombstones, err)
	}
	t.Logf("2800 concurrent operations, 800 additions, 400 removals, reopen + integrity OK; elapsed=%s goroutines=%d -> %d", time.Since(started), before, runtime.NumGoroutine())
}

func TestMigrationPreservesLegacySettingsAndRejectsFutureSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open(sqliteDriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT,updated_at INTEGER NOT NULL); INSERT INTO settings VALUES('playback.volume','31',1)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, path)
	value, ok, err := s.SettingGet(ctx, "playback.volume")
	if err != nil || !ok || value != "31" {
		t.Fatalf("migration lost legacy setting: %q %v", value, err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE schema_migrations SET version=? WHERE name='core'", coreSchemaVersion+1); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	future := OpenPath(path)
	if err := future.Init(ctx); err == nil {
		_ = future.Close()
		t.Fatal("opened unsupported future schema")
	}
	check, err := sql.Open(sqliteDriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var version int
	if err := check.QueryRow("SELECT version FROM schema_migrations WHERE name='core'").Scan(&version); err != nil || version != coreSchemaVersion+1 {
		t.Fatalf("modified future schema: %d %v", version, err)
	}
	if err := check.QueryRow("SELECT value FROM settings WHERE key='playback.volume'").Scan(&value); err != nil || value != "31" {
		t.Fatalf("modified future data: %q %v", value, err)
	}
}

func BenchmarkFavoriteList1000(b *testing.B) {
	ctx := context.Background()
	s := openTestStore(b, filepath.Join(b.TempDir(), "library.db"))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO favorites(added_at,service,track_id,title,artists_json,playable_kind) VALUES(1,'youtube',?,?,'["Artist"]','stream')`, fmt.Sprint(i), fmt.Sprint(i)); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tracks, err := s.FavoriteList(ctx)
		if err != nil || len(tracks) != 1000 {
			b.Fatalf("list: %d %v", len(tracks), err)
		}
	}
}
