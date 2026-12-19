package playback

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// sendCommandLocked отправляет команду mpv по IPC и ждёт ответа.
// Вызывается под c.mu.
func (c *Controller) sendCommandLocked(command string, args ...any) error {
	if strings.TrimSpace(c.ipcPath) == "" {
		return errUnavailable
	}
	conn, err := dialIPC(c.ipcPath, 2*time.Second)
	if err != nil {
		return fmt.Errorf("подключение к mpv IPC не удалось: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	payload := map[string]any{"command": append([]any{command}, args...)}
	if err := json.NewEncoder(conn).Encode(payload); err != nil {
		return fmt.Errorf("отправка команды mpv не удалась: %w", err)
	}

	response, err := readIPCResponse(conn)
	if err != nil {
		return fmt.Errorf("чтение ответа mpv не удалось: %w", err)
	}
	if value, ok := response["error"].(string); ok && value != "success" {
		return fmt.Errorf("команда mpv завершилась ошибкой: %s", value)
	}
	return nil
}

// queryFloatLocked запрашивает у mpv числовое свойство (get_property).
// Вызывается под c.mu.
func (c *Controller) queryFloatLocked(property string) (float64, error) {
	if strings.TrimSpace(c.ipcPath) == "" {
		return 0, errUnavailable
	}
	conn, err := dialIPC(c.ipcPath, 2*time.Second)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	payload := map[string]any{"command": []any{"get_property", property}}
	if err := json.NewEncoder(conn).Encode(payload); err != nil {
		return 0, err
	}
	response, err := readIPCResponse(conn)
	if err != nil {
		return 0, err
	}
	if value, ok := response["error"].(string); ok && value != "success" {
		return 0, fmt.Errorf("mpv get_property %s завершился ошибкой: %s", property, value)
	}
	switch v := response["data"].(type) {
	case float64:
		return v, nil
	case int64:
		return float64(v), nil
	default:
		return 0, errors.New("нет числового значения в ответе mpv")
	}
}

// queryPositionLocked запрашивает текущую позицию воспроизведения (сек).
func (c *Controller) queryPositionLocked() (float64, error) {
	return c.queryFloatLocked("playback-time")
}

// queryDurationLocked запрашивает полную длительность текущего трека (сек).
// У сетевых потоков (YouTube/Yandex) она известна только после старта
// воспроизведения — до этого duration=0 и фронтенд не может строить полоску.
func (c *Controller) queryDurationLocked() (float64, error) {
	return c.queryFloatLocked("duration")
}

// queryEOFLocked проверяет свойство eof-reached mpv (конец трека достигнут).
// Вызывается под c.mu.
func (c *Controller) queryEOFLocked() (bool, error) {
	return c.queryBoolLocked("eof-reached")
}

func (c *Controller) queryBoolLocked(property string) (bool, error) {
	if strings.TrimSpace(c.ipcPath) == "" {
		return false, errUnavailable
	}
	conn, err := dialIPC(c.ipcPath, 2*time.Second)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	payload := map[string]any{"command": []any{"get_property", property}}
	if err := json.NewEncoder(conn).Encode(payload); err != nil {
		return false, err
	}
	response, err := readIPCResponse(conn)
	if err != nil {
		return false, err
	}
	if value, ok := response["error"].(string); ok && value != "success" {
		return false, fmt.Errorf("mpv get_property %s завершился ошибкой: %s", property, value)
	}
	if v, ok := response["data"].(bool); ok {
		return v, nil
	}
	return false, errors.New("нет логического значения в ответе mpv")
}

// Every connection sends one command, but mpv may send lifecycle events before
// its reply. Reading just one JSON object can mistake an event for success or
// report a healthy player as disconnected. The caller's deadline bounds this
// loop even if the peer emits events forever.
func readIPCResponse(reader io.Reader) (map[string]any, error) {
	decoder := json.NewDecoder(bufio.NewReader(reader))
	for {
		var response map[string]any
		if err := decoder.Decode(&response); err != nil {
			return nil, err
		}
		if _, event := response["event"]; event {
			continue
		}
		if _, ok := response["error"].(string); !ok {
			return nil, errors.New("некорректный ответ mpv IPC")
		}
		return response, nil
	}
}

// waitForIPC ждёт готовности IPC-сокета mpv в течение timeout.
func waitForIPC(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		conn, err := dialIPC(path, 500*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if lastErr != nil {
		return fmt.Errorf("mpv IPC %s не готов: %w", path, lastErr)
	}
	return fmt.Errorf("mpv IPC %s не готов", path)
}

// dialIPC подключается к IPC mpv: named pipe в Windows, unix-сокет иначе.
func dialIPC(path string, timeout time.Duration) (net.Conn, error) {
	if strings.HasPrefix(path, `\\.\pipe\`) {
		return dialNamedPipe(path, timeout)
	}
	return net.DialTimeout("unix", path, timeout)
}
