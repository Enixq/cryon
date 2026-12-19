package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"Cryon2/internal/domain"
)

// Version 8 adds optional metadata only. Defaults preserve every old row and
// allow older import/sync INSERT statements to continue operating safely.
func migrateTrackMetadata(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{"favorites", "history", "playlist_tracks"} {
		rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			return err
		}
		found := false
		for rows.Next() {
			var cid, notnull, pk int
			var name, kind string
			var defaultValue sql.NullString
			if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
				rows.Close()
				return err
			}
			if name == "metadata_json" {
				found = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if !found {
			if _, err := tx.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN metadata_json TEXT NOT NULL DEFAULT '{}'"); err != nil {
				return fmt.Errorf("metadata migration %s: %w", table, err)
			}
		}
	}
	return nil
}

type trackMetadata struct {
	VersionInfo                  domain.VersionInfo          `json:"versionInfo,omitempty"`
	DiscoverySources             []string                    `json:"discoverySources,omitempty"`
	PlaybackReason               string                      `json:"playbackReason,omitempty"`
	Alternatives                 []domain.VersionAlternative `json:"alternatives,omitempty"`
	Genre                        string                      `json:"genre,omitempty"`
	Tags                         []string                    `json:"tags,omitempty"`
	ISRC                         string                      `json:"isrc,omitempty"`
	ReleaseDate                  string                      `json:"releaseDate,omitempty"`
	PlayCount                    int                         `json:"playCount,omitempty"`
	Quality                      string                      `json:"quality,omitempty"`
	SourceTitle                  string                      `json:"sourceTitle,omitempty"`
	DisplayTitle                 string                      `json:"displayTitle,omitempty"`
	TitleNormalizationSource     string                      `json:"titleNormalizationSource,omitempty"`
	TitleNormalizationConfidence float64                     `json:"titleNormalizationConfidence,omitempty"`
}

func metadataJSON(t domain.Track) string {
	data, _ := json.Marshal(trackMetadata{Genre: t.Genre, Tags: t.Tags, ISRC: t.ISRC, ReleaseDate: t.ReleaseDate, PlayCount: t.PlayCount, Quality: t.Quality, SourceTitle: t.SourceTitle, DisplayTitle: t.DisplayTitle, TitleNormalizationSource: t.TitleNormalizationSource, TitleNormalizationConfidence: t.TitleNormalizationConfidence, VersionInfo: t.VersionInfo, DiscoverySources: t.DiscoverySources, PlaybackReason: t.PlaybackReason, Alternatives: t.Alternatives})
	return string(data)
}
func applyTrackMetadata(t *domain.Track, raw string) {
	var m trackMetadata
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	t.Genre, t.Tags, t.ISRC, t.ReleaseDate, t.PlayCount, t.Quality = m.Genre, m.Tags, m.ISRC, m.ReleaseDate, m.PlayCount, m.Quality
	t.VersionInfo, t.DiscoverySources, t.PlaybackReason, t.Alternatives = m.VersionInfo, m.DiscoverySources, m.PlaybackReason, m.Alternatives
	t.SourceTitle, t.DisplayTitle, t.TitleNormalizationSource, t.TitleNormalizationConfidence = m.SourceTitle, m.DisplayTitle, m.TitleNormalizationSource, m.TitleNormalizationConfidence
}
