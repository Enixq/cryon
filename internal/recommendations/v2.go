package recommendations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"math"
	"sort"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/store"
)

const EngineModeSetting = "reco.engine"
const V2ModelVersion = "v2-content-1"
const adapterDimensions = 64

type tasteObservation struct {
	Track   domain.Track
	Weight  float64
	Recent  float64
	Session float64
}

type TasteInterest struct {
	ID           string         `json:"id"`
	Anchor       domain.Track   `json:"anchor"`
	Mass         float64        `json:"mass"`
	Support      int            `json:"support"`
	Recent       float64        `json:"recent"`
	Session      float64        `json:"session"`
	Tracks       []domain.Track `json:"-"`
	centroid     tagVector
	centroidNorm float64
	anchorVector tagVector
	anchorNorm   float64
	artists      map[string]bool
}

type TasteSnapshot struct {
	Version   string            `json:"version"`
	Interests []TasteInterest   `json:"interests"`
	Negative  tagVector         `json:"negative,omitempty"`
	Adapter   preferenceAdapter `json:"-"`
}

type preferenceAdapter struct {
	Version string                     `json:"version"`
	Digest  string                     `json:"digest"`
	Weights [adapterDimensions]float64 `json:"weights"`
}

func (e *Engine) v2Enabled(ctx context.Context) bool {
	value, _, err := e.storeSetting(ctx, EngineModeSetting)
	return err == nil && value == "v2"
}

func listeningUtility(row store.HistoryRow) float64 {
	if row.EventID == "" {
		return .12
	}
	if row.State == "interrupted" || row.EndReason == "playback_error" || row.EndReason == "recovered" {
		return 0
	}
	if row.Track.DurationMs <= 0 {
		return 0
	}
	ratio := unit(float64(row.HeardMs) / float64(row.Track.DurationMs))
	if row.State == "skipped" && row.EndReason == "user_skip" && ratio < .25 {
		return -.2
	}
	if !row.Qualified || ratio < .25 {
		return 0
	}
	weight := ratio * .65
	if row.Origin == "manual" || row.Origin == "playlist" {
		weight *= 1.3
	}
	return weight
}

func tasteVector(track domain.Track) tagVector {
	vector := tagVector{}
	for _, name := range track.Artists {
		if key := identity.Normalize(name); key != "" {
			vector["artist:"+key] = .55
		}
	}
	for key, weight := range djTagVector(append(append([]string{}, track.Tags...), track.Genre)) {
		vector["tag:"+key] = weight
	}
	return vector
}

func trackTasteSimilarity(left, right domain.Track) float64 {
	return cosine(tasteVector(left), tasteVector(right))
}

func observationKey(track domain.Track) string {
	return trackKey(track) + "|" + track.ISRC + "|" + string(identity.DescribeVersion(track).Kind)
}

func buildTasteSnapshot(observations []tasteObservation) *TasteSnapshot {
	snapshot := &TasteSnapshot{Version: V2ModelVersion, Negative: tagVector{}}
	unique := map[string]tasteObservation{}
	negative := map[string]tasteObservation{}
	for _, observation := range observations {
		if observation.Weight == 0 || len(tasteVector(observation.Track)) == 0 {
			continue
		}
		key := observationKey(observation.Track)
		bucket := unique
		if observation.Weight < 0 {
			bucket = negative
		}
		previous := bucket[key]
		if math.Abs(observation.Weight) > math.Abs(previous.Weight) {
			previous.Track = observation.Track
			previous.Weight = observation.Weight
		}
		previous.Recent = math.Max(previous.Recent, observation.Recent)
		previous.Session = math.Max(previous.Session, observation.Session)
		bucket[key] = previous
	}
	ordered := make([]tasteObservation, 0, len(unique))
	for _, observation := range unique {
		ordered = append(ordered, observation)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Weight != ordered[j].Weight {
			return ordered[i].Weight > ordered[j].Weight
		}
		return observationKey(ordered[i].Track) < observationKey(ordered[j].Track)
	})
	if len(ordered) == 0 {
		return snapshot
	}
	// Bounded deterministic weighted clustering. New heads require independent
	// evidence; retain strong minority directions before filling any one head.
	artistCounts := map[string]int{}
	for _, observation := range ordered {
		artist := identity.Normalize(firstTrackArtist(observation.Track))
		artistCounts[artist]++
		if artistCounts[artist] > 12 {
			continue
		}
		vector := tasteVector(observation.Track)
		best, similarity := -1, -1.0
		for index := range snapshot.Interests {
			if value := cosine(vector, snapshot.Interests[index].centroid); value > similarity {
				best, similarity = index, value
			}
		}
		if best < 0 || (similarity < .30 && len(snapshot.Interests) < 6 && (observation.Weight >= .25 || len(ordered) <= 2)) {
			best = len(snapshot.Interests)
			key := sha256.Sum256([]byte(observationKey(observation.Track)))
			snapshot.Interests = append(snapshot.Interests, TasteInterest{ID: hex.EncodeToString(key[:6]), Anchor: observation.Track, centroid: tagVector{}})
		}
		interest := &snapshot.Interests[best]
		interest.Mass += observation.Weight
		interest.Support++
		interest.Recent += observation.Recent
		interest.Session += observation.Session
		for key, value := range vector {
			interest.centroid[key] += value * observation.Weight
		}
		if len(interest.Tracks) < 24 {
			interest.Tracks = append(interest.Tracks, observation.Track)
		}
	}
	for index := range snapshot.Interests {
		interest := &snapshot.Interests[index]
		interest.centroidNorm = norm(interest.centroid)
		interest.anchorVector = tasteVector(interest.Anchor)
		interest.anchorNorm = norm(interest.anchorVector)
		interest.artists = map[string]bool{}
		for _, track := range interest.Tracks {
			for _, artist := range track.Artists {
				interest.artists[identity.Normalize(artist)] = true
			}
		}
	}
	negativeSupport := map[string]int{}
	for _, observation := range negative {
		for key, value := range tasteVector(observation.Track) {
			negativeSupport[key]++
			snapshot.Negative[key] += value * math.Abs(observation.Weight)
		}
	}
	for key := range snapshot.Negative {
		if negativeSupport[key] < 3 {
			delete(snapshot.Negative, key)
		}
	}
	return snapshot
}

