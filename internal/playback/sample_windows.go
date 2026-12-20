//go:build windows

package playback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// CaptureWAV decodes a short prefix of a stream through the same mpv binary
// used for playback. The returned bytes are a standard 16-bit PCM WAV file.
func (c *Controller) CaptureWAV(ctx context.Context, streamURL string, seconds int) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !c.Available() {
		return nil, errors.New("mpv unavailable")
	}
	if streamURL == "" {
		return nil, errors.New("empty stream URL")
	}
	if seconds < 3 {
		seconds = 3
	}
	if seconds > 15 {
		seconds = 15
	}
	c.mu.Lock()
	path := c.mpvPath
	c.mu.Unlock()
	if path == "" {
		return nil, errors.New("mpv unavailable")
	}
	file, err := os.CreateTemp("", "cryon-audio-analysis-*.wav")
	if err != nil {
		return nil, err
	}
	output := file.Name()
	_ = file.Close()
	defer os.Remove(output)
	command := exec.CommandContext(ctx, path, "--no-config", "--no-terminal", "--force-window=no", "--no-video", "--keep-open=no", "--ao=pcm", "--ao-pcm-file="+output, fmt.Sprintf("--length=%d", seconds), "--network-timeout=15", streamURL)
	applyHideWindow(command)
	command.Stdout, command.Stderr = io.Discard, io.Discard
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("mpv audio sample failed: %w", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return nil, err
	}
	if len(data) < 44 {
		return nil, errors.New("mpv returned an empty audio sample")
	}
	return data, nil
}
