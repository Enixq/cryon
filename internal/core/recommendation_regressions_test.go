package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/store/sqlite"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegressionFavoriteFailureMustNotCommitInvisibleChanges(t *testing.T) {
	ctx := context.Background()
	s := sqlite.OpenPath(filepath.Join(t.TempDir(), "audit.db"))
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a := &App{ctx: ctx, store: s, platform: nullHost{}}
	s.SettingSet(ctx, "intelligence.private.reactions", "{broken")
	tr := domain.Track{ID: "a", Service: domain.ServiceLocal, Title: "A", Artists: []string{"Artist"}, PlayableKind: domain.PlayableStream}
	err := a.AddFavorite(tr)
	rows, _ := s.FavoriteList(ctx)
	t.Logf("AddFavorite error=%v persisted=%d", err, len(rows))
	if err != nil && len(rows) > 0 {
		t.Error("favorite committed although caller received failure; event not emitted")
	}
	if err := s.FavoriteAdd(ctx, tr); err != nil {
		t.Fatal(err)
	}
	err = a.RemoveFavorite("local", "a")
	rows, _ = s.FavoriteList(ctx)
	t.Logf("RemoveFavorite error=%v persisted=%d", err, len(rows))
	if err != nil && len(rows) != 1 {
		t.Error("favorite removed although caller received failure; event not emitted")
	}
	raw, _, _ := s.SettingGet(ctx, "intelligence.private.reactions")
	if raw != "{broken" {
		t.Error("corrupt journal overwritten")
	}
}

func TestRatingTransactionRollbackAndConcurrentDelivery(t *testing.T) {
	a := coordinatorApp(t)
	a.platform = nullHost{}
	ctx := context.Background()
	tr := domain.Track{ID: "one", Service: domain.ServiceLocal, Title: "Song", Artists: []string{"Artist"}, ISRC: "USAAA2600001"}
	a.store.SettingSet(ctx, "reco.feedback", "{broken")
	if _, err := a.RateRecommendation(tr, 1); err == nil {
		t.Fatal("malformed rating accepted")
	}
	favorites, _ := a.store.FavoriteList(ctx)
	if len(favorites) != 0 {
		t.Fatal("favorite committed before rating")
	}
	journal, _, _ := a.store.SettingGet(ctx, "intelligence.private.reactions")
	if journal != "" {
		t.Fatal("behavior committed before rating")
	}
	a.store.SettingSet(ctx, "reco.feedback", "")
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			track := tr
			track.ID = fmt.Sprint(i)
			track.Title = "Song " + track.ID
			_, err := a.RateRecommendation(track, 1)
			failures <- err
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	favorites, _ = a.store.FavoriteList(ctx)
	if len(favorites) != 8 {
		t.Fatal("lost concurrent library writes", len(favorites))
	}
	state, err := a.reco.FeedbackState(ctx)
	if err != nil || len(state) != 8 {
		t.Fatal("lost concurrent ratings", state, err)
	}
	journal, _, _ = a.store.SettingGet(ctx, "intelligence.private.reactions")
	var rows []djReaction
	if err = json.Unmarshal([]byte(journal), &rows); err != nil || len(rows) != 8 {
		t.Fatal("lost journal events", journal, err)
	}
}

type regressionCancelableSource struct{ started chan struct{} }

