// Package audiomuse is an optional, API-bound connector for AudioMuse-AI.
// Cryon discovers the running instance first and never accesses its database
// or assumes an endpoint that the instance did not advertise.
package audiomuse

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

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

func New(baseURL, token, featuresPath, similarPath string) *Client {
	return &Client{
		httpClient:   &http.Client{Timeout: 15 * time.Second},
		baseURL:      strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:        strings.TrimSpace(token),
		featuresPath: strings.TrimSpace(featuresPath),
		similarPath:  strings.TrimSpace(similarPath),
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
			if c.featuresPath != "" && sameEndpoint(endpoint, c.featuresPath) {
				capabilities.HasFeatures = true
			}
			if c.similarPath != "" && sameEndpoint(endpoint, c.similarPath) {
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
	return Capabilities{}, fmt.Errorf("AudioMuse: OpenAPI недоступен: %w", lastErr)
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
	body, err := c.get(ctx, c.featuresPath, url.Values{"recording_id": {recordingID}, "id": {recordingID}})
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
	if c.similarPath == "" {
		return nil, fmt.Errorf("AudioMuse: путь similar tracks не настроен")
	}
	values := url.Values{"recording_id": {recordingID}, "id": {recordingID}}
	if limit > 0 {
		values.Set("limit", fmt.Sprint(limit))
	}
	body, err := c.get(ctx, c.similarPath, values)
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
	return body, nil
}

func sameEndpoint(left, right string) bool {
	return strings.TrimRight(left, "/") == strings.TrimRight(right, "/")
}
