package recommendations

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"Cryon2/internal/domain"
)

const catalogLimit = 4000

type CandidateTrace struct {
	RecordingID string   `json:"recordingId,omitempty"`
	SourceID    string   `json:"sourceId"`
	Channels    []string `json:"channels,omitempty"`
	InterestID  string   `json:"interestId,omitempty"`
	Stage       string   `json:"stage"`
	Reason      string   `json:"reason,omitempty"`
	Score       float64  `json:"score,omitempty"`
}

func (diagnostic *CollectionDiagnostic) trace(candidate Candidate, stage, reason string) {
	if !diagnostic.traceEnabled {
		return
	}
	if len(diagnostic.CandidateTrace) >= 4000 {
		diagnostic.TraceOmitted++
		return
	}
	diagnostic.CandidateTrace = append(diagnostic.CandidateTrace, CandidateTrace{
		RecordingID: candidate.CanonicalID, SourceID: string(candidate.Track.Service) + ":" + candidate.Track.ID,
		Channels: append([]string{}, candidate.Origins...), InterestID: candidate.InterestID, Stage: stage, Reason: reason, Score: candidate.Score,
	})
}

func (diagnostic *CollectionDiagnostic) reject(candidate Candidate, reason string) {
	diagnostic.Excluded[reason]++
	diagnostic.trace(candidate, "excluded", reason)
}

func catalogMetadata(track domain.Track) domain.Track {
	return domain.Track{ID: track.ID, Service: track.Service, Title: track.Title, Artists: track.Artists, Album: track.Album,
		Genre: track.Genre, Tags: track.Tags, ISRC: track.ISRC, DurationMs: track.DurationMs, ReleaseDate: track.ReleaseDate,
		PlayCount: track.PlayCount, VersionInfo: track.VersionInfo, PlayableKind: track.PlayableKind}
}

func (e *Engine) v2Catalog(ctx context.Context) []Candidate {
	if e.store == nil {
		return nil
	}
	raw, ok, err := e.store.RecoCacheGet(ctx, "reco.v2.catalog:"+e.discoveryRevision(ctx))
	if err != nil || !ok {
		return nil
	}
	var rows []Candidate
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return nil
	}
	return rows[:min(len(rows), catalogLimit)]
}

func (e *Engine) updateV2Catalog(ctx context.Context, candidates []Candidate) {
	if e.store == nil || len(candidates) == 0 || ctx.Err() != nil {
		return
	}
	items := make([]Candidate, 0, catalogLimit)
	seen := map[string]bool{}
	for _, candidate := range append(append([]Candidate{}, candidates...), e.v2Catalog(ctx)...) {
		track := candidate.Track
		if track.ID == "" || track.Service == "" || track.Title == "" || len(track.Artists) == 0 {
			continue
		}
		key := string(track.Service) + ":" + track.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, Candidate{Track: catalogMetadata(track), Origins: candidate.Origins, AnchorArtists: candidate.AnchorArtists, Links: candidate.Links, Graph: candidate.Graph, DiscoveryOnly: candidate.DiscoveryOnly})
		if len(items) == catalogLimit {
			break
		}
	}
	if raw, err := json.Marshal(items); err == nil {
		_ = e.store.RecoCacheSet(ctx, "reco.v2.catalog:"+e.discoveryRevision(ctx), string(raw), 7*24*time.Hour)
	}
}

func (e *Engine) v2CatalogSource(ctx context.Context, profile Profile, limit int) CandidateSource {
	rows := e.v2Catalog(ctx)
	for index := range rows {
		rows[index].Score, rows[index].InterestID = v2Score(profile, rows[index], CollectionPersonal, time.Now())
		rows[index].Track.FromCache = true
		rows[index].Origins = appendUnique(rows[index].Origins, "local_catalog")
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score == rows[j].Score {
			return observationKey(rows[i].Track) < observationKey(rows[j].Track)
		}
		return rows[i].Score > rows[j].Score
	})
	return CandidateSource{Name: "local_catalog", Provider: "library", Function: "exact_content", Fetch: func(ctx context.Context, page int, _ *RequestBudget) (CandidatePage, error) {
		if err := ctx.Err(); err != nil {
			return CandidatePage{}, err
		}
		start := page * max(1, limit*2)
		if start >= len(rows) {
			return CandidatePage{}, nil
		}
		end := min(len(rows), start+max(1, limit*2))
		return CandidatePage{Candidates: rows[start:end], More: end < len(rows)}, nil
	}}
}
