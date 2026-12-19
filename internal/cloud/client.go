package cloud

import (
	"bytes"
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

	"Cryon2/internal/store/sqlite"
)

type Client struct {
	BaseURL, AccessToken string
	HTTP                 *http.Client
	Extended, History    bool
}

var productionClientOnce sync.Once
var sharedProductionClient *http.Client
var sharedProductionError error

type pushRequest struct {
	Events []sqlite.CloudEvent `json:"events"`
}
type pushResponse struct {
	Acked []string `json:"acked"`
}
type pullResponse struct {
	Events     []sqlite.CloudEvent `json:"events"`
	NextCursor int64               `json:"nextCursor"`
	HasMore    bool                `json:"hasMore"`
}

func (c Client) request(ctx context.Context, method, path string, body any, out any) error {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("Cloud требует HTTPS URL")
	}
	var data bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&data).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, &data)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if IsProductionEndpoint(strings.TrimRight(c.BaseURL, "/")) {
			productionClientOnce.Do(func() {
				var transport *http.Transport
				transport, sharedProductionError = productionTransport()
				sharedProductionClient = &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: h.CheckRedirect}
			})
			if sharedProductionError != nil {
				return sharedProductionError
			}
			h = sharedProductionClient
		}
	}
	resp, err := h.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return HTTPError(resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	}
	return nil
}
func (c Client) Push(ctx context.Context, events []sqlite.CloudEvent) ([]string, error) {
	var out pushResponse
	err := c.request(ctx, http.MethodPost, "/api/v1/sync/push", pushRequest{Events: events}, &out)
	return out.Acked, err
}
func (c Client) Pull(ctx context.Context, cursor int64) (pullResponse, error) {
	var out pullResponse
	err := c.request(ctx, http.MethodGet, "/api/v1/sync/pull?cursor="+strconv.FormatInt(cursor, 10)+c.syncOptions(), nil, &out)
	return out, err
}

func (c Client) Wait(ctx context.Context, cursor int64) (int64, error) {
	var out struct {
		Cursor int64 `json:"cursor"`
	}
	err := c.request(ctx, http.MethodGet, "/api/v1/sync/wait?cursor="+strconv.FormatInt(cursor, 10)+c.syncOptions(), nil, &out)
	return out.Cursor, err
}
func (c Client) syncOptions() string {
	if !c.Extended {
		return ""
	}
	return "&protocol=2&history=" + strconv.FormatBool(c.History)
}

type Credentials struct {
	InstallationID string `json:"installationId,omitempty"`
	AppVersion     string `json:"appVersion"`
	Login          string `json:"login"`
	Email          string `json:"email"`
	Password       string `json:"password"`
	Device         string `json:"deviceName"`
	Platform       string `json:"platform"`
}
type Session struct {
	UserID       string `json:"userId"`
	DeviceID     string `json:"deviceId"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
}

func (c Client) Authenticate(ctx context.Context, register bool, in Credentials) (Session, error) {
	path := "login"
	if register {
		path = "register"
	}
	var out Session
	err := c.request(ctx, "POST", "/api/v1/auth/"+path, in, &out)
	return out, err
}
func (c Client) Logout(ctx context.Context) error {
	return c.request(ctx, "POST", "/api/v1/auth/logout", nil, nil)
}
func (c Client) Devices(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]any
	err := c.request(ctx, "GET", "/api/v1/devices", nil, &out)
	return out, err
}
func (c Client) Revoke(ctx context.Context, id string) error {
	return c.request(ctx, "DELETE", "/api/v1/devices/"+url.PathEscape(id), nil, nil)
}

type HTTPError int

func (e HTTPError) Error() string { return fmt.Sprintf("cloud HTTP %d", e) }
func (c Client) Refresh(ctx context.Context, token string) (Session, error) {
	var out Session
	err := c.request(ctx, "POST", "/api/v1/auth/refresh", map[string]string{"refreshToken": token}, &out)
	return out, err
}
