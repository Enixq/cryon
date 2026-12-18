// Package universe builds bounded, source attributed neighbourhoods. It does
// not infer band membership, genre or biography from recommendation scores.
package universe

import (
	"Cryon2/internal/domain"
	"crypto/sha256"
	"fmt"
	"strings"
)

func Normalize(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }
func ID(kind, provider, external string) string {
	sum := sha256.Sum256([]byte(provider + "\x00" + external))
	return fmt.Sprintf("%s:%x", kind, sum[:12])
}

// Build only emits a credit when the requested artist is explicitly present
// in the recording's artist array. Search relevance alone is not evidence.
func Build(name string, info domain.ArtistInfo, related []domain.ArtistRelation, at int64) domain.UniverseGraph {
	root := domain.UniverseNode{ID: ID("artist", "query", Normalize(name)), Name: name, Kind: "artist", Identity: "unresolved-query", ArtworkURL: info.ArtworkURL, Tracks: info.TopTracks}
	g := domain.UniverseGraph{RootID: root.ID, Nodes: []domain.UniverseNode{root}, Edges: []domain.UniverseEdge{}, FetchedAtMs: at}
	seen := map[string]bool{root.ID: true}
	add := func(n domain.UniverseNode, edge domain.UniverseEdge) {
		if len(g.Nodes) >= 48 || seen[n.ID] {
			return
		}
		seen[n.ID] = true
		edge.ID = ID("edge", edge.Kind, root.ID+":"+n.ID)
		edge.From, edge.To, edge.FetchedAtMs = root.ID, n.ID, at
		g.Nodes = append(g.Nodes, n)
		g.Edges = append(g.Edges, edge)
	}
	for _, r := range related {
		if strings.TrimSpace(r.Name) == "" || Normalize(r.Name) == Normalize(name) {
			continue
		}
		identity, key := "provider-id", r.ExternalID
		if key == "" {
			identity, key = "unresolved-credit", name+":"+r.Name
		}
		add(domain.UniverseNode{ID: ID("artist", r.Provider, key), Name: r.Name, Kind: "artist", Provider: r.Provider, ExternalID: r.ExternalID, ExternalURL: r.ExternalURL, Identity: identity, ArtworkURL: r.ArtworkURL}, domain.UniverseEdge{Kind: "similar", Provider: r.Provider, ExternalID: r.ExternalID, ExternalURL: r.ExternalURL, Evidence: "Источник включил исполнителя в список похожих. Это музыкальная похожесть, а не биографическая связь.", Match: r.Match, MatchKind: r.MatchKind})
	}
	for _, t := range info.TopTracks {
		present := false
		for _, artist := range t.Artists {
			if Normalize(artist) == Normalize(name) {
				present = true
			}
		}
		if !present || t.ID == "" || t.Service == "" {
			continue
		}
		for _, artist := range t.Artists {
			artist = strings.TrimSpace(artist)
			if artist == "" || Normalize(artist) == Normalize(name) {
				continue
			}
			add(domain.UniverseNode{ID: ID("credit", string(t.Service), t.ID+":"+Normalize(artist)), Name: artist, Kind: "artist", Provider: string(t.Service), Identity: "unresolved-credit", Tracks: []domain.Track{t}}, domain.UniverseEdge{Kind: "credit", Provider: string(t.Service), ExternalID: t.ID, ExternalURL: t.ExternalURL, Evidence: "Совместно указаны в поле исполнителей записи «" + t.Title + "». ID самого исполнителя каталог не предоставил."})
		}
	}
	releases := append(append([]domain.Album{}, info.Albums...), info.Singles...)
	for i, r := range releases {
		if i >= 16 {
			break
		}
		provider, key := string(r.Service), r.ID
		if provider == "" {
			provider = string(info.Service)
		}
		if provider == "" {
			continue
		}
		identity := "provider-id"
		if key == "" {
			key, identity = Normalize(name)+":"+Normalize(r.Title), "unresolved-release"
		}
		add(domain.UniverseNode{ID: ID("album", provider, key), Name: r.Title, Kind: "album", Provider: provider, ExternalID: r.ID, ExternalURL: r.ExternalURL, Identity: identity, ArtworkURL: r.ArtworkURL, Release: &r}, domain.UniverseEdge{Kind: "release", Provider: provider, ExternalID: r.ID, ExternalURL: r.ExternalURL, Evidence: "Релиз получен из каталога исполнителя. Совпадение исполнителя по имени требует уточнения, если существуют одноимённые проекты."})
	}
	return g
}
