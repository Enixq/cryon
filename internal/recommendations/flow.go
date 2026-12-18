package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"context"
	"fmt"
	"strings"
	"time"
)

// GenerateFlow orchestrates the existing acquisition, identity, collection
// scoring, MMR and playback resolution stages. It introduces no second taste
// profile, search adapter or ranking engine.
func (e *Engine) GenerateFlow(ctx context.Context, f intelligence.Flow, limit int, extra ...CandidateSource) ([]domain.Track, error) {
	if f.Mode != "safe" && f.Mode != "boundaries" && f.Mode != "experiment" {
		return nil, fmt.Errorf("неизвестный режим открытий")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	now := time.Now()
	p := e.CollectionProfile(ctx, now)
	if f.Seed.ID != "" || len(f.Seed.Artists) > 0 {
		p.seedTracks = append([]domain.Track{f.Seed}, p.seedTracks...)
		p.seeds = append(f.Seed.Artists, p.seeds...)
		for _, artist := range f.Seed.Artists {
			p.Session[identity.Normalize(artist)] = 1
		}
		if f.Kind == "album" && f.Seed.Album != "" {
			p.Albums[albumKey(f.Seed)] = 1
		}
	}
	if len(f.Seeds) > 0 {
		p.seedTracks = append(f.Seeds, p.seedTracks...)
		for _, t := range f.Seeds {
			p.seeds = append(p.seeds, t.Artists...)
		}
	}
	if f.Genre != "" {
		p.Tags = map[string]float64{strings.ToLower(f.Genre): 1}
	}
	for _, t := range append(append([]domain.Track{}, f.Issued...), f.Excluded...) {
		p.blockedIndex.Add(t)
	}
	for _, a := range f.ExcludedArtists {
		p.blockedArtists[identity.Normalize(a)] = true
	}
	// Recent plays are a temporary window, not a permanent blacklist of favorites.
	hours := 24.0
	if f.AntiRepeat == "gentle" {
		hours = 6
	}
	if f.AntiRepeat == "strict" {
		hours = 7 * 24
	}
	if e.histFn != nil {
		rows, _ := e.histFn(ctx, 2000)
		for _, r := range rows {
			if now.Sub(time.UnixMilli(r.PlayedAtMs)).Hours() < hours {
				p.blockedIndex.Add(r.Track)
			}
		}
	}
	kind := CollectionDaily
	if f.Mode == "boundaries" {
		kind = CollectionPersonal
	}
	if f.Mode == "experiment" {
		kind = CollectionWeekly
	}
	limit = max(1, min(limit, 40))
	sources := append(e.collectionSources(p, kind, limit), extra...)
	b := newRequestBudget(96)
	acq, stop := context.WithTimeout(ctx, 12*time.Second)
	pool, _ := acquireUntil(acq, sources, b, limit*10, func(c Candidate) bool {
		return !p.recordingBlocked(c.Track) && !trackArtistBlocked(c.Track, p.blockedArtists)
	}, nil)
	stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d := newCollectionDiagnostic(kind, p, now)
	result := e.selectCollection(p, pool, min(80, limit*3), d, now)
	// Factual explanations only: graph provenance, overlapping tags or known
	// artists. Unknown metadata is allowed during cold start without a claim.
	for i := range result.Candidates {
		c := &result.Candidates[i]
		reason := ""
		if c.Graph > 0 && len(c.AnchorArtists) > 0 {
			reason = "Связь в каталоге с " + c.AnchorArtists[0]
		} else if knownTrackArtist(p, c.Track) {
			reason = "Знакомый исполнитель"
		} else {
			for _, tag := range append([]string{c.Track.Genre}, c.Track.Tags...) {
				if p.Tags[strings.ToLower(tag)] > 0 && tag != "" {
					reason = "Общий жанр: " + tag
					break
				}
			}
		}
		c.Track.RecommendationReason = reason
		result.Tracks[i].RecommendationReason = reason
	}
	tracks := result.Tracks
	if e.discovery != nil && e.discovery.Resolve != nil {
		tracks, _ = e.discovery.Resolve(ctx, result.Candidates, limit)
	}
	// Source alternatives must still respect session exclusions after resolution.
	fresh := []domain.Track{}
	index := &identity.RecordingIndex{}
	for _, t := range tracks {
		if p.recordingBlocked(t) || trackArtistBlocked(t, p.blockedArtists) || index.Contains(t) {
			continue
		}
		index.Add(t)
		fresh = append(fresh, t)
		if len(fresh) >= limit {
			break
		}
	}
	e.recordCollectionExposures(ctx, fresh, &d)
	return fresh, nil
}
