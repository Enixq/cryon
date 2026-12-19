package recommendations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/services/deezer"
	"Cryon2/internal/store"
)

type collectionHTTPTransport func(*http.Request) (*http.Response, error)

func (f collectionHTTPTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRadarDiscoversRecentReleaseFromSimilarArtist(t *testing.T) {
	date := time.Now().Format("2006-01-02")
	client := &http.Client{Transport: collectionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.URL.Path {
		case "/search/artist":
			if r.URL.Query().Get("q") == "Favorite" {
				body = `{"data":[{"id":1,"name":"Favorite"}]}`
			} else if r.URL.Query().Get("q") == "Neighbor" {
				body = `{"data":[{"id":2,"name":"Neighbor"}]}`
			}
		case "/artist/1/related":
			body = `{"data":[{"id":2,"name":"Neighbor"}]}`
		case "/artist/1/albums":
			body = `{"data":[{"id":10,"release_date":"2001-01-01"}]}`
		case "/artist/2/albums":
			body = fmt.Sprintf(`{"data":[{"id":20,"release_date":%q}]}`, date)
		case "/album/20/tracks":
			body = `{"data":[{"id":200,"title":"Fresh song","duration":180,"artist":{"name":"Neighbor"}}]}`
		}
		if body == "" {
			return nil, fmt.Errorf("unexpected fixture request: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	e := &Engine{deezer: deezer.NewWithHTTPClient(client), favFn: func(context.Context) ([]domain.Track, error) {
		return []domain.Track{collectionTrack("favorite", "Favorite", "rock")}, nil
	}, search: func(_ context.Context, query string) ([]domain.Track, error) {
		if query != "Neighbor Fresh song" {
			return nil, fmt.Errorf("unexpected playback query: %s", query)
		}
		track := collectionTrack("playable", "Neighbor", "rock")
		track.Title = "Fresh song"
		return []domain.Track{track}, nil
	}}
	r, err := e.Generate(context.Background(), CollectionRadar, 3)
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].Artists[0] != "Neighbor" || r.Tracks[0].ReleaseDate != date {
		t.Fatal("missing similar-artist release", r, err)
	}
	found := false
	for _, s := range r.Diagnostic.Sources {
		if s.Name == "deezer_related_releases" && s.Candidates == 1 {
			found = true
		}
	}
	if !found || r.Diagnostic.Requests > int64(r.Diagnostic.RequestLimit) {
		t.Fatal("release source provenance/budget", r.Diagnostic)
	}
}

func collectionTrack(id, artist, genre string) domain.Track {
	return domain.Track{ID: id, Service: domain.ServiceLocal, Title: id, Artists: []string{artist}, Genre: genre, DurationMs: 180000, PlayableKind: domain.PlayableStream}
}
func testCollectionProfile() Profile {
	return Profile{Artists: map[string]float64{"favorite": 1}, Tags: map[string]float64{"rock": 1}, Session: map[string]float64{}, NegativeArtists: map[string]float64{}, NegativeTags: map[string]float64{}, Albums: map[string]float64{}, known: map[string]bool{"favorite": true}, played: map[string]int64{}, exposed: map[string]int64{}, blockedTracks: map[string]bool{}, blockedArtists: map[string]bool{}, feedback: map[string]float64{}, Confidence: .8}
}

func TestAcquisitionPaginationFailuresPartialAndBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var calls atomic.Int64
	good := CandidateSource{Name: "paged", Fetch: func(_ context.Context, page int, b *RequestBudget) (CandidatePage, error) {
		calls.Add(1)
		if !b.Take() {
			return CandidatePage{}, errRequestBudget
		}
		return CandidatePage{Candidates: []Candidate{{Track: collectionTrack(fmt.Sprint(page), "A", "rock")}}, More: page < 20}, nil
	}}
	partial := CandidateSource{Name: "partial", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{Candidates: []Candidate{{Track: collectionTrack("partial", "B", "rock")}}}, errors.New("https://host?token=secret")
	}}
	failed := CandidateSource{Name: "failed", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{}, errors.New("offline")
	}}
	b := newRequestBudget(8)
	rows, diag := acquire(ctx, []CandidateSource{failed, good, partial}, b, 10)
	if len(rows) != 9 || b.used.Load() != 8 || calls.Load() != 9 {
		t.Fatalf("pagination/budget/partial: %d %d %d", len(rows), b.used.Load(), calls.Load())
	}
	data, _ := json.Marshal(diag)
	if strings.Contains(string(data), "secret") || len(diag[0].Errors) != 1 || diag[2].Candidates != 1 {
		t.Fatal(string(data))
	}
}
func TestAcquisitionTimeoutDoesNotDiscardFastSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	blocked := make(chan struct{})
	defer close(blocked)
	slow := CandidateSource{Name: "ignores_context", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		<-blocked
		return CandidatePage{}, nil
	}}
	fast := CandidateSource{Name: "fast", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{Candidates: []Candidate{{Track: collectionTrack("fast", "A", "rock")}}}, nil
	}}
	start := time.Now()
	rows, d := acquire(ctx, []CandidateSource{slow, fast}, newRequestBudget(4), 10)
	if time.Since(start) > time.Second || len(rows) != 1 || d[0].Errors[0] != "timeout" {
		t.Fatal(rows, d)
	}
}
func TestAcquisitionExpandsPastRejectedAndRepeatedPages(t *testing.T) {
	p := testCollectionProfile()
	s := CandidateSource{Name: "paged", Fetch: func(_ context.Context, page int, b *RequestBudget) (CandidatePage, error) {
		id := "known"
		if page > 2 {
			id = "new"
		}
		track := collectionTrack(id, "New", "rock")
		return CandidatePage{Candidates: []Candidate{{Track: track}}, More: page < 5}, nil
	}}
	p.played[trackKey(collectionTrack("known", "New", "rock"))] = 1
	rows, d := acquire(context.Background(), []CandidateSource{s}, newRequestBudget(10), 2, func(c Candidate) bool { return collectionEligible(p, c, CollectionPersonal, time.Now()) })
	if len(rows) != 6 || d[0].Pages != 6 {
		t.Fatal("stopped on rejected or repeated candidates", rows, d)
	}
}
func TestCollectionStrategiesAndIdentity(t *testing.T) {
	now := time.Now().UTC()
	p := testCollectionProfile()
	e := &Engine{}
	heard := collectionTrack("heard", "Favorite", "rock")
	p.played[trackKey(heard)] = now.UnixMilli()
	pool := []Candidate{{Track: heard, Origins: []string{"library"}}, {Track: collectionTrack("fresh", "Favorite", "rock")}, {Track: collectionTrack("discovery", "Neighbor", "rock"), Graph: .8, Origins: []string{"graph"}}}
	duplicate := pool[2]
	duplicate.Track.Service = domain.ServiceYandex
	duplicate.Origins = []string{"other"}
	pool = append(pool, duplicate)
	for _, kind := range []CollectionKind{CollectionDaily, CollectionPersonal, CollectionWeekly, CollectionRadar} {
		r := e.selectCollection(p, pool, 10, newCollectionDiagnostic(kind, p, now), now)
		if kind == CollectionDaily && len(r.Tracks) != 3 {
			t.Fatal("daily lost familiar music", r)
		}
		if kind == CollectionPersonal && len(r.Tracks) != 2 {
			t.Fatal("personal did not exclude history", r)
		}
		if kind == CollectionWeekly && (len(r.Tracks) != 1 || r.Tracks[0].Artists[0] != "Neighbor") {
			t.Fatal("weekly did not discover artists", r)
		}
		if kind == CollectionRadar && (len(r.Tracks) != 0 || r.Diagnostic.Excluded["not_recent_release"] != 3) {
			t.Fatal("radar admitted old/undated tracks", r)
		}
		if r.Diagnostic.Duplicates != 1 {
			t.Fatal("cross-source duplicate retained", r.Diagnostic)
		}
		for _, c := range r.Candidates {
			if c.Track.Title == "discovery" && (len(c.Origins) != 2 || len(c.Versions) != 2) {
				t.Fatal("lost provenance", c)
			}
		}
	}
	pool[2].Track.ReleaseDate = now.Format("2006-01-02")
	r := e.selectCollection(p, pool[2:3], 3, newCollectionDiagnostic(CollectionRadar, p, now), now)
	if len(r.Tracks) != 1 {
		t.Fatal(r)
	}
}
func TestCollectionMMRAndAffinity(t *testing.T) {
	p := testCollectionProfile()
	now := time.Now()
	e := &Engine{}
	pool := []Candidate{}
	for i := range 8 {
		pool = append(pool, Candidate{Track: collectionTrack(fmt.Sprint(i), "Favorite", "rock"), Graph: .6})
	}
	for i := range 8 {
		pool = append(pool, Candidate{Track: collectionTrack(fmt.Sprintf("b%d", i), fmt.Sprintf("Neighbor %d", i), "rock"), Graph: .7})
	}
	pool = append(pool, Candidate{Track: collectionTrack("noise", "Unrelated", "classical")})
	r := e.selectCollection(p, pool, 6, newCollectionDiagnostic(CollectionPersonal, p, now), now)
	counts := map[string]int{}
	for _, track := range r.Tracks {
		counts[firstTrackArtist(track)]++
		if track.ID == "noise" {
			t.Fatal("novelty admitted irrelevant music")
		}
	}
	if len(r.Tracks) != 6 || counts["Favorite"] > 2 || len(counts) < 5 {
		t.Fatal("MMR diversity", counts)
	}
	p.NegativeArtists["favorite"] = 1
	if collectionScore(p, pool[0], CollectionPersonal, now) >= r.Candidates[0].Score {
		t.Fatal("negative taste ignored")
	}
	r2 := e.selectCollection(testCollectionProfile(), pool, 6, newCollectionDiagnostic(CollectionPersonal, testCollectionProfile(), now), now)
	for i := range r2.Tracks {
		r2.Tracks[i].RecommendationID = r.Tracks[i].RecommendationID
	}
	if !reflect.DeepEqual(r.Tracks, r2.Tracks) {
		t.Fatal("unstable deterministic selection")
	}
}
func TestProfileLongShortDecayAndRepeatedSkips(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeSettings()
	fav := collectionTrack("favorite", "Favorite", "rock")
	e := &Engine{store: st, favFn: func(context.Context) ([]domain.Track, error) { return []domain.Track{fav}, nil }, histFn: func(_ context.Context, limit int) ([]store.HistoryRow, error) {
		if limit < 10000 {
			t.Fatal("history truncated")
		}
		return []store.HistoryRow{{Track: collectionTrack("old", "Older", "jazz"), PlayedAtMs: now.Add(-365 * 24 * time.Hour).UnixMilli()}}, nil
	}}
	type reaction struct {
		Event intelligence.FeedbackEvent `json:"event"`
		Track intelligence.TrackSummary  `json:"track"`
	}
	rows := []reaction{}
	for i := range 3 {
		rows = append(rows, reaction{intelligence.FeedbackEvent{ID: fmt.Sprint(i), Kind: intelligence.FeedbackSkip, At: now.Add(-time.Minute), DurationMS: 180000, PlayedMS: 1000}, intelligence.TrackSummary{Title: "Rejected", Artists: []string{"Rejected"}, Tags: []string{"metal"}}})
	}
	data, _ := json.Marshal(rows[:1])
	st.values["intelligence.private.reactions"] = string(data)
	p := e.CollectionProfile(context.Background(), now)
	if len(p.NegativeArtists) != 0 || len(p.NegativeTags) != 0 || p.Artists["older"] <= 0 || p.Confidence >= .3 {
		t.Fatal(p)
	}
	data, _ = json.Marshal(rows)
	st.values["intelligence.private.reactions"] = string(data)
	p = e.CollectionProfile(context.Background(), now)
	if p.NegativeArtists["rejected"] <= 0 {
		t.Fatal("repeated rejection ignored", p)
	}
	rows = append(rows, reaction{intelligence.FeedbackEvent{ID: "positive", Kind: intelligence.FeedbackReplay, At: now.Add(-time.Minute)}, intelligence.TrackSummary{Title: "Session", Artists: []string{"Session"}, Tags: []string{"jazz"}}})
	data, _ = json.Marshal(rows)
	st.values["intelligence.private.reactions"] = string(data)
	p = e.CollectionProfile(context.Background(), now)
	if p.Session["session"] <= 0 || p.Session["older"] > 0 || p.SessionTags["jazz"] <= 0 {
		t.Fatal("session profile", p)
	}
}
func TestGenerateOfflineDiagnosticAndFeedback(t *testing.T) {
	e := &Engine{}
	r, err := e.Generate(context.Background(), CollectionPersonal, 20)
	if err != nil || r.Diagnostic.EmptyReason != "sources_returned_no_candidates" || r.Diagnostic.ID == "" || r.Diagnostic.AIUsed {
		t.Fatal(r, err)
	}
	d, ok := e.CollectionDiagnostic(context.Background(), CollectionPersonal)
	if !ok || d.ID != r.Diagnostic.ID {
		t.Fatal(d)
	}
	if _, err := e.Generate(context.Background(), "bad", 20); err == nil {
		t.Fatal("unknown strategy accepted")
	}
}

