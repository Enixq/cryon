package sqlite

import (
	"Cryon2/internal/intelligence"
	"context"
	"encoding/json"
	"errors"
)

// Keep feedback-driven session fields when the flow is updated concurrently.
func (s *Store) UpdateDJFlow(ctx context.Context, id string, flow *intelligence.Flow) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT profile_json FROM dj_sessions WHERE id=? AND ended_at IS NULL`, id).Scan(&raw); err != nil {
		return err
	}
	var p intelligence.SessionProfile
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return err
	}
	if flow == nil {
		return errors.New("пустой контекст радио")
	}
	p.Flow = flow
	p.Revision++
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE dj_sessions SET profile_json=?,revision=? WHERE id=?`, string(data), p.Revision, id); err != nil {
		return err
	}
	return tx.Commit()
}
