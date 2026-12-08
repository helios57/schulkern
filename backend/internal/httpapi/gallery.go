package httpapi

import (
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Gallery serves the journey screenshots of the running test build at /gallery/<sha>/ (UJ-13.S7,
// REQ-TECH-QA-011): an index grouped by step and the PNG files, read through os.Root from the
// directory of the test image's gallery layer. Only the running build's commit has a gallery; every
// other path under /gallery/ is 404, and so is all of /gallery/ where Gallery is nil (production,
// UJ-13.E4).
type Gallery struct {
	// Dir holds the files <step>.<board>.<width>.png (SCHULKERN_GALLERY_DIR).
	Dir string
	// Key is the commit of the running build as the path names it ("3f2a91c").
	Key string
}

// galleryFile is the name of a screenshot: "UJ-13.S9.Feedback.1280.png" (the shot helper of e2e/).
var galleryFile = regexp.MustCompile(`^(UJ-[0-9]{2}\.[SE][0-9]+|K[0-9]+-[a-z-]+)\.([A-Za-z-]+)\.(320|1280)\.png$`)

var galleryPage = template.Must(template.New("gallery").Parse(`<!doctype html>
<html lang="de">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Galerie · Build {{.Key}}</title></head>
<body>
<h1>Galerie · Build {{.Key}}</h1>
<p>{{len .Shots}} Bildschirmfotos, je Schritt und Board bei 320 px und 1280 px (de-CH).</p>
{{range .Steps}}<section>
<h2 id="{{.Step}}">{{.Step}}</h2>
{{range .Files}}<figure><a href="{{.}}"><img src="{{.}}" alt="{{.}}" loading="lazy" width="320"></a><figcaption>{{.}}</figcaption></figure>
{{end}}</section>
{{end}}</body>
</html>
`))

func (g *Gallery) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /gallery/{sha}/{$}", g.index)
	mux.HandleFunc("GET /gallery/{sha}/{name}", g.file)
}

// shots lists the screenshots of the directory, sorted by name.
func (g *Gallery) shots() ([]string, error) {
	entries, err := os.ReadDir(g.Dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && galleryFile.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out, nil
}

func (g *Gallery) index(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("sha") != g.Key {
		http.NotFound(w, r)
		return
	}
	shots, err := g.shots()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	type step struct {
		Step  string
		Files []string
	}
	var steps []step
	for _, name := range shots {
		id := galleryFile.FindStringSubmatch(name)[1]
		if len(steps) == 0 || steps[len(steps)-1].Step != id {
			steps = append(steps, step{Step: id})
		}
		steps[len(steps)-1].Files = append(steps[len(steps)-1].Files, name)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_ = galleryPage.Execute(w, struct {
		Key   string
		Shots []string
		Steps []step
	}{g.Key, shots, steps})
}

func (g *Gallery) file(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if r.PathValue("sha") != g.Key || !galleryFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(g.Dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	raw, err := fs.ReadFile(root.FS(), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(raw)
}

// GalleryKey is the commit a build ID names, as /gallery/<sha>/ takes it: "0.1.42-3f2a91c" and
// "3f2a91c+dirty" are "3f2a91c", "dev" stays "dev".
func GalleryKey(build string) string {
	build = strings.TrimSuffix(build, "+dirty")
	if i := strings.LastIndexByte(build, '-'); i >= 0 {
		return build[i+1:]
	}
	return build
}
