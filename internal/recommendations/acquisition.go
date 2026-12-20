package recommendations

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
)

// Candidate retains independent discovery evidence and all playback alternatives.
type Candidate struct {
	DiscoveryOnly   bool                           `json:"discoveryOnly,omitempty"`
	Track           domain.Track                   `json:"track"`
	Origins         []string                       `json:"origins"`
	AnchorArtists   []string                       `json:"anchorArtists,omitempty"`
	Graph           float64                        `json:"graph"`
	Links           []intelligence.CandidateOrigin `json:"links,omitempty"`
	CanonicalID     string                         `json:"canonicalId"`
	Versions        []domain.PlaybackCandidate     `json:"versions,omitempty"`
	ReleaseEvidence []ReleaseEvidence              `json:"releaseEvidence,omitempty"`
	Score           float64                        `json:"score"`
	InterestID      string                         `json:"interestId,omitempty"`
}

type CandidatePage struct {
	Candidates []Candidate
	More       bool
}

// CandidateSource owns a stable pagination cursor (page number here). Sources
// return partial data together with errors. Each page must respect ctx.
type CandidateSource struct {
	Provider string
	Function string
	Name     string
	Fetch    func(context.Context, int, *RequestBudget) (CandidatePage, error)
}

// Shared slots bound even a misbehaving adapter that ignores cancellation.
var collectionSourceSlots = make(chan struct{}, 4)
var collectionMetadataSlots = make(chan struct{}, 4)

var errRequestBudget = errors.New("recommendation request budget exhausted")

type RequestBudget struct {
	parent    *RequestBudget
	remaining atomic.Int64
	used      atomic.Int64
}

func newRequestBudget(n int) *RequestBudget {
	b := &RequestBudget{}
	b.remaining.Store(int64(n))
	return b
}
func (b *RequestBudget) Take() bool {
	if b.parent != nil {
		if !b.parent.Take() {
			return false
		}
		b.used.Add(1)
		return true
	}
	for {
		n := b.remaining.Load()
		if n <= 0 {
			return false
		}
		if b.remaining.CompareAndSwap(n, n-1) {
			b.used.Add(1)
			return true
		}
	}
}

type SourceDiagnostic struct {
	Rejections map[string]int `json:"rejections,omitempty"`
	Used       bool           `json:"used"`
	Provider   string         `json:"provider"`
	Function   string         `json:"function"`
	Queries    int64          `json:"queries"`
	Unique     int            `json:"unique"`
	Original   int            `json:"original"`
	Clean      int            `json:"clean"`
	Censored   int            `json:"censored"`
	RadioEdit  int            `json:"radioEdit"`
	Unknown    int            `json:"unknown"`
	Playable   int            `json:"playable"`
	Selected   int            `json:"selected"`
	Cached     int            `json:"cached"`
	Name       string         `json:"name"`
	Candidates int            `json:"candidates"`
	Pages      int            `json:"pages"`
	ElapsedMS  int64          `json:"elapsedMs"`
	Errors     []string       `json:"errors,omitempty"`
}

func safeSourceError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	if errors.Is(err, errRequestBudget) {
		return "request_budget"
	}
	var ne net.Error
	if errors.As(err, &ne) {
		if ne.Timeout() {
			return "timeout"
		}
		return "network_error"
	}
	text := strings.ToLower(err.Error())
	for _, auth := range []string{"401", "403", "unauthorized", "forbidden", "oauth", "токен", "авторизац"} {
		if strings.Contains(text, auth) {
			return "authorization"
		}
	}
	return "source_error"
}

