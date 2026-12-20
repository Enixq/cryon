package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
	"github.com/google/uuid"
)

type CollectionKind string

const (
	CollectionDaily    CollectionKind = "daily"
	CollectionPersonal CollectionKind = "personal"
	CollectionWeekly   CollectionKind = "weekly"
	CollectionRadar    CollectionKind = "radar"
)

type CollectionDiagnostic struct {
	CandidateTrace     []CandidateTrace `json:"candidateTrace,omitempty"`
	TraceOmitted       int              `json:"traceOmitted,omitempty"`
	traceEnabled       bool
	EngineVersion      string                      `json:"engineVersion,omitempty"`
	OriginalDiagnostic *CollectionDiagnostic       `json:"originalDiagnostic,omitempty"`
	Retained           int                         `json:"retained,omitempty"`
	CacheHit           bool                        `json:"cacheHit,omitempty"`
	CacheReads         int                         `json:"cacheReads,omitempty"`
	LastReadAt         time.Time                   `json:"lastReadAt,omitempty"`
	ID                 string                      `json:"id"`
	Kind               CollectionKind              `json:"kind"`
	Strategy           string                      `json:"strategy"`
	Sources            []SourceDiagnostic          `json:"sources"`
	PlaybackSources    []SourceDiagnostic          `json:"playbackSources,omitempty"`
	Raw                int                         `json:"raw"`
	Normalized         int                         `json:"normalized"`
	Duplicates         int                         `json:"duplicates"`
	Excluded           map[string]int              `json:"excluded"`
	Ranked             int                         `json:"ranked"`
	Final              int                         `json:"final"`
	Requests           int64                       `json:"requests"`
	RequestLimit       int                         `json:"requestLimit"`
	CandidateTarget    int                         `json:"candidateTarget"`
	Confidence         float64                     `json:"confidence"`
	Evidence           int                         `json:"evidence"`
	Seeds              []intelligence.TrackSummary `json:"seeds,omitempty"`
	SeedArtists        []string                    `json:"seedArtists,omitempty"`
	StageMS            map[string]int64            `json:"stageMs"`
	StageCounts        map[string]int              `json:"stageCounts,omitempty"`
	StageUnique        map[string]int              `json:"stageUnique,omitempty"`
	Warnings           []string                    `json:"warnings,omitempty"`
	EmptyReason        string                      `json:"emptyReason,omitempty"`
	AIUsed             bool                        `json:"aiUsed"`
	At                 time.Time                   `json:"at"`
}
type CollectionResult struct {
	Tracks     []domain.Track       `json:"tracks"`
	Candidates []Candidate          `json:"candidates"`
	Diagnostic CollectionDiagnostic `json:"diagnostic"`
}

