// Package httpapi is the HTTP surface on the one shared http.ServeMux: probes,
// the embedded frontend, the security headers, the auth endpoints with their
// cookies and rate limit, the public school theme and the NgGoRPC upgrade
// (rpc.go).
package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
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
	// Auth is the session engine; with it the endpoints under /auth/ exist. It needs Clock and Log.
	Auth  *auth.Service
	Clock clock.Clock
	Log   *slog.Logger
	// School serves GET /theme.css and GET /school.json; the zero value registers neither.
	School SchoolSource
	// RPC is the NgGoRPC server (NewRPCServer); with it the socket upgrades at RPCPath.
	RPC *wsgrpc.Server
	// API is the JSON API with personal keys (api.go, slice 1D.20); with it POST /api/v1/{service}/{method} exists.
	API *API
	// ICal serves the calendar subscriptions at GET /ical/v1/{file} (ical.go, slice 2E.2); nil: every path under /ical/ is not found.
	ICal ICalSource
	// Routes registers the routes of core packages that serve plain HTTP of their own (the feedback
	// routes of internal/core/feedback); nil registers none.
	Routes func(mux Routes)
	// Demo is the demo mode (SCHULKERN_DEMO=1, demo.go); nil: no demo route exists.
	Demo *Demo
	// Gallery serves the journey screenshots of a test build (gallery.go); nil: /gallery/ does not exist.
	Gallery *Gallery
}

// Routes takes the routes of the surface, as http.ServeMux does.
type Routes interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// oneCaller hands every route to the mux from one line. The mux looks up the source line of whoever registers a route, for the text of its panic when
// two patterns conflict (which names both patterns too); asked for a line in each of a dozen functions, the runtime reads as many places of its
// tables, and they stay in memory (REQ-TECH-SYS-001).
type oneCaller struct{ mux *http.ServeMux }

//go:noinline
func (o oneCaller) Handle(pattern string, handler http.Handler) { o.mux.Handle(pattern, handler) }

func (o oneCaller) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	o.Handle(pattern, http.HandlerFunc(handler))
}

// NewHandler returns the handler for the whole surface.
func NewHandler(opts Options) http.Handler {
	mux := oneCaller{http.NewServeMux()}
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
	// Everything under /auth/ belongs to the server: an unknown path there is not found, also
	// /auth/demo/* of an installation without the demo mode. The patterns name their method: one
	// without would conflict with "GET /" below.
	notFound := func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusNotFound, "not found") }
	mux.HandleFunc("GET /auth/", notFound)
	mux.HandleFunc("POST /auth/", notFound)
	if opts.Auth != nil {
		(&authAPI{auth: opts.Auth, clock: opts.Clock, log: opts.Log, sockets: socketsOf(opts.RPC)}).register(mux, opts.Demo)
	}
	// The calendar subscriptions (slice 2E.2); everything else under /ical/ is not found.
	icalRoutes(mux, opts.ICal, opts.Clock, opts.Log)
	// The screenshot gallery of a test build; elsewhere (production) /gallery/ is not found, never the app.
	mux.HandleFunc("GET /gallery/", notFound)
	if opts.Gallery != nil {
		opts.Gallery.register(mux)
	}
	if opts.RPC != nil {
		mux.Handle("GET "+RPCPath, rpcHandler(opts.RPC))
	}
	// Everything under /api/ belongs to the server, never the app: an unknown path or method there is not found
	// (GET also answers HEAD).
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		mux.HandleFunc(method+" /api/", notFound)
	}
	if opts.API != nil {
		origin := ""
		if opts.BaseURL != nil {
			origin = opts.BaseURL.Scheme + "://" + opts.BaseURL.Host
		}
		opts.API.route(mux, origin)
	}
	// The documentation of the API (slice 1D.21): its files for a signed-in person or a key, its page for the app.
	pages := spa(opts.Web)
	if opts.Auth != nil {
		docsRoutes(mux, opts.Auth, opts.API, pages, opts.Log)
	}
	if opts.School.School != nil && opts.School.ThemeCSS != nil {
		opts.School.register(mux)
	}
	if opts.Routes != nil {
		opts.Routes(mux)
	}
	mux.Handle("GET /", pages)
	return securityHeaders(contentSecurityPolicy(opts.BaseURL), mux.mux)
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body + "\n"))
}

// FingerprintList is the file in the frontend build that names the files the
// build fingerprinted (main-S4VCF6AU.js, chunk-D-cKwrN5.js, styles-….css,
// media/…): one name per line, written by frontend/scripts/embed.mjs from the
// build's own statistics. Only those are immutable; every other file (the
// favicon, anything from public/, also one whose name merely looks hashed) is
// revalidated with its ETag. The list is a dot file and is never served.
const FingerprintList = ".fingerprinted"

// assetExtensions are the endings of files a frontend build can hold. A path
// with one of them that names no file is a missing asset (404); every other
// path is a client-side route, also one with a dot in it (/people/nora.keller).
var assetExtensions = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true, ".json": true, ".html": true, ".htm": true,
	".txt": true, ".xml": true, ".webmanifest": true, ".wasm": true, ".pdf": true,
	".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true, ".ico": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
}

// spa serves the frontend build: existing files as they are, a missing asset
// and every dot file as 404, every other path as index.html (client-side routes).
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
				a.serve(w, r, web, name, files)
				return
			}
			if hidden(name) || assetExtensions[strings.ToLower(path.Ext(name))] {
				http.NotFound(w, r)
				return
			}
		}
		if !hasIndex {
			writeText(w, http.StatusServiceUnavailable, "the frontend is not built into this binary")
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		index.serve(w, r, web, "index.html", indexFile)
	})
}
