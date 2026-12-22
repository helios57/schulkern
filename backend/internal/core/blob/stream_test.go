package blob

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// Receive and OpenChecked stream a file (slice 8A.1, REQ-TECH-SYS-005): a refused or broken one leaves nothing behind.
func TestReceive_storesAStreamOrNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	free := 0.5
	var freeErr error
	s.free = func() (float64, error) { return free, freeErr }
	files := func() (n int) {
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, _ error) error {
			if !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	any := func([]byte) error { return nil }
	refused := errors.New("not a PDF")
	broken := errors.New("the client went away")
	body := strings.Repeat("0123456789", 200)
	for _, c := range []struct {
		what  string
		r     io.Reader
		max   int64
		check func([]byte) error
		want  error
	}{
		{"the head is refused", strings.NewReader(body), 1 << 20, func(head []byte) error {
			if len(head) != HeadBytes {
				t.Errorf("%d bytes of the head", len(head))
			}
			return refused
		}, refused},
		{"too large", strings.NewReader(body), int64(len(body)) - 1, any, ErrTooLarge},
		{"breaks in the head", iotest.ErrReader(broken), 1 << 20, any, broken},
		{"breaks after the head", io.MultiReader(strings.NewReader(body), iotest.ErrReader(broken)), 1 << 20, any, broken},
	} {
		if _, err := s.Receive(c.r, c.max, c.check); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	free = MinFreeForPut
	if _, err := s.Receive(strings.NewReader(body), 1<<20, any); !errors.Is(err, ErrFull) {
		t.Errorf("on a full volume: %v", err)
	}
	freeErr = errors.New("statfs")
	if _, err := s.Receive(strings.NewReader(body), 1<<20, any); err == nil {
		t.Error("the free space cannot be measured, and the file is stored")
	}
	if n := files(); n != 0 {
		t.Fatalf("%d files are left behind", n)
	}

	free, freeErr = 0.5, nil
	put := func(r io.Reader, max int64) *Received {
		t.Helper()
		x, err := s.Receive(r, max, any)
		if err != nil {
			t.Fatal(err)
		}
		if err := x.Store(); err != nil {
			t.Fatal(err)
		}
		x.Discard() // nothing any more
		return x
	}
	dropped, err := s.Receive(strings.NewReader("dropped"), 10, any)
	if err != nil {
		t.Fatal(err)
	}
	dropped.Discard()
	if n := files(); n != 0 {
		t.Fatalf("a dropped stream leaves %d files", n)
	}
	if err := dropped.Store(); err == nil {
		t.Error("a dropped stream is stored")
	}
	// Something else stands where the directory of the file belongs.
	blocked, err := s.Receive(strings.NewReader("blocked"), 10, any)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, blocked.Key[:2]), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := blocked.Store(); err == nil {
		t.Error("a file without its directory is stored")
	}
	blocked.Discard()
	if err := os.Remove(filepath.Join(dir, blocked.Key[:2])); err != nil {
		t.Fatal(err)
	}
	x := put(iotest.OneByteReader(strings.NewReader(body)), int64(len(body)))
	key := x.Key
	if x.Size != int64(len(body)) {
		t.Fatalf("%d bytes", x.Size)
	}
	if same, err := s.Put([]byte(body)); err != nil || same != key {
		t.Errorf("the same content has another name: %q %v", same, err)
	}
	if again := put(strings.NewReader(body), 1<<20).Key; again != key || files() != 1 {
		t.Errorf("stored twice: %q, %d files", again, files())
	}
	f, err := s.OpenChecked(key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || !bytes.Equal(got, []byte(body)) {
		t.Errorf("read back %d bytes, %v", len(got), err)
	}
	if _, err := s.OpenChecked("../x"); !errors.Is(err, ErrBadKey) {
		t.Errorf("a bad name: %v", err)
	}
	if _, err := s.OpenChecked(strings.Repeat("0", 64)); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown name: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, key[:2], key), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenChecked(key); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a changed file: %v", err)
	}
}
