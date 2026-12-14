package sqlite

import (
	"Cryon2/internal/domain"
	"context"
	"path/filepath"
	"testing"
)

func TestFavoriteBehaviorAtomicFailureAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "favorite.db")
	s := OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	const durable = `[{"event":{"id":"durable-event","kind":"favorite_added"},"track":{"id":"local:one","title":"Song","artists":["Artist"]}}]`
	track := domain.Track{ID: "one", Service: domain.ServiceLocal, Title: "Song", Artists: []string{"Artist"}, Tags: []string{"rock"}}
	update := func(values map[string]string, t domain.Track, changed bool) (map[string]string, error) {
		if !changed {
			return nil, nil
		}
		raw := durable
		return map[string]string{"intelligence.private.reactions": string(raw)}, nil
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_behavior BEFORE INSERT ON settings WHEN NEW.key='intelligence.private.reactions' BEGIN SELECT RAISE(ABORT,'disk write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.FavoriteWithBehavior(ctx, track, true, update); err == nil {
		t.Fatal("expected journal failure")
	}
	rows, _ := s.FavoriteList(ctx)
	if len(rows) != 0 {
		t.Fatal("favorite committed without journal")
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_behavior`); err != nil {
		t.Fatal(err)
	}
	if err := s.FavoriteWithBehavior(ctx, track, true, update); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.FavoriteList(ctx)
	if err != nil || len(rows) != 1 || rows[0].Tags[0] != "rock" {
		t.Fatal(rows, err)
	}
	journal, ok, err := s.SettingGet(ctx, "intelligence.private.reactions")
	if err != nil || !ok || journal != durable {
		t.Fatal(journal, err)
	}
	if err := s.FavoriteWithBehavior(ctx, track, true, update); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.SettingGet(ctx, "intelligence.private.reactions")
	if again != journal {
		t.Fatal("duplicate created behavior")
	}
}
