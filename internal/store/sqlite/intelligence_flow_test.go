package sqlite

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/intelligence"
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestFlowPersistenceAndFeedbackUseExistingSession(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "flow.db")
	s := OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	track := domain.Track{ID: "one", Service: domain.ServiceLocal, Title: "One", Artists: []string{"Artist"}}
	f := &intelligence.Flow{Mode: "safe", Issued: []domain.Track{track}, ExcludedArtists: []string{"Blocked"}}
	if err := s.CreateDJSession(ctx, intelligence.SessionProfile{ID: "flow", Mode: intelligence.RadioInfinite, Flow: f}); err != nil {
		t.Fatal(err)
	}
	e := intelligence.FeedbackEvent{ID: "like", SessionID: "flow", TrackID: "local:one", Kind: intelligence.FeedbackLike, At: time.Now().UTC()}
	if _, err := s.RecordDJFeedbackWithBehavior(ctx, e, func(raw string, summary intelligence.TrackSummary) (string, error) {
		if summary.Title != "One" {
			t.Fatal(summary)
		}
		return "[]", nil
	}); err != nil {
		t.Fatal(err)
	}
	f.Mode = "experiment"
	if err := s.UpdateDJFlow(ctx, "flow", f); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, found, err := s.DJSession(ctx, "flow")
	if err != nil || !found || p.Flow.Mode != "experiment" || len(p.Flow.Issued) != 1 || len(p.Flow.ExcludedArtists) != 1 || p.Revision < 2 {
		t.Fatal(p, found, err)
	}
	events, err := s.DJFeedback(ctx, "flow", 10)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
}
