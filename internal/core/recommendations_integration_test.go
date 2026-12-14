package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/store/sqlite"
)

type releaseFixture struct {
	id     domain.ServiceID
	tracks []domain.Track
	err    error
}

func (s releaseFixture) ID() domain.ServiceID                                   { return s.id }
func (s releaseFixture) Search(context.Context, string) ([]domain.Track, error) { return nil, s.err }
func (s releaseFixture) NewReleases(context.Context, int) ([]domain.Track, error) {
	return s.tracks, s.err
}
func (s releaseFixture) ArtistNewReleases(context.Context, string, int) ([]domain.Track, error) {
	return s.tracks, s.err
}

func TestRadarIndependentSourcesAndSafeDiagnosticAPI(t *testing.T) {
	a := coordinatorApp(t)
	favorite := domain.Track{ID: "favorite", Service: domain.ServiceLocal, Title: "Favorite", Artists: []string{"Artist"}, Genre: "rock", PlayableKind: domain.PlayableStream}
	if err := a.store.FavoriteAdd(a.ctx, favorite); err != nil {
		t.Fatal(err)
	}
	fresh := favorite
	fresh.ID = "fresh"
	fresh.Title = "Fresh"
	fresh.ReleaseDate = time.Now().Format("2006-01-02")
	old := fresh
	old.ID = "old"
	old.ReleaseDate = "2001-01-01"
	a.registry = map[domain.ServiceID]domain.MusicService{
		domain.ServiceYandex:     releaseFixture{domain.ServiceYandex, []domain.Track{fresh, old}, nil},
		domain.ServiceSoundCloud: releaseFixture{domain.ServiceSoundCloud, nil, errors.New("https://example.invalid/?api_key=secret")},
	}
	tracks, err := a.ListNewReleases(10)
	if err != nil || len(tracks) != 1 || tracks[0].ID != "fresh" {
		t.Fatal(tracks, err)
	}
	w := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/recommendations/diagnostics?kind=radar", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal(w.Code, w.Body.String())
	}
	var d recommendations.CollectionDiagnostic
	if json.Unmarshal(w.Body.Bytes(), &d) != nil || d.Final != 1 || d.Excluded["not_recent_release"] < 1 || len(d.Sources) < 3 {
		t.Fatal(w.Body.String())
	}
	foundFailure := false
	for _, s := range d.Sources {
		foundFailure = foundFailure || len(s.Errors) > 0
	}
	if !foundFailure {
		t.Fatal("source failure silently lost", d)
	}
}

func TestCollectionsFeedbackAndDiagnosticsSurviveSQLiteReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collections.db")
	ctx := context.Background()
	st := sqlite.OpenPath(path)
	if err := st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, store: st, reco: recommendations.New(st, nil, nil, nil), platform: nullHost{}}
	track := domain.Track{ID: "saved", Service: domain.ServiceLocal, Title: "Saved", Artists: []string{"Artist"}, Genre: "rock", Tags: []string{"indie"}, PlayableKind: domain.PlayableStream}
	if err := a.AddFavorite(track); err != nil {
		t.Fatal(err)
	}
	before, err := a.ListDailyMix(1)
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	d, ok := a.reco.CollectionDiagnostic(ctx, recommendations.CollectionDaily)
	if !ok || d.ID == "" {
		t.Fatal(d)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = sqlite.OpenPath(path)
	if err := st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a.store = st
	a.reco = recommendations.New(st, nil, nil, nil)
	if restored, ok := a.reco.CollectionDiagnostic(ctx, recommendations.CollectionDaily); !ok || restored.ID != d.ID {
		t.Fatal("diagnostic not durable", restored)
	}
	after, err := a.ListDailyMix(1)
	if err != nil || len(after) != 1 || after[0].ID != before[0].ID {
		t.Fatal(after, err)
	}
	if err := a.RemoveFavorite("local", "saved"); err != nil {
		t.Fatal(err)
	}
	raw, _, err := st.SettingGet(ctx, "intelligence.private.reactions")
	if err != nil || !strings.Contains(raw, "favorite_added") || !strings.Contains(raw, "favorite_removed") {
		t.Fatal(raw, err)
	}
	if _, err := a.SetRecoFeedback("Artist", "Saved", -1); err != nil {
		t.Fatal(err)
	}
	blocked, err := a.ListDailyMix(1)
	if err != nil || len(blocked) != 0 {
		t.Fatal("cached edition ignored new exclusion", blocked, err)
	}
}
