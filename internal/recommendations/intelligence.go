package recommendations

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
)

// DJChannels reports only capabilities backed by this instance.
func (e *Engine) SetDJSourceSearch(sources func() []string, search func(context.Context, string, string) ([]domain.Track, error)) {
	e.djSources, e.djSearch = sources, search
}

func (e *Engine) DJChannels() []intelligence.ChannelBudget {
	if e.discovery != nil {
		return []intelligence.ChannelBudget{{Channel: intelligence.Channel{Provider: "cryon", Capability: "discovery"}, MaxCandidates: 160}, {Channel: intelligence.Channel{Provider: "cryon", Capability: "library"}, MaxCandidates: 40}}
	}
	out := []intelligence.ChannelBudget{{Channel: intelligence.Channel{Provider: "cryon", Capability: "discovery"}, MaxCandidates: 40}}
	if e.trackSimilar != nil && e.favFn != nil && (e.trackSimilarAvailable == nil || e.trackSimilarAvailable()) {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "cryon", Capability: "taste_neighbors"}, MaxCandidates: 20})
	}
	if e.histFn != nil && e.trackSimilar != nil && (e.trackSimilarAvailable == nil || e.trackSimilarAvailable()) {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "cryon", Capability: "history_neighbors"}, MaxCandidates: 20})
	}
	if e.favFn != nil || e.histFn != nil {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "cryon", Capability: "library"}, MaxCandidates: 20})
	}
	if e.search != nil {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "cryon", Capability: "catalog_search"}, MaxCandidates: 20})
	}
	if e.djSources != nil && e.djSearch != nil {
		for _, source := range e.djSources() {
			out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: source, Capability: "catalog_search"}, MaxCandidates: 20})
		}
	}
	if e.lastfm.Available() {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "lastfm", Capability: "similar_tracks"}, MaxCandidates: 20})
	}
	if e.deezer != nil && e.deezer.Available() {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "deezer", Capability: "artist_tracks"}, MaxCandidates: 20})
	}
	if e.trackSimilar != nil && (e.trackSimilarAvailable == nil || e.trackSimilarAvailable()) {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "yandex", Capability: "similar_tracks"}, MaxCandidates: 20})
	}
	if e.audioMuseAvailable() {
		out = append(out, intelligence.ChannelBudget{Channel: intelligence.Channel{Provider: "audiomuse", Capability: "similar_tracks"}, MaxCandidates: 20})
	}
	return out
}

// ExecuteDJStep uses the existing resolvers; the AI never receives a service
// client or playback handle. Query is plain metadata, never a URL or command.
func (e *Engine) ExecuteDJStep(ctx context.Context, step intelligence.SearchStep, seed domain.Track) ([]domain.Track, error) {
	var tracks []domain.Track
	var err error
	if step.Channel.Provider != "cryon" && step.Channel.Capability == "catalog_search" && e.djSearch != nil {
		if strings.Contains(step.Query, "://") {
			return nil, nil
		}
		tracks, err = e.djSearch(ctx, step.Channel.Provider, step.Query)
	} else {
		switch step.Channel {
		case (intelligence.Channel{Provider: "cryon", Capability: "library"}):
			if e.favFn != nil {
				tracks, err = e.favFn(ctx)
			}
			if e.histFn != nil {
				if rows, fetchErr := e.histFn(ctx, 100); fetchErr == nil {
					for _, row := range rows {
						tracks = append(tracks, row.Track)
					}
				}
			}
			if e.localFn != nil {
				if rows, fetchErr := e.localFn(ctx); fetchErr == nil {
					for _, row := range rows {
						tracks = append(tracks, domain.Track{ID: row.ID, Service: domain.ServiceLocal, Title: row.Title, Artists: row.Artists, Album: row.Album, PlayableKind: domain.PlayableStream})
					}
				}
			}
		case (intelligence.Channel{Provider: "cryon", Capability: "discovery"}):
			// Only graph-derived candidates belong to this channel. AutoMix's
			// fallback searches favorite names and cannot supply graph evidence.
			if e.discovery != nil {
				tracks = e.independentDJPool(ctx, step.Limit)
			} else {
				tracks = e.discoveryDJPool(ctx, step.Limit)
			}
		case (intelligence.Channel{Provider: "cryon", Capability: "taste_neighbors"}):
			tracks = e.tasteNeighbors(ctx, step.Limit)
		case (intelligence.Channel{Provider: "cryon", Capability: "history_neighbors"}):
			tracks = e.historyNeighbors(ctx, step.Limit)
		case (intelligence.Channel{Provider: "cryon", Capability: "catalog_search"}):
			if strings.Contains(step.Query, "://") {
				return nil, nil
			}
			tracks, err = e.search(ctx, step.Query)
		case (intelligence.Channel{Provider: "lastfm", Capability: "similar_tracks"}):
			artist := ""
			if len(seed.Artists) > 0 {
				artist = seed.Artists[0]
			}
			metadata, fetchErr := e.lastfm.SimilarTracks(ctx, artist, seed.Title, step.Limit)
			err = fetchErr
			candidates := []scoredCand{}
			for _, t := range metadata {
				candidates = append(candidates, scoredCand{artist: t.Artist, title: t.Name, score: 1})
			}
			tracks = e.resolveDJMetadata(ctx, candidates, step.Limit)
		case (intelligence.Channel{Provider: "deezer", Capability: "artist_tracks"}):
			got, fetchErr := e.deezer.TopArtistTracks(ctx, step.Query, step.Limit)
			err = fetchErr
			metadata := deezerTracksToLastfm(got)
			candidates := []scoredCand{}
			for _, t := range metadata {
				candidates = append(candidates, scoredCand{artist: t.Artist, title: t.Name, score: 1})
			}
			tracks = e.resolveDJMetadata(ctx, candidates, step.Limit)
		case (intelligence.Channel{Provider: "yandex", Capability: "similar_tracks"}):
			if e.trackSimilar != nil {
				tracks, err = e.trackSimilar(ctx, seed)
				for rank, t := range tracks {
					recordOrigin(ctx, t, seed, rank)
				}
			}
		case (intelligence.Channel{Provider: "audiomuse", Capability: "similar_tracks"}):
			tracks, err = e.audioMuseTracks(ctx, seed, step.Limit)
		}
	}
	tracks = e.Allowed(ctx, tracks)
	filtered := []domain.Track{}
	for _, t := range balanceDJSources(tracks) {
		if e.discovery != nil || t.PlayableKind == "" || t.PlayableKind == domain.PlayableStream {
			filtered = append(filtered, t)
		}
	}
	if e.discovery == nil && len(filtered) > step.Limit {
		filtered = filtered[:step.Limit]
	}
	return filtered, err
}

