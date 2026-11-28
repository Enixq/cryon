package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/secrets"
	"github.com/google/uuid"
)

type CloudEvent struct {
	EventID     uuid.UUID        `json:"eventId"`
	EntityType  string           `json:"entityType"`
	Service     domain.ServiceID `json:"service"`
	TrackID     string           `json:"trackId"`
	Operation   string           `json:"operation"`
	Payload     json.RawMessage  `json:"payload,omitempty"`
	Attempt     int              `json:"attempt"`
	NextAttempt time.Time        `json:"nextAttempt"`
	LastError   string           `json:"lastError,omitempty"`
}

func (s *Store) CloudPendingCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cloud_outbox WHERE acknowledged_at IS NULL`).Scan(&count)
	return count, err
}

// CloudOutboxEnqueue is used by the core transaction hooks. The public method
// is intentionally small; FavoriteAdd/FavoriteRemove call the transactional
// variant below so a favorite and its event commit together.
func (s *Store) cloudOutboxEnqueueTx(ctx context.Context, tx *sql.Tx, track domain.Track, operation string) error {
	if track.Service == "local" {
		return nil
	}
	payload, err := json.Marshal(track)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt) VALUES(?,?,?,?,?,?,?)`, uuid.NewString(), "favorite", track.Service, track.ID, operation, string(payload), time.Now().UnixMilli())
	return err
}

func (s *Store) CloudOutboxList(ctx context.Context, limit int) ([]CloudEvent, error) {
	// Privacy also holds after a local reset or a migrated older profile, not
	// only when the new checkbox was the code path that disabled sharing.
	if _,err:=s.db.ExecContext(ctx,`UPDATE cloud_outbox SET acknowledged_at=unixepoch()*1000 WHERE entity_type='history' AND acknowledged_at IS NULL AND NOT EXISTS(SELECT 1 FROM settings WHERE key='cloud.historyEnabled' AND value='true')`);err!=nil{return nil,err}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT event_id,entity_type,service,track_id,operation,payload_json,attempt,next_attempt,last_error FROM cloud_outbox WHERE acknowledged_at IS NULL ORDER BY rowid LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CloudEvent
	for rows.Next() {
		var e CloudEvent
		var id, svc, payload string
		var next int64
		if err = rows.Scan(&id, &e.EntityType, &svc, &e.TrackID, &e.Operation, &payload, &e.Attempt, &next, &e.LastError); err != nil {
			return nil, err
		}
		if next > time.Now().UnixMilli() {
			break
		}
		e.EventID, err = uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		e.Service = domain.ServiceID(svc)
		e.Payload = json.RawMessage(payload)
		e.NextAttempt = time.UnixMilli(next)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) CloudOutboxAck(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE cloud_outbox SET acknowledged_at=? WHERE replace(event_id,'-','')=?`, time.Now().UnixMilli(), strings.ReplaceAll(id.String(), "-", ""))
	return err
}
func (s *Store) CloudOutboxFail(ctx context.Context, id uuid.UUID, message string, attempt int) error {
	delay := time.Duration(1<<min(attempt, 8)) * time.Second
	_, err := s.db.ExecContext(ctx, `UPDATE cloud_outbox SET attempt=?,last_error=?,next_attempt=? WHERE replace(event_id,'-','')=?`, attempt, message, time.Now().Add(delay).UnixMilli(), strings.ReplaceAll(id.String(), "-", ""))
	return err
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ApplyCloudEvent updates the local projection without creating a new outbox
// event. This is the boundary that prevents a Cloud pull from echoing forever.
func (s *Store) ApplyCloudEvent(ctx context.Context, service domain.ServiceID, trackID, operation string, track domain.Track) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A local mutation committed while push/pull was in flight must not be
	// replaced by an older projection. Its original UUID remains queued; the
	// later push obtains the authoritative server sequence.
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_outbox WHERE entity_type='favorite' AND service=? AND track_id=? AND acknowledged_at IS NULL)`, service, trackID).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return nil
	}
	if operation == "remove" {
		_, err = tx.ExecContext(ctx, `DELETE FROM favorites WHERE service=? AND track_id=?`, service, trackID)
	} else {
		artists, _ := json.Marshal(track.Artists)
		_, err = tx.ExecContext(ctx, `INSERT INTO favorites(added_at,service,track_id,title,artists_json,album,duration_ms,artwork_url,external_url,playable_kind) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(service,track_id) DO UPDATE SET title=excluded.title,artists_json=excluded.artists_json,album=excluded.album,duration_ms=excluded.duration_ms,artwork_url=excluded.artwork_url,external_url=excluded.external_url,playable_kind=excluded.playable_kind`, time.Now().UnixMilli(), service, trackID, track.Title, string(artists), track.Album, track.DurationMs, track.ArtworkURL, track.ExternalURL, track.PlayableKind)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SaveCloudSession(ctx context.Context, base, user, access, refresh string) error {
	var err error
	access, err = secrets.Seal(s.secretScope("cloud.accessToken"), access)
	if err != nil {
		return err
	}
	refresh, err = secrets.Seal(s.secretScope("cloud.refreshToken"), refresh)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{"cloud.url": base, "cloud.userId": user, "cloud.accessToken": access, "cloud.refreshToken": refresh} {
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,0) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// import events never replace existing server state, including tombstones.
func (s *Store) ImportCloudFavorites(ctx context.Context, tracks []domain.Track) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var done string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='cloud.guestImported'`).Scan(&done)
	if err == nil && done == "1" {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	for _, t := range tracks {
		if t.Service == "local" {
			continue
		}
		payload, err := json.Marshal(t)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO cloud_outbox(event_id,entity_type,service,track_id,operation,payload_json,next_attempt) VALUES(?,?,?,?,?,?,?)`, uuid.NewString(), "favorite", t.Service, t.ID, "import", string(payload), time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES('cloud.guestImported','1',0) ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ClearCloudSession(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE settings SET value='' WHERE key IN ('cloud.accessToken','cloud.refreshToken')`)
	return err
}
