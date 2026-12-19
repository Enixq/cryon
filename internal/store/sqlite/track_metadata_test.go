package sqlite

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"Cryon2/internal/domain"
)

func TestMetadataMigrationPreservesVersionSevenRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "metadata.db")
	s := openTestStore(t, path)
	old := domain.Track{ID: "old", Service: domain.ServiceLocal, Title: "Old", Artists: []string{"Artist"}, PlayableKind: domain.PlayableStream}
	if err := s.FavoriteAdd(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := s.HistoryAdd(ctx, old); err != nil {
		t.Fatal(err)
	}
	list, err := s.PlaylistCreate(ctx, "Saved", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PlaylistAddTrack(ctx, list.ID, old); err != nil {
		t.Fatal(err)
	}
	if err := s.SettingSet(ctx, "intelligence.private.reactions", "[]"); err != nil {
		t.Fatal(err)
	}
	// Reconstruct the actual previous schema instead of changing only its marker.
	for _, table := range []string{"favorites", "history", "playlist_tracks"} {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE "+table+" DROP COLUMN metadata_json"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE schema_migrations SET version=7 WHERE name='core'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	favs, err := s.FavoriteList(ctx)
	if err != nil || len(favs) != 1 || !reflect.DeepEqual(favs[0], old) {
		t.Fatal(favs, err)
	}
	history, err := s.HistoryList(ctx, 10)
	if err != nil || len(history) != 1 || history[0].Track.ID != "old" {
		t.Fatal(history, err)
	}
	pl, err := s.PlaylistTracks(ctx, list.ID)
	if err != nil || len(pl) != 1 || pl[0].ID != "old" {
		t.Fatal(pl, err)
	}
	if raw, ok, err := s.SettingGet(ctx, "intelligence.private.reactions"); err != nil || !ok || raw != "[]" {
		t.Fatal(raw, ok, err)
	}
	track := old
	track.ID = "metadata"
	track.Genre = "rock"
	track.Tags = []string{"alternative", "indie"}
	track.ReleaseDate = "2026-12-14"
	track.ISRC = "USAAA2600001"
	track.VersionInfo = domain.VersionInfo{Kind: domain.VersionCensored, ContentRating: domain.ContentClean, Source: domain.ServiceYandex, Confidence: 1, Evidence: "provider_version"}
	track.DiscoverySources = []string{"deezer", "lastfm"}
	track.PlaybackReason = "Explicit setting respected"
	track.Alternatives = []domain.VersionAlternative{{ID: "original", Service: domain.ServiceVK, ISRC: "USAAA2600002", VersionInfo: domain.VersionInfo{Kind: domain.VersionOriginal}, Availability: "unchecked"}}
	if err := s.FavoriteAdd(ctx, track); err != nil {
		t.Fatal(err)
	}
	if err := s.HistoryAdd(ctx, track); err != nil {
		t.Fatal(err)
	}
	if err := s.PlaylistAddTrack(ctx, list.ID, track); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	favs, err = s.FavoriteList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	history, err = s.HistoryList(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	pl, err = s.PlaylistTracks(ctx, list.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, rows := range [][]domain.Track{favs, {history[0].Track}, pl} {
		found := false
		for _, got := range rows {
			if got.ID == track.ID {
				found = true
				if !reflect.DeepEqual(got, track) {
					t.Fatal("metadata lost", got, track)
				}
			}
		}
		if !found {
			t.Fatal("record lost", rows)
		}
	}
}
