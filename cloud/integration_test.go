package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os"
	"testing"
)

func TestAccountsSyncTombstonesAndReplay(t *testing.T) {
	dsn := os.Getenv("CRYON_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CRYON_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "cryon_test_" + uuid.NewString()[:8]
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, initialSchema+connectSchema+accountSchema+extendedSchema); err != nil {
		t.Fatal(err)
	}
	s := &server{db: db}
	r := chi.NewRouter()
	r.Post("/register", s.register)
	r.Post("/refresh", s.refresh)
	r.Post("/login", s.login)
	r.With(s.auth).Delete("/devices/{id}", s.revokeDevice)
	r.With(s.auth).Post("/push", s.push)
	r.With(s.auth).Get("/pull", s.pull)
	r.With(s.auth).Post("/logout", s.logout)
	call := func(method, path, token string, in any, out any) int {
		t.Helper()
		body, _ := json.Marshal(in)
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if out != nil && rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code
	}
	register := func(login string) authResponse {
		var out authResponse
		if status := call("POST", "/register", "", credentials{Login: login, Email: login + "@example.com", Password: "test-password", Device: login}, &out); status != 200 {
			t.Fatal("register", status)
		}
		return out
	}
	a, b := register("user-a"), register("user-b")
	var second authResponse
	if code := call("POST", "/login", "", credentials{Login: "user-a", Password: "test-password", Device: "second-device"}, &second); code != 200 {
		t.Fatal("second device login", code)
	}
	if second.UserID != a.UserID || second.DeviceID == a.DeviceID {
		t.Fatal("incorrect device identity")
	}

	push := func(token string, e event) {
		if code := call("POST", "/push", token, map[string]any{"events": []event{e}}, nil); code != 200 {
			t.Fatal("push", code)
		}
	}
	add := event{EventID: uuid.New(), EntityType: "favorite", Service: "youtube", TrackID: "track", Operation: "add", Payload: json.RawMessage(`{"title":"track"}`)}
	push(a.AccessToken, add)
	var secondPull struct {
		Events []event `json:"events"`
	}
	if code := call("GET", "/pull", second.AccessToken, nil, &secondPull); code != 200 || len(secondPull.Events) != 1 {
		t.Fatal("second device did not receive favorite", code, secondPull)
	}

	remove := add
	remove.EventID = uuid.New()
	remove.Operation = "remove"
	push(a.AccessToken, remove)
	push(a.AccessToken, add)
	imported := add
	imported.EventID = uuid.New()
	imported.Operation = "import"
	push(a.AccessToken, imported)
	var deleted bool
	if err = db.QueryRow(ctx, `SELECT deleted FROM favorite_state WHERE user_id=$1 AND track_id='track'`, a.UserID).Scan(&deleted); err != nil || !deleted {
		t.Fatal("tombstone resurrected", err)
	}
	var bPull struct {
		Events []event `json:"events"`
	}
	if code := call("GET", "/pull", b.AccessToken, nil, &bPull); code != 200 || len(bPull.Events) != 0 {
		t.Fatal("account data leaked", code, bPull)
	}
	if code := call("DELETE", "/devices/"+second.DeviceID.String(), b.AccessToken, nil, nil); code != 204 {
		t.Fatal("foreign revoke response", code)
	}
	if code := call("GET", "/pull", second.AccessToken, nil, nil); code != 200 {
		t.Fatal("foreign user revoked device", code)
	}
	if code := call("DELETE", "/devices/"+second.DeviceID.String(), a.AccessToken, nil, nil); code != 204 {
		t.Fatal("revoke", code)
	}
	if code := call("GET", "/pull", second.AccessToken, nil, nil); code != 401 {
		t.Fatal("revoked device still active", code)
	}
	if code := call("POST", "/refresh", "", map[string]string{"refreshToken": second.RefreshToken}, nil); code != 401 {
		t.Fatal("revoked device refreshed", code)
	}
	var refreshed authResponse
	if code := call("POST", "/refresh", "", map[string]string{"refreshToken": a.RefreshToken}, &refreshed); code != 200 {
		t.Fatal("refresh", code)
	}
	if code := call("POST", "/refresh", "", map[string]string{"refreshToken": a.RefreshToken}, nil); code != 401 {
		t.Fatal("refresh replay accepted", code)
	}
	if code := call("GET", "/pull", a.AccessToken, nil, nil); code != 401 {
		t.Fatal("old access survived rotation", code)
	}
	if code := call("POST", "/logout", refreshed.AccessToken, nil, nil); code != 204 {
		t.Fatal("logout", code)
	}
	if code := call("GET", "/pull", refreshed.AccessToken, nil, nil); code != 401 {
		t.Fatal("logout did not revoke", code)
	}
}
