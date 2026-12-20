// Package musicbrainz uses MusicBrainz for recording identity and metadata.
// It is intentionally not a recommendation provider.
package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"Cryon2/internal/domain"
)

const defaultBaseURL = "https://musicbrainz.org"

type Client struct {
	httpClient  *http.Client
	baseURL     string
	userAgent   string
	minInterval time.Duration
	mu          sync.Mutex
	lastRequest time.Time
	cache       map[string]cacheEntry
}

type cacheEntry struct {
	value     Metadata
	expiresAt time.Time
}

type Metadata struct {
	RecordingMBID    string   `json:"recordingMbid,omitempty"`
	ArtistMBIDs      []string `json:"artistMbids,omitempty"`
	Artists          []string `json:"artists,omitempty"`
	ReleaseMBID      string   `json:"releaseMbid,omitempty"`
	ReleaseGroupMBID string   `json:"releaseGroupMbid,omitempty"`
	Title            string   `json:"title,omitempty"`
	Album            string   `json:"album,omitempty"`
	ReleaseDate      string   `json:"releaseDate,omitempty"`
	ISRC             string   `json:"isrc,omitempty"`
	Genres           []string `json:"genres,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	DurationMs       int      `json:"durationMs,omitempty"`
}

func New(baseURL, userAgent string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	userAgent = strings.TrimSpace(userAgent)
	if userAgent == "" {
		userAgent = "Cryon2/0.2 (https://github.com/Enixq/cryon)"
	}
	return &Client{
		httpClient:  &http.Client{Timeout: 12 * time.Second},
		baseURL:     baseURL,
		userAgent:   userAgent,
		minInterval: time.Second,
		cache:       make(map[string]cacheEntry),
	}
}

func (c *Client) Available() bool { return c != nil && c.baseURL != "" }

func (c *Client) Health(ctx context.Context) error {
	if !c.Available() {
		return fmt.Errorf("MusicBrainz: клиент не настроен")
	}
	values := url.Values{"query": {`recording:"Cryon"`}, "fmt": {"json"}, "limit": {"1"}}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		raw, err := c.get(ctx, "health", "/ws/2/recording", values)
		if err == nil {
			if !json.Valid(raw) {
				return fmt.Errorf("MusicBrainz: ответ не является JSON")
			}
			return nil
		}
		lastErr = err
		if !isTemporaryUpstreamError(err) || attempt == 2 {
			break
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func isTemporaryUpstreamError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "HTTP 429") || strings.Contains(message, "HTTP 502") || strings.Contains(message, "HTTP 503") || strings.Contains(message, "HTTP 504")
}

func (c *Client) SetRateLimit(interval time.Duration) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.minInterval = interval
	c.mu.Unlock()
}

func (c *Client) LookupRecording(ctx context.Context, mbid string) (Metadata, bool, error) {
	mbid = strings.TrimSpace(mbid)
	if mbid == "" {
		return Metadata{}, false, nil
	}
	return c.lookup(ctx, "recording:"+mbid, "/ws/2/recording/"+url.PathEscape(mbid), url.Values{
		"fmt": {"json"}, "inc": {"artist-credits+releases+release-groups+isrcs+genres+tags"},
	})
}

func (c *Client) LookupISRC(ctx context.Context, isrc string) (Metadata, bool, error) {
	isrc = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(isrc), "-", ""))
	if isrc == "" {
		return Metadata{}, false, nil
	}
	return c.lookup(ctx, "isrc:"+isrc, "/ws/2/isrc/"+url.PathEscape(isrc), url.Values{
		"fmt": {"json"}, "inc": {"recordings+artist-credits+releases+release-groups+genres+tags"},
	})
}

func (c *Client) SearchRecording(ctx context.Context, artist, title string) (Metadata, bool, error) {
	artist = strings.TrimSpace(artist)
	title = strings.TrimSpace(title)
	if artist == "" || title == "" {
		return Metadata{}, false, nil
	}
	query := fmt.Sprintf(`artist:"%s" AND recording:"%s"`, escapeQuery(artist), escapeQuery(title))
	raw, err := c.get(ctx, "search:"+strings.ToLower(artist+"|"+title), "/ws/2/recording", url.Values{
		"query": {query}, "fmt": {"json"}, "limit": {"5"},
	})
	if err != nil {
		return Metadata{}, false, err
	}
	var response struct {
		Recordings []json.RawMessage `json:"recordings"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return Metadata{}, false, err
	}
	for _, row := range response.Recordings {
		metadata := decodeRecording(row)
		if metadata.RecordingMBID != "" {
			return metadata, true, nil
		}
	}
	return Metadata{}, false, nil
}

func (c *Client) EnrichTrack(ctx context.Context, track domain.Track) (domain.Track, bool, error) {
	var metadata Metadata
	var found bool
	var err error
	if track.RecordingMBID != "" {
		metadata, found, err = c.LookupRecording(ctx, track.RecordingMBID)
	}
	if err == nil && !found && track.ISRC != "" {
		metadata, found, err = c.LookupISRC(ctx, track.ISRC)
	}
	if err == nil && !found && len(track.Artists) > 0 {
		metadata, found, err = c.SearchRecording(ctx, track.Artists[0], track.Title)
	}
	if err != nil || !found {
		return track, false, err
	}
	return Apply(track, metadata), true, nil
}

