package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Only account preferences belong in Cloud. Credentials, device settings, paths,
// model configuration, caches and connector sessions never enter this list.
var cloudPreferenceKeys = []string{"playback.crossfade", "playback.normalizeVolume", "playback.selectionPreferences", "recommendations.adventure", "intelligence.ranking.weights", "intelligence.behavior.weights"}

func CloudPreferenceKey(key string) bool {
	for _, k := range cloudPreferenceKeys {
		if key == k {
			return true
		}
	}
	return false
}

type cloudProjection struct {
	table, key, condition string
	columns               []string
}

var cloudProjections = map[string]cloudProjection{
	"taste_signal":   {"cloud_taste_signals", "NEW.key", "1", []string{"key", "score", "name"}},
	"taste_behavior": {"cloud_behavior_events", "NEW.id", "1", []string{"id", "row_json"}},
	"playlist":       {"playlists", "NEW.id", "1", []string{"id", "title", "description", "created_at", "sort_order"}},
	"playlist_item":  {"playlist_tracks", "json_array(NEW.playlist_id,NEW.service,NEW.track_id)", "NEW.service <> 'local'", []string{"playlist_id", "service", "track_id", "added_at", "title", "artists_json", "album", "duration_ms", "playable_kind"}},
	"history":        {"history", "NEW.cloud_id", "NEW.service <> 'local' AND EXISTS(SELECT 1 FROM settings WHERE key='cloud.historyEnabled' AND value='true')", []string{"cloud_id", "played_at", "service", "track_id", "title", "artists_json", "album", "duration_ms", "playable_kind"}},
	"preference":     {"settings", "NEW.key", "NEW.key IN ('" + strings.Join(cloudPreferenceKeys, "','") + "')", []string{"key", "value"}},
}

