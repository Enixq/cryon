package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/store/sqlite"
	"Cryon2/internal/universe"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestUniverseAPIValidation(t *testing.T) {
	a := &App{}
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"GET", "/v1/universe/artist", 400}, {"POST", "/v1/universe/artist?artist=Band", 405}, {"GET", "/v1/universe/artist?artist=Unknown", 200}} {
		r := httptest.NewRecorder()
		a.APIHandler().ServeHTTP(r, httptest.NewRequest(tc.method, tc.path, nil))
		if r.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, r.Code, r.Body.String())
		}
	}
}

func TestUniverseSQLiteFreshAndOfflineSnapshot(t *testing.T) {
	ctx := context.Background()
	s := sqlite.OpenPath(filepath.Join(t.TempDir(), "universe.db"))
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g := universe.Build("Band", domain.ArtistInfo{}, []domain.ArtistRelation{{Name: "Other", Provider: "deezer", ExternalID: "123"}}, 12345)
	raw, _ := json.Marshal(g)
	key := "universe:graph:v1:band"
	if err := s.RecoCacheSet(ctx, key, string(raw), time.Hour); err != nil {
		t.Fatal(err)
	}
	a := &App{store: s}
	for _, refresh := range []bool{false, true} {
		path := "/v1/universe/artist?artist=Band"
		if refresh {
			path += "&refresh=true"
		}
		r := httptest.NewRecorder()
		a.APIHandler().ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		var got domain.UniverseGraph
		if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if r.Code != 200 || !got.Cached || got.Stale != refresh || got.FetchedAtMs != 12345 || len(got.Edges) != 1 {
			t.Fatalf("offline provenance not preserved: %+v", got)
		}
	}
}