func (s *regressionCancelableSource) ID() domain.ServiceID { return domain.ServiceSoundCloud }
func (s *regressionCancelableSource) Search(ctx context.Context, _ string) ([]domain.Track, error) {
	close(s.started)
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestRecommendationHTTPDisconnectCancelsActualSearch(t *testing.T) {
	a := coordinatorApp(t)
	a.platform = nullHost{}
	a.runtimeErrors = map[domain.ServiceID]string{}
	a.validationErrors = map[domain.ServiceID]string{}
	svc := &regressionCancelableSource{started: make(chan struct{})}
	a.registry = map[domain.ServiceID]domain.MusicService{svc.ID(): svc}
	a.store.FavoriteAdd(a.ctx, domain.Track{ID: "seed", Service: domain.ServiceLocal, Title: "Seed", Artists: []string{"Artist"}})
	a.reco = recommendations.New(a.store, nil, nil, func(ctx context.Context, q string) ([]domain.Track, error) {
		return a.searchInSourcesContext(ctx, q, []string{"soundcloud"})
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.APIHandler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/recommendations?limit=1", nil).WithContext(ctx))
	}()
	select {
	case <-svc.started:
	case <-time.After(2 * time.Second):
		t.Fatal("actual search did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("disconnected request still running")
	}
	if _, ok := a.reco.CollectionDiagnostic(context.Background(), recommendations.CollectionPersonal); ok {
		t.Fatal("cancelled request persisted an edition")
	}
}

type regressionNetworkError struct{}

func (regressionNetworkError) Error() string   { return "temporary transport failure" }
func (regressionNetworkError) Timeout() bool   { return false }
func (regressionNetworkError) Temporary() bool { return true }

var _ net.Error = regressionNetworkError{}

type regressionSearchService struct {
	calls   atomic.Int32
	failure error
	partial bool
}

func (s *regressionSearchService) ID() domain.ServiceID { return domain.ServiceSoundCloud }
func (s *regressionSearchService) Search(context.Context, string) ([]domain.Track, error) {
	s.calls.Add(1)
	if s.partial {
		return []domain.Track{{ID: "new", Service: s.ID(), Title: "New", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}}, s.failure
	}
	return nil, s.failure
}
func TestRealSearchAcquisitionDiagnosticsAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		partial bool
		failure error
		calls   int
		code    string
	}{
		{"partial", true, errors.New("HTTP 503"), 1, "source_error"},
		{"network", false, regressionNetworkError{}, 2, "network_error"},
		{"authorization", false, errors.New("HTTP 401 secret=not-for-diagnostics"), 1, "authorization"},
		{"timeout", false, context.DeadlineExceeded, 1, "timeout"},
		{"empty", false, nil, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := coordinatorApp(t)
			a.platform = nullHost{}
			a.runtimeErrors = map[domain.ServiceID]string{}
			a.validationErrors = map[domain.ServiceID]string{}
			svc := &regressionSearchService{failure: tc.failure, partial: tc.partial}
			a.registry = map[domain.ServiceID]domain.MusicService{svc.ID(): svc}
			seed := domain.Track{ID: "seed", Service: domain.ServiceLocal, Title: "Seed", Artists: []string{"Artist"}}
			if err := a.store.FavoriteAdd(a.ctx, seed); err != nil {
				t.Fatal(err)
			}
			a.reco = recommendations.New(a.store, nil, nil, func(ctx context.Context, q string) ([]domain.Track, error) {
				return a.searchInSourcesContext(ctx, q, []string{"soundcloud"})
			})
			a.reco.SetDJSourceSearch(func() []string { return []string{"soundcloud"} }, func(ctx context.Context, source, q string) ([]domain.Track, error) {
				return a.searchInSourcesContext(ctx, q, []string{source})
			})
			result, err := a.reco.Generate(a.ctx, recommendations.CollectionPersonal, 1)
			if err != nil {
				t.Fatal(err)
			}
			if int(svc.calls.Load()) != tc.calls {
				t.Fatalf("search calls=%d want %d", svc.calls.Load(), tc.calls)
			}
			found := false
			for _, source := range result.Diagnostic.Sources {
				if source.Name == "soundcloud_artist_catalog" {
					found = true
					if tc.code == "" {
						if len(source.Errors) > 0 {
							t.Fatal(source.Errors)
						}
					} else if len(source.Errors) == 0 || source.Errors[0] != tc.code {
						t.Fatal(source.Errors)
					}
				}
			}
			if !found {
				t.Fatal("real adapter not connected to acquisition")
			}
			if tc.partial && len(result.Tracks) != 1 {
				t.Fatal("partial data dropped", result)
			}
		})
	}
}

