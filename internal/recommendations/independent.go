package recommendations

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/services/deezer"
)

// DiscoveryConfig supplies catalog capabilities and a separate playback stage.
// It is installed once. Callbacks read the current local policy per request.
type DiscoveryConfig struct {
	Enabled   func(context.Context, string) bool
	Providers func(context.Context) []string
	Search    func(context.Context, string, string) ([]domain.Track, error)
	Releases  func(context.Context, Profile, int) []CandidateSource
	Revision  func(context.Context) string
	Resolve   func(context.Context, []Candidate, int) ([]domain.Track, []SourceDiagnostic)
}

func (e *Engine) SetIndependentDiscovery(c DiscoveryConfig) { e.discovery = &c }
func (e *Engine) IndependentDiscovery() bool                { return e != nil && e.discovery != nil }
func (e *Engine) discoveryEnabled(ctx context.Context, p string) bool {
	return e.discovery == nil || e.discovery.Enabled == nil || e.discovery.Enabled(ctx, p)
}
func (e *Engine) discoveryRevision(ctx context.Context) string {
	if e.discovery != nil && e.discovery.Revision != nil {
		return e.discovery.Revision(ctx)
	}
	return "legacy"
}

func metadataCandidate(t domain.Track, provider string) Candidate {
	if t.Service == "" {
		t.Service = domain.ServiceID(provider)
	}
	if t.ID == "" {
		t.ID = fmt.Sprintf("metadata_%x", sha256.Sum256([]byte(strings.Join(t.Artists, "|")+"|"+t.Title+"|"+t.ISRC)))
	}
	t.VersionInfo = identity.DescribeVersion(t)
	return Candidate{Track: t, DiscoveryOnly: true}
}

