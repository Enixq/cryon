//go:build windows

package playback

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveMPVSwitchLatency(t *testing.T) {
	if os.Getenv("CRYON_SWITCH_TIMING") != "1" {
		t.Skip("explicit isolated decoder timing probe")
	}
	music := os.Getenv("CRYON_SOAK_MUSIC")
	if _, err := os.Stat(music); err != nil {
		t.Fatal(err)
	}
	output, err := os.OpenFile(os.Getenv("CRYON_SWITCH_TIMING_OUTPUT"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	config := t.TempDir()
	if err := os.WriteFile(filepath.Join(config, "mpv.conf"), []byte("ao=null\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPV_HOME", config)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeFile(w, r, music)
	}))
	defer server.Close()
	c := New(os.Getenv("CRYON_MPV_PATH"))
	defer c.Shutdown()
	if err := c.SetVolume(0); err != nil {
		t.Fatal(err)
	}
	for cycle := 0; cycle < 20; cycle++ {
		kind, source := "file", music
		if cycle%2 == 1 {
			kind, source = "loopback HTTP Range", server.URL+"/music.mp3"
		}
		begin := time.Now()
		if err := c.Play(fmt.Sprintf("timing-%d", cycle), source); err != nil {
			t.Fatal(err)
		}
		for {
			state := c.Status()
			if state.State == "error" {
				t.Fatalf("cycle %d: %+v", cycle, state)
			}
			if state.PositionS > .1 {
				break
			}
			if time.Since(begin) > 20*time.Second {
				t.Fatalf("no decoded audio progress: %+v", state)
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := json.NewEncoder(output).Encode(map[string]any{
			"cycle": cycle, "source": kind, "progressBeyond100msAfterPlayMs": float64(time.Since(begin).Microseconds()) / 1000,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestLiveMPVExtendedSoak exercises the production controller and real decoder.
// It measures the Go host; the desktop WebView is a separate measurement.
func TestLiveMPVExtendedSoak(t *testing.T) {
	seconds, _ := strconv.Atoi(os.Getenv("CRYON_EXTENDED_SOAK_SECONDS"))
	if seconds < 60 || seconds > 43200 {
		t.Skip("explicit 60..43200 second audit run required")
	}
	music := os.Getenv("CRYON_SOAK_MUSIC")
	if _, err := os.Stat(music); err != nil {
		t.Fatal("provide a real compressed music file: ", err)
	}
	output := os.Getenv("CRYON_SOAK_OUTPUT")
	out, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	// Isolate mpv configuration from the user's setup and keep the audit silent.
	config := t.TempDir()
	if err := os.WriteFile(filepath.Join(config, "mpv.conf"), []byte("ao=null\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPV_HOME", config)
	var requests atomic.Int64
	var online atomic.Bool
	online.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if !online.Load() {
			http.Error(w, "isolated outage", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeFile(w, r, music)
	}))
	defer server.Close()
	c := New(os.Getenv("CRYON_MPV_PATH"))
	defer c.Shutdown()
	begin := time.Now()
	sample := func(stage string, cycle int) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		pid := 0
		c.mu.Lock()
		if c.cmd != nil {
			pid = c.cmd.Process.Pid
		}
		c.mu.Unlock()
		_ = json.NewEncoder(out).Encode(map[string]any{
			"stage": stage, "elapsedSeconds": time.Since(begin).Seconds(), "cycles": cycle,
			"heapAllocBytes": m.HeapAlloc, "heapInuseBytes": m.HeapInuse,
			"heapIdleBytes": m.HeapIdle, "heapReleasedBytes": m.HeapReleased,
			"sysBytes": m.Sys, "numGC": m.NumGC, "pauseTotalNs": m.PauseTotalNs,
			"goroutines": runtime.NumGoroutine(), "requests": requests.Load(),
			"hostPid": os.Getpid(), "mpvPid": pid,
		})
		_ = out.Sync()
	}
	sample("initial", 0)
	cycles := 0
	defer func() {
		c.Shutdown()
		sample("released-before-gc", cycles)
		runtime.GC()
		sample("released-after-gc", cycles)
	}()
	deadline := begin.Add(time.Duration(seconds) * time.Second)
	for time.Now().Before(deadline) {
		cycleStart := time.Now()
		volume := []int{0, 17, 51, 0, 83}[cycles%5]
		if err := c.SetVolume(volume); err != nil {
			t.Fatal(err)
		}
		source := music
		if cycles%2 == 1 {
			source = server.URL + "/music.mp3"
		}
		if remote := os.Getenv("CRYON_SOAK_REMOTE_URL"); remote != "" && cycles%20 == 19 {
			source = remote
		}
		if err := c.Play(fmt.Sprintf("soak-%d", cycles), source); err != nil {
			t.Fatal(err)
		}
		readyUntil := time.Now().Add(20 * time.Second)
		for {
			st := c.Status()
			if st.State == "error" {
				t.Fatalf("cycle %d: %+v", cycles, st)
			}
			if st.PositionS > 0.1 {
				break
			}
			if time.Now().After(readyUntil) {
				t.Fatalf("no decoded audio progress: %+v", st)
			}
			time.Sleep(200 * time.Millisecond)
		}
		c.mu.Lock()
		actualVolume, err := c.queryFloatLocked("volume")
		c.mu.Unlock()
		if err != nil || math.Abs(actualVolume-float64(volume)) > .1 {
			t.Fatalf("volume after replacement: got=%g want=%d err=%v", actualVolume, volume, err)
		}
		if err := c.Pause(); err != nil {
			t.Fatal(err)
		}
		if st := c.Status(); st.State != "paused" {
			t.Fatalf("pause failed: %+v", st)
		}
		if source != os.Getenv("CRYON_SOAK_REMOTE_URL") {
			if err := c.Seek(float64(1 + cycles%30)); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Resume(); err != nil {
			t.Fatal(err)
		}
		for time.Now().Before(cycleStart.Add(10*time.Second)) && time.Now().Before(deadline) {
			if st := c.Status(); st.State != "playing" || st.EOF {
				t.Fatalf("unexpected interruption: %+v", st)
			}
			time.Sleep(500 * time.Millisecond)
		}
		cycles++
		if cycles%3 == 0 {
			sample("playing", cycles)
		}
		if cycles%30 == 0 {
			// Simulated server outage is scoped to this test's server. Explicit
			// replacement after restoration verifies recovery without OS changes.
			online.Store(false)
			if err := c.Play("outage", server.URL+"/unavailable.mp3"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3500 * time.Millisecond)
			if st := c.Status(); st.State != "error" {
				t.Fatalf("server loss not detected: %+v", st)
			}
			online.Store(true)
		}
	}
	sample("completed", cycles)
	t.Logf("completed %s, %d source replacements, %d local HTTP requests", time.Since(begin), cycles, requests.Load())
}
