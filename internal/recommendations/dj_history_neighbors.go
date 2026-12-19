package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"context"
	"sync"
	"time"
)

func (e *Engine) historyNeighbors(ctx context.Context, limit int) []domain.Track {
	if e.histFn == nil || e.trackSimilar == nil {
		return nil
	}
	// Use the same observed, negative-filtered preferences as ordinary mixes.
	// Starts alone and rejected recordings cannot become a discovery anchor.
	profile := e.CollectionProfile(ctx, time.Now())
	seeds := profile.SeedTracks(64)
	history, err := e.histFn(ctx, 2000)
	if err != nil {
		return nil
	}
	heard := &identity.RecordingIndex{}
	for _, row := range history {
		heard.Add(row.Track)
	}
	first := &identity.RecordingIndex{}
	if len(seeds) > 6 {
		for _, t := range seeds[:6] {
			first.Add(t)
		}
	}
	anchors := []domain.Track{}
	for _, t := range seeds {
		if heard.Contains(t) && !first.Contains(t) {
			anchors = append(anchors, t)
		}
		if len(anchors) >= 6 {
			break
		}
	}
	result := make([][]domain.Track, len(anchors))
	var wg sync.WaitGroup
	for i, anchor := range anchors {
		wg.Add(1)
		go func(i int, anchor domain.Track) {
			defer wg.Done()
			child, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			result[i], _ = e.trackSimilar(child, anchor)
			for rank, t := range result[i] {
				recordOrigin(ctx, t, anchor, rank)
			}
		}(i, anchor)
	}
	wg.Wait()
	out := []domain.Track{}
	for _, row := range result {
		out = append(out, row...)
	}
	return e.PrepareDJPool(ctx, out, nil, limit)
}
