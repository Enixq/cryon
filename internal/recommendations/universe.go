package recommendations

import (
	"Cryon2/internal/domain"
	"context"
	"fmt"
	"strconv"
)

// ArtistRelations reuses the existing graph providers without changing the
// active Intelligence flow or recording browsing as a listening preference.
// Unlike the historical scoring cache, these rows retain provider identities.
func (e *Engine) ArtistRelations(ctx context.Context, artist string) ([]domain.ArtistRelation, error) {
	if e == nil {
		return nil, nil
	}
	var lastErr error
	if e.lastfm != nil && e.lastfm.Available() {
		rows, err := e.lastfm.SimilarArtists(ctx, artist, 12)
		lastErr = err
		if err == nil && len(rows) > 0 {
			out := make([]domain.ArtistRelation, 0, len(rows))
			for _, row := range rows {
				id := row.MBID
				if id == "" {
					id = row.URL
				}
				out = append(out, domain.ArtistRelation{Name: row.Name, Provider: "lastfm", ExternalID: id, ExternalURL: row.URL, Match: row.Match, MatchKind: "provider-score"})
			}
			return out, nil
		}
	}
	if e.deezer != nil && e.deezer.Available() && ctx.Err() == nil {
		rows, err := e.deezer.SimilarArtists(ctx, artist, 12)
		if err != nil {
			lastErr = err
		} else {
			out := make([]domain.ArtistRelation, 0, len(rows))
			for _, row := range rows {
				out = append(out, domain.ArtistRelation{Name: row.Name, Provider: "deezer", ExternalID: strconv.FormatInt(row.ID, 10), ExternalURL: row.URL, ArtworkURL: row.Picture, Match: row.Match, MatchKind: "provider-rank"})
			}
			return out, nil
		}
	}
	if lastErr != nil {
		return nil, fmt.Errorf("граф похожести недоступен: %w", lastErr)
	}
	return nil, nil
}
