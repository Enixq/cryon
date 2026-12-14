package sqlite

import (
	"Cryon2/internal/domain"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// The journal lives in this SQLite database too. Keeping it inside the favorite
// transaction also retains library-sync and cloud-outbox atomicity.
func (s *Store) FavoriteWithBehavior(ctx context.Context, t domain.Track, added bool, update func(map[string]string, domain.Track, bool) (map[string]string, error)) error {
	if s.db == nil {
		return errors.New("sqlite store не инициализирован")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var title, artists, album, metadata string
	err = tx.QueryRowContext(ctx, `SELECT title, artists_json, COALESCE(album,''), metadata_json FROM favorites WHERE service=? AND track_id=?`, t.Service, t.ID).Scan(&title, &artists, &album, &metadata)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !added && exists {
		t.Title = title
		t.Album = album
		if err = json.Unmarshal([]byte(artists), &t.Artists); err != nil {
			return err
		}
		applyTrackMetadata(&t, metadata)
	}
	values := map[string]string{}
	for _, key := range []string{"intelligence.private.reactions", "reco.feedback"} {
		var raw string
		err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		values[key] = raw
	}
	next, err := update(values, t, exists != added)
	if err != nil {
		return err
	}
	if exists != added {
		if added {
			err = s.favoriteAddTx(ctx, tx, t)
		} else {
			err = s.favoriteRemoveTx(ctx, tx, t.Service, t.ID)
		}
		if err != nil {
			return err
		}
	}
	for key, value := range next {
		if key != "intelligence.private.reactions" && key != "reco.feedback" {
			return errors.New("unsupported library setting")
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, value, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
