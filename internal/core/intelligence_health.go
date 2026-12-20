package core

import (
	"context"
	"errors"
	"time"

	"Cryon2/internal/services/audiomuse"
)

type AudioMuseDiagnostics struct {
	Configured   bool                    `json:"configured"`
	Reachable    bool                    `json:"reachable"`
	Health       bool                    `json:"health"`
	OpenAPI      bool                    `json:"openapi"`
	State        string                  `json:"state"`
	Message      string                  `json:"message"`
	Capabilities *audiomuse.Capabilities `json:"capabilities,omitempty"`
}

type IntelligenceDiagnostics struct {
	CheckedAt string               `json:"checkedAt"`
	DJ        DJStatus             `json:"dj"`
	Sources   []SourceStatus       `json:"sources"`
	AudioMuse AudioMuseDiagnostics `json:"audioMuse"`
}

func (a *App) IntelligenceDiagnostics(ctx context.Context) IntelligenceDiagnostics {
	if ctx == nil {
		ctx = context.Background()
	}
	result := IntelligenceDiagnostics{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		DJ:        a.IntelligenceStatus(),
		Sources:   a.ListSourceStatus(),
		AudioMuse: AudioMuseDiagnostics{State: "not_configured", Message: "AudioMuse не настроен. Cryon продолжает работать на локальном движке и доступных источниках."},
	}
	if a.audioMuse == nil || !a.audioMuse.Available() {
		return result
	}

	result.AudioMuse.Configured = true
	checkCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	caps, discoverErr := a.audioMuse.Discover(checkCtx)
	if discoverErr == nil {
		result.AudioMuse.OpenAPI = caps.OpenAPIURL != ""
		result.AudioMuse.Reachable = true
		result.AudioMuse.Capabilities = &caps
	}
	healthErr := a.audioMuse.Health(checkCtx)
	if healthErr == nil {
		result.AudioMuse.Health = true
		result.AudioMuse.Reachable = true
	}
	if errors.Is(discoverErr, audiomuse.ErrSetupRequired) || errors.Is(healthErr, audiomuse.ErrSetupRequired) {
		result.AudioMuse.State = "limited"
		result.AudioMuse.Reachable = true
		if discoverErr != nil {
			result.AudioMuse.Message = discoverErr.Error()
		} else {
			result.AudioMuse.Message = healthErr.Error()
		}
		return result
	}
	if !result.AudioMuse.Reachable {
		result.AudioMuse.State = "error"
		if discoverErr != nil {
			result.AudioMuse.Message = discoverErr.Error()
		} else {
			result.AudioMuse.Message = "AudioMuse не ответил на проверку доступности"
		}
		return result
	}

	result.AudioMuse.State = "ready"
	switch {
	case result.AudioMuse.OpenAPI && result.AudioMuse.Health:
		result.AudioMuse.Message = "AudioMuse доступен. OpenAPI и health отвечают."
	case result.AudioMuse.OpenAPI:
		result.AudioMuse.Message = "OpenAPI AudioMuse доступен. Endpoint health не заявлен или не отвечает."
	default:
		result.AudioMuse.Message = "AudioMuse API доступен. Сервис работает без отдельного OpenAPI-файла."
	}
	return result
}
