package core

import (
	"context"
	"strings"
	"time"

	"Cryon2/internal/logging"
	"Cryon2/internal/services/audiomuse"
)

const bundledAudioMuseURL = "http://127.0.0.1:8000"

func (a *App) ensureBundledAudioMuse(ctx context.Context) {
	if a.store == nil || !audiomuse.LocalRuntimeAvailable() || !audiomuse.LocalBridgeAvailable() {
		return
	}
	enabled, exists, err := a.store.SettingGet(ctx, keyAudioMuseEnabled)
	if err == nil && exists && enabled == "0" {
		return
	}
	configuredURL := strings.TrimSpace(a.integrationSetting(ctx, keyAudioMuseURL, a.cfg.AudioMuseURL))
	if configuredURL != "" && configuredURL != bundledAudioMuseURL {
		return
	}

	folders, err := a.store.LocalFolderList(ctx)
	if err != nil || len(folders) == 0 || strings.TrimSpace(folders[0]) == "" {
		logging.L().Warn("AudioMuse не настроен автоматически: локальная папка музыки не найдена")
		return
	}

	setupCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	bridge, err := audiomuse.EnsureLocalBridge(setupCtx, folders[0])
	if err != nil {
		logging.L().Warn("AudioMuse Local Bridge не запустился автоматически", "err", err)
		return
	}
	if _, err := audiomuse.EnsureLocalRuntime(setupCtx, bundledAudioMuseURL); err != nil {
		logging.L().Warn("AudioMuse runtime не запустился автоматически", "err", err)
		return
	}
	client := audiomuse.New(bundledAudioMuseURL, "", "/api/track", "/api/similar_tracks")
	if err := client.ConfigureNavidrome(setupCtx, bridge.URL, bridge.Username, bridge.Password); err != nil {
		logging.L().Warn("AudioMuse не удалось автоматически подключить к Cryon", "err", err)
		return
	}

	for key, value := range map[string]string{
		keyAudioMuseEnabled:      "1",
		keyAudioMuseURL:          bundledAudioMuseURL,
		keyAudioMuseFeaturesPath: "/api/track",
		keyAudioMuseSimilarPath:  "/api/similar_tracks",
	} {
		if err := a.store.SettingSet(ctx, key, value); err != nil {
			logging.L().Warn("не удалось сохранить настройку AudioMuse", "key", key, "err", err)
			return
		}
	}
	a.restoreIntegrationSettings(ctx)
	if a.platform != nil {
		a.platform.Emit("integrations:changed")
	}
	logging.L().Info("AudioMuse подключён к Cryon Local Bridge", "folder", folders[0])
}
