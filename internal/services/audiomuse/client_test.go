package audiomuse

import (
	"context"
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

func TestAudioMuseIsOptionalWhenUnset(t *testing.T) {
	if _, err := New("", "", "", "").Discover(context.Background()); err == nil {
		t.Fatal("expected disabled connector error")
	}
}
