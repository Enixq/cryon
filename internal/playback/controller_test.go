package playback

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFailedReplacementDoesNotExposePreviousTrack(t *testing.T) {
	c := &Controller{backend: BackendMPV, mpvPath: filepath.Join(t.TempDir(), "missing-mpv"), state: "playing", trackID: "old"}
	if err := c.Play("replacement", "https://example.test/stream"); err == nil {
		t.Fatal("expected process start failure")
	}
	status := c.Status()
	if status.TrackID != "" || status.State != "idle" {
		t.Fatalf("stopped track still exposed after failed replacement: %+v", status)
	}
}

func TestControllersUseIndependentIPCPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mpv")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	first, second := New(path), New(path)
	if first.ipcPath == second.ipcPath || first.ipcPath == "" {
		t.Fatal("independent players share an IPC endpoint")
	}
}