func Apply(track domain.Track, metadata Metadata) domain.Track {
	if metadata.RecordingMBID != "" {
		track.RecordingMBID = metadata.RecordingMBID
	}
	if len(metadata.ArtistMBIDs) > 0 {
		track.ArtistMBIDs = append([]string(nil), metadata.ArtistMBIDs...)
	}
	if metadata.ReleaseMBID != "" {
		track.ReleaseMBID = metadata.ReleaseMBID
	}
	if metadata.ReleaseGroupMBID != "" {
		track.ReleaseGroupMBID = metadata.ReleaseGroupMBID
	}
	if metadata.Title != "" {
		track.Title = metadata.Title
	}
	if metadata.Album != "" {
		track.Album = metadata.Album
	}
	if metadata.ReleaseDate != "" {
		track.ReleaseDate = metadata.ReleaseDate
	}
	if metadata.ISRC != "" {
		track.ISRC = metadata.ISRC
	}
	if metadata.DurationMs > 0 {
		track.DurationMs = metadata.DurationMs
	}
	if len(metadata.Genres) > 0 {
		track.Genre = metadata.Genres[0]
		track.Tags = appendUnique(track.Tags, metadata.Genres...)
	}
	track.Tags = appendUnique(track.Tags, metadata.Tags...)
	return track
}

func (c *Client) lookup(ctx context.Context, key, path string, values url.Values) (Metadata, bool, error) {
	if cached, ok := c.cached(key); ok {
		return cached, true, nil
	}
	raw, err := c.get(ctx, key, path, values)
	if err != nil {
		return Metadata{}, false, err
	}
	metadata := decodeRecording(raw)
	if metadata.RecordingMBID == "" {
		return Metadata{}, false, nil
	}
	c.put(key, metadata)
	return metadata, true, nil
}

func (c *Client) get(ctx context.Context, key, path string, values url.Values) ([]byte, error) {
	if !c.Available() {
		return nil, fmt.Errorf("MusicBrainz: клиент не настроен")
	}
	for {
		c.mu.Lock()
		wait := c.minInterval - time.Since(c.lastRequest)
		if wait <= 0 {
			c.lastRequest = time.Now()
			c.mu.Unlock()
			break
		}
		c.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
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
	req.Header.Set("User-Agent", c.userAgent)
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
		return nil, fmt.Errorf("MusicBrainz: HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func (c *Client) cached(key string) (Metadata, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return Metadata{}, false
	}
	return entry.value, true
}

func (c *Client) put(key string, value Metadata) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache[key] = cacheEntry{value: value, expiresAt: time.Now().Add(24 * time.Hour)}
}

func decodeRecording(raw []byte) Metadata {
	var item struct {
		ID            string   `json:"id"`
		Title         string   `json:"title"`
		Length        int      `json:"length"`
		ISRCs         []string `json:"isrcs"`
		ArtistCredits []struct {
			Artist struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"artist-credit"`
		Releases []struct {
			ID           string `json:"id"`
			Title        string `json:"title"`
			Date         string `json:"date"`
			ReleaseGroup struct {
				ID string `json:"id"`
			} `json:"release-group"`
		} `json:"releases"`
		Genres []struct {
			Name string `json:"name"`
		} `json:"genres"`
		Tags []struct {
			Name string `json:"name"`
		} `json:"tags"`
		Recordings []json.RawMessage `json:"recordings"`
	}
	if json.Unmarshal(raw, &item) != nil {
		return Metadata{}
	}
	if item.ID == "" && len(item.Recordings) > 0 {
		return decodeRecording(item.Recordings[0])
	}
	metadata := Metadata{RecordingMBID: item.ID, Title: item.Title, DurationMs: item.Length}
	for _, credit := range item.ArtistCredits {
		if credit.Artist.ID != "" {
			metadata.ArtistMBIDs = append(metadata.ArtistMBIDs, credit.Artist.ID)
		}
		if credit.Artist.Name != "" {
			metadata.Artists = append(metadata.Artists, credit.Artist.Name)
		}
	}
	if len(item.ISRCs) > 0 {
		metadata.ISRC = item.ISRCs[0]
	}
	if len(item.Releases) > 0 {
		metadata.ReleaseMBID = item.Releases[0].ID
		metadata.Album = item.Releases[0].Title
		metadata.ReleaseDate = item.Releases[0].Date
		metadata.ReleaseGroupMBID = item.Releases[0].ReleaseGroup.ID
	}
	for _, genre := range item.Genres {
		metadata.Genres = append(metadata.Genres, genre.Name)
	}
	for _, tag := range item.Tags {
		metadata.Tags = append(metadata.Tags, tag.Name)
	}
	return metadata
}

func escapeQuery(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}

func appendUnique(base []string, values ...string) []string {
	seen := map[string]bool{}
	for _, value := range base {
		seen[strings.ToLower(strings.TrimSpace(value))] = true
	}
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value != "" && !seen[key] {
			base = append(base, value)
			seen[key] = true
		}
	}
	return base
}
