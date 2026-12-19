package core

import (
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
	"fmt"
)

func (a *App) CloudHistorySharing() (bool, error) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.store == nil {
		return false, fmt.Errorf("store unavailable")
	}
	value, _, err := a.store.SettingGet(a.ctx, "cloud.historyEnabled")
	return value == "true", err
}
func (a *App) CloudSetHistorySharing(enabled bool) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	p, ok := a.store.(*profiled.Store)
	if !ok {
		return fmt.Errorf("profiles unavailable")
	}
	err := p.With(func(st store.Store) error { return st.(*sqlite.Store).CloudHistoryEnabled(a.ctx, enabled) })
	if err == nil {
		a.wakeCloudSync()
	}
	return err
}

func (a *App) CloudOrderPlaylists(ids []string) error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if len(ids) > 10000 {
		return fmt.Errorf("too many playlists")
	}
	p, ok := a.store.(*profiled.Store)
	if !ok {
		return fmt.Errorf("profiles unavailable")
	}
	err := p.With(func(st store.Store) error { return st.(*sqlite.Store).CloudOrderPlaylists(a.ctx, ids) })
	if err == nil {
		a.wakeCloudSync()
	}
	return err
}