// Generate is the shared Windows/Android entry point. Acquisition, musical
// scoring and set selection have separate contracts and diagnostics.
func (e *Engine) Generate(ctx context.Context, kind CollectionKind, limit int, extraSources ...CandidateSource) (CollectionResult, error) {
	if err := ctx.Err(); err != nil {
		return CollectionResult{}, err
	}
	requestContext := ctx
	if kind != CollectionDaily && kind != CollectionPersonal && kind != CollectionWeekly && kind != CollectionRadar {
		return CollectionResult{}, fmt.Errorf("неизвестная стратегия подборки: %s", kind)
	}
	limit = min(100, max(1, limit))
	timeout := 12 * time.Second
	if e.discovery != nil {
		timeout = 35 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	e.collectionMu.Lock()
	if e.collectionSlots == nil {
		e.collectionSlots = make(chan struct{}, 2)
	}
	slots := e.collectionSlots
	e.collectionMu.Unlock()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return CollectionResult{}, ctx.Err()
	}
	start := time.Now()
	p := e.CollectionProfile(ctx, start)
	d := newCollectionDiagnostic(kind, p, start)
	d.StageMS["profile"] = time.Since(start).Milliseconds()
	// The daily collection is a dated edition. Listening does not drain it;
	// explicit exclusions are rechecked on every read. Its next edition uses
	// exposure penalties and a fresh candidate pool.
	var retained []domain.Track
	var retainedCandidates []Candidate
	var originalDiagnostic *CollectionDiagnostic
	cacheKey := fmt.Sprintf("collection:v3:%s:%s:%d:%s", kind, start.Format("2006-01-02"), limit, e.discoveryRevision(ctx))
	if p.Snapshot != nil {
		cacheKey += ":" + V2ModelVersion
	}
	if kind == CollectionDaily && e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, cacheKey); ok {
			var saved CollectionResult
			if json.Unmarshal([]byte(raw), &saved) == nil {
				valid := []domain.Track{}
				for _, t := range saved.Tracks {
					if !p.recordingBlocked(t) && !trackArtistBlocked(t, p.blockedArtists) {
						valid = append(valid, t)
					}
				}
				if len(valid) < len(saved.Tracks) {
					retained = valid
					retainedCandidates = saved.Candidates
					original := saved.Diagnostic
					if original.OriginalDiagnostic != nil {
						original = *original.OriginalDiagnostic
					}
					originalDiagnostic = &original
				} else if len(saved.Tracks) > 0 {
					saved.Tracks = valid[:min(limit, len(valid))]
					d = saved.Diagnostic
					d.CacheHit = true
					d.CacheReads++
					d.LastReadAt = start
					d.Final = len(saved.Tracks)
					if d.Final == 0 {
						d.EmptyReason = "all_candidates_invalid_or_blocked"
					}
					saved.Diagnostic = d
					data, _ := json.Marshal(saved)
					if err := e.store.RecoCacheSet(ctx, cacheKey, string(data), 24*time.Hour); err != nil {
						d.Warnings = append(d.Warnings, "edition_cache_write_failed")
						saved.Diagnostic = d
					}
					if err := e.saveCollectionDiagnostic(ctx, d); err != nil {
						return saved, err
					}
					return saved, nil
				}
			}
		}
	}
	d.RequestLimit = min(240, max(24, limit*3))
	d.CandidateTarget = limit * 6
	b := newRequestBudget(d.RequestLimit)
	started := time.Now()
	allSources := e.collectionSources(p, kind, limit)
	if p.Snapshot != nil {
		allSources = append([]CandidateSource{e.v2CatalogSource(ctx, p, limit)}, allSources...)
	}
	if e.discovery == nil {
		allSources = append(allSources, extraSources...)
	}
	acquireCtx, stopAcquire := context.WithTimeout(ctx, 12*time.Second)
	pool, sources := acquireUntil(acquireCtx, allSources, b, d.CandidateTarget, nil, func(pool []Candidate) bool {
		probe := e.selectCollection(p, pool, limit, newCollectionDiagnostic(kind, p, start), start)
		return probe.Diagnostic.Ranked >= d.CandidateTarget && len(probe.Tracks) >= limit
	})
	stopAcquire()
	d.Sources = sources
	d.Requests = b.used.Load()
	d.StageMS["acquire"] = time.Since(started).Milliseconds()
	if err := requestContext.Err(); err != nil {
		return CollectionResult{}, err
	}
	// Persisted candidate pools are an explicit degraded-mode source. They are
	// filtered and rescored against the current profile, never returned blindly.
	poolKey := "collection:pool:v3:" + string(kind) + ":" + e.discoveryRevision(ctx)
	if p.Snapshot != nil {
		poolKey += ":" + V2ModelVersion
	}
	if e.store != nil {
		cacheCtx, stopCache := context.WithTimeout(requestContext, 2*time.Second)
		eligible := 0
		for _, c := range pool {
			if collectionEligible(p, c, kind, start) {
				eligible++
			}
		}
		if eligible < limit {
			if raw, ok := e.staleSettingPool(cacheCtx, poolKey); ok {
				for i := range raw {
					raw[i].Track.FromCache = true
				}
				pool = append(pool, raw...)
				d.Warnings = append(d.Warnings, "cached_candidates_used")
			}
		}
		if len(pool) > 0 {
			data, _ := json.Marshal(pool[:min(len(pool), limit*12)])
			if err := e.store.RecoCacheSet(cacheCtx, poolKey, string(data), 24*time.Hour); err != nil {
				d.Warnings = append(d.Warnings, "candidate_cache_write_failed")
			}
		}
		if p.Snapshot != nil {
			e.updateV2Catalog(cacheCtx, pool)
		}
		stopCache()
	}
	if requestContext.Err() != nil {
		return CollectionResult{}, ctx.Err()
	}
	reserve := limit
	if e.discovery != nil {
		reserve = min(40, limit*2)
		if p.Snapshot != nil {
			reserve = min(200, max(limit, limit*2))
		}
	}
	d.traceEnabled = p.Snapshot != nil
	result := e.selectCollection(p, pool, reserve, d, start)
	e.recordRecommendationInteractions(ctx, result.Tracks, &d, "generated")
	if e.discovery != nil && e.discovery.Resolve != nil {
		resolveStart := time.Now()
		resolutionCount := len(result.Candidates)
		// Carry musical explanations into resolution without changing discovery identity.
		for i := range result.Candidates {
			result.Candidates[i].Track = result.Tracks[i]
			result.Candidates[i].Track.DiscoverySources = providersForCandidate(result.Candidates[i])
		}
		tracks, playback := e.discovery.Resolve(ctx, result.Candidates, limit)
		valid := []domain.Track{}
		resolvedIndex := &identity.RecordingIndex{}
		resolvedWorks := &identity.WorkIndex{}
		for _, t := range tracks {
			if p.recordingBlocked(t) || p.automaticCooldown(t) || trackArtistBlocked(t, p.blockedArtists) {
				result.Diagnostic.Excluded["resolved_recording_blocked"]++
				continue
			}
			if p.Snapshot != nil && (kind == CollectionPersonal || kind == CollectionWeekly) && p.recordingKnown(t) {
				result.Diagnostic.Excluded["resolved_recording_known"]++
				continue
			}
			if p.Snapshot != nil && kind == CollectionWeekly && knownTrackArtist(p, t) {
				result.Diagnostic.Excluded["resolved_artist_known"]++
				continue
			}
			if kind == CollectionRadar && !domain.RecentRelease(t.ReleaseDate, start) {
				result.Diagnostic.Excluded["resolved_release_not_recent"]++
				continue
			}
			if resolvedIndex.Contains(t) || resolvedWorks.Contains(t) {
				result.Diagnostic.Excluded["resolved_duplicate"]++
				continue
			}
			resolvedIndex.Add(t)
			resolvedWorks.Add(t)
			if p.Snapshot != nil {
				t.RecommendationID = result.Diagnostic.ID
			}
			valid = append(valid, t)
		}
		tracks = valid
		resolvedCandidates := []Candidate{}
		for _, t := range tracks {
			for _, c := range result.Candidates {
				score, _ := identity.MatchRecording(c.Track, t)
				if score > 0 || identity.EditAlternative(c.Track, t) {
					c.Track = t
					result.Diagnostic.trace(c, "resolved", "")
					resolvedCandidates = append(resolvedCandidates, c)
					break
				}
			}
		}
		result.Candidates = resolvedCandidates
		result.Tracks = tracks
		result.Diagnostic.PlaybackSources = playback
		for i := range result.Diagnostic.PlaybackSources {
			result.Diagnostic.PlaybackSources[i].Selected = 0
			for _, t := range tracks {
				if string(t.Service) == result.Diagnostic.PlaybackSources[i].Provider {
					result.Diagnostic.PlaybackSources[i].Selected++
				}
			}
		}
		result.Diagnostic.Final = len(tracks)
		result.Diagnostic.StageMS["playback_resolution"] = time.Since(resolveStart).Milliseconds()
		if len(tracks) == 0 && resolutionCount > 0 {
			result.Diagnostic.EmptyReason = "no_verified_playback_version"
		}
		for i := range result.Diagnostic.Sources {
			for _, c := range resolvedCandidates {
				for _, origin := range c.Origins {
					if origin == result.Diagnostic.Sources[i].Name {
						result.Diagnostic.Sources[i].Selected++
						break
					}
				}
			}
		}
		if onlyYandexDiscovery(result.Diagnostic.Sources) {
			result.Diagnostic.Warnings = append(result.Diagnostic.Warnings, "yandex_only_discovery_fallback")
		}
	}
	if originalDiagnostic != nil {
		index := &identity.RecordingIndex{}
		works := &identity.WorkIndex{}
		merged := append([]domain.Track{}, retained...)
		for _, t := range retained {
			index.Add(t)
			works.Add(t)
		}
		for _, t := range result.Tracks {
			if len(merged) >= limit {
				break
			}
			if !index.Contains(t) && !works.Contains(t) {
				merged = append(merged, t)
				index.Add(t)
				works.Add(t)
			}
		}
		for i := range merged {
			merged[i].RecommendationID = d.ID
		}
		result.Tracks = merged
		allCandidates := append(retainedCandidates, result.Candidates...)
		result.Candidates = nil
		for _, track := range merged {
			for _, candidate := range allCandidates {
				if candidate.Track.ID == track.ID && candidate.Track.Service == track.Service {
					result.Candidates = append(result.Candidates, candidate)
					break
				}
			}
		}
		result.Diagnostic.Retained = len(retained)
		result.Diagnostic.OriginalDiagnostic = originalDiagnostic
		result.Diagnostic.Final = len(merged)
		result.Diagnostic.Strategy = "daily_explicit_exclusion_refresh"
	}
	result.Diagnostic.StageMS["total"] = time.Since(start).Milliseconds()
	if ctx.Err() != nil {
		result.Diagnostic.Warnings = append(result.Diagnostic.Warnings, "acquisition_deadline")
	}
	if err := requestContext.Err(); err != nil {
		return CollectionResult{}, err
	}
	result.Diagnostic.setStage("identity", len(result.Tracks), uniqueDomainTracks(result.Tracks))
	result.Diagnostic.setStage("playback", len(result.Tracks), uniqueDomainTracks(result.Tracks))
	persistCtx, stopPersist := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer stopPersist()
	if len(result.Tracks) > 0 {
		e.recordCollectionExposures(persistCtx, result.Tracks, &result.Diagnostic)
	}
	if kind == CollectionDaily && e.store != nil && len(result.Tracks) > 0 {
		data, _ := json.Marshal(result)
		if err := e.store.RecoCacheSet(persistCtx, cacheKey, string(data), 24*time.Hour); err != nil {
			result.Diagnostic.Warnings = append(result.Diagnostic.Warnings, "edition_cache_write_failed")
		}
	}
	if err := e.saveCollectionDiagnostic(persistCtx, result.Diagnostic); err != nil {
		return result, err
	}
	return result, nil
}

