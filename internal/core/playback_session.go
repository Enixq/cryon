package core

import (
	"context"
	"encoding/json"
	"net/http"
)

// Media3 and the foreground player checkpoint the same profile setting.
// Saving a playing flag records intent; restoration always starts paused.
func (a *App) handleAPIPlaybackSession(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		value, _, err := a.store.SettingGet(r.Context(), "player.session")
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, 200, map[string]string{"session": value})
		return
	}
	if r.Method != http.MethodPost {
		writeAPIError(w, 405, "требуется GET или POST")
		return
	}
	var req struct {
		ProfileID string          `json:"profileId"`
		Session   json.RawMessage `json:"session"`
	}
	if decodeAPIJSON(w, r, &req) != nil {
		return
	}
	if req.ProfileID != "" {
		p, err := a.CloudActiveProfile()
		if err != nil || p.ID != req.ProfileID {
			writeAPIError(w, 409, "профиль сессии не активен")
			return
		}
	}
	var snapshot struct {
		Queue        []json.RawMessage `json:"queue"`
		CurrentIndex int               `json:"currentIndex"`
		Position     float64           `json:"position"`
		SavedAt      int64             `json:"savedAt"`
	}
	if len(req.Session) > 2_000_000 || json.Unmarshal(req.Session, &snapshot) != nil || snapshot.Queue == nil || len(snapshot.Queue) > 1000 || snapshot.CurrentIndex < 0 || (len(snapshot.Queue) > 0 && snapshot.CurrentIndex >= len(snapshot.Queue)) || snapshot.Position < 0 || snapshot.SavedAt <= 0 {
		writeAPIError(w, 400, "некорректное состояние очереди")
		return
	}
	update := func(raw string) (string, error) {
		var previous struct {
			SavedAt int64 `json:"savedAt"`
		}
		_ = json.Unmarshal([]byte(raw), &previous)
		if previous.SavedAt > snapshot.SavedAt {
			return raw, nil
		}
		return string(req.Session), nil
	}
	var err error
	if atomic, ok := a.store.(interface {
		SettingUpdate(context.Context, string, func(string) (string, error)) error
	}); ok {
		err = atomic.SettingUpdate(r.Context(), "player.session", update)
	} else {
		raw, _, e := a.store.SettingGet(r.Context(), "player.session")
		if e != nil {
			err = e
		} else {
			next, e := update(raw)
			if e == nil {
				err = a.store.SettingSet(r.Context(), "player.session", next)
			} else {
				err = e
			}
		}
	}
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]bool{"ok": true})
}