// All acquisition paths return metadata. Neither a stream lookup nor a
// preferred playback provider can restrict this pool.
func (e *Engine) independentSources(p Profile, kind CollectionKind, limit int) []CandidateSource {
	library := p.library
	if p.Snapshot != nil {
		library = rankedLocalCandidates(p, library)
	}
	wrap := func(provider, function string, fetch func(context.Context, int, *RequestBudget) (CandidatePage, error)) CandidateSource {
		name := provider + "_" + function
		return CandidateSource{Name: name, Provider: provider, Function: function, Fetch: func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			if provider != "library" && !e.discoveryEnabled(ctx, provider) {
				return CandidatePage{}, nil
			}
			key := fmt.Sprintf("discovery:v1:%s:%s:%d:%d:%s:%x", kind, name, page, limit, e.discoveryRevision(ctx), sha256.Sum256([]byte(fmt.Sprint(p.SeedTracks(16), p.seeds))))
			if provider != "library" && e.store != nil {
				if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
					var saved CandidatePage
					if json.Unmarshal([]byte(raw), &saved) == nil {
						for i := range saved.Candidates {
							saved.Candidates[i].Track.FromCache = true
						}
						return saved, nil
					}
				}
			}
			got, err := fetch(ctx, page, b)
			for i := range got.Candidates {
				c := &got.Candidates[i]
				c.DiscoveryOnly = true
				c.Origins = append(c.Origins, name)
				c.Track.DiscoverySources = appendUnique(c.Track.DiscoverySources, provider)
				c.Track.VersionInfo = identity.DescribeVersion(c.Track)
			}
			if provider != "library" && e.store != nil && err == nil && len(got.Candidates) > 0 {
				data, _ := json.Marshal(got)
				_ = e.store.RecoCacheSet(ctx, key, string(data), 6*time.Hour)
			}
			return got, err
		}}
	}
	sources := []CandidateSource{wrap("library", "local_signals", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
		start := page * limit * 2
		if start >= len(library) {
			return CandidatePage{}, nil
		}
		end := min(len(library), start+limit*2)
		out := []Candidate{}
		for _, t := range library[start:end] {
			out = append(out, metadataCandidate(t, string(t.Service)))
		}
		return CandidatePage{Candidates: out, More: end < len(library)}, nil
	})}
	seeds := p.SeedArtists(16)
	anchors := p.SeedTracks(16)
	// Only this adapter actually implements track neighbors. It is an
	// independent branch, rather than the root of the other catalog branches.
	if kind != CollectionRadar && e.trackSimilar != nil && (e.trackSimilarAvailable == nil || e.trackSimilarAvailable()) {
		sources = append(sources, wrap("yandex", "similar_tracks", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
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
				c := metadataCandidate(t, "yandex")
				c.AnchorArtists = seed.Artists
				c.Links = []intelligence.CandidateOrigin{{AnchorID: string(seed.Service) + ":" + seed.ID, AnchorArtists: seed.Artists, Strength: retrievalStrength(rank)}}
				out = append(out, c)
			}
			return CandidatePage{Candidates: out, More: page+1 < len(anchors)}, err
		}))
	}
	if kind != CollectionRadar && e.audioMuseAvailable() {
		sources = append(sources, wrap("audiomuse", "similar_tracks", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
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
				c := metadataCandidate(t, "audiomuse")
				c.AnchorArtists = seed.Artists
				c.Links = []intelligence.CandidateOrigin{{AnchorID: string(seed.Service) + ":" + seed.ID, AnchorArtists: seed.Artists, Strength: retrievalStrength(rank)}}
				out = append(out, c)
			}
			return CandidatePage{Candidates: out, More: page+1 < len(anchors)}, err
		}))
	}
	for _, provider := range []string{"deezer", "lastfm"} {
		if provider == "deezer" && (e.deezer == nil || !e.deezer.Available()) {
			continue
		}
		if provider == "lastfm" && (e.lastfm == nil || !e.lastfm.Available()) {
			continue
		}
		if kind == CollectionRadar && provider == "lastfm" {
			continue
		} // no verified release-date catalog
		function := "artist_graph"
		if kind == CollectionRadar {
			function = "releases"
		}
		sources = append(sources, wrap(provider, function, func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
			if page >= len(seeds) {
				if page == 0 && provider == "deezer" && kind != CollectionRadar {
					if !b.Take() {
						return CandidatePage{}, errRequestBudget
					}
					rows, err := e.deezer.CatalogChart(ctx, limit*2)
					out := []Candidate{}
					for _, t := range rows {
						out = append(out, metadataCandidate(t.Metadata(), provider))
					}
					return CandidatePage{Candidates: out}, err
				}
				return CandidatePage{}, nil
			}
			anchor := seeds[page]
			artists := []string{}
			var fetchErr error
			if kind == CollectionDaily || kind == CollectionRadar {
				artists = append(artists, anchor)
			}
			if !b.Take() {
				return CandidatePage{}, errRequestBudget
			}
			if provider == "lastfm" {
				rows, err := e.lastfm.SimilarArtists(ctx, anchor, 3)
				fetchErr = err
				for _, a := range rows {
					artists = append(artists, a.Name)
				}
			} else {
				rows, err := e.deezer.SimilarArtists(ctx, anchor, 3)
				fetchErr = err
				for _, a := range rows {
					artists = append(artists, a.Name)
				}
			}
			out := []Candidate{}
			for rank, artist := range artists {
				if !b.Take() {
					return CandidatePage{Candidates: out}, errRequestBudget
				}
				metadata := []domain.Track{}
				if provider == "lastfm" {
					rows, err := e.lastfm.TopArtistTracks(ctx, artist, max(4, limit/2))
					if err != nil {
						fetchErr = err
					}
					for _, t := range rows {
						metadata = append(metadata, domain.Track{Title: t.Name, Artists: []string{t.Artist}})
					}
				} else {
					var rows []deezer.CatalogTrack
					var err error
					if kind == CollectionRadar {
						rows, err = e.deezer.ArtistRecentTracks(ctx, artist, max(4, limit/2))
					} else {
						rows, err = e.deezer.TopCatalogTracks(ctx, artist, max(4, limit/2))
					}
					if err != nil {
						fetchErr = err
					}
					for _, t := range rows {
						metadata = append(metadata, t.Metadata())
					}
				}
				for _, t := range metadata {
					c := metadataCandidate(t, provider)
					c.AnchorArtists = []string{anchor}
					c.Graph = retrievalStrength(rank)
					out = append(out, c)
				}
			}
			return CandidatePage{Candidates: out, More: page+1 < len(seeds)}, fetchErr
		}))
	}
	if kind == CollectionRadar {
		if e.discovery.Releases != nil {
			for _, s := range e.discovery.Releases(context.Background(), p, limit) {
				source := s
				provider := source.Provider
				if provider == "" {
					provider = strings.Split(source.Name, "_")[0]
				}
				sources = append(sources, wrap(provider, "release_catalog", source.Fetch))
			}
		}
		return sources
	}
	if e.discovery.Providers != nil && e.discovery.Search != nil {
		for _, provider := range e.discovery.Providers(context.Background()) {
			sources = append(sources, wrap(provider, "artist_catalog", func(ctx context.Context, page int, b *RequestBudget) (CandidatePage, error) {
				if page >= len(seeds) {
					return CandidatePage{}, nil
				}
				if !b.Take() {
					return CandidatePage{}, errRequestBudget
				}
				rows, err := e.discovery.Search(ctx, provider, seeds[page])
				out := []Candidate{}
				for _, t := range rows {
					for _, a := range t.Artists {
						if identity.Normalize(a) == identity.Normalize(seeds[page]) {
							c := metadataCandidate(t, provider)
							c.AnchorArtists = []string{seeds[page]}
							out = append(out, c)
							break
						}
					}
				}
				return CandidatePage{Candidates: out, More: page+1 < len(seeds)}, err
			}))
		}
	}
	return sources
}
func appendUnique(a []string, values ...string) []string {
	for _, v := range values {
		found := false
		for _, x := range a {
			if x == v {
				found = true
				break
			}
		}
		if !found {
			a = append(a, v)
		}
	}
	return a
}

