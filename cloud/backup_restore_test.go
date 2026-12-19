package main

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Uses only the explicitly supplied local test PostgreSQL. Never production.
func TestBackupRestoreAndRepeatedMigrations(t *testing.T) {
	bin := os.Getenv("CRYON_TEST_PG_BIN")
	if bin == "" {
		t.Skip("CRYON_TEST_PG_BIN not set")
	}
	dsn := os.Getenv("CRYON_TEST_DATABASE_URL")
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Hostname() != "127.0.0.1" {
		t.Skip("restore test requires an explicit loopback PostgreSQL")
	}
	ctx := context.Background()
	db := testCloudDatabase(t)
	s := &server{db: db}
	h := s.routes()
	a := cloudRegister(t, h, "backupowner", nil)
	if _, err = db.Exec(ctx, `INSERT INTO cloud_entity_state(user_id,entity_type,entity_key,deleted,payload,server_sequence) VALUES($1,'playlist','backup',true,'{}',1)`, a.UserID); err != nil {
		t.Fatal(err)
	}
	var schema string
	if err = db.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	destination := "cryon_restore_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err = admin.Exec(ctx, `CREATE DATABASE `+destination); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, `DROP DATABASE `+destination+` WITH (FORCE)`); err != nil {
			t.Error(err)
		}
	}()
	restoredURL := *parsed
	restoredURL.Path = "/" + destination
	dump := filepath.Join(t.TempDir(), "cloud.dump")
	run := func(tool string, args ...string) {
		t.Helper()
		name := filepath.Join(bin, tool)
		if _, err := os.Stat(name + ".exe"); err == nil {
			name += ".exe"
		}
		if output, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s failed: %v (%d bytes diagnostics)", tool, err, len(output))
		}
	}
	run("pg_dump", "--dbname", dsn, "--schema", schema, "--format=custom", "--no-owner", "--no-acl", "--file", dump)
	run("pg_restore", "--dbname", restoredURL.String(), "--no-owner", "--no-acl", "--exit-on-error", dump)
	cfg, err := pgxpool.ParseConfig(restoredURL.String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	restored, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	for i := 0; i < 2; i++ {
		if _, err = restored.Exec(ctx, initialSchema+connectSchema+accountSchema+extendedSchema); err != nil {
			t.Fatal("migration replay", err)
		}
	}
	var count int
	if err = restored.QueryRow(ctx, `SELECT COUNT(*) FROM cloud_entity_state WHERE user_id=$1 AND deleted=true`, a.UserID).Scan(&count); err != nil || count != 1 {
		t.Fatal("restored tombstone missing", err)
	}
	if err = restored.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE user_id=$1 AND revoked_at IS NULL`, a.UserID).Scan(&count); err != nil || count != 1 {
		t.Fatal("restored session missing", err)
	}
}