func newCollectionDiagnostic(kind CollectionKind, p Profile, now time.Time) CollectionDiagnostic {
	strategies := map[CollectionKind]string{CollectionDaily: "familiar_and_affinity", CollectionPersonal: "unheard_recordings", CollectionWeekly: "unfamiliar_artists", CollectionRadar: "recent_releases"}
	d := CollectionDiagnostic{ID: uuid.NewString(), Kind: kind, Strategy: strategies[kind], Confidence: p.Confidence, Evidence: p.Evidence, SeedArtists: p.SeedArtists(16), Excluded: map[string]int{}, StageMS: map[string]int64{}, StageCounts: map[string]int{}, StageUnique: map[string]int{}, Warnings: append([]string{}, p.Warnings...), At: now}
	if p.Snapshot != nil {
		d.EngineVersion = V2ModelVersion
	} else {
		d.EngineVersion = "v1"
	}
	for _, t := range p.SeedTracks(16) {
		d.Seeds = append(d.Seeds, intelligence.TrackSummary{ID: string(t.Service) + ":" + t.ID, Title: t.Title, Artists: t.Artists, DurationMS: t.DurationMs})
	}
	return d
}

func (e *Engine) staleSettingPool(ctx context.Context, key string) ([]Candidate, bool) {
	var rows []Candidate
	raw, ok := store.PeekCache(ctx, e.store, key)
	if !ok || json.Unmarshal([]byte(raw), &rows) != nil {
		return nil, false
	}
	return rows, true
}

