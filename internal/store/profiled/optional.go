package profiled

import (
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
	"Cryon2/internal/store/sqlite"
	"context"
)

func (s *Store) CreateDJSession(ctx context.Context, profile intelligence.SessionProfile) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).CreateDJSession(ctx, profile)
}
func (s *Store) DJSession(ctx context.Context, id string) (intelligence.SessionProfile, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).DJSession(ctx, id)
}
func (s *Store) RecordDJFeedback(ctx context.Context, event intelligence.FeedbackEvent) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).RecordDJFeedback(ctx, event)
}
func (s *Store) SaveDJPlan(ctx context.Context, sessionID, planID string, search intelligence.SearchPlan, selection intelligence.SelectionPlan) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).SaveDJPlan(ctx, sessionID, planID, search, selection)
}
func (s *Store) DJDirections(ctx context.Context, sessionID string) ([]intelligence.Direction, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).DJDirections(ctx, sessionID)
}
func (s *Store) DJMetrics(ctx context.Context) (map[string]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).DJMetrics(ctx)
}
func (s *Store) DJFeedback(ctx context.Context, sessionID string, limit int) ([]intelligence.FeedbackEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).DJFeedback(ctx, sessionID, limit)
}
func (s *Store) EndDJSession(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).EndDJSession(ctx, id)
}
func (s *Store) SaveDJCandidates(ctx context.Context, sessionID, planID string, candidates []intelligence.Candidate) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).SaveDJCandidates(ctx, sessionID, planID, candidates)
}
func (s *Store) DJCandidates(ctx context.Context, sessionID, planID string) ([]intelligence.Candidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).DJCandidates(ctx, sessionID, planID)
}
func (s *Store) LibrarySyncSnapshot(ctx context.Context) ([]store.LibraryEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).LibrarySyncSnapshot(ctx)
}
func (s *Store) LibrarySyncMerge(ctx context.Context, entries []store.LibraryEntry) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).LibrarySyncMerge(ctx, entries)
}
func (s *Store) AcquireJobWorker(ctx context.Context) (func(), bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).AcquireJobWorker(ctx)
}

func (s *Store) RecordDJFeedbackWithBehavior(ctx context.Context, event intelligence.FeedbackEvent, update func(string, intelligence.TrackSummary) (string, error)) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(*sqlite.Store).RecordDJFeedbackWithBehavior(ctx, event, update)
}
