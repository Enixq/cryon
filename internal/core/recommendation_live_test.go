package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/logging"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/services/deezer"
	"Cryon2/internal/services/yandex"
	"Cryon2/internal/store/sqlite"
)

// Explicit opt-in only. Uses a disposable copy and catalogue APIs; never an AI
// service. Normal tests use anonymized fixtures and make no live requests.
func TestLiveCopiedProfileDJ(t *testing.T) {
	source := os.Getenv("CRYON_RECO_LIVE_COPY")
	if source == "" {
		t.Skip("set CRYON_RECO_LIVE_COPY to an already-created private database copy")
	}
	path := filepath.Join(t.TempDir(), "profile.db")
	b, err := os.ReadFile(source)
	if err != nil {
		t.Fatal("cannot read supplied copy")
	}
	if os.WriteFile(path, b, 0600) != nil {
		t.Fatal("cannot prepare disposable copy")
	}
	logging.SetDataDirOverride(t.TempDir())
	defer logging.SetDataDirOverride("")
	s := sqlite.OpenPath(path)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if s.Init(ctx) != nil {
		t.Fatal("cannot initialize disposable copy")
	}
	defer s.Close()
	token, _, err := s.SettingGet(ctx, keyYandexToken)
	if err != nil || token == "" {
		t.Fatal("copied source not configured")
	}
	ya := yandex.New(token)
	a := &App{ctx: ctx, store: s, platform: nullHost{}, registry: map[domain.ServiceID]domain.MusicService{domain.ServiceYandex: ya}}
	a.reco = recommendations.New(s, nil, deezer.New(), ya.Search)
	a.reco.SetTrackSimilarity(ya.SimilarTracks)
	a.reco.SetTrackSimilarityAvailability(ya.HasToken)
	channels := []intelligence.ChannelBudget{}
	for _, c := range a.reco.DJChannels() {
		if c.Channel.Capability != "similar_tracks" {
			channels = append(channels, c)
		}
	}
	in := intelligence.PlanningInput{Scope: intelligence.Scope{RequestID: "private-live", SessionID: "private-live"}, Taste: a.reco.IntelligenceTaste(ctx), Session: intelligence.SessionProfile{ID: "private-live", Mode: intelligence.RadioInfinite}, Channels: channels}
	d := DJDiagnostic{}
	output := a.coordinateDJ(ctx, DJConfig{}, in, djRadioRequest{Collection: true, Mode: intelligence.RadioInfinite, Limit: 20}, nil, nil, &d)
	resolved, _ := a.resolveDJVersions(ctx, output.tracks, output.candidates, &d)
	final := a.reco.FinalizeDJ(ctx, resolved, nil, 20)
	result := map[string]any{"AIRequests": 0, "found": d.Found, "candidates": d.Candidates, "locallyAdmitted": len(output.tracks), "resolved": len(resolved), "final": len(final), "rejections": d.Rejections, "sources": d.Sources}
	if destination := os.Getenv("CRYON_RECO_LIVE_REPORT"); destination != "" {
		raw, _ := json.MarshalIndent(result, "", "  ")
		if os.WriteFile(destination, raw, 0600) != nil {
			t.Fatal("cannot save aggregate report")
		}
	}
	t.Logf("live copied-profile DJ: found=%d candidates=%d admitted=%d resolved=%d final=%d AIRequests=0", d.Found, d.Candidates, len(output.tracks), len(resolved), len(final))
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
}