func (e *Engine) selectCollection(p Profile, pool []Candidate, limit int, d CollectionDiagnostic, now time.Time) CollectionResult {
	start := time.Now()
	d.Raw = len(pool)
	d.setStage("sources", len(pool), uniqueCandidateTracks(pool))
	tracks := []domain.Track{}
	origins := map[string][]Candidate{}
	for _, c := range pool {
		d.trace(c, "acquired", "")
		t := c.Track
		if t.ID == "" || t.Service == "" || t.Title == "" || identity.Normalize(firstTrackArtist(t)) == "" || (!domain.IsSongDuration(t.DurationMs) && !(c.DiscoveryOnly && t.DurationMs == 0)) {
			d.reject(c, "invalid_metadata")
			continue
		}
		if !c.DiscoveryOnly && t.PlayableKind != "" && t.PlayableKind != domain.PlayableStream {
			d.reject(c, "not_playable")
			continue
		}
		if p.recordingBlocked(t) || p.automaticCooldown(t) || trackArtistBlocked(t, p.blockedArtists) {
			d.reject(c, "explicit_block")
			continue
		}
		tracks = append(tracks, t)
		origins[string(t.Service)+":"+t.ID] = append(origins[string(t.Service)+":"+t.ID], c)
	}
	groups := identity.GroupTracks(tracks)
	d.Normalized = len(groups)
	d.Duplicates = len(tracks) - len(groups)
	d.setStage("normalization", len(tracks), len(groups))
	items := []Candidate{}
	for _, group := range groups {
		if e.discovery != nil {
			for i := range group.Candidates {
				group.Candidates[i].Availability = true
			}
		}
		prefs := identity.Preferences{}
		if e.djPlaybackPreferences != nil {
			prefs = e.djPlaybackPreferences()
		}
		if e.discovery != nil {
			prefs.DisabledSources = nil
		}
		versions := identity.RankCandidates(group.Candidates, prefs)
		if len(versions) == 0 {
			d.Excluded["no_available_version"]++
			continue
		}
		c := Candidate{Track: versions[0].Track, CanonicalID: group.Track.ID, Versions: versions, DiscoveryOnly: e.discovery != nil}
		c.Track, c.ReleaseEvidence = recordingReleaseMetadata(c.Track, group.Candidates)
		seenOrigins := map[string]bool{}
		seenAnchors := map[string]bool{}
		for _, v := range group.Candidates {
			for _, source := range origins[v.ID] {
				c.Graph = math.Max(c.Graph, source.Graph)
				c.Links = append(c.Links, source.Links...)
				for _, name := range source.Origins {
					if !seenOrigins[name] {
						seenOrigins[name] = true
						c.Origins = append(c.Origins, name)
					}
				}
				for _, a := range source.AnchorArtists {
					if !seenAnchors[a] {
						seenAnchors[a] = true
						c.AnchorArtists = append(c.AnchorArtists, a)
					}
				}
			}
		}
		if (d.Kind == CollectionPersonal || d.Kind == CollectionWeekly) && p.recordingKnown(c.Track) {
			d.reject(c, "already_heard")
			continue
		}
		if d.Kind == CollectionWeekly && knownTrackArtist(p, c.Track) {
			d.reject(c, "familiar_artist")
			continue
		}
		if d.Kind == CollectionRadar && len(domain.RecentTracks([]domain.Track{c.Track}, now)) == 0 {
			d.reject(c, "not_recent_release")
			continue
		}
		c.Score = collectionScore(p, c, d.Kind, now)
		if p.Snapshot != nil {
			c.Score, c.InterestID = v2Score(p, c, d.Kind, now)
		}
		if p.Confidence > .1 && collectionAffinity(p, c) < .1 {
			d.reject(c, "no_musical_evidence")
			continue
		}
		if d.Kind != CollectionDaily && p.Confidence > .1 && c.Score < .10 {
			d.reject(c, "insufficient_affinity")
			continue
		}
		items = append(items, c)
		d.trace(c, "ranked", "")
	}
	// Alternative versions share a work, but remain separate recordings. Choose
	// one musical entry for the list; the resolver retains their distinct IDs.
	items = preferWorkVersions(items, e.djPlaybackPreferences)
	d.Ranked = len(items)
	d.setStage("eligibility", len(items), len(items))
	d.setStage("ranking", len(items), len(items))
	d.StageMS["normalize_rank"] = time.Since(start).Milliseconds()
	start = time.Now()
	vectors := map[string]tagVector{}
	for _, c := range items {
		vectors[c.CanonicalID] = djTagVector(append([]string{c.Track.Genre}, c.Track.Tags...))
	}
	maxRedundancy := map[string]float64{}
	artistKeys := make(map[string]string, len(items))
	artistSets := make(map[string]map[string]struct{}, len(items))
	for _, c := range items {
		artistKeys[c.CanonicalID] = identity.Normalize(firstTrackArtist(c.Track))
		set := make(map[string]struct{}, len(c.Track.Artists))
		for _, artist := range c.Track.Artists {
			if key := identity.Normalize(artist); key != "" {
				set[key] = struct{}{}
			}
		}
		artistSets[c.CanonicalID] = set
	}
	// MMR maximizes relevance minus maximum redundancy. Unlike a shuffle, it
	// preserves affinity and makes each subsequent choice depend on the set.
	selected := []Candidate{}
	counts := map[string]int{}
	headCounts := map[string]int{}
	for len(items) > 0 && len(selected) < limit {
		best := -1
		bestValue := -math.MaxFloat64
		for i, c := range items {
			a := artistKeys[c.CanonicalID]
			cap := 2
			if d.Kind == CollectionDaily {
				cap = max(4, (limit+max(1, len(p.Artists))-1)/max(1, len(p.Artists)))
			}
			if counts[a] >= cap {
				continue
			}
			redundancy := maxRedundancy[c.CanonicalID]
			if len(selected) > 0 {
				s := selected[len(selected)-1]
				similarity := cosine(vectors[c.CanonicalID], vectors[s.CanonicalID])
				if sameArtistSet(artistSets[c.CanonicalID], artistSets[s.CanonicalID]) {
					similarity = 1
				}
				if p.Snapshot != nil {
					similarity = trackTasteSimilarity(c.Track, s.Track)
				}
				redundancy = math.Max(redundancy, similarity)
				maxRedundancy[c.CanonicalID] = redundancy
			}
			penalty := .18
			if d.Kind == CollectionWeekly {
				penalty = .28
			}
			value := c.Score - penalty*redundancy
			if p.Snapshot != nil && c.InterestID != "" {
				value += .08 / float64(1+headCounts[c.InterestID])
			}
			if value > bestValue || (value == bestValue && best >= 0 && c.CanonicalID < items[best].CanonicalID) {
				best = i
				bestValue = value
			}
		}
		if best < 0 {
			break
		}
		c := items[best]
		items = append(items[:best], items[best+1:]...)
		counts[artistKeys[c.CanonicalID]]++
		headCounts[c.InterestID]++
		selected = append(selected, c)
		d.trace(c, "selected", "")
	}
	result := CollectionResult{Tracks: []domain.Track{}, Candidates: selected}
	for _, c := range selected {
		t := c.Track
		t.RecommendationID = d.ID
		t.RecommendationReason = "Похоже на вашу любимую музыку"
		if knownTrackArtist(p, t) {
			t.RecommendationReason = "Исполнитель из вашего музыкального вкуса"
		} else {
			t.RecommendationReason += " · новый исполнитель"
		}
		if d.Kind == CollectionRadar {
			t.RecommendationReason = "Свежий релиз · " + t.RecommendationReason
		}
		result.Tracks = append(result.Tracks, t)
	}
	d.Final = len(result.Tracks)
	d.setStage("selection", len(selected), len(selected))
	d.StageMS["diversify"] = time.Since(start).Milliseconds()
	if d.Final == 0 {
		switch {
		case d.Raw == 0:
			d.EmptyReason = "sources_returned_no_candidates"
		case d.Normalized == 0:
			d.EmptyReason = "all_candidates_invalid_or_blocked"
		case d.Ranked == 0:
			switch {
			case d.Kind == CollectionRadar && d.Excluded["not_recent_release"] > 0:
				d.EmptyReason = "no_verified_recent_releases"
			case d.Excluded["no_musical_evidence"] > 0:
				d.EmptyReason = "insufficient_personal_evidence"
			case d.Kind == CollectionWeekly && d.Excluded["familiar_artist"] > 0:
				d.EmptyReason = "only_familiar_artists"
			case d.Excluded["already_heard"] > 0:
				d.EmptyReason = "only_known_recordings"
			default:
				d.EmptyReason = "no_candidates_match_collection_strategy"
			}
		default:
			d.EmptyReason = "no_candidates_after_diversification"
		}
	}
	result.Diagnostic = d
	return result
}

