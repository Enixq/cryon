package recommendations

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
)

type realProfileFixture struct {
	Favorites []struct {
		Track domain.Track `json:"track"`
		At    int64        `json:"at"`
	} `json:"favorites"`
	History   []store.HistoryRow `json:"history"`
	Feedback  json.RawMessage    `json:"feedback"`
	Reactions []struct {
		Event json.RawMessage `json:"event"`
		Track json.RawMessage `json:"track"`
	} `json:"reactions"`
	DJReplay []struct {
		At         int64                    `json:"at"`
		Candidates []intelligence.Candidate `json:"candidates"`
	} `json:"djReplay"`
}

func loadRealProfile(t *testing.T) realProfileFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/real_profile_features.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "https://") || strings.Contains(string(raw), "http://") || strings.Contains(string(raw), "C:\\") {
		t.Fatal("fixture contains a URL or private path")
	}
	var f realProfileFixture
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}
func fixtureEngine(t *testing.T, f realProfileFixture, cutoff time.Time) *Engine {
	t.Helper()
	st := auditStore(t)
	ctx := context.Background()
	favorites := []domain.Track{}
	history := []store.HistoryRow{}
	for _, r := range f.Favorites {
		if r.At <= cutoff.UnixMilli() {
			favorites = append(favorites, r.Track)
		}
	}
	for _, r := range f.History {
		if r.PlayedAtMs <= cutoff.UnixMilli() {
			history = append(history, r)
		}
	}
	// Future feedback is not available in a historical evaluation. The source
	// legacy rating map has no per-rating timestamps, so omit it there entirely.
	if cutoff.UnixMilli() >= f.History[0].PlayedAtMs {
		if err := st.SettingSet(ctx, "reco.feedback", string(f.Feedback)); err != nil {
			t.Fatal(err)
		}
	}
	events := []json.RawMessage{}
	for _, r := range f.Reactions {
		var at struct {
			At time.Time `json:"at"`
		}
		if json.Unmarshal(r.Event, &at) != nil {
			t.Fatal("event time")
		}
		if !at.At.After(cutoff) {
			b, _ := json.Marshal(r)
			events = append(events, b)
		}
	}
	b, _ := json.Marshal(events)
	if err := st.SettingSet(ctx, "intelligence.private.reactions", string(b)); err != nil {
		t.Fatal(err)
	}
	e := New(st, nil, nil, nil)
	e.favFn = func(context.Context) ([]domain.Track, error) { return favorites, nil }
	e.histFn = func(context.Context, int) ([]store.HistoryRow, error) { return history, nil }
	return e
}
func TestRealProfileSnapshot(t *testing.T) {
	f := loadRealProfile(t)
	if len(f.Favorites) != 26 || len(f.History) != 410 {
		t.Fatal("fixture changed", len(f.Favorites), len(f.History))
	}
	now := time.UnixMilli(f.History[0].PlayedAtMs + 1000)
	e := fixtureEngine(t, f, now)
	p := e.CollectionProfile(context.Background(), now)
	pool := []Candidate{}
	for _, r := range f.Favorites {
		pool = append(pool, Candidate{Track: r.Track, Origins: []string{"library"}})
	}
	result := e.selectCollection(p, pool, 20, newCollectionDiagnostic(CollectionDaily, p, now), now)
	if len(result.Tracks) == 0 {
		t.Fatal("actual favorites produced empty daily mix", result.Diagnostic)
	}
	t.Logf("actual profile: favorites=%d history=%d artists=%d tags=%d evidence=%d confidence=%.3f daily=%d", len(f.Favorites), len(f.History), len(p.Artists), len(p.Tags), p.Evidence, p.Confidence, len(result.Tracks))
}
func TestRealProfileChronologicalEvaluation(t *testing.T) {
	f := loadRealProfile(t)
	// Hold out the last six actual favorite additions. Training ends strictly
	// before their timestamps; later plays, reactions and legacy ratings are absent.
	cutoff := time.UnixMilli(f.Favorites[len(f.Favorites)-6].At - 1)
	e := fixtureEngine(t, f, cutoff)
	p := e.CollectionProfile(context.Background(), cutoff)
	labels := map[string]bool{}
	pool := map[string]domain.Track{}
	for _, r := range f.Favorites {
		if r.At > cutoff.UnixMilli() {
			labels[trackKey(r.Track)] = true
			pool[trackKey(r.Track)] = r.Track
		}
	}
	for _, r := range f.History {
		pool[trackKey(r.Track)] = r.Track
	}
	for _, r := range f.Favorites {
		if r.At <= cutoff.UnixMilli() {
			delete(pool, trackKey(r.Track))
		}
	}
	tracks := []domain.Track{}
	for _, r := range pool {
		tracks = append(tracks, r)
	}
	sort.Slice(tracks, func(i, j int) bool { return trackKey(tracks[i]) < trackKey(tracks[j]) })
	measure := func(ts []domain.Track) (hits int, ndcg float64) {
		dcg, ideal := 0.0, 0.0
		for i, r := range ts[:min(20, len(ts))] {
			if labels[trackKey(r)] {
				hits++
				dcg += 1 / math.Log2(float64(i+2))
			}
		}
		for i := 0; i < min(20, len(labels)); i++ {
			ideal += 1 / math.Log2(float64(i+2))
		}
		if ideal > 0 {
			ndcg = dcg / ideal
		}
		return
	}
	baseline := append([]domain.Track{}, tracks...)
	sort.SliceStable(tracks, func(i, j int) bool {
		return collectionScore(p, Candidate{Track: tracks[i]}, CollectionPersonal, cutoff) > collectionScore(p, Candidate{Track: tracks[j]}, CollectionPersonal, cutoff)
	})
	hits, ndcg := measure(tracks)
	bh, bn := measure(baseline)
	frequency := map[string]float64{}
	recency := map[string]int64{}
	for _, r := range f.History {
		if r.PlayedAtMs <= cutoff.UnixMilli() {
			for _, artist := range r.Track.Artists {
				frequency[artist]++
				if r.PlayedAtMs > recency[artist] {
					recency[artist] = r.PlayedAtMs
				}
			}
		}
	}
	for _, r := range f.Favorites {
		if r.At <= cutoff.UnixMilli() {
			for _, artist := range r.Track.Artists {
				frequency[artist] += 3
			}
		}
	}
	for _, kind := range []string{"artist_frequency", "recent_artist"} {
		rows := append([]domain.Track{}, baseline...)
		score := func(t domain.Track) float64 {
			v := 0.0
			for _, a := range t.Artists {
				w := frequency[a]
				if kind == "recent_artist" {
					w = float64(recency[a])
				}
				v = math.Max(v, w)
			}
			return v
		}
		sort.SliceStable(rows, func(i, j int) bool { return score(rows[i]) > score(rows[j]) })
		h, n := measure(rows)
		t.Logf("simple baseline=%s hits@20=%d recall@20=%.3f NDCG@20=%.3f", kind, h, float64(h)/float64(len(labels)), n)
	}
	t.Logf("chronological actual favorites: train=%d labels=%d pool=%d hits@20=%d recall@20=%.3f NDCG@20=%.3f; deterministic baseline hits=%d NDCG=%.3f", len(f.Favorites)-len(labels), len(labels), len(pool), hits, float64(hits)/float64(len(labels)), ndcg, bh, bn)
	// This reports observed labels, without inventing judgements for unlabelled
	// songs or claiming that artist-overlap measures acoustic similarity.
}

