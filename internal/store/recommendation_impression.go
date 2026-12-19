package store

import "context"

type RecommendationImpression struct {
	RequestID, RecordingID, SourceID, Scenario, EngineVersion string
	Position                                                  int
	ServedAtMs                                                int64
}

type RecommendationImpressionStore interface {
	RecordRecommendationImpressions(context.Context, []RecommendationImpression) error
}

// RecommendationInteraction is one auditable state transition for a
// recommendation. EventID makes retries idempotent while request, session and
// playback IDs keep generation, UI exposure and listening outcomes joinable.
type RecommendationInteraction struct {
	EventID, RequestID, RecordingID, SourceID, Scenario, EngineVersion string
	Origin, Status, SessionID, PlaybackID, Reason                      string
	Position                                                           int
	AtMs                                                               int64
}

type RecommendationInteractionStore interface {
	RecordRecommendationInteractions(context.Context, []RecommendationInteraction) error
}

type RecommendationInteractionQueryStore interface {
	ListRecommendationInteractions(context.Context, string, int) ([]RecommendationInteraction, error)
}