func (d *CollectionDiagnostic) setStage(name string, count, unique int) {
	if d.StageCounts == nil {
		d.StageCounts = map[string]int{}
	}
	if d.StageUnique == nil {
		d.StageUnique = map[string]int{}
	}
	d.StageCounts[name] = count
	d.StageUnique[name] = unique
}

func uniqueCandidateTracks(pool []Candidate) int {
	index := &identity.RecordingIndex{}
	count := 0
	for _, candidate := range pool {
		if !index.Contains(candidate.Track) {
			index.Add(candidate.Track)
			count++
		}
	}
	return count
}

func uniqueDomainTracks(tracks []domain.Track) int {
	index := &identity.RecordingIndex{}
	count := 0
	for _, track := range tracks {
		if !index.Contains(track) {
			index.Add(track)
			count++
		}
	}
	return count
}

func collectionAffinity(p Profile, c Candidate) float64 {
	if p.Snapshot != nil {
		match, _, _ := p.Snapshot.candidateMatch(c)
		return math.Max(match, p.graphAffinity(c))
	}
	v := p.graphAffinity(c)
	for _, a := range c.Track.Artists {
		v = math.Max(v, p.Artists[identity.Normalize(a)])
	}
	return math.Max(v, p.tagAffinity(c.Track))
}
func collectionEligible(p Profile, c Candidate, kind CollectionKind, now time.Time) bool {
	t := c.Track
	if t.ID == "" || t.Service == "" || t.Title == "" || firstTrackArtist(t) == "" || (!domain.IsSongDuration(t.DurationMs) && !(c.DiscoveryOnly && t.DurationMs == 0)) || (!c.DiscoveryOnly && t.PlayableKind != "" && t.PlayableKind != domain.PlayableStream) || p.recordingBlocked(t) || p.automaticCooldown(t) || trackArtistBlocked(t, p.blockedArtists) {
		return false
	}
	if (kind == CollectionPersonal || kind == CollectionWeekly) && p.recordingKnown(t) {
		return false
	}
	if kind == CollectionWeekly && knownTrackArtist(p, t) {
		return false
	}
	if kind == CollectionRadar && !domain.RecentRelease(t.ReleaseDate, now) {
		return false
	}
	return p.Confidence <= .1 || collectionAffinity(p, c) >= .1
}

