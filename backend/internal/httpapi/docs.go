package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
)

// The documentation of the JSON API (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6): the generated files of
// internal/apidocs, the same for everybody, served only to a signed-in person (a session) or a person with a key. The
// page /api/docs is the app's own route and checks the session in the browser; the files are checked here.

const (
	// DocsOpenAPIPath, DocsMethodsPath and DocsLLMSPath are where the files answer.
	DocsOpenAPIPath = APIPrefix + "openapi.json"
	DocsMethodsPath = APIPrefix + "methods.json"
	DocsLLMSPath    = "/llms.txt"
	// DocsPagePath is the Angular page that shows them.
	DocsPagePath = "/api/docs"
)

type docFile struct {
	path, contentType string
	etag              func() string
	open              func() io.Reader
}

// docFileOf computes the ETag once, for the first person who asks: the files never change while the server runs, and a server that nobody
// asks for them does not read them, because every page of the binary that was read counts as its memory (REQ-TECH-SYS-001). It comes from
// the embedded form (in a release the packed one), so nothing is unpacked for it.
func docFileOf(path, contentType string, doc apidocs.Document) docFile {
	etag := sync.OnceValue(func() string {
		embedded, _ := doc.Embedded()
		sum := sha256.New()
		_, _ = io.Copy(sum, embedded)
		return `"` + hex.EncodeToString(sum.Sum(nil)[:12]) + `"`
	})
	return docFile{path: path, contentType: contentType, open: doc.Open, etag: etag}
}

// docsRoutes registers the files and the page. A person is who her session cookie or her key says; without either the
// answer is 401, with a key that does not work the answer of the API (401, or 403 api_disabled).
func docsRoutes(mux *http.ServeMux, sessions *auth.Service, api *API, page http.Handler, log *slog.Logger) {
	files := []docFile{
		docFileOf(DocsOpenAPIPath, "application/json; charset=utf-8", apidocs.OpenAPI),
		docFileOf(DocsMethodsPath, "application/json; charset=utf-8", apidocs.Methods),
		docFileOf(DocsLLMSPath, "text/plain; charset=utf-8", apidocs.LLMS),
	}
	for _, f := range files {
		mux.HandleFunc("GET "+f.path, func(w http.ResponseWriter, r *http.Request) {
			if !docsPerson(w, r, sessions, api, log) {
				return
			}
			h := w.Header()
			etag := f.etag()
			h.Set("ETag", etag)
			h.Set("Cache-Control", "private, no-cache")
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			h.Set("Content-Type", f.contentType)
			_, _ = io.Copy(w, f.open())
		})
	}
	// The app serves its own page; the server only keeps /api/ from being a missing route.
	mux.Handle("GET "+DocsPagePath, page)
}

// docsPerson reports whether the request comes from a signed-in person, and answers 401 when it does not. A key (the
// header Authorization) is looked at first and goes through the API's own checks: the access, the buckets, the lookup.
func docsPerson(w http.ResponseWriter, r *http.Request, sessions *auth.Service, api *API, log *slog.Logger) bool {
	if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
		if api == nil {
			writeAPIStatus(w, http.StatusUnauthorized, codes.Unauthenticated, "invalid_key", 0)
			return false
		}
		ctx, cancel := context.WithTimeout(r.Context(), api.timeout)
		defer cancel()
		_, _, ok := api.authenticateKey(ctx, w, r, api.clock.Now(), false, apiChannel)
		return ok
	}
	if sessions != nil {
		id, err := sessions.Authenticate(r.Context(), cookieValue(r, SessionCookie))
		switch {
		case err == nil && authz.Allow(id.Subject(), authz.ActionOwnSession):
			return true
		case err != nil && !errors.Is(err, auth.ErrNoSession):
			dbfail.Log(log, "docs", "reading the session", err)
			writeAPIStatus(w, http.StatusInternalServerError, codes.Internal, "internal", 0)
			return false
		}
	}
	writeAPIStatus(w, http.StatusUnauthorized, codes.Unauthenticated, "no_session", 0)
	return false
}
