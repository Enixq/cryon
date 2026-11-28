package core

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"Cryon2/internal/cloud"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
)

type CloudSyncStatus struct {
	State       string `json:"state"`
	Pending     int    `json:"pending"`
	LastSuccess string `json:"lastSuccess"`
	Message     string `json:"message"`
}

// CloudResume is a coalesced wakeup, never an overlapping network operation.
// Called for foreground/online transitions as well as post-commit hooks.
func (a *App) CloudResume() { a.cancelCloudWatch(); a.wakeCloudSync() }

func (a *App) cancelCloudWatch() {
	a.cloudSignalMu.Lock()
	defer a.cloudSignalMu.Unlock()
	if a.cloudWatchCancel != nil {
		a.cloudWatchCancel()
	}
}

func (a *App) cloudWakeChannel() chan struct{} {
	a.cloudSignalMu.Lock()
	defer a.cloudSignalMu.Unlock()
	if a.cloudWake == nil {
		a.cloudWake = make(chan struct{}, 1)
	}
	return a.cloudWake
}
func (a *App) wakeCloudSync() {
	select {
	case a.cloudWakeChannel() <- struct{}{}:
	default:
	}
}

func (a *App) CloudStatus() CloudSyncStatus {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	a.cloudStatusMu.Lock()
	s := a.cloudStatus
	a.cloudStatusMu.Unlock()
	if a.profiles == nil {
		s.State = "guest"
		return s
	}
	p, err := a.profiles.Active()
	if err != nil || p.Guest {
		return CloudSyncStatus{State: "guest"}
	}
	_ = a.store.(*profiled.Store).With(func(st store.Store) error {
		if db, ok := st.(*sqlite.Store); ok {
			s.Pending, _ = db.CloudPendingCount(a.ctx)
		}
		if s.LastSuccess == "" {
			s.LastSuccess, _, _ = st.SettingGet(a.ctx, "cloud.lastSuccess")
		}
		return nil
	})
	if s.State == "" {
		s.State = "pending"
	}
	if s.State == "synced" && s.Pending > 0 {
		s.State = "pending"
	}
	return s
}

func (a *App) updateCloudStatus(state, message string) {
	a.cloudStatusMu.Lock()
	a.cloudStatus.State, a.cloudStatus.Message = state, message
	if state == "synced" {
		a.cloudStatus.LastSuccess = time.Now().UTC().Format(time.RFC3339)
		if a.store != nil {
			_ = a.store.SettingSet(a.ctx, "cloud.lastSuccess", a.cloudStatus.LastSuccess)
		}
	}
	value := a.cloudStatus
	a.cloudStatusMu.Unlock()
	if a.platform != nil {
		a.platform.Emit("cloud:status", value)
	}
}

func (a *App) cloudSessionForWatch() (cloud.Client, int64, bool) {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if a.profiles == nil || a.store == nil {
		return cloud.Client{}, 0, false
	}
	p, err := a.profiles.Active()
	if err != nil || p.Guest {
		return cloud.Client{}, 0, false
	}
	base, _, _ := a.store.SettingGet(a.ctx, cloudURLSetting)
	token, _, _ := a.store.SettingGet(a.ctx, cloudTokenSetting)
	raw, _, _ := a.store.SettingGet(a.ctx, cloudCursorSetting)
	var cursor int64
	_, _ = fmt.Sscan(raw, &cursor)
	history, _, _ := a.store.SettingGet(a.ctx, "cloud.historyEnabled")
	return cloud.Client{BaseURL: base, AccessToken: token, Extended: true, History: history == "true"}, cursor, base != "" && token != ""
}

func cloudWaitDelay(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (a *App) startCloudSync(parent context.Context) {
	a.cloudStart.Do(func() {
		parent, a.cloudCancel = context.WithCancel(parent)
		a.cloudContext = parent
		if p, ok := a.store.(*profiled.Store); ok {
			p.SetOnFavoriteCommit(a.wakeCloudSync)
		}
		a.wakeCloudSync()
		a.cloudWorkers.Add(2)
		go func() {
			defer a.cloudWorkers.Done()
			timer := time.NewTimer(30 * time.Second)
			defer timer.Stop()
			failures := 0
			for {
				select {
				case <-parent.Done():
					return
				case <-a.cloudWakeChannel():
				case <-timer.C:
				}
				_, _, active := a.cloudSessionForWatch()
				if !active {
					timer.Reset(30 * time.Second)
					continue
				}
				err := a.CloudSyncOnce()
				delay := 30 * time.Second
				if err != nil {
					failures++
					delay = time.Second * time.Duration(1<<min(failures, 6))
					delay += time.Duration(rand.IntN(500)) * time.Millisecond
				} else {
					failures = 0
					if a.CloudStatus().Pending > 0 {
						delay = 2 * time.Second
					}
				}
				timer.Reset(delay)
			}
		}()
		go func() {
			defer a.cloudWorkers.Done()
			failures := 0
			for parent.Err() == nil {
				watchCtx, watchCancel := context.WithCancel(parent)
				a.cloudSignalMu.Lock()
				a.cloudWatchCancel = watchCancel
				a.cloudSignalMu.Unlock()
				client, cursor, active := a.cloudSessionForWatch()
				if !active {
					watchCancel()
					if !cloudWaitDelay(parent, time.Second) {
						return
					}
					continue
				}
				current, err := client.Wait(watchCtx, cursor)
				cancelled := watchCtx.Err() != nil
				watchCancel()
				if cancelled {
					continue
				}
				if err != nil {
					failures++
					// Also wake the REST worker to refresh an expired access token.
					if failures == 1 {
						a.wakeCloudSync()
					}
					delay := time.Second*time.Duration(1<<min(failures, 6)) + time.Duration(rand.IntN(500))*time.Millisecond
					if !cloudWaitDelay(parent, delay) {
						return
					}
					continue
				}
				if failures > 0 || current > cursor {
					a.wakeCloudSync()
				}
				failures = 0
				// A pending REST sync may not yet have advanced the persisted cursor.
				// Bound notification rate instead of spinning on the same revision.
				if current > cursor && !cloudWaitDelay(parent, 150*time.Millisecond) {
					return
				}
			}
		}()
	})
}
