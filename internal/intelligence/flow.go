package intelligence

import (
	"Cryon2/internal/domain"
	"context"
)

// Flow is the local continuation context of an existing DJ session. It is
// available without configuring a model and shares the same feedback journal.
type Flow struct {
	Mode            string         `json:"mode"`
	Kind            string         `json:"kind"`
	Label           string         `json:"label"`
	Seed            domain.Track   `json:"seed"`
	Seeds           []domain.Track `json:"seeds,omitempty"`
	Genre           string         `json:"genre,omitempty"`
	AntiRepeat      string         `json:"antiRepeat"`
	Issued          []domain.Track `json:"issued"`
	Excluded        []domain.Track `json:"excluded"`
	ExcludedArtists []string       `json:"excludedArtists"`
	Batch           []domain.Track `json:"batch"`
	StartedAtMs     int64          `json:"startedAtMs"`
	UpdatedAtMs     int64          `json:"updatedAtMs"`
}
type FlowRepository interface {
	UpdateDJFlow(context.Context, string, *Flow) error
}
