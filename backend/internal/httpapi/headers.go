package httpapi

import (
	"net/http"
	"net/url"
	"strings"
)

// contentSecurityPolicy builds the policy of OPERATIONS-AND-DEPLOYMENT §3.
// Ported from lernja-gateway/internal/middleware/security_headers.go; changed:
// style-src has no 'unsafe-inline' (AGENTS.md §5 Theme), there is one policy
// for every route and no report-only phase, and connect-src names the
// installation's own socket origin instead of every wss: host ('self' alone
// does not cover ws/wss in every browser): wss://<host> for an https base URL,
// ws://<host> for the http one of development.
func contentSecurityPolicy(base *url.URL) string {
	connect := "connect-src 'self'"
	if base != nil && base.Host != "" {
		scheme := "wss"
		if base.Scheme == "http" {
			scheme = "ws"
		}
		connect += " " + scheme + "://" + base.Host
	}
	return "default-src 'self'; script-src 'self'; style-src 'self'; " +
		"img-src 'self' data: blob:; font-src 'self'; " + connect + "; manifest-src 'self'; " +
		"worker-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; " +
		"base-uri 'self'; upgrade-insecure-requests"
}

// securityHeaders sets the browser-side lockdown on every response.
func securityHeaders(policy string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		h.Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/auth/") {
			h.Set("Referrer-Policy", "no-referrer")
		} else {
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		}
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
