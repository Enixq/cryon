// Package listenbrainz provides an optional client for the public ListenBrainz
// Labs and search APIs. It returns discovery evidence only. Playback is still
// resolved by Cryon's existing catalogue search and identity pipeline.
package listenbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultBaseURL = "https://api.listenbrainz.org"

type Client struct {
	httpClient  *http.Client
	baseURL     string
	userName    string
	token       string
	mu          sync.Mutex
	lastRequest time.Time
}

type Recording struct {
	MBID       string  `json:"mbid"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	ArtistMBID string  `json:"artistMbid,omitempty"`
	Score      float64 `json:"score,omitempty"`
	Rank       int     `json:"rank,omitempty"`
}

type Artist struct {
	MBID  string  `json:"mbid"`
	Name  string  `json:"name"`
	Score float64 `json:"score,omitempty"`
	Rank  int     `json:"rank,omitempty"`
}

type Tag struct {
	Name       string  `json:"name"`
	Similarity float64 `json:"similarity"`
}

func New(baseURL string) *Client {
	return NewWithCredentials(baseURL, "", "")
}

func NewWithCredentials(baseURL, userName, token string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		httpClient: &http.Client{Timeout: 12 * time.Second},
		baseURL:    baseURL,
		userName:   strings.TrimSpace(userName),
		token:      strings.TrimSpace(token),
	}
}

func (c *Client) Available() bool { return c != nil && c.baseURL != "" }

func (c *Client) HasCredentials() bool {
	return c != nil && strings.TrimSpace(c.userName) != "" && strings.TrimSpace(c.token) != ""
}

func (c *Client) DiscoveryAvailable() bool {
	return c != nil && c.Available() && (!c.usesPublicAPI() || c.HasCredentials())
}

func (c *Client) Health(ctx context.Context) error {
	if !c.Available() {
		return fmt.Errorf("ListenBrainz: клиент не настроен")
	}
	body, err := c.get(ctx, "/1/search/users", url.Values{"search_term": {"Cryon"}})
	if err != nil {
		return err
	}
	if !json.Valid(body) {
		return fmt.Errorf("ListenBrainz: ответ не является JSON")
	}
	if c.HasCredentials() {
		body, err = c.get(ctx, "/1/validate-token", nil)
		if err != nil {
			return fmt.Errorf("ListenBrainz: токен не прошёл проверку: %w", err)
		}
		var validation struct {
			Valid   bool   `json:"valid"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &validation); err != nil {
			return fmt.Errorf("ListenBrainz: ответ проверки токена не является JSON")
		}
		if !validation.Valid {
			message := strings.TrimSpace(validation.Message)
			if message == "" {
				message = "токен недействителен"
			}
			return fmt.Errorf("ListenBrainz: %s", message)
		}
	}
	return nil
}

func (c *Client) SimilarRecordings(ctx context.Context, recordingMBID string, limit int) ([]Recording, error) {
	if !c.usesPublicAPI() {
		return c.recordings(ctx, "/1/labs/similar-recordings", url.Values{"recording_mbids": {recordingMBID}}, limit)
	}
	return c.recommendationRecordings(ctx, limit)
}

func (c *Client) SimilarArtists(ctx context.Context, artistMBID string, limit int) ([]Artist, error) {
	if !c.usesPublicAPI() {
		return c.artists(ctx, "/1/labs/similar-artists", url.Values{"artist_mbids": {artistMBID}}, limit)
	}
	return c.recommendationArtists(ctx, "", limit)
}

func (c *Client) SimilarArtistsByName(ctx context.Context, artist string, limit int) ([]Artist, error) {
	if !c.usesPublicAPI() {
		return c.artists(ctx, "/1/labs/similar-artists", url.Values{"artist_name": {artist}}, limit)
	}
	return c.recommendationArtists(ctx, artist, limit)
}

func (c *Client) SearchRecordings(ctx context.Context, query string, limit int) ([]Recording, error) {
	if !c.usesPublicAPI() {
		return c.recordings(ctx, "/1/search/recording", url.Values{"query": {query}}, limit)
	}
	recordings, err := c.recommendationRecordings(ctx, limit)
	if err != nil {
		return nil, err
	}
	query = normalize(query)
	if query == "" {
		return recordings, nil
	}
	out := make([]Recording, 0, len(recordings))
	for _, recording := range recordings {
		artist := normalize(recording.Artist)
		if artist == query || strings.Contains(artist, query) || strings.Contains(query, artist) {
			out = append(out, recording)
		}
	}
	return out, nil
}

func (c *Client) RecordingMBIDLookup(ctx context.Context, artist, title string) ([]Recording, error) {
	if !c.usesPublicAPI() {
		return c.recordings(ctx, "/1/metadata/lookup", url.Values{"artist_name": {artist}, "recording_name": {title}}, 5)
	}
	return nil, fmt.Errorf("ListenBrainz: поиск по имени больше не поддерживается API, нужен Recording MBID")
}

