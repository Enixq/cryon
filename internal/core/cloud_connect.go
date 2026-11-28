package core

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"Cryon2/internal/cloud"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
	"Cryon2/internal/update"
	"github.com/google/uuid"
)

func (a *App) activeCloudClientLocked() (cloud.Client, error) {
	if a.profiles == nil || a.store == nil {
		return cloud.Client{}, fmt.Errorf("Cloud unavailable")
	}
	p, err := a.profiles.Active()
	if err != nil || p.Guest {
		return cloud.Client{}, fmt.Errorf("Cloud sign-in required")
	}
	base, _, err := a.store.SettingGet(a.ctx, cloudURLSetting)
	if err != nil {
		return cloud.Client{}, err
	}
	token, _, err := a.store.SettingGet(a.ctx, cloudTokenSetting)
	if err != nil {
		return cloud.Client{}, err
	}
	if base == "" || token == "" {
		return cloud.Client{}, fmt.Errorf("Cloud sign-in required")
	}
	return cloud.Client{BaseURL: base, AccessToken: token}, nil
}

// A stale UI/native worker cannot publish the previous account's track after
// the active profile changes while a network request was in flight.
func (a *App) CloudConnectHeartbeatForProfile(profileID string, snapshot cloud.ConnectSnapshot, enabled bool) (cloud.ConnectPresence, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return cloud.ConnectPresence{}, fmt.Errorf("profiles unavailable")
	}
	p, err := a.profiles.Active()
	if err != nil || p.Guest || p.ID != profileID {
		return cloud.ConnectPresence{}, fmt.Errorf("stale profile")
	}
	return a.cloudConnectHeartbeatLocked(snapshot, enabled)
}

func (a *App) cloudConnectHeartbeatLocked(snapshot cloud.ConnectSnapshot, enabled bool) (cloud.ConnectPresence, error) {
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return cloud.ConnectPresence{}, err
	}
	name, _ := os.Hostname()
	if runtime.GOOS == "android" {
		name = "Android"
	}
	if name == "" {
		name = "Windows PC"
	}
	out, err := c.Heartbeat(a.ctx, snapshot, enabled, name, update.Version)
	if err == nil {
		_ = a.store.SettingSet(a.ctx, "cloud.deviceId", out.DeviceID)
	}
	return out, err
}
func (a *App) CloudConnectDevices() ([]cloud.ConnectDevice, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return nil, err
	}
	return c.Players(a.ctx)
}
func (a *App) CloudConnectSend(command cloud.ConnectCommand) (string, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return "", fmt.Errorf("profiles unavailable")
	}
	p, profileErr := a.profiles.Active()
	if profileErr != nil || p.ID != command.ProfileID {
		return "", fmt.Errorf("stale profile")
	}
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return "", err
	}
	if _, err = uuid.Parse(command.ID); err != nil {
		return "", err
	}
	return c.SendCommand(a.ctx, command)
}
func (a *App) CloudConnectResult(id string) (cloud.ConnectCommand, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return cloud.ConnectCommand{}, err
	}
	return c.CommandStatus(a.ctx, id)
}
func (a *App) CloudConnectPollForProfile(profileID string) ([]cloud.ConnectCommand, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return nil, fmt.Errorf("profiles unavailable")
	}
	active, profileErr := a.profiles.Active()
	if profileErr != nil || active.ID != profileID || active.Guest {
		return nil, fmt.Errorf("stale profile")
	}
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return nil, err
	}
	commands, err := c.Commands(a.ctx)
	if err != nil {
		return nil, err
	}
	p, err := a.profiles.Active()
	if err != nil {
		return nil, err
	}
	out := []cloud.ConnectCommand{}
	for _, command := range commands {
		if !map[string]bool{"play": true, "pause": true, "toggle": true, "next": true, "previous": true, "seek": true, "volume": true, "state": true, "handoff": true, "shuffle": true, "repeat": true}[command.Kind] || time.Now().After(command.Expires) {
			continue
		}
		var execute bool
		var status, result string
		err = a.store.(*profiled.Store).With(func(st store.Store) error {
			var e error
			execute, status, result, e = st.(*sqlite.Store).BeginCloudCommand(a.ctx, command.ID)
			return e
		})
		if err != nil {
			return nil, err
		}
		if !execute {
			if err = c.AckCommand(a.ctx, command.ID, status, result); err != nil {
				return nil, err
			}
			continue
		}
		if err = c.AckCommand(a.ctx, command.ID, "executing", ""); err != nil {
			_ = a.store.(*profiled.Store).With(func(st store.Store) error {
				return st.(*sqlite.Store).FinishCloudCommand(a.ctx, command.ID, "failed", "interrupted")
			})
			return nil, err
		}
		command.ProfileID = p.ID
		out = append(out, command)
	}
	return out, nil
}
func (a *App) CloudConnectAck(id, status, result string) error {
	if (status != "completed" && status != "failed") || !map[string]bool{"ok": true, "service_unavailable": true, "interrupted": true, "execution_failed": true, "stale": true, "timeout": true}[result] {
		return fmt.Errorf("invalid result")
	}
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return err
	}
	err = a.store.(*profiled.Store).With(func(st store.Store) error { return st.(*sqlite.Store).FinishCloudCommand(a.ctx, id, status, result) })
	if err != nil {
		return err
	}
	return c.AckCommand(a.ctx, id, status, result)
}

// Resolve on the target device, with its own credentials. No audio URL or
// music-service token is included in a Cloud snapshot or result.
func (a *App) CloudConnectPrepare(profileID string, snapshot cloud.ConnectSnapshot) error {
	release := GuardProfileOperation(a)
	defer release()
	if a.profiles == nil {
		return fmt.Errorf("profiles unavailable")
	}
	active, profileErr := a.profiles.Active()
	if profileErr != nil || active.ID != profileID || active.Guest {
		return fmt.Errorf("stale profile")
	}
	if snapshot.Index < 0 || snapshot.Index >= len(snapshot.Queue) || len(snapshot.Queue) > 200 {
		return fmt.Errorf("invalid playback snapshot")
	}
	t := snapshot.Queue[snapshot.Index]
	if t.Service == "local" || t.TrackID == "" {
		return fmt.Errorf("service unavailable on target")
	}
	_, err := a.GetAudioStream(t.Service, t.TrackID)
	if err != nil {
		return fmt.Errorf("service unavailable on target")
	}
	return nil
}
