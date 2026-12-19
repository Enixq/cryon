package recommendations

import (
	"math"
	"sort"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/store"
)

type EvaluationQuery struct {
	Relevant   []domain.Track
	Candidates []Candidate
	Ranked     []domain.Track
	Resolved   []domain.Track
	Listening  []store.HistoryRow
	Catalog    []domain.Track
	TrainCount map[string]int
	K          int
}

type EvaluationMetrics struct {
	Recall              float64            `json:"recall"`
	Precision           float64            `json:"precision"`
	NDCG                float64            `json:"ndcg"`
	MAP                 float64            `json:"map"`
	CandidateRecall     float64            `json:"candidateRecall"`
	PlayableRate        *float64           `json:"playableRate"`
	SkipRate            *float64           `json:"skipRate"`
	CompletionRate      *float64           `json:"completionRate"`
	Diversity           float64            `json:"diversity"`
	Sources             map[string]float64 `json:"sourceMarginalRecall"`
	CandidateCount      int                `json:"candidateCount"`
	UniqueCandidates    int                `json:"uniqueCandidates"`
	RankedCount         int                `json:"rankedCount"`
	ResolvedCount       int                `json:"resolvedCount"`
	Coverage            float64            `json:"catalogCoverage"`
	Novelty             float64            `json:"novelty"`
	ExactRecordingMatch float64            `json:"exactRecordingMatch"`
}

type EvaluationComparison struct {
	Baseline EvaluationMetrics `json:"baseline"`
	Current  EvaluationMetrics `json:"current"`
	Delta    EvaluationMetrics `json:"delta"`
}

func EvaluateQuery(query EvaluationQuery) EvaluationMetrics {
	metrics := EvaluationMetrics{Sources: map[string]float64{}}
	metrics.CandidateCount = len(query.Candidates)
	metrics.RankedCount = min(query.K, len(query.Ranked))
	metrics.ResolvedCount = len(query.Resolved)
	uniqueCandidates := &identity.RecordingIndex{}
	uniqueCandidateCount := 0
	for _, candidate := range query.Candidates {
		if !uniqueCandidates.Contains(candidate.Track) {
			uniqueCandidates.Add(candidate.Track)
			uniqueCandidateCount++
		}
	}
	metrics.UniqueCandidates = uniqueCandidateCount
	if query.K <= 0 || len(query.Relevant) == 0 {
		if len(query.Catalog) > 0 {
			metrics.Coverage = EvaluateCoverage(query.Catalog, query.Ranked)
		}
		if query.TrainCount != nil {
			metrics.Novelty = EvaluateNovelty(query.Ranked, query.TrainCount)
		}
		return metrics
	}
	relevant := &identity.RecordingIndex{}
	uniqueRelevant := []domain.Track{}
	for _, track := range query.Relevant {
		if relevant.Contains(track) {
			continue
		}
		relevant.Add(track)
		uniqueRelevant = append(uniqueRelevant, track)
	}
	matched := &identity.RecordingIndex{}
	exactMatches := 0
	for rank, track := range query.Ranked[:min(query.K, len(query.Ranked))] {
		if !relevant.Contains(track) || matched.Contains(track) {
			continue
		}
		matched.Add(track)
		metrics.Recall++
		for _, relevantTrack := range uniqueRelevant {
			if track.Service == relevantTrack.Service && track.ID == relevantTrack.ID {
				exactMatches++
				break
			}
		}
		metrics.NDCG += 1 / math.Log2(float64(rank+2))
		metrics.MAP += metrics.Recall / float64(rank+1)
	}
	metrics.Precision = metrics.Recall / float64(query.K)
	metrics.Recall /= float64(len(uniqueRelevant))
	ideal := 0.0
	for rank := 0; rank < min(query.K, len(uniqueRelevant)); rank++ {
		ideal += 1 / math.Log2(float64(rank+2))
	}
	metrics.NDCG /= ideal
	metrics.MAP /= float64(min(query.K, len(uniqueRelevant)))
	metrics.ExactRecordingMatch = float64(exactMatches) / float64(min(query.K, len(uniqueRelevant)))
	for _, track := range uniqueRelevant {
		channels := map[string]bool{}
		found := false
		for _, candidate := range query.Candidates {
			if score, _ := identity.MatchRecording(track, candidate.Track); score > 0 {
				found = true
				for _, channel := range candidate.Origins {
					channels[channel] = true
				}
			}
		}
		if found {
			metrics.CandidateRecall++
		}
		if len(channels) == 1 {
			for channel := range channels {
				metrics.Sources[channel]++
			}
		}
	}
	metrics.CandidateRecall /= float64(len(uniqueRelevant))
	for channel := range metrics.Sources {
		metrics.Sources[channel] /= float64(len(uniqueRelevant))
	}
	ranked := query.Ranked[:min(query.K, len(query.Ranked))]
	if query.Resolved != nil && len(ranked) > 0 {
		resolved := &identity.RecordingIndex{}
		for _, track := range query.Resolved {
			resolved.Add(track)
		}
		count := 0
		for _, track := range ranked {
			if resolved.Contains(track) {
				count++
			}
		}
		rate := float64(count) / float64(len(ranked))
		metrics.PlayableRate = &rate
	}
	observed, skipped, completed := 0, 0, 0
	events := map[string]bool{}
	for _, row := range query.Listening {
		if row.EventID == "" || events[row.EventID] {
			continue
		}
		if row.State == "completed" && row.EndReason == "completed" {
			completed++
		} else if row.State == "skipped" && row.EndReason == "user_skip" {
			skipped++
		} else {
			continue
		}
		events[row.EventID] = true
		observed++
	}
	if observed > 0 {
		skip, completion := float64(skipped)/float64(observed), float64(completed)/float64(observed)
		metrics.SkipRate, metrics.CompletionRate = &skip, &completion
	}
	count := 0
	for left := range ranked {
		for right := left + 1; right < len(ranked); right++ {
			metrics.Diversity += 1 - trackTasteSimilarity(ranked[left], ranked[right])
			count++
		}
	}
	if count > 0 {
		metrics.Diversity /= float64(count)
	}
	if len(query.Catalog) > 0 {
		metrics.Coverage = EvaluateCoverage(query.Catalog, ranked)
	}
	if query.TrainCount != nil {
		metrics.Novelty = EvaluateNovelty(ranked, query.TrainCount)
	}
	return metrics
}