func sameTrackArtist(a, b domain.Track) bool {
	for _, x := range a.Artists {
		for _, y := range b.Artists {
			if identity.Normalize(x) == identity.Normalize(y) {
				return true
			}
		}
	}
	return false
}

func sameArtistSet(a, b map[string]struct{}) bool {
	for artist := range a {
		if _, ok := b[artist]; ok {
			return true
		}
	}
	return false
}
func knownTrackArtist(p Profile, t domain.Track) bool {
	for _, a := range t.Artists {
		if p.known[identity.Normalize(a)] {
			return true
		}
	}
	return false
}
func collectionScore(p Profile, c Candidate, kind CollectionKind, now time.Time) float64 {
	affinity, session, negative := 0.0, 0.0, 0.0
	for _, a := range c.Track.Artists {
		k := identity.Normalize(a)
		affinity = math.Max(affinity, p.Artists[k])
		session = math.Max(session, p.Session[k])
		negative = math.Max(negative, p.NegativeArtists[k])
	}
	tags := djTagVector(append([]string{c.Track.Genre}, c.Track.Tags...))
	genre := cosine(tagVector(p.Tags), tags)
	session = math.Max(session, cosine(tagVector(p.SessionTags), tags))
	graph := p.graphAffinity(c)
	novelty := 1.0
	if knownTrackArtist(p, c.Track) {
		novelty = .25
	}
	// Components sum to 1. Genre/artist/graph each remain <=.30 so none
	// alone dominates. Discovery increases novelty, daily increases familiarity.
	aw, gw, nw := .24, .24, .10
	if kind == CollectionDaily {
		aw, gw, nw = .30, .22, .06
	}
	if kind == CollectionWeekly {
		aw, gw, nw = .12, .28, .18
	}
	metadata := .02
	if c.Track.DurationMs > 0 {
		metadata = .04
	}
	popularity := unit(math.Log1p(float64(max(0, c.Track.PlayCount))) / 20)
	score := aw*affinity + .22*genre + gw*graph + .10*session + nw*novelty + .04*p.Albums[albumKey(c.Track)] + metadata + .02*popularity
	if p.Confidence < .1 {
		score += .08
	} // declared cold start, no invented taste
	score -= .22*negative + .18*negativeTagAffinity(tagVector(p.NegativeTags), tags)
	score += .08 * math.Max(-1, math.Min(1, p.explicitFeedback(c.Track)))
	if at := p.recordingPlayedAt(c.Track); at > 0 {
		score -= .18 * math.Exp2(-math.Max(0, now.Sub(time.UnixMilli(at)).Hours())/72)
	}
	if at := p.exposed[trackKey(c.Track)]; at > 0 {
		score -= .14 * math.Exp2(-math.Max(0, now.Sub(time.UnixMilli(at)).Hours())/(7*24))
	}
	if kind == CollectionRadar {
		if date, err := time.Parse("2006-01-02", c.Track.ReleaseDate); err == nil {
			score += .10 * math.Exp2(-math.Max(0, now.Sub(date).Hours())/(14*24))
		}
	}
	return score
}

