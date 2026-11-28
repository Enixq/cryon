package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

type testMailer struct{ sent chan string }

func (m *testMailer) Send(_ context.Context, _ string, _ string, body string) error {
	m.sent <- body
	return nil
}

func cloudCall(t *testing.T, h http.Handler, method, path, token string, input any) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.Bytes()
}
func cloudRegister(t *testing.T, h http.Handler, name string, install *uuid.UUID) authResponse {
	t.Helper()
	code, data := cloudCall(t, h, "POST", "/api/v1/auth/register", "", credentials{Login: name, Email: name + "@example.com", Password: "password1", Device: "Player", InstallationID: install})
	if code != 200 {
		t.Fatalf("register: %d", code)
	}
	var out authResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAccountAccessVerificationRecoveryAndStableDevices(t *testing.T) {
	db := testCloudDatabase(t)
	mail := &testMailer{sent: make(chan string, 10)}
	s := &server{db: db, mailer: mail}
	h := s.routes()
	defer func() {
		if s.mailCancel != nil {
			s.mailCancel()
		}
	}()
	installation := uuid.New()
	a := cloudRegister(t, h, "access", &installation)
	b := cloudRegister(t, h, "otheraccess", nil)
	call := func(method, path, token string, input any, want int) []byte {
		t.Helper()
		code, data := cloudCall(t, h, method, path, token, input)
		if code != want {
			t.Fatalf("%s %s: %d want %d", method, path, code, want)
		}
		return data
	}
	tokenFromMail := func() string {
		t.Helper()
		select {
		case body := <-mail.sent:
			token := regexp.MustCompile(`[a-f0-9]{64}`).FindString(body)
			if token == "" {
				t.Fatal("missing action token")
			}
			return token
		case <-time.After(3 * time.Second):
			t.Fatal("mail not queued")
			return ""
		}
	}
	call("POST", "/api/v1/account/email/request", a.AccessToken, nil, 202)
	verification := tokenFromMail()
	call("POST", "/api/v1/account/email/confirm", b.AccessToken, map[string]string{"token": verification}, 400)
	call("POST", "/api/v1/account/email/confirm", a.AccessToken, map[string]string{"token": verification}, 204)
	call("POST", "/api/v1/account/email/confirm", a.AccessToken, map[string]string{"token": verification}, 400)
	data := call("GET", "/api/v1/account", a.AccessToken, nil, 200)
	if !strings.Contains(string(data), `"emailVerified":true`) {
		t.Fatal("email not verified")
	}
	login := credentials{Login: "access", Password: "password1", Device: "Changed", InstallationID: &installation}
	data = call("POST", "/api/v1/auth/login", "", login, 200)
	var again authResponse
	_ = json.Unmarshal(data, &again)
	if a.DeviceID != again.DeviceID {
		t.Fatal("login duplicated installation")
	}
	call("PATCH", "/api/v1/devices/"+a.DeviceID.String(), a.AccessToken, map[string]string{"name": "My PC"}, 204)
	call("PATCH", "/api/v1/devices/"+a.DeviceID.String(), b.AccessToken, map[string]string{"name": "Foreign"}, 404)
	known := call("POST", "/api/v1/auth/recovery/request", "", map[string]string{"email": "access@example.com"}, 202)
	unknown := call("POST", "/api/v1/auth/recovery/request", "", map[string]string{"email": "unknown@example.com"}, 202)
	if !bytes.Equal(known, unknown) {
		t.Fatal("recovery enumerates accounts")
	}
	reset := tokenFromMail()
	var rawStored string
	_ = db.QueryRow(context.Background(), `SELECT encode(token_hash,'hex') FROM account_action_tokens WHERE purpose='reset_password' ORDER BY created_at DESC LIMIT 1`).Scan(&rawStored)
	if rawStored == reset {
		t.Fatal("raw action persisted")
	}
	call("POST", "/api/v1/auth/recovery/confirm", "", map[string]string{"token": reset, "password": "new-password1"}, 204)
	call("POST", "/api/v1/auth/recovery/confirm", "", map[string]string{"token": reset, "password": "new-password2"}, 400)
	call("GET", "/api/v1/account", a.AccessToken, nil, 401)
	call("GET", "/api/v1/account", again.AccessToken, nil, 401)
	login.Password = "password1"
	call("POST", "/api/v1/auth/login", "", login, 401)
	login.Password = "new-password1"
	data = call("POST", "/api/v1/auth/login", "", login, 200)
	_ = json.Unmarshal(data, &again)
	call("POST", "/api/v1/account/password", again.AccessToken, map[string]string{"currentPassword": "wrong", "newPassword": "next-password"}, 401)
	call("POST", "/api/v1/account/password", again.AccessToken, map[string]string{"currentPassword": "new-password1", "newPassword": "next-password"}, 204)
	call("GET", "/api/v1/account", again.AccessToken, nil, 401)
}

func TestActionExpiryRateLimitAndMissingMailConfiguration(t *testing.T) {
	db := testCloudDatabase(t)
	s := &server{db: db}
	h := s.routes()
	a := cloudRegister(t, h, "mailtest", nil)
	code, data := cloudCall(t, h, "POST", "/api/v1/auth/recovery/request", "", map[string]string{"email": "mailtest@example.com"})
	if code != 202 || !bytes.Contains(data, []byte(`"deliveryAvailable":false`)) {
		t.Fatal(code)
	}
	mail := &testMailer{sent: make(chan string, 10)}
	s.mailer = mail
	for i := 0; i < 3; i++ {
		if err := s.sendAccountAction(context.Background(), a.UserID, "mailtest@example.com", "reset_password"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.sendAccountAction(context.Background(), a.UserID, "mailtest@example.com", "reset_password"); err == nil {
		t.Fatal("mail rate limit ignored")
	}
	token := regexp.MustCompile(`[a-f0-9]{64}`).FindString(<-mail.sent)
	if _, err := db.Exec(context.Background(), `UPDATE account_action_tokens SET expires_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	code, _ = cloudCall(t, h, "POST", "/api/v1/auth/recovery/confirm", "", map[string]string{"token": token, "password": "new-password"})
	if code != 400 {
		t.Fatal("expired token accepted", code)
	}
}