func (snapshot TasteSnapshot) match(track domain.Track) (float64, string) {
	vector := tasteVector(track)
	vectorNorm := norm(vector)
	best, head := 0.0, ""
	for _, interest := range snapshot.Interests {
		similarity := math.Max(cachedCosine(vector, interest.centroid, vectorNorm, interest.centroidNorm), cachedCosine(vector, interest.anchorVector, vectorNorm, interest.anchorNorm))
		contextWeight := 1.0 + .15*unit(interest.Recent) + .20*unit(interest.Session)
		value := unit(similarity * contextWeight)
		if value > best {
			best, head = value, interest.ID
		}
	}
	return best, head
}

func cachedCosine(vector, other tagVector, vectorNorm, otherNorm float64) float64 {
	if vectorNorm == 0 || otherNorm == 0 {
		return 0
	}
	dot := 0.0
	for key, value := range vector {
		dot += value * other[key]
	}
	return dot / (vectorNorm * otherNorm)
}

func (snapshot TasteSnapshot) candidateMatch(candidate Candidate) (float64, string, float64) {
	match, head := snapshot.match(candidate.Track)
	graph := 0.0
	for _, interest := range snapshot.Interests {
		links := candidate.Links
		if len(links) == 0 && len(candidate.AnchorArtists) > 0 {
			links = []intelligence.CandidateOrigin{{AnchorArtists: candidate.AnchorArtists, Strength: candidate.Graph}}
		}
		for _, link := range links {
			for _, artist := range link.AnchorArtists {
				if !interest.artists[identity.Normalize(artist)] {
					continue
				}
				value := unit(link.Strength)
				graph = math.Max(graph, value)
				if value > match {
					match, head = value, interest.ID
				}
			}
		}
	}
	return match, head, graph
}

func (snapshot TasteSnapshot) balancedSeeds(limit int) []domain.Track {
	result := []domain.Track{}
	seen := map[string]bool{}
	for position := 0; len(result) < limit; position++ {
		progress := false
		for _, interest := range snapshot.Interests {
			if position >= len(interest.Tracks) {
				continue
			}
			progress = true
			track := interest.Tracks[position]
			key := observationKey(track)
			if !seen[key] {
				seen[key] = true
				result = append(result, track)
			}
			if len(result) == limit {
				break
			}
		}
		if !progress {
			break
		}
	}
	return result
}

func adapterVector(track domain.Track) [adapterDimensions]float64 {
	var result [adapterDimensions]float64
	features := tasteVector(track)
	keys := make([]string, 0, len(features))
	for key := range features {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := features[key]
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(key))
		index := hash.Sum64()
		if index&128 != 0 {
			value = -value
		}
		result[index%adapterDimensions] += value
	}
	var norm float64
	for _, value := range result {
		norm += value * value
	}
	if norm > 0 {
		norm = math.Sqrt(norm)
		for index := range result {
			result[index] /= norm
		}
	}
	return result
}

func (adapter preferenceAdapter) correction(track domain.Track) float64 {
	vector := adapterVector(track)
	var score float64
	for index, value := range vector {
		score += adapter.Weights[index] * value
	}
	return math.Max(-.15, math.Min(.15, score))
}

