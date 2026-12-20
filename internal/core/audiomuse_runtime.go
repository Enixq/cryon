package core

import (
	"context"
	"time"

	"Cryon2/internal/logging"
	"Cryon2/internal/services/audiomuse"
)

func (a *App) ensureAudioMuseRuntime(baseURL string) {
	ctx, cancel := context.WithTimeout(context.Background(), 95*time.Second)
	defer cancel()
	ready, err := audiomuse.EnsureLocalRuntime(ctx, baseURL)
	if err != nil {
		logging.L().Warn("AudioMuse runtime не запустился автоматически", "err", err)
		return
	}
	if ready && a.platform != nil {
		a.platform.Emit("integrations:changed")
	}
}
