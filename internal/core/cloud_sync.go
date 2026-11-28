package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"Cryon2/internal/cloud"
	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
	"github.com/google/uuid"
)

const cloudURLSetting, cloudTokenSetting, cloudCursorSetting = "cloud.url", "cloud.accessToken", "cloud.cursor"

func (a *App) startCloudSync(parent context.Context) {
	go func() {
		_ = a.CloudSyncOnce()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-parent.Done():
				return
			case <-ticker.C:
				_ = a.CloudSyncOnce()
			}
		}
	}()
}

// CloudSyncOnce is intentionally callable by the UI and lifecycle worker. It
// never deletes local data and acknowledges an outbox item only after Cloud
// accepted it.
func (a *App) CloudSyncOnce() error {
	a.cloudMu.Lock()
	defer a.cloudMu.Unlock()
	if p, ok := a.store.(*profiled.Store); ok {
		return p.With(func(st store.Store) error { return a.cloudSyncStore(st) })
	}
	return a.cloudSyncStore(a.store)
}
func (a *App) cloudSyncStore(st store.Store) error {
	if st == nil || a.ctx == nil {
		return fmt.Errorf("хранилище недоступно")
	}
	url, _, err := st.SettingGet(a.ctx, cloudURLSetting)
	if err != nil {
		return err
	}
	token, _, err := st.SettingGet(a.ctx, cloudTokenSetting)
	if err != nil {
		return err
	}
	if strings.TrimSpace(url) == "" || strings.TrimSpace(token) == "" {
		return fmt.Errorf("Cloud не настроен")
	}
	s, ok := st.(*sqlite.Store)
	if !ok {
		return fmt.Errorf("Cloud доступен только для SQLite")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
	defer cancel()
	client := cloud.Client{BaseURL: url, AccessToken: token}
	for {
		events, err := s.CloudOutboxList(ctx, 50)
		if err != nil {
			return err
		}
		acked, err := client.Push(ctx, events)
		var status cloud.HTTPError
		if errors.As(err, &status) && status == 401 {
			refresh, _, _ := st.SettingGet(ctx, "cloud.refreshToken")
			session, refreshErr := client.Refresh(ctx, refresh)
			if refreshErr != nil {
				return refreshErr
			}
			user, _, _ := st.SettingGet(ctx, "cloud.userId")
			if session.UserID != user {
				return fmt.Errorf("Cloud session account mismatch")
			}
			if err = s.SaveCloudSession(ctx, url, user, session.AccessToken, session.RefreshToken); err != nil {
				return err
			}
			client.AccessToken = session.AccessToken
			acked, err = client.Push(ctx, events)
		}
		if err != nil {
			for _, e := range events {
				_ = s.CloudOutboxFail(ctx, e.EventID, err.Error(), e.Attempt+1)
			}
			return err
		}
		for _, id := range acked {
			if err := s.CloudOutboxAck(ctx, mustUUID(id)); err != nil {
				return err
			}
		}
		if len(events) < 50 {
			break
		}
		if len(acked) == 0 {
			return fmt.Errorf("Cloud did not acknowledge pending events")
		}
	}
	raw, _, _ := st.SettingGet(ctx, cloudCursorSetting)
	var cursor int64
	_, _ = fmt.Sscan(raw, &cursor)
	for {
		pulled, err := client.Pull(ctx, cursor)
		if err != nil {
			return err
		}
		for _, e := range pulled.Events {
			var t domain.Track
			if len(e.Payload) > 0 {
				if err = json.Unmarshal(e.Payload, &t); err != nil {
					return err
				}
			}
			if err = s.ApplyCloudEvent(ctx, e.Service, e.TrackID, e.Operation, t); err != nil {
				return err
			}
		}
		if pulled.NextCursor > cursor {
			if err = st.SettingSet(ctx, cloudCursorSetting, fmt.Sprint(pulled.NextCursor)); err != nil {
				return err
			}
		}
		if len(pulled.Events) > 0 && a.platform != nil {
			a.platform.Emit(favoritesChangedEvent)
		}
		if !pulled.HasMore {
			break
		}
		if pulled.NextCursor <= cursor {
			return fmt.Errorf("Cloud cursor did not advance")
		}
		cursor = pulled.NextCursor
	}
	return nil
}

func mustUUID(s string) uuid.UUID { id, _ := uuid.Parse(s); return id }
