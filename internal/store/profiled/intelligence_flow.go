package profiled

import (
	"Cryon2/internal/intelligence"
	"context"
)

func (s *Store) UpdateDJFlow(c context.Context, id string, f *intelligence.Flow) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.(intelligence.FlowRepository).UpdateDJFlow(c, id, f)
}