// SQLite triggers put mutations and their outbox records in the SAME commit,
// including mutations made through existing APIs and bulk reorder transactions.
func (s *Store) initExtendedCloud(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS cloud_apply_context(id INTEGER PRIMARY KEY CHECK(id=1),active INTEGER NOT NULL); INSERT OR IGNORE INTO cloud_apply_context VALUES(1,0); CREATE TABLE IF NOT EXISTS cloud_inbox_events(event_id TEXT PRIMARY KEY); CREATE TABLE IF NOT EXISTS cloud_entity_tombstones(kind TEXT NOT NULL,entity_key TEXT NOT NULL,PRIMARY KEY(kind,entity_key)); UPDATE cloud_outbox SET acknowledged_at=unixepoch()*1000 WHERE service='local' AND acknowledged_at IS NULL;`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(history)`)
	if err != nil {
		return err
	}
	hasID := false
	for rows.Next() {
		var cid, nn, pk int
		var name, typ string
		var def any
		if err = rows.Scan(&cid, &name, &typ, &nn, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "cloud_id" {
			hasID = true
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	playlistColumns, err := tx.QueryContext(ctx, `PRAGMA table_info(playlists)`)
	if err != nil {
		return err
	}
	hasOrder := false
	for playlistColumns.Next() {
		var cid, nn, pk int
		var name, typ string
		var def any
		if err = playlistColumns.Scan(&cid, &name, &typ, &nn, &def, &pk); err != nil {
			playlistColumns.Close()
			return err
		}
		if name == "sort_order" {
			hasOrder = true
		}
	}
	if err = playlistColumns.Err(); err != nil {
		playlistColumns.Close()
		return err
	}
	playlistColumns.Close()
	if !hasOrder {
		if _, err = tx.ExecContext(ctx, `ALTER TABLE playlists ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if !hasID {
		if _, err = tx.ExecContext(ctx, `ALTER TABLE history ADD COLUMN cloud_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE history SET cloud_id=lower(hex(randomblob(16))) WHERE cloud_id=''; CREATE UNIQUE INDEX IF NOT EXISTS history_cloud_id ON history(cloud_id); CREATE TRIGGER IF NOT EXISTS history_assign_cloud_id AFTER INSERT ON history WHEN NEW.cloud_id='' BEGIN UPDATE history SET cloud_id=lower(hex(randomblob(16))) WHERE row_id=NEW.row_id; END;`); err != nil {
		return err
	}
	if err = initCloudTaste(ctx, tx); err != nil {
		return err
	}
	for kind, p := range cloudProjections {
		if strings.HasPrefix(kind, "taste_") {
			continue
		}
		for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
			name := "cloud_" + kind + "_" + strings.ToLower(action)
			ref := "NEW"
			op := "upsert"
			if action == "DELETE" {
				ref = "OLD"
				op = "remove"
			}
			fields := []string{"'version'", "1"}
			for _, c := range p.columns {
				fields = append(fields, "'"+c+"'", ref+"."+c)
			}
			condition := strings.ReplaceAll(p.condition, "NEW.", ref+".")
			if kind == "history" {
				condition += " AND " + ref + ".cloud_id<>''"
			}
			// Changes to the same preference value are not user mutations.
			if kind == "preference" && action == "UPDATE" {
				condition += " AND NEW.value IS NOT OLD.value"
			}
			stmt := fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s AFTER %s ON %s WHEN (SELECT active FROM cloud_apply_context WHERE id=1)=0 AND (%s) BEGIN INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt) VALUES(lower(hex(randomblob(16))),'%s','meta',%s,'%s',json_object(%s),0); END;`, name, action, p.table, condition, kind, strings.ReplaceAll(p.key, "NEW.", ref+"."), op, strings.Join(fields, ","))
			if _, err = tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	var initialized bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE key='cloud.extendedInitialized')`).Scan(&initialized); err != nil {
		return err
	}
	if !initialized {
		// Seed existing playlists and allowlisted preferences once, in parent-first
		// order. History is never uploaded retroactively by this migration.
		for _, kind := range []string{"playlist", "playlist_item", "preference"} {
			p := cloudProjections[kind]
			fields := []string{"'version'", "1"}
			for _, c := range p.columns {
				fields = append(fields, "'"+c+"'", "NEW."+c)
			}
			q := fmt.Sprintf(`INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt) SELECT lower(hex(randomblob(16))),'%s','meta',%s,'upsert',json_object(%s),0 FROM %s NEW WHERE %s`, kind, p.key, strings.Join(fields, ","), p.table, p.condition)
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		// Seed explicit taste without uploading historical listening events.
		if _, err = tx.ExecContext(ctx, `INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_signal','meta',j.key,'upsert',json_object('version',1,'key',j.key,'score',j.value,'name',COALESCE((SELECT n.value FROM json_each(s.value,'$.names') n WHERE n.key=substr(j.key,1,instr(j.key,'|')-1)),'')),0 FROM settings s,json_each(s.value,'$.tracks') j WHERE s.key='reco.feedback' AND json_valid(s.value)`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings VALUES('cloud.extendedInitialized','1',0)`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ApplyExtendedCloudEvent(ctx context.Context, e CloudEvent) error {
	p, ok := cloudProjections[e.EntityType]
	if !ok {
		return fmt.Errorf("unsupported Cloud entity %q", e.EntityType)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(e.Payload, &payload); err != nil {
		return err
	}
	var version int
	_ = json.Unmarshal(payload["version"], &version)
	if version != 1 {
		return fmt.Errorf("unsupported Cloud schema")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_outbox WHERE entity_type=? AND track_id=? AND acknowledged_at IS NULL)`, e.EntityType, e.TrackID).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return nil
	}
	if e.EntityType == "history" {
		var enabled string
		_ = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='cloud.historyEnabled'`).Scan(&enabled)
		if enabled != "true" {
			return nil
		}
	}
	if e.EntityType == "preference" {
		var key string
		_ = json.Unmarshal(payload["key"], &key)
		if !CloudPreferenceKey(key) || key != e.TrackID {
			return fmt.Errorf("invalid preference")
		}
	}
	inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO cloud_inbox_events(event_id) VALUES(?)`, e.EventID.String())
	if err != nil {
		return err
	}
	affected, _ := inserted.RowsAffected()
	if affected == 0 {
		return nil
	}
	if _, err = tx.ExecContext(ctx, `UPDATE cloud_apply_context SET active=1 WHERE id=1`); err != nil {
		return err
	}
	keys := map[string][]string{"playlist": {"id"}, "playlist_item": {"playlist_id", "service", "track_id"}, "history": {"cloud_id"}, "preference": {"key"}, "taste_signal": {"key"}, "taste_behavior": {"id"}}[e.EntityType]
	where := []string{}
	args := []any{}
	for _, k := range keys {
		var value any
		if err = json.Unmarshal(payload[k], &value); err != nil {
			return err
		}
		where = append(where, k+"=?")
		args = append(args, value)
	}
	if e.Operation == "remove" {
		_, err = tx.ExecContext(ctx, `DELETE FROM `+p.table+` WHERE `+strings.Join(where, " AND "), args...)
		if err == nil && e.EntityType == "playlist" {
			_, err = tx.ExecContext(ctx, `DELETE FROM playlist_tracks WHERE playlist_id=?`, args[0])
			if err == nil {
				_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO cloud_entity_tombstones VALUES('playlist',?)`, e.TrackID)
			}
		}
	} else {
		if e.EntityType == "playlist_item" {
			var dead bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_entity_tombstones WHERE kind='playlist' AND entity_key=?)`, args[0]).Scan(&dead); err != nil {
				return err
			}
			if dead {
				return nil
			}
		}
		if e.EntityType == "playlist" {
			if _, err = tx.ExecContext(ctx, `DELETE FROM cloud_entity_tombstones WHERE kind='playlist' AND entity_key=?`, e.TrackID); err != nil {
				return err
			}
		}
		values := []any{}
		marks := []string{}
		updates := []string{}
		for _, c := range p.columns {
			var v any
			if raw, exists := payload[c]; exists {
				if err = json.Unmarshal(raw, &v); err != nil {
					return err
				}
			}
			values = append(values, v)
			marks = append(marks, "?")
			updates = append(updates, c+"=excluded."+c)
		}
		columns := append([]string(nil), p.columns...)
		if e.EntityType == "preference" {
			columns = append(columns, "updated_at")
			marks = append(marks, "?")
			values = append(values, 0)
		}
		// Missing URL columns intentionally remain NULL: playable URLs are resolved
		// by the receiving device, never copied from another device.
		_, err = tx.ExecContext(ctx, `INSERT INTO `+p.table+` (`+strings.Join(columns, ",")+`) VALUES (`+strings.Join(marks, ",")+`) ON CONFLICT(`+strings.Join(keys, ",")+`) DO UPDATE SET `+strings.Join(updates, ","), values...)
	}
	if err != nil {
		return err
	}
	if strings.HasPrefix(e.EntityType, "taste_") {
		if err = applyCloudTaste(ctx, tx, e, payload); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE cloud_apply_context SET active=0 WHERE id=1`); err != nil {
		return err
	}
	return tx.Commit()
}

// A device-local privacy choice; it is deliberately not an account preference.
func (s *Store) CloudHistoryEnabled(ctx context.Context, enabled bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	value := "false"
	if enabled {
		value = "true"
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings VALUES('cloud.historyEnabled',?,0) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, value); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM cloud_outbox WHERE entity_type='history' AND acknowledged_at IS NULL`); err != nil {
		return err
	}
	// Replaying the durable log is safe and lets a newly opted-in device fetch
	// events skipped while history sharing was disabled. It never uploads its past.
	if enabled {
		_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key='cloud.cursor'`)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) CloudOrderPlaylists(ctx context.Context, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	for i, id := range ids {
		if seen[id] {
			return fmt.Errorf("duplicate playlist")
		}
		seen[id] = true
		r, err := tx.ExecContext(ctx, `UPDATE playlists SET sort_order=? WHERE id=?`, i, id)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		if n != 1 {
			return fmt.Errorf("unknown playlist")
		}
	}
	return tx.Commit()
}