// acquire advances all available sources fairly in rounds. Four workers and
// shared tokens bound traffic even when discovery expands after filtering.
// Results are merged in source order, independent of response timing.
func acquire(ctx context.Context, sources []CandidateSource, budget *RequestBudget, target int, acceptable ...func(Candidate) bool) ([]Candidate, []SourceDiagnostic) {
	var eligible func(Candidate) bool
	if len(acceptable) > 0 {
		eligible = acceptable[0]
	}
	return acquireUntil(ctx, sources, budget, target, eligible, nil)
}
func acquireUntil(ctx context.Context, sources []CandidateSource, budget *RequestBudget, target int, acceptable func(Candidate) bool, ready func([]Candidate) bool) ([]Candidate, []SourceDiagnostic) {
	active := make([]bool, len(sources))
	pages := make([]int, len(sources))
	diag := make([]SourceDiagnostic, len(sources))
	for i, s := range sources {
		active[i] = true
		diag[i].Name = s.Name
		diag[i].Provider, diag[i].Function = s.Provider, s.Function
	}
	out := []Candidate{}
	enough := false
	for !enough && ctx.Err() == nil {
		type response struct {
			index   int
			page    CandidatePage
			err     error
			ms      int64
			queries int64
		}
		results := make(chan response, len(sources))
		pending := 0
		sem := collectionSourceSlots
		child, cancel := context.WithCancel(ctx)
		for i, s := range sources {
			if !active[i] {
				continue
			}
			pending++
			page := pages[i]
			go func(i int, s CandidateSource, page int) {
				start := time.Now()
				r := response{index: i}
				defer func() { r.ms = time.Since(start).Milliseconds(); results <- r }()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-child.Done():
					r.err = child.Err()
					return
				}
				c, stop := context.WithTimeout(child, 4*time.Second)
				defer stop()
				localBudget := &RequestBudget{parent: budget}
				r.page, r.err = s.Fetch(c, page, localBudget)
				r.queries = localBudget.used.Load()
				// Retry only transient transport failures, once; never retry an
				// empty page, auth/HTTP error, partial success, or expired deadline.
				var ne net.Error
				if len(r.page.Candidates) == 0 && errors.As(r.err, &ne) && !ne.Timeout() && c.Err() == nil && budget.remaining.Load() > 0 {
					r.page, r.err = s.Fetch(c, page, localBudget)
					r.queries = localBudget.used.Load()
				}
			}(i, s, page)
		}
		if pending == 0 {
			cancel()
			break
		}
		batch := make(map[int]response, pending)
		for pending > 0 {
			select {
			case r := <-results:
				batch[r.index] = r
				pending--
			case <-ctx.Done():
				pending = 0
			}
		}
		cancel()
		for i := range sources {
			if !active[i] {
				continue
			}
			r, ok := batch[i]
			if !ok {
				active[i] = false
				diag[i].Errors = append(diag[i].Errors, "timeout")
				continue
			}
			diag[i].Pages++
			diag[i].Queries += r.queries
			sourceTracks := []domain.Track{}
			for _, c := range r.page.Candidates {
				sourceTracks = append(sourceTracks, c.Track)
				v := identity.DescribeVersion(c.Track)
				switch v.Kind {
				case domain.VersionOriginal:
					diag[i].Original++
				case domain.VersionCensored:
					diag[i].Censored++
				case domain.VersionRadioEdit:
					diag[i].RadioEdit++
				case domain.VersionClean:
					diag[i].Clean++
				case domain.VersionUnknown:
					diag[i].Unknown++
				}
				if v.ContentRating == domain.ContentClean && v.Kind != domain.VersionClean {
					diag[i].Clean++
				}
				if c.Track.FromCache {
					diag[i].Cached++
				}
			}
			diag[i].Unique += len(identity.GroupTracks(sourceTracks))
			diag[i].ElapsedMS += r.ms
			diag[i].Candidates += len(r.page.Candidates)
			if r.err != nil {
				diag[i].Errors = append(diag[i].Errors, safeSourceError(r.err))
			}
			for _, c := range r.page.Candidates {
				out = append(out, c)

			}
			pages[i]++
			code := ""
			if r.err != nil {
				code = safeSourceError(r.err)
			}
			active[i] = r.page.More && (r.err == nil || code == "timeout" || code == "network_error") && pages[i] < max(16, target*4)
		}
		if ready != nil {
			enough = ready(out)
		} else {
			tracks := []domain.Track{}
			for _, c := range out {
				if acceptable == nil || acceptable(c) {
					tracks = append(tracks, c.Track)
				}
			}
			enough = len(identity.GroupTracks(tracks)) >= target
		}
	}
	for i, s := range sources {
		rows := []domain.Track{}
		diag[i].Used = diag[i].Queries > 0 || diag[i].Candidates > 0 || diag[i].Cached > 0
		for _, c := range out {
			for _, origin := range c.Origins {
				if origin == s.Name {
					rows = append(rows, c.Track)
					break
				}
			}
		}
		if len(rows) > 0 {
			diag[i].Unique = len(identity.GroupTracks(rows))
		}
	}
	return out, diag
}

type metadataResolution struct {
	index int
	rows  []Candidate
	err   error
}

