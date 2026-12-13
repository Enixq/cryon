//go:build windows

package playback

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLiveMPVStartsAtRequestedPosition(t *testing.T) {
	if os.Getenv("CRYON_MPV_IT") != "1" {
		t.Skip("live mpv test disabled")
	}
	mpvPath := os.Getenv("CRYON_MPV_PATH")
	if mpvPath == "" {
		t.Fatal("CRYON_MPV_PATH must point to mpv")
	}
	path := liveSilenceFile(t)
	controller := New(mpvPath)
	controller.ipcPath = fmt.Sprintf(`\\.\pipe\cryon-position-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	defer controller.Shutdown()
	if err := controller.PlayAt("test", path, 71); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		status := controller.Status()
		if status.PositionS >= 70 && status.PositionS < 80 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("mpv did not reach the requested position: %+v", controller.Status())
}

func liveSilenceFile(t *testing.T) string {
	t.Helper()
	const sampleRate = 8000
	const dataSize = sampleRate * 2 * 90
	data := make([]byte, 44+dataSize)
	copy(data[0:], "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], sampleRate)
	binary.LittleEndian.PutUint32(data[28:], sampleRate*2)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], dataSize)
	path := filepath.Join(t.TempDir(), "silence.wav")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLiveMPVVolumeSurvivesReplacementAndIndependentController(t *testing.T) {
	if os.Getenv("CRYON_MPV_IT") != "1" {
		t.Skip("live mpv test disabled")
	}
	mpvPath := os.Getenv("CRYON_MPV_PATH")
	if mpvPath == "" {
		t.Fatal("CRYON_MPV_PATH must point to mpv")
	}
	path := liveSilenceFile(t)
	first, second := New(mpvPath), New(mpvPath)
	defer first.Shutdown()
	defer second.Shutdown()
	checkVolume := func(c *Controller, want int) {
		t.Helper()
		c.mu.Lock()
		got, err := c.queryFloatLocked("volume")
		c.mu.Unlock()
		if err != nil || math.Abs(got-float64(want)) > 0.1 {
			t.Fatalf("actual mpv volume: got %g, want %d, error %v", got, want, err)
		}
	}
	for i, volume := range []int{23, 0, 51} {
		if err := first.SetVolume(volume); err != nil {
			t.Fatal(err)
		}
		if err := first.Play(fmt.Sprintf("track-%d", i), path); err != nil {
			t.Fatal(err)
		}
		checkVolume(first, volume)
	}
	if err := second.SetVolume(83); err != nil {
		t.Fatal(err)
	}
	if err := second.Play("independent-track", path); err != nil {
		t.Fatal(err)
	}
	checkVolume(first, 51)
	checkVolume(second, 83)
	if err := first.Pause(); err != nil {
		t.Fatal(err)
	}
	second.mu.Lock()
	paused, err := second.queryBoolLocked("pause")
	second.mu.Unlock()
	if err != nil || paused {
		t.Fatalf("pausing the first controller affected the second: pause=%v, error=%v", paused, err)
	}
}

func TestLiveMPVReportsKilledTransport(t *testing.T) {
	if os.Getenv("CRYON_MPV_IT") != "1" {
		t.Skip("live mpv test disabled")
	}
	c := New(os.Getenv("CRYON_MPV_PATH"))
	defer c.Shutdown()
	if err := c.Play("killed", liveSilenceFile(t)); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	err := c.cmd.Process.Kill()
	c.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if got := c.Status(); got.State != "error" || got.Message == "" {
		t.Fatalf("dead mpv must request recovery, got %+v", got)
	}
	if err := c.Play("recovered", liveSilenceFile(t)); err != nil {
		t.Fatal(err)
	}
	if got := c.Status(); got.State != "playing" || got.TrackID != "recovered" {
		t.Fatalf("replacement failed: %+v", got)
	}
}

func TestLiveMPVRapidReplacementKeepsReadableStatus(t *testing.T) {
	if os.Getenv("CRYON_MPV_STRESS") != "1" {
		t.Skip("explicit rapid replacement audit")
	}
	path := os.Getenv("CRYON_SOAK_MUSIC")
	if path == "" {
		t.Fatal("provide real compressed audio")
	}
	config := t.TempDir()
	if err := os.WriteFile(filepath.Join(config, "mpv.conf"), []byte("ao=null\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPV_HOME", config)
	c := New(os.Getenv("CRYON_MPV_PATH"))
	defer c.Shutdown()
	for i := 0; i < 250; i++ {
		if err := c.Play(fmt.Sprint(i), path); err != nil {
			t.Fatal(err)
		}
		if st := c.Status(); st.State == "error" {
			t.Fatalf("replacement %d: %+v", i, st)
		}
	}
}
