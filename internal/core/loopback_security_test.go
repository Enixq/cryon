package core

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalAPIRejectsForeignBrowserOriginsAndRebinding(t *testing.T) {
	const address = "127.0.0.1:12345"
	for _, test := range []struct {
		name, host, origin, fetchSite string
		allowed                       bool
	}{
		{"native bridge", address, "", "", true},
		{"embedded WebView", address, "http://" + address, "same-origin", true},
		{"external form", address, "https://example.test", "cross-site", false},
		{"opaque origin", address, "null", "", false},
		{"other local page", address, "http://127.0.0.1:7777", "same-site", false},
		{"cross-site image", address, "", "cross-site", false},
		{"DNS rebinding", "example.test:12345", "", "same-origin", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			handler := localBrowserHandler(address, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) }))
			r := httptest.NewRequest(http.MethodPost, "http://"+test.host+"/api/call", nil)
			r.Header.Set("Origin", test.origin)
			r.Header.Set("Sec-Fetch-Site", test.fetchSite)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called != test.allowed || (!test.allowed && w.Code != http.StatusForbidden) {
				t.Fatalf("allowed=%v handler called=%v status=%d", test.allowed, called, w.Code)
			}
		})
	}
}
