package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"time"
)

type ReleaseEvidence struct {
	Service domain.ServiceID `json:"service"`
	TrackID string           `json:"trackId"`
	Date    string           `json:"date"`
}

// Only safely grouped recordings can share evidence. The earliest confirmed
// date is conservative when catalogues disagree about reissues.
func recordingReleaseMetadata(t domain.Track, versions []domain.PlaybackCandidate) (domain.Track, []ReleaseEvidence) {
	evidence := []ReleaseEvidence{}
	earliest := ""
	for _, v := range versions {
		if t.ISRC == "" {
			t.ISRC = v.Track.ISRC
		}
		if t.Album == "" {
			t.Album = v.Track.Album
		}
		if t.DurationMs == 0 {
			t.DurationMs = v.Track.DurationMs
		}
		if t.ArtworkURL == "" {
			t.ArtworkURL = v.Track.ArtworkURL
		}
		if t.Genre == "" {
			t.Genre = v.Track.Genre
		}
		t.Tags = appendUnique(t.Tags, v.Track.Tags...)
		t.DiscoverySources = appendUnique(t.DiscoverySources, v.Track.DiscoverySources...)
		a, b := identity.DescribeVersion(t), identity.DescribeVersion(v.Track)
		if a.Kind == domain.VersionUnknown && b.Kind == domain.VersionOriginal {
			a.Kind = b.Kind
			a.Source = b.Source
			a.Evidence = b.Evidence
			a.Confidence = b.Confidence
		}
		if a.ContentRating == domain.ContentUnknown && b.ContentRating != domain.ContentUnknown {
			a.ContentRating = b.ContentRating
			a.Source = b.Source
			a.Evidence = b.Evidence
			a.Confidence = b.Confidence
		}
		t.VersionInfo = a
		date := v.Track.ReleaseDate
		if _, err := time.Parse("2006-01-02", date); err != nil {
			continue
		}
		evidence = append(evidence, ReleaseEvidence{v.Track.Service, v.Track.ID, date})
		if earliest == "" || date < earliest {
			earliest = date
		}
	}
	if t.ReleaseDate == "" {
		t.ReleaseDate = earliest
	}
	return t, evidence
}
