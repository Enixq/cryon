package profiled

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"context"
	"fmt"
)

func (s *Store) FavoriteWithBehavior(ctx context.Context, t domain.Track, added bool, update func(map[string]string, domain.Track, bool) (map[string]string, error)) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	atomic, ok := s.current.(store.FavoriteBehaviorStore)
	if !ok {
		return fmt.Errorf("хранилище не поддерживает атомарное изменение избранного")
	}
	err := atomic.FavoriteWithBehavior(ctx, t, added, update)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}

func (s *Store) SettingUpdate(ctx context.Context, key string, update func(string) (string, error)) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	atomic, ok := s.current.(store.AtomicSettingStore)
	if !ok {
		return fmt.Errorf("хранилище не поддерживает атомарное изменение настройки")
	}
	err := atomic.SettingUpdate(ctx, key, update)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
