package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/recommendations"
	"Cryon2/internal/store"
	"context"
	"encoding/json"
	"strconv"
	"time"
)

func (a *App) cachedRecommendationResult(ctx context.Context, kind string, tracks []domain.Track, limit int) []domain.Track {
	persistCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer stop()
	engine := "v1"
	if a.store != nil {
		if value, ok, err := a.store.SettingGet(ctx, recommendations.EngineModeSetting); err == nil && ok && value == "v2" {
			engine = "v2"
		}
	}
	key := "offline:recommendations:v2:" + engine + ":" + kind + ":" + strconv.Itoa(limit) + ":" + a.sourceCacheScope(ctx)
	if a.reco != nil && a.reco.IndependentDiscovery() {
		key = "offline:recommendations:v3:" + engine + ":" + kind + ":" + strconv.Itoa(limit) + ":" + a.sourceCacheScope(ctx) + ":" + a.musicPolicyRevision(ctx)
	}
	if len(tracks) == 0 {
		if raw, ok := store.PeekCache(persistCtx, a.store, key); ok {
			json.Unmarshal([]byte(raw), &tracks)
			for i := range tracks {
				tracks[i].FromCache = true
			}
		}
	} else if a.store != nil {
		raw, _ := json.Marshal(tracks)
		a.store.RecoCacheSet(persistCtx, key, string(raw), 24*time.Hour)
	}
	if a.reco != nil {
		if kind == "new-releases" {
			tracks = domain.RecentTracks(tracks, time.Now())
		}
		return a.reco.Allowed(ctx, tracks)
	}
	return tracks
}