// DJ and the ordinary collections use exactly the same metadata discovery.
func (e *Engine) independentDJPool(ctx context.Context, limit int) []domain.Track {
	p := e.CollectionProfile(ctx, time.Now())
	b := newRequestBudget(48)
	// Reserve time for filtering and returning completed pages before the
	// coordinator's seven-second tool deadline. Its cancellation is a client
	// cancellation, unlike this internal acquisition deadline.
	acquireCtx, stop := context.WithTimeout(ctx, 5500*time.Millisecond)
	rows, diag := acquire(acquireCtx, e.independentSources(p, CollectionPersonal, max(10, limit)), b, max(80, limit*4))
	stop()
	if recorder, _ := ctx.Value(discoveryDiagnosticKey{}).(*discoveryDiagnosticRecorder); recorder != nil {
		recorder.Lock()
		recorder.rows = diag
		recorder.Unlock()
	}
	out := []domain.Track{}
	for _, c := range rows {
		if p.recordingBlocked(c.Track) || trackArtistBlocked(c.Track, p.blockedArtists) {
			continue
		}
		out = append(out, c.Track)
		for _, anchor := range c.AnchorArtists {
			if c.Graph > 0 {
				recordMusicalOrigin(ctx, c.Track, "artist:"+identity.Normalize(anchor), c.Graph, anchor)
			}
		}
		for _, link := range c.Links {
			recordMusicalOrigin(ctx, c.Track, link.AnchorID, link.Strength, link.AnchorArtists...)
		}
	}
	return out
}

type discoveryDiagnosticKey struct{}
type discoveryDiagnosticRecorder struct {
	sync.Mutex
	rows []SourceDiagnostic
}

func (e *Engine) DiscoveryContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, discoveryDiagnosticKey{}, &discoveryDiagnosticRecorder{})
}
func (e *Engine) DiscoveryDiagnostics(ctx context.Context) []SourceDiagnostic {
	r, _ := ctx.Value(discoveryDiagnosticKey{}).(*discoveryDiagnosticRecorder)
	if r == nil {
		return nil
	}
	r.Lock()
	defer r.Unlock()
	return append([]SourceDiagnostic{}, r.rows...)
}

func providersForCandidate(c Candidate) []string {
	out := append([]string{}, c.Track.DiscoverySources...)
	for _, origin := range c.Origins {
		provider := strings.Split(origin, "_")[0]
		if provider != "library" {
			out = appendUnique(out, provider)
		}
	}
	return out
}
func onlyYandexDiscovery(rows []SourceDiagnostic) bool {
	seen := false
	for _, s := range rows {
		if s.Provider == "library" || s.Candidates == 0 {
			continue
		}
		if s.Provider != "yandex" {
			return false
		}
		seen = true
	}
	return seen
}
func preferWorkVersions(rows []Candidate, prefs func() identity.Preferences) []Candidate {
	p := identity.DefaultVersionPreferences()
	if prefs != nil {
		if v := prefs().Versions; v != nil {
			p = *v
		}
	}
	out := []Candidate{}
	for _, c := range rows {
		found := -1
		for i, x := range out {
			if identity.WorkEquivalent(c.Track, x.Track) {
				found = i
				break
			}
		}
		if found < 0 {
			out = append(out, c)
			continue
		}
		previous := out[found]
		if identity.VersionPriority(c.Track, p) > identity.VersionPriority(previous.Track, p) {
			out[found] = c
			out[found].Versions = append(out[found].Versions, previous.Versions...)
			out[found].Origins = appendUnique(out[found].Origins, previous.Origins...)
		} else {
			out[found].Versions = append(out[found].Versions, c.Versions...)
			out[found].Origins = appendUnique(out[found].Origins, c.Origins...)
		}
	}
	return out
}
