package core

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/recommendations"
)

const discoveryPolicyKey = "music.discoverySources"

var discoveryProviders = []string{"deezer", "lastfm", "yandex", "vk", "soundcloud", "youtube", "spotify"}

type MusicSourceCapability struct {
	ID         string   `json:"id"`
	Discovery  bool     `json:"discovery"`
	Playback   bool     `json:"playback"`
	Ready      bool     `json:"ready"`
	Functions  []string `json:"functions"`
	Limitation string   `json:"limitation,omitempty"`
}

func (a *App) discoveryPolicy(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if a.store != nil {
		raw, _, _ := a.store.SettingGet(ctx, discoveryPolicyKey)
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = map[string]bool{}
	}
	for _, id := range discoveryProviders {
		if _, ok := out[id]; !ok {
			out[id] = true
		}
	}
	return out
}
func (a *App) musicPolicyRevision(ctx context.Context) string {
	// Only policy, never credentials or private listening history, enters this hash.
	payload, _ := json.Marshal([]any{a.discoveryPolicy(ctx), a.djSourcePolicy(ctx), a.playbackPreferences()})
	return fmt.Sprintf("%x", sha256.Sum256(payload))[:20]
}
func (a *App) musicCapabilities(ctx context.Context) []MusicSourceCapability {
	discovery := a.discoveryPolicy(ctx)
	playback := a.djSourcePolicy(ctx)
	out := []MusicSourceCapability{}
	for _, id := range discoveryProviders {
		c := MusicSourceCapability{ID: id, Discovery: discovery[id], Playback: playback.Enabled[domain.ServiceID(id)], Functions: []string{"track_search", "metadata", "version_labels"}}
		svc := a.registry[domain.ServiceID(id)]
		c.Ready = svc != nil
		if auth, ok := svc.(interface{ HasToken() bool }); ok {
			c.Ready = auth.HasToken()
		}
		switch id {
		case "deezer":
			c.Ready = true
			c.Playback = false
			c.Functions = []string{"artist_search", "artist_tracks", "similar_artists", "releases", "metadata", "isrc", "content_rating", "version_labels"}
			c.Limitation = "Только метаданные; preview не используется для воспроизведения"
		case "lastfm":
			c.Ready = a.reco != nil && a.reco.LastFMAvailable()
			c.Playback = false
			c.Functions = []string{"similar_tracks", "similar_artists", "artist_tracks", "metadata", "version_labels"}
			c.Limitation = "Нужен API key; нет потоков, ISRC и проверенных дат релизов"
		case "yandex":
			c.Functions = append(c.Functions, "artist_search", "artist_tracks", "similar_tracks", "releases", "content_rating", "playback")
			c.Limitation = "Авторизация; доступность потока проверяется отдельно"
		case "spotify":
			c.Playback = false
			if auth, ok := svc.(interface{ HasCredentials() bool }); ok {
				c.Ready = auth.HasCredentials()
			}
			c.Functions = append(c.Functions, "artist_search", "artist_tracks", "releases", "isrc", "content_rating")
			c.Limitation = "Каталог с credentials; прямой поток Spotify DRM не поддерживается"
		case "vk":
			c.Functions = append(c.Functions, "playback")
			c.Limitation = "Существующая авторизованная web-сессия; нет адаптера графа похожести/релизов"
		case "soundcloud", "youtube":
			c.Functions = append(c.Functions, "artist_search", "artist_tracks", "playback")
			c.Limitation = "Поиск и каталоги существующего адаптера; граф похожести и свежесть не предполагаются"
		}
		out = append(out, c)
	}
	return out
}

