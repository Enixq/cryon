package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
	"Cryon2/internal/store/sqlite"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func auditTrack(id, artist string) domain.Track {
	return domain.Track{ID: id, Service: domain.ServiceLocal, Title: id, Artists: []string{artist}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
}
func auditStore(t *testing.T) *sqlite.Store {
	t.Helper()
	s := sqlite.OpenPath(filepath.Join(t.TempDir(), "audit.db"))
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func auditSource(rows []Candidate) CandidateSource {
	return CandidateSource{Name: "audit", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{Candidates: rows}, nil
	}}
}

func TestRegressionRecordingEquivalenceMustApplyToHistoryAndBlocks(t *testing.T) {
	now := time.Now()
	original := auditTrack("Song", "Artist")
	decorated := original
	decorated.ID = "other"
	decorated.Service = domain.ServiceYandex
	decorated.Title = "Song (Official Audio)"
	if v, _ := identity.MatchRecording(original, decorated); v == 0 {
		t.Fatal("fixture not equivalent")
	}
	e := &Engine{histFn: func(context.Context, int) ([]store.HistoryRow, error) {
		return []store.HistoryRow{{Track: original, PlayedAtMs: now.UnixMilli()}}, nil
	}}
	p := e.CollectionProfile(context.Background(), now)
	r := e.selectCollection(p, []Candidate{{Track: decorated, Graph: .8}}, 3, newCollectionDiagnostic(CollectionPersonal, p, now), now)
	if len(r.Tracks) != 0 {
		t.Errorf("equivalent heard recording reappeared: %+v", r.Tracks)
	}
	st := auditStore(t)
	e.store = st
	if _, err := e.SetFeedback(context.Background(), "Artist", "Song", -1); err != nil {
		t.Fatal(err)
	}
	p = e.CollectionProfile(context.Background(), now)
	r = e.selectCollection(p, []Candidate{{Track: decorated, Graph: .8}}, 3, newCollectionDiagnostic(CollectionDaily, p, now), now)
	if len(r.Tracks) != 0 {
		t.Errorf("equivalent explicitly disliked recording admitted: %+v", r.Tracks)
	}
}

func TestRegressionLocalLibraryAllRecordingsAreKnown(t *testing.T) {
	e := &Engine{localFn: func(context.Context) ([]store.LocalTrackRow, error) {
		rows := []store.LocalTrackRow{}
		for i := 0; i < 6; i++ {
			rows = append(rows, store.LocalTrackRow{ID: fmt.Sprint(i), Title: fmt.Sprint(i), Artists: []string{"Artist"}})
		}
		return rows, nil
	}}
	r, err := e.Generate(context.Background(), CollectionPersonal, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) > 0 {
		t.Errorf("personal discoveries contain own local library: %+v", r.Tracks)
	}
}

func TestRegressionRadarMergesMetadataBeforePlaybackChoice(t *testing.T) {
	now := time.Now()
	bare := auditTrack("Song", "Artist")
	dated := bare
	dated.Service = domain.ServiceYandex
	dated.ID = "remote"
	dated.ReleaseDate = now.Format("2006-01-02")
	e := &Engine{djPlaybackPreferences: func() identity.Preferences { return identity.Preferences{PreferLocal: true} }}
	p := e.CollectionProfile(context.Background(), now)
	r := e.selectCollection(p, []Candidate{{Track: bare, Graph: .7}, {Track: dated, Graph: .7}}, 5, newCollectionDiagnostic(CollectionRadar, p, now), now)
	if len(r.Tracks) != 1 {
		t.Errorf("fresh recording lost when preferred equivalent version lacks date: final=%d excluded=%v", len(r.Tracks), r.Diagnostic.Excluded)
	}
}

func TestRegressionRepeatedSkipsMustDecay(t *testing.T) {
	now := time.Now()
	s := auditStore(t)
	e := New(s, nil, nil, nil)
	values := []float64{}
	for _, days := range []int{0, 700} {
		rows := []rankingReaction{}
		for i := 0; i < 3; i++ {
			rows = append(rows, rankingReaction{Event: intelligence.FeedbackEvent{ID: fmt.Sprint(i), Kind: intelligence.FeedbackSkip, At: now.Add(-time.Duration(days)*24*time.Hour - time.Minute), DurationMS: 180000, PlayedMS: 1000}, Track: intelligence.TrackSummary{Title: "Song", Artists: []string{"Rejected"}, Tags: []string{"metal"}}})
		}
		raw, _ := json.Marshal(rows)
		s.SettingSet(context.Background(), "intelligence.private.reactions", string(raw))
		p := e.CollectionProfile(context.Background(), now)
		values = append(values, p.NegativeArtists["rejected"])
	}
	t.Logf("fresh negative=%g; 700-day negative=%g", values[0], values[1])
	if values[1] >= values[0]*.1 {
		t.Error("repeated-skip negative does not decay")
	}
}

func TestRegressionExplicitArtistNegativesDoNotNeedPositiveHistory(t *testing.T) {
	e := New(auditStore(t), nil, nil, nil)
	for i := 0; i < 3; i++ {
		e.SetFeedback(context.Background(), "Rejected", fmt.Sprint(i), -1)
	}
	p := e.CollectionProfile(context.Background(), time.Now())
	if p.NegativeArtists["rejected"] == 0 {
		t.Error("three explicit dislikes without any positive evidence do not lower artist affinity")
	}
}

func TestRegressionPartialDailyEditionIsStable(t *testing.T) {
	e := New(auditStore(t), nil, nil, nil)
	a, b := auditTrack("a", "A"), auditTrack("b", "B")
	first, err := e.Generate(context.Background(), CollectionDaily, 10, auditSource([]Candidate{{Track: a}, {Track: b}}))
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Generate(context.Background(), CollectionDaily, 10, auditSource([]Candidate{{Track: a}, {Track: b}, {Track: auditTrack("c", "C")}}))
	if err != nil {
		t.Fatal(err)
	}
	ids := func(ts []domain.Track) []string {
		v := []string{}
		for _, r := range ts {
			v = append(v, r.ID)
		}
		return v
	}
	if !reflect.DeepEqual(ids(first.Tracks), ids(second.Tracks)) {
		t.Errorf("partial edition changed on repeat read: %v -> %v", ids(first.Tracks), ids(second.Tracks))
	}
}

func TestRegressionCachedDailyRetainsProvenanceDiagnostic(t *testing.T) {
	e := New(auditStore(t), nil, nil, nil)
	c := auditSource([]Candidate{{Track: auditTrack("a", "A"), Origins: []string{"audit"}}})
	first, _ := e.Generate(context.Background(), CollectionDaily, 1, c)
	second, err := e.Generate(context.Background(), CollectionDaily, 1, c)
	if err != nil {
		t.Fatal(err)
	}
	if second.Diagnostic.ID != first.Diagnostic.ID {
		t.Error("edition ID changed")
	}
	if second.Diagnostic.Raw == 0 || len(second.Diagnostic.Sources) == 0 {
		t.Errorf("cached diagnostic overwrote acquisition evidence: %+v", second.Diagnostic)
	}
	third, err := e.Generate(context.Background(), CollectionDaily, 1, c)
	if err != nil {
		t.Fatal(err)
	}
	if !third.Diagnostic.CacheHit || second.Diagnostic.CacheReads != 1 || third.Diagnostic.CacheReads != 2 || third.Diagnostic.LastReadAt.IsZero() {
		t.Fatalf("cache reads not retained across requests: second=%+v third=%+v", second.Diagnostic, third.Diagnostic)
	}
}

func TestDailyEditionExplicitExclusionRefresh(t *testing.T) {
	for _, blockedCount := range []int{1, 3} {
		t.Run(fmt.Sprintf("blocked_%d", blockedCount), func(t *testing.T) {
			ctx := context.Background()
			e := New(auditStore(t), nil, nil, nil)
			initial := []Candidate{{Track: auditTrack("a", "A")}, {Track: auditTrack("b", "B")}, {Track: auditTrack("c", "C")}}
			first, err := e.Generate(ctx, CollectionDaily, 3, auditSource(initial))
			if err != nil || len(first.Tracks) != 3 {
				t.Fatalf("initial edition: tracks=%v err=%v", first.Tracks, err)
			}
			blocked := map[string]bool{}
			for _, track := range first.Tracks[:blockedCount] {
				if _, err := e.SetTrackFeedback(ctx, track, -1); err != nil {
					t.Fatal(err)
				}
				blocked[track.ID] = true
			}
			fresh := append([]Candidate{}, initial...)
			for _, id := range []string{"d", "e", "f"} {
				fresh = append(fresh, Candidate{Track: auditTrack(id, id)})
			}
			second, err := e.Generate(ctx, CollectionDaily, 3, auditSource(fresh))
			if err != nil || len(second.Tracks) != 3 {
				t.Fatalf("refreshed edition: tracks=%v err=%v", second.Tracks, err)
			}
			for i, old := range first.Tracks[blockedCount:] {
				if second.Tracks[i].ID != old.ID {
					t.Fatalf("survivor order changed: %v -> %v", first.Tracks, second.Tracks)
				}
			}
			for _, track := range second.Tracks {
				if blocked[track.ID] {
					t.Fatal("excluded track in refreshed edition", track.ID)
				}
			}
			for _, candidate := range second.Candidates {
				if blocked[candidate.Track.ID] {
					t.Fatal("excluded candidate retained in refreshed edition", candidate.Track.ID)
				}
			}
			d := second.Diagnostic
			if d.Strategy != "daily_explicit_exclusion_refresh" || d.Retained != 3-blockedCount || d.ID == first.Diagnostic.ID || d.OriginalDiagnostic == nil || d.OriginalDiagnostic.ID != first.Diagnostic.ID {
				t.Fatalf("refresh lost generation provenance: %+v", d)
			}
			third, err := e.Generate(ctx, CollectionDaily, 3, auditSource(nil))
			if err != nil || !reflect.DeepEqual(third.Tracks, second.Tracks) || third.Diagnostic.ID != d.ID || !third.Diagnostic.CacheHit {
				t.Fatalf("refreshed edition unstable: err=%v diagnostic=%+v", err, third.Diagnostic)
			}
		})
	}
}

func TestRegressionScenarioMatrix(t *testing.T) {
	for _, scenario := range []string{"empty", "small_no_history", "no_history", "large_history", "all_sources_down", "one_source", "duplicates", "few_candidates", "partial", "no_tags", "unplayable", "old_releases"} {
		for _, kind := range []CollectionKind{CollectionDaily, CollectionPersonal, CollectionWeekly, CollectionRadar} {
			t.Run(scenario+"/"+string(kind), func(t *testing.T) {
				now := time.Now()
				e := &Engine{}
				rows := []Candidate{}
				sources := []CandidateSource{}
				if scenario == "small_no_history" || scenario == "no_tags" {
					e.favFn = func(context.Context) ([]domain.Track, error) {
						return []domain.Track{auditTrack("saved", "Saved")}, nil
					}
				}
				if scenario == "large_history" {
					e.histFn = func(context.Context, int) ([]store.HistoryRow, error) {
						r := make([]store.HistoryRow, 10000)
						for i := range r {
							r[i] = store.HistoryRow{Track: auditTrack(fmt.Sprint(i), fmt.Sprint(i%50)), PlayedAtMs: now.Add(-time.Hour).UnixMilli()}
						}
						return r, nil
					}
				}
				if scenario != "empty" && scenario != "all_sources_down" && scenario != "small_no_history" {
					for i := 0; i < 5; i++ {
						tr := auditTrack(fmt.Sprint(i), fmt.Sprintf("New%d", i))
						tr.ReleaseDate = now.Format("2006-01-02")
						rows = append(rows, Candidate{Track: tr, Graph: .7})
					}
				}
				if scenario == "duplicates" {
					for i := range rows {
						rows[i] = rows[0]
					}
				}
				if scenario == "few_candidates" || scenario == "partial" {
					rows = rows[:1]
				}
				if scenario == "unplayable" {
					for i := range rows {
						rows[i].Track.PlayableKind = domain.PlayableExternal
					}
				}
				if scenario == "old_releases" {
					for i := range rows {
						rows[i].Track.ReleaseDate = "2001-01-01"
					}
				}
				if scenario == "all_sources_down" || scenario == "partial" {
					sources = append(sources, CandidateSource{Name: "fault", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
						return CandidatePage{Candidates: rows}, fmt.Errorf("offline")
					}})
				} else if len(rows) > 0 {
					sources = append(sources, auditSource(rows))
				}
				start := time.Now()
				r, err := e.Generate(context.Background(), kind, 10, sources...)
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Tracks) == 0 && r.Diagnostic.EmptyReason == "" {
					t.Error("unexplained empty")
				}
				t.Logf("tracks=%d raw=%d ranked=%d reason=%s time=%s", len(r.Tracks), r.Diagnostic.Raw, r.Diagnostic.Ranked, r.Diagnostic.EmptyReason, time.Since(start))
			})
		}
	}
}

