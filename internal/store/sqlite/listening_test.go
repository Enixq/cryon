package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
)

func listeningEvent(id string, at time.Time, heard int64) store.ListeningEvent {
	return store.ListeningEvent{ID: id, Track: domain.Track{ID: "song", Service: domain.ServiceLocal, Title: "Song", Artists: []string{"Artist"}, Album: "Album", Genre: "Rock", PlayableKind: domain.PlayableStream}, StartedAtMs: at.UnixMilli(), HeardMs: heard, DurationMs: 180000, State: "playing", OffsetMinutes: 420}
}

func TestListeningCumulativeQualificationAndIdentity(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "events.db"))
	e := listeningEvent("play", time.Now().Add(-time.Hour), 29000)
	for _, heard := range []int64{29000, 31000, 31000, 2000} {
		e.HeardMs = heard
		if err := s.RecordListening(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	e.State = "completed"
	e.HeardMs = 45000
	if err := s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.State = "playing"
	e.HeardMs = 32000
	if err := s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListeningHistory(ctx, store.HistoryFilter{})
	if err != nil || len(rows) != 1 || rows[0].HeardMs != 45000 || !rows[0].Qualified || rows[0].State != "completed" {
		t.Fatalf("cumulative: %+v %v", rows, err)
	}
	// A source replacement is one logical listen; a different recording/start cannot reuse its ID.
	e.Track.Service = domain.ServiceYouTube
	e.Track.ID = "fallback"
	if err := s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Track.Title = "Other"
	if err := s.RecordListening(ctx, e); err == nil {
		t.Fatal("accepted identity collision")
	}
	e.Track.Title = "Song"
	e.StartedAtMs--
	if err := s.RecordListening(ctx, e); err == nil {
		t.Fatal("accepted start collision")
	}
	short := listeningEvent("short", time.Now().Add(-time.Minute), 10000)
	short.DurationMs = 20000
	if err := s.RecordListening(ctx, short); err != nil {
		t.Fatal(err)
	}
	stats, err := s.ListeningStats(ctx, store.HistoryFilter{}, 420)
	if err != nil || stats.Plays != 2 || stats.Tracks != 1 || stats.HeardMs != 55000 || stats.Repeated != 1 {
		t.Fatalf("stats: %+v %v", stats, err)
	}
}

func TestRecommendationProvenanceSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "profile.db")
	s := openTestStore(t, path)
	event := listeningEvent("identified-play", time.Now().Add(-time.Minute), 10000)
	event.Origin, event.RequestID, event.SessionID = "radio", "request", "session"
	event.Sequence = 1
	if err := s.RecordListening(ctx, event); err != nil {
		t.Fatal(err)
	}
	event.Sequence, event.State, event.EndReason = 2, "skipped", "user_skip"
	if err := s.RecordListening(ctx, event); err != nil {
		t.Fatal(err)
	}
	event.Sequence, event.State, event.EndReason, event.Origin, event.RequestID = 1, "playing", "", "unknown", ""
	if err := s.RecordListening(ctx, event); err != nil {
		t.Fatal(err)
	}
	impressions := []store.RecommendationImpression{{RequestID: "request", RecordingID: "recording", SourceID: "local:song", Scenario: "daily", EngineVersion: "v2-content-1", Position: 0, ServedAtMs: time.Now().UnixMilli()}}
	for attempt := 0; attempt < 2; attempt++ {
		if err := s.RecordRecommendationImpressions(ctx, impressions); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	rows, err := s.HistoryList(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].Origin != "radio" || rows[0].RequestID != "request" || rows[0].EndReason != "user_skip" || rows[0].State != "skipped" || rows[0].SessionID != "session" {
		t.Fatalf("provenance: %+v %v", rows, err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recommendation_impressions WHERE request_id='request'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("impressions: %d %v", count, err)
	}
	interactions := []store.RecommendationInteraction{{
		EventID: "request:displayed:0", RequestID: "request", RecordingID: "local:song",
		SourceID: "local:song", Scenario: "daily", EngineVersion: "v2-content-1",
		Origin: "recommendation", Status: "displayed", Position: 0, AtMs: time.Now().UnixMilli(),
	}}
	for attempt := 0; attempt < 2; attempt++ {
		if err := s.RecordRecommendationInteractions(ctx, interactions); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recommendation_interactions WHERE request_id='request' AND status='displayed'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("interactions: %d %v", count, err)
	}
	other := openTestStore(t, filepath.Join(t.TempDir(), "other-profile.db"))
	if err := other.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recommendation_impressions`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("profile isolation: %d %v", count, err)
	}
}

func TestListeningStatsDatesFiltersPaginationAndEmpty(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "stats.db"))
	empty, err := s.ListeningStats(ctx, store.HistoryFilter{}, 420)
	if err != nil || empty.Plays != 0 || empty.TracksTop == nil {
		t.Fatal(empty, err)
	}
	at := time.Date(2025, 4, 1, 20, 0, 0, 0, time.UTC)
	for _, e := range []store.ListeningEvent{listeningEvent("a", at, 40000), listeningEvent("b", at.Add(time.Hour), 50000), listeningEvent("c", at.Add(48*time.Hour), 1000)} {
		if e.ID == "c" {
			e.Track.Title = "Other"
			e.State = "skipped"
		}
		if err := s.RecordListening(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.HistoryAdd(ctx, domain.Track{ID: "legacy", Service: domain.ServiceLocal, Title: "Legacy", PlayableKind: domain.PlayableStream}); err != nil {
		t.Fatal(err)
	}
	f := store.HistoryFilter{FromMs: at.Add(-time.Hour).UnixMilli(), ToMs: at.Add(2 * time.Hour).UnixMilli(), Source: "local", Artist: "artist", Search: "song", Album: "alb", Limit: 1}
	stats, err := s.ListeningStats(ctx, f, 420)
	if err != nil || stats.Plays != 2 || stats.HeardMs != 90000 || len(stats.Days) != 1 || stats.Days[0].Label != "2025-04-02" || stats.Discoveries != 1 {
		t.Fatal(stats, err)
	}
	rows, err := s.ListeningHistory(ctx, f)
	if err != nil || len(rows) != 1 || rows[0].ID != "b" {
		t.Fatal(rows, err)
	}
	f.BeforeID = rows[0].RowID
	rows, err = s.ListeningHistory(ctx, f)
	if err != nil || len(rows) != 1 || rows[0].ID != "a" {
		t.Fatal(rows, err)
	}
	later, err := s.ListeningStats(ctx, store.HistoryFilter{FromMs: at.Add(24 * time.Hour).UnixMilli(), ToMs: at.Add(72 * time.Hour).UnixMilli()}, 420)
	if err != nil || later.Discoveries != 0 || later.Plays != 0 || later.Skips != 1 {
		t.Fatal(later, err)
	}
}

func TestListeningMigrationPreservesV8History(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v8.db")
	db, err := sql.Open(sqliteDriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY,version INTEGER NOT NULL,applied_at INTEGER NOT NULL);
 INSERT INTO schema_migrations VALUES('core',8,1);
 CREATE TABLE history(row_id INTEGER PRIMARY KEY AUTOINCREMENT,played_at INTEGER NOT NULL,service TEXT NOT NULL,track_id TEXT NOT NULL,title TEXT NOT NULL,artists_json TEXT NOT NULL,album TEXT,duration_ms INTEGER,artwork_url TEXT,external_url TEXT,playable_kind TEXT NOT NULL,metadata_json TEXT NOT NULL DEFAULT '{}');
 INSERT INTO history(played_at,service,track_id,title,artists_json,playable_kind) VALUES(123,'local','old','Old','["Artist"]','stream')`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, path)
	rows, err := s.ListeningHistory(ctx, store.HistoryFilter{})
	if err != nil || len(rows) != 1 || rows[0].Track.Title != "Old" || rows[0].HeardMs != 0 || rows[0].State != "legacy" || rows[0].Qualified {
		t.Fatal(rows, err)
	}
	stats, err := s.ListeningStats(ctx, store.HistoryFilter{}, 0)
	if err != nil || stats.Legacy != 1 || stats.Plays != 0 || stats.HeardMs != 0 {
		t.Fatal(stats, err)
	}
	s.Close()
	s = openTestStore(t, path)
	if err = s.RecordListening(ctx, listeningEvent("new", time.Now().Add(-time.Hour), 31000)); err != nil {
		t.Fatal(err)
	}
}

