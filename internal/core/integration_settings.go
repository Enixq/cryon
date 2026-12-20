package core

import (
	"context"
	"fmt"
	"strings"

	"Cryon2/internal/services/audiomuse"
	"Cryon2/internal/services/listenbrainz"
	"Cryon2/internal/services/musicbrainz"
)

const (
	keyListenBrainzURL       = "listenbrainz.url"
	keyListenBrainzUser      = "listenbrainz.user"
	keyListenBrainzToken     = "listenbrainz.token"
	keyMusicBrainzURL        = "musicbrainz.url"
	keyMusicBrainzUserAgent  = "musicbrainz.userAgent"
	keyMusicBrainzAutoEnrich = "musicbrainz.autoEnrich"
	keyAudioMuseEnabled      = "audiomuse.enabled"
	keyAudioMuseURL          = "audiomuse.url"
	keyAudioMuseToken        = "audiomuse.token"
	keyAudioMuseFeaturesPath = "audiomuse.featuresPath"
	keyAudioMuseSimilarPath  = "audiomuse.similarPath"
)

type IntegrationSettings struct {
	ListenBrainzConfigured bool   `json:"listenBrainzConfigured"`
	ListenBrainzUser       string `json:"listenBrainzUser"`
	MusicBrainzAutoEnrich  bool   `json:"musicBrainzAutoEnrich"`
	MusicBrainzUserAgent   string `json:"musicBrainzUserAgent"`
	AudioMuseEnabled       bool   `json:"audioMuseEnabled"`
	AudioMuseConfigured    bool   `json:"audioMuseConfigured"`
	AudioMuseURL           string `json:"audioMuseUrl"`
	AudioMuseFeaturesPath  string `json:"audioMuseFeaturesPath"`
	AudioMuseSimilarPath   string `json:"audioMuseSimilarPath"`
}

func (a *App) integrationContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) integrationSetting(ctx context.Context, key, fallback string) string {
	if a.store == nil {
		return fallback
	}
	value, exists, err := a.store.SettingGet(ctx, key)
	if err != nil || !exists {
		return fallback
	}
	return value
}

func (a *App) restoreIntegrationSettings(ctx context.Context) {
	if a.store == nil {
		return
	}

	listenURL := a.integrationSetting(ctx, keyListenBrainzURL, a.cfg.ListenBrainzURL)
	listenUser := a.integrationSetting(ctx, keyListenBrainzUser, a.cfg.ListenBrainzUser)
	listenToken := a.integrationSetting(ctx, keyListenBrainzToken, a.cfg.ListenBrainzToken)

	musicURL := a.integrationSetting(ctx, keyMusicBrainzURL, a.cfg.MusicBrainzURL)
	musicAgent := a.integrationSetting(ctx, keyMusicBrainzUserAgent, a.cfg.MusicBrainzUserAgent)
	musicAutoRaw, musicAutoExists, musicAutoErr := a.store.SettingGet(ctx, keyMusicBrainzAutoEnrich)
	musicAuto := true
	if musicAutoErr == nil && musicAutoExists {
		musicAuto = musicAutoRaw == "1"
	} else if a.cfg.MusicBrainzAutoEnrich {
		musicAuto = true
	}

	audioEnabledRaw := a.integrationSetting(ctx, keyAudioMuseEnabled, "")
	audioEnabled := audioEnabledRaw == "1"
	audioURL := a.integrationSetting(ctx, keyAudioMuseURL, a.cfg.AudioMuseURL)
	if audioEnabledRaw == "" && audioURL == "" && audiomuse.LocalRuntimeAvailable() {
		audioEnabled = true
		audioURL = "http://127.0.0.1:8000"
		_ = a.store.SettingSet(ctx, keyAudioMuseEnabled, boolSetting(true))
		_ = a.store.SettingSet(ctx, keyAudioMuseURL, audioURL)
	}
	audioToken := a.integrationSetting(ctx, keyAudioMuseToken, a.cfg.AudioMuseToken)
	audioFeatures := a.integrationSetting(ctx, keyAudioMuseFeaturesPath, a.cfg.AudioMuseFeaturesPath)
	audioSimilar := a.integrationSetting(ctx, keyAudioMuseSimilarPath, a.cfg.AudioMuseSimilarPath)
	if audioEnabledRaw == "" && audioURL != "" {
		audioEnabled = true
	}

	a.applyIntegrationRuntime(integrationRuntime{
		listenURL:       listenURL,
		listenUser:      listenUser,
		listenToken:     listenToken,
		musicURL:        musicURL,
		musicAgent:      musicAgent,
		musicAutoEnrich: musicAuto,
		audioEnabled:    audioEnabled,
		audioURL:        audioURL,
		audioToken:      audioToken,
		audioFeatures:   audioFeatures,
		audioSimilar:    audioSimilar,
	})
	if audioEnabled {
		go a.ensureAudioMuseRuntime(audioURL)
	}
}

