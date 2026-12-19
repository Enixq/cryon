package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/store"
)

const firstArtistSQL = `COALESCE(json_extract(CASE WHEN json_valid(artists_json) THEN artists_json ELSE '[]' END,'$[0]'),'')`
const genreSQL = `COALESCE(json_extract(CASE WHEN json_valid(metadata_json) THEN metadata_json ELSE '{}' END,'$.genre'),'')`

func migrateListening(ctx context.Context, tx *sql.Tx) error {
	columns := map[string]string{"event_id": "TEXT", "heard_ms": "INTEGER NOT NULL DEFAULT 0", "qualified": "INTEGER NOT NULL DEFAULT 0", "listen_state": "TEXT NOT NULL DEFAULT 'legacy'", "utc_offset": "INTEGER NOT NULL DEFAULT 0", "recording_key": "TEXT NOT NULL DEFAULT ''", "artist_key": "TEXT NOT NULL DEFAULT ''", "track_json": "TEXT NOT NULL DEFAULT '{}'", "update_seq": "INTEGER NOT NULL DEFAULT 0", "session_id": "TEXT NOT NULL DEFAULT ''", "selection_origin": "TEXT NOT NULL DEFAULT 'unknown'", "recommendation_request": "TEXT NOT NULL DEFAULT ''", "end_reason": "TEXT NOT NULL DEFAULT ''"}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(history)")
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var cid, nn, pk int
		var name, kind string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &nn, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for name, kind := range columns {
		if !existing[name] {
			if _, err = tx.ExecContext(ctx, "ALTER TABLE history ADD COLUMN "+name+" "+kind); err != nil {
				return err
			}
		}
	}
	for _, q := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_history_event ON history(event_id) WHERE event_id IS NOT NULL",
		"CREATE INDEX IF NOT EXISTS idx_history_recording ON history(recording_key,qualified,played_at)",
		"CREATE INDEX IF NOT EXISTS idx_history_artist ON history(artist_key,qualified,played_at)",
		"CREATE TABLE IF NOT EXISTS listening_outbox(event_id TEXT PRIMARY KEY,payload TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS smart_collections(id TEXT PRIMARY KEY,title TEXT NOT NULL,definition TEXT NOT NULL)",
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	// Preserve knowledge of previously heard music without inventing duration or
	// qualified plays for legacy rows. Migrate in bounded batches.
	var cursor int64
	for {
		rows, err := tx.QueryContext(ctx, `SELECT row_id,title,artists_json FROM history WHERE row_id>? AND recording_key='' ORDER BY row_id LIMIT 500`, cursor)
		if err != nil {
			return err
		}
		type item struct {
			id             int64
			title, artists string
		}
		batch := []item{}
		for rows.Next() {
			var v item
			if err = rows.Scan(&v.id, &v.title, &v.artists); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		for _, v := range batch {
			var artists []string
			_ = json.Unmarshal([]byte(v.artists), &artists)
			artist := ""
			if len(artists) > 0 {
				artist = identity.Normalize(artists[0])
			}
			if _, err = tx.ExecContext(ctx, `UPDATE history SET recording_key=?,artist_key=? WHERE row_id=?`, artist+"|"+identity.Normalize(v.title), artist, v.id); err != nil {
				return err
			}
			cursor = v.id
		}
	}
	return nil
}

func (s *Store) applyListening(ctx context.Context, e store.ListeningEvent) error {
	if err := validateListening(e); err != nil {
		return err
	}
	if e.Origin == "" {
		e.Origin = "unknown"
	}
	if e.RequestID == "" {
		e.RequestID = e.Track.RecommendationID
	}
	threshold := int64(30000)
	if e.DurationMs > 0 && e.DurationMs < 60000 {
		threshold = max(1, e.DurationMs/2)
	}
	qualified := e.HeardMs >= threshold
	if e.DurationMs > 0 {
		if e.HeardMs > e.DurationMs {
			e.HeardMs = e.DurationMs
		}
	}
	artists, _ := json.Marshal(e.Track.Artists)
	raw, err := json.Marshal(e.Track)
	if err != nil {
		return err
	}
	artist := ""
	if len(e.Track.Artists) > 0 {
		artist = identity.Normalize(e.Track.Artists[0])
	}
	key := artist + "|" + identity.Normalize(e.Track.Title)
	// Same ID is immutable in identity and start time. Cumulative time is monotonic;
	// delayed heartbeats cannot reopen a completed session or change its outcome.
	result, err := s.db.ExecContext(ctx, `INSERT INTO history(played_at,service,track_id,title,artists_json,album,duration_ms,artwork_url,external_url,playable_kind,metadata_json,event_id,heard_ms,qualified,listen_state,utc_offset,recording_key,artist_key,track_json,update_seq,session_id,selection_origin,recommendation_request,end_reason)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(event_id) WHERE event_id IS NOT NULL DO UPDATE SET
 heard_ms=MAX(history.heard_ms,excluded.heard_ms), qualified=MAX(history.qualified,excluded.qualified),
 listen_state=CASE WHEN history.listen_state IN ('completed','skipped','interrupted') THEN history.listen_state WHEN excluded.update_seq>=history.update_seq THEN excluded.listen_state ELSE history.listen_state END,
 selection_origin=CASE WHEN history.selection_origin='unknown' THEN excluded.selection_origin ELSE history.selection_origin END,
 recommendation_request=CASE WHEN history.recommendation_request='' THEN excluded.recommendation_request ELSE history.recommendation_request END,
 end_reason=CASE WHEN history.listen_state IN ('completed','skipped','interrupted') THEN history.end_reason WHEN excluded.update_seq>=history.update_seq THEN excluded.end_reason ELSE history.end_reason END,
 update_seq=MAX(history.update_seq,excluded.update_seq),
 duration_ms=MAX(COALESCE(history.duration_ms,0),excluded.duration_ms),
 service=excluded.service,track_id=excluded.track_id,title=excluded.title,
 artists_json=excluded.artists_json,album=excluded.album,artwork_url=excluded.artwork_url,
 external_url=excluded.external_url,playable_kind=excluded.playable_kind,
 metadata_json=excluded.metadata_json,recording_key=excluded.recording_key,
 artist_key=excluded.artist_key,track_json=excluded.track_json
 WHERE history.recording_key=excluded.recording_key AND history.played_at=excluded.played_at`,
		e.StartedAtMs, e.Track.Service, e.Track.ID, e.Track.Title, string(artists), e.Track.Album, e.DurationMs, e.Track.ArtworkURL, e.Track.ExternalURL, e.Track.PlayableKind, metadataJSON(e.Track), e.ID, e.HeardMs, qualified, e.State, e.OffsetMinutes, key, artist, string(raw), e.Sequence, e.SessionID, e.Origin, e.RequestID, e.EndReason)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("идентификатор события уже используется")
	}
	return err
}