func TestSmartCollectionsPersistAndReevaluate(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "smart.db")
	s := openTestStore(t, path)
	e := listeningEvent("a", time.Now().Add(-time.Hour), 31000)
	if err := s.FavoriteAdd(ctx, e.Track); err != nil {
		t.Fatal(err)
	}
	d := store.SmartCollection{Title: "Played favorites", Match: "all", Rules: []store.SmartRule{{Field: "favorite", Operator: "equals", Value: "1"}, {Field: "plays", Operator: "gte", Value: "1"}}}
	d, err := s.SaveSmartCollection(ctx, d)
	if err != nil || d.ID == "" {
		t.Fatal(d, err)
	}
	out, err := s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 0 {
		t.Fatal(out, err)
	}
	if err = s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	out, err = s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 1 || out.Tracks[0].Genre != "Rock" {
		t.Fatal(out, err)
	}
	if err = s.FavoriteRemove(ctx, e.Track.Service, e.Track.ID); err != nil {
		t.Fatal(err)
	}
	out, err = s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 0 {
		t.Fatal(out, err)
	}
	d.Match = "any"
	out, err = s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 1 {
		t.Fatal(out, err)
	}
	s.Close()
	s = openTestStore(t, path)
	saved, err := s.SmartCollections(ctx)
	if err != nil || len(saved) != 1 || saved[0].ID != d.ID || saved[0].Match != "all" {
		t.Fatal(saved, err)
	}
	for _, r := range []store.SmartRule{{Field: "plays", Operator: "gte", Value: "NaN"}, {Field: "injected", Operator: "equals", Value: "1"}, {Field: "plays", Operator: "; DROP TABLE history", Value: "1"}} {
		d.Rules = []store.SmartRule{r}
		if _, err = s.EvaluateSmartCollection(ctx, d); err == nil {
			t.Fatalf("accepted invalid rule %+v", r)
		}
	}
	if err = s.DeleteSmartCollection(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	saved, err = s.SmartCollections(ctx)
	if err != nil || len(saved) != 0 {
		t.Fatal(saved, err)
	}
}