func TestRegressionConcurrentGenerateAndCancellation(t *testing.T) {
	e := New(auditStore(t), nil, nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := e.Generate(context.Background(), CollectionPersonal, 4, auditSource([]Candidate{{Track: auditTrack(fmt.Sprint(i), fmt.Sprint(i))}}))
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := e.Generate(ctx, CollectionPersonal, 4)
	t.Logf("already canceled Generate error: %v", err)
}

func TestRegressionCanonicalDuplicatesMustNotStopExpansion(t *testing.T) {
	calls := 0
	s := CandidateSource{Name: "duplicate_pages", Fetch: func(_ context.Context, page int, b *RequestBudget) (CandidatePage, error) {
		calls++
		if !b.Take() {
			return CandidatePage{}, errRequestBudget
		}
		rows := []Candidate{}
		if page == 0 {
			for i := 0; i < 60; i++ {
				tr := auditTrack(fmt.Sprint(i), "Same")
				tr.Title = fmt.Sprintf("%sSong", strings.Repeat("!", i))
				rows = append(rows, Candidate{Track: tr})
			}
			return CandidatePage{Candidates: rows, More: true}, nil
		}
		for i := 0; i < 10; i++ {
			rows = append(rows, Candidate{Track: auditTrack(fmt.Sprintf("fresh%d", i), fmt.Sprintf("Other%d", i))})
		}
		return CandidatePage{Candidates: rows}, nil
	}}
	r, err := (&Engine{}).Generate(context.Background(), CollectionPersonal, 10, s)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("pages=%d raw=%d normalized=%d final=%d", calls, r.Diagnostic.Raw, r.Diagnostic.Normalized, len(r.Tracks))
	if calls < 2 || len(r.Tracks) < 10 {
		t.Error("raw-key target stopped before canonical dedup; available later page was not searched")
	}
}

func BenchmarkCollectionSelectionDistribution(b *testing.B) {
	for _, shape := range []string{"100_artists", "1_artist"} {
		b.Run(shape, func(b *testing.B) {
			now := time.Now()
			p := (&Engine{}).CollectionProfile(context.Background(), now)
			pool := []Candidate{}
			for i := 0; i < 600; i++ {
				artist := "Same"
				if shape == "100_artists" {
					artist = fmt.Sprint(i % 100)
				}
				pool = append(pool, Candidate{Track: auditTrack(fmt.Sprint(i), artist), Graph: .7})
			}
			e := &Engine{}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				e.selectCollection(p, pool, 40, newCollectionDiagnostic(CollectionPersonal, p, now), now)
			}
		})
	}
}