type integrationRuntime struct {
	listenURL       string
	listenUser      string
	listenToken     string
	musicURL        string
	musicAgent      string
	musicAutoEnrich bool
	audioEnabled    bool
	audioURL        string
	audioToken      string
	audioFeatures   string
	audioSimilar    string
}

func (a *App) applyIntegrationRuntime(runtime integrationRuntime) {
	a.integrationMu.Lock()
	defer a.integrationMu.Unlock()

	a.cfg.ListenBrainzURL = strings.TrimSpace(runtime.listenURL)
	a.cfg.ListenBrainzUser = strings.TrimSpace(runtime.listenUser)
	a.cfg.ListenBrainzToken = strings.TrimSpace(runtime.listenToken)
	a.cfg.MusicBrainzURL = strings.TrimSpace(runtime.musicURL)
	a.cfg.MusicBrainzUserAgent = strings.TrimSpace(runtime.musicAgent)
	a.cfg.MusicBrainzAutoEnrich = runtime.musicAutoEnrich
	a.cfg.AudioMuseURL = strings.TrimSpace(runtime.audioURL)
	a.cfg.AudioMuseToken = strings.TrimSpace(runtime.audioToken)
	a.cfg.AudioMuseFeaturesPath = strings.TrimSpace(runtime.audioFeatures)
	a.cfg.AudioMuseSimilarPath = strings.TrimSpace(runtime.audioSimilar)

	a.listenBrainz = listenbrainz.NewWithCredentials(a.cfg.ListenBrainzURL, a.cfg.ListenBrainzUser, a.cfg.ListenBrainzToken)
	a.musicBrainz = musicbrainz.New(a.cfg.MusicBrainzURL, a.cfg.MusicBrainzUserAgent)
	if runtime.audioEnabled {
		a.audioMuse = audiomuse.New(a.cfg.AudioMuseURL, a.cfg.AudioMuseToken, a.cfg.AudioMuseFeaturesPath, a.cfg.AudioMuseSimilarPath)
	} else {
		a.audioMuse = audiomuse.New("", "", "", "")
	}

	if a.reco != nil {
		a.reco.SetListenBrainz(a.listenBrainz)
		a.reco.SetMusicBrainz(a.musicBrainz)
		a.reco.SetMusicBrainzAutoEnrich(runtime.musicAutoEnrich)
		a.reco.SetAudioMuse(a.audioMuse)
	}
}

