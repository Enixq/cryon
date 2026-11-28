package sqlite

import (
	"context"
	"fmt"
)

func (s *Store) initConnectCommands(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS cloud_command_receipts(id TEXT PRIMARY KEY,status TEXT NOT NULL,result TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL);`)
	return err
}

// Interrupted non-idempotent commands are never executed twice.
func (s *Store) BeginCloudCommand(ctx context.Context, id string) (bool, string, string, error) {
	s.commandMu.Lock()
	defer s.commandMu.Unlock()
	if s.activeCommands[id] {
		return false, "executing", "", nil
	}
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO cloud_command_receipts(id,status,created_at) VALUES(?,'executing',unixepoch()*1000)`, id)
	if err != nil {
		return false, "", "", err
	}
	n, _ := result.RowsAffected()
	if n == 1 {
		if s.activeCommands == nil {
			s.activeCommands = map[string]bool{}
		}
		s.activeCommands[id] = true
		return true, "executing", "", nil
	}
	var status, message string
	err = s.db.QueryRowContext(ctx, `SELECT status,result FROM cloud_command_receipts WHERE id=?`, id).Scan(&status, &message)
	if status == "executing" {
		status, message = "failed", "interrupted"
	}
	return false, status, message, err
}
func (s *Store) FinishCloudCommand(ctx context.Context, id, status, result string) error {
	s.commandMu.Lock()
	defer s.commandMu.Unlock()
	r, err := s.db.ExecContext(ctx, `UPDATE cloud_command_receipts SET status=?,result=? WHERE id=? AND (status='executing' OR (status=? AND result=?))`, status, result, id, status, result)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return fmt.Errorf("command does not belong to the active profile")
	}
	delete(s.activeCommands, id)
	return nil
}
