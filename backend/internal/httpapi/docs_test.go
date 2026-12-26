package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The documentation files (slice 1D.21; REQ-TECH-RPC-015): a session or a key, the checked-in bytes, 401 otherwise.

func TestDocs_filesForASessionOrAKeyOnly(t *testing.T) {
	s := newSite(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	api := NewAPI(s.sessions, s.clock, log, nil)
	handler := NewHandler(Options{Web: build, Auth: s.sessions, Clock: s.clock, Log: log, API: api})
	get := func(path string, cookies []*http.Cookie, headers ...string) *http.Response {
		req := httptest.NewRequest("GET", path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Result()
	}
	key := func(email, name string, n byte) string {
		secret := "skt_" + strings.Repeat("A", 50) + "B" + string(rune('A'+n))
		sum := sha256.Sum256([]byte(secret))
		now := s.clock.Now()
		if _, err := s.pool.Exec(context.Background(), `
			INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
			SELECT user_id, $2, $3, 'READ', $4, $5, $6 FROM users WHERE email = $1`,
			email, name, sum[:], int32(authz.RoleSchoolAdmin), now, now.AddDate(0, 0, 30)); err != nil {
			t.Fatal(err)
		}
		return secret
	}
	files := map[string][]byte{DocsOpenAPIPath: apidocs.OpenAPI.Bytes(), DocsMethodsPath: apidocs.Methods.Bytes(), DocsLLMSPath: apidocs.LLMS.Bytes()}
	allow := func(a string) {
		if err := settings.SaveAPIAccess(context.Background(), s.pool, s.clock.Now(), a); err != nil {
			t.Fatal(err)
		}
		api.AccessChanged()
	}
	allow("all")
	cookies := s.signIn(seed.Mirjam)
	live := key(seed.Karin.Email, "Claude Datenübernahme", 0)
	dead := key(seed.Karin.Email, "Alter Schlüssel", 1)
	if _, err := s.pool.Exec(context.Background(), `UPDATE api_keys SET revoked_at = $1 WHERE name = 'Alter Schlüssel'`, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		if res := get(path, nil); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a session or a key: %d", path, res.StatusCode)
		}
		if res := get(path, nil, "Authorization", "Bearer "+dead); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with a revoked key: %d", path, res.StatusCode)
		}
		if res := get(path, nil, "Authorization", "Basic abc"); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with another scheme: %d", path, res.StatusCode)
		}
		for name, res := range map[string]*http.Response{"a key": get(path, nil, "Authorization", "Bearer "+live), "a session": get(path, cookies)} {
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusOK || !bytes.Equal(body, want) {
				t.Errorf("%s with %s: %d, %d bytes of %d", path, name, res.StatusCode, len(body), len(want))
			}
			if res.Header.Get("Cache-Control") != "private, no-cache" || res.Header.Get("ETag") == "" {
				t.Errorf("%s with %s: Cache-Control %q, ETag %q", path, name, res.Header.Get("Cache-Control"), res.Header.Get("ETag"))
			}
		}
		etag := get(path, cookies).Header.Get("ETag")
		if res := get(path, cookies, "If-None-Match", etag); res.StatusCode != http.StatusNotModified {
			t.Errorf("%s revalidated: %d", path, res.StatusCode)
		}
	}
	// The access off: a key is refused like every call (403 api_disabled), a session still reads: the files are the
	// same for everybody and show nothing of the school.
	allow("off")
	if res := get(DocsOpenAPIPath, nil, "Authorization", "Bearer "+live); res.StatusCode != http.StatusForbidden {
		t.Errorf("a key with the access off: %d", res.StatusCode)
	}
	if res := get(DocsOpenAPIPath, cookies); res.StatusCode != http.StatusOK {
		t.Errorf("a session with the access off: %d", res.StatusCode)
	}
	// Without the API a key is no way in; the page is the app's own route.
	bare := NewHandler(Options{Web: build, Auth: s.sessions, Clock: s.clock, Log: log})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", DocsOpenAPIPath, nil)
	req.Header.Set("Authorization", "Bearer "+live)
	bare.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("a key without the API: %d", rec.Code)
	}
	if res := get(DocsPagePath, nil); res.StatusCode == http.StatusNotFound {
		t.Errorf("%s is the app's route: %d", DocsPagePath, res.StatusCode)
	}
	// A path of the API that is no file stays a missing route.
	if res := get(APIPrefix+"nothing.json", cookies); res.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown path under /api/: %d", res.StatusCode)
	}
}