func (a *App) GetIntegrationSettings() (IntegrationSettings, error) {
	if a.store == nil {
		return IntegrationSettings{}, fmt.Errorf("хранилище недоступно")
	}
	ctx := a.integrationContext()
	listenUser := a.integrationSetting(ctx, keyListenBrainzUser, a.cfg.ListenBrainzUser)
	listenToken := a.integrationSetting(ctx, keyListenBrainzToken, a.cfg.ListenBrainzToken)
	musicAgent := a.integrationSetting(ctx, keyMusicBrainzUserAgent, a.cfg.MusicBrainzUserAgent)
	musicAutoRaw, exists, err := a.store.SettingGet(ctx, keyMusicBrainzAutoEnrich)
	if err != nil {
		return IntegrationSettings{}, err
	}
	musicAuto := true
	if exists {
		musicAuto = musicAutoRaw == "1"
	}
	audioEnabledRaw := a.integrationSetting(ctx, keyAudioMuseEnabled, "")
	audioEnabled := audioEnabledRaw == "1"
	audioURL := a.integrationSetting(ctx, keyAudioMuseURL, a.cfg.AudioMuseURL)
	if !audioEnabled && audioURL != "" && audioEnabledRaw == "" {
		audioEnabled = true
	}
	return IntegrationSettings{
		ListenBrainzConfigured: strings.TrimSpace(listenUser) != "" && strings.TrimSpace(listenToken) != "",
		ListenBrainzUser:       strings.TrimSpace(listenUser),
		MusicBrainzAutoEnrich:  musicAuto,
		MusicBrainzUserAgent:   strings.TrimSpace(musicAgent),
		AudioMuseEnabled:       audioEnabled,
		AudioMuseConfigured:    audioEnabled && strings.TrimSpace(audioURL) != "",
		AudioMuseURL:           strings.TrimSpace(audioURL),
		AudioMuseFeaturesPath:  strings.TrimSpace(a.integrationSetting(ctx, keyAudioMuseFeaturesPath, a.cfg.AudioMuseFeaturesPath)),
		AudioMuseSimilarPath:   strings.TrimSpace(a.integrationSetting(ctx, keyAudioMuseSimilarPath, a.cfg.AudioMuseSimilarPath)),
	}, nil
}

func (a *App) SetListenBrainzCredentials(user, token string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	ctx := a.integrationContext()
	user = strings.TrimSpace(user)
	token = strings.TrimSpace(token)
	if token == "" && user != "" {
		token = a.integrationSetting(ctx, keyListenBrainzToken, "")
	}
	if user == "" {
		token = ""
	}
	if err := a.store.SettingSet(ctx, keyListenBrainzUser, user); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyListenBrainzToken, token); err != nil {
		return err
	}
	a.restoreIntegrationSettings(ctx)
	if a.platform != nil {
		a.platform.Emit("integrations:changed")
	}
	return nil
}

func (a *App) SetMusicBrainzSettings(autoEnrich bool, userAgent string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	ctx := a.integrationContext()
	if err := a.store.SettingSet(ctx, keyMusicBrainzAutoEnrich, boolSetting(autoEnrich)); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyMusicBrainzUserAgent, strings.TrimSpace(userAgent)); err != nil {
		return err
	}
	a.restoreIntegrationSettings(ctx)
	if a.platform != nil {
		a.platform.Emit("integrations:changed")
	}
	return nil
}

func (a *App) SetAudioMuseSettings(enabled bool, baseURL, token, featuresPath, similarPath string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	ctx := a.integrationContext()
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if enabled && baseURL == "" {
		return fmt.Errorf("укажите адрес AudioMuse")
	}
	if token == "" && enabled {
		token = a.integrationSetting(ctx, keyAudioMuseToken, "")
	}
	if err := a.store.SettingSet(ctx, keyAudioMuseEnabled, boolSetting(enabled)); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyAudioMuseURL, baseURL); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyAudioMuseToken, strings.TrimSpace(token)); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyAudioMuseFeaturesPath, strings.TrimSpace(featuresPath)); err != nil {
		return err
	}
	if err := a.store.SettingSet(ctx, keyAudioMuseSimilarPath, strings.TrimSpace(similarPath)); err != nil {
		return err
	}
	a.restoreIntegrationSettings(ctx)
	if a.platform != nil {
		a.platform.Emit("integrations:changed")
	}
	return nil
}

func (a *App) ResetAudioMuseSettings() error {
	return a.SetAudioMuseSettings(false, "", "", "", "")
}

func protectedIntegrationSetting(key string) bool {
	switch key {
	case keyLastFMAPIKey, keyYandexToken, keyYouTubeAPIKey,
		keySpotifyClientSecret, keySoundCloudOAuthSecret,
		keyListenBrainzToken, keyAudioMuseToken:
		return true
	default:
		return false
	}
}
func boolSetting(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
