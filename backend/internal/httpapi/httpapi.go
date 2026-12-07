// Package httpapi is the HTTP surface on the one shared http.ServeMux: probes,
// the embedded frontend and the security headers. Later slices add the auth
// endpoints and the NgGoRPC upgrade here.
package httpapi

import (
	"context"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Options configures the handler.
type Options struct {
	// Ready reports whether the installation can serve (database reachable,
	// migrations current). nil means always ready.
	Ready func(ctx context.Context) error
	// Web is the embedded frontend build; without an index.html the root answers 503.
	Web fs.FS
	// BaseURL is the installation's canonical origin (SCHULKERN_BASE_URL). The policy allows
	// sockets to it and to nothing else; nil allows same-origin connections only.
	BaseURL *url.URL
}

// NewHandler returns the handler for the whole surface.
func NewHandler(opts Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if opts.Ready != nil {
			if err := opts.Ready(r.Context()); err != nil {
				// The reason goes to the log of the caller of Ready, never to the client.
				writeText(w, http.StatusServiceUnavailable, "not ready")
				return
			}
		}
		writeText(w, http.StatusOK, "ready")
	})
	mux.Handle("GET /", spa(opts.Web))
	return securityHeaders(contentSecurityPolicy(opts.BaseURL), mux)
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body + "\n"))
}

// hashedAsset matches exactly the file names the Angular build fingerprints,
// not any name with a dash and eight characters before its extension (a file
// from public/ named icon-settings.js must not become immutable):
//
//	main-S4VCF6AU.js, polyfills-…, scripts-…, styles-L2BPCYWM.css   eight of A-Z and 0-9
//	chunk-D-cKwrN5.js, chunk-BXuQ9Ye-.js                             lazy chunks: eight of A-Z, a-z, 0-9, "-" and "_"
//	media/inter-ABCD1234.woff2                                       eight of A-Z and 0-9
//
// Only those are immutable; everything else is revalidated with its ETag.
var hashedAsset = regexp.MustCompile(
	`^(?:(?:main|polyfills|scripts|styles)-[A-Z0-9]{8}\.(?:js|css)|chunk-[A-Za-z0-9_-]{8}\.js|media/[^/]+-[A-Z0-9]{8}\.[a-z0-9]+)$`)

// spa serves the frontend build: existing files as they are, every other path
// without a file extension as index.html (client-side routes), the rest 404.
func spa(web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	build := prepare(web)
	index, hasIndex := build["index.html"]
	indexFile := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := fs.ReadFile(web, "index.html")
		if err != nil {
			writeText(w, http.StatusInternalServerError, "internal error")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(raw)
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if a, ok := build[name]; ok {
				if a.etag == "" {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				a.serve(w, r, name, files)
				return
			}
			if path.Ext(name) != "" || hidden(name) {
				http.NotFound(w, r)
				return
			}
		}
		if !hasIndex {
			writeText(w, http.StatusServiceUnavailable, "the frontend is not built into this binary")
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		index.serve(w, r, "index.html", indexFile)
	})
}
