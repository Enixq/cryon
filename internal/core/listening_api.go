package core

import (
	"Cryon2/internal/store"
	"encoding/json"
	"github.com/google/uuid"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func listeningFilter(r *http.Request) store.HistoryFilter {
	q := r.URL.Query()
	number := func(k string) int64 { v, _ := strconv.ParseInt(q.Get(k), 10, 64); return v }
	return store.HistoryFilter{FromMs: number("fromMs"), ToMs: number("toMs"), Search: q.Get("search"), Artist: q.Get("artist"), Album: q.Get("album"), Source: q.Get("source"), Limit: int(number("limit")), BeforeID: number("beforeId")}
}
func (a *App) handleListening(w http.ResponseWriter, r *http.Request) {
	s, ok := a.store.(store.ListeningStore)
	if !ok {
		writeAPIError(w, 503, "хранилище недоступно")
		return
	}
	switch r.URL.Path {
	case "/v1/listening/profile":
		if r.Method != "GET" {
			writeAPIError(w, 405, "требуется GET")
			return
		}
		p, err := a.CloudActiveProfile()
		if err != nil {
			writeAPIError(w, 503, err.Error())
			return
		}
		writeAPIJSON(w, 200, p)
	case "/v1/listening/reports":
		a.handleListeningReports(w, r, s)
	case "/v1/listening/events":
		if r.Method != "POST" {
			writeAPIError(w, 405, "требуется POST")
			return
		}
		var e store.ListeningEvent
		if decodeAPIJSON(w, r, &e) != nil {
			return
		}
		if e.ProfileID != "" {
			p, err := a.CloudActiveProfile()
			if err != nil || p.ID != e.ProfileID {
				writeAPIError(w, 409, "профиль события не активен")
				return
			}
		}
		if err := s.RecordListening(r.Context(), e); err != nil {
			writeAPIError(w, 400, err.Error())
			return
		}
		status := ""
		reason := e.EndReason
		switch e.State {
		case "playing":
			status = "started"
		case "completed":
			status = "completed"
		case "skipped":
			if e.EndReason == "user_skip" || e.EndReason == "track_change" {
				status = "skipped"
			}
		}
		if status != "" && e.RequestID != "" {
			_ = a.recordRecommendationInteraction(r.Context(), store.RecommendationInteraction{
				EventID: e.ID + ":" + status, RequestID: e.RequestID,
				RecordingID: recommendationRecordingID(e.Track), SourceID: string(e.Track.Service) + ":" + e.Track.ID,
				Origin: e.Origin, Status: status, SessionID: e.SessionID, PlaybackID: e.ID,
				Reason: reason, AtMs: e.StartedAtMs,
			})
		}
		w.WriteHeader(204)
	case "/v1/listening/history":
		if r.Method != "GET" {
			writeAPIError(w, 405, "требуется GET")
			return
		}
		out, err := s.ListeningHistory(r.Context(), listeningFilter(r))
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, 200, out)
	case "/v1/listening/stats":
		if r.Method != "GET" {
			writeAPIError(w, 405, "требуется GET")
			return
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offsetMinutes"))
		out, err := s.ListeningStats(r.Context(), listeningFilter(r), offset)
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, 200, out)
	default:
		writeAPIError(w, 404, "неизвестный маршрут")
	}
}

type listeningReport struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	CreatedAtMs int64                `json:"createdAtMs"`
	Filter      store.HistoryFilter  `json:"filter"`
	Stats       store.ListeningStats `json:"stats"`
}

var listeningReportsMu sync.Mutex

// Snapshots live in the selected profile's existing SQLite settings, not a
// second event store. Only the server computes the saved statistics.
func (a *App) handleListeningReports(w http.ResponseWriter, r *http.Request, s store.ListeningStore) {
	listeningReportsMu.Lock()
	defer listeningReportsMu.Unlock()
	const key = "listening.reports.v1"
	raw, _, err := a.store.SettingGet(r.Context(), key)
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	reports := []listeningReport{}
	if raw != "" {
		if err = json.Unmarshal([]byte(raw), &reports); err != nil {
			writeAPIAppError(w, err)
			return
		}
	}
	switch r.Method {
	case "GET":
		writeAPIJSON(w, 200, reports)
		return
	case "POST":
		var input struct {
			Title         string              `json:"title"`
			Filter        store.HistoryFilter `json:"filter"`
			OffsetMinutes int                 `json:"offsetMinutes"`
		}
		if decodeAPIJSON(w, r, &input) != nil {
			return
		}
		input.Title = strings.TrimSpace(input.Title)
		if input.Title == "" || len(input.Title) > 300 {
			writeAPIError(w, 400, "укажите название до 300 символов")
			return
		}
		stats, e := s.ListeningStats(r.Context(), input.Filter, input.OffsetMinutes)
		if e != nil {
			writeAPIAppError(w, e)
			return
		}
		reports = append([]listeningReport{{ID: uuid.NewString(), Title: input.Title, CreatedAtMs: time.Now().UnixMilli(), Filter: input.Filter, Stats: stats}}, reports...)
		if len(reports) > 12 {
			reports = reports[:12]
		}
	case "DELETE":
		id := r.URL.Query().Get("id")
		kept := []listeningReport{}
		for _, v := range reports {
			if v.ID != id {
				kept = append(kept, v)
			}
		}
		reports = kept
	default:
		writeAPIError(w, 405, "требуется GET, POST или DELETE")
		return
	}
	data, err := json.Marshal(reports)
	if err == nil {
		err = a.store.SettingSet(r.Context(), key, string(data))
	}
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	writeAPIJSON(w, 200, reports)
}
func (a *App) handleSmartCollections(w http.ResponseWriter, r *http.Request) {
	s, ok := a.store.(store.ListeningStore)
	if !ok {
		writeAPIError(w, 503, "хранилище недоступно")
		return
	}
	if r.URL.Path == "/v1/library/smart/preview" {
		if r.Method != "POST" {
			writeAPIError(w, 405, "требуется POST")
			return
		}
		var d store.SmartCollection
		if decodeAPIJSON(w, r, &d) != nil {
			return
		}
		out, err := s.EvaluateSmartCollection(r.Context(), d)
		if err != nil {
			writeAPIError(w, 400, err.Error())
			return
		}
		writeAPIJSON(w, 200, out)
		return
	}
	switch r.Method {
	case "GET":
		out, err := s.SmartCollections(r.Context())
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, 200, out)
	case "POST":
		var d store.SmartCollection
		if decodeAPIJSON(w, r, &d) != nil {
			return
		}
		out, err := s.SaveSmartCollection(r.Context(), d)
		if err != nil {
			writeAPIError(w, 400, err.Error())
			return
		}
		writeAPIJSON(w, 200, out)
	case "DELETE":
		if err := s.DeleteSmartCollection(r.Context(), r.URL.Query().Get("id")); err != nil {
			writeAPIAppError(w, err)
			return
		}
		w.WriteHeader(204)
	default:
		writeAPIError(w, 405, "требуется GET, POST или DELETE")
	}
}
