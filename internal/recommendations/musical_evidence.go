package recommendations

import (
	"math"
	"sort"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
)

// Seed selection ranks observed preferences, never a random catalogue offset.
// A single playback start is deliberately below the minimum anchor evidence.
func (p *Profile) prepareSeeds() {
	rows := append([]domain.Track{}, p.library...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := p.seedWeights[trackKey(rows[i])], p.seedWeights[trackKey(rows[j])]
		if a == b {
			return trackKey(rows[i]) < trackKey(rows[j])
		}
		return a > b
	})
	seen := &identity.RecordingIndex{}
	for _, t := range rows {
		if p.seedWeights[trackKey(t)] < .3 || p.recordingBlocked(t) || trackArtistBlocked(t, p.blockedArtists) || seen.Contains(t) {
			continue
		}
		p.seedTracks = append(p.seedTracks, t)
		seen.Add(t)
	}
	// Library retrieval also starts with the strongest observed choices.
	p.library = rows
}
func (p Profile) SeedTracks(limit int) []domain.Track {
	out := []domain.Track{}
	counts := map[string]int{}
	used := map[int]bool{}
	// First cover different artists, then allow another recording per artist.
	for round := 0; len(out) < limit && round < 3; round++ {
		for i, t := range p.seedTracks {
			k := identity.Normalize(firstTrackArtist(t))
			if counts[k] != round || used[i] {
				continue
			}
			out = append(out, t)
			counts[k]++
			used[i] = true
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Graph affinity is cosine between the complete weighted artist preference
// vector and observed links to distinct anchors, retaining edge amplitude.
// Repeated source copies or multiple seeds of one artist cannot inflate it.
func graphAffinity(weights map[string]float64, links []intelligence.CandidateOrigin) float64 {
	connected := tagVector{}
	peak := 0.0
	for _, link := range links {
		strength := unit(link.Strength)
		if strength == 0 && len(link.AnchorArtists) > 0 {
			strength = 1
		} // older recorded origins
		for _, artist := range link.AnchorArtists {
			k := identity.Normalize(artist)
			connected[k] = math.Max(connected[k], strength)
			peak = math.Max(peak, strength)
		}
	}
	return cosine(tagVector(weights), connected) * peak
}
func tasteGraphAffinity(t intelligence.TasteProfile, links []intelligence.CandidateOrigin) float64 {
	weights := map[string]float64{}
	for _, p := range t.Preferences {
		weights[identity.Normalize(p.Name)] = p.Weight
	}
	for _, n := range t.NegativeArtists {
		k := identity.Normalize(n.Name)
		weights[k] = math.Max(0, weights[k]-n.Weight)
	}
	return graphAffinity(weights, links)
}
func (p Profile) graphAffinity(c Candidate) float64 {
	weights := map[string]float64{}
	for name, weight := range p.Artists {
		weights[name] = math.Max(0, weight-p.NegativeArtists[name])
	}
	if len(c.Links) > 0 {
		return graphAffinity(weights, c.Links)
	}
	if len(c.AnchorArtists) > 0 {
		return graphAffinity(weights, []intelligence.CandidateOrigin{{AnchorID: "legacy", AnchorArtists: c.AnchorArtists, Strength: unit(c.Graph)}})
	}
	return unit(c.Graph)
}
func retrievalStrength(rank int) float64 { return 1 / math.Log2(float64(max(0, rank)+2)) }

func sharedTags(a, b tagVector) int {
	n := 0
	for name, weight := range b {
		if weight > 0 && a[name] > 0 {
			n++
		}
	}
	return n
}

func (p Profile) tagAffinity(t domain.Track) float64 {
	v := djTagVector(append([]string{t.Genre}, t.Tags...))
	// A lone generic genre is insufficient evidence for an unfamiliar artist.
	if sharedTags(tagVector(p.Tags), v) < 2 {
		return 0
	}
	return cosine(tagVector(p.Tags), v)
}
