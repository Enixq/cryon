package core

import "net/http"

// Binding to loopback prevents LAN access, but does not stop a browser on the
// same device from submitting cross-site forms/fetches or rebinding DNS. Native
// Kotlin callers have no Origin; the embedded WebView uses this exact origin.
func localBrowserHandler(address string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if r.Host != address || (origin != "" && origin != "http://"+address) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "local application origin required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
