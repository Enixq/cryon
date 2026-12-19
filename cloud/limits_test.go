package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthRequestLimits(t *testing.T) {
	calls := 0
	handler := authLimits(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(204) }))
	for i := 0; i < 21; i++ {
		r := httptest.NewRequest("POST", "/auth/login", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if i < 20 && w.Code != 204 {
			t.Fatal(w.Code)
		}
		if i == 20 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatal("limit not enforced", w.Code)
		}
	}
	if calls != 20 {
		t.Fatal(calls)
	}
}
func TestDecodeRejectsTrailingAndOversizeBodies(t *testing.T) {
	for _, body := range []string{`{} {}`, `{"password":"` + strings.Repeat("x", (1<<20)) + `"}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/auth/login", strings.NewReader(body))
		r.ContentLength = -1
		var in credentials
		if decode(w, r, &in) {
			t.Fatal("invalid body accepted")
		}
		if w.Code < 400 {
			t.Fatal(w.Code)
		}
	}
}
