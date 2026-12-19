package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"Cryon2/internal/store/sqlite"
)

func fixtureV2Track(id, artist, genre string) domain.Track {
	track := collectionTrack(id, artist, genre)
	track.Tags = []string{genre, genre + " style", genre + " rhythm"}
	return track
}

func TestV2TasteHeadsAndAdapter(t *testing.T) {
	observations := []tasteObservation{}
	for _, genre := range []string{"metal", "jazz", "electronic"} {
		for index := 0; index < 6; index++ {
			observations = append(observations, tasteObservation{Track: fixtureV2Track(fmt.Sprintf("%s-%d", genre, index), fmt.Sprintf("%s artist %d", genre, index), genre), Weight: .8})
		}
	}
	snapshot := buildTasteSnapshot(observations)
	if len(snapshot.Interests) != 3 {
		t.Fatalf("heads=%d", len(snapshot.Interests))
	}
	heads := map[string]bool{}
	for _, track := range snapshot.balancedSeeds(3) {
		heads[track.Genre] = true
	}
	if len(heads) != 3 {
		t.Fatal("minority interests lost", heads)
	}
	for _, genre := range []string{"metal", "jazz", "electronic"} {
		match, _ := snapshot.match(fixtureV2Track("unseen", "new artist", genre))
		if match < .7 {
			t.Errorf("genre %s similarity %.3f", genre, match)
		}
	}
	positive := tasteObservation{Track: fixtureV2Track("one", "artist", "jazz"), Weight: 1}
	negative := tasteObservation{Track: fixtureV2Track("two", "other", "metal"), Weight: -1}
	adapter := buildPreferenceAdapter([]tasteObservation{positive, negative})
	if adapter.correction(positive.Track) <= 0 || adapter.correction(negative.Track) >= 0 {
		t.Fatal("adapter did not learn explicit feedback")
	}
	if adapter.correction(positive.Track) > .15 {
		t.Fatal("adapter escaped bound")
	}
	rebuilt := buildPreferenceAdapter([]tasteObservation{positive, negative})
	if adapter != rebuilt {
		t.Fatal("replay differs")
	}
	undo := buildPreferenceAdapter([]tasteObservation{})
	if undo.correction(positive.Track) != 0 {
		t.Fatal("undo retained correction")
	}
}

func TestV2ListeningUtility(t *testing.T) {
	track := fixtureV2Track("track", "artist", "jazz")
	track.DurationMs = 180000
	row := store.HistoryRow{Track: track, EventID: "id", HeardMs: 10000, State: "skipped", EndReason: "user_skip", Origin: "manual"}
	if listeningUtility(row) >= 0 {
		t.Fatal("confirmed skip ignored")
	}
	row.EndReason = "playback_error"
	if listeningUtility(row) != 0 {
		t.Fatal("technical error counted as preference")
	}
	row.State = "completed"
	row.EndReason = "completed"
	row.HeardMs = 180000
	row.Qualified = true
	manual := listeningUtility(row)
	row.Origin = "shuffle"
	if listeningUtility(row) >= manual {
		t.Fatal("origin weight not applied")
	}
}

