package blob_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/blob"
)

func TestStore_contentAddressedAndVerifiedOnRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := blob.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	data := []byte("ein Bildschirmfoto")
	key, err := s.Put(data)
	sum := sha256.Sum256(data)
	if err != nil || key != hex.EncodeToString(sum[:]) {
		t.Fatalf("Put = %q, %v", key, err)
	}
	if again, err := s.Put(data); err != nil || again != key {
		t.Fatalf("the same content again: %q, %v", again, err)
	}
	if got, err := s.Get(key); err != nil || string(got) != string(data) {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := s.Writable(); err != nil {
		t.Fatal(err)
	}
	if free, err := s.FreeFraction(); err != nil || free <= 0 || free > 1 {
		t.Fatalf("free = %v, %v", free, err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, key[:2]))
	if len(entries) != 1 {
		t.Fatalf("files beside the blob: %v", entries)
	}

	// A file whose content no longer matches its name is refused.
	if err := os.WriteFile(filepath.Join(dir, key[:2], key), []byte("verändert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(key); !errors.Is(err, blob.ErrCorrupt) {
		t.Fatalf("a changed file: %v", err)
	}
	if _, err := s.Get(hex.EncodeToString(make([]byte, 32))); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("a missing file: %v", err)
	}
	for _, bad := range []string{"", "../etc/passwd", key[:63], key + "0", "ABCDEF" + key[6:]} {
		if _, err := s.Get(bad); !errors.Is(err, blob.ErrBadKey) {
			t.Errorf("Get(%q): %v", bad, err)
		}
	}
	if _, err := blob.Open(""); err == nil {
		t.Fatal("Open without a directory")
	}
}

func keyOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
