package recommendations

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
)

type djVersionResolutionKey struct{}

// WithDJVersionResolution keeps graph metadata independent of playback search.
// Only a coordinator with a subsequent version resolver may use this context;
// ordinary radio continues to resolve graph results through its existing path.
func WithDJVersionResolution(ctx context.Context) context.Context {
	return context.WithValue(ctx, djVersionResolutionKey{}, true)
}

// PrepareDJPool enforces identity, blocks and playback shape only. Musical
// preference, recent history and artist diversity belong to the final selector.
func (e *Engine) PrepareDJPool(ctx context.Context, tracks, exclude []domain.Track, limit int) []domain.Track {
	excluded := &identity.RecordingIndex{}
	for _, t := range exclude {
		excluded.Add(t)
	}
	out := []domain.Track{}
	selectedWorks := &identity.WorkIndex{}
	for _, group := range musicalGroups(e.Allowed(ctx, tracks)) {
		prefs := identity.Preferences{}
		if e.djPlaybackPreferences != nil {
			prefs = e.djPlaybackPreferences()
		}
		if e.discovery != nil {
			prefs.DisabledSources = nil
			for i := range group.Candidates {
				group.Candidates[i].Availability = true
			}
		}
		for _, c := range identity.RankCandidates(group.Candidates, prefs) {
			t := c.Track
			if excluded.Contains(t) || (e.discovery == nil && t.PlayableKind != "" && t.PlayableKind != domain.PlayableStream) {
				continue
			}
			if e.discovery != nil {
				t, _ = recordingReleaseMetadata(t, group.Candidates)
				for _, pc := range group.Candidates {
					t.DiscoverySources = appendUnique(t.DiscoverySources, pc.Track.DiscoverySources...)
				}
			}
			if selectedWorks.Contains(t) {
				continue
			}
			selectedWorks.Add(t)
			out = append(out, t)
			break
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

// Resolution is identity matching, not a second recommendation engine. Keep
// familiar artists, played tracks and multiple tracks by the same artist so DJ
// can evaluate them with the complete current context.
func (e *Engine) resolveDJMetadata(ctx context.Context, metadata []scoredCand, limit int) []domain.Track {
	if deferred, _ := ctx.Value(djVersionResolutionKey{}).(bool); deferred {
		out := []domain.Track{}
		for _, c := range metadata {
			if c.artist == "" || c.title == "" {
				continue
			}
			hash := sha256.Sum256([]byte(identity.Normalize(c.artist) + "|" + identity.Normalize(c.title)))
			out = append(out, domain.Track{ID: fmt.Sprintf("metadata:%x", hash[:12]), Title: c.title, Artists: []string{c.artist}, PlayableKind: domain.PlayableStream})
			if len(out) >= limit {
				break
			}
		}
		return e.PrepareDJPool(ctx, out, nil, limit)
	}
	if e.search == nil {
		return nil
	}
	if len(metadata) > max(40, limit*4) {
		metadata = metadata[:max(40, limit*4)]
	}
	out := []domain.Track{}
	for start := 0; start < len(metadata) && ctx.Err() == nil && len(out) < limit; start += searchConcurrency {
		end := min(len(metadata), start+searchConcurrency)
		rows := make([][]domain.Track, end-start)
		var wg sync.WaitGroup
		for i, c := range metadata[start:end] {
			wg.Add(1)
			go func(i int, c scoredCand) {
				defer wg.Done()
				found, _ := e.search(ctx, c.artist+" "+c.title)
				for _, t := range found {
					if domain.SameRecording(t, c.artist, c.title) {
						rows[i] = append(rows[i], t)
					}
				}
			}(i, c)
		}
		wg.Wait()
		for _, row := range rows {
			out = append(out, row...)
		}
	}
	return e.PrepareDJPool(ctx, out, nil, limit)
}

// DJ graph expansion yields each resolved artist immediately instead of waiting
// for both graph hops, all tag lookups and every top-track request.
func (e *Engine) discoveryDJPool(ctx context.Context, limit int) []domain.Track {
	if !e.OnlineAvailable() || limit <= 0 {
		return nil
	}
	profile := e.CollectionProfile(ctx, time.Now())
	seeds := []artistWeight{}
	for _, name := range profile.SeedArtists(16) {
		seeds = append(seeds, artistWeight{name: name, weight: profile.Artists[identity.Normalize(name)]})
	}
	if len(seeds) > max(3, (limit+7)/8) {
		seeds = seeds[:max(3, (limit+7)/8)]
	}
	neighborLimit := max(2, (limit+max(1, len(seeds))*4-1)/(max(1, len(seeds))*4))
	trackLimit := max(2, (limit+max(1, len(seeds))*neighborLimit-1)/(max(1, len(seeds))*neighborLimit))
	results := make(chan []domain.Track, len(seeds)*neighborLimit)
	done := make(chan struct{})
	var workers sync.WaitGroup
	for _, seed := range seeds {
		workers.Add(1)
		go func(seed artistWeight) {
			defer workers.Done()
			artists := e.similarArtistsCached(ctx, seed.name, neighborLimit)
			if len(artists) > neighborLimit {
				artists = artists[:neighborLimit]
			}
			for artistRank, artist := range artists {
				if ctx.Err() != nil {
					return
				}
				tracks := e.topTracksCached(ctx, artist.Name, trackLimit)
				metadata := []scoredCand{}
				for i, t := range tracks {
					if i >= trackLimit {
						break
					}
					metadata = append(metadata, scoredCand{artist: t.Artist, title: t.Name, score: 1})
				}
				resolved := e.resolveDJMetadata(ctx, metadata, trackLimit)
				for trackRank, track := range resolved {
					recordMusicalOrigin(ctx, track, "artist:"+seed.name+" -> "+artist.Name, retrievalStrength(artistRank)*retrievalStrength(trackRank), seed.name)
				}
				results <- resolved
			}
		}(seed)
	}
	go func() { workers.Wait(); close(done) }()
	out := []domain.Track{}
	for {
		select {
		case rows := <-results:
			out = append(out, rows...)
		case <-done:
			for {
				select {
				case rows := <-results:
					out = append(out, rows...)
				default:
					return e.PrepareDJPool(ctx, out, nil, limit)
				}
			}
		case <-ctx.Done():
			return e.PrepareDJPool(ctx, out, nil, limit)
		}
	}
}