// Controlled relevance labels measure only a deterministic fixture, never user
// satisfaction. The previous weekly path shuffled away its preference order.
func TestCollectionQualityFixture(t *testing.T) {
	p := testCollectionProfile()
	pool := []Candidate{}
	labels := map[string]float64{}
	for i := range 60 {
		genre := "classical"
		graph := 0.0
		if i < 20 {
			genre = "rock"
			graph = .8
			labels[fmt.Sprint(i)] = 1
		}
		pool = append(pool, Candidate{Track: collectionTrack(fmt.Sprint(i), fmt.Sprintf("Artist %d", i), genre), Graph: graph})
	}
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	tracks := []domain.Track{}
	for _, c := range pool {
		tracks = append(tracks, c.Track)
	}
	baseline := deterministicShuffle(tracks, 202650)[:10]
	r := (&Engine{}).selectCollection(p, pool, 10, newCollectionDiagnostic(CollectionWeekly, p, now), now)
	metrics := func(ts []domain.Track) (precision, recall, ndcg float64) {
		dcg := 0.0
		ideal := 0.0
		hits := 0.0
		for i, t := range ts {
			hits += labels[t.ID]
			dcg += labels[t.ID] / math.Log2(float64(i+2))
			ideal += 1 / math.Log2(float64(i+2))
		}
		return hits / float64(len(ts)), hits / float64(len(labels)), dcg / ideal
	}
	bp, br, bn := metrics(baseline)
	np, nr, nn := metrics(r.Tracks)
	t.Logf("synthetic fixture baseline P@10=%.3f R@10=%.3f NDCG@10=%.3f; new P@10=%.3f R@10=%.3f NDCG@10=%.3f", bp, br, bn, np, nr, nn)
	if np < bp || nr < br || nn < bn || len(r.Tracks) != 10 {
		t.Fatal("fixture quality regressed")
	}
	for _, stage := range []string{"sources", "normalization", "eligibility", "ranking", "selection"} {
		if r.Diagnostic.StageCounts[stage] == 0 || r.Diagnostic.StageUnique[stage] == 0 {
			t.Fatalf("missing pipeline stage diagnostics for %s: %+v", stage, r.Diagnostic)
		}
	}
}

func BenchmarkCollectionSelect600(b *testing.B) {
	p := testCollectionProfile()
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	pool := []Candidate{}
	for i := range 600 {
		pool = append(pool, Candidate{Track: collectionTrack(fmt.Sprint(i), fmt.Sprintf("Artist %d", i%100), "alternative rock"), Graph: .7})
	}
	e := &Engine{}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r := e.selectCollection(p, pool, 40, newCollectionDiagnostic(CollectionWeekly, p, now), now)
		if len(r.Tracks) != 40 {
			b.Fatal("incomplete selection")
		}
	}
}

// deterministicShuffle перемешивает копию среза детерминированно от seed'а
// (LCG + Fisher–Yates). Один seed → один порядок.
func deterministicShuffle(in []domain.Track, seed int64) []domain.Track {
	out := make([]domain.Track, len(in))
	copy(out, in)
	// Числовой генератор (константы из Numerical Recipes LCG).
	state := uint64(seed)*2862933555777941757 + 3037000493
	next := func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407
		return int((state >> 33) % uint64(n))
	}
	for i := len(out) - 1; i > 0; i-- {
		j := next(i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return out
}
