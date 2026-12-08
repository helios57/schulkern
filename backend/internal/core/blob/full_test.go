package blob

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Uploads stop at 20 % free, well before /readyz (10 %) reports the installation as not ready; a
// file that is already there is still found.
func TestPut_refusesANewFileWhenTheVolumeHas20PercentOrLessFree(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	free := 0.25
	s.free = func() (float64, error) { return free, nil }
	kept, err := s.Put([]byte("before"))
	if err != nil {
		t.Fatalf("at 25 %% free: %v", err)
	}
	free = 0.20
	if _, err := s.Put([]byte("a flood of images")); !errors.Is(err, ErrFull) {
		t.Fatalf("at 20 %% free: %v, want ErrFull", err)
	}
	if again, err := s.Put([]byte("before")); err != nil || again != kept {
		t.Fatalf("an existing file at 20 %% free: %q, %v", again, err)
	}
	if _, err := s.Get(kept); err != nil {
		t.Fatal(err)
	}
}

// A volume whose free space cannot be measured takes no new file: the error says why, and it is not
// ErrFull (the volume may have room; an operator must look).
func TestPut_refusesANewFileWhenTheFreeSpaceCannotBeMeasured(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.free = func() (float64, error) { return 0, errors.New("statfs: input/output error") }
	if _, err := s.Put([]byte("ein Bildschirmfoto")); err == nil || errors.Is(err, ErrFull) || !strings.Contains(err.Error(), "measuring the free space") {
		t.Fatalf("Put: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("files written: %v", entries)
	}
}
