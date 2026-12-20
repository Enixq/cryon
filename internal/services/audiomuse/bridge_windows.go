//go:build windows

package audiomuse

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	localBridgeURL      = "http://127.0.0.1:4520"
	localBridgeApp      = "AudioMuse-AI-Local-Bridge"
	localBridgeUsername = "cryon"
	localBridgePassword = "cryon-local"
)

type LocalBridgeInfo struct {
	URL      string
	Username string
	Password string
}

type localBridgeStatus struct {
	App       string `json:"app"`
	SetupDone bool   `json:"setupDone"`
}

func LocalBridgeAvailable() bool {
	_, ok := findLocalBridge()
	return ok
}

func EnsureLocalBridge(ctx context.Context, musicDir string) (LocalBridgeInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	musicDir = strings.TrimSpace(musicDir)
	if musicDir == "" {
		return LocalBridgeInfo{}, fmt.Errorf("AudioMuse Local Bridge: папка музыки не задана")
	}
	if info, err := os.Stat(musicDir); err != nil || !info.IsDir() {
		if err == nil {
			err = os.ErrInvalid
		}
		return LocalBridgeInfo{}, fmt.Errorf("AudioMuse Local Bridge: папка музыки недоступна: %w", err)
	}

	state, running, err := readLocalBridgeState(ctx)
	if err != nil {
		return LocalBridgeInfo{}, err
	}
	if !running {
		if err := startLocalBridge(); err != nil {
			return LocalBridgeInfo{}, err
		}
		state, err = waitForLocalBridge(ctx)
		if err != nil {
			return LocalBridgeInfo{}, err
		}
	}
	if state.App != localBridgeApp {
		return LocalBridgeInfo{}, fmt.Errorf("AudioMuse Local Bridge: порт 4520 занят другим сервисом")
	}
	if !state.SetupDone {
		if err := configureLocalBridge(ctx, musicDir); err != nil {
			return LocalBridgeInfo{}, err
		}
	}
	return LocalBridgeInfo{URL: localBridgeURL, Username: localBridgeUsername, Password: localBridgePassword}, nil
}

func readLocalBridgeState(ctx context.Context) (localBridgeStatus, bool, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, localBridgeURL+"/api/state", nil)
	if err != nil {
		return localBridgeStatus{}, false, err
	}
	response, err := (&http.Client{Timeout: 2 * time.Second}).Do(request)
	if err != nil {
		return localBridgeStatus{}, false, nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, response.Body)
		return localBridgeStatus{}, true, fmt.Errorf("AudioMuse Local Bridge: HTTP %d при проверке состояния", response.StatusCode)
	}
	var state localBridgeStatus
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		return localBridgeStatus{}, true, fmt.Errorf("AudioMuse Local Bridge: некорректный ответ состояния: %w", err)
	}
	return state, true, nil
}

func waitForLocalBridge(ctx context.Context) (localBridgeStatus, error) {
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, running, err := readLocalBridgeState(ctx)
		if err != nil {
			return localBridgeStatus{}, err
		}
		if running {
			return state, nil
		}
		select {
		case <-ctx.Done():
			return localBridgeStatus{}, ctx.Err()
		case <-deadline.C:
			return localBridgeStatus{}, fmt.Errorf("AudioMuse Local Bridge: сервис не запустился за 45 секунд")
		case <-ticker.C:
		}
	}
}

func startLocalBridge() error {
	executable, ok := findLocalBridge()
	if !ok {
		return fmt.Errorf("AudioMuse Local Bridge: встроенный runtime не найден")
	}
	dataDir := localBridgeDataDir()
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("AudioMuse Local Bridge: не удалось создать каталог данных: %w", err)
	}
	command := exec.Command(executable,
		"-port", "4520",
		"-data", dataDir,
		"-no-browser",
		"-no-tray",
		"-scan-every", "5m",
	)
	command.Dir = filepath.Dir(executable)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("AudioMuse Local Bridge: не удалось запустить runtime: %w", err)
	}
	_ = command.Process.Release()
	return nil
}

func configureLocalBridge(ctx context.Context, musicDir string) error {
	payload, err := json.Marshal(map[string]string{
		"musicDir": musicDir,
		"username": localBridgeUsername,
		"password": localBridgePassword,
	})
	if err != nil {
		return err
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, localBridgeURL+"/api/setup", strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("AudioMuse Local Bridge: не удалось сохранить настройки: %w", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("AudioMuse Local Bridge: настройка завершилась с HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func findLocalBridge() (string, bool) {
	seen := make(map[string]struct{})
	for _, candidate := range localBridgeCandidates() {
		candidate, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		candidate = filepath.Clean(candidate)
		key := strings.ToLower(candidate)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

func localBridgeCandidates() []string {
	candidates := make([]string, 0, 8)
	if executable, err := os.Executable(); err == nil {
		directory := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(directory, "AudioMuse-AI-Local-Bridge.exe"),
			filepath.Join(directory, "AudioMuse-AI", "AudioMuse-AI-Local-Bridge.exe"),
			filepath.Join(directory, "audiomuse", "AudioMuse-AI-Local-Bridge.exe"),
		)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidates = append(candidates,
			filepath.Join(localAppData, "Cryon", "AudioMuse-AI-Local-Bridge.exe"),
			filepath.Join(localAppData, "AudioMuse-AI-Local-Bridge.exe"),
		)
	}
	return candidates
}

func localBridgeDataDir() string {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return filepath.Join(localAppData, "Cryon", "AudioMuse-AI-Local-Bridge")
	}
	if configDir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(configDir, "Cryon", "AudioMuse-AI-Local-Bridge")
	}
	return filepath.Join(".", "AudioMuse-AI-Local-Bridge")
}