// Independent bounded requests: slow graph expansion cannot starve playable
// neighbors of actual favorites. Never use generic catalog text search here.
func (e *Engine) tasteNeighbors(ctx context.Context, limit int) []domain.Track {
	if e.favFn == nil || e.trackSimilar == nil {
		return nil
	}
	seeds := e.CollectionProfile(ctx, time.Now()).SeedTracks(6)
	rows := make([][]domain.Track, len(seeds))
	var wg sync.WaitGroup
	for i, seed := range seeds {
		wg.Add(1)
		go func(i int, seed domain.Track) {
			defer wg.Done()
			child, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			rows[i], _ = e.trackSimilar(child, seed)
			for rank, t := range rows[i] {
				recordOrigin(ctx, t, seed, rank)
			}
		}(i, seed)
	}
	wg.Wait()
	out := []domain.Track{}
	for _, row := range rows {
		out = append(out, row...)
	}
	return e.PrepareDJPool(ctx, out, nil, limit)
}

// Prevent the first catalog in aggregated search from consuming the whole budget.
func balanceDJSources(tracks []domain.Track) []domain.Track {
	groups := map[domain.ServiceID][]domain.Track{}
	order := []domain.ServiceID{}
	for _, track := range tracks {
		if _, exists := groups[track.Service]; !exists {
			order = append(order, track.Service)
		}
		groups[track.Service] = append(groups[track.Service], track)
	}
	out := make([]domain.Track, 0, len(tracks))
	for index := 0; len(out) < len(tracks); index++ {
		for _, source := range order {
			if index < len(groups[source]) {
				out = append(out, groups[source][index])
			}
		}
	}
	return out
}

func (e *Engine) SetDJPlaybackPreferences(fn func() identity.Preferences) {
	e.djPlaybackPreferences = fn
}

func (e *Engine) FinalizeDJ(ctx context.Context, tracks []domain.Track, exclude []domain.Track, limit int) []domain.Track {
	excluded := &identity.RecordingIndex{}
	for _, t := range exclude {
		excluded.Add(t)
	}
	selected := &identity.RecordingIndex{}
	selectedWorks := &identity.WorkIndex{}
	out := []domain.Track{}
	for _, group := range musicalGroups(e.Allowed(ctx, tracks)) {
		if len(group.Candidates) == 0 {
			continue
		}
		// Musical order belongs to the model/engine; source choice reuses playback preferences.
		preferences := identity.Preferences{}
		if e.djPlaybackPreferences != nil {
			preferences = e.djPlaybackPreferences()
		}
		var picked *domain.Track
		for _, candidate := range identity.RankCandidates(group.Candidates, preferences) {
			t := candidate.Track
			if t.PlayableKind == "" || t.PlayableKind == domain.PlayableStream {
				picked = &t
				break
			}
		}
		if picked == nil {
			continue
		}
		t := *picked
		if excluded.Contains(t) || selected.Contains(t) || selectedWorks.Contains(t) {
			continue
		}
		selected.Add(t)
		selectedWorks.Add(t)
		out = append(out, t)
	}

	// Keep the coordinator's MMR order. Finalization is playback validation,
	// not another musical reranker.
	counts := map[string]int{}
	result := []domain.Track{}
	for _, t := range out {
		key := artistKey(t)
		if counts[key] >= artistCap {
			continue
		}
		if len(result) >= limit {
			break
		}
		counts[key]++
		result = append(result, t)
	}
	return result
}

