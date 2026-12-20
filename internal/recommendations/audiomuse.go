package recommendations

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
)

const audioMuseSimilarTTL = 12 * time.Hour

func (e *Engine) audioMuseAvailable() bool {
	return e != nil && e.audiomuse != nil && e.audiomuse.Available() && (e.streamingSearch != nil || e.search != nil)
}

func (e *Engine) radioSearch(ctx context.Context, query string) ([]domain.Track, error) {
	search := e.streamingSearch
	if search == nil {
		search = e.search
	}
	if search == nil {
		return nil, nil
	}
	return search(ctx, query)
}

func (e *Engine) audioMuseTracks(ctx context.Context, seed domain.Track, limit int) ([]domain.Track, error) {
	if !e.audioMuseAvailable() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 12
	}
	artist := firstTrackArtist(seed)
	if strings.TrimSpace(seed.Title) == "" || strings.TrimSpace(artist) == "" {
		return nil, fmt.Errorf("AudioMuse: у seed отсутствуют название или исполнитель")
	}
	cacheKey := fmt.Sprintf("audiomuse:similar:v1:%x", sha256.Sum256([]byte(trackKey(seed))))
	if e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, cacheKey); ok {
			var cached []domain.Track
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return streamingTracks(cached), nil
			}
		}
	}

	rows, err := e.audiomuse.SimilarByMetadata(ctx, seed.Title, artist, min(40, max(limit*2, 12)))
	if err != nil {
		return nil, err
	}
	result := make([]domain.Track, 0, min(limit, len(rows)))
	seen := map[string]bool{}
	for _, row := range rows {
		if len(result) >= limit || ctx.Err() != nil {
			break
		}
		query := strings.TrimSpace(row.Artist + " " + row.Title)
		found, searchErr := e.radioSearch(ctx, query)
		if searchErr != nil {
			err = searchErr
			continue
		}
		anchor := domain.Track{Title: row.Title, Artists: []string{row.Artist}, Album: row.Album}
		matching := make([]domain.Track, 0, len(found))
		for _, candidate := range found {
			if candidate.Service == domain.ServiceLocal || candidate.PlayableKind == domain.PlayableExternal {
				continue
			}
			if score, _ := identity.MatchRecording(anchor, candidate); score > 0 {
				matching = append(matching, candidate)
			}
		}
		candidate, ok := e.pickCandidate(matching)
		if !ok {
			continue
		}
		key := trackKey(candidate)
		if seen[key] || key == trackKey(seed) {
			continue
		}
		seen[key] = true
		candidate.DiscoverySources = appendUnique(candidate.DiscoverySources, "audiomuse")
		candidate.RecommendationReason = "AudioMuse: звуковое сходство"
		result = append(result, candidate)
	}
	if len(result) > 0 && e.store != nil {
		if raw, marshalErr := json.Marshal(result); marshalErr == nil {
			_ = e.store.RecoCacheSet(ctx, cacheKey, string(raw), audioMuseSimilarTTL)
		}
	}
	return result, err
}

func streamingTracks(tracks []domain.Track) []domain.Track {
	filtered := make([]domain.Track, 0, len(tracks))
	for _, track := range tracks {
		if track.Service == domain.ServiceLocal || track.PlayableKind == domain.PlayableExternal {
			continue
		}
		filtered = append(filtered, track)
	}
	return filtered
}
