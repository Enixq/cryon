package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"Cryon2/internal/audioanalysis"
	"Cryon2/internal/domain"
)

const localAudioAnalysisCachePrefix = "audio.local.features.v1:"
const localAudioAnalysisTTL = 365 * 24 * time.Hour

var localAudioAnalysisJobs sync.Map

type localAudioAnalysisEnvelope struct {
	Track      domain.Track           `json:"track"`
	Features   audioanalysis.Features `json:"features"`
	Source     string                 `json:"source"`
	AnalyzedAt string                 `json:"analyzedAt"`
}

type localAudioPCMRequest struct {
	Track      domain.Track `json:"track"`
	PCMBase64  string       `json:"pcmBase64"`
	SampleRate int          `json:"sampleRate"`
	Channels   int          `json:"channels"`
	Source     string       `json:"source,omitempty"`
}

type localAudioStreamRequest struct {
	Track     domain.Track `json:"track"`
	StreamURL string       `json:"streamUrl"`
}

func localAudioAnalysisKey(track domain.Track) string {
	identity := strings.ToLower(strings.TrimSpace(string(track.Service))) + "\x00" + strings.TrimSpace(track.ID)
	hash := sha256.Sum256([]byte(identity))
	return localAudioAnalysisCachePrefix + hex.EncodeToString(hash[:])
}

func (a *App) getLocalAudioFeatures(ctx context.Context, track domain.Track) (localAudioAnalysisEnvelope, bool, error) {
	if a.store == nil {
		return localAudioAnalysisEnvelope{}, false, errors.New("хранилище недоступно")
	}
	raw, found, err := a.store.RecoCacheGet(ctx, localAudioAnalysisKey(track))
	if err != nil || !found {
		return localAudioAnalysisEnvelope{}, found, err
	}
	var envelope localAudioAnalysisEnvelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return localAudioAnalysisEnvelope{}, false, err
	}
	return envelope, true, nil
}

func (a *App) saveLocalAudioFeatures(ctx context.Context, track domain.Track, features audioanalysis.Features, source string) error {
	if a.store == nil {
		return errors.New("хранилище недоступно")
	}
	envelope := localAudioAnalysisEnvelope{Track: track, Features: features, Source: source, AnalyzedAt: time.Now().UTC().Format(time.RFC3339)}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	return a.store.RecoCacheSet(ctx, localAudioAnalysisKey(track), string(raw), localAudioAnalysisTTL)
}

func (a *App) queueLocalAudioStreamAnalysis(track domain.Track, streamURL string) (string, error) {
	if strings.TrimSpace(track.ID) == "" || strings.TrimSpace(string(track.Service)) == "" {
		return "", errors.New("для анализа нужны service и id трека")
	}
	if strings.TrimSpace(streamURL) == "" {
		return "", errors.New("для анализа нужен URL потока")
	}
	key := localAudioAnalysisKey(track)
	if _, found, err := a.getLocalAudioFeatures(context.Background(), track); err == nil && found {
		return key, nil
	}
	if _, loaded := localAudioAnalysisJobs.LoadOrStore(key, struct{}{}); loaded {
		return key, nil
	}
	go func() {
		defer localAudioAnalysisJobs.Delete(key)
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		wav, err := a.player.CaptureWAV(ctx, streamURL, 8)
		if err != nil {
			return
		}
		features, err := audioanalysis.AnalyzeWAV(wav)
		if err != nil {
			return
		}
		_ = a.saveLocalAudioFeatures(ctx, track, features, "stream")
	}()
	return key, nil
}

func (a *App) handleAPILocalAudioAnalysis(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		service, id := strings.TrimSpace(r.URL.Query().Get("service")), strings.TrimSpace(r.URL.Query().Get("id"))
		if service == "" || id == "" {
			writeAPIError(w, http.StatusBadRequest, "нужны service и id")
			return
		}
		envelope, found, err := a.getLocalAudioFeatures(r.Context(), domain.Track{Service: domain.ServiceID(service), ID: id})
		if err != nil {
			writeAPIAppError(w, err)
			return
		}
		if !found {
			writeAPIError(w, http.StatusNotFound, "локальный анализ ещё не готов")
			return
		}
		writeAPIJSON(w, http.StatusOK, envelope)
	case http.MethodPost:
		var request localAudioPCMRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
		if err := decoder.Decode(&request); err != nil {
			writeAPIError(w, http.StatusBadRequest, "некорректные данные PCM: "+err.Error())
			return
		}
		if strings.TrimSpace(request.Track.ID) == "" || strings.TrimSpace(string(request.Track.Service)) == "" {
			writeAPIError(w, http.StatusBadRequest, "для анализа нужны service и id трека")
			return
		}
		pcm, err := base64.StdEncoding.DecodeString(request.PCMBase64)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "некорректный PCM base64")
			return
		}
		features, err := audioanalysis.AnalyzePCM16(pcm, request.SampleRate, request.Channels)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := a.saveLocalAudioFeatures(r.Context(), request.Track, features, request.Source); err != nil {
			writeAPIAppError(w, err)
			return
		}
		writeAPIJSON(w, http.StatusOK, localAudioAnalysisEnvelope{Track: request.Track, Features: features, Source: request.Source, AnalyzedAt: time.Now().UTC().Format(time.RFC3339)})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, "требуется GET или POST")
	}
}

func (a *App) handleAPILocalAudioStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, "требуется POST")
		return
	}
	var request localAudioStreamRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	if err := decoder.Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "некорректный запрос: "+err.Error())
		return
	}
	key, err := a.queueLocalAudioStreamAnalysis(request.Track, request.StreamURL)
	if err != nil {
		writeAPIAppError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusAccepted, map[string]string{"key": key, "state": "queued"})
}

func (a *App) localAudioAnalysisSnapshot(ctx context.Context, track domain.Track) (audioanalysis.Features, bool) {
	envelope, found, err := a.getLocalAudioFeatures(ctx, track)
	if err != nil || !found {
		return audioanalysis.Features{}, false
	}
	return envelope.Features, true
}