func (c *Client) TagSimilarity(ctx context.Context, tag string, limit int) ([]Tag, error) {
	if !c.usesPublicAPI() {
		return c.tagSimilarity(ctx, tag, limit)
	}
	return nil, fmt.Errorf("ListenBrainz: tag similarity больше не поддерживается публичным API")
}

func (c *Client) tagSimilarity(ctx context.Context, tag string, limit int) ([]Tag, error) {
	values := url.Values{"tag": {tag}}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	raw, err := c.get(ctx, "/1/labs/tag-similarity", values)
	if err != nil {
		return nil, err
	}
	rows, err := rowsFromPayload(raw, "tags", "results", "similar_tags")
	if err != nil {
		return nil, err
	}
	out := make([]Tag, 0, len(rows))
	for _, row := range rows {
		var item struct {
			Name       string  `json:"name"`
			Tag        string  `json:"tag"`
			Similarity float64 `json:"similarity"`
			Score      float64 `json:"score"`
		}
		if err := json.Unmarshal(row, &item); err != nil {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.Tag)
		}
		similarity := item.Similarity
		if similarity == 0 {
			similarity = item.Score
		}
		if name != "" {
			out = append(out, Tag{Name: name, Similarity: similarity})
		}
	}
	return out, nil
}

func (c *Client) usesPublicAPI() bool {
	return c != nil && strings.EqualFold(strings.TrimRight(c.baseURL, "/"), defaultBaseURL)
}

func (c *Client) recordings(ctx context.Context, path string, values url.Values, limit int) ([]Recording, error) {
	if strings.TrimSpace(values.Get("recording_mbids")) == "" && strings.TrimSpace(values.Get("query")) == "" && strings.TrimSpace(values.Get("artist_name")) == "" {
		return nil, fmt.Errorf("ListenBrainz: пустой запрос")
	}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	raw, err := c.get(ctx, path, values)
	if err != nil {
		return nil, err
	}
	rows, err := rowsFromPayload(raw, "recordings", "results", "similar_recordings", "payload")
	if err != nil {
		return nil, err
	}
	out := make([]Recording, 0, len(rows))
	for rank, row := range rows {
		item := decodeRecording(row)
		if item.Title == "" || item.Artist == "" {
			continue
		}
		if item.Rank == 0 {
			item.Rank = rank + 1
		}
		if item.Score == 0 {
			item.Score = rankScore(item.Rank)
		}
		out = append(out, item)
	}
	return out, nil
}

