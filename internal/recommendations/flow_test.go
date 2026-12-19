package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"context"
	"testing"
)

func TestFlowModesAndCrossSourceSessionExclusions(t *testing.T) {
	favorite := collectionTrack("favorite", "Favorite", "rock")
	knownArtist := collectionTrack("new favorite song", "Favorite", "rock")
	neighbor := collectionTrack("neighbor song", "Neighbor", "rock")
	other := collectionTrack("ambient", "Explorer", "ambient")
	e := &Engine{favFn: func(context.Context) ([]domain.Track, error) { return []domain.Track{favorite}, nil }}
	source := CandidateSource{Name: "fixture", Fetch: func(context.Context, int, *RequestBudget) (CandidatePage, error) {
		return CandidatePage{Candidates: []Candidate{{Track: knownArtist}, {Track: neighbor, Graph: .8, AnchorArtists: []string{"Favorite"}}, {Track: other, Graph: .4, AnchorArtists: []string{"Favorite"}}}}, nil
	}}
	for _, mode := range []string{"safe", "boundaries", "experiment"} {
		t.Run(mode, func(t *testing.T) {
			flow := intelligence.Flow{Mode: mode, AntiRepeat: "normal"}
			tracks, err := e.GenerateFlow(context.Background(), flow, 10, source)
			if err != nil || len(tracks) == 0 {
				t.Fatal(tracks, err)
			}
			index := &identity.RecordingIndex{}
			for _, track := range tracks {
				if index.Contains(track) {
					t.Fatal("duplicate recording")
				}
				index.Add(track)
				if mode == "experiment" && track.Artists[0] == "Favorite" {
					t.Fatal("experiment repeated familiar artist")
				}
			}
			flow.Issued = tracks
			for i := range flow.Issued {
				flow.Issued[i].Service = domain.ServiceYouTube
				flow.Issued[i].ID = "alternative-" + flow.Issued[i].ID
			}
			flow.ExcludedArtists = []string{"Explorer", "Favorite", "Neighbor"}
			second, err := e.GenerateFlow(context.Background(), flow, 10, source)
			if err != nil || len(second) != 0 {
				t.Fatal("session exclusion not applied", second, err)
			}
		})
	}
}

func TestFlowColdStartEmptyAndCancellation(t *testing.T) {
	e := &Engine{}
	tracks, err := e.GenerateFlow(context.Background(), intelligence.Flow{Mode: "safe"}, 24)
	if err != nil || len(tracks) != 0 {
		t.Fatal("invented candidates", tracks, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = e.GenerateFlow(ctx, intelligence.Flow{Mode: "safe"}, 24); err == nil {
		t.Fatal("cancelled work continued")
	}
}
