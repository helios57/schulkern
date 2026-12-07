package httpapi

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// compressible maps the extensions of the text assets in the frontend build to
// their content types. The image is FROM scratch, so nothing is looked up in
// the operating system's MIME table.
var compressible = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".svg":         "image/svg+xml",
	".json":        "application/json",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json",
}

// packed holds the gzip form of the text assets, built once at start: the
// bundle budget (REQ-TECH-SYS-004) is a transfer size, and the server must not
// depend on a proxy in front to reach it. It is read-only after start.
type packed map[string][]byte

func precompress(web fs.FS) packed {
	out := packed{}
	// One writer for all files: a gzip writer at the best level allocates about 1 MB of tables, which
	// per file was the largest allocation of a server start (profile of slice K1).
	var zw *gzip.Writer
	_ = fs.WalkDir(web, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if _, ok := compressible[path.Ext(name)]; !ok {
			return nil
		}
		raw, err := fs.ReadFile(web, name)
		if err != nil {
			return nil
		}
		var buf bytes.Buffer
		if zw == nil {
			zw, _ = gzip.NewWriterLevel(&buf, gzip.BestCompression)
		} else {
			zw.Reset(&buf)
		}
		_, _ = zw.Write(raw)
		_ = zw.Close()
		if buf.Len() < len(raw) {
			out[name] = buf.Bytes()
		}
		return nil
	})
	return out
}

// serve writes the gzip form of name if there is one and the client accepts
// it, and reports whether it did. The caller has set Cache-Control.
func (p packed) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	body, ok := p[name]
	if !ok {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		return false
	}
	w.Header().Set("Content-Type", compressible[path.Ext(name)])
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
	return true
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") && strings.ReplaceAll(params, " ", "") != "q=0" {
			return true
		}
	}
	return false
}
