package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

var build = fstest.MapFS{
	"index.html":                 {Data: []byte("<!doctype html><app-root></app-root>")},
	"main-AB12CD34.js":           {Data: []byte("console.log(1)")},
	"favicon.ico":                {Data: []byte("ico")},
	"chunk-7K2LQ9XA.js":          {Data: []byte("lazy")},
	"chunk-D-cKwrN5.js":          {Data: []byte("lazy too")},
	"icon-settings.js":           {Data: []byte("from public/, not fingerprinted")},
	"chunk-AAAAAAAA.js":          {Data: []byte("from public/, named like a chunk")},
	"app.webmanifest":            {Data: []byte(`{"name":"Schulkern"}`)},
	FingerprintList:              {Data: []byte("main-AB12CD34.js\nchunk-7K2LQ9XA.js\nchunk-D-cKwrN5.js\nmedia/inter-AB12CD34.woff2\n")},
	"media/inter-AB12CD34.woff2": {Data: []byte("font")},
	".gitkeep":                   {},
	"media/.hidden.txt":          {Data: []byte("hidden")},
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
	base, _ := url.Parse("https://schule.example.ch")
	h := NewHandler(Options{Web: build, BaseURL: base})
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; " +
			"font-src 'self'; connect-src 'self' wss://schule.example.ch; manifest-src 'self'; worker-src 'self'; object-src 'none'; " +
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

// connect-src names the installation's own socket origin and no other host (never a bare "wss:").
func TestSecurityHeaders_connectSourceFollowsTheBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://schule.example.ch":      "connect-src 'self' wss://schule.example.ch;",
		"https://schule.example.ch:8443": "connect-src 'self' wss://schule.example.ch:8443;",
		"http://127.0.0.1:41873":         "connect-src 'self' ws://127.0.0.1:41873;",
		"":                               "connect-src 'self';",
	}
	for raw, want := range cases {
		var base *url.URL
		if raw != "" {
			base, _ = url.Parse(raw)
		}
		res, _ := get(t, NewHandler(Options{Web: build, BaseURL: base}), "GET", "/")
		policy := res.Header.Get("Content-Security-Policy")
		if !strings.Contains(policy, want) {
			t.Errorf("base %q: policy %q lacks %q", raw, policy, want)
		}
		if strings.Contains(policy, "wss:;") || strings.Contains(policy, "wss: ") || strings.Contains(policy, "ws: ") || strings.Contains(policy, "*") {
			t.Errorf("base %q: policy %q allows sockets to any host", raw, policy)
		}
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
		{"/chunk-7K2LQ9XA.js", 200, "lazy", "public, max-age=31536000, immutable"},
		{"/chunk-D-cKwrN5.js", 200, "lazy too", "public, max-age=31536000, immutable"},
		{"/media/inter-AB12CD34.woff2", 200, "font", "public, max-age=31536000, immutable"},
		// Only the files the build's own list names are immutable; a name that merely looks hashed is revalidated.
		{"/icon-settings.js", 200, "from public/", "no-cache"},
		{"/chunk-AAAAAAAA.js", 200, "named like a chunk", "no-cache"},
		// A client-side route may hold a dot; only a missing asset is a 404.
		{"/people/nora.keller", 200, "<app-root>", "no-cache"},
		{"/people/nora.keller/plan", 200, "<app-root>", "no-cache"},
		{"/v1.2", 200, "<app-root>", "no-cache"},
		{"/missing.css", 404, "", ""},
		{"/media/missing.WOFF2", 404, "", ""},
		{"/" + FingerprintList, 404, "", ""},
		{"/favicon.ico", 200, "ico", "no-cache"},
		// Dot files are embedded with the placeholder directory but never served.
		{"/.gitkeep", 404, "", ""},
		{"/media/.hidden.txt", 404, "", ""},
		{"/.well-known", 404, "", ""},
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

// index.html and assets without a content hash in their name carry an ETag and answer 304 to a
// client that holds the current version; hashed assets are immutable and need none.
func TestFrontend_revalidation(t *testing.T) {
	web := fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html>" + strings.Repeat("<p>Schulkern</p>", 100))},
		"favicon.ico":      {Data: []byte("ico")},
		"main-AB12CD34.js": {Data: []byte("console.log(1)")},
		FingerprintList:    {Data: []byte("main-AB12CD34.js\n")},
	}
	h := NewHandler(Options{Web: web})
	fetch := func(target string, header map[string]string) *http.Response {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", target, nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		h.ServeHTTP(rec, req)
		return rec.Result()
	}

	for _, target := range []string{"/", "/login/confirm", "/favicon.ico"} {
		for _, encoding := range []string{"", "gzip"} {
			first := fetch(target, map[string]string{"Accept-Encoding": encoding})
			etag := first.Header.Get("ETag")
			if first.StatusCode != 200 || !strings.HasPrefix(etag, `"`) || first.Header.Get("Cache-Control") != "no-cache" {
				t.Fatalf("%s (%q): %d, ETag %q, Cache-Control %q", target, encoding, first.StatusCode, etag, first.Header.Get("Cache-Control"))
			}
			for _, sent := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
				again := fetch(target, map[string]string{"Accept-Encoding": encoding, "If-None-Match": sent})
				body, _ := io.ReadAll(again.Body)
				if again.StatusCode != 304 || len(body) != 0 || again.Header.Get("ETag") != etag || again.Header.Get("Cache-Control") != "no-cache" {
					t.Errorf("%s (%q) If-None-Match %s: %d with %d bytes, ETag %q", target, encoding, sent, again.StatusCode, len(body), again.Header.Get("ETag"))
				}
			}
			if stale := fetch(target, map[string]string{"Accept-Encoding": encoding, "If-None-Match": `"0123456789abcdef01234567"`}); stale.StatusCode != 200 {
				t.Errorf("%s (%q) with a stale validator: %d; want the file", target, encoding, stale.StatusCode)
			}
		}
	}
	// The gzip and the plain form are different representations.
	plain, zipped := fetch("/", nil).Header.Get("ETag"), fetch("/", map[string]string{"Accept-Encoding": "gzip"}).Header.Get("ETag")
	if plain == zipped {
		t.Errorf("the plain and the gzip form of index.html share the validator %s", plain)
	}
	// A changed file has another validator.
	web["favicon.ico"] = &fstest.MapFile{Data: []byte("new")}
	before := fetch("/favicon.ico", nil).Header.Get("ETag")
	if after := NewHandler(Options{Web: web}); before == "" {
		t.Fatal("no ETag")
	} else {
		rec := httptest.NewRecorder()
		after.ServeHTTP(rec, httptest.NewRequest("GET", "/favicon.ico", nil))
		if rec.Result().Header.Get("ETag") == before {
			t.Error("the ETag did not change with the file")
		}
	}
	if res := fetch("/main-AB12CD34.js", nil); res.Header.Get("ETag") != "" || res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("hashed asset: ETag %q, Cache-Control %q", res.Header.Get("ETag"), res.Header.Get("Cache-Control"))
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

