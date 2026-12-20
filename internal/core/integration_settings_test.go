package core

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"Cryon2/internal/store"
)

type integrationSettingsStore struct {
	store.Store
	values map[string]string
}

func newIntegrationSettingsStore() *integrationSettingsStore {
	return &integrationSettingsStore{values: make(map[string]string)}
}

func (s *integrationSettingsStore) SettingGet(_ context.Context, key string) (string, bool, error) {
	value, exists := s.values[key]
	return value, exists, nil
}

func (s *integrationSettingsStore) SettingSet(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

func TestIntegrationSettingsPersistAndApplyWithoutRestart(t *testing.T) {
	settings := newIntegrationSettingsStore()
	app := &App{store: settings}

	if err := app.SetListenBrainzCredentials("alexander", "listen-token"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetMusicBrainzSettings(true, "Cryon2/test"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAudioMuseSettings(true, "http://127.0.0.1:8000", "audio-token", "/api/track", "/api/similar_tracks"); err != nil {
		t.Fatal(err)
	}

	got, err := app.GetIntegrationSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !got.ListenBrainzConfigured || got.ListenBrainzUser != "alexander" {
		t.Fatalf("ListenBrainz settings = %+v", got)
	}
	if !got.MusicBrainzAutoEnrich || got.MusicBrainzUserAgent != "Cryon2/test" {
		t.Fatalf("MusicBrainz settings = %+v", got)
	}
	if !got.AudioMuseConfigured || got.AudioMuseURL != "http://127.0.0.1:8000" {
		t.Fatalf("AudioMuse settings = %+v", got)
	}
	if settings.values[keyListenBrainzToken] != "listen-token" || settings.values[keyAudioMuseToken] != "audio-token" {
		t.Fatal("tokens were not persisted")
	}

	if err := app.SetListenBrainzCredentials("alexander", ""); err != nil {
		t.Fatal(err)
	}
	if settings.values[keyListenBrainzToken] != "listen-token" {
		t.Fatal("empty token unexpectedly cleared existing credentials")
	}
}

func TestResetAudioMuseSettingsDisablesRuntime(t *testing.T) {
	settings := newIntegrationSettingsStore()
	app := &App{store: settings}
	if err := app.SetAudioMuseSettings(true, "http://127.0.0.1:8000", "token", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := app.ResetAudioMuseSettings(); err != nil {
		t.Fatal(err)
	}
	got, err := app.GetIntegrationSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.AudioMuseEnabled || got.AudioMuseConfigured {
		t.Fatalf("AudioMuse remained enabled: %+v", got)
	}
}

func TestAPIIntegrationsRoundTrip(t *testing.T) {
	settings := newIntegrationSettingsStore()
	app := &App{store: settings}

	body := []byte(`{"listenBrainzUser":"alexander","listenBrainzToken":"token","musicBrainzAutoEnrich":true,"audioMuseEnabled":false}`)
	req := httptest.NewRequest(http.MethodPut, "/v1/integrations", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	app.APIHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/integrations", nil)
	rec = httptest.NewRecorder()
	app.APIHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var result IntegrationSettings
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if !result.ListenBrainzConfigured || result.ListenBrainzUser != "alexander" || !result.MusicBrainzAutoEnrich {
		t.Fatalf("unexpected API result: %+v", result)
	}
}
