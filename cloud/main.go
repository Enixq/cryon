package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

//go:embed migrations/001_init.sql
var initialSchema string

//go:embed migrations/002_connect.sql
var connectSchema string

//go:embed migrations/003_account_access.sql
var accountSchema string

//go:embed migrations/004_extended_sync.sql
var extendedSchema string

type server struct {
	db         *pgxpool.Pool
	mailer     mailSender
	mailOnce   sync.Once
	mailQueue  chan string
	mailCancel context.CancelFunc
}
type credentials struct {
	InstallationID *uuid.UUID `json:"installationId,omitempty"`
	Login          string     `json:"login"`
	Email          string     `json:"email"`
	Password       string     `json:"password"`
	Device         string     `json:"deviceName"`
	Platform       string     `json:"platform"`
	AppVersion     string     `json:"appVersion"`
}
type authResponse struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	UserID       uuid.UUID `json:"userId"`
	DeviceID     uuid.UUID `json:"deviceId"`
}
type event struct {
	EventID    uuid.UUID       `json:"eventId"`
	EntityType string          `json:"entityType"`
	Service    string          `json:"service"`
	TrackID    string          `json:"trackId"`
	Operation  string          `json:"operation"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

func main() {
	ctx := context.Background()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		panic("DATABASE_URL is required")
	}
	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		panic("invalid DATABASE_URL")
	}
	poolConfig.MaxConns = 8
	db, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		panic(err)
	}
	defer db.Close()
	for attempt := 0; attempt < 30; attempt++ {
		migrationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err = db.Exec(migrationCtx, initialSchema+connectSchema+accountSchema+extendedSchema)
		cancel()
		if err == nil {
			break
		}
		if attempt == 29 {
			panic("cloud schema migration failed")
		}
		time.Sleep(time.Second)
	}
	s := &server{db: db, mailer: configuredMailer()}
	r := s.routes()
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	httpServer := &http.Server{Addr: addr, Handler: r, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	if err := httpServer.ListenAndServe(); err != nil {
		panic(err)
	}
}
func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		write(w, 503, map[string]any{"error": "not ready"})
		return
	}
	write(w, 200, map[string]any{"ok": true})
}
func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) || len(in.Password) < 8 || len(in.Login) < 3 || !strings.Contains(in.Email, "@") {
		write(w, 400, map[string]any{"error": "invalid registration"})
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		write(w, 500, nil)
		return
	}
	uid, did := uuid.New(), uuid.New()
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 500, nil)
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO users(id,login,email,password_hash) VALUES($1,$2,$3,$4)`, uid, in.Login, in.Email, hash)
	if err != nil {
		write(w, 409, map[string]any{"error": "account already exists"})
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO devices(id,user_id,name,platform,app_version,installation_id) VALUES($1,$2,$3,$4,$5,$6)`, did, uid, in.Device, in.Platform, in.AppVersion, in.InstallationID)
	if err != nil {
		write(w, 500, nil)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		write(w, 500, nil)
		return
	}
	s.issue(w, r, uid, did)
}
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	var uid uuid.UUID
	var hash string
	if err := s.db.QueryRow(r.Context(), `SELECT id,password_hash FROM users WHERE login=$1 AND status='active'`, in.Login).Scan(&uid, &hash); err != nil || !verify(hash, in.Password) {
		write(w, 401, map[string]any{"error": "invalid credentials"})
		return
	}
	did := uuid.New()
	if err := s.db.QueryRow(r.Context(), `INSERT INTO devices(id,user_id,name,platform,app_version,installation_id) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(user_id,installation_id) WHERE installation_id IS NOT NULL DO UPDATE SET status='active',last_seen_at=now(),app_version=excluded.app_version RETURNING id`, did, uid, in.Device, in.Platform, in.AppVersion, in.InstallationID).Scan(&did); err != nil {
		write(w, 500, nil)
		return
	}
	s.issue(w, r, uid, did)
}
func (s *server) issue(w http.ResponseWriter, r *http.Request, uid, did uuid.UUID) {
	accessRaw, refreshRaw := make([]byte, 32), make([]byte, 32)
	if _, err := rand.Read(accessRaw); err != nil {
		write(w, 500, nil)
		return
	}
	if _, err := rand.Read(refreshRaw); err != nil {
		write(w, 500, nil)
		return
	}
	access := hex.EncodeToString(accessRaw)
	refresh := hex.EncodeToString(refreshRaw)
	h := sha256.Sum256([]byte(access))
	rh := sha256.Sum256([]byte(refresh))
	_, err := s.db.Exec(r.Context(), `INSERT INTO sessions(id,user_id,device_id,token_hash,refresh_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), uid, did, h[:], rh[:], time.Now().Add(30*24*time.Hour))
	if err != nil {
		write(w, 500, nil)
		return
	}
	write(w, 200, authResponse{AccessToken: access, RefreshToken: refresh, UserID: uid, DeviceID: did})
}
func (s *server) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decode(w, r, &in) {
		return
	}
	var uid, did uuid.UUID
	var id uuid.UUID
	h := sha256.Sum256([]byte(in.RefreshToken))
	err := s.db.QueryRow(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE refresh_hash=$1 AND revoked_at IS NULL AND expires_at>now() AND EXISTS(SELECT 1 FROM devices WHERE devices.id=sessions.device_id AND devices.status='active') RETURNING id,user_id,device_id`, h[:]).Scan(&id, &uid, &did)
	if err != nil {
		write(w, 401, map[string]any{"error": "invalid session"})
		return
	}
	s.issue(w, r, uid, did)
}
func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		h := sha256.Sum256([]byte(v))
		var uid, did uuid.UUID
		if v == "" || s.db.QueryRow(r.Context(), `SELECT s.user_id,s.device_id FROM sessions s JOIN devices d ON d.id=s.device_id WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND d.status='active'`, h[:]).Scan(&uid, &did) != nil {
			write(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		ctx := context.WithValue(r.Context(), userKey{}, uid)
		ctx = context.WithValue(ctx, deviceKey{}, did)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type userKey struct{}
type deviceKey struct{}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	var login, email string
	var verified bool
	if err := s.db.QueryRow(r.Context(), `SELECT login,email,email_verified FROM users WHERE id=$1`, r.Context().Value(userKey{})).Scan(&login, &email, &verified); err != nil {
		write(w, 503, nil)
		return
	}
	write(w, 200, map[string]any{"userId": r.Context().Value(userKey{}), "deviceId": r.Context().Value(deviceKey{}), "login": login, "email": email, "emailVerified": verified})
}
func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	v := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	h := sha256.Sum256([]byte(v))
	_, _ = s.db.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE token_hash=$1`, h[:])
	w.WriteHeader(http.StatusNoContent)
}
func (s *server) devices(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	rows, err := s.db.Query(r.Context(), `SELECT id,name,platform,app_version,status,last_seen_at,created_at FROM devices WHERE user_id=$1 ORDER BY created_at`, uid)
	if err != nil {
		write(w, 500, nil)
		return
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var name, platform, version, status string
		var seen, created time.Time
		if err = rows.Scan(&id, &name, &platform, &version, &status, &seen, &created); err != nil {
			write(w, 500, nil)
			return
		}
		result = append(result, map[string]any{"id": id, "name": name, "platform": platform, "appVersion": version, "status": status, "lastSeenAt": seen, "createdAt": created, "current": id == r.Context().Value(deviceKey{}).(uuid.UUID)})
	}
	write(w, 200, result)
}
func (s *server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		write(w, 400, map[string]any{"error": "invalid device"})
		return
	}
	if _, err = s.db.Exec(r.Context(), `UPDATE devices SET status='revoked' WHERE id=$1 AND user_id=$2`, id, uid); err != nil {
		write(w, 500, nil)
		return
	}
	_, _ = s.db.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE device_id=$1 AND user_id=$2`, id, uid)
	w.WriteHeader(http.StatusNoContent)
}
func (s *server) push(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Events []event `json:"events"`
	}
	if !decode(w, r, &in) || len(in.Events) > 100 {
		write(w, 413, map[string]any{"error": "batch too large"})
		return
	}
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	did := r.Context().Value(deviceKey{}).(uuid.UUID)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 500, nil)
		return
	}
	defer tx.Rollback(r.Context())
	acks := make([]uuid.UUID, 0, len(in.Events))
	for _, e := range in.Events {
		if !validSyncEvent(e) {
			write(w, 422, map[string]any{"error": "invalid event"})
			return
		}
		// Serialize mutations for the account, including import checks.
		if _, err = tx.Exec(r.Context(), `SELECT id FROM users WHERE id=$1 FOR UPDATE`, uid); err != nil {
			write(w, 500, nil)
			return
		}
		if e.Operation == "import" {
			var exists bool
			if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM favorite_state WHERE user_id=$1 AND service=$2 AND track_id=$3)`, uid, e.Service, e.TrackID).Scan(&exists); err != nil {
				write(w, 500, nil)
				return
			}
			if exists {
				acks = append(acks, e.EventID)
				continue
			}
			e.Operation = "add"
		}
		result, err := tx.Exec(r.Context(), `INSERT INTO sync_events(event_id,user_id,device_id,entity_type,service,track_id,operation,payload) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(user_id,event_id) DO NOTHING`, e.EventID, uid, did, e.EntityType, e.Service, e.TrackID, e.Operation, e.Payload)
		if err != nil {
			write(w, 500, nil)
			return
		}
		if result.RowsAffected() == 0 {
			acks = append(acks, e.EventID)
			continue
		}
		var seq int64
		err = tx.QueryRow(r.Context(), `SELECT server_sequence FROM sync_events WHERE user_id=$1 AND event_id=$2`, uid, e.EventID).Scan(&seq)
		if err != nil {
			write(w, 500, nil)
			return
		}
		if e.EntityType == "favorite" {
			_, err = tx.Exec(r.Context(), `INSERT INTO favorite_state(user_id,service,track_id,deleted,payload,server_sequence) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(user_id,service,track_id) DO UPDATE SET deleted=excluded.deleted,payload=excluded.payload,server_sequence=excluded.server_sequence WHERE favorite_state.server_sequence < excluded.server_sequence`, uid, e.Service, e.TrackID, e.Operation == "remove", e.Payload, seq)
		} else {
			_, err = tx.Exec(r.Context(), `INSERT INTO cloud_entity_state(user_id,entity_type,entity_key,deleted,payload,server_sequence) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(user_id,entity_type,entity_key) DO UPDATE SET deleted=excluded.deleted,payload=excluded.payload,server_sequence=excluded.server_sequence WHERE cloud_entity_state.server_sequence<excluded.server_sequence`, uid, e.EntityType, e.TrackID, e.Operation == "remove", e.Payload, seq)
		}
		if err != nil {
			write(w, 500, nil)
			return
		}
		acks = append(acks, e.EventID)
	}
	if err = tx.Commit(r.Context()); err != nil {
		write(w, 500, nil)
		return
	}
	write(w, 200, map[string]any{"acked": acks})
}
func (s *server) pull(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	var cursor int64
	_, _ = fmt.Sscan(r.URL.Query().Get("cursor"), &cursor)
	extended, history := syncSelection(r)
	rows, err := s.db.Query(r.Context(), `SELECT event_id,entity_type,service,track_id,operation,payload,server_sequence FROM sync_events WHERE user_id=$1 AND server_sequence>$2 AND (entity_type='favorite' OR ($3 AND (entity_type<>'history' OR $4))) ORDER BY server_sequence LIMIT 100`, uid, cursor, extended, history)
	if err != nil {
		write(w, 500, nil)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var next = cursor
	for rows.Next() {
		var id uuid.UUID
		var typ, svc, tid, op string
		var payload []byte
		var seq int64
		if err = rows.Scan(&id, &typ, &svc, &tid, &op, &payload, &seq); err != nil {
			write(w, 500, nil)
			return
		}
		out = append(out, map[string]any{"eventId": id, "entityType": typ, "service": svc, "trackId": tid, "operation": op, "payload": json.RawMessage(payload), "serverSequence": seq})
		if seq > next {
			next = seq
		}
	}
	if rows.Err() != nil {
		write(w, 500, nil)
		return
	}
	write(w, 200, map[string]any{"events": out, "nextCursor": next, "hasMore": len(out) == 100})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.ContentLength > 1<<20 {
		write(w, 413, map[string]any{"error": "request too large"})
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if decoder.Decode(v) != nil {
		write(w, 400, map[string]any{"error": "invalid json"})
		return false
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		write(w, 400, map[string]any{"error": "invalid json"})
		return false
	}
	return true
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}
func hashPassword(p string) (string, error) {
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		return "", e
	}
	return "$argon2id$v=19$m=65536,t=2,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(p), salt, 2, 64*1024, 1, 32)), nil
}
func verify(stored, p string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 {
		return false
	}
	salt, e := base64.RawStdEncoding.DecodeString(parts[4])
	if e != nil {
		return false
	}
	got, e := base64.RawStdEncoding.DecodeString(parts[5])
	if e != nil {
		return false
	}
	expected := argon2.IDKey([]byte(p), salt, 2, 64*1024, 1, 32)
	return subtle.ConstantTimeCompare(got, expected) == 1
}

func (s *server) routes() http.Handler {
	r := chi.NewRouter()
	r.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) { write(w, 200, map[string]any{"ok": true}) })
	r.Get("/health/ready", s.ready)
	r.Route("/api/v1", func(r chi.Router) {
		r.With(authLimits).Post("/auth/register", s.register)
		r.With(authLimits).Post("/auth/login", s.login)
		r.With(authLimits).Post("/auth/refresh", s.refresh)
		r.With(authLimits).Post("/auth/recovery/request", s.requestRecovery)
		r.With(authLimits).Post("/auth/recovery/confirm", s.confirmRecovery)
		r.With(s.auth, authLimits).Post("/account/email/request", s.requestEmailVerification)
		r.With(s.auth, authLimits).Post("/account/email/confirm", s.confirmEmail)
		r.With(s.auth, authLimits).Post("/account/password", s.changePassword)
		r.With(s.auth).Get("/account", s.account)
		r.With(s.auth).Get("/devices", s.devices)
		r.With(s.auth).Delete("/devices/{id}", s.revokeDevice)
		r.With(s.auth).Patch("/devices/{id}", s.renameDevice)
		r.With(s.auth).Post("/auth/logout", s.logout)
		r.With(s.auth).Post("/sync/push", s.push)
		r.With(s.auth).Get("/sync/pull", s.pull)
		r.With(s.auth).Get("/sync/wait", s.waitSync)
		r.Route("/connect", func(r chi.Router) {
			r.Use(s.auth, playerLimits)
			r.Post("/heartbeat", s.heartbeat)
			r.Get("/players", s.players)
			r.Post("/commands", s.createPlayerCommand)
			r.Get("/commands", s.pollPlayerCommands)
			r.Get("/commands/{id}", s.playerCommandStatus)
			r.Post("/commands/{id}/ack", s.ackPlayerCommand)
		})
	})
	return r
}
