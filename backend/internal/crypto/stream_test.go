package crypto

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

func sealFile(t *testing.T, key FileKey, aad Binding, plain []byte) []byte {
	t.Helper()
	r, err := SealFile(key, aad, bytes.NewReader(plain))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func openFile(key FileKey, aad Binding, sealed []byte) ([]byte, error) {
	r, err := OpenFile(key, aad, iotest.HalfReader(bytes.NewReader(sealed)))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

// REQ-CUST-GOV-073: a file opens to what it was, whatever its length, and only whole, in its place and under its key.
func TestFile_opensWholeOrNotAtAll(t *testing.T) {
	key, aad := NewFileKey(), AAD("0198a3f0-0000-7000-8000-000000000001", "file")
	for _, n := range []int{0, 1, fileChunk - 1, fileChunk, fileChunk + 1, 3*fileChunk + 7} {
		plain := bytes.Repeat([]byte("Bericht "), n/8+1)[:n]
		sealed := sealFile(t, key, aad, plain)
		if n >= 8 && bytes.Contains(sealed, []byte("Bericht")) {
			t.Fatalf("%d bytes: the content is readable in the sealed file", n)
		}
		got, err := openFile(key, aad, sealed)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d bytes: opens to %d bytes, %v", n, len(got), err)
		}
	}
	plain := bytes.Repeat([]byte{7}, 2*fileChunk+100)
	sealed := sealFile(t, key, aad, plain)
	chunk := fileChunk + 16
	changed := bytes.Clone(sealed)
	changed[chunk+5] ^= 1
	swapped := bytes.Join([][]byte{sealed[chunk : 2*chunk], sealed[:chunk], sealed[2*chunk:]}, nil)
	for name, x := range map[string]struct {
		key    FileKey
		aad    Binding
		sealed []byte
	}{
		"another key":             {NewFileKey(), aad, sealed},
		"another child":           {key, AAD("0198a3f0-0000-7000-8000-000000000002", "file"), sealed},
		"a changed byte":          {key, aad, changed},
		"chunks in another order": {key, aad, swapped},
		"cut after a chunk":       {key, aad, sealed[:2*chunk]},
		"nothing":                 {key, aad, nil},
		"something behind it":     {key, aad, append(bytes.Clone(sealed), 1)},
	} {
		if _, err := openFile(x.key, x.aad, x.sealed); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: %v, want ErrOpen", name, err)
		}
	}
	if _, err := SealFile(key, Binding{}, bytes.NewReader(plain)); err == nil {
		t.Error("a file without its AAD was sealed")
	}
	if _, err := OpenFile(key, Binding{}, bytes.NewReader(plain)); err == nil {
		t.Error("a file without its AAD was opened")
	}
	broken := errors.New("the network is gone")
	r, _ := SealFile(key, aad, io.MultiReader(bytes.NewReader(plain), iotest.ErrReader(broken)))
	if _, err := io.ReadAll(r); !errors.Is(err, broken) {
		t.Errorf("a broken stream: %v", err)
	}
}
