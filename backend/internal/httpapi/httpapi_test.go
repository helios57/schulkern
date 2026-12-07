package httpapi

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

var build = fstest.MapFS{
	"index.html":        {Data: []byte("<!doctype html><app-root></app-root>")},
	"main-AB12CD34.js":  {Data: []byte("console.log(1)")},
	"favicon.ico":       {Data: []byte("ico")},
	"chunk-D-cKwrN5.js": {Data: []byte("lazy")},
}

func get(t *testing.T, h http.Handler, method, target string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestProbes(t *testing.T) {
	ready := error(nil)
	h := NewHandler(Options{Web: build, Ready: func(context.Context) error { return ready }})

	if res, body := get(t, h, "GET", "/healthz"); res.StatusCode != 200 || body != "ok\n" {
		t.Fatalf("/healthz: %d %q", res.StatusCode, body)
	}
	if res, body := get(t, h, "GET", "/readyz"); res.StatusCode != 200 || body != "ready\n" {
		t.Fatalf("/readyz: %d %q", res.StatusCode, body)
	}

	ready = errors.New("dial tcp 10.0.0.5:5432: connection refused")
	res, body := get(t, h, "GET", "/readyz")
	if res.StatusCode != 503 || body != "not ready\n" {
		t.Fatalf("/readyz when not ready: %d %q; the reason must not reach the client", res.StatusCode, body)
	}
	if res, _ := get(t, h, "GET", "/healthz"); res.StatusCode != 200 {
		t.Fatalf("/healthz must stay alive when not ready: %d", res.StatusCode)
	}
	if res, _ := get(t, h, "POST", "/readyz"); res.StatusCode != 405 {
		t.Fatalf("POST /readyz: %d; want 405", res.StatusCode)
	}
}

func TestProbes_readyWithoutCheck(t *testing.T) {
	h := NewHandler(Options{Web: build})
	if res, _ := get(t, h, "GET", "/readyz"); res.StatusCode != 200 {
		t.Fatalf("/readyz: %d", res.StatusCode)
	}
}

func TestSecurityHeaders_onEveryResponse(t *testing.T) {
	h := NewHandler(Options{Web: build})
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; " +
			"font-src 'self'; connect-src 'self' wss:; manifest-src 'self'; worker-src 'self'; object-src 'none'; " +
			"frame-ancestors 'none'; form-action 'self'; base-uri 'self'; upgrade-insecure-requests",
		"Strict-Transport-Security":    "max-age=63072000; includeSubDomains",
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "strict-origin-when-cross-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
	}
	for _, target := range []string{"/", "/healthz", "/readyz", "/main-AB12CD34.js", "/missing.js", "/some/route"} {
		res, _ := get(t, h, "GET", target)
		for name, value := range want {
			if got := res.Header.Get(name); got != value {
				t.Errorf("%s: %s = %q, want %q", target, name, got, value)
			}
		}
	}
	if strings.Contains(want["Content-Security-Policy"], "unsafe") {
		t.Fatal("the policy must not allow anything unsafe")
	}
	res, _ := get(t, h, "GET", "/auth/anything")
	if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("/auth/*: Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestFrontend(t *testing.T) {
	h := NewHandler(Options{Web: build})
	cases := []struct {
		target       string
		status       int
		bodyContains string
		cache        string
	}{
		{"/", 200, "<app-root>", "no-cache"},
		{"/index.html", 200, "<app-root>", "no-cache"},
		{"/login/confirm", 200, "<app-root>", "no-cache"},
		{"/main-AB12CD34.js", 200, "console.log", "public, max-age=31536000, immutable"},
		{"/chunk-D-cKwrN5.js", 200, "lazy", "public, max-age=31536000, immutable"},
		{"/favicon.ico", 200, "ico", "no-cache"},
		{"/main-FFFFFFFF.js", 404, "", ""},
		{"/../../etc/passwd", 307, "", ""}, // the mux cleans the path; nothing outside the build is reachable
	}
	for _, tc := range cases {
		res, body := get(t, h, "GET", tc.target)
		if res.StatusCode != tc.status || !strings.Contains(body, tc.bodyContains) {
			t.Errorf("%s: %d %q", tc.target, res.StatusCode, body)
		}
		if tc.cache != "" && res.Header.Get("Cache-Control") != tc.cache {
			t.Errorf("%s: Cache-Control = %q, want %q", tc.target, res.Header.Get("Cache-Control"), tc.cache)
		}
	}
}

func TestFrontend_notBuilt(t *testing.T) {
	h := NewHandler(Options{Web: fstest.MapFS{".gitkeep": {}}})
	res, body := get(t, h, "GET", "/")
	if res.StatusCode != 503 || !strings.Contains(body, "not built") {
		t.Fatalf("/ without a build: %d %q", res.StatusCode, body)
	}
	if res, _ := get(t, h, "GET", "/healthz"); res.StatusCode != 200 {
		t.Fatalf("/healthz without a build: %d", res.StatusCode)
	}
}

// The text assets travel gzipped (REQ-TECH-SYS-004 is a transfer size); clients that do not ask
// for gzip get the plain file. Requests run concurrently: the packed assets are shared state.
func TestFrontend_compression(t *testing.T) {
	big := strings.Repeat("export const text = 'Schulkern';\n", 400)
	web := fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html>" + strings.Repeat("<p>Schulkern</p>", 100))},
		"main-AB12CD34.js": {Data: []byte(big)},
		"logo.png":         {Data: []byte(strings.Repeat("png", 400))},
	}
	h := NewHandler(Options{Web: web})

	fetch := func(method, target, accept string) *http.Response {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		h.ServeHTTP(rec, req)
		return rec.Result()
	}
	unzip := func(res *http.Response) string {
		zr, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Errorf("not gzip: %v", err)
			return ""
		}
		raw, _ := io.ReadAll(zr)
		return string(raw)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			res := fetch("GET", "/main-AB12CD34.js", "gzip, deflate, br")
			if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Vary") != "Accept-Encoding" ||
				res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" ||
				res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
				t.Errorf("headers: %v", res.Header)
			}
			if res.ContentLength >= int64(len(big))/10 {
				t.Errorf("compressed to %d of %d bytes", res.ContentLength, len(big))
			}
			if got := unzip(res); got != big {
				t.Error("the compressed asset does not decode to the file")
			}
			for _, target := range []string{"/", "/some/route"} {
				res = fetch("GET", target, "gzip")
				if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Cache-Control") != "no-cache" ||
					!strings.Contains(unzip(res), "<p>Schulkern</p>") {
					t.Errorf("%s: %v", target, res.Header)
				}
			}
		})
	}
	wg.Wait()

	for _, accept := range []string{"", "br", "gzip;q=0"} {
		res := fetch("GET", "/main-AB12CD34.js", accept)
		body, _ := io.ReadAll(res.Body)
		if res.Header.Get("Content-Encoding") != "" || string(body) != big || res.Header.Get("Vary") != "Accept-Encoding" {
			t.Fatalf("Accept-Encoding %q: encoding %q, %d bytes", accept, res.Header.Get("Content-Encoding"), len(body))
		}
	}

	res := fetch("HEAD", "/main-AB12CD34.js", "gzip")
	if body, _ := io.ReadAll(res.Body); len(body) != 0 || res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("HEAD: %d bytes", len(body))
	}
	if res = fetch("GET", "/logo.png", "gzip"); res.Header.Get("Content-Encoding") != "" {
		t.Fatal("images are not compressed again")
	}
}
