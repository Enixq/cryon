package listenbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthUsesCurrentPublicEndpointsAndValidatesToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/1/search/users" {
			if r.URL.Query().Get("search_term") != "Cryon" {
				t.Fatalf("search_term = %q", r.URL.Query().Get("search_term"))
			}
			_, _ = w.Write([]byte(`{"users":[]}`))
			return
		}
		if r.URL.Path == "/1/validate-token" {
			if r.Header.Get("Authorization") != "Token secret" {
				t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"valid":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	if err := NewWithCredentials(server.URL, "user", "secret").Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSearchRecordingsDecodesEnvelopeAndKeepsRankEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/1/search/recording" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("query") != "Artist" {
			t.Fatalf("query = %q", r.URL.Query().Get("query"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"recordings":[{"recording_mbid":"mbid-1","recording_name":"Song","artist_name":"Artist"},{"name":"Other","artist":"Artist"}]}`))
	}))
	defer server.Close()

	rows, err := New(server.URL).SearchRecordings(context.Background(), "Artist", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].MBID != "mbid-1" || rows[1].Rank != 2 {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestProviderErrorIsReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "temporary", http.StatusBadGateway) }))
	defer server.Close()
	if _, err := New(server.URL).SearchRecordings(context.Background(), "Artist", 5); err == nil {
		t.Fatal("expected provider error")
	}
}
