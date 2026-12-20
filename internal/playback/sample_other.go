//go:build !windows

package playback

import (
	"context"
	"errors"
)

func (c *Controller) CaptureWAV(context.Context, string, int) ([]byte, error) {
	return nil, errors.New("local stream sampling is unavailable on this platform")
}
