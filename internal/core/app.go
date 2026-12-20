package core

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"Cryon2/internal/cloud"
	"Cryon2/internal/config"
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/logging"
	"Cryon2/internal/playback"
	"Cryon2/internal/profiles"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/services"
	"Cryon2/internal/services/audiofetcher"
	"Cryon2/internal/services/audiomuse"
	"Cryon2/internal/services/deezer"
	"Cryon2/internal/services/lastfm"
	"Cryon2/internal/services/listenbrainz"
	"Cryon2/internal/services/local"
	"Cryon2/internal/services/lyrics"
	"Cryon2/internal/services/musicbrainz"
	"Cryon2/internal/services/soundcloud"
	"Cryon2/internal/services/spotify"
	"Cryon2/internal/services/vkweb"
	"Cryon2/internal/services/yandex"
	"Cryon2/internal/services/youtube"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"

	"golang.org/x/crypto/bcrypt"
)

const appName = "Cryon2"
const sourceStatusChangedEvent = "source:status-changed"
const favoritesChangedEvent = "favorites:changed"
const notificationsChangedEvent = "notifications:changed"
const recommendationEngineChangedEvent = "recommendations:engine-changed"
const keyPlaybackPreferences = "playback.selectionPreferences"

// recoChangedEvent — профиль вкусов изменился (пользователь оценил трек).
// Фронтенд по нему сбрасывает кэш всех подборок: оценка должна отражаться
// сразу, а не после истечения TTL готовой подборки.
const recoChangedEvent = "reco:changed"

// FavoritesImportResult — итог импорта избранного из внешнего сервиса.
// Экспортируется в Wails, поэтому фронтенд получает понятный прогресс.
type FavoritesImportResult struct {
	Source   string `json:"source"`
	Found    int    `json:"found"`
	Imported int    `json:"imported"`
	Skipped  int    `json:"skipped"`
}

// AccountConnectionStatus is a token-safe description of an external music
// account integration. Client credentials and tokens are deliberately never
// included in this value: it is returned to the WebView UI.
type AccountConnectionStatus struct {
	Service          string `json:"service"`
	Name             string `json:"name"`
	OAuthConfigured  bool   `json:"oauthConfigured"`
	AccountConnected bool   `json:"accountConnected"`
	CanImportLibrary bool   `json:"canImportLibrary"`
	SetupHint        string `json:"setupHint"`
}

// LocalAccount — локальный профиль, открывающий доступ к приложению. Данные
// остаются на компьютере и не синхронизируются с внешними сервисами.
type LocalAccount = store.Account

// PlaybackPreferences are the user-facing rules for choosing among equivalent
// recordings from different services.
type PlaybackPreferences struct {
	Versions       *identity.VersionPreferences `json:"versions,omitempty"`
	PreferLocal    bool                         `json:"preferLocal"`
	PreferExplicit bool                         `json:"preferExplicit"`
	OfficialOnly   bool                         `json:"officialOnly"`
	SourcePriority map[string]int               `json:"sourcePriority"`
}

// notifCounter обеспечивает уникальность id оповещений при генерации в один
// и тот же наносекундный момент.
var notifCounter uint64

// App — корневой сервис приложения, связывающий адаптеры источников
// и локальное хранилище. Методы с большой буквы доступны фронтенду
// через Wails-биндинги.
type App struct {
	flowMu              sync.Mutex
	profileEpoch        uint64
	profileGate         sync.RWMutex
	cloudMu             sync.Mutex
	cloudSignalMu       sync.Mutex
	cloudWake           chan struct{}
	cloudStart          sync.Once
	cloudContext        context.Context
	cloudCancel         context.CancelFunc
	cloudWatchCancel    context.CancelFunc
	cloudWorkers        sync.WaitGroup
	cloudStatusMu       sync.Mutex
	cloudStatus         CloudSyncStatus
	profiles            *profiles.Manager
	profileDir          string
	dj                  djState
	djVersionProbe      func(context.Context, domain.Track) error
	vkWebLogin          vkWebLogin
	librarySyncMu       sync.Mutex
	librarySyncConfigMu sync.Mutex
	librarySyncStatusMu sync.Mutex
	librarySyncCancel   context.CancelFunc
	librarySyncMessage  string
	ctx                 context.Context
	startupError        string
	workerCancel        context.CancelFunc
	workerDone          chan struct{}
	cfg                 config.Config
	registry            map[domain.ServiceID]domain.MusicService
	local               *local.Service
	player              *playback.Controller
	store               store.Store
	reco                *recommendations.Engine
	lyrics              *lyrics.Client
	audioMuse           *audiomuse.Client
	lastFM              *lastfm.Client
	listenBrainz        *listenbrainz.Client
	musicBrainz         *musicbrainz.Client
	mu                  sync.Mutex
	integrationMu       sync.Mutex
	eventsMu            sync.Mutex
	statusMu            sync.RWMutex
	remoteStateMu       sync.RWMutex
	remoteState         []byte
	detachedDevices     map[string]bool
	remoteRevision      uint64
	events              *apiEventHub
	lan                 lanService
	// validationErrors хранит только результат явной проверки API в текущем
	// запуске. Это не подменяет конфигурационный статус, а дополняет его.
	validationErrors map[domain.ServiceID]string
	// runtimeErrors фиксирует источники, отказавшие при реальном обращении
	// (пользовательский поиск, новинки, периодический health-check). В отличие
	// от validationErrors (явная проверка ключей пользователем) наполняется
	// автоматически и снимается при первом успешном ответе источника.
	runtimeErrors map[domain.ServiceID]string
	yaLogin       yandexLogin
	oauth         *oauthCoordinator
	// platform абстрагирует зависящие от среды вызовы (события, браузер,
	// диалоги) за интерфейсом, чтобы логика App не зависела от Wails-рантайма
	// напрямую. Десктоп внедряет wailsHost (в main), мобайл — SSE/no-op. По
	// умолчанию nullHost, поэтому поле никогда не nil (тесты, ранний старт).
	platform platformHost
}

func NewApp() *App {
	cfg := config.Load()
	registry, localSvc := services.BuildRegistry(cfg)
	app := &App{
		cfg:              cfg,
		registry:         registry,
		local:            localSvc,
		player:           playback.New(cfg.MPVPath),
		validationErrors: make(map[domain.ServiceID]string),
		runtimeErrors:    make(map[domain.ServiceID]string),
		platform:         nullHost{}, // десктоп заменит на wailsHost в main
		events:           newAPIEventHub(),
	}
	app.platform = newEventMirroringHost(app.platform, app.events)
	app.lyrics = lyrics.New()
	app.audioMuse = audiomuse.New(cfg.AudioMuseURL, cfg.AudioMuseToken, cfg.AudioMuseFeaturesPath, cfg.AudioMuseSimilarPath)
	app.oauth = newOAuthCoordinator(app)
	st, err := app.openProfiles()
	if err != nil {
		logging.L().Error("не удалось подготовить хранилище", "err", err)
	} else {
		app.store = profiled.New(st)
	}
	// Движок рекомендаций поверх истории/избранного и графа похожести. Last.fm
	// используется, если задан ключ; иначе — бесключевой граф Deezer, поэтому
	// рекомендации работают без настройки. Поиск делегируем SearchAll, чтобы
	// находить реальные проигрываемые треки (аудио из Deezer не берётся).
	app.lastFM = lastfm.New(cfg.LastFMAPIKey)
	app.listenBrainz = listenbrainz.NewWithCredentials(cfg.ListenBrainzURL, cfg.ListenBrainzUser, cfg.ListenBrainzToken)
	app.musicBrainz = musicbrainz.New(cfg.MusicBrainzURL, cfg.MusicBrainzUserAgent)
	app.reco = recommendations.New(app.store, app.lastFM, deezer.New(), func(ctx context.Context, query string) ([]domain.Track, error) {
		return app.searchInSourcesContext(ctx, query, nil)
	})
	app.reco.SetListenBrainz(app.listenBrainz)
	app.reco.SetMusicBrainz(app.musicBrainz)
	app.reco.SetMusicBrainzAutoEnrich(cfg.MusicBrainzAutoEnrich)
	app.reco.SetAudioMuse(app.audioMuse)
	app.reco.SetStreamingSearch(func(ctx context.Context, query string) ([]domain.Track, error) {
		return app.searchInSourcesContext(ctx, query, []string{
			string(domain.ServiceYouTube),
			string(domain.ServiceSoundCloud),
			string(domain.ServiceYandex),
			string(domain.ServiceVK),
		})
	})
	app.reco.SetTrackSimilarity(func(ctx context.Context, seed domain.Track) ([]domain.Track, error) {
		if service, ok := app.registry[domain.ServiceYandex].(*yandex.Service); ok {
			return service.SimilarTracks(ctx, seed)
		}
		return nil, nil
	})
	app.reco.SetDJPlaybackPreferences(app.playbackPreferences)
	app.reco.SetDJSourceSearch(func() []string {
		out := []string{}
		for _, status := range app.ListSourceStatus() {
			if status.Level == sourceOK && status.ID != "spotify" {
				out = append(out, status.ID)
			}
		}
		sort.Strings(out)
		return out
	}, func(ctx context.Context, source, query string) ([]domain.Track, error) {
		return app.searchInSourcesContext(ctx, query, []string{source})
	})
	app.reco.SetTrackSimilarityAvailability(func() bool {
		service, ok := app.registry[domain.ServiceYandex].(*yandex.Service)
		return ok && service.HasToken()
	})
	app.configureIndependentDiscovery()
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.store != nil {
		if err := a.store.Init(ctx); err != nil {
			logging.L().Error("не удалось инициализировать БД", "err", err)
			a.startupError = err.Error()
			return
		} else {
			a.loadLocalLibraryCache(ctx)
			a.addDefaultMusicFolder(ctx)
			a.restoreYandexToken(ctx)
			a.restoreLastFMKey(ctx)
			a.restoreServiceCredentials(ctx)
			a.restoreIntegrationSettings(ctx)
			go a.ensureBundledAudioMuse(ctx)
		}
	} else {
		a.startupError = "хранилище недоступно"
		return
	}
	logging.L().Info("Cryon2 запущен")
	// Периодический live-контроль доступности источников (задача 38).
	a.startHealthChecks(ctx)
	// Durable jobs execute outside UI runtimes and therefore survive WebView
	// renderer recreation on Android.
	a.startJobWorker(ctx)
	// LAN-сервер для телефона и управления desktop из доверенной Wi-Fi-сети.
	a.startLANServer()
	a.startCloudSync(ctx)
}

// CurrentAccount returns nil when no session is selected. Keep the public
// bridge signature to (value, error): Wails does not support three results.
func (a *App) CurrentAccount() (*LocalAccount, error) {
	if a.profiles != nil {
		p, err := a.profiles.Active()
		if err != nil {
			return nil, err
		}
		if !p.Guest {
			token, _, err := a.store.SettingGet(a.ctx, cloudTokenSetting)
			if err != nil {
				return nil, err
			}
			if token == "" {
				return nil, nil
			}
			email, _, _ := a.store.SettingGet(a.ctx, "cloud.email")
			return &LocalAccount{ID: p.ID, Login: p.Name, Email: email}, nil
		}
	}
	if a.store == nil || a.ctx == nil {
		return nil, nil
	}
	account, found, err := a.store.AccountCurrent(a.ctx)
	if err != nil || !found {
		return nil, err
	}
	if a.profiles != nil {
		account.IsGuest = true
		account.Login = "Гость"
		account.Email = ""
	}
	return &account, nil
}

func (a *App) RegisterAccount(login, email, password string) (LocalAccount, error) {
	if a.profiles != nil {
		if err := a.CloudLogin(cloud.DefaultBaseURL, strings.TrimSpace(login), strings.TrimSpace(email), password, true); err != nil {
			return LocalAccount{}, err
		}
		account, err := a.CurrentAccount()
		if err != nil {
			return LocalAccount{}, err
		}
		if account == nil {
			return LocalAccount{}, fmt.Errorf("не удалось сохранить сессию")
		}
		return *account, nil
	}
	if a.store == nil || a.ctx == nil {
		return LocalAccount{}, fmt.Errorf("хранилище недоступно")
	}
	login, email = strings.TrimSpace(login), strings.TrimSpace(email)
	if len([]rune(login)) < 3 {
		return LocalAccount{}, fmt.Errorf("логин должен содержать не менее 3 символов")
	}
	if !strings.Contains(email, "@") {
		return LocalAccount{}, fmt.Errorf("укажите корректный email")
	}
	if len(password) < 8 {
		return LocalAccount{}, fmt.Errorf("пароль должен содержать не менее 8 символов")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return LocalAccount{}, fmt.Errorf("не удалось защитить пароль: %w", err)
	}
	return a.store.AccountRegister(a.ctx, login, email, string(hash))
}

