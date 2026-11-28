package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"Cryon2/internal/cloud"
	"Cryon2/internal/profiles"
	"github.com/google/uuid"
)

type SavedCloudProfile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Guest      bool   `json:"guest"`
	HasSession bool   `json:"hasSession"`
	Active     bool   `json:"active"`
}

func (a *App) CloudSavedProfiles() ([]SavedCloudProfile, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return nil, fmt.Errorf("profiles unavailable")
	}
	active, err := a.profiles.Active()
	if err != nil {
		return nil, err
	}
	out := []SavedCloudProfile{}
	for _, p := range a.profiles.Profiles() {
		item := SavedCloudProfile{ID: p.ID, Name: p.Name, Guest: p.Guest, Active: p.ID == active.ID, HasSession: p.Guest}
		if !p.Guest {
			st, err := a.profileDatabase(p)
			if err != nil {
				return nil, err
			}
			if err = st.Init(a.ctx); err != nil {
				return nil, err
			}
			token, _, err := st.SettingGet(a.ctx, cloudTokenSetting)
			st.Close()
			if err != nil {
				return nil, err
			}
			item.HasSession = token != ""
		}
		out = append(out, item)
	}
	return out, nil
}

// Switching preserves the source session. Explicit logout still revokes it.
func (a *App) CloudSwitchProfile(id string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return fmt.Errorf("profiles unavailable")
	}
	for _, p := range a.profiles.Profiles() {
		if p.ID != id {
			continue
		}
		if !p.Guest {
			st, err := a.profileDatabase(p)
			if err != nil {
				return err
			}
			if err = st.Init(a.ctx); err != nil {
				return err
			}
			token, _, err := st.SettingGet(a.ctx, cloudTokenSetting)
			st.Close()
			if err != nil {
				return err
			}
			if token == "" {
				return fmt.Errorf("sign-in required")
			}
		}
		if err := a.selectCloudProfile(p); err != nil {
			return err
		}
		if p.Guest {
			if _, err := a.store.AccountSetGuest(a.ctx); err != nil {
				return err
			}
		}
		a.wakeCloudSync()
		return nil
	}
	return profiles.ErrUnknownProfile
}

func (a *App) CloudForgetProfile(id string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return fmt.Errorf("profiles unavailable")
	}
	if _, err := uuid.Parse(id); err != nil {
		return err
	}
	var target *profiles.Profile
	for _, p := range a.profiles.Profiles() {
		if p.ID == id {
			v := p
			target = &v
			break
		}
	}
	if target == nil || target.Guest {
		return fmt.Errorf("cannot remove this profile")
	}
	active, err := a.profiles.Active()
	if err != nil {
		return err
	}
	if active.ID == id {
		for _, p := range a.profiles.Profiles() {
			if p.Guest {
				if err = a.selectCloudProfile(p); err != nil {
					return err
				}
				break
			}
		}
	}
	st, err := a.profileDatabase(*target)
	if err != nil {
		return err
	}
	if err = st.Init(a.ctx); err != nil {
		return err
	}
	base, _, _ := st.SettingGet(a.ctx, cloudURLSetting)
	token, _, _ := st.SettingGet(a.ctx, cloudTokenSetting)
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	_ = (cloud.Client{BaseURL: base, AccessToken: token}).Logout(ctx)
	cancel()
	err = st.ClearCloudSession(a.ctx)
	st.Close()
	if err != nil {
		return err
	}
	if err = a.profiles.Remove(id); err != nil {
		return err
	}
	root := filepath.Join(a.profileDir, "profiles")
	path := filepath.Join(root, id)
	if filepath.Dir(path) != root {
		return fmt.Errorf("invalid profile path")
	}
	return os.RemoveAll(path)
}

func (a *App) CloudAccount() (cloud.Account, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, err := a.activeCloudClientLocked()
	if err != nil {
		return cloud.Account{}, err
	}
	account, err := c.Account(a.ctx)
	if err == nil {
		_ = a.store.SettingSet(a.ctx, "cloud.email", account.Email)
	}
	return account, err
}
func (a *App) CloudRequestRecovery(email string) (bool, error) {
	return (cloud.Client{BaseURL: cloud.DefaultBaseURL}).RequestRecovery(a.ctx, email)
}
func (a *App) CloudConfirmRecovery(token, password string) error {
	return (cloud.Client{BaseURL: cloud.DefaultBaseURL}).ConfirmRecovery(a.ctx, token, password)
}
func (a *App) CloudRequestVerification() error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, e := a.activeCloudClientLocked()
	if e != nil {
		return e
	}
	return c.RequestVerification(a.ctx)
}
func (a *App) CloudConfirmVerification(token string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, e := a.activeCloudClientLocked()
	if e != nil {
		return e
	}
	return c.ConfirmVerification(a.ctx, token)
}
func (a *App) CloudChangePassword(current, next string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, e := a.activeCloudClientLocked()
	if e != nil {
		return e
	}
	return c.ChangePassword(a.ctx, current, next)
}
func (a *App) CloudRenameDevice(id, name string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	c, e := a.activeCloudClientLocked()
	if e != nil {
		return e
	}
	return c.RenameDevice(a.ctx, id, name)
}