func CompareEvaluations(baseline, current EvaluationMetrics) EvaluationComparison {
	return EvaluationComparison{
		Baseline: baseline,
		Current:  current,
		Delta: EvaluationMetrics{
			Recall:              current.Recall - baseline.Recall,
			Precision:           current.Precision - baseline.Precision,
			NDCG:                current.NDCG - baseline.NDCG,
			MAP:                 current.MAP - baseline.MAP,
			CandidateRecall:     current.CandidateRecall - baseline.CandidateRecall,
			Diversity:           current.Diversity - baseline.Diversity,
			Coverage:            current.Coverage - baseline.Coverage,
			Novelty:             current.Novelty - baseline.Novelty,
			ExactRecordingMatch: current.ExactRecordingMatch - baseline.ExactRecordingMatch,
		},
	}
}

func EvaluateCoverage(catalog, recommended []domain.Track) float64 {
	if len(catalog) == 0 {
		return 0
	}
	index := &identity.RecordingIndex{}
	for _, track := range recommended {
		index.Add(track)
	}
	count := 0
	for _, track := range catalog {
		if index.Contains(track) {
			count++
		}
	}
	return float64(count) / float64(len(catalog))
}

func EvaluateNovelty(ranked []domain.Track, trainCount map[string]int) float64 {
	if len(ranked) == 0 {
		return 0
	}
	total := 0
	for _, count := range trainCount {
		total += max(0, count)
	}
	denominator := float64(total + len(trainCount) + 1)
	novelty := 0.0
	for _, track := range ranked {
		novelty -= math.Log2(float64(max(0, trainCount[observationKey(track)])+1) / denominator)
	}
	return novelty / float64(len(ranked))
}

func evaluationBaseline(pool []Candidate, profile Profile, popularity bool, limit int) []domain.Track {
	rows := append([]Candidate{}, pool...)
	for index := range rows {
		if popularity {
			rows[index].Score = float64(rows[index].Track.PlayCount)
		} else {
			rows[index].Score = cosine(tagVector(profile.Tags), djTagVector(append(append([]string{}, rows[index].Track.Tags...), rows[index].Track.Genre)))
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score == rows[j].Score {
			return observationKey(rows[i].Track) < observationKey(rows[j].Track)
		}
		return rows[i].Score > rows[j].Score
	})
	out := []domain.Track{}
	seen := &identity.RecordingIndex{}
	for _, row := range rows {
		if len(out) >= limit {
			break
		}
		if profile.recordingBlocked(row.Track) || trackArtistBlocked(row.Track, profile.blockedArtists) || seen.Contains(row.Track) {
			continue
		}
		seen.Add(row.Track)
		out = append(out, row.Track)
	}
	return out
}