func TestRegressionDJProfileIncludesLearnedNegativeTaste(t *testing.T) {
	now := time.Now()
	st := auditStore(t)
	e := New(st, nil, nil, nil)
	e.favFn = func(context.Context) ([]domain.Track, error) {
		return []domain.Track{auditTrack("a", "Artist"), auditTrack("b", "Other")}, nil
	}
	before := e.IntelligenceTaste(context.Background())
	rows := []rankingReaction{}
	for i := 0; i < 3; i++ {
		rows = append(rows, rankingReaction{Event: intelligence.FeedbackEvent{ID: fmt.Sprint(i), Kind: intelligence.FeedbackSkip, At: now.Add(-time.Minute), DurationMS: 180000, PlayedMS: 1000}, Track: intelligence.TrackSummary{Title: "a", Artists: []string{"Artist"}}})
	}
	raw, _ := json.Marshal(rows)
	st.SettingSet(context.Background(), "intelligence.private.reactions", string(raw))
	p := e.CollectionProfile(context.Background(), now)
	after := e.IntelligenceTaste(context.Background())
	t.Logf("learned negative=%g revision before=%d after=%d", p.NegativeArtists["artist"], before.Revision, after.Revision)
	if p.NegativeArtists["artist"] <= 0 {
		t.Fatal("fixture lacks learned negative")
	}
	if reflect.DeepEqual(before, after) {
		t.Error("learned negative taste absent from exported DJ profile/revision")
	}
}

