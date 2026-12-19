package store

import (
	"Cryon2/internal/domain"
	"context"
)

// FavoriteBehaviorStore commits a favorite mutation and its behavior journal in
// the same database transaction. update must be pure and must not reenter Store.
// A committed mutation always has a durable event; there is no pending delivery
// to lose on restart. Duplicate favorite mutations do not create new events.
type FavoriteBehaviorStore interface {
	FavoriteWithBehavior(context.Context, domain.Track, bool, func(map[string]string, domain.Track, bool) (map[string]string, error)) error
}

type AtomicSettingStore interface {
	SettingUpdate(context.Context, string, func(string) (string, error)) error
}
