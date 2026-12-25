package blob_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// What an upload left under its temporary name goes after a day; one that is on its way, and every named file, stays (REQ-TECH-DB-006).
func TestRemoveBroken(t *testing.T) {
	s, dir := open(t)
	key, err := s.Put([]byte("ein Bericht"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 11, 3, 30, 0, 0, time.UTC)
	for name, age := range map[string]time.Duration{".tmp-alt": 25 * time.Hour, key[:2] + "/.tmp-alt": 25 * time.Hour, ".tmp-neu": 23 * time.Hour, key[:2] + "/" + key: 900 * time.Hour} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if name != key[:2]+"/"+key {
			if err := os.WriteFile(path, []byte("halb"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.RemoveBroken(now); err != nil || n != 2 {
		t.Errorf("%d went, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".tmp-neu")); err != nil {
		t.Errorf("the upload that is on its way: %v", err)
	}
	if _, err := s.Get(key); err != nil {
		t.Errorf("the named file: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveBroken(now); err == nil {
		t.Error("nothing said without the directory")
	}
}
