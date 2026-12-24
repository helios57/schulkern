package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// compressible maps the extensions of the text assets in the frontend build to
// their content types. The image is FROM scratch, so nothing is looked up in
// the operating system's MIME table: these types are set here for the gzip
// and for the plain form alike.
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
	// packed: the build holds this text asset only in its gzip form, in packedDir; it is read from there for every answer and never copied.
	packed bool
	// br: beside it stands the Brotli form, in brotliDir, for the browsers that take it: about a tenth smaller.
	br bool
	// gz is the gzip form of a text asset the server packed itself, nil when the file is not text or does not shrink.
	gz []byte
	// etag is the validator of a file the build did not fingerprint (index.html, the favicon):
	// a browser revalidates those on every use and gets 304 while they are unchanged.
	etag string
}

// packedDir holds the gzip form of the text assets as the build writes them (frontend/scripts/embed.mjs): ".gz/main-AB12CD34.js.gz". Its
// name starts with a dot, so nothing in it is served under its own path. A file that is there has no plain form in the build: that would be
// the largest part of the binary, for clients that do not take gzip. For them the server unpacks it.
const packedDir = ".gz/"

// brotliDir holds the Brotli form of the packed text assets (".br/main-AB12CD34.js.br"), which the build writes too. The standard library cannot
// write or read it, so it is only ever sent as it is.
const brotliDir = ".br/"

// assets holds every servable file of the build, prepared once at start: the
// bundle budget (REQ-TECH-SYS-004) is a transfer size, and the server must not
// depend on a proxy in front to reach it. It is read-only after start, and holds
// no content the binary has already: the idle memory (REQ-TECH-SYS-001) counts
// a copy of a file, and also every page of the binary that was read.
type assets map[string]asset

// hidden reports whether a path has an element that starts with a dot. Such
// files (the committed dist/.gitkeep) are embedded but never served.
func hidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.Contains(name, "/.")
}

func prepare(web fs.FS) assets {
	out := assets{}
	fingerprinted, brotli := map[string]bool{}, map[string]bool{}
	if list, err := fs.ReadFile(web, FingerprintList); err == nil {
		for _, name := range strings.Fields(string(list)) {
			fingerprinted[name] = true
		}
	}
	// A text asset the build did not pack is packed here. One writer for all files: a gzip writer at the best level allocates about 1 MB of tables, which
	// per file was the largest allocation of a server start (profile of slice K1).
	var zw *gzip.Writer
	_ = fs.WalkDir(web, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if inner, ok := strings.CutPrefix(name, brotliDir); ok {
			brotli[strings.TrimSuffix(inner, ".br")] = true // first in the walk
			return nil
		}
		file, a := name, asset{}
		if inner, ok := strings.CutPrefix(name, packedDir); ok {
			name, a.packed = strings.TrimSuffix(inner, ".gz"), true
			a.br = brotli[name]
		}
		if _, known := out[name]; known || hidden(name) {
			return nil // the packed forms come first in the walk, so a plain file beside one adds nothing
		}
		_, text := compressible[path.Ext(name)]
		pack := text && !a.packed
		if fingerprinted[name] && !pack {
			out[name] = a // nothing to learn from its content
			return nil
		}
		raw, err := fs.ReadFile(web, file)
		if err != nil {
			return nil
		}
		if !fingerprinted[name] {
			sum := sha256.Sum256(raw)
			a.etag = hex.EncodeToString(sum[:12])
		}
		if pack {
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
// holds the current version, the Brotli or gzip form when there is one and the
// client accepts it, else the file through fallback. The caller has set Cache-Control.
func (a asset) serve(w http.ResponseWriter, r *http.Request, web fs.FS, name string, fallback http.Handler) {
	hasZip := a.packed || a.gz != nil
	encoding, dir := "", ""
	switch {
	case a.br && accepts(r, "br"):
		encoding, dir = "br", brotliDir
	case hasZip && accepts(r, "gzip"):
		encoding, dir = "gzip", packedDir
	}
	if hasZip {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if a.etag != "" {
		// The encodings are different representations and carry different validators.
		etag := `"` + a.etag + `"`
		if encoding != "" {
			etag = `"` + a.etag + "-" + encoding + `"`
		}
		w.Header().Set("ETag", etag)
		if noneMatch(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if encoding == "" {
		if contentType, ok := compressible[path.Ext(name)]; ok {
			w.Header().Set("Content-Type", contentType)
		}
		if a.packed {
			raw, err := unpack(web, name)
			if err != nil {
				writeText(w, http.StatusInternalServerError, "internal error")
				return
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(raw))
			return
		}
		fallback.ServeHTTP(w, r)
		return
	}
	var body io.Reader = bytes.NewReader(a.gz)
	size := int64(len(a.gz))
	if a.packed {
		file, err := web.Open(dir + name + strings.TrimSuffix(dir, "/"))
		if err != nil {
			writeText(w, http.StatusInternalServerError, "internal error")
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			writeText(w, http.StatusInternalServerError, "internal error")
			return
		}
		body, size = file, info.Size()
	}
	w.Header().Set("Content-Type", compressible[path.Ext(name)])
	w.Header().Set("Content-Encoding", encoding)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, body)
	}
}

// unpack reads the plain form of a packed text asset.
func unpack(web fs.FS, name string) ([]byte, error) {
	file, err := web.Open(packedDir + name + ".gz")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	zr, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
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

// accepts reads Accept-Encoding (RFC 9110 §12.5.3): the coding with a weight
// above zero, or "*" with one when the coding is not named (Brotli has to be named: a client that
// says "*" may be a tool that knows gzip alone). "gzip;q=0", "gzip; q=0.0" and a weight that is no
// number refuse it.
func accepts(r *http.Request, want string) bool {
	named, taken, wildcard := false, false, false
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(part, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != want && coding != "*" {
			continue
		}
		weight := 1.0
		for _, param := range strings.Split(params, ";") {
			key, value, found := strings.Cut(param, "=")
			if !found || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				q = 0
			}
			weight = q
		}
		if coding == want {
			named, taken = true, weight > 0
		} else {
			wildcard = weight > 0 && want != "br"
		}
	}
	if named {
		return taken
	}
	return wildcard
}
