package blob_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/blob"
)

func open(t *testing.T) (*blob.Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := blob.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

// Remove deletes the file of a key; a second Remove of it, or of a key never stored, is no error.
// A name that is no SHA-256 is refused, so Remove cannot reach a file outside the store's layout.
func TestRemove_deletesTheFileOnceAndRefusesOtherNames(t *testing.T) {
	s, dir := open(t)
	gone, err := s.Put([]byte("ein altes Bild"))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := s.Put([]byte("ein anderes Bild"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(gone); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("Get after Remove: %v", err)
	}
	if _, err := s.Get(kept); err != nil {
		t.Fatalf("the other file: %v", err)
	}
	if err := s.Remove(gone); err != nil {
		t.Fatalf("a second Remove: %v", err)
	}
	for _, bad := range []string{"", "../" + kept[3:], kept[:2], "ABCDEF" + kept[6:]} {
		if err := s.Remove(bad); !errors.Is(err, blob.ErrBadKey) {
			t.Errorf("Remove(%q): %v", bad, err)
		}
	}
	// A directory where the file should be (a damaged volume) is an error, not silence.
	if err := os.MkdirAll(filepath.Join(dir, gone[:2], gone, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(gone); err == nil {
		t.Fatal("Remove of a non-empty directory succeeded")
	}
	if _, err := s.Get(gone); err == nil || errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("Get of a directory: %v", err)
	}
}

// A damaged volume: a file where a subdirectory belongs stops Put with an error; a directory that
// has gone makes Writable (the /readyz check) fail; a path that is a file cannot be opened.
func TestStore_reportsADamagedVolume(t *testing.T) {
	s, dir := open(t)
	data := []byte("ein Bildschirmfoto")
	key, err := s.Put(data)
	if err != nil {
		t.Fatal(err)
	}
	other := []byte("noch ein Bildschirmfoto")
	otherKey := keyOf(other)
	if otherKey[:2] == key[:2] {
		t.Fatal("the test needs two keys with different prefixes")
	}
	if err := os.WriteFile(filepath.Join(dir, otherKey[:2]), []byte("kein Ordner"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(other); err == nil {
		t.Fatal("Put into a subdirectory that is a file succeeded")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := s.Writable(); err == nil {
		t.Fatal("Writable on a removed directory")
	}
	file := filepath.Join(t.TempDir(), "eine-datei")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := blob.Open(file); err == nil {
		t.Fatal("Open of a file")
	}
}

// A subdirectory replaced by a link to outside the store (a planted symlink) never receives a file:
// os.Root refuses every name that leaves the directory, and nothing is written outside.
func TestPut_neverWritesThroughALinkOutOfTheStore(t *testing.T) {
	s, dir := open(t)
	data := []byte("ein Bildschirmfoto durch einen Link")
	key := keyOf(data)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, key[:2])); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(data); err == nil {
		t.Fatal("Put wrote through a link out of the store")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("files outside the store: %v", entries)
	}
}

// A directory where a file belongs (a damaged volume) is not taken for the stored file: Put fails
// instead of naming a key that Get cannot read, and leaves no temporary file behind.
func TestPut_failsWhenADirectoryTakesTheFilesName(t *testing.T) {
	s, dir := open(t)
	data := []byte("ein Bildschirmfoto")
	key := keyOf(data)
	if err := os.MkdirAll(filepath.Join(dir, key[:2], key, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(data); err == nil {
		t.Fatal("Put succeeded over a directory")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, key[:2]))
	if len(entries) != 1 || entries[0].Name() != key {
		t.Fatalf("left behind: %v", entries)
	}
}