func (a *App) LoginAccount(login, password string) (LocalAccount, error) {
	if a.profiles != nil {
		if err := a.CloudLogin(cloud.DefaultBaseURL, strings.TrimSpace(login), "", password, false); err != nil {
			return LocalAccount{}, err
		}
		account, err := a.CurrentAccount()
		if err != nil {
			return LocalAccount{}, err
		}
		if account == nil {
			return LocalAccount{}, fmt.Errorf("не удалось сохранить сессию")
		}
		return *account, nil
	}
	if a.store == nil || a.ctx == nil {
		return LocalAccount{}, fmt.Errorf("хранилище недоступно")
	}
	account, hash, err := a.store.AccountLogin(a.ctx, login)
	if err != nil {
		return LocalAccount{}, fmt.Errorf("неверный логин или пароль")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return LocalAccount{}, fmt.Errorf("неверный логин или пароль")
	}
	if err := a.store.AccountActivate(a.ctx, account.ID); err != nil {
		return LocalAccount{}, err
	}
	return account, nil
}

func (a *App) ContinueAsGuest() (LocalAccount, error) {
	if a.profiles != nil {
		a.cloudMu.Lock()
		defer a.cloudMu.Unlock()
		active, err := a.profiles.Active()
		if err != nil {
			return LocalAccount{}, err
		}
		if !active.Guest {
			for _, p := range a.profiles.Profiles() {
				if p.Guest {
					if err := a.selectCloudProfile(p); err != nil {
						return LocalAccount{}, err
					}
					break
				}
			}
		}
	}
	if a.store == nil || a.ctx == nil {
		return LocalAccount{}, fmt.Errorf("хранилище недоступно")
	}
	return a.store.AccountSetGuest(a.ctx)
}

func (a *App) LogoutAccount() error {
	if a.profiles != nil {
		p, err := a.profiles.Active()
		if err != nil {
			return err
		}
		if !p.Guest {
			return a.CloudLogout()
		}
	}

	if a.store == nil || a.ctx == nil {
		return nil
	}
	return a.store.AccountLogout(a.ctx)
}

// ImportFavorites импортирует любимые треки подключённого источника в локальное
// избранное Cryon. Дубликаты безопасно игнорируются уникальным ключом SQLite.
// Сейчас поддержан Yandex Music — его OAuth уже подключается в SettingsPage.
func (a *App) ImportFavorites(source string) (FavoritesImportResult, error) {
	result := FavoritesImportResult{Source: strings.TrimSpace(source)}
	if a.store == nil {
		return result, fmt.Errorf("хранилище недоступно")
	}
	if a.ctx == nil {
		return result, fmt.Errorf("приложение ещё не запущено")
	}
	if result.Source == string(domain.ServiceSpotify) {
		token, ok, err := a.store.TokenGet(a.ctx, domain.ServiceSpotify)
		if err != nil || !ok || strings.TrimSpace(token.AccessToken) == "" {
			return result, fmt.Errorf("сначала подключите аккаунт Spotify")
		}
		tracks, refreshed, err := spotify.LikedTracks(a.ctx, token.AccessToken)
		if err != nil && token.RefreshToken != "" {
			clientID, _, _ := a.store.SettingGet(a.ctx, keySpotifyOAuthClientID)
			updated, refreshErr := refreshSpotifyToken(a.ctx, clientID, token.RefreshToken)
			if refreshErr == nil {
				_ = a.store.TokenUpsert(a.ctx, domain.ServiceSpotify, updated)
				tracks, refreshed, err = spotify.LikedTracks(a.ctx, updated.AccessToken)
			}
		}
		if err != nil {
			return result, err
		}
		_ = refreshed
		result.Found = len(tracks)
		if err := a.importFavoriteTracks(tracks, &result); err != nil {
			return result, err
		}
		a.platform.Emit(favoritesChangedEvent)
		a.pushNotification("success", "Импорт Spotify завершён", fmt.Sprintf("Обработано треков: %d из %d.", result.Imported, result.Found))
		return result, nil
	}
	if result.Source != string(domain.ServiceYandex) {
		return result, fmt.Errorf("импорт избранного для «%s» пока не поддержан", result.Source)
	}

	service, ok := a.registry[domain.ServiceYandex].(*yandex.Service)
	if !ok {
		return result, fmt.Errorf("адаптер Yandex Music недоступен")
	}
	tracks, err := service.LikedTracks(a.ctx)
	if err != nil {
		return result, err
	}
	result.Found = len(tracks)
	if err := a.importFavoriteTracks(tracks, &result); err != nil {
		return result, err
	}
	a.platform.Emit(favoritesChangedEvent)
	a.pushNotification("success", "Импорт избранного завершён", fmt.Sprintf("Yandex Music: обработано треков: %d из %d; дубликаты пропущены.", result.Imported, result.Found))
	return result, nil
}

// PickSpotifyLibraryExport открывает выбор выгрузки персональных данных Spotify.
// Такой импорт не требует OAuth Client ID: Spotify формирует архив на странице
// Account privacy, а приложение читает только YourLibrary.json локально.
func (a *App) PickSpotifyLibraryExport() (string, error) {
	return a.platform.PickFile(
		"Выберите выгрузку Spotify (ZIP или YourLibrary.json)",
		"Spotify export",
		"*.zip;*.json",
	)
}

// PreviewSpotifyLibraryExport reads the selected export without changing the library.
func (a *App) PreviewSpotifyLibraryExport(path string) ([]domain.Track, error) {
	return spotifyLibraryTracks(path)
}

// ImportSpotifyLibraryExport импортирует liked songs из официальной выгрузки
// Spotify. Файл остаётся на устройстве и никуда не загружается.
func (a *App) ImportSpotifyLibraryExport(path string) (FavoritesImportResult, error) {
	return a.importSpotifyLibrarySelection(path, nil)
}

// ImportSelectedSpotifyLibraryExport imports only track IDs selected in the preview.
func (a *App) ImportSelectedSpotifyLibraryExport(path string, trackIDs []string) (FavoritesImportResult, error) {
	selected := make(map[string]bool, len(trackIDs))
	for _, id := range trackIDs {
		selected[id] = true
	}
	return a.importSpotifyLibrarySelection(path, selected)
}

func (a *App) importSpotifyLibrarySelection(path string, selected map[string]bool) (FavoritesImportResult, error) {
	result := FavoritesImportResult{Source: string(domain.ServiceSpotify)}
	if a.store == nil || a.ctx == nil {
		return result, fmt.Errorf("хранилище недоступно")
	}
	tracks, err := spotifyLibraryTracks(path)
	if err != nil {
		return result, err
	}
	if selected != nil {
		filtered := make([]domain.Track, 0, len(tracks))
		for _, track := range tracks {
			if selected[track.ID] {
				filtered = append(filtered, track)
			}
		}
		tracks = filtered
	}
	result.Found = len(tracks)
	if err := a.importFavoriteTracks(tracks, &result); err != nil {
		return result, err
	}
	a.platform.Emit(favoritesChangedEvent)
	a.pushNotification("success", "Импорт Spotify завершён", fmt.Sprintf("Из выгрузки добавлено треков: %d из %d.", result.Imported, result.Found))
	return result, nil
}

func (a *App) importFavoriteTracks(tracks []domain.Track, result *FavoritesImportResult) error {
	if a.store == nil || a.ctx == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	existing, err := a.store.FavoriteList(a.ctx)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(existing))
	for _, track := range existing {
		known[string(track.Service)+":"+track.ID] = struct{}{}
	}
	for _, track := range tracks {
		key := string(track.Service) + ":" + track.ID
		if _, found := known[key]; found {
			result.Skipped++
			continue
		}
		if err := a.store.FavoriteAdd(a.ctx, track); err != nil {
			return fmt.Errorf("не удалось сохранить «%s»: %w", track.Title, err)
		}
		known[key] = struct{}{}
		result.Imported++
	}
	return nil
}

func spotifyLibraryTracks(path string) ([]domain.Track, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать файл выгрузки: %w", err)
	}
	return parseSpotifyLibrary(data, strings.EqualFold(filepath.Ext(path), ".zip"))
}

func parseSpotifyLibrary(data []byte, zipped bool) ([]domain.Track, error) {
	if zipped {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("не удалось открыть ZIP-выгрузку Spotify: %w", err)
		}
		data = nil
		for _, file := range archive.File {
			if strings.EqualFold(filepath.Base(file.Name), "YourLibrary.json") {
				if file.UncompressedSize64 > 32<<20 {
					return nil, fmt.Errorf("YourLibrary.json слишком большой")
				}
				reader, openErr := file.Open()
				if openErr != nil {
					return nil, openErr
				}
				data, err = io.ReadAll(reader)
				reader.Close()
				if err != nil {
					return nil, err
				}
				break
			}
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("в выгрузке не найден файл YourLibrary.json")
		}
	}
	type spotifyLibraryRow struct {
		Track  string `json:"track"`
		Artist string `json:"artist"`
		Album  string `json:"album"`
		URI    string `json:"uri"`
	}
	var rows []spotifyLibraryRow
	if err := json.Unmarshal(data, &rows); err != nil {
		var library struct {
			Tracks []spotifyLibraryRow `json:"tracks"`
		}
		if objectErr := json.Unmarshal(data, &library); objectErr != nil {
			return nil, fmt.Errorf("некорректный YourLibrary.json: %w", objectErr)
		}
		rows = library.Tracks
	}
	tracks := make([]domain.Track, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Track) == "" || strings.TrimSpace(row.Artist) == "" {
			continue
		}
		id := strings.TrimPrefix(row.URI, "spotify:track:")
		externalURL := ""
		if id == row.URI || id == "" {
			id = "export:" + row.Artist + ":" + row.Track
		} else {
			externalURL = "https://open.spotify.com/track/" + url.PathEscape(id)
		}
		tracks = append(tracks, domain.Track{ID: id, Service: domain.ServiceSpotify, Title: row.Track, Artists: []string{row.Artist}, Album: row.Album, ExternalURL: externalURL, PlayableKind: domain.PlayableExternal})
	}
	if len(tracks) == 0 {
		return nil, fmt.Errorf("в выгрузке не найдено сохранённых треков")
	}
	return tracks, nil
}

