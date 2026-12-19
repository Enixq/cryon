package profiled

import (
	"context"

	"Cryon2/internal/store"
)

func (s *Store) RecordRecommendationImpressions(ctx context.Context, rows []store.RecommendationImpression) error {
	return s.With(func(current store.Store) error {
		if recorder, ok := current.(store.RecommendationImpressionStore); ok {
			return recorder.RecordRecommendationImpressions(ctx, rows)
		}
		return nil
	})
}

func (s *Store) RecordRecommendationInteractions(ctx context.Context, rows []store.RecommendationInteraction) error {
	return s.With(func(current store.Store) error {
		if recorder, ok := current.(store.RecommendationInteractionStore); ok {
			return recorder.RecordRecommendationInteractions(ctx, rows)
		}
		return nil
	})
}

func (s *Store) ListRecommendationInteractions(ctx context.Context, requestID string, limit int) ([]store.RecommendationInteraction, error) {
	var out []store.RecommendationInteraction
	err := s.With(func(current store.Store) error {
		if reader, ok := current.(store.RecommendationInteractionQueryStore); ok {
			var err error
			out, err = reader.ListRecommendationInteractions(ctx, requestID, limit)
			return err
		}
		return nil
	})
	return out, err
}
