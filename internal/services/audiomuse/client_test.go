package audiomuse

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoverUsesAdvertisedOpenAPIPaths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openapi.json" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"paths":{"/features":{"get":{}},"/similar-tracks":{"get":{}},"/song-path":{"get":{}},"/health":{"get":{}}}}`))
	}))
	defer server.Close()
	capabilities, err := New(server.URL, "", "/features", "/similar-tracks").Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !capabilities.HasFeatures || !capabilities.HasSimilar || !capabilities.HasSongPath {
		t.Fatalf("capabilities = %+v", capabilities)
	}
	if !capabilities.HasHealth {
		t.Fatalf("health endpoint was not detected: %+v", capabilities)
	}
}

func TestDiscoverReportsSetupRequiredForHTMLWizard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!DOCTYPE html><html><title>AudioMuse-AI - Setup Wizard</title></html>"))
	}))
	defer server.Close()

	_, err := New(server.URL, "", "", "").Discover(context.Background())
	if !errors.Is(err, ErrSetupRequired) {
		t.Fatalf("expected setup-required error, got %v", err)
	}
}

func TestDiscoverFallsBackToRuntimeAPIWithoutOpenAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/openapi.json", "/api/openapi.json", "/apidocs/openapi.json":
			http.NotFound(w, r)
		case "/api/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/api/track", "/api/similar_tracks":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"missing parameter"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	capabilities, err := New(server.URL, "", "", "").Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if capabilities.OpenAPIURL != "" || !capabilities.HasHealth || !capabilities.HasFeatures || !capabilities.HasSimilar {
		t.Fatalf("capabilities = %+v", capabilities)
	}
}

func TestAudioMuseIsOptionalWhenUnset(t *testing.T) {
	if _, err := New("", "", "", "").Discover(context.Background()); err == nil {
		t.Fatal("expected disabled connector error")
	}
}

func TestSimilarByMetadataUsesCurrentAudioMuseContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/similar_tracks" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("title") != "Seed" || r.URL.Query().Get("artist") != "Artist" || r.URL.Query().Get("n") != "5" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"item_id":"am-1","title":"Neighbor","author":"Band","album":"Record","distance":0.25}]`))
	}))
	defer server.Close()

	rows, err := New(server.URL, "", "", "").SimilarByMetadata(context.Background(), "Seed", "Artist", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Title != "Neighbor" || rows[0].Artist != "Band" || rows[0].Similarity <= 0 {
		t.Fatalf("rows = %+v", rows)
	}
}
