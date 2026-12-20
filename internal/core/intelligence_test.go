package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/logging"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/services/lastfm"
	"Cryon2/internal/store/sqlite"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDJSettingsNeverExposeKey(t *testing.T) {
	a := &App{ctx: context.Background(), store: &notificationFeedbackStore{settings: map[string]string{}}}
	c := DJConfig{Enabled: true, Provider: "openai", Model: "model", APIKey: "private-test-key", DailySegments: 10}
	if err := a.ConfigureIntelligence(c); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(a.IntelligenceStatus())
	if strings.Contains(string(raw), c.APIKey) {
		t.Fatal("key leaked")
	}
	if _, err := a.GetSetting(djConfigKey); err == nil {
		t.Fatal("generic getter exposes secret")
	}
	if err := a.SetSetting(djConfigKey, "{}"); err == nil {
		t.Fatal("generic setter bypasses validation")
	}
	c.APIKey = ""
	if err := a.ConfigureIntelligence(c); err != nil {
		t.Fatal("same endpoint lost key", err)
	}
	c.BaseURL = "https://other.example/v1"
	if err := a.ConfigureIntelligence(c); err == nil {
		t.Fatal("key reused for other endpoint")
	}
	rec := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/intelligence/config", nil))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "private-test-key") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestIntelligenceDiagnosticsReportsOptionalAudioMuse(t *testing.T) {
	a := &App{ctx: context.Background()}
	rec := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/intelligence/diagnostics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, body %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		AudioMuse struct {
			State      string `json:"state"`
			Configured bool   `json:"configured"`
		} `json:"audioMuse"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.AudioMuse.Configured || payload.AudioMuse.State != "not_configured" {
		t.Fatalf("unexpected AudioMuse diagnostics: %+v", payload.AudioMuse)
	}
}

func TestDJSubmissionHonorsConfigurationAndPersistedBudget(t *testing.T) {
	a := coordinatorApp(t)
	ctx := context.Background()
	st := a.store
	a.reco.SetTrackSimilarity(func(context.Context, domain.Track) ([]domain.Track, error) {
		return []domain.Track{{ID: "new", Title: "New", Artists: []string{"Artist"}, Service: domain.ServiceSoundCloud}}, nil
	})
	cfg := DJConfig{Enabled: true, Provider: "openai", Model: "mock", APIKey: "test", Revision: 2, DailySegments: 1}
	raw, _ := json.Marshal(cfg)
	_ = st.SettingSet(ctx, djConfigKey, string(raw))
	usage, _ := json.Marshal(djUsage{Day: time.Now().UTC().Format("2006-01-02"), Used: 1, Tokens: 123})
	_ = st.SettingSet(ctx, "intelligence.private.usage", string(usage))
	_ = st.SettingSet(ctx, "intelligence.private.failedRevision", "2")
	session := intelligence.SessionProfile{ID: "budget", Mode: intelligence.RadioTrack, Seed: &intelligence.TrackSummary{ID: "yandex:seed"}}
	_ = st.(intelligence.SessionRepository).CreateDJSession(ctx, session)
	req := djRadioRequest{Mode: intelligence.RadioTrack, Limit: 5}
	a.prepareDJ(cfg, session, a.reco.IntelligenceTaste(ctx), req, nil)
	a.dj.Lock()
	done := a.dj.done
	a.dj.Unlock()
	if done == nil {
		t.Fatal("budget or legacy failed revision blocked local preparation")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("local preparation blocked")
	}
	status := a.IntelligenceStatus()
	if status.UsedToday != 1 || status.TokensToday != 123 || status.Diagnostic.LLMCalls != 0 || status.Diagnostic.Stage != "ready" {
		t.Fatal("persisted budget must apply only to model calls", status)
	}
	old := cfg
	old.Revision--
	a.prepareDJ(old, session, a.reco.IntelligenceTaste(ctx), req, nil)
	cfg.Enabled = false
	raw, _ = json.Marshal(cfg)
	_ = st.SettingSet(ctx, djConfigKey, string(raw))
	a.prepareDJ(cfg, session, a.reco.IntelligenceTaste(ctx), req, nil)
	a.dj.Lock()
	unchanged := a.dj.done == done
	a.dj.Unlock()
	if !unchanged {
		t.Fatal("disabled or stale config started another job")
	}
}

func TestDJBackgroundPlanSearchSelectAndConsume(t *testing.T) {
	logging.SetDataDirOverride(t.TempDir())
	defer logging.SetDataDirOverride("")
	st, err := sqlite.New("dj-test")
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx, store: st, platform: nullHost{}}
	defer func() {
		cancel()
		a.dj.Lock()
		done := a.dj.done
		a.dj.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("worker leaked")
			}
		}
		st.Close()
	}()
	var planned atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		var input map[string]json.RawMessage
		_ = json.Unmarshal([]byte(request.Messages[1].Content), &input)
		var output any
		if _, ok := input["pool_id"]; ok {
			var selection intelligence.SelectionInput
			_ = json.Unmarshal([]byte(request.Messages[1].Content), &selection)
			output = intelligence.SelectionPlan{Scope: selection.Context.Scope, PoolID: selection.PoolID, Ranked: []intelligence.CandidateDecision{{ID: selection.Candidates[0].ID, Score: .9, Reason: "Подходит текущей сессии"}}, Avoid: []string{}, Directions: []intelligence.Direction{}}
		} else {
			planned.Store(true)
			var planning intelligence.PlanningInput
			_ = json.Unmarshal([]byte(request.Messages[1].Content), &planning)
			output = intelligence.SearchPlan{Scope: planning.Scope, Strategy: intelligence.Strategy{Exploration: .3, SeedAdherence: .9, Diversity: .5}, Steps: []intelligence.SearchStep{{Channel: intelligence.Channel{Provider: "cryon", Capability: "catalog_search"}, Query: fmt.Sprintf("rock direction %d", len(planning.Outcomes)), Limit: 2}}}
		}
		raw, _ := json.Marshal(output)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": string(raw)}}}})
	}))
	defer server.Close()
	a.reco = recommendations.New(st, lastfm.New(""), nil, func(context.Context, string) ([]domain.Track, error) {
		if !planned.Load() {
			t.Error("source called before DJ strategy")
		}
		return []domain.Track{{ID: "new", Service: domain.ServiceSoundCloud, Title: "New", Artists: []string{"Unknown artist"}, PlayableKind: domain.PlayableStream}}, context.DeadlineExceeded
	})
	a.reco.SetTrackSimilarity(func(context.Context, domain.Track) ([]domain.Track, error) {
		return []domain.Track{{ID: "new", Service: domain.ServiceSoundCloud, Title: "New", Artists: []string{"Unknown artist"}, DurationMs: 180000}}, context.DeadlineExceeded
	})
	cfg := DJConfig{Enabled: true, Provider: "compatible", Model: "test", APIKey: "test", BaseURL: server.URL, Revision: 1, DailySegments: 10}
	raw, _ := json.Marshal(cfg)
	if err = st.SettingSet(ctx, djConfigKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	session := intelligence.SessionProfile{ID: "session", Mode: intelligence.RadioTrack, Seed: &intelligence.TrackSummary{ID: "soundcloud:seed"}}
	if err = st.CreateDJSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	req := djRadioRequest{Collection: true, SessionID: session.ID, Mode: intelligence.RadioTrack, Track: domain.Track{ID: "seed", Service: domain.ServiceSoundCloud, Title: "Seed", Artists: []string{"Seed Artist"}}, Limit: 2}
	start := time.Now()
	a.prepareDJ(cfg, session, a.reco.IntelligenceTaste(ctx), req, nil)
	if time.Since(start) > time.Second {
		t.Fatal("submission blocked")
	}
	a.dj.Lock()
	done := a.dj.done
	a.dj.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("segment not prepared")
	}
	a.dj.Lock()
	prepared := a.dj.prepared
	a.dj.Unlock()
	if prepared != 1 {
		t.Fatal("planner/selector pipeline failed")
	}
	diagnostic := a.IntelligenceStatus().Diagnostic
	if diagnostic.LocalAdmitted != 1 || diagnostic.AISelected != 0 || diagnostic.LLMCalls != 1 {
		t.Fatal("model plans; Go ranks real candidates independently", diagnostic)
	}
	if diagnostic.Stage != "ready" || diagnostic.Found != 2 || diagnostic.Selected != 1 || len(diagnostic.Searches) != 4 || diagnostic.Searches[0].State != "timeout" {
		t.Fatal("partial source results or diagnostics lost", diagnostic)
	}
	collection := a.loadDJCollection(ctx)
	if collection.JobID == "" || collection.ResultID == "" || collection.Job.JobID != collection.JobID || collection.Job.ResultID != collection.ResultID || len(diagnostic.Outcomes) != 2 {
		t.Fatal("job/result mismatch", collection, diagnostic)
	}
	// An independent radio job must never replace the manual collection.
	radioSession := intelligence.SessionProfile{ID: "isolated-radio", Mode: intelligence.RadioTrack, Seed: session.Seed}
	if err := st.CreateDJSession(ctx, radioSession); err != nil {
		t.Fatal(err)
	}
	a.prepareDJ(cfg, radioSession, a.reco.IntelligenceTaste(ctx), djRadioRequest{SessionID: radioSession.ID, Mode: intelligence.RadioTrack, Track: req.Track, Limit: 2}, nil)
	a.dj.Lock()
	radioDone := a.dj.done
	a.dj.Unlock()
	select {
	case <-radioDone:
	case <-time.After(10 * time.Second):
		t.Fatal("radio worker leaked")
	}
	if current := a.loadDJCollection(ctx); current.ResultID != collection.ResultID || current.Job.JobID != collection.JobID {
		t.Fatal("radio overwrote collection", current)
	}
	if raw, ok, _ := st.SettingGet(ctx, "intelligence.private.radioResult."+radioSession.ID); !ok || raw == "" {
		t.Fatal("local ranking must not turn soft repeat penalty into empty pool", raw)
	}
	// A reaction after preparation must not discard otherwise usable AI work.
	_, err = st.RecordDJFeedback(ctx, intelligence.FeedbackEvent{ID: "reaction", SessionID: session.ID, TrackID: "soundcloud:other", Kind: intelligence.FeedbackCompleted, At: time.Now(), PlayedMS: 10000, DurationMS: 10000})
	if err != nil {
		t.Fatal(err)
	}
	view := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(view, httptest.NewRequest(http.MethodGet, "/v1/intelligence/collection", nil))
	if view.Code != 200 || !strings.Contains(view.Body.String(), "djPlanId") {
		t.Fatal("AI collection not visible", view.Body.String())
	}
	if restarted := (&App{ctx: ctx, store: st}).loadDJCollection(ctx); len(restarted.Tracks) != 1 || restarted.UpdatedAt == "" {
		t.Fatal("AI collection lost after restart", restarted)
	}
	req.PreparedOnly = true
	out, err := a.djRadio(ctx, req)
	if err != nil || len(out.Tracks) != 1 || out.Tracks[0].DJPlanID == "" || !strings.Contains(out.Tracks[0].RecommendationReason, "Cryon DJ") {
		t.Fatal(out, err)
	}
}
