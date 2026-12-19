package sqlite

import (
	"context"
	"time"

	"Cryon2/internal/store"
)

func (s *Store) RecordRecommendationImpressions(ctx context.Context, rows []store.RecommendationImpression) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, row := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO recommendation_impressions
			(request_id, position, recording_id, source_id, scenario, engine_version, served_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, row.RequestID, row.Position, row.RecordingID, row.SourceID, row.Scenario, row.EngineVersion, row.ServedAtMs); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recommendation_impressions WHERE served_at < ?`, time.Now().Add(-90*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordRecommendationInteractions(ctx context.Context, rows []store.RecommendationInteraction) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, row := range rows {
		if row.EventID == "" || row.RequestID == "" || row.RecordingID == "" || row.Status == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO recommendation_interactions
			(event_id, request_id, position, recording_id, source_id, scenario, engine_version,
			 origin, status, session_id, playback_id, reason, at_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.EventID, row.RequestID, row.Position, row.RecordingID, row.SourceID,
			row.Scenario, row.EngineVersion, row.Origin, row.Status, row.SessionID,
			row.PlaybackID, row.Reason, row.AtMs); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recommendation_interactions WHERE at_ms < ?`, time.Now().Add(-90*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListRecommendationInteractions(ctx context.Context, requestID string, limit int) ([]store.RecommendationInteraction, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx, `SELECT event_id, request_id, position, recording_id, source_id,
		scenario, engine_version, origin, status, session_id, playback_id, reason, at_ms
		FROM recommendation_interactions WHERE request_id=? ORDER BY position, at_ms, event_id LIMIT ?`, requestID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.RecommendationInteraction{}
	for rows.Next() {
		var row store.RecommendationInteraction
		if err := rows.Scan(&row.EventID, &row.RequestID, &row.Position, &row.RecordingID, &row.SourceID,
			&row.Scenario, &row.EngineVersion, &row.Origin, &row.Status, &row.SessionID,
			&row.PlaybackID, &row.Reason, &row.AtMs); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
