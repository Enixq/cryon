package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
)

func (p *Profile) remember(t domain.Track) {
	p.knownIndex.Add(t)
	for _, a := range t.Artists {
		if key := identity.Normalize(a); key != "" {
			p.known[key] = true
		}
	}
}

func (p Profile) recordingBlocked(t domain.Track) bool {
	if p.blockedIndex != nil {
		return p.blockedIndex.Contains(t)
	}
	return p.blockedTracks[trackKey(t)]
}
func (p Profile) recordingKnown(t domain.Track) bool {
	if p.knownIndex != nil {
		return p.knownIndex.Contains(t)
	}
	return p.knownRecordings[trackKey(t)] || p.played[trackKey(t)] > 0
}

func (p Profile) automaticCooldown(t domain.Track) bool {
	return p.cooldownIndex != nil && p.cooldownIndex.Contains(t)
}

func (fb *feedback) prepareRecordingLookup() {
	fb.recordingLookup = map[string][]recordingFeedback{}
	fb.recordingCovered = map[string]bool{}
	for _, r := range fb.Records {
		fb.recordingCovered[trackKey(r.Track)] = true
		for _, key := range identity.RecordingKeys(r.Track) {
			fb.recordingLookup[key] = append(fb.recordingLookup[key], r)
		}
	}
}
func recordingFeedbackScore(fb feedback, t domain.Track) int {
	if len(fb.Records) == 0 {
		return fb.Tracks[trackKey(t)]
	}
	if fb.recordingLookup == nil && len(fb.Records) > 0 {
		fb.prepareRecordingLookup()
	}
	for _, key := range identity.RecordingKeys(t) {
		for _, r := range fb.recordingLookup[key] {
			if identity.Equivalent(r.Track, t) {
				return r.Score
			}
		}
	}
	if fb.recordingCovered[trackKey(t)] {
		return 0
	}
	return fb.Tracks[trackKey(t)]
}
func (p Profile) explicitFeedback(t domain.Track) float64 {
	if p.ratings.Tracks != nil {
		return float64(recordingFeedbackScore(p.ratings, t))
	}
	return p.feedback[trackKey(t)]
}

// Cosine preserves direction but cancels magnitude. Negative directions must
// also lose strength with time, so retain their bounded normalized amplitude.
func negativeTagAffinity(weights, tags tagVector) float64 {
	peak := 0.0
	for _, v := range weights {
		peak = max(peak, v)
	}
	return cosine(weights, tags) * unit(peak)
}

type timedRecording struct {
	track domain.Track
	at    int64
}

func (p Profile) recordingPlayedAt(t domain.Track) int64 {
	if p.playedRecordings == nil {
		return p.played[trackKey(t)]
	}
	if len(p.playedRecordings) == 0 {
		return 0
	}
	latest := int64(0)
	for _, key := range identity.RecordingKeys(t) {
		for _, r := range p.playedRecordings[key] {
			if r.at > latest && identity.Equivalent(r.track, t) {
				latest = r.at
			}
		}
	}
	return latest
}
