package core

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
)

// Экспортируемая поверхность core: тонкий слой, через который десктопная
// обёртка (package main) и мобильный пакет (gomobile) управляют App, не
// касаясь приватных полей. Бизнес-методы остаются на *App и промотиваются
// в Wails-биндинги через встраивание (см. main.go).

// Startup — точка входа Wails OnStartup: сохраняет контекст рантайма,
// инициализирует хранилище, восстанавливает состояние, запускает health-check
// и (в сборке с тегом cryonlan) LAN-сервер.
func (a *App) Startup(ctx context.Context) { a.startup(ctx) }

// Shutdown — точка входа Wails OnShutdown: останавливает плеер и закрывает
// хранилище.
func (a *App) Shutdown(ctx context.Context) { a.shutdown(ctx) }

type APIResponse struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
}

func (a *App) CallAPI(method, path, body string) APIResponse {
	if strings.TrimSpace(method) == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	a.APIHandler().ServeHTTP(recorder, req)
	return APIResponse{Status: recorder.Code, Body: recorder.Body.String()}
}

// AssetHandler returns the shared HTTP surface for the desktop asset server:
// typed API v1 plus local files and stream proxy. Mobile mounts the same API
// explicitly in its loopback server. Keeping this surface identical lets the
// React desktop transition endpoint by endpoint without Wails-only bindings.
func (a *App) AssetHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/v1/", a.APIHandler())
	mux.Handle("/", &localAssetHandler{app: a})
	return mux
}

// StartMobileServer поднимает встроенный HTTP-сервер на 127.0.0.1:<случайный
// порт> (только сборка с тегом cryonmobile): отдаёт SPA из spa, RPC /api/call,
// SSE /api/events и AssetHandler. Возвращает базовый URL для WebView и функцию
// остановки. Побочно назначает a.platform = sseHost, поэтому события backend
// начинают уходить во фронтенд через SSE.
// На сборках без тега cryonmobile возвращает ошибку (см. exports_mobile_stub.go).
func (a *App) StartMobileServer(spa fs.FS) (string, func(), error) {
	return a.startMobileServer(spa)
}
