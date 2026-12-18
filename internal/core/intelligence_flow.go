package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"net/http"
	"strings"
	"time"
)

const activeFlowKey = "intelligence.activeFlow.v1"

type flowRequest struct {
	Action     string       `json:"action"`
	SessionID  string       `json:"sessionId"`
	Mode       string       `json:"mode"`
	Kind       string       `json:"kind"`
	Label      string       `json:"label"`
	Genre      string       `json:"genre"`
	PlaylistID string       `json:"playlistId"`
	Seed       domain.Track `json:"seed"`
	Track      domain.Track `json:"track"`
	Artist     string       `json:"artist"`
	AntiRepeat string       `json:"antiRepeat"`
	Limit      int          `json:"limit"`
}
type flowResponse struct {
	SessionID string             `json:"sessionId"`
	Flow      *intelligence.Flow `json:"flow"`
	Tracks    []domain.Track     `json:"tracks"`
}

func (a *App) handleIntelligenceFlow(w http.ResponseWriter, r *http.Request) {
	repo, ok := a.store.(intelligence.SessionRepository)
	fr, okFlow := a.store.(intelligence.FlowRepository)
	if !ok || !okFlow || a.reco == nil {
		writeAPIError(w, 503, "Intelligence недоступен")
		return
	}
	a.flowMu.Lock()
	defer a.flowMu.Unlock()
	id, _, err := a.store.SettingGet(r.Context(), activeFlowKey)
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	current, found, err := repo.DJSession(r.Context(), id)
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	response := func() {
		tracks := []domain.Track{}
		if current.Flow != nil {
			tracks = current.Flow.Batch
		}
		writeAPIJSON(w, 200, flowResponse{current.ID, current.Flow, tracks})
	}
	if r.Method == "GET" {
		response()
		return
	}
	if r.Method != "POST" {
		writeAPIError(w, 405, "требуется GET или POST")
		return
	}
	var req flowRequest
	if decodeAPIJSON(w, r, &req) != nil {
		return
	}
	if req.Action == "stop" {
		if found {
			if err = repo.EndDJSession(r.Context(), id); err != nil {
				writeAPIAppError(w, err)
				return
			}
		}
		if err = a.store.SettingSet(r.Context(), activeFlowKey, ""); err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, 200, flowResponse{Tracks: []domain.Track{}})
		return
	}
	if req.Mode != "" && req.Mode != "safe" && req.Mode != "boundaries" && req.Mode != "experiment" {
		writeAPIError(w, 400, "неизвестный режим открытий")
		return
	}
	if req.AntiRepeat != "" && req.AntiRepeat != "gentle" && req.AntiRepeat != "normal" && req.AntiRepeat != "strict" {
		writeAPIError(w, 400, "неизвестный режим повторов")
		return
	}
	if req.Action == "new" {
		if req.Mode == "" {
			req.Mode = "boundaries"
		}
		if req.Kind == "" {
			req.Kind = "surprise"
		}
		if req.AntiRepeat == "" {
			req.AntiRepeat = "normal"
		}
		switch req.Kind {
		case "surprise", "profile", "track", "artist", "album", "genre", "playlist":
		default:
			writeAPIError(w, 400, "неизвестный контекст радио")
			return
		}
		if len(req.Label) > 300 || len(req.Genre) > 160 || len(req.Artist) > 300 {
			writeAPIError(w, 400, "слишком длинный контекст")
			return
		}
		if req.Kind == "track" || req.Kind == "album" {
			if err = validateAPITrack(req.Seed); err != nil {
				writeAPIError(w, 400, "выберите композицию")
				return
			}
		}
		if req.Kind == "album" && strings.TrimSpace(req.Seed.Album) == "" {
			writeAPIError(w, 400, "укажите альбом")
			return
		}
		if req.Kind == "artist" {
			if strings.TrimSpace(req.Artist) == "" {
				writeAPIError(w, 400, "укажите исполнителя")
				return
			}
			req.Seed = domain.Track{Artists: []string{req.Artist}}
			req.Label = req.Artist
		}
		if req.Kind == "genre" && strings.TrimSpace(req.Genre) == "" {
			writeAPIError(w, 400, "выберите жанр")
			return
		}
		f := &intelligence.Flow{Mode: req.Mode, Kind: req.Kind, Label: req.Label, Seed: req.Seed, Genre: req.Genre, AntiRepeat: req.AntiRepeat, Issued: []domain.Track{}, Excluded: []domain.Track{}, ExcludedArtists: []string{}, Batch: []domain.Track{}, StartedAtMs: time.Now().UnixMilli()}
		if req.Kind == "playlist" {
			f.Seeds, err = a.store.PlaylistTracks(r.Context(), req.PlaylistID)
			if err != nil {
				writeAPIAppError(w, err)
				return
			}
			if len(f.Seeds) == 0 {
				writeAPIError(w, 400, "плейлист пуст")
				return
			}
			f.Seeds = f.Seeds[:min(40, len(f.Seeds))]
		}
		if req.Seed.ID != "" {
			f.Excluded = append(f.Excluded, req.Seed)
		}
		if found {
			if err = repo.EndDJSession(r.Context(), id); err != nil {
				writeAPIAppError(w, err)
				return
			}
		}
		current = intelligence.SessionProfile{ID: djID(), Mode: intelligence.RadioInfinite, Flow: f, Intent: "Local Intelligence " + req.Kind}
		if err = repo.CreateDJSession(r.Context(), current); err != nil {
			writeAPIAppError(w, err)
			return
		}
		if err = a.store.SettingSet(r.Context(), activeFlowKey, current.ID); err != nil {
			writeAPIAppError(w, err)
			return
		}
	} else if !found || current.Flow == nil || req.SessionID != "" && req.SessionID != current.ID {
		writeAPIError(w, 409, "сессия изменилась; откройте её заново")
		return
	}
	f := current.Flow
	if req.Mode != "" {
		f.Mode = req.Mode
	}
	if req.AntiRepeat != "" {
		f.AntiRepeat = req.AntiRepeat
	}
	switch req.Action {
	case "new", "next":
		if len(f.Issued) >= 5000 {
			writeAPIError(w, 409, "достигнут предел сессии; начните новую")
			return
		}
		limit := req.Limit
		if limit <= 0 {
			limit = 24
		}
		tracks, e := a.reco.GenerateFlow(r.Context(), *f, limit)
		if e != nil {
			writeAPIAppError(w, e)
			return
		}
		f.Batch = tracks
		for i := range f.Batch {
			f.Batch[i].DJSessionID = current.ID
		}
		for _, t := range f.Batch {
			v := t
			v.ArtworkURL = ""
			v.ExternalURL = ""
			v.Alternatives = nil
			f.Issued = append(f.Issued, v)
		}
	case "exclude-track":
		if err = validateAPITrack(req.Track); err != nil {
			writeAPIError(w, 400, "выберите композицию")
			return
		}
		f.Excluded = append(f.Excluded, req.Track)
	case "exclude-artist":
		name := strings.TrimSpace(req.Artist)
		if name == "" || len(name) > 300 {
			writeAPIError(w, 400, "выберите исполнителя")
			return
		}
		if len(f.ExcludedArtists) >= 200 {
			writeAPIError(w, 400, "слишком много исключений")
			return
		}
		f.ExcludedArtists = append(f.ExcludedArtists, name)
	case "settings":
	default:
		writeAPIError(w, 400, "неизвестное действие")
		return
	}
	if len(f.Excluded) > 5000 {
		writeAPIError(w, 400, "слишком много исключений")
		return
	}
	blocked := &identity.RecordingIndex{}
	for _, t := range f.Excluded {
		blocked.Add(t)
	}
	filtered := []domain.Track{}
	for _, t := range f.Batch {
		deny := blocked.Contains(t)
		for _, a := range t.Artists {
			for _, b := range f.ExcludedArtists {
				deny = deny || identity.Normalize(a) == identity.Normalize(b)
			}
		}
		if !deny {
			filtered = append(filtered, t)
		}
	}
	f.Batch = filtered
	f.UpdatedAtMs = time.Now().UnixMilli()
	if err = fr.UpdateDJFlow(r.Context(), current.ID, f); err != nil {
		writeAPIAppError(w, err)
		return
	}
	response()
}
