// Package web holds the embedded frontend build. `npm run build` in frontend/
// copies the Angular output into dist/; the committed dist/.gitkeep keeps
// `go vet` and `go test` working without a frontend build.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the frontend files (index.html at the root when a build is embedded).
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic("web: " + err.Error())
	}
	return sub
}
