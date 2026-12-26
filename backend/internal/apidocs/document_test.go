package apidocs

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"
)

// A document reads the same whether the build left it as text or packed it, and the packed form wins where both are.
func TestDocument_textAndPacked(t *testing.T) {
	const text = `{"openapi": "3.1.0"}`
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write([]byte(text))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	plain, zipped := &fstest.MapFile{Data: []byte(text)}, &fstest.MapFile{Data: packed.Bytes()}
	for name, tc := range map[string]struct {
		files    fstest.MapFS
		embedded []byte
	}{
		"text":   {fstest.MapFS{"a.json": plain}, []byte(text)},
		"packed": {fstest.MapFS{"a.json.gz": zipped}, packed.Bytes()},
		"both":   {fstest.MapFS{"a.json": plain, "a.json.gz": zipped}, packed.Bytes()},
	} {
		d := Document{tc.files, "a.json"}
		if got := string(d.Bytes()); got != text {
			t.Errorf("%s: read %q", name, got)
		}
		r, _ := d.Embedded()
		if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, tc.embedded) {
			t.Errorf("%s: the embedded form has %d bytes, want %d: %v", name, len(got), len(tc.embedded), err)
		}
	}
}

// Only a release build packs the documents, in its own copy of the sources. A packed form that was left in the working copy wins over
// the text, so an old one would be served: where both lie, they say the same.
func TestDocument_noStalePackedForm(t *testing.T) {
	for _, d := range []Document{OpenAPI, Methods, LLMS, GuideStart, GuideWarnings, GuideImport, GuideGlossary, Personas} {
		if !sameForms(t, d) {
			t.Errorf("%s.gz lies in the working copy and is not the packed form of %s: delete it", d.name, d.name)
		}
	}
	var old bytes.Buffer
	zw := gzip.NewWriter(&old)
	_, _ = zw.Write([]byte(`{"methods": ["Old"]}`))
	_ = zw.Close()
	stale := fstest.MapFS{"a.json": {Data: []byte(`{"methods": ["New"]}`)}, "a.json.gz": {Data: old.Bytes()}}
	if sameForms(t, Document{stale, "a.json"}) {
		t.Error("an old packed form beside the text was not noticed")
	}
}

// sameForms compares the two forms of a document; one alone is fine.
func sameForms(t *testing.T, d Document) bool {
	t.Helper()
	text, err := fs.ReadFile(d.files, d.name)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(text, d.Bytes())
}
