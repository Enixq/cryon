package recommendations

import (
	"testing"

	"Cryon2/internal/domain"
)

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
