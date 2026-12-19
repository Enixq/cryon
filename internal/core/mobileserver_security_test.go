//go:build cryonmobile

package core

import (
	"io"
	"net/http"
	"testing"
	"testing/fstest"
)

func TestEmbeddedAPIOriginEnforcement(t *testing.T) {
	app := &App{}
	base, stop, err := app.startMobileServer(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for _, test := range []struct {
		name, host, origin string
		status             int
	}{
		{"native HTTP", "", "", 200},
		{"embedded browser", "", base, 200},
		{"foreign browser", "", "https://example.test", 403},
		{"rebinding", "example.test:12345", "", 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, base+"/v1/system/health", nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.host != "" {
				req.Host = test.host
			}
			req.Header.Set("Origin", test.origin)
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			_, _ = io.Copy(io.Discard, response.Body)
			if response.StatusCode != test.status {
				t.Fatalf("got %d, want %d", response.StatusCode, test.status)
			}
		})
	}
}