func TestRecordingExclusionsPreserveOtherPhonograms(t *testing.T) {
	ctx := context.Background()
	st := auditStore(t)
	e := New(st, nil, nil, nil)
	original := auditTrack("Song", "Artist")
	original.ISRC = "USAAA2600001"
	if _, err := e.SetTrackFeedback(ctx, original, -1); err != nil {
		t.Fatal(err)
	}
	decorated := original
	decorated.ID = "alternative"
	decorated.Title = "Song (Official Audio)"
	other := original
	other.ID = "different"
	other.ISRC = "USAAA2600002"
	variants := []domain.Track{other}
	for _, name := range []string{"Song (Live)", "Song (Remix)", "Song (Acoustic)", "Song (Remaster)"} {
		v := original
		v.ID = name
		v.Title = name
		variants = append(variants, v)
	}
	p := e.CollectionProfile(ctx, time.Now())
	if !p.recordingBlocked(decorated) {
		t.Fatal("alternative bypassed dislike")
	}
	for _, v := range variants {
		if p.recordingBlocked(v) {
			t.Fatal("distinct phonogram blocked", v)
		}
	}
	allowed := e.Allowed(ctx, append(variants, decorated))
	if len(allowed) != len(variants) {
		t.Fatal("DJ/ordinary exclusions disagree", allowed)
	}
	if _, err := e.SetTrackFeedback(ctx, decorated, 0); err != nil {
		t.Fatal(err)
	}
	if e.CollectionProfile(ctx, time.Now()).recordingBlocked(original) {
		t.Fatal("undo did not clear equivalent feedback")
	}
}