func (e *Engine) saveCollectionDiagnostic(ctx context.Context, d CollectionDiagnostic) error {
	e.collectionMu.Lock()
	if e.collectionDiagnostics == nil {
		e.collectionDiagnostics = map[CollectionKind]CollectionDiagnostic{}
	}
	e.collectionDiagnostics[d.Kind] = d
	e.collectionMu.Unlock()
	if e.store != nil {
		data, _ := json.Marshal(d)
		if err := e.store.SettingSet(ctx, "reco.diagnostic.v1."+string(d.Kind), string(data)); err != nil {
			return fmt.Errorf("не удалось сохранить диагностику подборки: %w", err)
		}
	}
	return nil
}
func (e *Engine) CollectionDiagnostic(ctx context.Context, kind CollectionKind) (CollectionDiagnostic, bool) {
	if e.store != nil {
		var d CollectionDiagnostic
		raw, ok, err := e.storeSetting(ctx, "reco.diagnostic.v1."+string(kind))
		if err != nil || !ok || json.Unmarshal([]byte(raw), &d) != nil {
			return d, false
		}
		return d, true
	}
	e.collectionMu.Lock()
	d, ok := e.collectionDiagnostics[kind]
	e.collectionMu.Unlock()
	if ok {
		return d, true
	}
	raw, ok, err := e.storeSetting(ctx, "reco.diagnostic.v1."+string(kind))
	if err != nil || !ok || json.Unmarshal([]byte(raw), &d) != nil {
		return d, false
	}
	return d, true
}
func (e *Engine) recordCollectionExposures(ctx context.Context, tracks []domain.Track, d *CollectionDiagnostic) {
	if e.store == nil {
		return
	}
	if d.EngineVersion == V2ModelVersion {
		if recorder, ok := e.store.(store.RecommendationImpressionStore); ok {
			rows := make([]store.RecommendationImpression, 0, len(tracks))
			for position, track := range tracks {
				rows = append(rows, store.RecommendationImpression{RequestID: d.ID, RecordingID: observationKey(track), SourceID: string(track.Service) + ":" + track.ID, Scenario: d.Strategy, EngineVersion: d.EngineVersion, Position: position, ServedAtMs: time.Now().UnixMilli()})
			}
			if err := recorder.RecordRecommendationImpressions(ctx, rows); err != nil {
				d.Warnings = append(d.Warnings, "impression_write_failed")
			}
		}
	}
	e.recordRecommendationInteractions(ctx, tracks, d, "delivered")
	e.feedbackMu.Lock()
	defer e.feedbackMu.Unlock()
	ledger := map[string]int64{}
	raw, _, err := e.store.SettingGet(ctx, "reco.exposures")
	if err != nil {
		d.Warnings = append(d.Warnings, "exposure_read_failed")
		return
	}
	_ = json.Unmarshal([]byte(raw), &ledger)
	if ledger == nil {
		ledger = map[string]int64{}
	}
	now := time.Now()
	for k, at := range ledger {
		if at < now.Add(-30*24*time.Hour).UnixMilli() {
			delete(ledger, k)
		}
	}
	for _, t := range tracks {
		ledger[trackKey(t)] = now.UnixMilli()
	}
	if len(ledger) > 5000 {
		keys := []string{}
		for k := range ledger {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if ledger[keys[i]] == ledger[keys[j]] {
				return keys[i] < keys[j]
			}
			return ledger[keys[i]] > ledger[keys[j]]
		})
		for _, k := range keys[5000:] {
			delete(ledger, k)
		}
	}
	data, _ := json.Marshal(ledger)
	if e.store.SettingSet(ctx, "reco.exposures", string(data)) != nil {
		d.Warnings = append(d.Warnings, "exposure_write_failed")
	}
}

func (e *Engine) recordRecommendationInteractions(ctx context.Context, tracks []domain.Track, d *CollectionDiagnostic, status string) {
	if e.store == nil || len(tracks) == 0 {
		return
	}
	recorder, ok := e.store.(store.RecommendationInteractionStore)
	if !ok {
		return
	}
	at := time.Now().UnixMilli()
	rows := make([]store.RecommendationInteraction, 0, len(tracks))
	for position, track := range tracks {
		rows = append(rows, store.RecommendationInteraction{
			EventID: fmt.Sprintf("%s:%s:%d", d.ID, status, position), RequestID: d.ID,
			RecordingID: observationKey(track), SourceID: string(track.Service) + ":" + track.ID,
			Scenario: d.Strategy, EngineVersion: d.EngineVersion, Status: status,
			Position: position, AtMs: at,
		})
	}
	if status == "delivered" {
		for index := range rows {
			rows[index].EventID = uuid.NewString()
		}
	}
	if err := recorder.RecordRecommendationInteractions(ctx, rows); err != nil {
		d.Warnings = append(d.Warnings, "interaction_write_failed")
	}
}
