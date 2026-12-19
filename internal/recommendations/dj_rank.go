package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
)

// RankingWeights are local heuristic weights, not probabilities or audio features.
// They can be configured in intelligence.ranking.weights; invalid values fall back.
type RankingWeights struct {
	Taste    float64 `json:"taste"`
	Artist   float64 `json:"artist"`
	Session  float64 `json:"session"`
	Graph    float64 `json:"graph"`
	Novelty  float64 `json:"novelty"`
	Metadata float64 `json:"metadata"`
	Repeat   float64 `json:"repeat"`
	MMR      float64 `json:"mmr"`
}

func DefaultRankingWeights() RankingWeights {
	return RankingWeights{.24, .18, .12, .30, .08, .08, .25, .18}
}
func (w RankingWeights) Valid() bool {
	for _, v := range []float64{w.Taste, w.Artist, w.Session, w.Graph, w.Novelty, w.Metadata, w.Repeat, w.MMR} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return false
		}
	}
	return w.Taste+w.Artist+w.Session+w.Graph+w.Metadata > 0
}

func (e *Engine) rankingWeights(ctx context.Context) RankingWeights {
	defaults := DefaultRankingWeights()
	if e.store == nil {
		return defaults
	}
	raw, _, _ := e.store.SettingGet(ctx, "intelligence.ranking.weights")
	w := defaults
	if json.Unmarshal([]byte(raw), &w) != nil {
		return defaults
	}
	for _, v := range []float64{w.Taste, w.Artist, w.Session, w.Graph, w.Novelty, w.Metadata, w.Repeat, w.MMR} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return defaults
		}
	}
	if w.Taste+w.Artist+w.Session+w.Graph+w.Metadata == 0 {
		return defaults
	}
	return w
}

