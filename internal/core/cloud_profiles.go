package core

import (
	"Cryon2/internal/cloud"
	"Cryon2/internal/logging"
	"Cryon2/internal/profiles"
	"Cryon2/internal/services"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
	"Cryon2/internal/update"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (a *App) openProfiles() (*sqlite.Store, error) {
	dir, err := logging.DataDir(appName)
	if err != nil {
		return nil, err
	}
	a.profileDir = dir
	a.profiles, err = profiles.Open(filepath.Join(dir, "profiles.json"))
	if err != nil {
		return nil, err
	}
	p, err := a.profiles.Active()
	if err != nil {
		return nil, err
	}
	return a.profileDatabase(p)
}
func (a *App) profileDatabase(p profiles.Profile) (*sqlite.Store, error) {
	if p.Guest {
		return sqlite.OpenPath(filepath.Join(a.profileDir, "cryon.db")), nil
	}
	dir := filepath.Join(a.profileDir, "profiles", p.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return sqlite.OpenPath(filepath.Join(dir, "cryon.db")), nil
}
func (a *App) CloudProfiles() []profiles.Profile {
	if a.profiles == nil {
		return nil
	}
	return a.profiles.Profiles()
}
func (a *App) CloudActiveProfile() (profiles.Profile, error) {
	if a.profiles == nil {
		return profiles.Profile{}, fmt.Errorf("profiles unavailable")
	}
	return a.profiles.Active()
}

// Caller holds cloudMu; no sync request can observe a partially switched session.
func (a *App) selectCloudProfile(p profiles.Profile) error {
	// Stop durable jobs before switching; their final writes stay in the old DB.
	if a.workerCancel != nil {
		a.workerCancel()
		if a.workerDone != nil {
			<-a.workerDone
		}
		defer a.startJobWorker(a.ctx)
	}
	a.profileGate.Lock()
	defer a.profileGate.Unlock()
	a.librarySyncMu.Lock()
	defer a.librarySyncMu.Unlock()
	a.dj.Lock()
	if a.dj.cancel != nil {
		a.dj.cancel()
	}
	done := a.dj.done
	a.dj.Unlock()
	if done != nil {
		<-done
	}
	a.dj.Lock()
	a.dj.ready = nil
	a.dj.pending = nil
	a.dj.sessionID = ""
	a.dj.jobID = ""
	a.dj.Unlock()
	st, err := a.profileDatabase(p)
	if err != nil {
		return err
	}
	if err = st.Init(a.ctx); err != nil {
		return err
	}
	proxy, ok := a.store.(*profiled.Store)
	if !ok {
		st.Close()
		return fmt.Errorf("profile store unavailable")
	}
	if err = proxy.Swap(st, func() error { return a.profiles.Select(p.ID) }); err != nil {
		st.Close()
		return err
	}
	a.profileEpoch++
	a.cancelCloudWatch()
	a.cloudStatusMu.Lock()
	a.cloudStatus = CloudSyncStatus{}
	a.cloudStatusMu.Unlock()
	a.vkWebLogin.Lock()
	if attempt := a.vkWebLogin.current; attempt != nil {
		attempt.cancel()
		attempt.State = "cancelled"
	}
	a.vkWebLogin.current = nil
	a.vkWebLogin.Unlock()
	a.yaLogin.mu.Lock()
	a.yaLogin.deviceCode = ""
	a.yaLogin.expires = time.Time{}
	a.yaLogin.mu.Unlock()
	if a.player != nil {
		_ = a.player.Stop()
	}
	// Source clients carry credentials in memory. Rebuild them from this profile.
	a.reloadProfileSources()
	if a.platform != nil {
		a.platform.Emit("profile:changed", p)
		a.platform.Emit(favoritesChangedEvent)
		a.platform.Emit(recoChangedEvent)
	}
	return nil
}
func (a *App) CloudLogin(base, login, email, password string, register bool) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil || a.ctx == nil {
		return fmt.Errorf("profiles unavailable")
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	session, err := (cloud.Client{BaseURL: base}).Authenticate(a.ctx, register, cloud.Credentials{Login: login, Email: email, Password: password, Device: "Cryon", Platform: runtime.GOOS, AppVersion: update.Version, InstallationID: a.profiles.InstallationID()})
	if err != nil {
		return err
	}
	if session.UserID == "" || session.AccessToken == "" {
		return fmt.Errorf("invalid Cloud session")
	}
	var target profiles.Profile
	for _, p := range a.profiles.Profiles() {
		if p.CloudUserID == session.UserID && cloud.SameInstance(p.CloudInstance, base) {
			target = p
			break
		}
	}
	if target.ID == "" {
		target, err = a.profiles.Add(login, false)
		if err != nil {
			return err
		}
		if err = a.profiles.BindCloud(target.ID, session.UserID, base); err != nil {
			return err
		}
		target.CloudUserID = session.UserID
		target.CloudInstance = base
	}
	st, err := a.profileDatabase(target)
	if err != nil {
		return err
	}
	if err = st.Init(a.ctx); err != nil {
		return err
	}
	defer st.Close()
	if err = st.SaveCloudSession(a.ctx, base, session.UserID, session.AccessToken, session.RefreshToken); err != nil {
		return err
	}
	if register {
		if err = st.SettingSet(a.ctx, "cloud.email", email); err != nil {
			return err
		}
	}
	// The account endpoint is available on v0.2.43 servers too; newer servers
	// additionally return email. Keep cached email when talking to an older API.
	if account, e := (cloud.Client{BaseURL: base, AccessToken: session.AccessToken}).Account(a.ctx); e == nil && account.UserID == session.UserID && account.Email != "" {
		if err = st.SettingSet(a.ctx, "cloud.email", account.Email); err != nil {
			return err
		}
	}
	if err = a.selectCloudProfile(target); err != nil {
		return err
	}
	a.wakeCloudSync()
	return nil
}
func (a *App) CloudLogout() error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil {
		return fmt.Errorf("profiles unavailable")
	}
	// Local logout must succeed offline; clearing both secrets prevents reuse.
	base, _, _ := a.store.SettingGet(a.ctx, cloudURLSetting)
	token, _, _ := a.store.SettingGet(a.ctx, cloudTokenSetting)
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	_ = (cloud.Client{BaseURL: base, AccessToken: token}).Logout(ctx)
	if err := a.store.(*profiled.Store).With(func(st store.Store) error { return st.(*sqlite.Store).ClearCloudSession(a.ctx) }); err != nil {
		return err
	}
	for _, p := range a.profiles.Profiles() {
		if p.Guest {
			return a.selectCloudProfile(p)
		}
	}
	return fmt.Errorf("guest profile missing")
}
func (a *App) CloudDevices() ([]map[string]any, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	base, _, _ := a.store.SettingGet(a.ctx, cloudURLSetting)
	token, _, _ := a.store.SettingGet(a.ctx, cloudTokenSetting)
	return (cloud.Client{BaseURL: base, AccessToken: token}).Devices(a.ctx)
}
func (a *App) CloudRevokeDevice(id string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	base, _, _ := a.store.SettingGet(a.ctx, cloudURLSetting)
	token, _, _ := a.store.SettingGet(a.ctx, cloudTokenSetting)
	return (cloud.Client{BaseURL: base, AccessToken: token}).Revoke(a.ctx, id)
}
func (a *App) CloudImportGuestFavorites() error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	p, err := a.profiles.Active()
	if err != nil {
		return err
	}
	if p.Guest {
		return fmt.Errorf("войдите в Cloud")
	}
	guest := sqlite.OpenPath(filepath.Join(a.profileDir, "cryon.db"))
	if err = guest.Init(a.ctx); err != nil {
		return err
	}
	defer guest.Close()
	tracks, err := guest.FavoriteList(a.ctx)
	if err != nil {
		return err
	}
	st, err := a.profileDatabase(p)
	if err != nil {
		return err
	}
	if err = st.Init(a.ctx); err != nil {
		return err
	}
	defer st.Close()
	if err := st.ImportCloudFavorites(a.ctx, tracks); err != nil {
		return err
	}
	a.wakeCloudSync()
	return nil
}

func (a *App) reloadProfileSources() {
	if a.reco != nil {
		a.reco.SetLastFMKey(a.cfg.LastFMAPIKey)
	}
	a.registry, a.local = services.BuildRegistry(a.cfg)
	a.loadLocalLibraryCache(a.ctx)
	a.restoreYandexToken(a.ctx)
	a.restoreLastFMKey(a.ctx)
	a.restoreServiceCredentials(a.ctx)
}
