package sqlite

import (
	"Cryon2/internal/identity"
	"Cryon2/internal/store"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// The journal is committed before history admission and removed only after it
// succeeds. A process exit between these commits is replayed by Init. Transport
// journals on the clients cover the time before the local backend acknowledges.
func (s *Store) RecordListening(ctx context.Context, e store.ListeningEvent) error {
	if err := validateListening(e); err != nil {
		return err
	}
	s.listeningMu.Lock()
	defer s.listeningMu.Unlock()
	// Reject collisions before journaling them: a rejected request must never
	// poison recovery of an otherwise healthy profile.
	var started int64
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT played_at,recording_key FROM history WHERE event_id=?`, e.ID).Scan(&started, &key)
	artist := ""
	if len(e.Track.Artists) > 0 {
		artist = identity.Normalize(e.Track.Artists[0])
	}
	if err == nil && (started != e.StartedAtMs || key != artist+"|"+identity.Normalize(e.Track.Title)) {
		return errors.New("идентификатор события уже используется")
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var previous string
	err = s.db.QueryRowContext(ctx, `SELECT payload FROM listening_outbox WHERE event_id=?`, e.ID).Scan(&previous)
	if err == nil {
		var pending store.ListeningEvent
		if json.Unmarshal([]byte(previous), &pending) != nil {
			return errors.New("повреждён ожидающий checkpoint")
		}
		if pending.Sequence > e.Sequence {
			e.State = pending.State
			e.Sequence = pending.Sequence
			e.EndReason = pending.EndReason
		}
		if pending.Origin != "" && pending.Origin != "unknown" {
			e.Origin = pending.Origin
		}
		if pending.RequestID != "" {
			e.RequestID = pending.RequestID
		}
		e.HeardMs = max(e.HeardMs, pending.HeardMs)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `INSERT INTO listening_outbox(event_id,payload) VALUES(?,?) ON CONFLICT(event_id) DO UPDATE SET payload=excluded.payload`, e.ID, string(raw)); err != nil {
		return err
	}
	if err = s.applyListening(ctx, e); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM listening_outbox WHERE event_id=?`, e.ID)
	return err
}

func (s *Store) recoverListening(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM listening_outbox`)
	if err != nil {
		return err
	}
	pending := []store.ListeningEvent{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		var e store.ListeningEvent
		if err = json.Unmarshal([]byte(raw), &e); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, e := range pending {
		if e.State == "playing" || e.State == "paused" {
			e.State = "interrupted"
			e.EndReason = "recovered"
			e.Sequence++
		}
		if err = s.applyListening(ctx, e); err != nil {
			return err
		}
		if _, err = s.db.ExecContext(ctx, `DELETE FROM listening_outbox WHERE event_id=?`, e.ID); err != nil {
			return err
		}
	}
	// No wall-clock time after the last checkpoint is invented on restart.
	_, err = s.db.ExecContext(ctx, `UPDATE history SET listen_state='interrupted',end_reason='recovered' WHERE event_id IS NOT NULL AND listen_state IN ('playing','paused')`)
	return err
}
