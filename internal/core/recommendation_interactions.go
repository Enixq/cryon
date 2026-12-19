package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"github.com/google/uuid"
)

var recommendationInteractionStatuses = map[string]bool{
	"generated": true,
	"delivered": true,
	"displayed": true,
	"queued":    true,
	"started":   true,
	"completed": true,
	"skipped":   true,
	"liked":     true,
	"disliked":  true,
}

func recommendationRecordingID(track domain.Track) string {
	return string(track.Service) + ":" + track.ID
}

func (a *App) recordRecommendationInteraction(ctx context.Context, row store.RecommendationInteraction) error {
	if a.store == nil || row.RequestID == "" || row.RecordingID == "" || !recommendationInteractionStatuses[row.Status] {
		return nil
	}
	if row.EventID == "" {
		row.EventID = uuid.NewString()
	}
	if row.AtMs == 0 {
		row.AtMs = time.Now().UnixMilli()
	}
	if recorder, ok := a.store.(store.RecommendationInteractionStore); ok {
		return recorder.RecordRecommendationInteractions(ctx, []store.RecommendationInteraction{row})
	}
	return nil
}

type recommendationInteractionRequest struct {
	EventID       string `json:"eventId"`
	RequestID     string `json:"requestId"`
	RecordingID   string `json:"recordingId"`
	SourceID      string `json:"sourceId"`
	Scenario      string `json:"scenario"`
	EngineVersion string `json:"engineVersion"`
	Origin        string `json:"origin"`
	Status        string `json:"status"`
	SessionID     string `json:"sessionId"`
	PlaybackID    string `json:"playbackId"`
	Reason        string `json:"reason"`
	Position      int    `json:"position"`
	AtMs          int64  `json:"atMs"`
}

func (a *App) handleRecommendationInteraction(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		reader, ok := a.store.(store.RecommendationInteractionQueryStore)
		if !ok {
			writeAPIError(w, http.StatusServiceUnavailable, "хранилище не поддерживает чтение ledger")
			return
		}
		requestID := strings.TrimSpace(r.URL.Query().Get("requestId"))
		if requestID == "" {
			writeAPIError(w, http.StatusBadRequest, "укажите requestId")
			return
		}
		rows, err := reader.ListRecommendationInteractions(r.Context(), requestID, 1000)
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, http.StatusOK, rows)
		return
	}
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, "требуется GET или POST")
		return
	}
	var req recommendationInteractionRequest
	if decodeAPIJSON(w, r, &req) != nil {
		return
	}
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	if !recommendationInteractionStatuses[req.Status] {
		writeAPIError(w, http.StatusBadRequest, "неизвестный статус рекомендации")
		return
	}
	if strings.TrimSpace(req.RequestID) == "" || strings.TrimSpace(req.RecordingID) == "" {
		writeAPIError(w, http.StatusBadRequest, "укажите requestId и recordingId")
		return
	}
	if req.Position < 0 {
		writeAPIError(w, http.StatusBadRequest, "некорректная позиция")
		return
	}
	err := a.recordRecommendationInteraction(r.Context(), store.RecommendationInteraction{
		EventID: req.EventID, RequestID: req.RequestID, RecordingID: req.RecordingID,
		SourceID: req.SourceID, Scenario: req.Scenario, EngineVersion: req.EngineVersion,
		Origin: req.Origin, Status: req.Status, SessionID: req.SessionID,
		PlaybackID: req.PlaybackID, Reason: req.Reason, Position: req.Position, AtMs: req.AtMs,
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		writeAPIAppError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