// RankDJCandidates is the single musical admission point. A candidate found by
// text search needs independent evidence; matching its title never adds relevance.
// MMR uses maximum similarity to the selected set, not cumulative order penalties.
func (e *Engine) RankDJCandidates(ctx context.Context, in intelligence.SelectionInput, pool []domain.Track, limit int) (intelligence.SelectionPlan, []domain.Track) {
	out := intelligence.SelectionPlan{Scope: in.Context.Scope, PoolID: in.PoolID, Ranked: []intelligence.CandidateDecision{}, Avoid: []string{}, Directions: []intelligence.Direction{}}
	out.Excluded = map[string]int{}
	w := e.rankingWeights(ctx)
	reactions := e.rankingReactions(ctx)
	behavior := e.behaviorWeights(ctx)
	profile := e.CollectionProfile(ctx, time.Now())
	type item struct {
		index  int
		score  float64
		reason string
	}
	items := []item{}
	for i, c := range in.Candidates {
		if i >= len(pool) {
			break
		}
		ev := c.Evidence
		if profile.recordingBlocked(pool[i]) {
			out.Excluded["explicit_dislike"]++
			continue
		}
		blocked := false
		for _, artist := range c.Track.Artists {
			for _, name := range in.Context.Taste.BlockedArtists {
				if identity.Normalize(artist) == identity.Normalize(name) {
					blocked = true
				}
			}
		}
		if blocked {
			out.Excluded["explicit_artist_exclusion"]++
			continue
		}
		ev.SessionAffinity = sessionAffinityFrom(reactions, behavior, c, in.Context.Session.ID)
		if ev.MetadataQuality < .65 || ev.IdentityConfidence < .5 || ev.Feedback <= -1 {
			if ev.Feedback <= -1 {
				out.Excluded["explicit_dislike"]++
			} else {
				out.Excluded["insufficient_metadata_or_identity"]++
			}
			continue
		}
		graph := ev.GraphAffinity
		if len(c.Origins) > 0 {
			graph = tasteGraphAffinity(in.Context.Taste, c.Origins)
		}
		ev.GraphAffinity = graph
		in.Candidates[i].Evidence = ev
		tagRelevance := ev.TasteSimilarity
		if ev.TagEvidenceKnown && ev.TagOverlap < 2 {
			tagRelevance = 0
		}
		relevance := math.Max(tagRelevance, math.Max(ev.ArtistAffinity, graph))
		seed := ev.SeedSimilarity
		if in.Context.Session.Mode == intelligence.RadioTrack {
			if ev.SeedKnown && seed < .08 {
				continue
			}
			linked := false
			for _, ch := range c.Channels {
				if ch.Capability == "similar_tracks" {
					linked = true
				}
			}
			// Genre overlap alone is weaker than a recording-level graph edge.
			if !linked && (!ev.SeedKnown || seed < .25) {
				continue
			}
			if linked {
				seed = math.Max(seed, .8)
			}
			relevance = seed
		}
		if relevance < .15 {
			if profile.Snapshot != nil && in.Context.Session.Mode != intelligence.RadioTrack {
				match, _ := profile.Snapshot.match(pool[i])
				relevance = math.Max(relevance, match)
			}
		}
		if relevance < .15 {
			out.Excluded["no_personal_evidence"]++
			continue
		}
		novelty := .25
		if c.UnfamiliarArtist {
			novelty = 1
		}
		score := w.Taste*ev.TasteSimilarity + w.Artist*ev.ArtistAffinity + w.Session*ev.SessionAffinity + w.Graph*graph + w.Metadata*ev.MetadataQuality + w.Novelty*in.Strategy.Exploration*novelty
		score += .08 * math.Max(-1, math.Min(1, ev.Feedback))
		negative := 0.0
		for _, a := range c.Track.Artists {
			for _, n := range in.Context.Taste.NegativeArtists {
				if identity.Normalize(a) == n.Name {
					negative = math.Max(negative, n.Weight)
				}
			}
		}
		negativeTags := tagVector{}
		for _, n := range in.Context.Taste.NegativeTags {
			negativeTags[n.Name] = n.Weight
		}
		score -= .22*negative + .18*negativeTagAffinity(negativeTags, djTagVector(c.Track.Tags))
		if profile.Snapshot != nil {
			var interestID string
			score, interestID = v2Score(profile, Candidate{Track: pool[i], Graph: graph, Links: c.Origins}, CollectionDaily, time.Now())
			if in.Intent != nil {
				for _, interest := range in.Intent.Interests {
					if interest.ID == interestID {
						score += .10 * interest.Weight
					}
				}
				if c.UnfamiliarArtist {
					score += .05 * in.Intent.Novelty
				}
			}
		}
		if in.Context.Session.Mode == intelligence.RadioTrack {
			adherence := math.Max(.7, in.Strategy.SeedAdherence)
			score = adherence*seed + (1-adherence)*score
		}
		if ev.RecentlyPlayed {
			score -= w.Repeat
		}
		if ev.RecentlySuggested {
			score -= w.Repeat * .7
		}
		if score < .12 {
			out.Excluded["insufficient_score_after_penalties"]++
			continue
		}
		reason := fmt.Sprintf("Cryon: вкус %.2f · артист %.2f · связи %.2f · сессия %.2f", ev.TasteSimilarity, ev.ArtistAffinity, graph, ev.SessionAffinity)
		items = append(items, item{i, score, reason})
	}
	selected := []int{}
	counts := map[string]int{}
	for len(items) > 0 && len(selected) < limit {
		best := -1
		bestScore := -math.MaxFloat64
		for j, it := range items {
			artist := artistKey(pool[it.index])
			if counts[artist] >= 2 {
				continue
			}
			redundancy := 0.0
			for _, index := range selected {
				sim := cosine(djTagVector([]string{pool[it.index].Genre}), djTagVector([]string{pool[index].Genre}))
				if artist != "" && artist == artistKey(pool[index]) {
					sim = 1
				}
				if profile.Snapshot != nil {
					sim = trackTasteSimilarity(pool[it.index], pool[index])
				}
				redundancy = math.Max(redundancy, sim)
			}
			value := it.score - w.MMR*in.Strategy.Diversity*redundancy
			if profile.Snapshot != nil && in.Intent != nil && len(selected) > 0 {
				similarity := trackTasteSimilarity(pool[it.index], pool[selected[len(selected)-1]])
				if in.Intent.Transition == "contrast" && len(selected)%4 == 3 {
					similarity = -similarity
				}
				value += .15 * in.Intent.Closeness * similarity
			}
			if value > bestScore {
				bestScore = value
				best = j
			}
		}
		if best < 0 {
			out.Excluded["artist_diversity"] += len(items)
			break
		}
		it := items[best]
		items = append(items[:best], items[best+1:]...)
		selected = append(selected, it.index)
		counts[artistKey(pool[it.index])]++
		out.Ranked = append(out.Ranked, intelligence.CandidateDecision{ID: in.Candidates[it.index].ID, Score: math.Max(0, math.Min(1, it.score)), Reason: it.reason})
	}
	tracks := []domain.Track{}
	for i, index := range selected {
		t := pool[index]
		t.RecommendationReason = "Cryon DJ · " + out.Ranked[i].Reason
		tracks = append(tracks, t)
	}
	return out, e.PrepareDJPool(ctx, tracks, nil, limit)
}