// addDefaultMusicFolder добавляет только стандартный каталог пользователя
// «Музыка» и только при совершенно пустом списке источников. Downloads и
// произвольные каталоги намеренно не трогаем: там часто лежат временные файлы
// и пользователь не ожидает их индексирования. LocalFolderAdd идемпотентен,
// однако проверка списка не позволяет делать сканирование на каждом старте.
func (a *App) addDefaultMusicFolder(ctx context.Context) {
	folders, err := a.store.LocalFolderList(ctx)
	if err != nil || len(folders) != 0 {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	musicDir := filepath.Join(home, "Music")
	info, err := os.Stat(musicDir)
	if err != nil || !info.IsDir() {
		return
	}
	if err := a.store.LocalFolderAdd(ctx, musicDir); err != nil {
		logging.L().Warn("не удалось добавить стандартную папку музыки", "folder", musicDir, "err", err)
		return
	}
	tracks, err := a.RescanLocalLibrary()
	if err != nil {
		logging.L().Warn("не удалось просканировать стандартную папку музыки", "folder", musicDir, "err", err)
		return
	}
	logging.L().Info("добавлена стандартная папка музыки", "folder", musicDir, "tracks", len(tracks))
	if len(tracks) > 0 {
		a.pushNotification("success", "Локальная музыка найдена", fmt.Sprintf("Добавлена папка «Музыка»: найдено треков: %d.", len(tracks)))
	}
}

// keyYandexToken — ключ настройки с сохранённым OAuth-токеном Yandex Music.
const keyYandexToken = "yandex.token"

// keyLastFMAPIKey — ключ настройки с сохранённым API-ключом Last.fm.
const keyLastFMAPIKey = "lastfm.apikey"

// Ключи настроек с учётными данными источников, задаваемыми из UI.
// Хранятся локально в SQLite и применяются к адаптерам при старте.
const (
	keySpotifyClientID     = "spotify.clientID"
	keySpotifyClientSecret = "spotify.clientSecret"
	keySoundCloudClientID  = "soundcloud.clientID"
	keyYouTubeAPIKey       = "youtube.apiKey"
	// OAuth application identifiers are local application configuration. They
	// are different from a listener's account tokens, which live in tokens.
	keySpotifyOAuthClientID    = "spotify.oauth.clientID"
	keyYouTubeOAuthClientID    = "youtube.oauth.clientID"
	keySoundCloudOAuthClientID = "soundcloud.oauth.clientID"
	keySoundCloudOAuthSecret   = "soundcloud.oauth.clientSecret"
)

// restoreYandexToken подхватывает сохранённый в настройках токен Yandex Music,
// чтобы прямой поток работал между запусками без переменной окружения.
func (a *App) restoreYandexToken(ctx context.Context) {
	saved, _, err := a.store.SettingGet(ctx, keyYandexToken)
	if err != nil || strings.TrimSpace(saved) == "" {
		return
	}
	if ya, ok := a.registry[domain.ServiceYandex].(*yandex.Service); ok {
		ya.SetToken(saved)
		logging.L().Info("yandex: токен восстановлен из настроек")
	}
}

// restoreLastFMKey подхватывает сохранённый в настройках ключ Last.fm, чтобы
// онлайн-рекомендации работали между запусками без переменной окружения.
func (a *App) restoreLastFMKey(ctx context.Context) {
	saved, _, err := a.store.SettingGet(ctx, keyLastFMAPIKey)
	if err != nil || strings.TrimSpace(saved) == "" {
		return
	}
	if a.reco != nil {
		a.reco.SetLastFMKey(saved)
		logging.L().Info("lastfm: ключ восстановлен из настроек")
	}
}

// restoreServiceCredentials подхватывает сохранённые в настройках учётные данные
// источников (Spotify client_id/secret, SoundCloud client_id, YouTube API-ключ),
// чтобы подключение сохранялось между запусками без переменных окружения.
func (a *App) restoreServiceCredentials(ctx context.Context) {
	if provider, ok := a.registry[domain.ServiceVK].(*vkweb.Service); ok {
		if raw, exists, _ := a.store.SettingGet(ctx, keyVKWebSession); exists {
			if session, err := vkweb.DecodeSession(raw); err == nil {
				provider.SetSession(session)
			}
		}
	}
	get := func(key string) string {
		v, _, err := a.store.SettingGet(ctx, key)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(v)
	}
	if sp, ok := a.registry[domain.ServiceSpotify].(*spotify.Service); ok {
		id, secret := get(keySpotifyClientID), get(keySpotifyClientSecret)
		if id != "" && secret != "" {
			sp.SetCredentials(id, secret)
			logging.L().Info("spotify: учётные данные восстановлены из настроек")
		}
	}
	if sc, ok := a.registry[domain.ServiceSoundCloud].(*soundcloud.Service); ok {
		if id := get(keySoundCloudClientID); id != "" {
			sc.SetClientID(id)
			logging.L().Info("soundcloud: client_id восстановлен из настроек")
		}
	}
	if yt, ok := a.registry[domain.ServiceYouTube].(*youtube.Service); ok {
		if key := get(keyYouTubeAPIKey); key != "" {
			yt.SetAPIKey(key)
			logging.L().Info("youtube: API-ключ восстановлен из настроек")
		}
	}
}

func (a *App) emitSourceStatusChanged() {
	if a.ctx != nil {
		a.platform.Emit(sourceStatusChangedEvent)
	}
}

// loadLocalLibraryCache подхватывает ранее просканированные локальные треки
// из БД, чтобы библиотека была доступна сразу при запуске без пересканирования.
func (a *App) loadLocalLibraryCache(ctx context.Context) {
	rows, err := a.store.LocalTrackList(ctx)
	if err != nil {
		logging.L().Warn("не удалось загрузить кэш локальной библиотеки", "err", err)
		return
	}
	tracks := make([]local.LocalTrack, 0, len(rows))
	for _, r := range rows {
		tracks = append(tracks, local.LocalTrack{
			Track: domain.Track{
				ID:           r.ID,
				Service:      domain.ServiceLocal,
				Title:        r.Title,
				Artists:      r.Artists,
				Album:        r.Album,
				DurationMs:   local.AudioDurationMs(r.FilePath),
				PlayableKind: domain.PlayableStream,
			},
			FilePath: r.FilePath,
		})
	}
	a.local.Replace(tracks)
}

func (a *App) shutdown(_ context.Context) {
	a.stopLANServer()
	a.dj.Lock()
	if a.dj.cancel != nil {
		a.dj.cancel()
	}
	done := a.dj.done
	a.dj.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	a.vkWebLogin.Lock()
	if attempt := a.vkWebLogin.current; attempt != nil {
		attempt.cancel()
		attempt.State = "cancelled"
	}
	a.vkWebLogin.Unlock()
	if a.librarySyncCancel != nil {
		a.librarySyncCancel()
	}
	if a.workerCancel != nil {
		a.workerCancel()
	}
	if a.workerDone != nil {
		select {
		case <-a.workerDone:
		case <-time.After(5 * time.Second):
			logging.L().Warn("фоновое задание не завершилось при закрытии")
			if a.player != nil {
				a.player.Shutdown()
			}
			return
		}
	}
	if a.player != nil {
		a.player.Shutdown()
	}
	if a.store != nil {
		if a.cloudCancel != nil {
			a.cloudCancel()
			a.cloudWorkers.Wait()
		}
		_ = a.store.Close()
	}
}

// recoverGoroutine перехватывает панику в ФОНОВОЙ горутине backend, чтобы она
// не уронила весь процесс. net/http перехватывает панику только в горутине
// самого хендлера, но НЕ в горутинах, которые тот порождает (фан-аут поиска,
// подбор потока, радар новинок). На Android процесс один на всё приложение,
// поэтому непойманная паника в такой горутине = мгновенное закрытие приложения.
// where — метка места вызова для лога.
func (a *App) recoverGoroutine(where string) {
	if r := recover(); r != nil {
		logging.L().Error("перехвачена паника в фоновой горутине", "where", where, "panic", r)
	}
}

// Search ищет треки в одном источнике по его идентификатору.
func (a *App) Search(service string, query string) ([]domain.Track, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.searchSource(ctx, service, query)
}

func (a *App) searchSource(parent context.Context, service string, query string) ([]domain.Track, error) {
	svc, ok := a.registry[domain.ServiceID(service)]
	if !ok {
		return nil, fmt.Errorf("неизвестный источник: %s", service)
	}
	ctx, cancel := context.WithTimeout(parent, searchSourceTimeout)
	defer cancel()
	tracks, err := a.cachedSourceSearch(ctx, svc, query)
	a.recordSourceResult(domain.ServiceID(service), err)
	if err != nil {
		logging.L().Warn("поиск завершился ошибкой", "service", service, "err", err)
		return nil, err
	}
	return songSearchResults(tracks), nil
}

// SearchAll параллельно опрашивает все источники и объединяет результаты.
func (a *App) SearchAll(query string) ([]domain.Track, error) {
	return a.SearchInSources(query, nil)
}

// searchExcluded — источники, исключённые из агрегированного поиска. Их выдача
// либо мусорная, либо ведёт только на внешние ссылки, которые засоряют очередь
// невоспроизводимыми треками. Адаптеры остаются в реестре ради других функций
// (Spotify — OAuth-импорт Liked Songs и «Радар новинок»), но SearchAll/
// SearchInSources их не опрашивают. Прямой Search(service, …) по-прежнему
// доступен, если источник запрошен явно.
var searchExcluded = map[domain.ServiceID]bool{
	domain.ServiceSpotify: true,
}

// searchSourceTimeout — предел ожидания одного источника в агрегированном
// поиске. Ниже собственных http-таймаутов адаптеров (например, 15 с у
// SoundCloud): без общего дедлайна самый медленный/деградировавший источник
// держал бы всю выдачу до своего таймаута, теперь он просто выпадает, а
// остальные отдаются сразу. Заодно ограничивает время жизни «осиротевших»
// горутин, если пользователь уже начал новый поиск.
const searchSourceTimeout = 8 * time.Second

// SearchInSources параллельно ищет только в указанных источниках. Пустой
// список означает «во всех», что сохраняет обратную совместимость SearchAll.
func (a *App) SearchInSources(query string, sourceIDs []string) ([]domain.Track, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.searchInSourcesContext(ctx, query, sourceIDs)
}

func (a *App) searchInSourcesContext(parent context.Context, query string, sourceIDs []string) ([]domain.Track, error) {
	selected := make(map[domain.ServiceID]bool, len(sourceIDs))
	for _, source := range sourceIDs {
		if id := domain.ServiceID(source); a.registry[id] != nil {
			selected[id] = true
		}
	}

	if len(sourceIDs) > 0 && len(selected) == 0 {
		return []domain.Track{}, nil
	}
	var wg sync.WaitGroup
	results := make(map[domain.ServiceID][]domain.Track, len(a.registry))
	failures := make(map[domain.ServiceID]error)
	var mu sync.Mutex

	for id, svc := range a.registry {
		if len(selected) > 0 && !selected[id] {
			continue
		}
		// Исключённые из поиска источники (Spotify) пропускаем даже во «всех»,
		// чтобы внешние ссылки не забивали выдачу и очередь.
		if searchExcluded[id] {
			continue
		}
		wg.Add(1)
		go func(id domain.ServiceID, svc domain.MusicService) {
			defer wg.Done()
			defer a.recoverGoroutine("SearchInSources")
			ctx, cancel := context.WithTimeout(parent, searchSourceTimeout)
			defer cancel()
			tracks, err := a.cachedSourceSearch(ctx, svc, query)
			a.recordSourceResult(id, err)
			mu.Lock()
			if err != nil {
				failures[id] = err
			}
			results[id] = tracks
			mu.Unlock()
		}(id, svc)
	}
	wg.Wait()

	// Стабильный порядок источников для предсказуемой выдачи.
	// Spotify исключён из поиска: у него нет прямого аудиопотока.
	order := []domain.ServiceID{
		domain.ServiceVK,
		domain.ServiceYouTube,
		domain.ServiceSoundCloud,
		domain.ServiceYandex,
		domain.ServiceLocal,
	}
	total := 0
	for _, tracks := range results {
		total += len(tracks)
	}
	out := make([]domain.Track, 0, total)
	for _, id := range order {
		out = append(out, results[id]...)
	}
	errs := []error{}
	for _, id := range order {
		if err := failures[id]; err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	return songSearchResults(out), errors.Join(errs...)
}

func songSearchResults(tracks []domain.Track) []domain.Track {
	out := make([]domain.Track, 0, len(tracks))
	for _, t := range tracks {
		if domain.IsSongDuration(t.DurationMs) {
			out = append(out, t)
		}
	}
	return out
}

// ResolvePlayableTrack подбирает прямую, наиболее предпочтительную версию
// трека перед воспроизведением. Это особенно полезно для импортированных
// записей Spotify, у которых нет собственного аудиопотока. Совпадение
// намеренно строгое: нормализованные исполнитель и название должны совпасть,
// чтобы не подменять композицию кавером, ремиксом или другим треком.
//
// Порядок определён продуктовым правилом: SoundCloud, Yandex Music, локальная
// библиотека, YouTube Music. Если надёжную потоковую версию найти не удалось,
// возвращается исходный трек без изменения его поведения.
//
// Метод лежит на горячем пути старта воспроизведения, поэтому источники
// опрашиваются только для треков без собственного потока — и все сразу,
// параллельно. Выбор при этом остаётся детерминированным: результаты
// раскладываются по индексам, и берётся совпадение из самого приоритетного
// источника, а не то, что ответило первым.
func (a *App) ResolvePlayableTrack(track domain.Track) (domain.Track, error) {
	if track.ForcedSource {
		return track, nil
	}
	// У трека уже есть прямой поток — подменять нечего. Это подавляющее
	// большинство запусков (YouTube/SoundCloud/Yandex/локальные файлы), поэтому
	// без этой проверки каждый старт трека стоил бы до четырёх сетевых поисков.
	if track.PlayableKind == domain.PlayableStream {
		return track, nil
	}
	query := strings.TrimSpace(strings.Join(append(append([]string{}, track.Artists...), track.Title), " "))
	if query == "" {
		return track, nil
	}

	sources := []domain.ServiceID{
		domain.ServiceVK,
		domain.ServiceSoundCloud,
		domain.ServiceYandex,
		domain.ServiceLocal,
		domain.ServiceYouTube,
	}
	// Источники опрашиваются параллельно, а результат берётся строго по
	// приоритету списка: раньше это были четыре последовательных поиска, что
	// давало заметную задержку перед первым звуком.
	var (
		matches []domain.Track
		mu      sync.Mutex
	)

	var wg sync.WaitGroup
	for i, source := range sources {
		svc, ok := a.registry[source]
		if !ok {
			continue
		}
		wg.Add(1)
		go func(i int, source domain.ServiceID, svc domain.MusicService) {
			defer wg.Done()
			defer a.recoverGoroutine("ResolvePlayableTrack")
			ctx, cancel := context.WithTimeout(a.ctx, searchSourceTimeout)
			defer cancel()
			candidates, err := svc.Search(ctx, query)
			if err != nil {
				logging.L().Debug("не удалось подобрать альтернативный источник", "service", source, "err", err)
				return
			}
			for _, candidate := range candidates {
				if candidate.PlayableKind != domain.PlayableStream || !sameTrack(track, candidate) {
					continue
				}
				mu.Lock()
				matches = append(matches, candidate)
				mu.Unlock()
			}
		}(i, source, svc)
	}
	wg.Wait()

	preferences := a.playbackPreferences()
	for _, group := range identity.GroupTracks(append([]domain.Track{track}, matches...)) {
		if len(group.Candidates) == 0 || group.Candidates[0].Track.ID != track.ID || group.Candidates[0].Track.Service != track.Service {
			continue
		}
		for _, candidate := range identity.RankCandidates(group.Candidates[1:], preferences) {
			logging.L().Info("выбрана альтернативная версия трека", "from", track.Service, "to", candidate.Track.Service, "title", track.Title)
			return candidate.Track, nil
		}
	}
	return track, nil
}

// ResolvePlaybackFallback finds an equivalent stream from another source after
// the current playback candidate has actually failed. It deliberately runs only
// on failure so normal playback does not wait for extra provider searches.
func (a *App) ResolvePlaybackFallback(track domain.Track, failedService string) (domain.PlaybackCandidate, bool) {
	return a.resolvePlaybackFallback(track, failedService, nil)
}

func (a *App) resolvePlaybackFallback(track domain.Track, failedService string, excludedCandidates []string) (domain.PlaybackCandidate, bool) {
	if track.DJSessionID != "" && track.DJPlanID != "" && !track.ForcedSource {
		return a.djPlaybackFallback(track, failedService, excludedCandidates)
	}
	if track.ForcedSource {
		return domain.PlaybackCandidate{}, false
	}
	query := strings.TrimSpace(strings.Join(append(append([]string{}, track.Artists...), track.Title), " "))
	if query == "" {
		return domain.PlaybackCandidate{}, false
	}

	failed := domain.ServiceID(failedService)
	excluded := make(map[string]struct{}, len(excludedCandidates))
	for _, candidate := range excludedCandidates {
		excluded[candidate] = struct{}{}
	}
	sources := []domain.ServiceID{
		domain.ServiceVK,
		domain.ServiceLocal,
		domain.ServiceSoundCloud,
		domain.ServiceYandex,
		domain.ServiceYouTube,
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var (
		matches []domain.Track
		mu      sync.Mutex
		wg      sync.WaitGroup
	)
	for _, source := range sources {
		if len(excluded) == 0 && source == failed {
			continue
		}
		svc, ok := a.registry[source]
		if !ok {
			continue
		}
		wg.Add(1)
		go func(source domain.ServiceID, svc domain.MusicService) {
			defer wg.Done()
			defer a.recoverGoroutine("ResolvePlaybackFallback")
			searchCtx, cancel := context.WithTimeout(ctx, searchSourceTimeout)
			defer cancel()
			candidates, err := svc.Search(searchCtx, query)
			if err != nil {
				logging.L().Debug("не удалось найти запасной источник", "service", source, "err", err)
				return
			}
			for _, candidate := range candidates {
				if candidate.PlayableKind != domain.PlayableStream || !sameTrack(track, candidate) {
					continue
				}
				if _, tried := excluded[string(candidate.Service)+":"+candidate.ID]; tried {
					continue
				}
				mu.Lock()
				matches = append(matches, candidate)
				mu.Unlock()
			}
		}(source, svc)
	}
	wg.Wait()
	if len(matches) == 0 {
		return domain.PlaybackCandidate{}, false
	}

	groups := identity.GroupTracks(append([]domain.Track{track}, matches...))
	preferences := a.playbackPreferences()
	for _, group := range groups {
		containsOriginal := false
		for _, candidate := range group.Candidates {
			if candidate.Track.Service == track.Service && candidate.Track.ID == track.ID {
				containsOriginal = true
				break
			}
		}
		if !containsOriginal {
			continue
		}
		for _, candidate := range identity.RankCandidates(group.Candidates, preferences) {
			if _, tried := excluded[string(candidate.Track.Service)+":"+candidate.Track.ID]; tried {
				continue
			}
			if len(excluded) == 0 && candidate.Track.Service == failed {
				continue
			}
			return candidate, true
		}
	}
	return domain.PlaybackCandidate{}, false
}

func sameTrack(a, b domain.Track) bool {
	if normalizeTrackText(a.Title) != normalizeTrackText(b.Title) {
		return false
	}
	leftArtist := normalizeTrackText(strings.Join(a.Artists, " "))
	rightArtist := normalizeTrackText(strings.Join(b.Artists, " "))
	if leftArtist == rightArtist || leftArtist == "" || rightArtist == "" {
		return true
	}
	// YouTube often reports the channel/uploader while SoundCloud reports the
	// actual artist. For a cross-source fallback an exact title is a stronger
	// signal than those incompatible bylines.
	return a.Service != b.Service
}

func normalizeTrackText(value string) string {
	value = strings.ToLower(value)
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		// 'ё' вне диапазона 'а'..'я' и раньше просто выбрасывалась, из-за чего
		// «Ёлка» и «Елка» считались разными треками. Складываем её в 'е'.
		if r == 'ё' {
			r = 'е'
		}
		if (r >= 'a' && r <= 'z') || (r >= 'а' && r <= 'я') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// GetAudioStream возвращает прямой аудиопоток трека, если источник его поддерживает.
func (a *App) GetAudioStream(service string, trackID string) (*audiofetcher.AudioStream, error) {
	return a.getAudioStream(a.ctx, service, trackID)
}

func (a *App) getAudioStream(ctx context.Context, service string, trackID string) (*audiofetcher.AudioStream, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if item, path, ok := a.offlineDownload(domain.ServiceID(service), trackID); ok {
		return &audiofetcher.AudioStream{URL: path, Format: item.Mime, Duration: int64(item.Track.DurationMs / 1000)}, nil
	}
	switch domain.ServiceID(service) {
	case domain.ServiceVK:
		provider, ok := a.registry[domain.ServiceVK].(*vkweb.Service)
		if !ok {
			return nil, fmt.Errorf("ВК Музыка недоступна")
		}
		target, mime, err := provider.ResolveStream(ctx, trackID)
		if err != nil {
			return nil, err
		}
		return &audiofetcher.AudioStream{URL: target, Format: mime}, nil
	case domain.ServiceYouTube:
		// Резолв URL ограничен по времени. a.ctx (контекст запуска Wails или
		// фоновый на мобиле) не имеет дедлайна, поэтому зависший запрос к
		// YouTube раньше держал singleflight в localserver вечно — плеер
		// бесконечно «буферизовал» без ошибки. Дедлайн гарантирует, что резолв
		// завершится успехом или ошибкой, и фронтенд получит onerror вместо
		// вечной тишины. Сам аудиопоток качается отдельным запросом в
		// localserver и этим дедлайном НЕ ограничен (URL уже строка).
		ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		return audiofetcher.GetYouTubeAudioStream(ctx, trackID)
	case domain.ServiceSoundCloud:
		sc, ok := a.registry[domain.ServiceSoundCloud].(*soundcloud.Service)
		if !ok {
			return nil, fmt.Errorf("адаптер SoundCloud недоступен")
		}
		info, err := sc.ResolveStream(ctx, trackID)
		if err != nil {
			return nil, err
		}
		format := info.MimeType
		if info.Protocol == "hls" {
			format = "application/x-mpegURL"
		}
		return &audiofetcher.AudioStream{
			URL:      info.URL,
			Format:   format,
			Quality:  info.Quality,
			Duration: int64(info.DurationMs / 1000),
		}, nil
	case domain.ServiceYandex:
		ya, ok := a.registry[domain.ServiceYandex].(*yandex.Service)
		if !ok {
			return nil, fmt.Errorf("адаптер Yandex Music недоступен")
		}
		info, err := ya.ResolveStream(ctx, trackID)
		if err != nil {
			return nil, err
		}
		return &audiofetcher.AudioStream{
			URL:      info.URL,
			Format:   info.MimeType,
			Quality:  info.Quality,
			Duration: int64(info.DurationMs / 1000),
		}, nil
	case domain.ServiceLocal:
		if a.local == nil {
			return nil, fmt.Errorf("local library unavailable")
		}
		path, ok := a.local.FilePath(trackID)
		if !ok {
			return nil, fmt.Errorf("локальный трек не найден: %s", trackID)
		}
		return &audiofetcher.AudioStream{
			URL:    path,
			Format: "local",
		}, nil
	default:
		return nil, fmt.Errorf("источник %s пока не поддерживает прямое воспроизведение", service)
	}
}

// AddFavorite добавляет трек в локальные избранные.
func (a *App) AddFavorite(t domain.Track) error { return a.changeFavorite(t, true) }

// RemoveFavorite removes the favorite and records its behavior atomically.
func (a *App) RemoveFavorite(service string, trackID string) error {
	return a.changeFavorite(domain.Track{Service: domain.ServiceID(service), ID: trackID}, false)
}

// ListFavorites возвращает избранные треки.
func (a *App) ListFavorites() ([]domain.Track, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	return a.store.FavoriteList(a.ctx)
}

// --- Оповещения (колокольчик) ---

// pushNotification сохраняет оповещение в SQLite и уведомляет фронтенд событием
// notifications:changed, чтобы колокольчик перечитал список. Вызывается из
// backend при реальных событиях (истёк токен, завершение сканирования, ошибки
// воспроизведения и т.п.). Ошибки хранилища не роняют вызывающий код — только
// логируются, оповещения не критичны.
func (a *App) pushNotification(kind, title, message string) {
	if a.store == nil {
		return
	}
	row := store.NotificationRow{
		ID:          fmt.Sprintf("%d-%d", time.Now().UnixNano(), atomic.AddUint64(&notifCounter, 1)),
		Kind:        kind,
		Title:       title,
		Message:     message,
		CreatedAtMs: time.Now().UnixMilli(),
		Read:        false,
	}
	if err := a.store.NotificationAdd(a.ctx, row); err != nil {
		logging.L().Warn("не удалось сохранить оповещение", "err", err)
		return
	}
	if a.ctx != nil {
		a.platform.Emit(notificationsChangedEvent)
	}
}

// AddNotification сохраняет оповещение, инициированное с фронтенда (например,
// ошибка воспроизведения из audioEngine). kind — info/success/warning/error.
func (a *App) AddNotification(kind, title, message string) error {
	if a.store == nil {
		return nil
	}
	if strings.TrimSpace(kind) == "" {
		kind = "info"
	}
	a.pushNotification(kind, title, message)
	return nil
}

// ListNotifications возвращает последние оповещения (новые сверху), не более 50.
func (a *App) ListNotifications() ([]store.NotificationRow, error) {
	if a.store == nil {
		return []store.NotificationRow{}, nil
	}
	rows, err := a.store.NotificationList(a.ctx, 50)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []store.NotificationRow{}
	}
	return rows, nil
}

// MarkAllNotificationsRead помечает все оповещения прочитанными.
func (a *App) MarkAllNotificationsRead() error {
	if a.store == nil {
		return nil
	}
	if err := a.store.NotificationMarkAllRead(a.ctx); err != nil {
		return err
	}
	a.platform.Emit(notificationsChangedEvent)
	return nil
}

// RemoveNotification удаляет одно оповещение по id.
func (a *App) RemoveNotification(id string) error {
	if a.store == nil {
		return nil
	}
	if err := a.store.NotificationRemove(a.ctx, id); err != nil {
		return err
	}
	a.platform.Emit(notificationsChangedEvent)
	return nil
}

// ClearNotifications удаляет все оповещения.
func (a *App) ClearNotifications() error {
	if a.store == nil {
		return nil
	}
	if err := a.store.NotificationClear(a.ctx); err != nil {
		return err
	}
	a.platform.Emit(notificationsChangedEvent)
	return nil
}

// --- Рекомендации ---

// ListRecommendations возвращает до limit рекомендованных треков на основе
// истории и избранного (похожие артисты Last.fm при наличии ключа, иначе
// оффлайн-фолбэк по любимым артистам). Пустой список — если данных о вкусах
// ещё нет.
func (a *App) ListRecommendations(limit int) ([]domain.Track, error) {
	return a.listRecommendationsContext(a.ctx, limit)
}
func (a *App) listRecommendationsContext(parent context.Context, limit int) ([]domain.Track, error) {
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if a.reco == nil {
		return []domain.Track{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	tracks, err := a.reco.Recommendations(parent, limit)
	if err != nil {
		logging.L().Warn("рекомендации не удалось получить", "err", err)
		return nil, err
	}
	return tracks, nil
}

// RecommendationsAvailable сообщает, доступен ли онлайн-движок (граф похожести).
// Теперь фактически всегда true: при отсутствии ключа Last.fm работает
// бесключевой граф Deezer, поэтому рекомендации доступны без настройки.
func (a *App) RecommendationsAvailable() bool {
	return a.reco != nil && a.reco.OnlineAvailable()
}

// SetLastFMKey сохраняет API-ключ Last.fm и сразу применяет его к движку
// рекомендаций. С валидным ключом включается онлайн-режим (похожие
// артисты/треки cross-service); пустая строка возвращает в оффлайн-фолбэк.
// Бесплатный ключ выдаётся на last.fm/api/account/create.
func (a *App) SetLastFMKey(apiKey string) error {
	if a.reco == nil {
		return fmt.Errorf("движок рекомендаций недоступен")
	}
	apiKey = strings.TrimSpace(apiKey)
	a.reco.SetLastFMKey(apiKey)
	if a.store != nil {
		if err := a.store.SettingSet(a.ctx, keyLastFMAPIKey, apiKey); err != nil {
			return err
		}
	}
	// Сообщаем фронтенду, чтобы экран настроек и Home обновили статус без
	// перезагрузки.
	if a.ctx != nil {
		a.platform.Emit("lastfm:changed")
	}
	return nil
}

// LastFMConnected сообщает, задан ли именно ключ Last.fm (без раскрытия самого
// ключа). Отделено от RecommendationsAvailable: движок теперь онлайн и без ключа
// (через Deezer), но тумблер в настройках должен показывать статус Last.fm.
func (a *App) LastFMConnected() bool {
	return a.reco != nil && a.reco.LastFMAvailable()
}

// ListAutoMix возвращает авто-подборку: kind = "daily" («Микс дня») или
// "weekly" («Открытия недели»). Подборка стабильна в пределах суток/недели и
// обновляется сама. Пустой список — если данных о вкусах ещё нет.
func (a *App) ListAutoMix(kind string, limit int) ([]domain.Track, error) {
	return a.listAutoMixContext(a.ctx, kind, limit)
}
func (a *App) listAutoMixContext(parent context.Context, kind string, limit int) ([]domain.Track, error) {
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if a.reco == nil {
		return []domain.Track{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	tracks, err := a.reco.AutoMix(parent, recommendations.MixKind(kind), limit)
	if err != nil {
		logging.L().Warn("авто-подборку не удалось получить", "kind", kind, "err", err)
		return nil, err
	}
	return tracks, nil
}

// ListDailyMix — авто-подборка «Микс дня» (стабильна в течение суток).
func (a *App) ListDailyMix(limit int) ([]domain.Track, error) {
	return a.ListAutoMix(string(recommendations.MixDaily), limit)
}

// ListWeeklyDiscoveries — авто-подборка «Открытия недели» (стабильна в течение
// недели, уклон в менее знакомых артистов).
func (a *App) ListWeeklyDiscoveries(limit int) ([]domain.Track, error) {
	return a.ListAutoMix(string(recommendations.MixWeekly), limit)
}

// ListRelatedTracks возвращает до limit треков, похожих на seed — основа умной
// очереди (радио): когда очередь заканчивается, фронтенд дозаполняет её этими
// треками. Пустой список — если похожих не нашлось.
func (a *App) ListRelatedTracks(seed domain.Track, limit int) ([]domain.Track, error) {
	if a.reco == nil {
		return []domain.Track{}, nil
	}
	if limit <= 0 {
		limit = 15
	}
	tracks, err := a.reco.RelatedTracks(a.ctx, seed, limit)
	if err != nil {
		logging.L().Warn("похожие треки не удалось получить", "err", err)
		return []domain.Track{}, nil
	}
	return tracks, nil
}

// SetRecoFeedback сохраняет оценку рекомендации: score = 1 («нравится»),
// -1 («не нравится»), 0 (снять оценку). Повторный клик по той же кнопке фронтенд
// присылает как 0. Возвращает актуальную карту оценок «исполнитель|название» →
// оценка, чтобы UI подсветил кнопки без второго запроса.
//
// Оценка попадает в профиль вкусов: «нравится» усиливает исполнителя сильнее
// избранного, «не нравится» снижает его вес, а сам трек больше не предлагается.
func (a *App) SetRecoFeedback(artist, title string, score int) (map[string]int, error) {
	if a.reco == nil {
		return map[string]int{}, nil
	}
	state, err := a.reco.SetFeedback(a.ctx, artist, title, score)
	if err != nil {
		logging.L().Warn("оценку рекомендации не удалось сохранить", "artist", artist, "title", title, "err", err)
		return map[string]int{}, err
	}
	if a.ctx != nil {
		a.platform.Emit(recoChangedEvent)
	}
	return state, nil
}

// RecoFeedbackState отдаёт сохранённые оценки рекомендаций для подсветки кнопок
// «нравится»/«не нравится» на карточках.
func (a *App) RecoFeedbackState() (map[string]int, error) {
	if a.reco == nil {
		return map[string]int{}, nil
	}
	state, err := a.reco.FeedbackState(a.ctx)
	if err != nil {
		return map[string]int{}, nil
	}
	return state, nil
}

// ListNewReleases — «Радар новинок»: свежие релизы, агрегированные из
// источников, которые умеют их отдавать (реализуют domain.NewReleaser: Yandex с
// токеном, Spotify с ключами). Дедуп по паре артист+название. Результат
// кэшируется в reco_cache на 6 часов (ключ учитывает набор активных сервисов),
// чтобы не дёргать внешние API на каждый заход на главную. Пустой список — если
// ни один сервис не подключён.
//
// Перед выдачей список упорядочивается под профиль вкусов
// (Engine.PersonalizeReleases): сверху релизы исполнителей, которых
// пользователь слушает, дизлайкнутые исполнители исключаются. Содержимое при
// этом не подменяется — радар остаётся фактическим списком новинок.
func (a *App) ListNewReleases(limit int) ([]domain.Track, error) { return a.generateNewReleases(limit) }

// seedSignature — короткая устойчивая подпись набора затравок для ключа кэша
// радара. Порядок затравок не важен (их всё равно пересортирует
// PersonalizeReleases), поэтому сортируем перед хэшированием. Пустой набор даёт
// стабильный ключ «-», как было до засева по вкусу.
func seedSignature(seeds []string) string {
	if len(seeds) == 0 {
		return "-"
	}
	norm := make([]string, len(seeds))
	for i, s := range seeds {
		norm[i] = strings.ToLower(strings.TrimSpace(s))
	}
	sort.Strings(norm)
	h := fnv.New32a()
	for _, s := range norm {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	return fmt.Sprintf("%08x", h.Sum32())
}

// firstArtist возвращает первого артиста трека (или пустую строку).
func firstArtist(t domain.Track) string {
	if len(t.Artists) > 0 {
		return t.Artists[0]
	}
	return ""
}

// --- Настройки ---

// GetSetting возвращает значение настройки по ключу. Если ключа нет — пустая строка.
func (a *App) GetSetting(key string) (string, error) {
	if strings.HasPrefix(key, "intelligence.") || strings.HasPrefix(key, "cloud.") || strings.HasPrefix(key, "reco.v2.") || protectedIntegrationSetting(key) {
		return "", fmt.Errorf("private setting")
	}
	if a.store == nil {
		return "", fmt.Errorf("хранилище недоступно")
	}
	value, _, err := a.store.SettingGet(a.ctx, key)
	if err != nil {
		return "", err
	}
	return value, nil
}

// SetSetting сохраняет значение настройки по ключу.
func (a *App) SetSetting(key string, value string) error {
	if strings.HasPrefix(key, "intelligence.") || strings.HasPrefix(key, "cloud.") || strings.HasPrefix(key, "reco.v2.") || protectedIntegrationSetting(key) {
		return fmt.Errorf("private setting")
	}
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	if key == recommendations.EngineModeSetting {
		if value != "v1" && value != "v2" {
			return fmt.Errorf("неизвестная версия рекомендаций")
		}
		if err := a.store.SettingSet(a.ctx, key, value); err != nil {
			return err
		}
		a.invalidateRecommendationSettings(a.ctx)
		if a.platform != nil {
			a.platform.Emit(recommendationEngineChangedEvent, value)
		}
		return nil
	}
	return a.store.SettingSet(a.ctx, key, value)
}

func defaultPlaybackPreferences() identity.Preferences {
	v := identity.DefaultVersionPreferences()
	return identity.Preferences{Versions: &v, SourcePriority: map[domain.ServiceID]int{
		domain.ServiceVK:         0,
		domain.ServiceLocal:      20,
		domain.ServiceSoundCloud: 40,
		domain.ServiceYouTube:    30,
		domain.ServiceYandex:     0,
	}}
}

func (a *App) playbackPreferences() identity.Preferences {
	defaults := defaultPlaybackPreferences()
	if a.store == nil {
		return defaults
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	defaults.DisabledSources = map[domain.ServiceID]bool{}
	for id, enabled := range a.djSourcePolicy(ctx).Enabled {
		defaults.DisabledSources[id] = !enabled
	}
	value, found, err := a.store.SettingGet(ctx, keyPlaybackPreferences)
	if err != nil || !found || strings.TrimSpace(value) == "" {
		return defaults
	}
	var persisted PlaybackPreferences
	if json.Unmarshal([]byte(value), &persisted) != nil {
		return defaults
	}
	defaults.PreferLocal = persisted.PreferLocal
	defaults.PreferExplicit = persisted.PreferExplicit
	defaults.OfficialOnly = persisted.OfficialOnly
	if persisted.Versions != nil {
		defaults.Versions = persisted.Versions
	}
	defaults.DisabledSources = map[domain.ServiceID]bool{}
	for id, enabled := range a.djSourcePolicy(ctx).Enabled {
		defaults.DisabledSources[id] = !enabled
	}
	for service, priority := range persisted.SourcePriority {
		defaults.SourcePriority[domain.ServiceID(service)] = priority
	}
	return defaults
}

// GetPlaybackPreferences returns the effective preferences, including defaults
// for sources the user has not explicitly reordered.
func (a *App) GetPlaybackPreferences() PlaybackPreferences {
	preferences := a.playbackPreferences()
	priorities := make(map[string]int, len(preferences.SourcePriority))
	for service, priority := range preferences.SourcePriority {
		priorities[string(service)] = priority
	}
	return PlaybackPreferences{
		Versions:       preferences.Versions,
		PreferLocal:    preferences.PreferLocal,
		PreferExplicit: preferences.PreferExplicit,
		OfficialOnly:   preferences.OfficialOnly,
		SourcePriority: priorities,
	}
}

// SetPlaybackPreferences persists candidate-selection rules for future plays.
func (a *App) SetPlaybackPreferences(preferences PlaybackPreferences) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	if preferences.Versions != nil {
		p := preferences.Versions
		if p.ExplicitPolicy != "allow" && p.ExplicitPolicy != "avoid" && p.ExplicitPolicy != "only" {
			return fmt.Errorf("некорректное правило Explicit")
		}
	}
	payload, err := json.Marshal(preferences)
	if err != nil {
		return err
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := a.store.SettingSet(ctx, keyPlaybackPreferences, string(payload)); err != nil {
		return err
	}
	if a.reco != nil {
		a.invalidateRecommendationSettings(ctx)
	}
	return nil
}

// --- Yandex Music: токен ---

// SetYandexToken сохраняет OAuth-токен Yandex Music и сразу применяет его к
// адаптеру. С валидным токеном поиск идёт через официальный API, а треки
// разрешаются в прямой mp3-поток. Токен получают через yandex-music-token.
func (a *App) SetYandexToken(token string) error {
	token = strings.TrimSpace(token)
	ya, ok := a.registry[domain.ServiceYandex].(*yandex.Service)
	if !ok {
		return fmt.Errorf("адаптер Yandex Music недоступен")
	}
	ya.SetToken(token)
	a.clearSourceValidation(domain.ServiceYandex)
	if a.store != nil {
		if err := a.store.SettingSet(a.ctx, keyYandexToken, token); err != nil {
			return err
		}
	}
	// Сообщаем фронтенду об успешном подключении, чтобы боковая панель и
	// экран настроек обновили статус без перезагрузки.
	if a.ctx != nil {
		a.platform.Emit("yandex:connected")
		a.emitSourceStatusChanged()
	}
	if token != "" {
		a.pushNotification("success", "Yandex Music подключён", "Токен сохранён — поиск и воспроизведение доступны.")
	}
	return nil
}

// yandexTokenHelperURL — веб-приложение MarshalX для получения токена
// Яндекс Музыки. По документации yandex-music-token это основной путь для
// входа в аккаунт и копирования готового токена в приложение.
const yandexTokenHelperURL = "https://ym-token.marshal.dev/"

// StartYandexLogin открывает в системном браузере страницу получения токена
// Yandex Music. Пользователь авторизуется и копирует выданный токен, после
// чего вставляет его в настройках (см. SetYandexToken).
func (a *App) StartYandexLogin() error {
	if a.ctx == nil {
		return fmt.Errorf("приложение ещё не готово")
	}
	a.platform.OpenURL(yandexTokenHelperURL)
	return nil
}

// YandexTokenConnected сообщает фронтенду, подключён ли Yandex Music по токену
// (без раскрытия самого токена).
func (a *App) YandexTokenConnected() bool {
	ya, ok := a.registry[domain.ServiceYandex].(*yandex.Service)
	return ok && ya.HasToken()
}

// --- Spotify: client_id/secret ---

// SetSpotifyCredentials сохраняет client_id/secret Spotify и сразу применяет их
// к адаптеру. С валидными ключами поиск идёт через официальный Web API и
// доступен «Радар новинок»; без них Spotify работает через веб-поиск. Ключи
// получают в панели разработчика Spotify (developer.spotify.com/dashboard).
// Пустые значения возвращают адаптер к режиму веб-поиска.
func (a *App) SetSpotifyCredentials(clientID string, clientSecret string) error {
	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	sp, ok := a.registry[domain.ServiceSpotify].(*spotify.Service)
	if !ok {
		return fmt.Errorf("адаптер Spotify недоступен")
	}
	sp.SetCredentials(clientID, clientSecret)
	a.clearSourceValidation(domain.ServiceSpotify)
	if a.store != nil {
		if err := a.store.SettingSet(a.ctx, keySpotifyClientID, clientID); err != nil {
			return err
		}
		if err := a.store.SettingSet(a.ctx, keySpotifyClientSecret, clientSecret); err != nil {
			return err
		}
	}
	a.emitSourceStatusChanged()
	return nil
}

// SpotifyConnected сообщает, заданы ли ключи Spotify (без их раскрытия).
func (a *App) SpotifyConnected() bool {
	sp, ok := a.registry[domain.ServiceSpotify].(*spotify.Service)
	return ok && sp.HasCredentials()
}

// ListAccountConnections returns configuration/account state without exposing
// credentials. OAuth sign-in itself requires a Client ID supplied by the owner
// of the Cryon application in the provider developer console.
func (a *App) ListAccountConnections() ([]AccountConnectionStatus, error) {
	if a.store == nil || a.ctx == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	has := func(key string) bool { v, _, _ := a.store.SettingGet(a.ctx, key); return strings.TrimSpace(v) != "" }
	hasToken := func(id domain.ServiceID) bool {
		t, ok, _ := a.store.TokenGet(a.ctx, id)
		return ok && strings.TrimSpace(t.AccessToken) != ""
	}
	return []AccountConnectionStatus{
		{Service: "yandex", Name: "Yandex Music", OAuthConfigured: true, AccountConnected: a.YandexTokenConnected(), CanImportLibrary: a.YandexTokenConnected(), SetupHint: "Войдите через кнопку Yandex Music и вставьте выданный токен."},
		{Service: "spotify", Name: "Spotify", OAuthConfigured: has(keySpotifyOAuthClientID), AccountConnected: hasToken(domain.ServiceSpotify), CanImportLibrary: hasToken(domain.ServiceSpotify), SetupHint: "Укажите OAuth Client ID приложения типа Desktop app, затем войдите через браузер. Будут импортированы Liked Songs."},
		{Service: "youtube", Name: "YouTube Music", OAuthConfigured: has(keyYouTubeOAuthClientID), AccountConnected: hasToken(domain.ServiceYouTube), CanImportLibrary: false, SetupHint: "Укажите OAuth Client ID типа Desktop app из Google Cloud. Импорт коллекции будет добавлен после авторизации."},
		{Service: "soundcloud", Name: "SoundCloud", OAuthConfigured: has(keySoundCloudOAuthClientID) && has(keySoundCloudOAuthSecret), AccountConnected: hasToken(domain.ServiceSoundCloud), CanImportLibrary: false, SetupHint: "Укажите OAuth Client ID и Client Secret приложения SoundCloud. Для личной коллекции требуется одобренное OAuth-приложение."},
	}, nil
}

// SetOAuthApplicationConfig saves provider application credentials locally.
// Tokens of listener accounts are separate and never returned to the UI.
func (a *App) SetOAuthApplicationConfig(service, clientID, clientSecret string) error {
	if a.store == nil || a.ctx == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	clientID, clientSecret = strings.TrimSpace(clientID), strings.TrimSpace(clientSecret)
	var idKey, secretKey string
	switch domain.ServiceID(service) {
	case domain.ServiceSpotify:
		idKey = keySpotifyOAuthClientID
	case domain.ServiceYouTube:
		idKey = keyYouTubeOAuthClientID
	case domain.ServiceSoundCloud:
		idKey, secretKey = keySoundCloudOAuthClientID, keySoundCloudOAuthSecret
	default:
		return fmt.Errorf("OAuth-настройка для %q не поддерживается", service)
	}
	if err := a.store.SettingSet(a.ctx, idKey, clientID); err != nil {
		return err
	}
	if secretKey != "" {
		if err := a.store.SettingSet(a.ctx, secretKey, clientSecret); err != nil {
			return err
		}
	}
	a.emitSourceStatusChanged()
	return nil
}

// --- SoundCloud: client_id ---

// SetSoundCloudClientID сохраняет client_id SoundCloud и сразу применяет его к
// адаптеру. Ключ необязателен — client_id определяется автоматически со страниц
// SoundCloud, — но заданный вручную надёжнее (автоопределение иногда ломается).
// Пустая строка возвращает адаптер к автоопределению.
func (a *App) SetSoundCloudClientID(clientID string) error {
	clientID = strings.TrimSpace(clientID)
	sc, ok := a.registry[domain.ServiceSoundCloud].(*soundcloud.Service)
	if !ok {
		return fmt.Errorf("адаптер SoundCloud недоступен")
	}
	sc.SetClientID(clientID)
	if a.store != nil {
		if err := a.store.SettingSet(a.ctx, keySoundCloudClientID, clientID); err != nil {
			return err
		}
	}
	a.emitSourceStatusChanged()
	return nil
}

// SoundCloudClientIDSet сообщает, задан ли client_id SoundCloud вручную.
func (a *App) SoundCloudClientIDSet() bool {
	sc, ok := a.registry[domain.ServiceSoundCloud].(*soundcloud.Service)
	return ok && sc.HasClientID()
}

// --- YouTube: API-ключ ---

// SetYouTubeAPIKey сохраняет ключ YouTube Data API и сразу применяет его к
// адаптеру. Ключ необязателен — поиск работает через Bing и парсинг страниц, —
// но с ним выдача стабильнее. Пустая строка возвращает бесключевой режим.
func (a *App) SetYouTubeAPIKey(apiKey string) error {
	apiKey = strings.TrimSpace(apiKey)
	yt, ok := a.registry[domain.ServiceYouTube].(*youtube.Service)
	if !ok {
		return fmt.Errorf("адаптер YouTube недоступен")
	}
	yt.SetAPIKey(apiKey)
	a.clearSourceValidation(domain.ServiceYouTube)
	if a.store != nil {
		if err := a.store.SettingSet(a.ctx, keyYouTubeAPIKey, apiKey); err != nil {
			return err
		}
	}
	a.emitSourceStatusChanged()
	return nil
}

// YouTubeAPIKeySet сообщает, задан ли ключ YouTube Data API.
func (a *App) YouTubeAPIKeySet() bool {
	yt, ok := a.registry[domain.ServiceYouTube].(*youtube.Service)
	return ok && yt.HasAPIKey()
}

// --- История прослушивания ---

// AddHistory записывает трек в историю прослушивания.
func (a *App) AddHistory(t domain.Track) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	return a.store.HistoryAdd(a.ctx, t)
}

// HistoryItem — запись истории для фронтенда: трек и время воспроизведения.
type HistoryItem struct {
	Track      domain.Track `json:"track"`
	PlayedAtMs int64        `json:"playedAtMs"`
}

// ListHistory возвращает историю прослушивания (по умолчанию до 200 записей).
func (a *App) ListHistory() ([]HistoryItem, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	rows, err := a.store.HistoryList(a.ctx, 200)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, HistoryItem{Track: r.Track, PlayedAtMs: r.PlayedAtMs})
	}
	return out, nil
}

// ClearHistory очищает историю прослушивания.
func (a *App) ClearHistory() error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	return a.store.HistoryClear(a.ctx)
}

// ResetAllData очищает ВСЕ пользовательские данные: историю, избранное,
// плейлисты, локальную библиотеку, настройки, токены источников и кэш
// рекомендаций. Возвращает приложение к «чистому аккаунту» — удобно перед
// передачей другому пользователю. Токены Yandex/Last.fm тоже сбрасываются,
// так что источники вернутся в режим веб-поиска до повторного подключения.
//
// NOTE: добавлено koda.
func (a *App) ResetAllData() error {
	a.dj.Lock()
	if a.dj.cancel != nil {
		a.dj.cancel()
	}
	done := a.dj.done
	a.dj.ready = nil
	a.dj.pending = nil
	a.dj.Unlock()
	if done != nil {
		<-done
	}
	a.dj.Lock()
	a.dj.day = ""
	a.dj.used = 0
	a.dj.tokens = 0
	a.dj.prepared = 0
	a.dj.fallbacks = 0
	a.dj.cooldown = time.Time{}
	a.dj.state = ""
	a.dj.Unlock()
	a.vkWebLogin.Lock()
	if attempt := a.vkWebLogin.current; attempt != nil {
		attempt.cancel()
		attempt.State = "cancelled"
	}
	a.vkWebLogin.Unlock()
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	if err := a.store.ResetAllData(a.ctx); err != nil {
		return err
	}
	// Сбрасываем адаптеры в рантайме, чтобы не ждать перезапуска.
	if provider, ok := a.registry[domain.ServiceVK].(*vkweb.Service); ok {
		provider.SetSession(vkweb.Session{})
	}
	if ya, ok := a.registry[domain.ServiceYandex].(*yandex.Service); ok {
		ya.SetToken("")
	}
	if sp, ok := a.registry[domain.ServiceSpotify].(*spotify.Service); ok {
		sp.SetCredentials("", "")
	}
	if sc, ok := a.registry[domain.ServiceSoundCloud].(*soundcloud.Service); ok {
		sc.SetClientID("")
	}
	if yt, ok := a.registry[domain.ServiceYouTube].(*youtube.Service); ok {
		yt.SetAPIKey("")
	}
	if a.reco != nil {
		a.reco.SetLastFMKey("")
	}
	if a.local != nil {
		a.local.Replace(nil)
	}
	if a.ctx != nil {
		a.emitSourceStatusChanged()
		a.platform.Emit(favoritesChangedEvent)
		a.platform.Emit("lastfm:changed")
		a.platform.Emit("yandex:connected")
	}
	return nil
}

// --- Пользовательские плейлисты ---

// CreatePlaylist создаёт новый пользовательский плейлист.
func (a *App) CreatePlaylist(title string, description string) (domain.UserPlaylist, error) {
	if a.store == nil {
		return domain.UserPlaylist{}, fmt.Errorf("хранилище недоступно")
	}
	p, err := a.store.PlaylistCreate(a.ctx, title, description)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return p, err
}

// ListPlaylists возвращает все пользовательские плейлисты.
func (a *App) ListPlaylists() ([]domain.UserPlaylist, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	return a.store.PlaylistList(a.ctx)
}

// UpdatePlaylist обновляет название и описание плейлиста.
func (a *App) UpdatePlaylist(id string, title string, description string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	err := a.store.PlaylistUpdate(a.ctx, id, title, description)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return err
}

// DeletePlaylist удаляет плейлист вместе с его треками.
func (a *App) DeletePlaylist(id string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	err := a.store.PlaylistDelete(a.ctx, id)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return err
}

// ListPlaylistTracks возвращает треки плейлиста.
func (a *App) ListPlaylistTracks(playlistID string) ([]domain.Track, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	return a.store.PlaylistTracks(a.ctx, playlistID)
}

// AddTrackToPlaylist добавляет трек в плейлист.
func (a *App) AddTrackToPlaylist(playlistID string, t domain.Track) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	err := a.store.PlaylistAddTrack(a.ctx, playlistID, t)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return err
}

// RemoveTrackFromPlaylist убирает трек из плейлиста.
func (a *App) RemoveTrackFromPlaylist(playlistID string, service string, trackID string) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	err := a.store.PlaylistRemoveTrack(a.ctx, playlistID, domain.ServiceID(service), trackID)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return err
}

// ReorderPlaylistTracks задаёт новый порядок треков плейлиста. keys — пары
// service/trackID в желаемом порядке (drag-and-drop на фронтенде).
func (a *App) ReorderPlaylistTracks(playlistID string, keys []store.PlaylistTrackKey) error {
	if a.store == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	err := a.store.PlaylistReorder(a.ctx, playlistID, keys)
	if err == nil && a.platform != nil {
		a.platform.Emit("playlists:changed")
	}
	return err
}

// ListSources возвращает идентификаторы всех подключённых источников.
func (a *App) ListSources() []string {
	out := make([]string, 0, len(a.registry))
	for id := range a.registry {
		out = append(out, string(id))
	}
	sort.Strings(out)
	return out
}

// SourceStatus — реальное состояние источника для боковой панели.
// Level описывает готовность тремя градациями (см. ниже), Connected
// сохранён для обратной совместимости (true для "ok" и "limited").
type SourceStatus struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
	// Level: "ok" — полностью работает (поиск + прямой поток);
	// "limited" — работает частично (только веб-поиск/внешние ссылки, без
	// прямого потока или без API-ключа); "off" — не подключён/заглушка.
	Level string `json:"level"`
	// Error содержит результат последней явной проверки соединения.
	Error string `json:"error,omitempty"`
}

// Градации статуса источника.
const (
	sourceOK      = "ok"
	sourceLimited = "limited"
	sourceOff     = "off"
)

// ListSourceStatus сообщает, насколько каждый источник готов к работе:
//   - "ok" (зелёный): поиск и прямой поток работают. YouTube и SoundCloud
//     играют напрямую без ключей; Yandex — с валидным токеном; локальная
//     музыка — если добавлена хотя бы одна папка.
//   - "limited" (жёлтый): источник работает частично. Spotify отдаёт только
//     внешние ссылки (поиск есть, прямого потока нет); Yandex без токена
//     живёт на веб-поиске; локальная библиотека без папок пуста.
//   - "off" (красный): источник недоступен.
func (a *App) ListSourceStatus() []SourceStatus {
	a.statusMu.RLock()
	validationErrors := make(map[domain.ServiceID]string, len(a.validationErrors))
	for id, message := range a.validationErrors {
		validationErrors[id] = message
	}
	runtimeErrors := make(map[domain.ServiceID]string, len(a.runtimeErrors))
	for id, message := range a.runtimeErrors {
		runtimeErrors[id] = message
	}
	a.statusMu.RUnlock()

	levels := a.configLevels()

	out := make([]SourceStatus, 0, len(a.registry))
	for id := range a.registry {
		level := levels[id]
		// Явная проверка ключей приоритетнее live-сбоя: если пользователь
		// только что проверил токен и он невалиден — показываем именно это.
		errMsg := validationErrors[id]
		if errMsg == "" {
			errMsg = runtimeErrors[id]
		}
		if errMsg != "" {
			level = sourceOff
		}
		if id == domain.ServiceVK {
			if provider, ok := a.registry[id].(*vkweb.Service); ok && provider.HasToken() {
				if limited := provider.RateLimit(); limited != nil {
					level, errMsg = sourceLimited, limited.Error()
				}
			}
		}
		if level == "" {
			level = sourceOff
		}
		out = append(out, SourceStatus{
			ID:        string(id),
			Connected: level != sourceOff,
			Level:     level,
			Error:     errMsg,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ValidateSource проверяет настроенные учётные данные источника реальным API.
// Бесключевые веб-поиски не проверяются: их доступность меняется у внешних
// поисковиков и не является состоянием сохранённого подключения.
func (a *App) ValidateSource(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var err error
	switch domain.ServiceID(id) {
	case domain.ServiceVK:
		if provider, ok := a.registry[domain.ServiceVK].(*vkweb.Service); ok {
			err = provider.ValidateToken(ctx)
		} else {
			err = fmt.Errorf("ВК Музыка недоступна")
		}
	case domain.ServiceYandex:
		if s, ok := a.registry[domain.ServiceYandex].(*yandex.Service); ok {
			err = s.ValidateToken(ctx)
		} else {
			err = fmt.Errorf("адаптер Yandex Music недоступен")
		}
	case domain.ServiceSpotify:
		if s, ok := a.registry[domain.ServiceSpotify].(*spotify.Service); ok {
			err = s.ValidateCredentials(ctx)
		} else {
			err = fmt.Errorf("адаптер Spotify недоступен")
		}
	case domain.ServiceYouTube:
		if s, ok := a.registry[domain.ServiceYouTube].(*youtube.Service); ok {
			if s.HasAPIKey() {
				err = s.ValidateAPIKey(ctx)
			}
		} else {
			err = fmt.Errorf("адаптер YouTube Music недоступен")
		}
	default:
		return fmt.Errorf("проверка для источника %q недоступна", id)
	}
	if err != nil {
		a.statusMu.Lock()
		a.validationErrors[domain.ServiceID(id)] = err.Error()
		a.statusMu.Unlock()
		a.emitSourceStatusChanged()
		a.pushNotification("error", "Не удалось проверить подключение", fmt.Sprintf("%s: %v", id, err))
		return err
	}
	a.statusMu.Lock()
	delete(a.validationErrors, domain.ServiceID(id))
	delete(a.runtimeErrors, domain.ServiceID(id))
	a.statusMu.Unlock()
	a.emitSourceStatusChanged()
	return nil
}

func (a *App) clearSourceValidation(id domain.ServiceID) {
	a.statusMu.Lock()
	delete(a.validationErrors, id)
	delete(a.runtimeErrors, id)
	a.statusMu.Unlock()
}

// --- Локальная библиотека ---

// PickMusicFolder открывает системный диалог выбора папки и возвращает
// выбранный путь. Пустая строка — пользователь отменил выбор.
func (a *App) PickMusicFolder() (string, error) {
	return a.platform.PickDirectory("Выберите папку с музыкой")
}

// AddLocalFolder добавляет папку в список источников локальной музыки
// и сразу её сканирует.
func (a *App) AddLocalFolder(path string) ([]domain.Track, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	if err := a.store.LocalFolderAdd(a.ctx, path); err != nil {
		return nil, err
	}
	return a.RescanLocalLibrary()
}

// RemoveLocalFolder убирает папку из источников и пересканирует библиотеку.
func (a *App) RemoveLocalFolder(path string) ([]domain.Track, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	if err := a.store.LocalFolderRemove(a.ctx, path); err != nil {
		return nil, err
	}
	return a.RescanLocalLibrary()
}

// ListLocalFolders возвращает папки-источники локальной музыки.
func (a *App) ListLocalFolders() ([]string, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	return a.store.LocalFolderList(a.ctx)
}

// RescanLocalLibrary пересканирует все папки-источники, обновляет индекс
// и кэш в БД, затем возвращает актуальную библиотеку.
func (a *App) RescanLocalLibrary() ([]domain.Track, error) {
	if a.store == nil {
		return nil, fmt.Errorf("хранилище недоступно")
	}
	folders, err := a.store.LocalFolderList(a.ctx)
	if err != nil {
		return nil, err
	}

	// Одна и та же композиция может попасть в обход дважды, если пользователь
	// добавил и Music, и вложенную в неё папку. Сначала устраняем точные дубли
	// файла по каноническому пути, затем — одинаковые метаданные (title/artist/
	// album). Второй фильтр намеренно консервативен: без совпадения альбома
	// разные версии одной песни остаются в библиотеке.
	all := make([]local.LocalTrack, 0)
	seenPaths := make(map[string]struct{})
	seenMetadata := make(map[string]struct{})
	var scanErrors int
	for _, folder := range folders {
		tracks, serr := local.ScanFolder(a.ctx, folder)
		if serr != nil {
			logging.L().Warn("сканирование папки завершилось с ошибкой", "folder", folder, "err", serr)
			scanErrors++
		}
		for _, track := range tracks {
			canonicalPath := filepath.Clean(track.FilePath)
			if resolved, err := filepath.EvalSymlinks(canonicalPath); err == nil {
				canonicalPath = resolved
			}
			pathKey := strings.ToLower(canonicalPath)
			metadataKey := strings.Join([]string{
				strings.ToLower(strings.TrimSpace(track.Title)),
				strings.ToLower(strings.TrimSpace(strings.Join(track.Artists, ","))),
			}, "\x00")
			if _, duplicate := seenPaths[pathKey]; duplicate {
				continue
			}
			if strings.TrimSpace(track.Title) != "" && len(track.Artists) > 0 {
				if _, duplicate := seenMetadata[metadataKey]; duplicate {
					continue
				}
				seenMetadata[metadataKey] = struct{}{}
			}
			seenPaths[pathKey] = struct{}{}
			all = append(all, track)
		}
	}
	a.local.Replace(all)

	// Обновляем кэш в БД.
	rows := make([]store.LocalTrackRow, 0, len(all))
	for _, t := range all {
		rows = append(rows, store.LocalTrackRow{
			ID:       t.ID,
			Title:    t.Title,
			Artists:  t.Artists,
			Album:    t.Album,
			FilePath: t.FilePath,
		})
	}
	if err := a.store.LocalTrackReplaceAll(a.ctx, rows); err != nil {
		logging.L().Warn("не удалось сохранить кэш локальной библиотеки", "err", err)
	}
	a.emitSourceStatusChanged()

	// Оповещение о завершении сканирования локальной библиотеки (задача 24).
	if scanErrors > 0 {
		a.pushNotification(
			"warning",
			"Сканирование завершено с ошибками",
			fmt.Sprintf("Найдено треков: %d. Часть папок (%d) не удалось прочитать.", len(all), scanErrors),
		)
	} else {
		a.pushNotification(
			"success",
			"Локальная библиотека обновлена",
			fmt.Sprintf("Просканировано треков: %d.", len(all)),
		)
	}

	return a.ListLocalTracks(), nil
}

// ListLocalTracks возвращает все треки локальной библиотеки.
func (a *App) ListLocalTracks() []domain.Track {
	if a.local == nil {
		return []domain.Track{}
	}
	items := a.local.All()
	out := make([]domain.Track, 0, len(items))
	for _, t := range items {
		out = append(out, t.Track)
	}
	return out
}

// GetLocalCover возвращает обложку локального трека как data-URL
// (base64), пригодный для тега <img>. Пусто, если обложки нет.
func (a *App) GetLocalCover(trackID string) (string, error) {
	data, mime, err := a.local.Cover(trackID)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", nil
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// --- Управление воспроизведением (mpv) ---

// PlayerBackendAvailable сообщает, доступно ли воспроизведение через mpv.
// Если false — фронтенд должен играть поток сам (HTML5 audio).
func (a *App) PlayerBackendAvailable() bool {
	return a.player.Available()
}

// PlayerPlay начинает воспроизведение потока через mpv.
func (a *App) PlayerPlay(trackID string, streamURL string) error {
	return a.player.Play(trackID, streamURL)
}

func (a *App) PlayerPlayAt(trackID string, streamURL string, positionS float64) error {
	return a.player.PlayAt(trackID, streamURL, positionS)
}

// PlayerPause ставит на паузу.
func (a *App) PlayerPause() error { return a.player.Pause() }

// PlayerResume снимает с паузы.
func (a *App) PlayerResume() error { return a.player.Resume() }

// PlayerStop останавливает воспроизведение.
func (a *App) PlayerStop() error { return a.player.Stop() }

// PlayerSeek перематывает на позицию в секундах.
func (a *App) PlayerSeek(positionS float64) error { return a.player.Seek(positionS) }

// PlayerSetVolume задаёт громкость 0..100.
func (a *App) PlayerSetVolume(volume int) error { return a.player.SetVolume(volume) }

// PlayerSetEqualizer задаёт усиления полос эквалайзера (дБ) для mpv. Пустой
// срез/все нули — фильтр снимается. Ошибку глушить не нужно: без mpv метод
// просто ничего не делает.
func (a *App) PlayerSetEqualizer(gains []float64) error { return a.player.SetEqualizer(gains) }

// PlayerSetNormalize включает/выключает нормализацию громкости (dynaudnorm) для
// mpv. Без mpv метод ничего не делает (нормализация встроенного плеера — на
// стороне фронтенда через Web Audio).
func (a *App) PlayerSetNormalize(enabled bool) error { return a.player.SetNormalize(enabled) }

// PlayerStatus возвращает текущее состояние плеера.
func (a *App) PlayerStatus() playback.Status { return a.player.Status() }

// GetLyrics возвращает текст песни (по возможности синхронизированный, LRC) из
// lrclib.net. artist/title обязательны; album и durationS уточняют совпадение.
// «Не найдено» — это Found:false, а не ошибка; ошибка только при сетевом сбое.
func (a *App) GetLyrics(artist, title, album string, durationS int) (lyrics.Result, error) {
	if a.lyrics == nil {
		return lyrics.Result{}, nil
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.lyrics.Get(ctx, artist, title, album, durationS)
}

// GetArtist собирает страницу исполнителя: фото, популярные треки и релизы
// (альбомы/синглы). Стратегия мультисервиса: структурированный каталог (альбомы,
// синглы, фото, реальный топ) берётся у первого доступного ArtistBrowser
// (Yandex с токеном), а популярные треки дополняются мультипоиском по рабочим
// источникам. По требованию продукта в топ в первую очередь попадают
// «нецензурные» версии с YouTube/SoundCloud, поэтому найденные поиском треки
// идут раньше каталожных, а каталог лишь дозаполняет пропуски.
func (a *App) GetArtist(name string) (domain.ArtistInfo, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.getArtistContext(ctx, name)
}

func (a *App) getArtistContext(ctx context.Context, name string) (domain.ArtistInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.ArtistInfo{}, fmt.Errorf("пустое имя исполнителя")
	}

	info := domain.ArtistInfo{Name: name}

	// 1. Структурированный каталог: альбомы/синглы/фото/реальный топ.
	//    Приоритет: Yandex (богатый каталог по токену) → YouTube Music (через
	//    yt-dlp, без токенов) → Spotify. Берём первый, отдавший релизы.
	for _, id := range []domain.ServiceID{domain.ServiceYandex, domain.ServiceYouTube, domain.ServiceSoundCloud, domain.ServiceSpotify} {
		svc, ok := a.registry[id]
		if !ok {
			continue
		}
		browser, ok := svc.(domain.ArtistBrowser)
		if !ok {
			continue
		}
		cat, err := browser.GetArtist(ctx, name)
		if err != nil {
			logging.L().Debug("get-artist: каталог недоступен", "service", id, "err", err)
			continue
		}
		if len(cat.TopTracks) == 0 && len(cat.Albums) == 0 && len(cat.Singles) == 0 {
			continue
		}
		// A provider may know the artist's top tracks but have no structured
		// releases. Keep those tracks as a fallback and continue looking for a
		// real catalog in the next provider (YouTube Music/SoundCloud).
		if len(cat.Albums) == 0 && len(cat.Singles) == 0 {
			if len(info.TopTracks) == 0 {
				info.Name = firstNonEmptyStr(cat.Name, info.Name)
				info.ArtworkURL = cat.ArtworkURL
				info.TopTracks = cat.TopTracks
			}
			continue
		}
		info.Name = firstNonEmptyStr(cat.Name, info.Name)
		info.Service = id
		info.ArtworkURL = cat.ArtworkURL
		info.Albums = cat.Albums
		info.Singles = cat.Singles
		info.AppearsOn = cat.AppearsOn
		info.TopTracks = cat.TopTracks
		break
	}

	// 2. Мультипоиск по рабочим источникам — уточняет топ-треки (uncensored,
	//    с обложками) и даёт запасной путь, если структурированного каталога нет.
	found, _ := a.searchInSourcesContext(ctx, name, []string{
		string(domain.ServiceYouTube),
		string(domain.ServiceSoundCloud),
		string(domain.ServiceYandex),
	})
	searchTracks := filterTracksByArtist(found, name)

	// Поисковые треки идут первыми (нецензурные версии в приоритете), каталог
	// лишь дозаполняет уникальные по названию позиции.
	info.TopTracks = mergeTopTracks(searchTracks, info.TopTracks, 20)

	// Фото: если каталог не дал — берём первую доступную обложку трека.
	if info.ArtworkURL == "" {
		for _, t := range info.TopTracks {
			if t.ArtworkURL != "" {
				info.ArtworkURL = t.ArtworkURL
				break
			}
		}
	}

	// 3. Если каталога не было — соберём альбомы/синглы из результатов поиска.
	if len(info.Albums) == 0 && len(info.Singles) == 0 {
		info.Albums, info.Singles = deriveReleasesFromTracks(searchTracks)
	}

	return info, nil
}

// GetAlbumTracks возвращает трек-лист релиза по его ID. Работает для источников
// со структурированным каталогом (ArtistBrowser); для остальных — пусто.
func (a *App) GetAlbumTracks(service string, albumID string) ([]domain.Track, error) {
	svc, ok := a.registry[domain.ServiceID(service)]
	if !ok {
		return []domain.Track{}, nil
	}
	browser, ok := svc.(domain.ArtistBrowser)
	if !ok {
		return []domain.Track{}, nil
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	tracks, err := browser.AlbumTracks(ctx, albumID)
	if err != nil {
		return nil, err
	}
	return tracks, nil
}

// ResolveAlbum добирает полный трек-лист альбома по паре «исполнитель +
// название». Нужен странице альбома, открытой из поиска: там альбом собран из
// отдельных найденных треков и не имеет ID каталога, поэтому показывался лишь
// один-два трека. Спрашиваем источники по порядку борьбы с цензурой
// (SoundCloud → Yandex → YouTube Music) и берём первый непустой трек-лист.
// «Не нашли» — это пустой срез без ошибки: страница честно оставит найденное.
func (a *App) ResolveAlbum(artist, title string) ([]domain.Track, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return []domain.Track{}, nil
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// Порядок продиктован борьбой с цензурой: SoundCloud отдаёт нецензурные
	// версии и опрашивается первым, затем богатый каталог Yandex, затем YouTube.
	for _, id := range []domain.ServiceID{domain.ServiceSoundCloud, domain.ServiceYandex, domain.ServiceYouTube} {
		svc, ok := a.registry[id]
		if !ok {
			continue
		}
		resolver, ok := svc.(domain.AlbumResolver)
		if !ok {
			continue
		}
		tracks, err := resolver.ResolveAlbum(ctx, artist, title)
		if err != nil {
			logging.L().Debug("resolve-album: источник недоступен", "service", id, "err", err)
			continue
		}
		if len(tracks) > 0 {
			return tracks, nil
		}
	}
	return []domain.Track{}, nil
}

// --- Вспомогательные функции страницы исполнителя ---

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// normalizeArtistKey приводит имя/название к сравнимому виду (нижний регистр,
// схлопнутые пробелы) для нестрогого сопоставления исполнителей и дедупа.
func normalizeArtistKey(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// filterTracksByArtist оставляет треки, у которых имя исполнителя нестрого
// совпадает с искомым (одно содержит другое) — так «GUF» матчит «Guf» и
// «Alex "Guf" Dolmatov», но отсекает совсем посторонних артистов из выдачи.
func filterTracksByArtist(tracks []domain.Track, name string) []domain.Track {
	want := normalizeArtistKey(name)
	if want == "" {
		return nil
	}
	out := make([]domain.Track, 0, len(tracks))
	for _, t := range tracks {
		for _, a := range t.Artists {
			key := normalizeArtistKey(a)
			if key == "" {
				continue
			}
			if key == want || strings.Contains(key, want) || strings.Contains(want, key) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// mergeTopTracks объединяет два списка треков, отбрасывая дубли по
// «исполнитель|название», сохраняя порядок (primary раньше secondary) и обрезая
// до limit. Пустые названия пропускаются.
func mergeTopTracks(primary, secondary []domain.Track, limit int) []domain.Track {
	seen := make(map[string]bool)
	out := make([]domain.Track, 0, limit)
	add := func(list []domain.Track) {
		for _, t := range list {
			if len(out) >= limit {
				return
			}
			title := normalizeArtistKey(t.Title)
			if title == "" {
				continue
			}
			artist := ""
			if len(t.Artists) > 0 {
				artist = normalizeArtistKey(t.Artists[0])
			}
			key := artist + "|" + title
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, t)
		}
	}
	add(primary)
	add(secondary)
	return out
}

// deriveReleasesFromTracks эвристически собирает альбомы и синглы из плоского
// списка треков (запасной путь, когда структурированного каталога нет).
// Треки с одинаковым названием альбома группируются в альбом; одиночные —
// в синглы. Обложка релиза — первая непустая обложка его треков.
func deriveReleasesFromTracks(tracks []domain.Track) (albums []domain.Album, singles []domain.Album) {
	type group struct {
		title    string
		artist   string
		cover    string
		external string
		service  domain.ServiceID
		count    int
	}
	order := make([]string, 0)
	groups := make(map[string]*group)
	for _, t := range tracks {
		album := strings.TrimSpace(t.Album)
		if album == "" {
			continue
		}
		key := normalizeArtistKey(album)
		g, ok := groups[key]
		if !ok {
			artist := ""
			if len(t.Artists) > 0 {
				artist = t.Artists[0]
			}
			g = &group{title: album, artist: artist, service: t.Service}
			groups[key] = g
			order = append(order, key)
		}
		g.count++
		if g.cover == "" && t.ArtworkURL != "" {
			g.cover = t.ArtworkURL
		}
		if g.external == "" && t.ExternalURL != "" {
			g.external = t.ExternalURL
		}
	}
	for _, key := range order {
		g := groups[key]
		kind := "album"
		if g.count <= 1 {
			kind = "single"
		} else if g.count <= 4 {
			kind = "ep"
		}
		al := domain.Album{
			Service:     g.service,
			Title:       g.title,
			Artist:      g.artist,
			ArtworkURL:  g.cover,
			Kind:        kind,
			TrackCount:  g.count,
			ExternalURL: g.external,
		}
		if kind == "single" {
			singles = append(singles, al)
		} else {
			albums = append(albums, al)
		}
	}
	return albums, singles
}
