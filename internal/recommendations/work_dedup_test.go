package recommendations

import (
	"context"
	"testing"

	"Cryon2/internal/domain"
)

func TestFinalizeDJKeepsOneVisibleEntryPerWork(t *testing.T) {
	rows := []domain.Track{
		{ID: "w2d", Service: domain.ServiceVK, Title: "Ay (W2D Remix)", Artists: []string{"10AGE", "Ramil'"}, DurationMs: 128000, PlayableKind: domain.PlayableStream},
		{ID: "sanimany", Service: domain.ServiceVK, Title: "Ay (REMIX SANIMANY)", Artists: []string{"10AGE", "Ramil'"}, DurationMs: 194000, PlayableKind: domain.PlayableStream},
		{ID: "other", Service: domain.ServiceVK, Title: "Другой трек", Artists: []string{"10AGE", "Ramil'"}, DurationMs: 180000, PlayableKind: domain.PlayableStream},
	}

	got := (&Engine{}).FinalizeDJ(context.Background(), rows, nil, 10)
	if len(got) != 2 {
		t.Fatalf("видимых треков = %d, want 2: %+v", len(got), got)
	}
	if got[0].ID == "w2d" && got[1].ID == "sanimany" || got[0].ID == "sanimany" && got[1].ID == "w2d" {
		t.Fatal("два ремикса одного произведения остались в выдаче")
	}
}

func TestCollectionWorkVersionPreferenceCollapsesRemixLabels(t *testing.T) {
	rows := []Candidate{
		{Track: domain.Track{Title: "Ay (W2D Remix)", Artists: []string{"10AGE", "Ramil'"}}},
		{Track: domain.Track{Title: "Ay (REMIX SANIMANY)", Artists: []string{"10AGE", "Ramil'"}}},
	}
	if got := preferWorkVersions(rows, nil); len(got) != 1 {
		t.Fatalf("кандидатов одного произведения = %d, want 1", len(got))
	}
}
