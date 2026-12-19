package main

import (
	"crypto/sha256"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var syncWatchers sync.Map
var syncWatchSlots = make(chan struct{}, 128)

// A bounded long poll is only an invalidation hint. Clients still apply the
// authenticated durable event log through pull; notifications never mutate data.
func (s *server) waitSync(w http.ResponseWriter, r *http.Request) {
	cursor, err := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	if err != nil || cursor < 0 {
		write(w, 400, map[string]any{"error": "invalid cursor"})
		return
	}
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	did := r.Context().Value(deviceKey{}).(uuid.UUID)
	extended, history := syncSelection(r)
	if _, loaded := syncWatchers.LoadOrStore(did, true); loaded {
		write(w, 429, nil)
		return
	}
	defer syncWatchers.Delete(did)
	select {
	case syncWatchSlots <- struct{}{}:
		defer func() { <-syncWatchSlots }()
	default:
		write(w, 503, nil)
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var current int64
		var authorized bool
		err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM sessions s JOIN devices d ON d.id=s.device_id WHERE s.user_id=$1 AND s.token_hash=$2 AND s.revoked_at IS NULL AND s.expires_at>now() AND d.status='active'), COALESCE((SELECT MAX(server_sequence) FROM sync_events WHERE user_id=$1 AND (entity_type='favorite' OR ($3 AND (entity_type<>'history' OR $4)))),0)`, uid, hash[:], extended, history).Scan(&authorized, &current)
		if err != nil {
			write(w, 503, map[string]any{"error": "sync unavailable"})
			return
		}
		if !authorized {
			write(w, 401, map[string]any{"error": "session revoked"})
			return
		}
		if current > cursor {
			write(w, 200, map[string]any{"cursor": current})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			write(w, 200, map[string]any{"cursor": current})
			return
		case <-tick.C:
		}
	}
}
