package cloud

import (
	"context"
	"net/url"
	"time"
)

type ConnectTrack struct {
	Service  string   `json:"service"`
	TrackID  string   `json:"trackId"`
	Title    string   `json:"title"`
	CoverURL string   `json:"coverUrl,omitempty"`
	Artists  []string `json:"artists"`
	Duration float64  `json:"duration"`
}
type ConnectSnapshot struct {
	Queue    []ConnectTrack `json:"queue"`
	Index    int            `json:"index"`
	Position float64        `json:"position"`
	Playing  bool           `json:"playing"`
	Volume   float64        `json:"volume"`
	Shuffle  bool           `json:"shuffle"`
	Repeat   string         `json:"repeat"`
}
type ConnectArguments struct {
	Value    float64          `json:"value"`
	Snapshot *ConnectSnapshot `json:"snapshot,omitempty"`
}
type ConnectCommand struct {
	ID            string           `json:"id"`
	Sender        string           `json:"senderDeviceId"`
	Target        string           `json:"targetDeviceId"`
	Kind          string           `json:"kind"`
	Arguments     ConnectArguments `json:"arguments"`
	Status        string           `json:"status"`
	Result        string           `json:"result"`
	OwnerRevision int64            `json:"ownerRevision"`
	Created       time.Time        `json:"createdAt"`
	Expires       time.Time        `json:"expiresAt"`
	ProfileID     string           `json:"profileId,omitempty"`
}
type ConnectDevice struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Platform      string           `json:"platform"`
	Version       string           `json:"version"`
	Online        bool             `json:"online"`
	RemoteEnabled bool             `json:"remoteEnabled"`
	LastSeen      time.Time        `json:"lastSeenAt"`
	Capabilities  []string         `json:"capabilities"`
	Snapshot      *ConnectSnapshot `json:"snapshot,omitempty"`
}
type ConnectPresence struct {
	DeviceID      string `json:"deviceId"`
	OwnerDeviceID string `json:"ownerDeviceId"`
	OwnerRevision int64  `json:"ownerRevision"`
}
type Account struct {
	UserID        string `json:"userId"`
	DeviceID      string `json:"deviceId"`
	Login         string `json:"login"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"emailVerified"`
}

func (c Client) Account(ctx context.Context) (Account, error) {
	var out Account
	err := c.request(ctx, "GET", "/api/v1/account", nil, &out)
	return out, err
}
func (c Client) Heartbeat(ctx context.Context, snapshot ConnectSnapshot, enabled bool, name, version string) (ConnectPresence, error) {
	var out ConnectPresence
	err := c.request(ctx, "POST", "/api/v1/connect/heartbeat", map[string]any{"snapshot": snapshot, "remoteEnabled": enabled, "name": name, "version": version, "capabilities": []string{"play", "pause", "toggle", "next", "previous", "seek", "volume", "state", "handoff", "shuffle", "repeat"}}, &out)
	return out, err
}
func (c Client) Players(ctx context.Context) ([]ConnectDevice, error) {
	out := []ConnectDevice{}
	err := c.request(ctx, "GET", "/api/v1/connect/players", nil, &out)
	return out, err
}
func (c Client) SendCommand(ctx context.Context, in ConnectCommand) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.request(ctx, "POST", "/api/v1/connect/commands", map[string]any{"id": in.ID, "targetDeviceId": in.Target, "kind": in.Kind, "arguments": in.Arguments, "ownerRevision": in.OwnerRevision}, &out)
	return out.ID, err
}
func (c Client) Commands(ctx context.Context) ([]ConnectCommand, error) {
	out := []ConnectCommand{}
	err := c.request(ctx, "GET", "/api/v1/connect/commands", nil, &out)
	return out, err
}
func (c Client) CommandStatus(ctx context.Context, id string) (ConnectCommand, error) {
	var out ConnectCommand
	err := c.request(ctx, "GET", "/api/v1/connect/commands/"+url.PathEscape(id), nil, &out)
	return out, err
}
func (c Client) AckCommand(ctx context.Context, id, status, result string) error {
	return c.request(ctx, "POST", "/api/v1/connect/commands/"+url.PathEscape(id)+"/ack", map[string]string{"status": status, "result": result}, nil)
}