func (c *Client) artists(ctx context.Context, path string, values url.Values, limit int) ([]Artist, error) {
	if strings.TrimSpace(values.Get("artist_mbids")) == "" && strings.TrimSpace(values.Get("artist_name")) == "" {
		return nil, fmt.Errorf("ListenBrainz: пустой исполнитель")
	}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	raw, err := c.get(ctx, path, values)
	if err != nil {
		return nil, err
	}
	rows, err := rowsFromPayload(raw, "artists", "results", "similar_artists", "payload")
	if err != nil {
		return nil, err
	}
	out := make([]Artist, 0, len(rows))
	for rank, row := range rows {
		var item struct {
			MBID       string  `json:"mbid"`
			ArtistMBID string  `json:"artist_mbid"`
			Name       string  `json:"name"`
			ArtistName string  `json:"artist_name"`
			Score      float64 `json:"score"`
			Similarity float64 `json:"similarity"`
		}
		if err := json.Unmarshal(row, &item); err != nil {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.ArtistName)
		}
		if name == "" {
			continue
		}
		mbid := item.MBID
		if mbid == "" {
			mbid = item.ArtistMBID
		}
		score := item.Score
		if score == 0 {
			score = item.Similarity
		}
		if score == 0 {
			score = rankScore(rank + 1)
		}
		out = append(out, Artist{MBID: mbid, Name: name, Score: score, Rank: rank + 1})
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, path string, values url.Values) ([]byte, error) {
	if !c.Available() {
		return nil, fmt.Errorf("ListenBrainz: клиент не настроен")
	}
	c.mu.Lock()
	wait := time.Second - time.Since(c.lastRequest)
	if wait > 0 {
		timer := time.NewTimer(wait)
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		c.mu.Lock()
	}
	c.lastRequest = time.Now()
	c.mu.Unlock()
	endpoint, err := url.Parse(c.baseURL + "/" + strings.TrimLeft(path, "/"))
	if err != nil {
		return nil, err
	}
	endpoint.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Cryon2/0.2 (https://github.com/Enixq/cryon)")
	if c.token != "" {
		req.Header.Set("Authorization", "Token "+c.token)
	}
	response, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("ListenBrainz: HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if response.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	return body, nil
}

func (c *Client) recommendationRecordings(ctx context.Context, limit int) ([]Recording, error) {
	if !c.HasCredentials() {
		return nil, fmt.Errorf("ListenBrainz: для персональных рекомендаций укажите имя пользователя и токен")
	}
	if limit <= 0 {
		limit = 20
	}
	raw, err := c.get(ctx, "/1/cf/recommendation/user/"+url.PathEscape(c.userName)+"/recording", url.Values{"count": {strconv.Itoa(limit)}})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var response struct {
		Payload struct {
			MBIDs []struct {
				RecordingMBID string  `json:"recording_mbid"`
				Score         float64 `json:"score"`
			} `json:"mbids"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if len(response.Payload.MBIDs) == 0 {
		return nil, nil
	}

	mbids := make([]string, 0, len(response.Payload.MBIDs))
	scores := make(map[string]float64, len(response.Payload.MBIDs))
	for _, item := range response.Payload.MBIDs {
		mbid := strings.TrimSpace(item.RecordingMBID)
		if mbid == "" {
			continue
		}
		mbids = append(mbids, mbid)
		scores[mbid] = item.Score
	}
	if len(mbids) == 0 {
		return nil, nil
	}

	metadataRaw, err := c.get(ctx, "/1/metadata/recording/", url.Values{
		"recording_mbids": {strings.Join(mbids, ",")},
		"inc":             {"artist"},
	})
	if err != nil {
		return nil, err
	}
	var metadata map[string]struct {
		Recording struct {
			Name   string `json:"name"`
			Length int    `json:"length"`
		} `json:"recording"`
		Artist struct {
			Name    string `json:"name"`
			Artists []struct {
				MBID string `json:"artist_mbid"`
			} `json:"artists"`
		} `json:"artist"`
	}
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		return nil, err
	}

	out := make([]Recording, 0, len(mbids))
	for rank, mbid := range mbids {
		item, ok := metadata[mbid]
		if !ok || strings.TrimSpace(item.Recording.Name) == "" || strings.TrimSpace(item.Artist.Name) == "" {
			continue
		}
		artistMBID := ""
		if len(item.Artist.Artists) > 0 {
			artistMBID = strings.TrimSpace(item.Artist.Artists[0].MBID)
		}
		score := scores[mbid]
		if score == 0 {
			score = rankScore(rank + 1)
		}
		out = append(out, Recording{
			MBID:       mbid,
			Title:      strings.TrimSpace(item.Recording.Name),
			Artist:     strings.TrimSpace(item.Artist.Name),
			ArtistMBID: artistMBID,
			Score:      score,
			Rank:       rank + 1,
		})
	}
	return out, nil
}

func (c *Client) recommendationArtists(ctx context.Context, exclude string, limit int) ([]Artist, error) {
	recordings, err := c.recommendationRecordings(ctx, limit*2)
	if err != nil {
		return nil, err
	}
	exclude = normalize(exclude)
	seen := make(map[string]bool)
	out := make([]Artist, 0, len(recordings))
	for _, recording := range recordings {
		name := strings.TrimSpace(recording.Artist)
		key := normalize(name)
		if key == "" || key == exclude || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Artist{MBID: recording.ArtistMBID, Name: name, Score: recording.Score, Rank: len(out) + 1})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func normalize(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

func rowsFromPayload(raw []byte, keys ...string) ([]json.RawMessage, error) {
	var array []json.RawMessage
	if json.Unmarshal(raw, &array) == nil {
		return array, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, err
	}
	for _, key := range keys {
		value, ok := object[key]
		if !ok {
			continue
		}
		if json.Unmarshal(value, &array) == nil {
			return array, nil
		}
	}
	return nil, fmt.Errorf("ListenBrainz: неизвестный формат ответа")
}

func decodeRecording(raw []byte) Recording {
	var item struct {
		MBID          string  `json:"mbid"`
		RecordingMBID string  `json:"recording_mbid"`
		Title         string  `json:"title"`
		Name          string  `json:"name"`
		RecordingName string  `json:"recording_name"`
		Artist        string  `json:"artist"`
		ArtistName    string  `json:"artist_name"`
		Score         float64 `json:"score"`
		Similarity    float64 `json:"similarity"`
		Rank          int     `json:"rank"`
	}
	_ = json.Unmarshal(raw, &item)
	mbid := item.MBID
	if mbid == "" {
		mbid = item.RecordingMBID
	}
	title := item.Title
	if title == "" {
		title = item.Name
	}
	if title == "" {
		title = item.RecordingName
	}
	artist := item.Artist
	if artist == "" {
		artist = item.ArtistName
	}
	score := item.Score
	if score == 0 {
		score = item.Similarity
	}
	return Recording{MBID: mbid, Title: strings.TrimSpace(title), Artist: strings.TrimSpace(artist), Score: score, Rank: item.Rank}
}

func rankScore(rank int) float64 {
	if rank <= 0 {
		return 0
	}
	return 1 / float64(rank)
}