func artistAffinity(artists []string, taste intelligence.TasteProfile) float64 {
	score := 0.0
	for _, a := range artists {
		for _, p := range taste.Preferences {
			if identity.Normalize(a) == identity.Normalize(p.Name) {
				score = math.Max(score, p.Weight*(.5+.5*p.Confidence))
			}
		}
	}
	return score
}

type rankingReaction struct {
	Event intelligence.FeedbackEvent `json:"event"`
	Track intelligence.TrackSummary  `json:"track"`
}

func (e *Engine) rankingReactions(ctx context.Context) []rankingReaction {
	raw, _, _ := e.storeSetting(ctx, "intelligence.private.reactions")
	var rows []rankingReaction
	_ = json.Unmarshal([]byte(raw), &rows)
	return rows
}
func (e *Engine) feedbackFor(ctx context.Context, t domain.Track) float64 {
	return feedbackFrom(e.loadFeedback(ctx), e.rankingReactions(ctx), e.behaviorWeights(ctx), t)
}
func feedbackFrom(fb feedback, rows []rankingReaction, w intelligence.BehaviorWeights, t domain.Track) float64 {
	if recordingFeedbackScore(fb, t) < 0 {
		return -1
	}
	if recordingFeedbackScore(fb, t) > 0 {
		return 1
	}
	score := 0.0
	lastUnlike := time.Time{}
	for _, r := range rows {
		if r.Event.Kind == intelligence.FeedbackUnlike && trackKey(domain.Track{Title: r.Track.Title, Artists: r.Track.Artists}) == trackKey(t) && r.Event.At.After(lastUnlike) {
			lastUnlike = r.Event.At
		}
	}
	for _, r := range rows {
		if trackKey(domain.Track{Title: r.Track.Title, Artists: r.Track.Artists}) != trackKey(t) {
			continue
		}
		if r.Event.Kind == intelligence.FeedbackLike && lastUnlike.After(r.Event.At) {
			continue
		}
		age := math.Max(0, time.Since(r.Event.At).Hours())
		score += w.Signal(r.Event) / 3 * math.Exp2(-age/(w.HalfLifeDays*24))
	}
	// Persistent exclusions belong to the explicit library feedback above;
	// historical reactions must not silently recreate an exclusion after undo.
	return math.Max(-.9, math.Min(1, score))
}
func (e *Engine) storeSetting(ctx context.Context, key string) (string, bool, error) {
	if e.store == nil {
		return "", false, nil
	}
	return e.store.SettingGet(ctx, strings.TrimSpace(key))
}

func (e *Engine) sessionTasteAffinity(ctx context.Context, c intelligence.Candidate, session string) float64 {
	return sessionAffinityFrom(e.rankingReactions(ctx), e.behaviorWeights(ctx), c, session)
}
func sessionAffinityFrom(rows []rankingReaction, w intelligence.BehaviorWeights, c intelligence.Candidate, session string) float64 {
	total, matched := 0.0, 0.0
	for _, r := range rows {
		if r.Event.At.IsZero() || r.Event.At.After(time.Now()) || time.Since(r.Event.At) > 2*time.Hour || (r.Event.SessionID != "" && r.Event.SessionID != session) {
			continue
		}
		weight := math.Max(0, w.Signal(r.Event))
		total += weight
		similarity := cosine(djTagVector(c.Track.Tags), djTagVector(r.Track.Tags))
		for _, a := range c.Track.Artists {
			for _, b := range r.Track.Artists {
				if identity.Normalize(a) == identity.Normalize(b) {
					similarity = 1
				}
			}
		}
		matched += weight * similarity
	}
	if total == 0 {
		return 0
	}
	return matched / total
}