func TestRealProfileArchivedCandidateReplay(t *testing.T) {
	f := loadRealProfile(t)
	plans, total, futureRejected, baselineTotal, baselineRejected := 0, 0, 0, 0, 0
	for _, replay := range f.DJReplay {
		cutoff := time.UnixMilli(replay.At)
		future := []domain.Track{}
		for _, r := range f.Reactions {
			var event intelligence.FeedbackEvent
			var track intelligence.TrackSummary
			if json.Unmarshal(r.Event, &event) != nil || json.Unmarshal(r.Track, &track) != nil {
				t.Fatal("invalid reaction")
			}
			if event.Kind == intelligence.FeedbackDislike && event.At.After(cutoff) && event.At.Before(cutoff.Add(48*time.Hour)) {
				future = append(future, domain.Track{Title: track.Title, Artists: track.Artists, DurationMs: track.DurationMS, ISRC: track.ISRC})
			}
		}
		if len(future) == 0 {
			continue
		}
		// Reuse archived pools as an offline personal-ranking replay. No unknown
		// track is labelled positive, and post-cutoff feedback is excluded from training.
		e := fixtureEngine(t, f, cutoff)
		p := e.CollectionProfile(context.Background(), cutoff)
		taste := intelligence.TasteProfile{}
		for name, weight := range p.Artists {
			taste.Preferences = append(taste.Preferences, intelligence.ArtistPreference{Name: name, Weight: weight, Confidence: p.Confidence})
		}
		for name, weight := range p.Tags {
			taste.Tags = append(taste.Tags, intelligence.WeightedTag{Name: name, Weight: weight})
		}
		for name, weight := range p.NegativeArtists {
			taste.NegativeArtists = append(taste.NegativeArtists, intelligence.WeightedTag{Name: name, Weight: weight})
		}
		for name, weight := range p.NegativeTags {
			taste.NegativeTags = append(taste.NegativeTags, intelligence.WeightedTag{Name: name, Weight: weight})
		}
		for name := range p.blockedArtists {
			taste.BlockedArtists = append(taste.BlockedArtists, name)
		}
		pool := []domain.Track{}
		cs := append([]intelligence.Candidate{}, replay.Candidates...)
		for _, c := range cs {
			service, id, _ := strings.Cut(c.Track.ID, ":")
			pool = append(pool, domain.Track{ID: id, Service: domain.ServiceID(service), Title: c.Track.Title, Artists: c.Track.Artists, Album: c.Track.Album, Tags: c.Track.Tags, DurationMs: c.Track.DurationMS, ISRC: c.Track.ISRC})
		}
		evidence := e.DJEvidence(context.Background(), pool, domain.Track{}, taste, nil)
		for i := range cs {
			evidence[i].RecentlyPlayed = p.played[trackKey(pool[i])] > cutoff.Add(-24*time.Hour).UnixMilli()
			evidence[i].RecentlySuggested = cs[i].Evidence.RecentlySuggested
			cs[i].Evidence = evidence[i]
		}
		_, rows := e.RankDJCandidates(context.Background(), intelligence.SelectionInput{Context: intelligence.PlanningInput{Taste: taste, Session: intelligence.SessionProfile{Mode: intelligence.RadioInfinite}}, Strategy: intelligence.Strategy{Diversity: .7, Exploration: .2}, Candidates: cs}, pool, 20)
		index := &identity.RecordingIndex{}
		for _, r := range future {
			index.Add(r)
		}
		for _, r := range rows {
			if index.Contains(r) {
				futureRejected++
			}
		}
		for _, r := range pool[:min(20, len(pool))] {
			if index.Contains(r) {
				baselineRejected++
			}
		}
		total += len(rows)
		baselineTotal += min(20, len(pool))
		plans++
	}
	if plans == 0 {
		t.Fatal("no chronological replay")
	}
	t.Logf("archived pools replay (personal ranking, not original session reproduction): plans=%d recommended=%d subsequently_disliked=%d; first-pool-order baseline recommended=%d subsequently_disliked=%d; unlabelled tracks remain unknown", plans, total, futureRejected, baselineTotal, baselineRejected)
}
