//go:build windows

package playback

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"Cryon2/internal/services/soundcloud"
)

func TestLiveSoundCloudDecodedAndSeekedAudio(t *testing.T) {
	if os.Getenv("CRYON_SC_IT") != "1" {
		t.Skip("explicit live SoundCloud audit only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s := soundcloud.New("")
	tracks, err := s.Search(ctx, "Jahmal TGK")
	if err != nil || len(tracks) == 0 {
		t.Fatalf("search returned no tracks: %v", err)
	}
	var stream *soundcloud.StreamInfo
	for i, track := range tracks {
		if i >= 5 {
			break
		}
		candidate, resolveErr := s.ResolveStream(ctx, track.ID)
		if resolveErr == nil && candidate.URL != "" {
			stream = candidate
			break
		}
		t.Logf("candidate %d: stream unavailable (URL and keys omitted)", i)
	}
	if stream == nil {
		t.Fatal("none of the first five public search results could resolve audio")
	}
	mpv := os.Getenv("CRYON_MPV_PATH")
	if mpv == "" {
		mpv = findMPV("")
	}
	for _, position := range []int{5, 35} {
		output := filepath.Join(t.TempDir(), "decoded.wav")
		cmd := exec.CommandContext(ctx, mpv, "--no-config", "--no-video", "--force-window=no", "--ao=pcm", "--ao-pcm-file="+output,
			fmt.Sprintf("--start=%d", position), "--length=4", stream.URL)
		applyHideWindow(cmd)
		if err := cmd.Run(); err != nil {
			t.Fatalf("SoundCloud decoding at %ds failed: %v (remote URL omitted)", position, err)
		}
		pcm, err := readPCM16(output)
		if err != nil {
			t.Fatal(err)
		}
		peak, rms := analyzePCM(pcm)
		if len(pcm) == 0 || peak < .01 || rms < .0005 {
			t.Fatalf("no decoded music after seek: samples=%d peak=%g rms=%g", len(pcm), peak, rms)
		}
		t.Logf("real SoundCloud %s at %ds: samples=%d peak=%.4f rms=%.6f", stream.Protocol, position, len(pcm), peak, rms)
	}
}
