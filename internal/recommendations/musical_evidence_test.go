package recommendations

import (
	"context"
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
)

func TestMusicalGraphUsesWholeTasteAndDistinctObservedAnchors(t *testing.T) {
	weights := map[string]float64{"favorite": 1, "second": .8, "accidental": .05}
	link := func(name string) intelligence.CandidateOrigin {
		return intelligence.CandidateOrigin{AnchorArtists: []string{name}, Strength: 1}
	}
	strong := graphAffinity(weights, []intelligence.CandidateOrigin{link("favorite")})
	weak := graphAffinity(weights, []intelligence.CandidateOrigin{link("accidental")})
	multi := graphAffinity(weights, []intelligence.CandidateOrigin{link("favorite"), link("second")})
	duplicate := graphAffinity(weights, []intelligence.CandidateOrigin{link("favorite"), link("favorite")})
	if !(multi > strong && strong > weak && weak < .1) || math.Abs(duplicate-strong) > 1e-10 {
		t.Fatal(multi, strong, weak, duplicate)
	}
	if graphAffinity(weights, []intelligence.CandidateOrigin{{Channel: intelligence.Channel{Provider: "yandex", Capability: "similar_tracks"}}}) != 0 {
		t.Fatal("channel fabricated personal evidence")
	}
}

func TestSeedsLearnExplicitAndRepeatedChoicesAndExcludeRejections(t *testing.T) {
	ctx := context.Background()
	st := auditStore(t)
	e := New(st, nil, nil, nil)
	now := time.Now()
	track := func(id string) domain.Track {
		return domain.Track{ID: id, Service: domain.ServiceYandex, Title: id, Artists: []string{id}, DurationMs: 180000}
	}
	favorite, rejected, once, repeated, liked := track("favorite"), track("rejected"), track("once"), track("repeated"), track("liked")
	e.favFn = func(context.Context) ([]domain.Track, error) { return []domain.Track{favorite, rejected}, nil }
	e.histFn = func(context.Context, int) ([]store.HistoryRow, error) {
		return []store.HistoryRow{{Track: once, PlayedAtMs: now.UnixMilli()}, {Track: repeated, PlayedAtMs: now.UnixMilli()}, {Track: repeated, PlayedAtMs: now.Add(-time.Hour).UnixMilli()}}, nil
	}
	raw, _, err := UpdateFeedbackJSON("", rejected, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SettingSet(ctx, "reco.feedback", raw); err != nil {
		t.Fatal(err)
	}
	event := rankingReaction{Event: intelligence.FeedbackEvent{ID: "like", Kind: intelligence.FeedbackLike, At: now.Add(-time.Minute)}, Track: intelligence.TrackSummary{ID: "yandex:liked", Title: liked.Title, Artists: liked.Artists, DurationMS: liked.DurationMs}}
	b, _ := json.Marshal([]rankingReaction{event})
	if err = st.SettingSet(ctx, "intelligence.private.reactions", string(b)); err != nil {
		t.Fatal(err)
	}
	seeds := e.CollectionProfile(ctx, now).SeedTracks(16)
	got := map[string]bool{}
	for _, s := range seeds {
		got[s.ID] = true
	}
	if !got[favorite.ID] || !got[repeated.ID] || !got[liked.ID] || got[rejected.ID] || got[once.ID] {
		t.Fatal(got)
	}
	var mu sync.Mutex
	anchors := map[string]bool{}
	e.SetTrackSimilarity(func(_ context.Context, s domain.Track) ([]domain.Track, error) {
		mu.Lock()
		anchors[s.ID] = true
		mu.Unlock()
		return nil, nil
	})
	e.historyNeighbors(ctx, 20)
	if anchors[rejected.ID] || anchors[once.ID] || len(anchors) != 1 || !anchors[repeated.ID] {
		t.Fatal(anchors)
	}
}

func TestLoneGenreCannotAdmitUnrelatedMusicButObservedLinkCan(t *testing.T) {
	ctx := context.Background()
	e := New(nil, nil, nil, nil)
	taste := intelligence.TasteProfile{Preferences: []intelligence.ArtistPreference{{Name: "favorite", Weight: 1, Confidence: 1}}, Tags: []intelligence.WeightedTag{{Name: "pop", Weight: 1}}}
	track := domain.Track{ID: "new", Service: domain.ServiceYandex, Title: "New", Artists: []string{"Unknown"}, Genre: "pop", DurationMs: 180000}
	evidence := e.DJEvidence(ctx, []domain.Track{track}, domain.Track{}, taste, nil)[0]
	in := intelligence.SelectionInput{Context: intelligence.PlanningInput{Taste: taste, Session: intelligence.SessionProfile{Mode: intelligence.RadioInfinite}}, Candidates: []intelligence.Candidate{{ID: "new", Track: intelligence.TrackSummary{Artists: track.Artists}, Evidence: evidence}}}
	plan, rows := e.RankDJCandidates(ctx, in, []domain.Track{track}, 20)
	if len(rows) != 0 || plan.Excluded["no_personal_evidence"] != 1 {
		t.Fatal(plan, rows)
	}
	in.Candidates[0].Origins = []intelligence.CandidateOrigin{{AnchorArtists: []string{"favorite"}, Strength: 1}}
	_, rows = e.RankDJCandidates(ctx, in, []domain.Track{track}, 20)
	if len(rows) != 1 {
		t.Fatal("actual graph edge lost", rows)
	}
	p := Profile{Artists: map[string]float64{"favorite": 1}, Tags: map[string]float64{"pop": 1}}
	if collectionAffinity(p, Candidate{Track: track}) != 0 || collectionAffinity(p, Candidate{Track: track, Links: in.Candidates[0].Origins}) <= .1 {
		t.Fatal("ordinary and DJ admission diverged")
	}
}

func TestMetadataResolutionPreservesFastRecordingsWhenAnotherStalls(t *testing.T) {
	fast := domain.Track{ID: "fast", Service: domain.ServiceYandex, Title: "Fast", Artists: []string{"Artist"}, DurationMs: 180000}
	slow := fast
	slow.ID = "slow"
	slow.Title = "Slow"
	e := New(nil, nil, nil, func(ctx context.Context, q string) ([]domain.Track, error) {
		if q == "Artist Slow" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []domain.Track{fast}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	rows, err := e.resolveCollectionMetadata(ctx, []domain.Track{slow, fast}, newRequestBudget(4))
	if err == nil || len(rows) != 1 || !identity.Equivalent(rows[0].Track, fast) {
		t.Fatal(rows, err)
	}
}
