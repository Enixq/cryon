package recommendations

import (
	"context"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
)

func TestAutomaticCooldownUsesPlaybackHistoryAndPreservesVersions(t *testing.T) {
	now := time.Now()
	original := domain.Track{Service: domain.ServiceYouTube, ID: "original", Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000}
	remix := domain.Track{Service: domain.ServiceYouTube, ID: "remix", Title: "Song (Remix)", Artists: []string{"Artist"}, DurationMs: 180000}
	queued := domain.Track{Service: domain.ServiceYouTube, ID: "queued", Title: "Queued", Artists: []string{"Artist"}, DurationMs: 180000}
	e := &Engine{histFn: func(context.Context, int) ([]store.HistoryRow, error) {
		return []store.HistoryRow{
			{Track: original, PlayedAtMs: now.Add(-time.Hour).UnixMilli(), State: "completed"},
			{Track: queued, PlayedAtMs: now.Add(-time.Hour).UnixMilli(), State: "queued"},
		}, nil
	}}

	profile := e.CollectionProfile(context.Background(), now)
	if !profile.automaticCooldown(original) {
		t.Fatal("recently played recording is outside automatic cooldown")
	}
	if profile.automaticCooldown(remix) {
		t.Fatal("different recording version was merged into cooldown")
	}
	if profile.automaticCooldown(queued) {
		t.Fatal("queued recommendation was treated as playback")
	}
}

func TestFinalizeDJDeduplicatesEquivalentSourcesButKeepsVersions(t *testing.T) {
	e := &Engine{}
	originalYouTube := domain.Track{Service: domain.ServiceYouTube, ID: "yt", Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
	originalYandex := domain.Track{Service: domain.ServiceYandex, ID: "ya", Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
	remix := domain.Track{Service: domain.ServiceYandex, ID: "remix", Title: "Song (Remix)", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}

	got := e.FinalizeDJ(context.Background(), []domain.Track{originalYouTube, originalYandex, remix}, nil, 10)
	if len(got) != 2 {
		t.Fatalf("got %d tracks, want original plus remix", len(got))
	}
}

func TestAutomaticReservationDeduplicatesAcrossSources(t *testing.T) {
	e := &Engine{}
	first := domain.Track{Service: domain.ServiceYouTube, ID: "yt-1", RecordingMBID: "recording-1", Title: "Song", Artists: []string{"Artist"}}
	second := domain.Track{Service: domain.ServiceYandex, ID: "ya-1", RecordingMBID: "recording-1", Title: "Song", Artists: []string{"Artist"}}
	if got := e.reserveAutomatic([]domain.Track{first, second}); len(got) != 1 {
		t.Fatalf("first reservation = %d", len(got))
	}
	if got := e.reserveAutomatic([]domain.Track{second}); len(got) != 0 {
		t.Fatalf("second reservation = %d", len(got))
	}
}
