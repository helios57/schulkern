// Package httpapi is the HTTP surface on the one shared http.ServeMux: probes,
// the embedded frontend and the security headers. Later slices add the auth
// endpoints and the NgGoRPC upgrade here.
package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// Options configures the handler.
type Options struct {
	// Ready reports whether the installation can serve (database reachable,
	// migrations current). nil means always ready.
	Ready func(ctx context.Context) error
	// Web is the embedded frontend build; without an index.html the root answers 503.
	Web fs.FS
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
	return securityHeaders(mux)
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body + "\n"))
}

// hashedAsset matches the file names the Angular build fingerprints
// (main-ABCD1234.js, chunk-D-cKwrN5.js, styles-ABCD1234.css).
var hashedAsset = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.(js|css)$`)

// spa serves the frontend build: existing files as they are, every other path
// without a file extension as index.html (client-side routes), the rest 404.
func spa(web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	packed := precompress(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(web, name); err == nil && !info.IsDir() {
				if hashedAsset.MatchString(name) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				if !packed.serve(w, r, name) {
					files.ServeHTTP(w, r)
				}
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		if _, ok := packed["index.html"]; ok {
			w.Header().Set("Cache-Control", "no-cache")
			if packed.serve(w, r, "index.html") {
				return
			}
		}
		index, err := fs.ReadFile(web, "index.html")
		if errors.Is(err, fs.ErrNotExist) {
			writeText(w, http.StatusServiceUnavailable, "the frontend is not built into this binary")
			return
		}
		if err != nil {
			writeText(w, http.StatusInternalServerError, "internal error")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
