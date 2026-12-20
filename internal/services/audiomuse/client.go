// Package audiomuse is an optional, API-bound connector for AudioMuse-AI.
// Cryon discovers the running instance first and never accesses its database
// or assumes an endpoint that the instance did not advertise.
package audiomuse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrSetupRequired = errors.New("AudioMuse: первичная настройка не завершена")

type Client struct {
	httpClient   *http.Client
	baseURL      string
	token        string
	featuresPath string
	similarPath  string
}

type Capabilities struct {
	BaseURL     string   `json:"baseUrl"`
	OpenAPIURL  string   `json:"openapiUrl"`
	Paths       []string `json:"paths"`
	HasFeatures bool     `json:"hasFeatures"`
	HasSimilar  bool     `json:"hasSimilar"`
	HasSongPath bool     `json:"hasSongPath"`
	HasHealth   bool     `json:"hasHealth"`
}

type AudioFeatures struct {
	Tempo       float64   `json:"tempo,omitempty"`
	Energy      float64   `json:"energy,omitempty"`
	Key         string    `json:"key,omitempty"`
	Mood        string    `json:"mood,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Embedding   []float64 `json:"embedding,omitempty"`
}

type SimilarTrack struct {
	ItemID     string  `json:"item_id,omitempty"`
	Title      string  `json:"title,omitempty"`
	Artist     string  `json:"author,omitempty"`
	Album      string  `json:"album,omitempty"`
	Distance   float64 `json:"distance,omitempty"`
	Similarity float64 `json:"similarity,omitempty"`
}

func New(baseURL, token, featuresPath, similarPath string) *Client {
	featuresPath = strings.TrimSpace(featuresPath)
	if featuresPath == "" {
		featuresPath = "/api/track"
	}
	similarPath = strings.TrimSpace(similarPath)
	if similarPath == "" {
		similarPath = "/api/similar_tracks"
	}
	return &Client{
		httpClient:   &http.Client{Timeout: 15 * time.Second},
		baseURL:      strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:        strings.TrimSpace(token),
		featuresPath: featuresPath,
		similarPath:  similarPath,
	}
}

func (c *Client) Available() bool { return c != nil && c.baseURL != "" }

func (c *Client) Discover(ctx context.Context) (Capabilities, error) {
	if !c.Available() {
		return Capabilities{}, fmt.Errorf("AudioMuse: клиент не настроен")
	}
	paths := []string{"/openapi.json", "/api/openapi.json", "/apidocs/openapi.json"}
	var lastErr error
	for _, path := range paths {
		body, err := c.get(ctx, path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		var spec struct {
			Paths map[string]json.RawMessage `json:"paths"`
		}
		if err := json.Unmarshal(body, &spec); err != nil {
			lastErr = err
			continue
		}
		capabilities := Capabilities{BaseURL: c.baseURL, OpenAPIURL: c.baseURL + path}
		for endpoint := range spec.Paths {
			capabilities.Paths = append(capabilities.Paths, endpoint)
			lower := strings.ToLower(endpoint)
			featuresPath := c.featuresPath
			if featuresPath == "" {
				featuresPath = "/api/track"
			}
			similarPath := c.similarPath
			if similarPath == "" {
				similarPath = "/api/similar_tracks"
			}
			if sameEndpoint(endpoint, featuresPath) {
				capabilities.HasFeatures = true
			}
			if sameEndpoint(endpoint, similarPath) {
				capabilities.HasSimilar = true
			}
			if strings.Contains(lower, "song-path") || strings.Contains(lower, "song_path") {
				capabilities.HasSongPath = true
			}
			if strings.Contains(lower, "health") {
				capabilities.HasHealth = true
			}
		}
		return capabilities, nil
	}
	if c.Health(ctx) == nil {
		capabilities := Capabilities{
			BaseURL:     c.baseURL,
			Paths:       []string{"/api/health", c.featuresPath, c.similarPath},
			HasHealth:   true,
			HasFeatures: c.probeEndpoint(ctx, c.featuresPath, url.Values{"item_id": {"__cryon_probe__"}}),
			HasSimilar:  c.probeEndpoint(ctx, c.similarPath, url.Values{"title": {"__cryon_probe__"}, "artist": {"__cryon_probe__"}}),
		}
		return capabilities, nil
	}
	return Capabilities{}, fmt.Errorf("AudioMuse: OpenAPI недоступен: %w", lastErr)
}

func (c *Client) ConfigureNavidrome(ctx context.Context, bridgeURL, username, password string) error {
	if !c.Available() {
		return fmt.Errorf("AudioMuse: клиент не настроен")
	}
	setupBody, err := c.get(ctx, "/api/setup", nil)
	if err != nil {
		return err
	}
	var setup struct {
		SetupSaved bool `json:"setup_saved"`
	}
	if err := json.Unmarshal(setupBody, &setup); err != nil {
		return fmt.Errorf("AudioMuse: некорректный ответ setup: %w", err)
	}
	if setup.SetupSaved {
		return nil
	}
	payload, err := json.Marshal(map[string]any{
		"config": map[string]string{
			"AUTH_ENABLED":       "false",
			"MEDIASERVER_TYPE":   "navidrome",
			"NAVIDROME_URL":      strings.TrimRight(strings.TrimSpace(bridgeURL), "/"),
			"NAVIDROME_USER":     strings.TrimSpace(username),
			"NAVIDROME_PASSWORD": strings.TrimSpace(password),
		},
		"test_connection": false,
	})
	if err != nil {
		return err
	}
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, c.baseURL+"/api/setup", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("AudioMuse: не удалось сохранить настройку медиасервера: %w", err)
	}
	defer response.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return readErr
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("AudioMuse: настройка медиасервера завершилась HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return nil
}

func (c *Client) Health(ctx context.Context) error {
	if !c.Available() {
		return fmt.Errorf("AudioMuse: клиент не настроен")
	}
	_, err := c.get(ctx, "/health", nil)
	if err != nil {
		_, err = c.get(ctx, "/api/health", nil)
	}
	return err
}

func (c *Client) Features(ctx context.Context, recordingID string) (AudioFeatures, error) {
	if c.featuresPath == "" {
		return AudioFeatures{}, fmt.Errorf("AudioMuse: путь features не настроен")
	}
	body, err := c.get(ctx, c.featuresPath, url.Values{"recording_id": {recordingID}, "id": {recordingID}, "item_id": {recordingID}})
	if err != nil {
		return AudioFeatures{}, err
	}
	var features AudioFeatures
	if err := json.Unmarshal(body, &features); err != nil {
		return AudioFeatures{}, err
	}
	return features, nil
}

func (c *Client) SimilarTracks(ctx context.Context, recordingID string, limit int) ([]json.RawMessage, error) {
	path := c.similarPath
	if path == "" {
		path = "/api/similar_tracks"
	}
	values := url.Values{"recording_id": {recordingID}, "id": {recordingID}, "item_id": {recordingID}}
	if limit > 0 {
		values.Set("limit", fmt.Sprint(limit))
		values.Set("n", fmt.Sprint(limit))
	}
	body, err := c.get(ctx, path, values)
	if err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if json.Unmarshal(body, &rows) == nil {
		return rows, nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	for _, key := range []string{"tracks", "recordings", "results", "similar"} {
		if value, ok := envelope[key]; ok && json.Unmarshal(value, &rows) == nil {
			return rows, nil
		}
	}
	return nil, fmt.Errorf("AudioMuse: неизвестный формат similar tracks")
}

func (c *Client) SimilarByMetadata(ctx context.Context, title, artist string, limit int) ([]SimilarTrack, error) {
	if strings.TrimSpace(title) == "" || strings.TrimSpace(artist) == "" {
		return nil, fmt.Errorf("AudioMuse: для similar tracks нужны название и исполнитель")
	}
	path := c.similarPath
	if path == "" {
		path = "/api/similar_tracks"
	}
	values := url.Values{"title": {title}, "artist": {artist}}
	if limit > 0 {
		values.Set("n", fmt.Sprint(limit))
		values.Set("limit", fmt.Sprint(limit))
	}
	body, err := c.get(ctx, path, values)
	if err != nil {
		return nil, err
	}
	rows, err := similarRows(body)
	if err != nil {
		return nil, err
	}
	out := make([]SimilarTrack, 0, len(rows))
	for _, row := range rows {
		var item SimilarTrack
		if err := json.Unmarshal(row, &item); err != nil {
			continue
		}
		if item.Artist == "" {
			var alternate struct {
				Artist string `json:"artist"`
				Author string `json:"author"`
			}
			if json.Unmarshal(row, &alternate) == nil {
				if alternate.Artist != "" {
					item.Artist = alternate.Artist
				} else {
					item.Artist = alternate.Author
				}
			}
		}
		if item.Similarity == 0 && item.Distance >= 0 {
			item.Similarity = 1 / (1 + item.Distance)
		}
		if strings.TrimSpace(item.Title) != "" && strings.TrimSpace(item.Artist) != "" {
			out = append(out, item)
		}
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, path string, values url.Values) ([]byte, error) {
	if !c.Available() {
		return nil, fmt.Errorf("AudioMuse: клиент не настроен")
	}
	endpoint, err := url.Parse(c.baseURL + "/" + strings.TrimLeft(path, "/"))
	if err != nil {
		return nil, err
	}
	if values != nil {
		endpoint.RawQuery = values.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("AudioMuse: HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if isHTMLResponse(response.Header.Get("Content-Type"), body) {
		return nil, fmt.Errorf("%w: откройте %s/setup и завершите настройку AudioMuse", ErrSetupRequired, c.baseURL)
	}
	return body, nil
}

func (c *Client) probeEndpoint(ctx context.Context, path string, values url.Values) bool {
	endpoint, err := url.Parse(c.baseURL + "/" + strings.TrimLeft(path, "/"))
	if err != nil {
		return false
	}
	endpoint.RawQuery = values.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return false
	}
	request.Header.Set("Accept", "application/json")
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	return response.StatusCode != http.StatusNotFound && response.StatusCode != http.StatusMethodNotAllowed
}

func isHTMLResponse(contentType string, body []byte) bool {
	contentType = strings.ToLower(contentType)
	trimmed := bytes.TrimSpace(body)
	return strings.Contains(contentType, "text/html") || bytes.HasPrefix(trimmed, []byte("<!doctype html")) || bytes.HasPrefix(trimmed, []byte("<html"))
}

func sameEndpoint(left, right string) bool {
	return strings.TrimRight(left, "/") == strings.TrimRight(right, "/")
}

func similarRows(body []byte) ([]json.RawMessage, error) {
	var rows []json.RawMessage
	if json.Unmarshal(body, &rows) == nil {
		return rows, nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	for _, key := range []string{"results", "tracks", "recordings", "similar"} {
		value, ok := envelope[key]
		if ok && json.Unmarshal(value, &rows) == nil {
			return rows, nil
		}
	}
	return nil, fmt.Errorf("AudioMuse: неизвестный формат similar tracks")
}
