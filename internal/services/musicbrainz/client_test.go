package musicbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"Cryon2/internal/domain"
)

func TestEnrichTrackUsesRecordingIdentityAndUserAgent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "Cryon-test" {
			t.Fatalf("user-agent = %q", r.Header.Get("User-Agent"))
		}
		if r.URL.Path != "/ws/2/recording/recording-1" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"recording-1","title":"Song","length":181000,"isrcs":["US-ABC-12-34567"],"artist-credit":[{"artist":{"id":"artist-1","name":"Artist"}}],"releases":[{"id":"release-1","title":"Album","date":"2024-01-02","release-group":{"id":"group-1"}}],"genres":[{"name":"rock"}],"tags":[{"name":"indie"}]}`))
	}))
	defer server.Close()
	client := New(server.URL, "Cryon-test")
	client.SetRateLimit(0)
	track, found, err := client.EnrichTrack(context.Background(), domain.Track{RecordingMBID: "recording-1", Title: "Old", Artists: []string{"Artist"}})
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if track.Title != "Song" || track.ISRC == "" || track.ReleaseGroupMBID != "group-1" || track.Genre != "rock" {
		t.Fatalf("track = %+v", track)
	}
}

func TestSearchRecordingHasNoResultWithoutRecordingIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"recordings":[]}`)) }))
	defer server.Close()
	client := New(server.URL, "test")
	client.SetRateLimit(0)
	_, found, err := client.SearchRecording(context.Background(), "Artist", "Song")
	if err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}