func TestNegativeTagStrengthDecaysAndArtistBlockUndo(t *testing.T) {
	if negativeTagAffinity(tagVector{"rock": .5}, tagVector{"rock": 1}) <= negativeTagAffinity(tagVector{"rock": .00001}, tagVector{"rock": 1}) {
		t.Fatal("negative tag magnitude cancelled")
	}
	ctx := context.Background()
	e := New(auditStore(t), nil, nil, nil)
	if _, err := e.SetFeedback(ctx, "Artist", "*", -1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetFeedback(ctx, "Artist", "*", 0); err != nil {
		t.Fatal(err)
	}
	p := e.CollectionProfile(ctx, time.Now())
	if len(p.blockedArtists) != 0 || len(p.NegativeArtists) != 0 {
		t.Fatal("artist exclusion survived undo", p)
	}
}

func TestHistoryTimestampUsesRecordingIdentity(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	original := auditTrack("Song", "Artist")
	original.ISRC = "USAAA2600001"
	e := &Engine{histFn: func(context.Context, int) ([]store.HistoryRow, error) {
		return []store.HistoryRow{{Track: original, PlayedAtMs: now.UnixMilli()}}, nil
	}}
	p := e.CollectionProfile(ctx, now)
	alias := original
	alias.Title = "Song (Official Audio)"
	other := alias
	other.ISRC = "USAAA2600002"
	if p.recordingPlayedAt(alias) != now.UnixMilli() || p.recordingPlayedAt(other) != 0 {
		t.Fatal("history timestamp uses raw title instead of phonogram")
	}
}
