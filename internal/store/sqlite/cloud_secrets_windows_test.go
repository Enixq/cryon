package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudSecretsEncryptedAndProfileBound(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "profile-a.db")
	s := OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveCloudSession(ctx, "https://example.com", "A", "secret-access", "secret-refresh"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cloud.accessToken", "cloud.refreshToken"} {
		var raw string
		if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(raw, "sealed:v1:") || strings.Contains(raw, "secret-") {
			t.Fatal("unprotected token")
		}
		value, ok, err := s.SettingGet(ctx, key)
		if err != nil || !ok || !strings.HasPrefix(value, "secret-") {
			t.Fatal("decrypt", err)
		}
		other := OpenPath(filepath.Join(t.TempDir(), "profile-b.db"))
		if err := other.Init(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := other.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,0)`, key, raw); err != nil {
			t.Fatal(err)
		}
		if _, _, err := other.SettingGet(ctx, key); err == nil {
			t.Fatal("credential decrypted in another profile")
		}
		other.Close()
	}
	if err := s.ClearCloudSession(ctx); err != nil {
		t.Fatal(err)
	}
	value, _, err := s.SettingGet(ctx, "cloud.accessToken")
	if err != nil || value != "" {
		t.Fatal("logout retained secret", err)
	}
}
func TestCloudPlaintextMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "db")
	s := OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES('cloud.accessToken','legacy-access',0)`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = OpenPath(path)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	value, _, err := s.SettingGet(ctx, "cloud.accessToken")
	if err != nil || value != "legacy-access" {
		t.Fatal(value, err)
	}
	var raw string
	s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='cloud.accessToken'`).Scan(&raw)
	if !strings.HasPrefix(raw, "sealed:v1:") {
		t.Fatal("migration left plaintext")
	}
}