// The gzip form the build made is what travels, and it is no file of its own.
func TestFrontend_packedByTheBuild(t *testing.T) {
	const text = "export const text = 'Schulkern';\n"
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Name = "by the build" // told apart from what the server would pack itself
	_, _ = zw.Write([]byte(text))
	_ = zw.Close()
	h := NewHandler(Options{Web: fstest.MapFS{
		"index.html":                   {Data: []byte(text)},
		".gz/index.html.gz":            {Data: packed.Bytes()},
		".gz/i18n/main-AB12CD34.js.gz": {Data: packed.Bytes()},
		".gz/broken.js.gz":             {Data: []byte("no gzip")},
		".br/index.html.br":            {Data: []byte("brotli page")},
		".br/i18n/main-AB12CD34.js.br": {Data: []byte("brotli script")},
		FingerprintList:                {Data: []byte("i18n/main-AB12CD34.js\n")},
	}})
	fetch := func(target, accept string, headers ...string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("Accept-Encoding", accept)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		h.ServeHTTP(rec, req)
		return rec
	}
	if res := fetch("/i18n/main-AB12CD34.js", "gzip"); res.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(res.Body.Bytes(), packed.Bytes()) {
		t.Errorf("the packed file: %v", res.Header())
	}
	// The build holds no plain form; who does not take gzip gets the text unpacked, with the headers of a file.
	plain := fetch("/i18n/main-AB12CD34.js", "")
	for name, want := range map[string]string{"Content-Encoding": "", "Content-Type": "text/javascript; charset=utf-8", "Vary": "Accept-Encoding",
		"Content-Length": strconv.Itoa(len(text)), "Cache-Control": "public, max-age=31536000, immutable", "Accept-Ranges": "bytes"} {
		if got := plain.Header().Get(name); got != want {
			t.Errorf("the plain file: %s is %q, want %q", name, got, want)
		}
	}
	if plain.Code != 200 || plain.Body.String() != text {
		t.Errorf("the plain file: %d %q", plain.Code, plain.Body)
	}
	if res := fetch("/i18n/main-AB12CD34.js", "", "Range", "bytes=0-5"); res.Code != 206 || res.Body.String() != text[:6] {
		t.Errorf("a part of the plain file: %d %q", res.Code, res.Body)
	}
	// Who names Brotli gets that form, also for the page itself; "*" alone may be a tool that knows gzip only.
	for _, accept := range []string{"gzip, deflate, br, zstd", "br"} {
		res := fetch("/i18n/main-AB12CD34.js", accept)
		if h := res.Header(); h.Get("Content-Encoding") != "br" || res.Body.String() != "brotli script" || h.Get("Content-Length") != "13" ||
			h.Get("Vary") != "Accept-Encoding" || h.Get("Content-Type") != "text/javascript; charset=utf-8" || h.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("Accept-Encoding %q: %v %q", accept, h, res.Body)
		}
	}
	for _, accept := range []string{"gzip, br;q=0", "*"} {
		if res := fetch("/i18n/main-AB12CD34.js", accept); res.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding %q: %v", accept, res.Header())
		}
	}
	if res := fetch("/broken.js", "br, gzip"); res.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("a file without a Brotli form: %v", res.Header())
	}
	if res := fetch("/.br/i18n/main-AB12CD34.js.br", "br"); res.Body.String() == "brotli script" {
		t.Errorf("the Brotli form is served under its own path: %d", res.Code)
	}
	tags := map[string]bool{}
	for accept, want := range map[string]string{"br": "brotli page", "gzip": packed.String(), "": text} {
		res := fetch("/some/route", accept)
		if res.Body.String() != want || res.Header().Get("ETag") == "" {
			t.Errorf("index.html with Accept-Encoding %q: %v", accept, res.Header())
		}
		if tag := res.Header().Get("ETag"); tags[tag] {
			t.Errorf("two forms of index.html share the validator %s", tag)
		} else {
			tags[tag] = true
		}
		if again := fetch("/some/route", accept, "If-None-Match", res.Header().Get("ETag")); again.Code != 304 {
			t.Errorf("index.html revalidated with Accept-Encoding %q: %d", accept, again.Code)
		}
	}
	if res := fetch("/broken.js", ""); res.Code != 500 {
		t.Errorf("a packed file that does not unpack: %d", res.Code)
	}
	if res := fetch("/.gz/i18n/main-AB12CD34.js.gz", ""); bytes.Contains(res.Body.Bytes(), []byte("by the build")) {
		t.Errorf("the packed file is served under its own path: %d", res.Code)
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
		"app.webmanifest":  {Data: []byte(`{"name":"Schulkern","short_name":"Schulkern","display":"standalone","start_url":"/"}` + strings.Repeat(" ", 200))},
		"tiny.webmanifest": {Data: []byte(`{}`)},
		FingerprintList:    {Data: []byte("main-AB12CD34.js\n")},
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

	for _, accept := range []string{"gzip;q=0.5", "GZIP", "br, gzip; q=1.0", "*", "*;q=0.1", "identity;q=0, gzip"} {
		if res := fetch("GET", "/main-AB12CD34.js", accept); res.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding %q: not compressed", accept)
		}
	}
	for _, accept := range []string{"", "br", "gzip;q=0", "gzip; q=0", "gzip;q=0.0", "gzip;q=0.000", "gzip;Q=0", "gzip;q=none",
		"*;q=0", "gzip;q=0, *", "br, gzip ; q = 0"} {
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

	// The content type does not depend on the encoding, nor on a MIME table of the system (the
	// image has none): a web manifest is one whether it travels gzipped, plain, or is too small
	// to shrink.
	for _, tc := range []struct{ target, accept, encoding string }{
		{"/app.webmanifest", "gzip", "gzip"},
		{"/app.webmanifest", "", ""},
		{"/tiny.webmanifest", "gzip", ""},
		{"/tiny.webmanifest", "", ""},
	} {
		res := fetch("GET", tc.target, tc.accept)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/manifest+json" || res.Header.Get("Content-Encoding") != tc.encoding {
			t.Errorf("%s (Accept-Encoding %q): %d, Content-Type %q, Content-Encoding %q", tc.target, tc.accept,
				res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Encoding"))
		}
	}
	for target, want := range map[string]string{"/main-AB12CD34.js": "text/javascript; charset=utf-8", "/logo.png": "image/png"} {
		if got := fetch("GET", target, "").Header.Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type %q, want %q", target, got, want)
		}
	}
}
