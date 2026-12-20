package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Used for local feedback read/modify/write. Secrets must use SettingSet.
func (s *Store) SettingUpdate(ctx context.Context, key string, update func(string) (string, error)) error {
	if s.db == nil {
		return errors.New("sqlite store не инициализирован")
	}
	if protectedSetting(key) {
		return errors.New("atomic secret update unsupported")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	next, err := update(raw)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, next, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