func TestListeningToleratesDamagedOptionalMetadata(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "damaged.db"))
	e := listeningEvent("a", time.Now().Add(-time.Hour), 31000)
	if err := s.RecordListening(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE history SET artists_json='broken',metadata_json='broken'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListeningStats(ctx, store.HistoryFilter{}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EvaluateSmartCollection(ctx, store.SmartCollection{Match: "all", Rules: []store.SmartRule{{Field: "genre", Operator: "contains", Value: "rock"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestSmartFavoriteArtistsIncludesOtherLibraryTracks(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "favorite-artists.db"))
	favorite := domain.Track{ID: "favorite", Service: domain.ServiceLocal, Title: "Любимая", Artists: []string{"Артист"}, PlayableKind: domain.PlayableStream}
	if err := s.FavoriteAdd(ctx, favorite); err != nil {
		t.Fatal(err)
	}
	for i, artist := range []string{"АРТИСТ", "Другой"} {
		e := listeningEvent(fmt.Sprintf("artist-%d", i), time.Now().Add(-time.Hour), 35000)
		e.Track.ID = e.ID
		e.Track.Title = e.ID
		e.Track.Artists = []string{artist}
		if err := s.RecordListening(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	d := store.SmartCollection{Match: "all", Rules: []store.SmartRule{{Field: "favorite_artist", Operator: "equals", Value: "1"}}}
	out, err := s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 2 {
		t.Fatal(out, err)
	}
	if err = s.FavoriteRemove(ctx, favorite.Service, favorite.ID); err != nil {
		t.Fatal(err)
	}
	out, err = s.EvaluateSmartCollection(ctx, d)
	if err != nil || out.Count != 0 {
		t.Fatal(out, err)
	}
}

func BenchmarkListeningStats10k(b *testing.B) {
	ctx := context.Background()
	s := openTestStore(b, filepath.Join(b.TempDir(), "large.db"))
	e := listeningEvent("seed", time.Now().Add(-time.Hour), 35000)
	if err := s.RecordListening(ctx, e); err != nil {
		b.Fatal(err)
	}
	_, err := s.db.Exec(`WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<10000)
 INSERT INTO history(played_at,service,track_id,title,artists_json,album,duration_ms,playable_kind,metadata_json,event_id,heard_ms,qualified,listen_state,recording_key,artist_key,track_json)
 SELECT h.played_at-n.x*60000,h.service,h.track_id,h.title,h.artists_json,h.album,h.duration_ms,h.playable_kind,h.metadata_json,'load-'||n.x,h.heard_ms,h.qualified,'completed',h.recording_key,h.artist_key,h.track_json FROM history h,n WHERE h.event_id='seed'`)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := s.ListeningStats(ctx, store.HistoryFilter{}, 420)
		if err != nil || v.Plays != 10001 {
			b.Fatal(v.Plays, err)
		}
	}
}
