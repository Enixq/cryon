package core

import (
	"Cryon2/internal/services/audiomuse"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type IntegrationCheck struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Configured bool   `json:"configured"`
	Reachable  bool   `json:"reachable"`
	Active     bool   `json:"active"`
	Message    string `json:"message"`
	Detail     string `json:"detail,omitempty"`
}

type IntegrationDiagnostics struct {
	CheckedAt    string             `json:"checkedAt"`
	API          IntegrationCheck   `json:"api"`
	Integrations []IntegrationCheck `json:"integrations"`
	Sources      []SourceStatus     `json:"sources"`
}

func (a *App) integrationDiagnostics(ctx context.Context) IntegrationDiagnostics {
	if ctx == nil {
		ctx = context.Background()
	}
	checkCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	apiCheck := IntegrationCheck{
		ID:         "cryon-api",
		Name:       "Cryon API и локальное хранилище",
		State:      "ready",
		Configured: true,
		Reachable:  true,
		Active:     true,
		Message:    "Локальный движок отвечает, библиотека открыта.",
	}
	if a.startupError != "" {
		apiCheck.State = "error"
		apiCheck.Reachable = false
		apiCheck.Message = "Локальное хранилище не открылось."
		apiCheck.Detail = a.startupError
	}

	checks := []IntegrationCheck{
		{
			ID:         "recommendations",
			Name:       "Рекомендации и бесключевой граф",
			State:      "ready",
			Configured: a.reco != nil,
			Reachable:  a.reco != nil,
			Active:     a.reco != nil,
			Message:    "Локальная история и бесключевой граф рекомендаций подключены.",
		},
		{
			ID:         "local-audio",
			Name:       "Встроенный анализ потоков",
			State:      "ready",
			Configured: a.player != nil,
			Reachable:  a.player != nil,
			Active:     a.player != nil,
			Message:    "Локальные признаки строятся после нескольких секунд потока через mpv на Windows или Media3 на Android.",
		},
		a.audioMuseCheck(checkCtx),
		a.listenBrainzCheck(checkCtx),
		a.musicBrainzCheck(checkCtx),
		a.lastFMCheck(checkCtx),
	}

	var wg sync.WaitGroup
	for index := range checks {
		if checks[index].State == "checking" && (checks[index].ID == "audiomuse" || checks[index].ID == "listenbrainz" || checks[index].ID == "musicbrainz" || checks[index].ID == "lastfm") {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				checks[index] = a.runIntegrationCheck(checkCtx, checks[index])
			}(index)
		}
	}
	wg.Wait()

	return IntegrationDiagnostics{
		CheckedAt:    time.Now().UTC().Format(time.RFC3339),
		API:          apiCheck,
		Integrations: checks,
		Sources:      a.ListSourceStatus(),
	}
}

func (a *App) audioMuseCheck(_ context.Context) IntegrationCheck {
	if a.audioMuse == nil || !a.audioMuse.Available() {
		return IntegrationCheck{ID: "audiomuse", Name: "AudioMuse", State: "not_configured", Message: "Не настроено. AudioMuse не используется в текущем запуске."}
	}
	return IntegrationCheck{ID: "audiomuse", Name: "AudioMuse", State: "checking", Configured: true, Active: true, Message: "Проверяется health и OpenAPI."}
}

func (a *App) listenBrainzCheck(_ context.Context) IntegrationCheck {
	if a.listenBrainz == nil || !a.listenBrainz.Available() {
		return IntegrationCheck{ID: "listenbrainz", Name: "ListenBrainz", State: "not_configured", Message: "Не настроено. ListenBrainz не используется."}
	}
	message := "Проверяется публичный API ListenBrainz."
	active := false
	if a.listenBrainz.HasCredentials() {
		message = "Проверяется API и персональные рекомендации ListenBrainz."
		active = true
	}
	return IntegrationCheck{ID: "listenbrainz", Name: "ListenBrainz", State: "checking", Configured: true, Active: active, Message: message}
}

