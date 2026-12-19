package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"Cryon2/internal/universe"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

func (a *App) handleUniverse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, 405, "требуется GET")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("artist"))
	if name == "" || len([]rune(name)) > 200 {
		writeAPIError(w, 400, "укажите имя исполнителя (до 200 символов)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	key := "universe:graph:v1:" + universe.Normalize(name)
	decode := func(raw string) (domain.UniverseGraph, bool) {
		var g domain.UniverseGraph
		err := json.Unmarshal([]byte(raw), &g)
		g.Cached = true
		return g, err == nil && g.RootID != "" && len(g.Nodes) > 0
	}
	var saved domain.UniverseGraph
	if a.store != nil {
		if raw, ok := store.PeekCache(ctx, a.store, key); ok {
			saved, _ = decode(raw)
		}
	}
	if a.store != nil && r.URL.Query().Get("refresh") != "true" {
		if raw, ok, _ := a.store.RecoCacheGet(ctx, key); ok {
			if g, valid := decode(raw); valid {
				writeAPIJSON(w, 200, g)
				return
			}
		}
	}
	var info domain.ArtistInfo
	var related []domain.ArtistRelation
	var relationErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); info, _ = a.getArtistContext(ctx, name) }()
	go func() { defer wg.Done(); related, relationErr = a.reco.ArtistRelations(ctx, name) }()
	wg.Wait()
	// The local library remains useful when every remote source is unavailable.
	if len(info.TopTracks) == 0 && a.store != nil {
		favorites, _ := a.store.FavoriteList(ctx)
		local, _ := a.store.LocalTrackList(ctx)
		for _, t := range local {
			favorites = append(favorites, domain.Track{ID: t.ID, Service: domain.ServiceLocal, Title: t.Title, Artists: t.Artists, Album: t.Album, PlayableKind: domain.PlayableStream})
		}
		for _, t := range favorites {
			for _, artist := range t.Artists {
				if universe.Normalize(artist) == universe.Normalize(name) {
					info.TopTracks = append(info.TopTracks, t)
					break
				}
			}
			if len(info.TopTracks) >= 20 {
				break
			}
		}
	}
	g := universe.Build(name, info, related, time.Now().UnixMilli())
	if relationErr != nil {
		g.Warnings = append(g.Warnings, "Источник похожих исполнителей сейчас недоступен.")
	}
	if a.store != nil {
		// Prefer the last complete snapshot to an empty response during an outage.
		if (len(g.Edges) == 0 || relationErr != nil) && len(saved.Edges) > 0 {
			saved.Stale = true
			saved.Warnings = []string{"Показана сохранённая карта: свежие данные источников недоступны."}
			writeAPIJSON(w, 200, saved)
			return
		}
		if len(g.Edges) > 0 && ctx.Err() == nil {
			if raw, err := json.Marshal(g); err == nil {
				_ = a.store.RecoCacheSet(ctx, key, string(raw), 24*time.Hour)
			}
		}
	}
	if ctx.Err() != nil && len(g.Edges) == 0 {
		g.Warnings = append(g.Warnings, "Время ожидания истекло. Можно повторить запрос.")
	}
	writeAPIJSON(w, 200, g)
}
