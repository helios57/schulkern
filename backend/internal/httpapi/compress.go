package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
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

// asset is what the server knows about one file of the frontend build.
type asset struct {
	// gz is the gzip form of a text asset, nil when the file is not text or does not shrink.
	gz []byte
	// etag is the validator of a file whose name carries no content hash (index.html, the
	// favicon): a browser revalidates those on every use and gets 304 while they are unchanged.
	etag string
}

// assets holds every servable file of the build, prepared once at start: the
// bundle budget (REQ-TECH-SYS-004) is a transfer size, and the server must not
// depend on a proxy in front to reach it. It is read-only after start.
type assets map[string]asset

// hidden reports whether a path has an element that starts with a dot. Such
// files (the committed dist/.gitkeep) are embedded but never served.
func hidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.Contains(name, "/.")
}

func prepare(web fs.FS) assets {
	out := assets{}
	// One writer for all files: a gzip writer at the best level allocates about 1 MB of tables, which
	// per file was the largest allocation of a server start (profile of slice K1).
	var zw *gzip.Writer
	_ = fs.WalkDir(web, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || hidden(name) {
			return nil
		}
		raw, err := fs.ReadFile(web, name)
		if err != nil {
			return nil
		}
		var a asset
		if !hashedAsset.MatchString(name) {
			sum := sha256.Sum256(raw)
			a.etag = hex.EncodeToString(sum[:12])
		}
		if _, ok := compressible[path.Ext(name)]; ok {
			var buf bytes.Buffer
			if zw == nil {
				zw, _ = gzip.NewWriterLevel(&buf, gzip.BestCompression)
			} else {
				zw.Reset(&buf)
			}
			_, _ = zw.Write(raw)
			_ = zw.Close()
			if buf.Len() < len(raw) {
				a.gz = buf.Bytes()
			}
		}
		out[name] = a
		return nil
	})
	return out
}

// serve answers a request for the file name of the build: 304 when the client
// holds the current version, the gzip form when there is one and the client
// accepts it, else the file through fallback. The caller has set Cache-Control.
func (a asset) serve(w http.ResponseWriter, r *http.Request, name string, fallback http.Handler) {
	zipped := a.gz != nil && acceptsGzip(r)
	if a.gz != nil {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if a.etag != "" {
		// The two encodings are different representations and carry different validators.
		etag := `"` + a.etag + `"`
		if zipped {
			etag = `"` + a.etag + `-gz"`
		}
		w.Header().Set("ETag", etag)
		if noneMatch(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if !zipped {
		fallback.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", compressible[path.Ext(name)])
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(a.gz)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(a.gz)
	}
}

// noneMatch reports whether If-None-Match names etag (weak comparison, RFC 9110 §13.1.2).
func noneMatch(r *http.Request, etag string) bool {
	for _, candidate := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			return true
		}
	}
	return false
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