func TestDJFeedbackAndJournalCommitTogether(t *testing.T) {
	a := coordinatorApp(t)
	repo := a.store.(intelligence.SessionRepository)
	ctx := context.Background()
	session := intelligence.SessionProfile{ID: "atomic-session", Mode: intelligence.RadioInfinite}
	if err := repo.CreateDJSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	candidate := intelligence.Candidate{ID: "one", Track: intelligence.TrackSummary{ID: "local:one", Title: "Song", Artists: []string{"Artist"}}}
	if err := repo.SaveDJCandidates(ctx, session.ID, "plan", []intelligence.Candidate{candidate}); err != nil {
		t.Fatal(err)
	}
	event := intelligence.FeedbackEvent{ID: "atomic-event", SessionID: session.ID, PlanID: "plan", TrackID: "local:one", Kind: intelligence.FeedbackLike, At: time.Now().UTC()}
	raw, _ := json.Marshal(event)
	post := func() int {
		w := httptest.NewRecorder()
		a.APIHandler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/intelligence/feedback", bytes.NewReader(raw)))
		return w.Code
	}
	a.store.SettingSet(ctx, "intelligence.private.reactions", "{broken")
	if post() < 400 {
		t.Fatal("corrupt journal accepted")
	}
	rows, _ := repo.DJFeedback(ctx, session.ID, 20)
	if len(rows) != 0 {
		t.Fatal("session committed without journal")
	}
	a.store.SettingSet(ctx, "intelligence.private.reactions", "")
	if post() != 200 || post() != 200 {
		t.Fatal("retry/duplicate failed")
	}
	journal, _, _ := a.store.SettingGet(ctx, "intelligence.private.reactions")
	var reactions []djReaction
	if err := json.Unmarshal([]byte(journal), &reactions); err != nil || len(reactions) != 1 {
		t.Fatal(journal, err)
	}
	rows, _ = repo.DJFeedback(ctx, session.ID, 20)
	if len(rows) != 1 {
		t.Fatal("duplicate feedback")
	}
}
func TestRegressionCanceledHTTPRecommendationMustStop(t *testing.T) {
	a := coordinatorApp(t)
	req := httptest.NewRequest("GET", "/v1/recommendations?limit=1", nil)
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(w, req)
	_, ok := a.reco.CollectionDiagnostic(context.Background(), recommendations.CollectionPersonal)
	t.Logf("canceled HTTP status=%d diagnostic persisted=%v", w.Code, ok)
	if ok {
		t.Error("canceled HTTP request still ran and persisted recommendation task")
	}
}

type auditFailingSearch struct{}

func (auditFailingSearch) ID() domain.ServiceID { return domain.ServiceSoundCloud }
func (auditFailingSearch) Search(context.Context, string) ([]domain.Track, error) {
	return []domain.Track{{ID: "partial", Service: domain.ServiceSoundCloud, Title: "Song", Artists: []string{"Artist"}, PlayableKind: domain.PlayableStream}}, errors.New("transport failed after partial data")
}
func TestRegressionActualSearchAdapterPreservesFailuresAndPartialRows(t *testing.T) {
	a := coordinatorApp(t)
	a.platform = nullHost{}
	a.runtimeErrors = map[domain.ServiceID]string{}
	a.validationErrors = map[domain.ServiceID]string{}
	a.registry = map[domain.ServiceID]domain.MusicService{domain.ServiceSoundCloud: auditFailingSearch{}}
	rows, err := a.searchInSourcesContext(context.Background(), "Artist", []string{"soundcloud"})
	t.Logf("actual core adapter rows=%d err=%v", len(rows), err)
	if err == nil {
		t.Error("source error swallowed before acquisition/diagnostics/retry")
	}
	if len(rows) == 0 {
		t.Error("source partial candidates dropped before acquisition")
	}
}
