package profiled

import (
	"Cryon2/internal/store"
	"context"
)

func (s *Store) RecordListening(c context.Context, e store.ListeningEvent) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).RecordListening(c, e)
}
func (s *Store) ListeningHistory(c context.Context, f store.HistoryFilter) ([]store.ListeningRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).ListeningHistory(c, f)
}
func (s *Store) ListeningStats(c context.Context, f store.HistoryFilter, o int) (store.ListeningStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).ListeningStats(c, f, o)
}
func (s *Store) SmartCollections(c context.Context) ([]store.SmartCollection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).SmartCollections(c)
}
func (s *Store) SaveSmartCollection(c context.Context, d store.SmartCollection) (store.SmartCollection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).SaveSmartCollection(c, d)
}
func (s *Store) DeleteSmartCollection(c context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).DeleteSmartCollection(c, id)
}
func (s *Store) EvaluateSmartCollection(c context.Context, d store.SmartCollection) (store.SmartResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(store.ListeningStore).EvaluateSmartCollection(c, d)
}
