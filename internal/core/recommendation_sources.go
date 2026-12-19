package core

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/store"
)

func (a *App) changeFavorite(t domain.Track, added bool) error {
	_, err := a.changeFavoriteRating(a.ctx, t, added, nil)
	return err
}

// RateRecommendation is the shared native/Wails operation: rating, favorite,
// sync outboxes and behavior journal either all commit or all roll back.
func (a *App) RateRecommendation(t domain.Track, score int) (map[string]int, error) {
	return a.rateRecommendationContext(a.ctx, t, score)
}
func (a *App) rateRecommendationContext(ctx context.Context, t domain.Track, score int) (map[string]int, error) {
	if score < -1 || score > 1 {
		return nil, fmt.Errorf("некорректная оценка")
	}
	return a.changeFavoriteRating(ctx, t, score == 1, &score)
}
func (a *App) changeFavoriteRating(ctx context.Context, t domain.Track, added bool, score *int) (map[string]int, error) {
	atomic, ok := a.store.(store.FavoriteBehaviorStore)
	if !ok {
		return nil, fmt.Errorf("хранилище не поддерживает атомарное изменение избранного")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var state map[string]int
	a.dj.Lock()
	err := atomic.FavoriteWithBehavior(ctx, t, added, func(values map[string]string, stored domain.Track, changed bool) (map[string]string, error) {
		next := map[string]string{}
		// Validate before mutation even if this delivery is a no-op.
		raw := values["intelligence.private.reactions"]
		var rows []djReaction
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &rows); err != nil {
				return nil, fmt.Errorf("повреждён журнал поведения: %w", err)
			}
		}
		if changed {
			kind := intelligence.FeedbackFavoriteRemoved
			if added {
				kind = intelligence.FeedbackFavoriteAdded
			}
			event := intelligence.FeedbackEvent{ID: djID(), TrackID: djTrackID(stored), Kind: kind, At: time.Now().UTC(), RecommendationID: t.RecommendationID}
			journal, err := appendReactionJSON(raw, djReaction{Event: event, Track: djSummary(stored)})
			if err != nil {
				return nil, err
			}
			next["intelligence.private.reactions"] = journal
		}
		if score != nil {
			updated, scores, err := recommendations.UpdateFeedbackJSON(values["reco.feedback"], t, *score)
			if err != nil {
				return nil, err
			}
			state = scores
			next["reco.feedback"] = updated
			if *score == 0 && updated != values["reco.feedback"] {
				journal := raw
				if next["intelligence.private.reactions"] != "" {
					journal = next["intelligence.private.reactions"]
				}
				event := intelligence.FeedbackEvent{ID: djID(), TrackID: djTrackID(t), Kind: intelligence.FeedbackUnlike, At: time.Now().UTC()}
				journal, err = appendReactionJSON(journal, djReaction{Event: event, Track: djSummary(t)})
				if err != nil {
					return nil, err
				}
				next["intelligence.private.reactions"] = journal
			}
		}
		return next, nil
	})
	a.dj.Unlock()
	if err != nil {
		return nil, err
	}
	if t.RecommendationID != "" && score != nil && *score != 0 {
		status := "liked"
		if *score < 0 {
			status = "disliked"
		}
		_ = a.recordRecommendationInteraction(ctx, store.RecommendationInteraction{
			EventID: djID() + ":" + status, RequestID: t.RecommendationID,
			RecordingID: recommendationRecordingID(t), SourceID: string(t.Service) + ":" + t.ID,
			Origin: "recommendation", Status: status, Reason: "user_feedback", AtMs: time.Now().UnixMilli(),
		})
	}
	if a.platform != nil {
		a.platform.Emit(favoritesChangedEvent)
		if score != nil {
			a.platform.Emit(recoChangedEvent)
		}
	}
	return state, nil
}

func (a *App) newReleaseSources(ctx context.Context, limit int) []recommendations.CandidateSource {
	seeds := a.reco.CollectionProfile(ctx, time.Now()).SeedArtists(max(16, limit))
	return a.newReleaseSourcesForSeeds(ctx, limit, seeds)
}
func (a *App) newReleaseSourcesForSeeds(ctx context.Context, limit int, seeds []string) []recommendations.CandidateSource {
	sources := []recommendations.CandidateSource{}
	for _, svc := range a.registry {
		if !a.discoveryPolicy(ctx)[string(svc.ID())] {
			continue
		}
		provider, canGlobal := svc.(domain.NewReleaser)
		artistProvider, canArtist := svc.(domain.ArtistReleaser)
		if !canGlobal && !canArtist {
			continue
		}
		name := string(svc.ID()) + "_releases"
		sources = append(sources, recommendations.CandidateSource{Name: name, Provider: string(svc.ID()), Function: "releases", Fetch: func(ctx context.Context, page int, b *recommendations.RequestBudget) (recommendations.CandidatePage, error) {
			if !b.Take() {
				return recommendations.CandidatePage{}, fmt.Errorf("request budget exhausted")
			}
			var rows []domain.Track
			var err error
			more := false
			anchor := []string{}
			if canArtist && len(seeds) > 0 {
				if page >= len(seeds) {
					return recommendations.CandidatePage{}, nil
				}
				rows, err = artistProvider.ArtistNewReleases(ctx, seeds[page], max(6, limit/2))
				more = page+1 < len(seeds)
				anchor = []string{seeds[page]}
			} else if canGlobal && page == 0 {
				rows, err = provider.NewReleases(ctx, limit*3)
			} else {
				return recommendations.CandidatePage{}, nil
			}
			out := []recommendations.Candidate{}
			graph := 0.0
			if len(anchor) > 0 {
				graph = .7
			}
			for _, t := range rows {
				out = append(out, recommendations.Candidate{Track: t, Origins: []string{name}, AnchorArtists: anchor, Graph: graph})
			}
			return recommendations.CandidatePage{Candidates: out, More: more}, err
		}})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })
	return sources
}

func (a *App) generateNewReleases(limit int) ([]domain.Track, error) {
	return a.generateNewReleasesContext(a.ctx, limit)
}
func (a *App) generateNewReleasesContext(parent context.Context, limit int) ([]domain.Track, error) {
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if a.reco == nil {
		return []domain.Track{}, nil
	}
	if limit <= 0 {
		limit = 40
	}
	limit = min(limit, 100)
	if parent == nil {
		parent = context.Background()
	}
	result, err := a.reco.Generate(parent, recommendations.CollectionRadar, limit, a.newReleaseSources(parent, limit)...)
	return result.Tracks, err
}
