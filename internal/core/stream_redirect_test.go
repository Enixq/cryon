package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAudioClientsBoundRedirectLoops(t *testing.T) {
	for name, client := range map[string]*http.Client{"proxy": streamProxyClient, "download": streamDownloadClient} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				http.Redirect(w, r, "/loop", http.StatusFound)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
			response, err := client.Do(req)
			if response != nil {
				response.Body.Close()
			}
			if err == nil || errors.Is(err, context.DeadlineExceeded) || calls.Load() > 10 {
				t.Fatalf("redirect loop was not bounded: calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}
