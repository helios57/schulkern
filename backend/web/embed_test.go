package web

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"testing"
	"testing/fstest"
)

// The packed forms are one archive in the binary and files of the build for whoever reads it.
func TestWithPacked(t *testing.T) {
	t.Parallel()
	var archived bytes.Buffer
	zw := zip.NewWriter(&archived)
	for _, name := range []string{".gz/main.js.gz", ".br/main.js.br", ".br/media/a.css.br"} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(name + " packed")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	plain := fstest.MapFS{"index.html": {Data: []byte("page")}, "logo.png": {Data: []byte("png")}}
	if got := withPacked(plain); got == nil {
		t.Fatal("no files without an archive")
	} else if _, err := fs.Stat(got, "index.html"); err != nil {
		t.Errorf("without an archive: %v", err)
	}
	plain[archive] = &fstest.MapFile{Data: archived.Bytes()}
	build := withPacked(plain)
	for name, want := range map[string]string{"index.html": "page", ".gz/main.js.gz": ".gz/main.js.gz packed", ".br/media/a.css.br": ".br/media/a.css.br packed"} {
		if got, err := fs.ReadFile(build, name); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	var walked []string
	if err := fs.WalkDir(build, ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			walked = append(walked, name)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The packed forms come first: the server learns from them that a file needs no packing (httpapi, prepare).
	want := []string{".br/main.js.br", ".br/media/a.css.br", ".gz/main.js.gz", archive, "index.html", "logo.png"}
	if len(walked) != len(want) {
		t.Fatalf("walked %v, want %v", walked, want)
	}
	for i := range want {
		if walked[i] != want[i] {
			t.Errorf("walked %v, want %v", walked, want)
			break
		}
	}
}
