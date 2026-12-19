package store

import (
	"Cryon2/internal/domain"
	"context"
)

// ListeningEvent is a cumulative observation of one actual playback session.
// Retrying or reordering the same observation must never add listening time.
type ListeningEvent struct {
	ProfileID     string       `json:"profileId,omitempty"`
	SessionID     string       `json:"sessionId,omitempty"`
	Origin        string       `json:"origin,omitempty"`
	RequestID     string       `json:"requestId,omitempty"`
	EndReason     string       `json:"endReason,omitempty"`
	Sequence      int64        `json:"sequence,omitempty"`
	Origin        string       `json:"origin,omitempty"`
	RequestID     string       `json:"requestId,omitempty"`
	EndReason     string       `json:"endReason,omitempty"`
	ID            string       `json:"id"`
	Track         domain.Track `json:"track"`
	StartedAtMs   int64        `json:"startedAtMs"`
	HeardMs       int64        `json:"heardMs"`
	DurationMs    int64        `json:"durationMs"`
	State         string       `json:"state"`
	OffsetMinutes int          `json:"offsetMinutes"`
}
type HistoryFilter struct {
	FromMs   int64  `json:"fromMs"`
	ToMs     int64  `json:"toMs"`
	Search   string `json:"search"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Source   string `json:"source"`
	Limit    int    `json:"limit"`
	BeforeID int64  `json:"beforeId"`
}
type ListeningRow struct {
	RowID      int64        `json:"rowId"`
	ID         string       `json:"id"`
	Track      domain.Track `json:"track"`
	PlayedAtMs int64        `json:"playedAtMs"`
	HeardMs    int64        `json:"heardMs"`
	Qualified  bool         `json:"qualified"`
	State      string       `json:"state"`
}
type StatRank struct {
	Name    string       `json:"name"`
	Artist  string       `json:"artist"`
	Track   domain.Track `json:"track"`
	Plays   int          `json:"plays"`
	HeardMs int64        `json:"heardMs"`
	Skips   int          `json:"skips"`
}
type StatPoint struct {
	Label   string `json:"label"`
	HeardMs int64  `json:"heardMs"`
	Plays   int    `json:"plays"`
}
type ListeningStats struct {
	HeardMs        int64       `json:"heardMs"`
	Plays          int         `json:"plays"`
	Tracks         int         `json:"tracks"`
	Artists        int         `json:"artists"`
	Albums         int         `json:"albums"`
	Discoveries    int         `json:"discoveries"`
	NewArtists     int         `json:"newArtists"`
	Repeated       int         `json:"repeated"`
	Skips          int         `json:"skips"`
	Legacy         int         `json:"legacy"`
	TracksTop      []StatRank  `json:"tracksTop"`
	ArtistsTop     []StatRank  `json:"artistsTop"`
	AlbumsTop      []StatRank  `json:"albumsTop"`
	GenresTop      []StatRank  `json:"genresTop"`
	DiscoveriesTop []StatRank  `json:"discoveriesTop"`
	NewArtistsTop  []StatRank  `json:"newArtistsTop"`
	Days           []StatPoint `json:"days"`
	Hours          []StatPoint `json:"hours"`
}
type SmartRule struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}
type SmartCollection struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Match string      `json:"match"`
	Rules []SmartRule `json:"rules"`
}
type SmartResult struct {
	Count  int            `json:"count"`
	Tracks []domain.Track `json:"tracks"`
}

// Optional capability keeps existing adapters and test stores compatible.
type ListeningStore interface {
	RecordListening(context.Context, ListeningEvent) error
	ListeningHistory(context.Context, HistoryFilter) ([]ListeningRow, error)
	ListeningStats(context.Context, HistoryFilter, int) (ListeningStats, error)
	SmartCollections(context.Context) ([]SmartCollection, error)
	SaveSmartCollection(context.Context, SmartCollection) (SmartCollection, error)
	DeleteSmartCollection(context.Context, string) error
	EvaluateSmartCollection(context.Context, SmartCollection) (SmartResult, error)
}