func (a *App) configureIndependentDiscovery() {
	if a.reco == nil {
		return
	}
	a.reco.SetIndependentDiscovery(recommendations.DiscoveryConfig{
		Enabled: func(ctx context.Context, id string) bool { return a.discoveryPolicy(ctx)[id] },
		Providers: func(ctx context.Context) []string {
			out := []string{}
			for _, c := range a.musicCapabilities(ctx) {
				if c.ID != "deezer" && c.ID != "lastfm" && c.Ready && c.Discovery {
					out = append(out, c.ID)
				}
			}
			sort.Strings(out)
			return out
		},
		Search: func(ctx context.Context, provider, query string) ([]domain.Track, error) {
			if !a.discoveryPolicy(ctx)[provider] {
				return nil, nil
			}
			svc := a.registry[domain.ServiceID(provider)]
			if svc == nil {
				return nil, nil
			}
			rows, _, err := a.searchDJVersions(ctx, svc, query, a.sourceCacheScope(ctx))
			return rows, err
		},
		Releases: func(ctx context.Context, p recommendations.Profile, limit int) []recommendations.CandidateSource {
			return a.newReleaseSourcesForSeeds(ctx, limit, p.SeedArtists(16))
		},
		Revision: a.musicPolicyRevision,
		Resolve:  a.resolveCollectionVersions,
	})
}
func (a *App) invalidateRecommendationSettings(ctx context.Context) {
	// The policy hash invalidates ordinary editions, catalog and offline pools.
	// Existing DJ revision handling cancels prepared/pending queues locally.
	if a.reco != nil {
		_ = a.ConfigureIntelligence(a.djConfig(ctx))
	}
}
func (a *App) handleMusicSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeAPIError(w, 405, "требуется GET или POST")
		return
	}
	if r.Method == http.MethodPost {
		var p struct {
			Discovery map[string]bool           `json:"discovery"`
			Playback  map[domain.ServiceID]bool `json:"playback"`
		}
		if decodeAPIJSON(w, r, &p) != nil {
			return
		}
		valid := map[string]bool{}
		for _, id := range discoveryProviders {
			valid[id] = true
		}
		for id := range p.Discovery {
			if !valid[id] {
				writeAPIError(w, 400, "неизвестный источник Discovery")
				return
			}
		}
		for id := range p.Playback {
			found := false
			for _, supported := range djVersionSources {
				if id == supported {
					found = true
				}
			}
			if !found {
				writeAPIError(w, 400, "источник не поддерживает прямое воспроизведение")
				return
			}
		}
		if a.store == nil {
			writeAPIError(w, 503, "хранилище недоступно")
			return
		}
		discovery := a.discoveryPolicy(r.Context())
		for id, on := range p.Discovery {
			discovery[id] = on
		}
		playback := a.djSourcePolicy(r.Context())
		for id, on := range p.Playback {
			playback.Enabled[id] = on
		}
		for key, value := range map[string]any{discoveryPolicyKey: discovery, djSourcePolicyKey: playback} {
			data, _ := json.Marshal(value)
			if a.store.SettingSet(r.Context(), key, string(data)) != nil {
				writeAPIError(w, 500, "не удалось сохранить источники")
				return
			}
		}
		a.invalidateRecommendationSettings(r.Context())
	}
	writeAPIJSON(w, 200, map[string]any{"discovery": a.discoveryPolicy(r.Context()), "playback": a.djSourcePolicy(r.Context()).Enabled, "sources": a.musicCapabilities(r.Context())})
}

func (a *App) resolveCollectionVersions(ctx context.Context, rows []recommendations.Candidate, limit int) ([]domain.Track, []recommendations.SourceDiagnostic) {
	tracks := []domain.Track{}
	candidates := []intelligence.Candidate{}
	for _, row := range rows {
		tracks = append(tracks, row.Track)
		candidates = append(candidates, intelligence.Candidate{Track: djSummary(row.Track), CanonicalID: row.CanonicalID, PlaybackCandidates: row.Versions})
	}
	d := DJDiagnostic{}
	resolved, _ := a.resolveMusicVersions(ctx, tracks, candidates, &d, false)
	if len(resolved) > limit {
		resolved = resolved[:limit]
	}
	out := []recommendations.SourceDiagnostic{}
	for _, s := range d.Sources {
		d := recommendations.SourceDiagnostic{Name: string(s.Source), Provider: string(s.Source), Function: "playback_resolution", Queries: int64(s.Queries), Candidates: s.Found, Unique: s.Unique, Playable: s.Playable, Selected: s.Chosen, Cached: s.Cached, Original: s.Original, Clean: s.Clean, Censored: s.Censored, RadioEdit: s.RadioEdit, Unknown: s.Unknown, Used: s.SearchAttempted || s.Playable > 0}
		d.Selected = 0
		for _, track := range resolved {
			if track.Service == s.Source {
				d.Selected++
			}
		}
		for reason, n := range s.Reasons {
			if n > 0 {
				if reason == "search_error" || reason == "search_timeout" || reason == "rate_limited" || reason == "stream_unavailable" {
					d.Errors = append(d.Errors, reason)
				}
			}
		}
		d.Rejections = s.Reasons
		sort.Strings(d.Errors)
		out = append(out, d)
	}
	return resolved, out
}

func versionSearchTitle(t domain.Track) string {
	// Remove only an identified trailing version label for work-level search.
	// MatchRecording still checks the returned phonogram; this is not identity.
	if identity.DescribeVersion(t).Kind != domain.VersionUnknown || identity.DescribeVersion(t).ContentRating != domain.ContentUnknown {
		for _, open := range []string{" (", " ["} {
			if i := strings.LastIndex(t.Title, open); i > 0 && (strings.HasSuffix(t.Title, ")") || strings.HasSuffix(t.Title, "]")) {
				return t.Title[:i]
			}
		}
	}
	return t.Title
}
