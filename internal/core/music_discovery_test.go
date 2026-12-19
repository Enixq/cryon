package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/recommendations"
)

func TestIndependentPlaybackResolutionScenarios(t *testing.T) {
	tests := []struct {
		name, origin string
		setup        func(*App, map[domain.ServiceID]*versionService, *domain.Track)
		want         domain.ServiceID
		kind         domain.VersionKind
	}{
		{"deezer_to_vk", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			m[domain.ServiceVK].tracks = []domain.Track{versionTrack(domain.ServiceVK)}
		}, domain.ServiceVK, domain.VersionUnknown},
		{"lastfm_to_soundcloud", "lastfm", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			m[domain.ServiceSoundCloud].tracks = []domain.Track{versionTrack(domain.ServiceSoundCloud)}
		}, domain.ServiceSoundCloud, domain.VersionUnknown},
		{"yandex_only", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			m[domain.ServiceYandex].tracks = []domain.Track{versionTrack(domain.ServiceYandex)}
		}, domain.ServiceYandex, domain.VersionUnknown},
		{"yandex_discovery_disabled_playback_enabled", "lastfm", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			a.store.SettingSet(context.Background(), discoveryPolicyKey, `{"yandex":false}`)
			m[domain.ServiceYandex].tracks = []domain.Track{versionTrack(domain.ServiceYandex)}
		}, domain.ServiceYandex, domain.VersionUnknown},
		{"yandex_playback_disabled", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			setVersionPolicy(t, a, DJSourcePolicy{Enabled: map[domain.ServiceID]bool{domain.ServiceYandex: false}})
			m[domain.ServiceYandex].tracks = []domain.Track{versionTrack(domain.ServiceYandex)}
			m[domain.ServiceVK].tracks = []domain.Track{versionTrack(domain.ServiceVK)}
		}, domain.ServiceVK, domain.VersionUnknown},
		{"original_only_other_source", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			v := versionTrack(domain.ServiceSoundCloud)
			v.Title += " (Original Version)"
			v.ISRC = "USAAA2600001"
			m[domain.ServiceSoundCloud].tracks = []domain.Track{v}
		}, domain.ServiceSoundCloud, domain.VersionOriginal},
		{"yandex_clean_other_original", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			tr.Title += " (Clean)"
			tr.ISRC = "USAAA2600002"
			clean := *tr
			clean.Service = domain.ServiceYandex
			clean.ID = "clean"
			m[domain.ServiceYandex].tracks = []domain.Track{clean}
			original := versionTrack(domain.ServiceVK)
			original.Title += " (Original Version)"
			original.ISRC = "USAAA2600001"
			m[domain.ServiceVK].tracks = []domain.Track{original}
			setVersionPolicy(t, a, DJSourcePolicy{Priority: []domain.ServiceID{domain.ServiceYandex}})
		}, domain.ServiceVK, domain.VersionOriginal},
		{"unknown_is_not_original", "lastfm", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			m[domain.ServiceSoundCloud].tracks = []domain.Track{versionTrack(domain.ServiceSoundCloud)}
		}, domain.ServiceSoundCloud, domain.VersionUnknown},
		{"incompatible_isrc", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			tr.ISRC = "USAAA2600001"
			v := versionTrack(domain.ServiceVK)
			v.ISRC = "USAAA2600002"
			m[domain.ServiceVK].tracks = []domain.Track{v}
		}, "", domain.VersionUnknown},
		{"same_title_different_artist", "lastfm", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			v := versionTrack(domain.ServiceVK)
			v.Artists = []string{"Another Artist"}
			m[domain.ServiceVK].tracks = []domain.Track{v}
		}, "", domain.VersionUnknown},
		{"source_down_others_partial", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			m[domain.ServiceYandex].err = errors.New("offline")
			m[domain.ServiceSoundCloud].tracks = []domain.Track{versionTrack(domain.ServiceSoundCloud)}
			m[domain.ServiceSoundCloud].err = errors.New("partial response")
		}, domain.ServiceSoundCloud, domain.VersionUnknown},
		{"all_other_sources_down_yandex_fallback", "deezer", func(a *App, m map[domain.ServiceID]*versionService, tr *domain.Track) {
			for id, s := range m {
				if id != domain.ServiceYandex {
					s.err = errors.New("offline")
				}
			}
			m[domain.ServiceYandex].tracks = []domain.Track{versionTrack(domain.ServiceYandex)}
		}, domain.ServiceYandex, domain.VersionUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, m := versionApp(t)
			anchor := versionTrack(domain.ServiceID(tt.origin))
			anchor.Genre = "rock"
			anchor.Tags = []string{"indie"}
			anchor.DiscoverySources = []string{tt.origin}
			tt.setup(a, m, &anchor)
			d := DJDiagnostic{}
			tracks, candidates := a.resolveMusicVersions(context.Background(), []domain.Track{anchor}, []intelligence.Candidate{versionCandidate(anchor)}, &d, false)
			if tt.want == "" {
				if len(tracks) != 0 {
					t.Fatal("wrong recording admitted", tracks)
				}
				return
			}
			if len(tracks) != 1 || tracks[0].Service != tt.want || tracks[0].VersionInfo.Kind != tt.kind {
				t.Fatal(tracks, d)
			}
			if len(tracks[0].DiscoverySources) != 1 || tracks[0].DiscoverySources[0] != tt.origin || tracks[0].PlaybackReason == "" {
				t.Fatal("lost discovery/selection evidence", tracks)
			}
			if score, _ := identity.MatchRecording(anchor, tracks[0]); score > 0 && (tracks[0].Genre != "rock" || len(tracks[0].Tags) != 1 || tracks[0].Tags[0] != "indie") {
				t.Fatal("recording metadata lost during playback resolution", tracks[0])
			}
			if tt.name == "yandex_clean_other_original" {
				if len(tracks[0].Alternatives) != 2 || tracks[0].ISRC != "USAAA2600001" {
					t.Fatal("alternatives merged", tracks)
				}
				if candidates[0].PlaybackCandidates[0].CanonicalTrackID == candidates[0].PlaybackCandidates[1].CanonicalTrackID {
					t.Fatal("different edit shares recording identity")
				}
			}
			raw, _ := json.Marshal(d)
			if strings.Contains(string(raw), "http") || strings.Contains(string(raw), "secret") {
				t.Fatal("unsafe diagnostic", string(raw))
			}
		})
	}
}