// DJUnfamiliarArtists is an observable discovery proxy against the full local
// profile, not a claim that the user has never heard an artist elsewhere.
func (e *Engine) DJUnfamiliarArtists(ctx context.Context, tracks []domain.Track) []bool {
	known := familiar(e.buildTasteWindow(ctx, 10000, 730))
	result := make([]bool, len(tracks))
	for i, track := range tracks {
		key := artistKey(track)
		result[i] = key != "" && !known[key]
	}
	return result
}

// IntelligenceTaste exposes only compact metadata from the existing profile.
// Its revision changes when the exported content changes, not just on likes.
func (e *Engine) IntelligenceTaste(ctx context.Context) intelligence.TasteProfile {
	out := intelligence.TasteProfile{Artists: []string{}, Tags: []intelligence.WeightedTag{}, Preferences: []intelligence.ArtistPreference{}, Positive: []intelligence.TrackSummary{}, Negative: []intelligence.TrackSummary{}, BlockedArtists: []string{}}
	if e == nil {
		return out
	}
	profile := e.CollectionProfile(ctx, time.Now())
	out.Confidence = profile.Confidence
	if profile.Snapshot != nil {
		total := 0.0
		for _, interest := range profile.Snapshot.Interests {
			total += interest.Mass
		}
		for _, interest := range profile.Snapshot.Interests {
			track := interest.Anchor
			out.Interests = append(out.Interests, intelligence.TasteDirection{ID: interest.ID, Weight: interest.Mass / math.Max(total, 1), Anchor: intelligence.TrackSummary{ID: string(track.Service) + ":" + track.ID, Title: track.Title, Artists: track.Artists, Tags: append(append([]string{}, track.Tags...), track.Genre)}})
		}
	}
	for name, weight := range profile.NegativeArtists {
		out.NegativeArtists = append(out.NegativeArtists, intelligence.WeightedTag{Name: name, Weight: weight})
	}
	for name, weight := range profile.NegativeTags {
		out.NegativeTags = append(out.NegativeTags, intelligence.WeightedTag{Name: name, Weight: weight})
	}
	sort.Slice(out.NegativeArtists, func(i, j int) bool { return out.NegativeArtists[i].Name < out.NegativeArtists[j].Name })
	sort.Slice(out.NegativeTags, func(i, j int) bool { return out.NegativeTags[i].Name < out.NegativeTags[j].Name })

	for _, name := range profile.seeds[:min(100, len(profile.seeds))] {
		if len(out.Artists) < 20 {
			out.Artists = append(out.Artists, name)
		}
		out.Preferences = append(out.Preferences, intelligence.ArtistPreference{Name: name, Weight: math.Round(profile.Artists[identity.Normalize(name)]*1000) / 1000, Confidence: math.Round(profile.Confidence*1000) / 1000})
	}
	for name, weight := range profile.Tags {
		out.Tags = append(out.Tags, intelligence.WeightedTag{Name: name, Weight: math.Round(weight*1000) / 1000})
	}
	sort.Slice(out.Tags, func(i, j int) bool {
		if out.Tags[i].Weight == out.Tags[j].Weight {
			return out.Tags[i].Name < out.Tags[j].Name
		}
		return out.Tags[i].Weight > out.Tags[j].Weight
	})
	if len(out.Tags) > 30 {
		out.Tags = out.Tags[:30]
	}
	for name := range profile.blockedArtists {
		out.BlockedArtists = append(out.BlockedArtists, name)
	}
	sort.Strings(out.BlockedArtists)
	seen := map[string]bool{}
	for _, t := range profile.SeedTracks(12) {
		out.Positive = append(out.Positive, intelligence.TrackSummary{ID: string(t.Service) + ":" + t.ID, Title: t.Title, Artists: t.Artists, Album: t.Album, Tags: append(append([]string{}, t.Tags...), t.Genre), DurationMS: t.DurationMs, ISRC: t.ISRC})
	}
	for _, t := range profile.library {
		key := trackKey(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		summary := intelligence.TrackSummary{ID: string(t.Service) + ":" + t.ID, Title: t.Title, Artists: t.Artists, Album: t.Album, Tags: append(append([]string{}, t.Tags...), t.Genre), DurationMS: t.DurationMs}
		if profile.recordingBlocked(t) {
			if len(out.Negative) < 12 {
				out.Negative = append(out.Negative, summary)
			}
		}
	}
	raw, _ := json.Marshal(out)
	digest := sha256.Sum256(raw)
	out.Revision = binary.BigEndian.Uint64(digest[:8]) & ((1 << 52) - 1)
	return out
}