func TestV2ControlledEvaluation(t *testing.T) {
	ctx := context.Background()
	cutoff := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	training := []domain.Track{}
	for _, genre := range []string{"jazz", "metal", "electronic"} {
		for index := 0; index < 5; index++ {
			training = append(training, fixtureV2Track(fmt.Sprintf("seed-%s-%d", genre, index), fmt.Sprintf("seed %s %d", genre, index), genre))
		}
	}
	st := newFakeSettings()
	engine := &Engine{store: st, favFn: func(context.Context) ([]domain.Track, error) { return training, nil }}
	old := engine.CollectionProfile(ctx, cutoff)
	st.values[EngineModeSetting] = "v2"
	newProfile := engine.CollectionProfile(ctx, cutoff)
	if newProfile.Snapshot == nil || len(newProfile.Snapshot.Interests) != 3 {
		t.Fatal("v2 mode not applied")
	}
	pool := []Candidate{}
	relevant := []domain.Track{}
	catalog := []domain.Track{}
	for _, genre := range []string{"jazz", "metal", "electronic", "spoken", "classical"} {
		for index := 0; index < 12; index++ {
			track := fixtureV2Track(fmt.Sprintf("%s-%d", genre, index), fmt.Sprintf("new %s %d", genre, index), genre)
			track.ReleaseDate = cutoff.AddDate(0, 0, -2).Format("2006-01-02")
			track.PlayCount = 1000 + index
			if genre == "spoken" || genre == "classical" {
				track.PlayCount += 10000
			} else {
				relevant = append(relevant, track)
			}
			pool = append(pool, Candidate{Track: track, Origins: []string{genre}})
			catalog = append(catalog, track)
		}
	}
	for _, kind := range []CollectionKind{CollectionDaily, CollectionPersonal, CollectionWeekly, CollectionRadar} {
		for _, variant := range []struct {
			name    string
			profile Profile
			rank    []domain.Track
		}{{"v1", old, nil}, {"v2", newProfile, nil}, {"popularity", old, evaluationBaseline(pool, old, true, 20)}, {"content", old, evaluationBaseline(pool, old, false, 20)}} {
			rank := variant.rank
			if rank == nil {
				diagnostic := newCollectionDiagnostic(kind, variant.profile, cutoff)
				diagnostic.traceEnabled = variant.profile.Snapshot != nil
				result := engine.selectCollection(variant.profile, pool, 20, diagnostic, cutoff)
				rank = result.Tracks
				if variant.name == "v2" && len(result.Diagnostic.CandidateTrace) == 0 {
					t.Fatal("missing candidate trace")
				}
			}
			metrics := EvaluateQuery(EvaluationQuery{Relevant: relevant, Candidates: pool, Ranked: rank, K: 20})
			encoded, _ := json.Marshal(metrics)
			t.Logf("%s %s %s coverage=%.4f novelty=%.4f", kind, variant.name, encoded, EvaluateCoverage(catalog, rank), EvaluateNovelty(rank, map[string]int{"train": 50}))
			if math.IsNaN(metrics.NDCG) || metrics.CandidateRecall < .99 {
				t.Fatal("invalid metrics", metrics)
			}
		}
	}
	first := newProfile.Snapshot.balancedSeeds(16)
	second := engine.CollectionProfile(ctx, cutoff).Snapshot.balancedSeeds(16)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("non-reproducible seed list")
	}
}

func TestV2ControlledRetrievalBudget(t *testing.T) {
	ctx := context.Background()
	cutoff := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	training := []domain.Track{}
	for _, genre := range []string{"ambient", "jazz", "metal"} {
		count := 3
		if genre == "ambient" {
			count = 12
		}
		for index := range count {
			training = append(training, fixtureV2Track(fmt.Sprintf("%s-seed-%d", genre, index), fmt.Sprintf("%s %02d", genre, index), genre))
		}
	}
	relevant := []domain.Track{}
	for _, genre := range []string{"ambient", "jazz", "metal"} {
		relevant = append(relevant, fixtureV2Track("next-"+genre, "next "+genre, genre))
	}
	settings := newFakeSettings()
	engine := &Engine{store: settings, favFn: func(context.Context) ([]domain.Track, error) { return training, nil }}
	old := engine.CollectionProfile(ctx, cutoff)
	settings.values[EngineModeSetting] = "v2"
	updated := engine.CollectionProfile(ctx, cutoff)
	simulate := func(profile Profile) EvaluationMetrics {
		pool := []Candidate{}
		for _, seed := range profile.SeedTracks(3) {
			for _, track := range relevant {
				if track.Genre == seed.Genre {
					pool = append(pool, Candidate{Track: track, Origins: []string{"same_genre_graph"}})
				}
			}
		}
		return EvaluateQuery(EvaluationQuery{Relevant: relevant, Candidates: pool, K: 3})
	}
	baseline, current := simulate(old), simulate(updated)
	t.Logf("three seed requests, controlled graph: Candidate Recall v1=%.4f v2=%.4f", baseline.CandidateRecall, current.CandidateRecall)
	if current.CandidateRecall != 1 || current.CandidateRecall <= baseline.CandidateRecall {
		t.Fatalf("minority retrieval: baseline=%+v v2=%+v", baseline, current)
	}
}

