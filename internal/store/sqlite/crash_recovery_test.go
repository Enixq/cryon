package sqlite

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSQLiteCrashWriter runs only as an isolated child of the recovery test.
func TestSQLiteCrashWriter(t *testing.T) {
	path := os.Getenv("CRYON_CRASH_TEST_DB")
	if path == "" {
		t.Skip("isolated crash child only")
	}
	s := openTestStore(t, path)
	ctx := context.Background()
	if err := s.SettingSet(ctx, "committed.child", "saved"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA cache_size=8"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("CREATE TABLE crash_uncommitted(value TEXT)"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1500; i++ {
		if _, err = tx.Exec("INSERT INTO crash_uncommitted(value) VALUES(?)", strings.Repeat("x", 4096)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path+".ready", []byte("uncommitted transaction has spilled to disk"), 0600); err != nil {
		t.Fatal(err)
	}
	// The parent terminates this process; intentionally do not commit/close.
	select {}
}

func TestCommittedLibrarySurvivesProcessKillDuringTransaction(t *testing.T) {
	if os.Getenv("CRYON_CRASH_TEST_DB") != "" {
		t.Skip("parent only")
	}
	path := filepath.Join(t.TempDir(), "crash.db")
	s := openTestStore(t, path)
	if err := s.SettingSet(context.Background(), "durable", "keep-me"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestSQLiteCrashWriter$", "-test.timeout=2m")
	child.Env = append(os.Environ(), "CRYON_CRASH_TEST_DB="+path)
	log, err := os.Create(path + ".child-log")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	child.Stdout, child.Stderr = log, log
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err := os.Stat(path + ".ready"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			b, _ := os.ReadFile(path + ".child-log")
			t.Fatalf("child never reached the transaction: %s", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"durable": "keep-me", "committed.child": "saved"} {
		got, found, err := s.SettingGet(context.Background(), key)
		if err != nil || !found || got != want {
			t.Fatalf("%s lost: %q %v %v", key, got, found, err)
		}
	}
	var integrity string
	if err := s.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %q %v", integrity, err)
	}
	var tables int
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='crash_uncommitted'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("partial transaction retained: %d %v", tables, err)
	}
	t.Log("forced process termination, committed data retained, uncommitted 6 MiB transaction rolled back, integrity OK")
}

func TestCorruptDatabaseIsReportedWithoutOverwritingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.db")
	original := []byte(fmt.Sprintf("damaged-sqlite-fixture-%s", strings.Repeat("x", 4096)))
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	s := OpenPath(path)
	if err := s.Init(context.Background()); err == nil {
		t.Fatal("corruption must be reported")
	}
	if s.db != nil {
		t.Fatal("failed initialization retained the database connection")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != string(original) {
		t.Fatal("failed initialization modified the corrupt file")
	}
}
