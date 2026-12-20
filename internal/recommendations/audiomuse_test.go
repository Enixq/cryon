package recommendations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Cryon2/internal/domain"
	"Cryon2/internal/services/audiomuse"
	"Cryon2/internal/services/lastfm"
)

func TestAudioMuseTracksResolveThroughCryonSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/similar_tracks" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{"item_id":"am-1","title":"Neighbor","author":"Band","distance":0.2}]`))
	}))
	defer server.Close()

	e := New(nil, nil, nil, func(_ context.Context, query string) ([]domain.Track, error) {
		if !strings.Contains(query, "Band Neighbor") {
			t.Fatalf("query = %s", query)
		}
		return []domain.Track{
			{Service: domain.ServiceLocal, ID: "local-1", Title: "Neighbor", Artists: []string{"Band"}, PlayableKind: domain.PlayableStream},
			{Service: domain.ServiceSoundCloud, ID: "sc-1", Title: "Neighbor", Artists: []string{"Band"}, PlayableKind: domain.PlayableStream},
		}, nil
	})
	e.SetAudioMuse(audiomuse.New(server.URL, "", "", ""))

	tracks, err := e.audioMuseTracks(context.Background(), domain.Track{Service: domain.ServiceLocal, ID: "seed", Title: "Seed", Artists: []string{"Artist"}}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].ID != "sc-1" || len(tracks[0].DiscoverySources) != 1 || tracks[0].DiscoverySources[0] != "audiomuse" {
		t.Fatalf("tracks = %+v", tracks)
	}
}

func TestRelatedTracksUsesAudioMuseForStreamingRadio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/similar_tracks" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{"item_id":"am-2","title":"Radio Neighbor","author":"Band"}]`))
	}))
	defer server.Close()

	e := New(nil, lastfm.New(""), nil, func(_ context.Context, query string) ([]domain.Track, error) {
		if !strings.Contains(query, "Band Radio Neighbor") {
			t.Fatalf("query = %s", query)
		}
		return []domain.Track{{
			Service:      domain.ServiceYandex,
			ID:           "ya-radio-1",
			Title:        "Radio Neighbor",
			Artists:      []string{"Band"},
			PlayableKind: domain.PlayableStream,
		}}, nil
	})
	e.SetAudioMuse(audiomuse.New(server.URL, "", "", ""))

	tracks, err := e.RelatedTracks(context.Background(), domain.Track{
		Service: domain.ServiceYandex,
		ID:      "seed",
		Title:   "Seed",
		Artists: []string{"Artist"},
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].ID != "ya-radio-1" || len(tracks[0].DiscoverySources) != 1 || tracks[0].DiscoverySources[0] != "audiomuse" {
		t.Fatalf("tracks = %+v", tracks)
	}
}