func (e *Engine) resolveCollectionMetadata(ctx context.Context, metadata []domain.Track, budget *RequestBudget) ([]Candidate, error) {
	results := make(chan metadataResolution, len(metadata))
	var next atomic.Int64
	for worker := 0; worker < min(4, len(metadata)); worker++ {
		go func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= len(metadata) {
					return
				}
				select {
				case collectionMetadataSlots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				rows, err := e.resolveMetadataBatch(ctx, []domain.Track{metadata[i]}, budget)
				<-collectionMetadataSlots
				results <- metadataResolution{i, rows, err}
			}
		}()
	}
	ordered := make([]metadataResolution, len(metadata))
	for remaining := len(metadata); remaining > 0; remaining-- {
		select {
		case r := <-results:
			ordered[r.index] = r
		case <-ctx.Done():
			// Completed recordings survive an acquisition deadline.
			for {
				select {
				case r := <-results:
					ordered[r.index] = r
				default:
					return mergeMetadataResults(ordered, ctx.Err())
				}
			}
		}
	}
	return mergeMetadataResults(ordered, nil)
}

func mergeMetadataResults(rows []metadataResolution, err error) ([]Candidate, error) {
	out := []Candidate{}
	for _, r := range rows {
		out = append(out, r.rows...)
		if err == nil && r.err != nil {
			err = r.err
		}
	}
	return out, err
}

func (e *Engine) resolveMetadataBatch(ctx context.Context, metadata []domain.Track, budget *RequestBudget) ([]Candidate, error) {
	if e.search == nil {
		return nil, fmt.Errorf("playback search unavailable")
	}
	out := []Candidate{}
	var sourceErr error
	for _, meta := range metadata {
		if ctx.Err() != nil {
			break
		}
		if e.musicbrainzAutoEnrich && e.musicbrainz != nil && (meta.ISRC != "" || meta.RecordingMBID != "") {
			if enriched, ok, enrichErr := e.musicbrainz.EnrichTrack(ctx, meta); enrichErr == nil && ok {
				meta = enriched
			}
		}
		key := fmt.Sprintf("reco:recording:v3:%x", sha256.Sum256([]byte(trackKey(meta))))
		var found []domain.Track
		if e.store != nil {
			if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
				_ = json.Unmarshal([]byte(raw), &found)
			}
		}
		if len(found) == 0 {
			if !budget.Take() {
				sourceErr = errRequestBudget
				break
			}
			var err error
			found, err = e.search(ctx, firstTrackArtist(meta)+" "+meta.Title)
			if err != nil {
				sourceErr = err
			}
			if len(found) > 0 && err == nil && e.store != nil {
				data, _ := json.Marshal(found)
				_ = e.store.RecoCacheSet(ctx, key, string(data), 24*time.Hour)
			}
		}
		for _, t := range found {
			if score, _ := identity.MatchRecording(meta, t); score == 0 {
				continue
			}
			if t.Album == "" {
				t.Album = meta.Album
			}
			if meta.ReleaseDate != "" {
				t.ReleaseDate = meta.ReleaseDate
			}
			if t.ISRC == "" {
				t.ISRC = meta.ISRC
			}
			out = append(out, Candidate{Track: t})
		}
	}
	if ctx.Err() != nil {
		sourceErr = ctx.Err()
	}
	return out, sourceErr
}