func historyWhere(f store.HistoryFilter) (string, []any) {
	q := "1=1"
	args := []any{}
	if f.FromMs > 0 {
		q += " AND played_at>=?"
		args = append(args, f.FromMs)
	}
	if f.ToMs > 0 {
		q += " AND played_at<?"
		args = append(args, f.ToMs)
	}
	// instr performs literal substring matching, so '%' and '_' are not wildcards.
	for _, v := range []struct{ column, value string }{{"title || ' ' || artists_json || ' ' || COALESCE(album,'')", f.Search}, {"artists_json", f.Artist}, {"COALESCE(album,'')", f.Album}} {
		if v.value != "" {
			q += " AND instr(cryon_lower(" + v.column + "),cryon_lower(?))>0"
			args = append(args, v.value)
		}
	}
	if f.Source != "" {
		q += " AND service=?"
		args = append(args, f.Source)
	}
	return q, args
}

func (s *Store) ListeningHistory(ctx context.Context, f store.HistoryFilter) ([]store.ListeningRow, error) {
	where, args := historyWhere(f)
	if f.BeforeID > 0 {
		where += " AND row_id<?"
		args = append(args, f.BeforeID)
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT row_id,COALESCE(event_id,''),played_at,heard_ms,qualified,listen_state,track_json,service,track_id,title,artists_json,COALESCE(album,''),COALESCE(duration_ms,0),COALESCE(artwork_url,''),COALESCE(external_url,''),playable_kind,metadata_json FROM history WHERE `+where+` ORDER BY row_id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.ListeningRow{}
	for rows.Next() {
		var r store.ListeningRow
		var raw, artists, meta string
		if err = rows.Scan(&r.RowID, &r.ID, &r.PlayedAtMs, &r.HeardMs, &r.Qualified, &r.State, &raw, &r.Track.Service, &r.Track.ID, &r.Track.Title, &artists, &r.Track.Album, &r.Track.DurationMs, &r.Track.ArtworkURL, &r.Track.ExternalURL, &r.Track.PlayableKind, &meta); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(artists), &r.Track.Artists)
		applyTrackMetadata(&r.Track, meta)
		if raw != "{}" {
			var t domain.Track
			if json.Unmarshal([]byte(raw), &t) == nil && t.ID != "" {
				r.Track = t
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListeningStats(ctx context.Context, f store.HistoryFilter, offset int) (store.ListeningStats, error) {
	out := store.ListeningStats{TracksTop: []store.StatRank{}, ArtistsTop: []store.StatRank{}, AlbumsTop: []store.StatRank{}, GenresTop: []store.StatRank{}, DiscoveriesTop: []store.StatRank{}, NewArtistsTop: []store.StatRank{}, Days: []store.StatPoint{}, Hours: []store.StatPoint{}}
	where, args := historyWhere(f)
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(heard_ms),0),COALESCE(SUM(qualified),0),COUNT(DISTINCT CASE WHEN qualified=1 THEN recording_key END),COUNT(DISTINCT CASE WHEN qualified=1 AND artist_key!='' THEN artist_key END),COUNT(DISTINCT CASE WHEN qualified=1 AND COALESCE(album,'')!='' THEN artist_key||'|'||album END),COALESCE(SUM(listen_state='skipped'),0),COALESCE(SUM(listen_state='legacy'),0) FROM history WHERE `+where, args...).Scan(&out.HeardMs, &out.Plays, &out.Tracks, &out.Artists, &out.Albums, &out.Skips, &out.Legacy)
	if err != nil {
		return out, err
	}
	// MIN over the full history means an old track is never labelled a new discovery.
	for _, v := range []struct {
		key, name string
		count     *int
		target    *[]store.StatRank
	}{
		{"recording_key", "title", &out.Discoveries, &out.DiscoveriesTop},
		{"artist_key", firstArtistSQL, &out.NewArtists, &out.NewArtistsTop},
	} {
		until := f.ToMs
		if until <= 0 {
			until = time.Now().UnixMilli() + 1
		}
		first := ` AND qualified=1 AND ` + v.key + ` IN (SELECT ` + v.key + ` FROM history WHERE (qualified=1 OR listen_state='legacy') AND ` + v.key + `!='' GROUP BY ` + v.key + ` HAVING MIN(played_at)>=? AND MIN(played_at)<?)`
		values := append(append([]any{}, args...), f.FromMs, until)
		if err = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT `+v.key+`) FROM history WHERE `+where+first, values...).Scan(v.count); err != nil {
			return out, err
		}
		rows, e := s.db.QueryContext(ctx, `SELECT `+v.name+`,`+firstArtistSQL+`,track_json,SUM(qualified),SUM(heard_ms),SUM(listen_state='skipped') FROM history WHERE `+where+first+` GROUP BY `+v.key+` ORDER BY SUM(heard_ms) DESC LIMIT 100`, values...)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var r store.StatRank
			var raw string
			if e = rows.Scan(&r.Name, &r.Artist, &raw, &r.Plays, &r.HeardMs, &r.Skips); e != nil {
				rows.Close()
				return out, e
			}
			_ = json.Unmarshal([]byte(raw), &r.Track)
			*v.target = append(*v.target, r)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT recording_key FROM history WHERE qualified=1 AND `+where+` GROUP BY recording_key HAVING COUNT(*)>1)`, args...).Scan(&out.Repeated); err != nil {
		return out, err
	}
	for _, rank := range []struct {
		key, name string
		target    *[]store.StatRank
	}{
		{"recording_key", "title", &out.TracksTop}, {"artist_key", firstArtistSQL, &out.ArtistsTop}, {"artist_key||'|'||album", "album", &out.AlbumsTop}, {"cryon_lower(" + genreSQL + ")", genreSQL, &out.GenresTop},
	} {
		q := `SELECT ` + rank.name + `,` + firstArtistSQL + `,track_json,SUM(qualified),SUM(heard_ms),SUM(listen_state='skipped') FROM history WHERE ` + where + ` AND listen_state!='legacy' AND COALESCE(` + rank.name + `,'')!='' GROUP BY ` + rank.key + ` HAVING SUM(qualified)>0 ORDER BY SUM(qualified) DESC,SUM(heard_ms) DESC LIMIT 100`
		rows, e := s.db.QueryContext(ctx, q, args...)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var r store.StatRank
			var raw string
			if e = rows.Scan(&r.Name, &r.Artist, &raw, &r.Plays, &r.HeardMs, &r.Skips); e != nil {
				rows.Close()
				return out, e
			}
			_ = json.Unmarshal([]byte(raw), &r.Track)
			*rank.target = append(*rank.target, r)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
	}
	// SQL aggregates keep memory bounded even for years of listening history.
	offset = max(-840, min(840, offset))
	modifier := fmt.Sprintf("%+d minutes", offset)
	for _, bucket := range []struct {
		format string
		target *[]store.StatPoint
	}{{"%Y-%m-%d", &out.Days}, {"%H", &out.Hours}} {
		q := `SELECT strftime('` + bucket.format + `',played_at/1000,'unixepoch',?),SUM(heard_ms),SUM(qualified) FROM history WHERE ` + where + ` AND listen_state!='legacy' GROUP BY 1 ORDER BY 1`
		rows, e := s.db.QueryContext(ctx, q, append([]any{modifier}, args...)...)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var p store.StatPoint
			if e = rows.Scan(&p.Label, &p.HeardMs, &p.Plays); e != nil {
				rows.Close()
				return out, e
			}
			*bucket.target = append(*bucket.target, p)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
	}
	return out, nil
}

func validateListening(e store.ListeningEvent) error {
	if strings.TrimSpace(e.ID) == "" || len(e.ID) > 160 || e.Track.ID == "" || e.Track.Service == "" || strings.TrimSpace(e.Track.Title) == "" {
		return errors.New("неверное событие прослушивания")
	}
	now := time.Now().UnixMilli()
	if e.StartedAtMs <= 0 || e.StartedAtMs > now+300000 || e.HeardMs < 0 || e.HeardMs > max(int64(0), now-e.StartedAtMs)+2000 || e.OffsetMinutes < -840 || e.OffsetMinutes > 840 || e.DurationMs < 0 {
		return errors.New("неверное время прослушивания")
	}
	switch e.State {
	case "playing", "paused", "completed", "skipped", "interrupted":
	default:
		return errors.New("неверное состояние прослушивания")
	}
	switch e.Origin {
	case "", "unknown", "manual", "playlist", "queue", "shuffle", "radio", "dj", "autoplay", "recommendation":
	default:
		return errors.New("invalid listening origin")
	}
	switch e.EndReason {
	case "", "user_skip", "track_change", "completed", "playback_error", "interrupted", "recovered":
	default:
		return errors.New("invalid listening end reason")
	}
	if e.Sequence < 0 || len(e.SessionID) > 160 || len(e.RequestID) > 160 {
		return errors.New("неверная последовательность события")
	}
	return nil
}
