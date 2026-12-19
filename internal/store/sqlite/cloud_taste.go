package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func initCloudTaste(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS cloud_behavior_insert; DROP TRIGGER IF EXISTS cloud_behavior_update; CREATE TABLE IF NOT EXISTS cloud_taste_signals(key TEXT PRIMARY KEY,score INTEGER NOT NULL,name TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS cloud_behavior_events(id TEXT PRIMARY KEY,row_json TEXT NOT NULL);
 CREATE TRIGGER IF NOT EXISTS cloud_feedback_insert AFTER INSERT ON settings WHEN NEW.key='reco.feedback' AND json_valid(NEW.value) AND (SELECT active FROM cloud_apply_context WHERE id=1)=0 BEGIN
 INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_signal','meta',j.key,'upsert',json_object('version',1,'key',j.key,'score',j.value,'name',COALESCE((SELECT n.value FROM json_each(NEW.value,'$.names') n WHERE n.key=substr(j.key,1,instr(j.key,'|')-1)),'')),0 FROM json_each(NEW.value,'$.tracks') j; END;
 CREATE TRIGGER IF NOT EXISTS cloud_feedback_update AFTER UPDATE OF value ON settings WHEN NEW.key='reco.feedback' AND json_valid(NEW.value) AND json_valid(OLD.value) AND (SELECT active FROM cloud_apply_context WHERE id=1)=0 BEGIN
 INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_signal','meta',j.key,'upsert',json_object('version',1,'key',j.key,'score',j.value,'name',COALESCE((SELECT n.value FROM json_each(NEW.value,'$.names') n WHERE n.key=substr(j.key,1,instr(j.key,'|')-1)),'')),0 FROM json_each(NEW.value,'$.tracks') j WHERE NOT EXISTS(SELECT 1 FROM json_each(OLD.value,'$.tracks') o WHERE o.key=j.key AND o.value=j.value);
 INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_signal','meta',j.key,'upsert',json_object('version',1,'key',j.key,'score',0,'name',''),0 FROM json_each(OLD.value,'$.tracks') j WHERE NOT EXISTS(SELECT 1 FROM json_each(NEW.value,'$.tracks') n WHERE n.key=j.key); END;
 CREATE TRIGGER IF NOT EXISTS cloud_behavior_insert AFTER INSERT ON settings WHEN NEW.key='intelligence.private.reactions' AND json_valid(NEW.value) AND (SELECT active FROM cloud_apply_context WHERE id=1)=0 BEGIN
 INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_behavior','meta',json_extract(j.value,'$.event.id'),'upsert',json_object('version',1,'id',json_extract(j.value,'$.event.id'),'row_json',j.value || ''),0 FROM json_each(NEW.value) j WHERE json_extract(j.value,'$.track.id') NOT LIKE 'local:%'; END;
 CREATE TRIGGER IF NOT EXISTS cloud_behavior_update AFTER UPDATE OF value ON settings WHEN NEW.key='intelligence.private.reactions' AND json_valid(NEW.value) AND json_valid(OLD.value) AND (SELECT active FROM cloud_apply_context WHERE id=1)=0 BEGIN
 INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt)
 SELECT lower(hex(randomblob(16))),'taste_behavior','meta',json_extract(j.value,'$.event.id'),'upsert',json_object('version',1,'id',json_extract(j.value,'$.event.id'),'row_json',j.value || ''),0 FROM json_each(NEW.value) j WHERE json_extract(j.value,'$.track.id') NOT LIKE 'local:%' AND NOT EXISTS(SELECT 1 FROM json_each(OLD.value) o WHERE json_extract(o.value,'$.event.id')=json_extract(j.value,'$.event.id')); END;`)
	return err
}

// The recommendation engine continues reading its existing settings. Merge a
// single signal/event instead of replacing another device's entire taste map.
func applyCloudTaste(ctx context.Context, tx *sql.Tx, e CloudEvent, payload map[string]json.RawMessage) error {
	if e.EntityType == "taste_signal" {
		var key, name string
		var score int
		_ = json.Unmarshal(payload["key"], &key)
		_ = json.Unmarshal(payload["name"], &name)
		_ = json.Unmarshal(payload["score"], &score)
		var raw string
		_ = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='reco.feedback'`).Scan(&raw)
		var fb struct {
			Tracks  map[string]int    `json:"tracks"`
			Artists map[string]int    `json:"artists"`
			Names   map[string]string `json:"names"`
			Rev     int               `json:"rev"`
		}
		_ = json.Unmarshal([]byte(raw), &fb)
		if fb.Tracks == nil {
			fb.Tracks = map[string]int{}
		}
		if fb.Names == nil {
			fb.Names = map[string]string{}
		}
		if score == 0 || e.Operation == "remove" {
			delete(fb.Tracks, key)
		} else {
			fb.Tracks[key] = score
		}
		artist, _, _ := strings.Cut(key, "|")
		if name != "" {
			fb.Names[artist] = name
		}
		fb.Artists = map[string]int{}
		for k, v := range fb.Tracks {
			a, _, _ := strings.Cut(k, "|")
			fb.Artists[a] += v
		}
		fb.Rev++
		data, err := json.Marshal(fb)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings VALUES('reco.feedback',?,0) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(data))
		return err
	}
	var row string
	_ = json.Unmarshal(payload["row_json"], &row)
	var raw string
	_ = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='intelligence.private.reactions'`).Scan(&raw)
	rows := []json.RawMessage{}
	_ = json.Unmarshal([]byte(raw), &rows)
	for _, r := range rows {
		var v struct {
			Event struct {
				ID string `json:"id"`
			} `json:"event"`
		}
		_ = json.Unmarshal(r, &v)
		if v.Event.ID == e.TrackID {
			return nil
		}
	}
	rows = append(rows, json.RawMessage(row))
	if len(rows) > 2000 {
		rows = rows[len(rows)-2000:]
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings VALUES('intelligence.private.reactions',?,0) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(data))
	return err
}