func (e *Engine) collectionSources(p Profile, kind CollectionKind, limit int) []CandidateSource {
	if e.discovery != nil {
		return e.independentSources(p, kind, limit)
	}
	wrap := func(name string, fetch func(context.Context, int, *RequestBudget) (CandidatePage, error)) CandidateSource {
		return CandidateSource{Name: name, Fetch: func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			key := fmt.Sprintf("collection:source:v3:%s:%s:%s:%d:%d:%x", kind, time.Now().Format("2006-01-02"), name, page, limit, sha256.Sum256([]byte(fmt.Sprint(p.seeds, p.SeedTracks(16)))))
			if name != "library" && e.store != nil {
				if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
					var saved CandidatePage
					if json.Unmarshal([]byte(raw), &saved) == nil {
						return saved, nil
					}
				}
			}
			got, err := fetch(ctx, page, b)
			for i := range got.Candidates {
				got.Candidates[i].Origins = append(got.Candidates[i].Origins, name)
			}
			if name != "library" && err == nil && len(got.Candidates) > 0 && e.store != nil {
				data, _ := json.Marshal(got)
				_ = e.store.RecoCacheSet(ctx, key, string(data), 6*time.Hour)
			}
			return got, err
		}}
	}
	sources := []CandidateSource{wrap("library", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
		start := page * limit * 2
		if start >= len(p.library) {
			return CandidatePage{}, nil
		}
		end := min(len(p.library), start+limit*2)
		rows := []Candidate{}
		for _, t := range p.library[start:end] {
			rows = append(rows, Candidate{Track: t})
		}
		return CandidatePage{rows, end < len(p.library)}, nil
	})}
	anchors := p.SeedTracks(16)
	if kind == CollectionRadar {
		if e.deezer != nil && e.deezer.Available() {
			sources = append(sources, wrap("deezer_releases", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
				if page >= len(p.seeds) {
					return CandidatePage{}, nil
				}
				if !b.Take() {
					return CandidatePage{}, errRequestBudget
				}
				rows, err := e.deezer.ArtistRecentTracks(ctx, p.seeds[page], max(6, limit/2))
				metadata := []domain.Track{}
				for _, t := range rows {
					metadata = append(metadata, domain.Track{Title: t.Title, Artists: []string{t.Artist.Name}, Album: t.Album.Title, ReleaseDate: t.ReleaseDate, ISRC: t.ISRC, DurationMs: t.Duration * 1000})
				}
				resolved, resolveErr := e.resolveCollectionMetadata(ctx, metadata, b)
				if resolveErr != nil {
					err = resolveErr
				}
				for i := range resolved {
					resolved[i].AnchorArtists = []string{p.seeds[page]}
					resolved[i].Graph = .7
				}
				return CandidatePage{resolved, page+1 < len(p.seeds)}, err
			}))
			sources = append(sources, wrap("deezer_related_releases", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
				if page >= len(p.seeds) {
					return CandidatePage{}, nil
				}
				if !b.Take() {
					return CandidatePage{}, errRequestBudget
				}
				anchor := p.seeds[page]
				neighbors, fetchErr := e.deezer.SimilarArtists(ctx, anchor, max(2, limit/6))
				out := []Candidate{}
				for _, neighbor := range neighbors {
					if !b.Take() {
						return CandidatePage{Candidates: out}, errRequestBudget
					}
					rows, err := e.deezer.ArtistRecentTracks(ctx, neighbor.Name, max(4, limit/4))
					if err != nil {
						fetchErr = err
					}
					metadata := []domain.Track{}
					for _, t := range rows {
						metadata = append(metadata, domain.Track{Title: t.Title, Artists: []string{t.Artist.Name}, Album: t.Album.Title, ReleaseDate: t.ReleaseDate, ISRC: t.ISRC, DurationMs: t.Duration * 1000})
					}
					resolved, err := e.resolveCollectionMetadata(ctx, metadata, b)
					if err != nil {
						fetchErr = err
					}
					for i := range resolved {
						resolved[i].AnchorArtists = []string{anchor}
						resolved[i].Graph = .65
					}
					out = append(out, resolved...)
				}
				return CandidatePage{out, page+1 < len(p.seeds)}, fetchErr
			}))
		}
		return sources
	}
	if e.trackSimilar != nil && (e.trackSimilarAvailable == nil || e.trackSimilarAvailable()) && len(anchors) > 0 {
		sources = append(sources, wrap("track_neighbors", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			if page >= len(anchors) {
				return CandidatePage{}, nil
			}
			if !b.Take() {
				return CandidatePage{}, errRequestBudget
			}
			seed := anchors[page]
			rows, err := e.trackSimilar(ctx, seed)
			out := []Candidate{}
			for rank, t := range rows {
				out = append(out, Candidate{Track: t, AnchorArtists: seed.Artists, Links: []intelligence.CandidateOrigin{{AnchorID: string(seed.Service) + ":" + seed.ID, AnchorArtists: seed.Artists, Strength: retrievalStrength(rank)}}})
			}
			return CandidatePage{out, page+1 < len(anchors)}, err
		}))
	}
	if e.audioMuseAvailable() && len(anchors) > 0 {
		sources = append(sources, wrap("audiomuse", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			if page >= len(anchors) {
				return CandidatePage{}, nil
			}
			if !b.Take() {
				return CandidatePage{}, errRequestBudget
			}
			seed := anchors[page]
			rows, err := e.audioMuseTracks(ctx, seed, max(4, limit/2))
			out := []Candidate{}
			for rank, t := range rows {
				out = append(out, Candidate{Track: t, AnchorArtists: seed.Artists, Links: []intelligence.CandidateOrigin{{AnchorID: string(seed.Service) + ":" + seed.ID, AnchorArtists: seed.Artists, Strength: retrievalStrength(rank)}}})
			}
			return CandidatePage{out, page+1 < len(anchors)}, err
		}))
	}
	if len(p.seeds) > 0 {
		providers := []string{"catalog"}
		if e.djSources != nil && e.djSearch != nil {
			providers = e.djSources()
		}
		for _, provider := range providers {
			if provider == "catalog" && e.search == nil {
				continue
			}
			sources = append(sources, wrap(provider+"_artist_catalog", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
				if page >= len(p.seeds) {
					return CandidatePage{}, nil
				}
				if !b.Take() {
					return CandidatePage{}, errRequestBudget
				}
				var rows []domain.Track
				var err error
				if provider == "catalog" {
					rows, err = e.search(ctx, p.seeds[page])
				} else {
					rows, err = e.djSearch(ctx, provider, p.seeds[page])
				}
				out := []Candidate{}
				for _, t := range rows {
					matched := false
					for _, a := range t.Artists {
						if identity.Normalize(a) == identity.Normalize(p.seeds[page]) {
							matched = true
						}
					}
					if matched {
						out = append(out, Candidate{Track: t, AnchorArtists: []string{p.seeds[page]}})
					}
				}
				return CandidatePage{out, page+1 < len(p.seeds)}, err
			}))
		}
		for _, provider := range []string{"lastfm", "deezer"} {
			if provider == "lastfm" && !e.lastfm.Available() {
				continue
			}
			if provider == "deezer" && (e.deezer == nil || !e.deezer.Available()) {
				continue
			}
			sources = append(sources, wrap(provider+"_graph", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
				if page >= len(p.seeds) {
					return CandidatePage{}, nil
				}
				if !b.Take() {
					return CandidatePage{}, errRequestBudget
				}
				anchor := p.seeds[page]
				neighbors := []string{}
				var fetchErr error
				if provider == "lastfm" {
					rows, err := e.lastfm.SimilarArtists(ctx, anchor, 3)
					fetchErr = err
					for _, a := range rows {
						neighbors = append(neighbors, a.Name)
					}
				} else {
					rows, err := e.deezer.SimilarArtists(ctx, anchor, 3)
					fetchErr = err
					for _, a := range rows {
						neighbors = append(neighbors, a.Name)
					}
				}
				if kind == CollectionDaily {
					neighbors = append(neighbors, anchor)
				}
				if kind == CollectionWeekly && len(neighbors) > 0 && b.Take() {
					if provider == "lastfm" {
						rows, err := e.lastfm.SimilarArtists(ctx, neighbors[0], 3)
						if err != nil {
							fetchErr = err
						}
						for _, a := range rows {
							neighbors = append(neighbors, a.Name)
						}
					} else {
						rows, err := e.deezer.SimilarArtists(ctx, neighbors[0], 3)
						if err != nil {
							fetchErr = err
						}
						for _, a := range rows {
							neighbors = append(neighbors, a.Name)
						}
					}
				}
				out := []Candidate{}
				for _, artist := range neighbors {
					if !b.Take() {
						return CandidatePage{Candidates: out}, errRequestBudget
					}
					metadata := []domain.Track{}
					if provider == "lastfm" {
						rows, err := e.lastfm.TopArtistTracks(ctx, artist, max(4, limit/3))
						if err != nil {
							fetchErr = err
						}
						for _, t := range rows {
							metadata = append(metadata, domain.Track{Title: t.Name, Artists: []string{t.Artist}})
						}
					} else {
						rows, err := e.deezer.TopArtistTracks(ctx, artist, max(4, limit/3))
						if err != nil {
							fetchErr = err
						}
						for _, t := range rows {
							metadata = append(metadata, domain.Track{Title: t.Title, Artists: []string{t.Artist}})
						}
					}
					resolved, resolveErr := e.resolveCollectionMetadata(ctx, metadata, b)
					if resolveErr != nil {
						fetchErr = resolveErr
					}
					for i := range resolved {
						resolved[i].Graph = .65
						resolved[i].AnchorArtists = []string{anchor}
					}
					out = append(out, resolved...)
				}
				return CandidatePage{out, page+1 < len(p.seeds)}, fetchErr
			}))
		}
	} else if e.deezer != nil && e.deezer.Available() {
		sources = append(sources, wrap("chart_cold_start", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			if page > 0 {
				return CandidatePage{}, nil
			}
			if !b.Take() {
				return CandidatePage{}, errRequestBudget
			}
			rows, err := e.deezer.CatalogChart(ctx, limit*3)
			metadata := []domain.Track{}
			for _, t := range rows {
				metadata = append(metadata, domain.Track{Title: t.Title, Artists: []string{t.Artist.Name}, DurationMs: t.Duration * 1000})
			}
			resolved, resolveErr := e.resolveCollectionMetadata(ctx, metadata, b)
			if resolveErr != nil {
				err = resolveErr
			}
			return CandidatePage{Candidates: resolved}, err
		}))
	}
	return sources
}