func TestV2OutcomeMetrics(t *testing.T) {
	track := fixtureV2Track("one", "artist", "jazz")
	metrics := EvaluateQuery(EvaluationQuery{Relevant: []domain.Track{track, track}, Ranked: []domain.Track{track}, Resolved: []domain.Track{track}, K: 1,
		Listening: []store.HistoryRow{{EventID: "finished", State: "completed", EndReason: "completed"}, {EventID: "skipped", State: "skipped", EndReason: "user_skip"}, {EventID: "broken", State: "interrupted", EndReason: "playback_error"}}})
	if metrics.Recall != 1 || metrics.PlayableRate == nil || *metrics.PlayableRate != 1 || metrics.SkipRate == nil || *metrics.SkipRate != .5 || metrics.CompletionRate == nil || *metrics.CompletionRate != .5 {
		t.Fatalf("metrics: %+v", metrics)
	}
}

func TestV2OfflineCatalogAndFeedbackAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.db")
	first := sqlite.OpenPath(path)
	if err := first.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	seed := fixtureV2Track("seed", "favorite", "jazz")
	candidate := fixtureV2Track("related", "new artist", "jazz")
	if err := first.FavoriteAdd(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if err := first.SettingSet(ctx, EngineModeSetting, "v2"); err != nil {
		t.Fatal(err)
	}
	engine := New(first, nil, nil, nil)
	source := CandidateSource{Name: "fixture", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{Candidates: []Candidate{{Track: candidate, Origins: []string{"fixture"}}}}, nil
	}}
	result, err := engine.Generate(ctx, CollectionPersonal, 1, source)
	if err != nil || len(result.Tracks) != 1 || result.Tracks[0].ID != candidate.ID || result.Tracks[0].RecommendationID == "" {
		t.Fatalf("initial: %+v %v", result.Tracks, err)
	}
	if _, err := engine.SetTrackFeedback(ctx, candidate, 1); err != nil {
		t.Fatal(err)
	}
	before := engine.CollectionProfile(ctx, time.Now()).Snapshot.Adapter
	if before.correction(candidate) <= 0 {
		t.Fatal("feedback not learned")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second := sqlite.OpenPath(path)
	if err := second.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	engine = New(second, nil, nil, nil)
	after := engine.CollectionProfile(ctx, time.Now()).Snapshot.Adapter
	if before != after {
		t.Fatal("adapter changed after restart")
	}
	if _, err := engine.SetTrackFeedback(ctx, candidate, 0); err != nil {
		t.Fatal(err)
	}
	result, err = engine.Generate(ctx, CollectionPersonal, 1)
	if err != nil || len(result.Tracks) != 1 || result.Tracks[0].ID != candidate.ID {
		t.Fatalf("cached catalog: %+v %v", result.Tracks, err)
	}
	if _, err := engine.SetTrackFeedback(ctx, candidate, -1); err != nil {
		t.Fatal(err)
	}
	result, err = engine.Generate(ctx, CollectionPersonal, 1, source)
	if err != nil || len(result.Tracks) != 0 {
		t.Fatalf("explicit block: %+v %v", result.Tracks, err)
	}
	if _, err := engine.SetTrackFeedback(ctx, candidate, 0); err != nil {
		t.Fatal(err)
	}
	if adapter := engine.CollectionProfile(ctx, time.Now()).Snapshot.Adapter; adapter.correction(candidate) != 0 {
		t.Fatal("undo retained correction")
	}
	if err := second.SettingSet(ctx, EngineModeSetting, "v1"); err != nil {
		t.Fatal(err)
	}
	if engine.CollectionProfile(ctx, time.Now()).Snapshot != nil {
		t.Fatal("rollback did not restore v1")
	}
}

func BenchmarkV2ExactRetrieval10k(b *testing.B) {
	observations := []tasteObservation{}
	for _, genre := range []string{"jazz", "metal", "electronic", "folk", "classical", "ambient"} {
		observations = append(observations, tasteObservation{Track: fixtureV2Track(genre, genre, genre), Weight: 1})
	}
	profile := Profile{Snapshot: buildTasteSnapshot(observations)}
	tracks := make([]domain.Track, 10000)
	for index := range tracks {
		genre := observations[index%len(observations)].Track.Genre
		tracks[index] = fixtureV2Track(fmt.Sprint(index), fmt.Sprintf("artist %d", index), genre)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if len(rankedLocalCandidates(profile, tracks)) != len(tracks) {
			b.Fatal("candidate loss")
		}
	}
}
