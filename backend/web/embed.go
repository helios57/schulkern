// Package web holds the embedded frontend build. `npm run build` in frontend/
// copies the Angular output into dist/; the committed dist/.gitkeep keeps
// `go vet` and `go test` working without a frontend build.
package web

import (
	"archive/zip"
	"cmp"
	"embed"
	"io/fs"
	"slices"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// archive is the file of the build that holds the packed forms of its text assets (.gz/…, .br/…; frontend/scripts/embed.mjs), stored as they
// are. As one file they stand together in the binary and stay out of the memory of a server until somebody asks for one of them; a file each,
// the linker scattered them among the strings of the program.
const archive = ".packed.zip"

// FS returns the frontend files (index.html at the root when a build is embedded), the packed forms among them.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic("web: " + err.Error())
	}
	return withPacked(sub)
}

// withPacked joins the files with those of their archive; without one (no build is embedded) they are all there is.
func withPacked(files fs.FS) fs.FS {
	file, err := files.Open(archive)
	if err != nil {
		return files
	}
	info, err := file.Stat()
	if err != nil {
		panic("web: " + err.Error())
	}
	packed, err := zip.NewReader(file.(readerAt), info.Size()) // embedded files can be read anywhere
	if err != nil {
		panic("web: " + archive + ": " + err.Error())
	}
	return joined{files, packed}
}

type readerAt interface {
	ReadAt(p []byte, off int64) (int, error)
}

// joined is the build with the directories of the archive at its root.
type joined struct {
	files  fs.FS
	packed *zip.Reader
}

func (j joined) of(name string) fs.FS {
	if strings.HasPrefix(name, ".gz") || strings.HasPrefix(name, ".br") {
		return j.packed
	}
	return j.files
}

func (j joined) Open(name string) (fs.File, error) { return j.of(name).Open(name) }

func (j joined) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(j.of(name), name)
	if name != "." || err != nil {
		return entries, err
	}
	packed, err := fs.ReadDir(j.packed, ".")
	entries = append(entries, packed...)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	return entries, err
}
