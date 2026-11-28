package main

import (
	"net"
	"net/http"
	"sync"
	"time"
)

type requestWindow struct {
	start time.Time
	count int
}

// Limit unauthenticated requests by transport peer. Proxy headers are deliberately ignored.
func authLimits(next http.Handler) http.Handler {
	var mu sync.Mutex
	windows := map[string]requestWindow{}
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		now := time.Now()
		mu.Lock()
		if len(windows) >= 4096 {
			for key, v := range windows {
				if now.Sub(v.start) >= time.Minute {
					delete(windows, key)
				}
			}
		}
		v, exists := windows[host]
		if !exists && len(windows) >= 4096 {
			mu.Unlock()
			w.Header().Set("Retry-After", "60")
			write(w, 429, map[string]string{"error": "try later"})
			return
		}
		if now.Sub(v.start) >= time.Minute {
			v = requestWindow{start: now}
		}
		v.count++
		windows[host] = v
		mu.Unlock()
		if v.count > 20 {
			w.Header().Set("Retry-After", "60")
			write(w, 429, map[string]string{"error": "too many requests"})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "1")
			write(w, 503, map[string]string{"error": "try later"})
			return
		}
		next.ServeHTTP(w, r)
	})
}