func TestIndependentDiscoveryThreeCatalogsAndToggleCombinations(t *testing.T) {
	for _, test := range []struct {
		name                string
		discovery, playback bool
	}{{"all_enabled", true, true}, {"yandex_discovery_off_playback_on", false, true}, {"yandex_discovery_on_playback_off", true, false}} {
		t.Run(test.name, func(t *testing.T) {
			a, m := versionApp(t)
			ctx := context.Background()
			anchor := versionTrack(domain.ServiceLocal)
			anchor.ID = "seed"
			a.store.FavoriteAdd(ctx, anchor)
			for _, id := range []domain.ServiceID{domain.ServiceYandex, domain.ServiceVK, domain.ServiceSoundCloud} {
				v := versionTrack(id)
				v.ISRC = "USAAA2600001"
				m[id].tracks = []domain.Track{v}
			}
			raw, _ := json.Marshal(map[string]bool{"yandex": test.discovery})
			a.store.SettingSet(ctx, discoveryPolicyKey, string(raw))
			setVersionPolicy(t, a, DJSourcePolicy{Enabled: map[domain.ServiceID]bool{domain.ServiceYandex: test.playback}})
			a.configureIndependentDiscovery()
			result, err := a.reco.Generate(ctx, recommendations.CollectionDaily, 1)
			if err != nil || len(result.Tracks) != 1 {
				t.Fatal(result, err)
			}
			found := map[string]bool{}
			for _, s := range result.Diagnostic.Sources {
				if s.Candidates > 0 && s.Provider != "library" {
					found[s.Provider] = true
				}
			}
			if found["yandex"] != test.discovery || !found["vk"] || !found["soundcloud"] {
				t.Fatal("source participation", result.Diagnostic.Sources)
			}
			if !test.playback && result.Tracks[0].Service == domain.ServiceYandex {
				t.Fatal("disabled playback used")
			}
			if len(result.Tracks[0].DiscoverySources) < 2 {
				t.Fatal("lost three-catalog provenance", result.Tracks)
			}
		})
	}
}