func buildPreferenceAdapter(observations []tasteObservation) preferenceAdapter {
	adapter := preferenceAdapter{Version: V2ModelVersion}
	sort.Slice(observations, func(i, j int) bool {
		return observationKey(observations[i].Track) < observationKey(observations[j].Track)
	})
	data, _ := json.Marshal(observations)
	digest := sha256.Sum256(data)
	adapter.Digest = hex.EncodeToString(digest[:])
	seen := map[string]bool{}
	for _, observation := range observations {
		key := observationKey(observation.Track)
		if seen[key] || observation.Weight == 0 {
			continue
		}
		seen[key] = true
		vector := adapterVector(observation.Track)
		target := 0.0
		if observation.Weight > 0 {
			target = 1
		}
		prediction := 1 / (1 + math.Exp(-adapter.correction(observation.Track)))
		for index, value := range vector {
			adapter.Weights[index] = math.Max(-.5, math.Min(.5, .995*adapter.Weights[index]+.06*unit(math.Abs(observation.Weight))*(target-prediction)*value))
		}
	}
	return adapter
}

func (e *Engine) preferenceAdapter(ctx context.Context, feedback []tasteObservation) preferenceAdapter {
	adapter := buildPreferenceAdapter(feedback)
	if e.store == nil {
		return adapter
	}
	const key = "reco.v2.adapter"
	if raw, ok, _ := e.store.SettingGet(ctx, key); ok {
		var saved preferenceAdapter
		if json.Unmarshal([]byte(raw), &saved) == nil && saved == adapter {
			return saved
		}
	}
	if data, err := json.Marshal(adapter); err == nil {
		_ = e.store.SettingSet(ctx, key, string(data))
	}
	return adapter
}

func v2Score(profile Profile, candidate Candidate, kind CollectionKind, now time.Time) (float64, string) {
	match, head, graph := profile.Snapshot.candidateMatch(candidate)
	graph = math.Max(graph, profile.graphAffinity(candidate))
	if graph > match {
		match = graph
	}
	negative := cosine(tasteVector(candidate.Track), profile.Snapshot.Negative)
	for _, artist := range candidate.Track.Artists {
		negative = math.Max(negative, profile.NegativeArtists[identity.Normalize(artist)])
	}
	// Content match is the principal ranking objective. Context, graph evidence,
	// explicit adaptation and recency influence the score within bounded ranges.
	score := .70*match + .15*graph + .10*cosine(tagVector(profile.SessionTags), djTagVector(append(append([]string{}, candidate.Track.Tags...), candidate.Track.Genre)))
	if !knownTrackArtist(profile, candidate.Track) && kind != CollectionDaily {
		score += .05 * match
	}
	score += profile.Snapshot.Adapter.correction(candidate.Track) - .15*negative
	if at := profile.recordingPlayedAt(candidate.Track); at > 0 {
		score -= .12 * math.Exp2(-math.Max(0, now.Sub(time.UnixMilli(at)).Hours())/72)
	}
	if at := profile.exposed[trackKey(candidate.Track)]; at > 0 {
		score -= .06 * math.Exp2(-math.Max(0, now.Sub(time.UnixMilli(at)).Hours())/168)
	}
	if profile.Confidence <= .1 {
		score += .1 * unit(math.Log1p(float64(max(0, candidate.Track.PlayCount)))/15)
	}
	return score, head
}

func sequenceCandidates(candidates []Candidate, seed domain.Track, contrast bool) {
	if len(candidates) < 2 {
		return
	}
	previous := seed
	for index := range candidates {
		best, bestValue := index, -math.MaxFloat64
		for next := index; next < len(candidates); next++ {
			similarity := trackTasteSimilarity(previous, candidates[next].Track)
			if contrast && index%4 == 3 {
				similarity = -similarity
			}
			value := candidates[next].Score + .15*similarity
			if value > bestValue {
				best, bestValue = next, value
			}
		}
		candidates[index], candidates[best] = candidates[best], candidates[index]
		previous = candidates[index].Track
	}
}

func rankedLocalCandidates(profile Profile, tracks []domain.Track) []domain.Track {
	type rankedTrack struct {
		track domain.Track
		score float64
		head  string
		key   string
	}
	rows := make([]rankedTrack, 0, len(tracks))
	for _, track := range tracks {
		score, head := profile.Snapshot.match(track)
		rows = append(rows, rankedTrack{track, score, head, string(track.Service) + ":" + track.ID})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score == rows[j].score {
			return rows[i].key < rows[j].key
		}
		return rows[i].score > rows[j].score
	})
	groups := map[string][]domain.Track{}
	order := []string{}
	for _, row := range rows {
		if _, ok := groups[row.head]; !ok {
			order = append(order, row.head)
		}
		groups[row.head] = append(groups[row.head], row.track)
	}
	result := make([]domain.Track, 0, len(rows))
	for position := 0; len(result) < len(rows); position++ {
		for _, head := range order {
			if position < len(groups[head]) {
				result = append(result, groups[head][position])
			}
		}
	}
	return result
}
