package apidocs

import (
	"bytes"
	"compress/gzip"
	"io"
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
