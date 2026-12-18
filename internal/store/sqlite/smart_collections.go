package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"github.com/google/uuid"
)

func (s *Store) SmartCollections(ctx context.Context) ([]store.SmartCollection, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT definition FROM smart_collections ORDER BY title,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.SmartCollection{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var d store.SmartCollection
		if err = json.Unmarshal([]byte(raw), &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Store) SaveSmartCollection(ctx context.Context, d store.SmartCollection) (store.SmartCollection, error) {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || len(d.Title) > 300 {
		return d, errors.New("укажите название до 300 символов")
	}
	if _, _, err := smartWhere(d, time.Now()); err != nil {
		return d, err
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	if len(d.ID) > 160 {
		return d, errors.New("неверный идентификатор")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO smart_collections(id,title,definition) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,definition=excluded.definition", d.ID, d.Title, string(raw))
	return d, err
}
func (s *Store) DeleteSmartCollection(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM smart_collections WHERE id=?", id)
	return err
}

// No physical playlist copies: aggregate the existing library and history on demand.
const smartCatalog = `WITH favorite_artists AS (
 SELECT DISTINCT cryon_lower(value) artist FROM favorites,json_each(CASE WHEN json_valid(artists_json) THEN artists_json ELSE '[]' END) WHERE trim(value)!=''
 ), library AS (
 SELECT service,track_id,title,artists_json,COALESCE(album,'') album,COALESCE(duration_ms,0) duration_ms,COALESCE(artwork_url,'') artwork_url,COALESCE(external_url,'') external_url,playable_kind,metadata_json,added_at,1 favorite FROM favorites
 UNION ALL SELECT service,track_id,title,artists_json,COALESCE(album,''),COALESCE(duration_ms,0),COALESCE(artwork_url,''),COALESCE(external_url,''),playable_kind,metadata_json,added_at,0 FROM playlist_tracks
 UNION ALL SELECT service,track_id,title,artists_json,COALESCE(album,''),COALESCE(duration_ms,0),COALESCE(artwork_url,''),COALESCE(external_url,''),playable_kind,metadata_json,played_at,0 FROM history
		UNION ALL SELECT 'local',id,title,artists_json,COALESCE(album,''),0,'','','stream','{}',0,0 FROM local_tracks
 ), catalog AS (
 SELECT service,track_id,title,artists_json,album,duration_ms,artwork_url,external_url,playable_kind,metadata_json,MIN(added_at) added_at,MAX(favorite) favorite,MAX(CASE WHEN favorite=1 THEN added_at ELSE 0 END) favorite_at FROM library GROUP BY service,track_id
 ), activity AS (
 SELECT service,track_id,SUM(qualified) plays,SUM(listen_state='skipped') skips,MAX(CASE WHEN qualified=1 THEN played_at ELSE 0 END) last_played,MIN(CASE WHEN qualified=1 THEN played_at END) first_played FROM history GROUP BY service,track_id
 ), candidates AS (
 SELECT c.*,COALESCE(a.plays,0) plays,COALESCE(a.skips,0) skips,COALESCE(a.last_played,0) last_played,COALESCE(a.first_played,0) first_played,EXISTS(SELECT 1 FROM json_each(CASE WHEN json_valid(c.artists_json) THEN c.artists_json ELSE '[]' END) ca JOIN favorite_artists fa ON fa.artist=cryon_lower(ca.value)) favorite_artist,COALESCE(json_extract(CASE WHEN json_valid(c.metadata_json) THEN c.metadata_json ELSE '{}' END,'$.genre'),'') genre FROM catalog c LEFT JOIN activity a ON a.service=c.service AND a.track_id=c.track_id
 ) `

func smartWhere(d store.SmartCollection, now time.Time) (string, []any, error) {
	if d.Match != "all" && d.Match != "any" {
		return "", nil, errors.New("выберите все или любое условие")
	}
	if len(d.Rules) > 20 {
		return "", nil, errors.New("допускается до 20 условий")
	}
	clauses := []string{}
	args := []any{}
	for _, r := range d.Rules {
		col := ""
		text := false
		date := false
		switch r.Field {
		case "title":
			col = "title"
			text = true
		case "artist":
			col = "artists_json"
			text = true
		case "album":
			col = "album"
			text = true
		case "genre":
			col = "genre"
			text = true
		case "source":
			col = "service"
			text = true
		case "plays", "skips", "favorite", "favorite_artist":
			col = r.Field
		case "duration":
			col = "duration_ms / 1000.0"
		case "added_at", "favorite_at", "last_played", "first_played":
			col = r.Field
			date = true
		default:
			return "", nil, errors.New("неизвестное поле условия")
		}
		if text {
			switch r.Operator {
			case "contains":
				clauses = append(clauses, "instr(cryon_lower("+col+"),cryon_lower(?))>0")
			case "equals":
				if r.Field == "artist" {
					clauses = append(clauses, "EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(artists_json) THEN artists_json ELSE '[]' END) WHERE cryon_lower(value)=cryon_lower(?))")
				} else {
					clauses = append(clauses, "cryon_lower("+col+")=cryon_lower(?)")
				}
			default:
				return "", nil, errors.New("неверный текстовый оператор")
			}
			args = append(args, r.Value)
			continue
		}
		n, err := strconv.ParseFloat(r.Value, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1e14 {
			return "", nil, errors.New("неверное числовое значение")
		}
		if date {
			if n > 36500 {
				return "", nil, errors.New("слишком большой период")
			}
			cutoff := now.Add(-time.Duration(n*24) * time.Hour).UnixMilli()
			switch r.Operator {
			case "within_days":
				clauses = append(clauses, col+">=?")
			case "older_days":
				clauses = append(clauses, col+"<?")
			default:
				return "", nil, errors.New("неверный оператор даты")
			}
			args = append(args, cutoff)
			continue
		}
		op := map[string]string{"equals": "=", "gte": ">=", "lte": "<="}[r.Operator]
		if op == "" {
			return "", nil, errors.New("неверный числовой оператор")
		}
		clauses = append(clauses, col+op+"?")
		args = append(args, n)
	}
	if len(clauses) == 0 {
		return "1=1", args, nil
	}
	join := " AND "
	if d.Match == "any" {
		join = " OR "
	}
	return "(" + strings.Join(clauses, join) + ")", args, nil
}
func (s *Store) EvaluateSmartCollection(ctx context.Context, d store.SmartCollection) (store.SmartResult, error) {
	out := store.SmartResult{Tracks: []domain.Track{}}
	where, args, err := smartWhere(d, time.Now())
	if err != nil {
		return out, err
	}
	if err = s.db.QueryRowContext(ctx, smartCatalog+"SELECT COUNT(*) FROM candidates WHERE "+where, args...).Scan(&out.Count); err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, smartCatalog+`SELECT service,track_id,title,artists_json,album,duration_ms,artwork_url,external_url,playable_kind,metadata_json FROM candidates WHERE `+where+` ORDER BY last_played DESC,added_at DESC,service,track_id LIMIT 500`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var t domain.Track
		var artists, meta string
		if err = rows.Scan(&t.Service, &t.ID, &t.Title, &artists, &t.Album, &t.DurationMs, &t.ArtworkURL, &t.ExternalURL, &t.PlayableKind, &meta); err != nil {
			return out, err
		}
		_ = json.Unmarshal([]byte(artists), &t.Artists)
		applyTrackMetadata(&t, meta)
		out.Tracks = append(out.Tracks, t)
	}
	return out, rows.Err()
}
