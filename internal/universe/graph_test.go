package universe

import (
	"Cryon2/internal/domain"
	"fmt"
	"testing"
)

func TestGraphIdentityProvenanceAndCredits(t *testing.T) {
	info := domain.ArtistInfo{TopTracks: []domain.Track{
		{ID: "t1", Service: "local", Title: "Duet", Artists: []string{"Band", "Guest"}},
		{ID: "t2", Service: "youtube", Title: "Tribute", Artists: []string{"Band tribute", "Unrelated"}},
	}}
	related := []domain.ArtistRelation{{Name: "Same name", Provider: "deezer", ExternalID: "1"}, {Name: "Same name", Provider: "lastfm", ExternalID: "2"}, {Name: "Duplicate spelling", Provider: "deezer", ExternalID: "1"}, {Name: "Band", Provider: "deezer", ExternalID: "3"}}
	g := Build("Band", info, related, 12345)
	if len(g.Nodes) != 4 || len(g.Edges) != 3 {
		t.Fatalf("identity or credit filtering failed: %+v", g)
	}
	for _, edge := range g.Edges {
		if edge.From != g.RootID || edge.FetchedAtMs != 12345 || edge.Provider == "" || edge.Evidence == "" {
			t.Fatalf("missing provenance: %+v", edge)
		}
	}
	if g.Nodes[0].Identity != "unresolved-query" || g.Nodes[3].Identity != "unresolved-credit" {
		t.Fatal("name-only matches must remain unresolved")
	}
	if g.Nodes[1].ID == g.Nodes[2].ID {
		t.Fatal("different providers merged by name")
	}
}

func TestGraphIsBoundedAndDeterministic(t *testing.T) {
	related := make([]domain.ArtistRelation, 100)
	for i := range related {
		related[i] = domain.ArtistRelation{Name: fmt.Sprint(i), Provider: "deezer", ExternalID: fmt.Sprint(i)}
	}
	g := Build("Root", domain.ArtistInfo{}, related, 10)
	if len(g.Nodes) != 48 || len(g.Edges) != 47 {
		t.Fatalf("unbounded graph: %d", len(g.Nodes))
	}
	if g.RootID != Build("  ROOT ", domain.ArtistInfo{}, nil, 20).RootID {
		t.Fatal("query identity unstable")
	}
}
