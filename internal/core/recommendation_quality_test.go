package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	djproviders "Cryon2/internal/intelligence/providers"
)

func TestModelTimeoutPreservesFullLocalPersonalSelection(t *testing.T) {
	a := coordinatorApp(t)
	for i := 0; i < 4; i++ {
		track := domain.Track{ID: fmt.Sprint(i), Service: domain.ServiceYandex, Title: fmt.Sprint("Favorite", i), Artists: []string{fmt.Sprint("Favorite artist", i)}, DurationMs: 180000}
		if err := a.store.FavoriteAdd(a.ctx, track); err != nil {
			t.Fatal(err)
		}
	}
	a.reco.SetTrackSimilarity(func(_ context.Context, seed domain.Track) ([]domain.Track, error) {
		rows := []domain.Track{}
		for i := 0; i < 10; i++ {
			id := fmt.Sprint(seed.ID, "-", i)
			rows = append(rows, domain.Track{ID: id, Service: domain.ServiceYandex, Title: "New " + id, Artists: []string{"New artist " + id}, DurationMs: 180000})
		}
		return rows, nil
	})
	in := intelligence.PlanningInput{Scope: intelligence.Scope{RequestID: "timeout-test", SessionID: "s"}, Taste: a.reco.IntelligenceTaste(a.ctx), Session: intelligence.SessionProfile{ID: "s", Mode: intelligence.RadioInfinite}, Channels: a.reco.DJChannels()}
	request := djRadioRequest{Mode: intelligence.RadioInfinite, Limit: 20}
	d := DJDiagnostic{}
	local := a.coordinateDJ(a.ctx, DJConfig{}, in, request, nil, nil, &d)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(22 * time.Second):
		}
	}))
	defer server.Close()
	cfg := DJConfig{Enabled: true, Provider: "compatible", Model: "timeout", APIKey: "test", BaseURL: server.URL, DailySegments: 5}
	director, err := djproviders.New(cfg.Provider, cfg.Model, cfg.APIKey, cfg.BaseURL)
	if err != nil {
		t.Fatal(err)
	}
	d = DJDiagnostic{}
	timed := a.coordinateDJ(a.ctx, cfg, in, request, nil, director, &d)
	if len(local.tracks) < 20 || len(timed.tracks) != len(local.tracks) || d.StrategySource != "local" || d.Warning == "" {
		t.Fatal("AI timeout changed local candidate quality or reserve", len(local.tracks), len(timed.tracks), d)
	}
	for i := range local.tracks {
		if local.tracks[i].ID != timed.tracks[i].ID {
			t.Fatal("AI timeout changed local ranking")
		}
	}
}

func TestRatingUndoClearsHistoricalJournalDislike(t *testing.T) {
	a := coordinatorApp(t)
	a.platform = nullHost{}
	track := versionTrack(domain.ServiceYandex)
	if err := a.appendDJReaction(a.ctx, djReaction{Event: intelligence.FeedbackEvent{ID: "dislike", Kind: intelligence.FeedbackDislike, At: time.Now()}, Track: djSummary(track)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RateRecommendation(track, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RateRecommendation(track, 0); err != nil {
		t.Fatal(err)
	}
	if err := a.AddFavorite(track); err != nil {
		t.Fatal(err)
	}
	seeds := a.reco.CollectionProfile(a.ctx, time.Now()).SeedTracks(6)
	if len(seeds) != 1 || seeds[0].ID != track.ID {
		t.Fatal("undone journal dislike still excludes favorite", seeds)
	}
}

func TestDailyMixKeepsLocalFavoritesAtInternalAcquisitionDeadline(t *testing.T) {
	a := coordinatorApp(t)
	for i := 0; i < 4; i++ {
		track := domain.Track{ID: fmt.Sprint(i), Service: domain.ServiceYandex, Title: fmt.Sprint("Favorite ", i), Artists: []string{fmt.Sprint("Artist ", i)}, DurationMs: 180000}
		if err := a.store.FavoriteAdd(a.ctx, track); err != nil {
			t.Fatal(err)
		}
	}
	a.reco.SetTrackSimilarity(func(ctx context.Context, _ domain.Track) ([]domain.Track, error) { <-ctx.Done(); return nil, ctx.Err() })
	tracks, err := a.ListDailyMix(20)
	if err != nil || len(tracks) != 4 {
		t.Fatal("internal acquisition deadline discarded local favorites", len(tracks), err)
	}
	d, ok := a.reco.CollectionDiagnostic(a.ctx, "daily")
	if !ok || d.Final != 4 || len(d.Warnings) == 0 {
		t.Fatal(d, ok)
	}
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	if _, err = a.listAutoMixContext(ctx, "daily", 20); !errors.Is(err, context.Canceled) {
		t.Fatal("client cancellation lost", err)
	}
}

func TestDJPlaybackReserveCanFillTwentyBeyondFirstTwelveFailures(t *testing.T) {
	a, mocks := versionApp(t)
	pool := []domain.Track{}
	candidates := []intelligence.Candidate{}
	for i := 0; i < 40; i++ {
		track := domain.Track{ID: fmt.Sprint(i), Service: domain.ServiceYandex, Title: fmt.Sprint("Song ", i), Artists: []string{fmt.Sprint("Artist ", i)}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
		pool = append(pool, track)
		c := versionCandidate(track)
		c.ID = track.ID
		c.CanonicalID = "work" + track.ID
		candidates = append(candidates, c)
	}
	a.djVersionProbe = func(_ context.Context, t domain.Track) error {
		for i := 0; i < 12; i++ {
			if t.ID == fmt.Sprint(i) {
				return errors.New("unavailable")
			}
		}
		return nil
	}
	d := DJDiagnostic{}
	resolved, _ := a.resolveDJVersions(context.Background(), pool, candidates, &d)
	final := a.reco.FinalizeDJ(context.Background(), resolved, nil, 20)
	queries := int32(0)
	for _, s := range mocks {
		queries += s.calls.Load()
	}
	if len(final) != 20 || len(resolved) != 28 || d.ResolutionConsidered != 40 || queries > 60 || d.Rejections["no_playable_version"] != 12 {
		t.Fatal(len(final), len(resolved), queries, d)
	}
	for _, track := range final {
		if track.RecommendationID != "" {
			t.Fatal("unexpected identity mutation")
		}
	}
}
