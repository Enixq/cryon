package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Cryon2/internal/config"
	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/logging"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/services"
	"Cryon2/internal/services/deezer"
	"Cryon2/internal/services/lastfm"
	"Cryon2/internal/services/yandex"
	"Cryon2/internal/store/sqlite"
)

// Opt-in catalog/stream checks on a disposable profile copy. No director or AI
// client is constructed. The report omits credentials, history and stream URLs.
func TestLiveCopiedIndependentDiscovery(t *testing.T) {
	source := os.Getenv("CRYON_INDEPENDENT_LIVE_COPY")
	if source == "" {
		t.Skip("requires an existing private database copy")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal("copy unavailable")
	}
	path := filepath.Join(t.TempDir(), "profile.db")
	if os.WriteFile(path, data, 0600) != nil {
		t.Fatal("cannot copy profile")
	}
	logging.SetDataDirOverride(t.TempDir())
	defer logging.SetDataDirOverride("")
	st := sqlite.OpenPath(path)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if st.Init(ctx) != nil {
		t.Fatal("copy initialization failed")
	}
	defer st.Close()
	registry, local := services.BuildRegistry(config.Config{})
	a := &App{ctx: ctx, store: st, registry: registry, local: local, platform: nullHost{}}
	a.reco = recommendations.New(st, lastfm.New(""), deezer.New(), nil)
	a.restoreYandexToken(ctx)
	a.restoreServiceCredentials(ctx)
	a.restoreLastFMKey(ctx)
	if ya, ok := registry[domain.ServiceYandex].(*yandex.Service); ok {
		a.reco.SetTrackSimilarity(ya.SimilarTracks)
		a.reco.SetTrackSimilarityAvailability(ya.HasToken)
	}
	a.reco.SetDJPlaybackPreferences(a.playbackPreferences)
	a.configureIndependentDiscovery()
	report := map[string]any{"aiRequests": 0, "capabilities": a.musicCapabilities(ctx)}
	kinds := []recommendations.CollectionKind{recommendations.CollectionDaily, recommendations.CollectionPersonal, recommendations.CollectionWeekly, recommendations.CollectionRadar}
	if os.Getenv("CRYON_INDEPENDENT_LIVE_DJ_ONLY") == "1" {
		kinds = nil
	}
	for _, kind := range kinds {
		result, err := a.reco.Generate(ctx, kind, 20)
		if err != nil {
			t.Log("collection returned error", kind)
		}
		distribution := map[domain.ServiceID]int{}
		examples := []domain.Track{}
		for _, tr := range result.Tracks {
			distribution[tr.Service]++
			if tr.Service != domain.ServiceYandex {
				tr.ID = ""
				tr.Alternatives = nil
				tr.ExternalURL = ""
				tr.ArtworkURL = ""
				examples = append(examples, tr)
			}
		}
		report[string(kind)] = map[string]any{"diagnostic": result.Diagnostic, "playbackDistribution": distribution, "nonYandexExamples": examples}
		t.Logf("%s: raw=%d normalized=%d ranked=%d final=%d streams=%v", kind, result.Diagnostic.Raw, result.Diagnostic.Normalized, result.Diagnostic.Ranked, len(result.Tracks), distribution)
	}
	in := intelligence.PlanningInput{Scope: intelligence.Scope{RequestID: "independent-live", SessionID: "independent-live"}, Taste: a.reco.IntelligenceTaste(ctx), Session: intelligence.SessionProfile{ID: "independent-live", Mode: intelligence.RadioInfinite}, Channels: a.reco.DJChannels()}
	d := DJDiagnostic{}
	out := a.coordinateDJ(ctx, DJConfig{}, in, djRadioRequest{Collection: true, Mode: intelligence.RadioInfinite, Limit: 20}, nil, nil, &d)
	resolved, _ := a.resolveDJVersions(ctx, out.tracks, out.candidates, &d)
	final := a.reco.FinalizeDJ(ctx, resolved, nil, 20)
	distribution := map[domain.ServiceID]int{}
	examples := []domain.Track{}
	for _, tr := range final {
		distribution[tr.Service]++
		if tr.Service != domain.ServiceYandex {
			tr.ID = ""
			tr.Alternatives = nil
			tr.ExternalURL = ""
			tr.ArtworkURL = ""
			examples = append(examples, tr)
		}
	}
	report["dj"] = map[string]any{"diagnostic": d, "final": len(final), "playbackDistribution": distribution, "nonYandexExamples": examples}
	t.Logf("dj: found=%d candidates=%d admitted=%d resolved=%d final=%d streams=%v", d.Found, d.Candidates, len(out.tracks), len(resolved), len(final), distribution)
	// A separate real run proves discovery remains usable with Yandex disabled.
	if len(kinds) > 0 {
		a.store.SettingSet(ctx, discoveryPolicyKey, `{"yandex":false}`)
		result, _ := a.reco.Generate(ctx, recommendations.CollectionPersonal, 10)
		report["withoutYandexDiscovery"] = result.Diagnostic
		t.Logf("without Yandex discovery: raw=%d final=%d", result.Diagnostic.Raw, len(result.Tracks))
	}
	if destination := os.Getenv("CRYON_INDEPENDENT_LIVE_REPORT"); destination != "" {
		raw, _ := json.MarshalIndent(report, "", "  ")
		if os.WriteFile(destination, raw, 0600) != nil {
			t.Fatal("cannot write safe report")
		}
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
}