func TestIndependentPreferencesAndSourceSettingsPersist(t *testing.T) {
	a, m := versionApp(t)
	ctx := context.Background()
	v := versionTrack(domain.ServiceSoundCloud)
	v.VersionInfo = domain.VersionInfo{Kind: domain.VersionOriginal, ContentRating: domain.ContentExplicit, Confidence: 1, Evidence: "fixture_provider"}
	clean := versionTrack(domain.ServiceYandex)
	clean.VersionInfo = domain.VersionInfo{Kind: domain.VersionClean, ContentRating: domain.ContentClean, Confidence: 1, Evidence: "fixture_provider"}
	m[domain.ServiceSoundCloud].tracks = []domain.Track{v}
	m[domain.ServiceYandex].tracks = []domain.Track{clean}
	if len(identity.GroupTracks([]domain.Track{v, clean})) != 2 {
		t.Fatal("explicit and clean merged")
	}
	anchor := clean
	anchor.Service = "deezer"
	d := DJDiagnostic{}
	first, _ := a.resolveMusicVersions(ctx, []domain.Track{anchor}, nil, &d, false)
	if len(first) != 1 || first[0].Service != domain.ServiceSoundCloud {
		t.Fatal(first)
	}
	before := a.musicPolicyRevision(ctx)
	p := identity.DefaultVersionPreferences()
	p.ExplicitPolicy = "avoid"
	if err := a.SetPlaybackPreferences(PlaybackPreferences{Versions: &p}); err != nil {
		t.Fatal(err)
	}
	if a.musicPolicyRevision(ctx) == before {
		t.Fatal("policy did not invalidate cached editions")
	}
	d = DJDiagnostic{}
	next, _ := a.resolveMusicVersions(ctx, []domain.Track{anchor}, nil, &d, false)
	if len(next) != 1 || next[0].Service != domain.ServiceYandex {
		t.Fatal(next)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/music/sources", strings.NewReader(`{"discovery":{"yandex":false},"playback":{"yandex":true}}`))
	rec := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if a.discoveryPolicy(ctx)["yandex"] || !a.djSourcePolicy(ctx).Enabled[domain.ServiceYandex] || a.playbackPreferences().Versions.ExplicitPolicy != "avoid" {
		t.Fatal("settings overwritten")
	}
}

func TestIndependentDJInternalDeadlineRetainsCompletedCatalogPages(t *testing.T) {
	a, m := versionApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	for i := 0; i < 8; i++ {
		track := versionTrack(domain.ServiceLocal)
		track.ID = fmt.Sprint(i)
		track.Artists = []string{fmt.Sprint("Artist ", i)}
		if err := a.store.FavoriteAdd(ctx, track); err != nil {
			t.Fatal(err)
		}
	}
	rows := []domain.Track{}
	for i := 0; i < 8; i++ {
		track := versionTrack(domain.ServiceVK)
		track.ID = fmt.Sprint(i)
		track.Title = "New Song " + fmt.Sprint(i)
		track.Artists = []string{fmt.Sprint("Artist ", i)}
		rows = append(rows, track)
	}
	m[domain.ServiceVK].tracks = rows
	m[domain.ServiceYouTube].wait = true
	a.configureIndependentDiscovery()
	in := intelligence.PlanningInput{Scope: intelligence.Scope{RequestID: "partial", SessionID: "partial"}, Taste: a.reco.IntelligenceTaste(ctx), Session: intelligence.SessionProfile{Mode: intelligence.RadioInfinite}, Channels: a.reco.DJChannels()}
	d := DJDiagnostic{}
	out := a.coordinateDJ(ctx, DJConfig{}, in, djRadioRequest{Mode: intelligence.RadioInfinite, Limit: 20}, nil, nil, &d)
	found := false
	for _, s := range d.Searches {
		if s.Source == "cryon/discovery" && s.Found > 0 {
			found = true
		}
	}
	if !found || len(out.tracks) == 0 || ctx.Err() != nil {
		t.Fatal("completed discovery discarded at internal deadline", d.Searches, len(out.tracks), ctx.Err())
	}
}

func TestIndependentArtistCatalogDoesNotInventSimilarityEvidence(t *testing.T) {
	a, m := versionApp(t)
	ctx := context.Background()
	seed := versionTrack(domain.ServiceLocal)
	if err := a.store.FavoriteAdd(ctx, seed); err != nil {
		t.Fatal(err)
	}
	candidate := versionTrack(domain.ServiceVK)
	candidate.Title = "Another Song"
	m[domain.ServiceVK].tracks = []domain.Track{candidate}
	a.configureIndependentDiscovery()
	step := intelligence.SearchStep{Channel: intelligence.Channel{Provider: "cryon", Capability: "discovery"}, Limit: 20}
	tracks, origins, err := a.reco.ExecuteDJTool(ctx, step, seed)
	if err != nil || len(tracks) == 0 {
		t.Fatal(tracks, err)
	}
	if len(origins[djTrackID(candidate)]) > 0 {
		t.Fatal("artist text search invented graph edge", origins)
	}
	neighbor := candidate
	neighbor.Service = domain.ServiceYandex
	a.reco.SetTrackSimilarity(func(context.Context, domain.Track) ([]domain.Track, error) { return []domain.Track{neighbor}, nil })
	_, origins, err = a.reco.ExecuteDJTool(ctx, step, seed)
	if err != nil || len(origins[djTrackID(neighbor)]) == 0 || origins[djTrackID(neighbor)][0].Strength != 1 {
		t.Fatal("real graph evidence lost", origins, err)
	}
}

func TestOrdinaryPlaybackDiagnosticCountsFinalListRatherThanReserve(t *testing.T) {
	a, m := versionApp(t)
	ctx := context.Background()
	seed := versionTrack(domain.ServiceLocal)
	a.store.FavoriteAdd(ctx, seed)
	v := versionTrack(domain.ServiceVK)
	v.Title = "Fresh Song"
	m[domain.ServiceVK].tracks = []domain.Track{v}
	a.configureIndependentDiscovery()
	result, err := a.reco.Generate(ctx, recommendations.CollectionDaily, 1)
	if err != nil || len(result.Tracks) != 1 {
		t.Fatal(result, err)
	}
	count := 0
	playable := 0
	for _, s := range result.Diagnostic.PlaybackSources {
		count += s.Selected
		playable += s.Playable
	}
	if count != 1 || playable < 2 {
		t.Fatal("reserve reported as final playlist", result.Diagnostic.PlaybackSources)
	}
}

func TestIndependentEmptyRadarKeepsDiscoveryExplanation(t *testing.T) {
	a, _ := versionApp(t)
	ctx := context.Background()
	a.configureIndependentDiscovery()
	result, err := a.reco.Generate(ctx, recommendations.CollectionRadar, 1)
	if err != nil || result.Diagnostic.EmptyReason == "no_verified_playback_version" || result.Diagnostic.Ranked != 0 {
		t.Fatal("playback masked empty discovery", result.Diagnostic, err)
	}
}