func (a *App) musicBrainzCheck(_ context.Context) IntegrationCheck {
	if a.musicBrainz == nil || !a.musicBrainz.Available() {
		return IntegrationCheck{ID: "musicbrainz", Name: "MusicBrainz", State: "not_configured", Message: "Не настроено. Обогащение метаданных не используется."}
	}
	message := "Доступен для обогащения метаданных."
	if !a.cfg.MusicBrainzAutoEnrich {
		message = "Доступен, но автоматическое обогащение метаданных выключено."
	}
	return IntegrationCheck{ID: "musicbrainz", Name: "MusicBrainz", State: "checking", Configured: true, Active: a.cfg.MusicBrainzAutoEnrich, Message: message}
}

func (a *App) lastFMCheck(_ context.Context) IntegrationCheck {
	if a.lastFM == nil || !a.lastFM.Available() {
		return IntegrationCheck{ID: "lastfm", Name: "Last.fm", State: "not_configured", Message: "API-ключ не задан. Рекомендации работают через бесключевой граф."}
	}
	return IntegrationCheck{ID: "lastfm", Name: "Last.fm", State: "checking", Configured: true, Active: true, Message: "Проверяется API рекомендаций."}
}

func (a *App) runIntegrationCheck(ctx context.Context, check IntegrationCheck) IntegrationCheck {
	var err error
	switch check.ID {
	case "audiomuse":
		capabilities, discoverErr := a.audioMuse.Discover(ctx)
		healthErr := a.audioMuse.Health(ctx)
		if discoverErr == nil {
			if capabilities.OpenAPIURL != "" {
				check.Detail = fmt.Sprintf("OpenAPI доступен, features=%t, similar=%t, health=%t", capabilities.HasFeatures, capabilities.HasSimilar, capabilities.HasHealth)
			} else {
				check.Detail = fmt.Sprintf("API доступен без OpenAPI-файла, features=%t, similar=%t, health=%t", capabilities.HasFeatures, capabilities.HasSimilar, capabilities.HasHealth)
			}
			if !capabilities.HasHealth {
				check.State = "ready"
				check.Reachable = true
				check.Message = "Сервис отвечает через API. Отдельный health endpoint не заявлен."
				return check
			}
			if healthErr == nil {
				check.State = "ready"
				check.Reachable = true
				return check
			}
			err = healthErr
		} else if errors.Is(discoverErr, audiomuse.ErrSetupRequired) || errors.Is(healthErr, audiomuse.ErrSetupRequired) {
			check.State = "limited"
			check.Reachable = true
			check.Message = "AudioMuse запущен, но первичная настройка не завершена."
			if discoverErr != nil {
				check.Detail = discoverErr.Error()
			} else {
				check.Detail = healthErr.Error()
			}
			return check
		} else if healthErr == nil {
			check.State = "ready"
			check.Reachable = true
			check.Message = "Сервис отвечает через API. Отдельный OpenAPI-файл не используется."
			if discoverErr != nil {
				check.Detail = discoverErr.Error()
			}
			return check
		} else {
			err = discoverErr
		}
	case "listenbrainz":
		err = a.listenBrainz.Health(ctx)
	case "musicbrainz":
		err = a.musicBrainz.Health(ctx)
	case "lastfm":
		err = a.lastFM.Health(ctx)
	}
	if err != nil {
		check.State = "error"
		check.Reachable = false
		check.Message = "Сервис не ответил на проверочный запрос."
		check.Detail = strings.TrimSpace(err.Error())
		if isTemporaryIntegrationError(err) {
			check.State = "limited"
			check.Message = "Сервис временно занят или ограничил запрос. Повторите проверку через несколько секунд."
		}
		return check
	}
	if check.ID == "listenbrainz" && !a.listenBrainz.HasCredentials() {
		check.State = "limited"
		check.Reachable = true
		check.Message = "Публичный API отвечает. Для персональных рекомендаций укажите имя профиля и токен."
		check.Detail = "Настройки → Рекомендации → ListenBrainz, MusicBrainz и AudioMuse"
		return check
	}
	check.State = "ready"
	check.Reachable = true
	return check
}

func isTemporaryIntegrationError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "HTTP 429") || strings.Contains(message, "HTTP 502") || strings.Contains(message, "HTTP 503") || strings.Contains(message, "HTTP 504")
}
