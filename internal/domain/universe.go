package domain

// Universe identities stay source scoped. A credit without an external artist
// ID is scoped to its evidence; equal display names never merge providers or
// unrelated recordings. Query identities are explicitly unresolved.
type UniverseNode struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Provider    string  `json:"provider,omitempty"`
	ExternalID  string  `json:"externalId,omitempty"`
	ExternalURL string  `json:"externalUrl,omitempty"`
	Identity    string  `json:"identity"`
	ArtworkURL  string  `json:"artworkUrl,omitempty"`
	Tracks      []Track `json:"tracks,omitempty"`
	Release     *Album  `json:"release,omitempty"`
}

type UniverseEdge struct {
	ID          string `json:"id"`
	From        string `json:"from"`
	To          string `json:"to"`
	Kind        string `json:"kind"`
	Provider    string `json:"provider"`
	ExternalID  string `json:"externalId,omitempty"`
	ExternalURL string `json:"externalUrl,omitempty"`
	Evidence    string `json:"evidence"`
	FetchedAtMs int64  `json:"fetchedAtMs"`
	// Match describes provider similarity, not identity certainty or biography.
	Match     float64 `json:"match,omitempty"`
	MatchKind string  `json:"matchKind,omitempty"`
}

type UniverseGraph struct {
	RootID      string         `json:"rootId"`
	Nodes       []UniverseNode `json:"nodes"`
	Edges       []UniverseEdge `json:"edges"`
	FetchedAtMs int64          `json:"fetchedAtMs"`
	Cached      bool           `json:"cached"`
	Stale       bool           `json:"stale"`
	Warnings    []string       `json:"warnings,omitempty"`
}

type ArtistRelation struct {
	Name        string
	Provider    string
	ExternalID  string
	ExternalURL string
	ArtworkURL  string
	Match       float64
	MatchKind   string
}
