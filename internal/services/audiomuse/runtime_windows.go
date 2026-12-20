//go:build windows

package audiomuse

import (
	"context"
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

const defaultRuntimeURL = "http://127.0.0.1:8000"

func LocalRuntimeAvailable() bool {
	_, ok := findLocalRuntime()
	return ok
}

func EnsureLocalRuntime(ctx context.Context, baseURL string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultRuntimeURL
	}
	if !isLocalRuntimeURL(baseURL) {
		return false, nil
	}
	if runtimeResponds(ctx, baseURL) {
		return true, nil
	}

	executable, ok := findLocalRuntime()
	if !ok {
		return false, nil
	}
	command := exec.Command(executable, "start")
	command.Dir = filepath.Dir(executable)
	command.Env = runtimeCommandEnvironment()
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return false, fmt.Errorf("AudioMuse: не удалось запустить %s: %w", executable, err)
	}
	_ = command.Process.Release()

	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		if runtimeResponds(ctx, baseURL) {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.C:
			return false, fmt.Errorf("AudioMuse: API не ответил после запуска %s", executable)
		case <-ticker.C:
		}
	}
}

func runtimeCommandEnvironment() []string {
	shim := findCommandShim()
	if shim == "" {
		return nil
	}

	environment := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		key, _, found := strings.Cut(entry, "=")
		if found && (strings.EqualFold(key, "ComSpec") || strings.EqualFold(key, "COMSPEC")) {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, "ComSpec="+shim, "COMSPEC="+shim)
	return environment
}

func findCommandShim() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	shim := filepath.Join(filepath.Dir(executable), "CryonCmdShim.exe")
	if info, err := os.Stat(shim); err == nil && !info.IsDir() {
		return shim
	}
	return ""
}

func findLocalRuntime() (string, bool) {
	seen := make(map[string]struct{})
	for _, candidate := range localRuntimeCandidates() {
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

func localRuntimeCandidates() []string {
	candidates := make([]string, 0, 12)
	if executable, err := os.Executable(); err == nil {
		directory := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(directory, "AudioMuse-AI.exe"),
			filepath.Join(directory, "AudioMuse-AI", "AudioMuse-AI.exe"),
			filepath.Join(directory, "audiomuse", "AudioMuse-AI.exe"),
			filepath.Join(directory, "..", "third_party", "AudioMuse-AI", "AudioMuse-AI.exe"),
		)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidates = append(candidates,
			filepath.Join(localAppData, "Cryon", "AudioMuse-AI", "AudioMuse-AI.exe"),
			filepath.Join(localAppData, "AudioMuse-AI", "AudioMuse-AI.exe"),
		)
	}
	if programFiles := strings.TrimSpace(os.Getenv("PROGRAMFILES")); programFiles != "" {
		candidates = append(candidates, filepath.Join(programFiles, "AudioMuse-AI", "AudioMuse-AI.exe"))
	}
	return candidates
}

func isLocalRuntimeURL(value string) bool {
	return strings.HasPrefix(strings.ToLower(value), "http://127.0.0.1:") ||
		strings.HasPrefix(strings.ToLower(value), "http://localhost:")
}

func runtimeResponds(ctx context.Context, baseURL string) bool {
	if runtimeEndpointResponds(ctx, strings.TrimRight(baseURL, "/")+"/openapi.json") {
		return true
	}
	return runtimeEndpointResponds(ctx, strings.TrimRight(baseURL, "/")+"/api/health")
}

func runtimeEndpointResponds(ctx context.Context, endpoint string) bool {
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	request.Header.Set("Accept", "application/json")
	response, err := (&http.Client{Timeout: 2 * time.Second}).Do(request)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}
