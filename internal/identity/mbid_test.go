package identity

import (
	"testing"

	"Cryon2/internal/domain"
)

func TestRecordingMBIDIsStrongIdentityEvidenceButVersionsStaySeparate(t *testing.T) {
	base := domain.Track{RecordingMBID: "recording-1", Title: "Song", Artists: []string{"Artist"}}
	copy := domain.Track{RecordingMBID: "recording-1", Title: "Song (Official Audio)", Artists: []string{"Uploader"}}
	if score, reason := MatchRecording(base, copy); score <= 0 || reason != "recording_mbid" {
		t.Fatalf("score=%v reason=%s", score, reason)
	}
	remix := copy
	remix.Title = "Song (Remix)"
	if Equivalent(base, remix) {
		t.Fatal("remix must remain a separate recording")
	}
	other := copy
	other.RecordingMBID = "recording-2"
	if Equivalent(base, other) {
		t.Fatal("different recording MBIDs must not merge")
	}
}
