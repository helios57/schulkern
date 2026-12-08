// Package blob is the file store (REQ-TECH-DB-006): content-addressed files under one directory
// (SCHULKERN_BLOB_DIR), opened as an os.Root so no name can leave it. A file is named by the
// SHA-256 of its content and verified against it on every read.
package blob

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
)

var (
	// ErrNotFound means no file has that name.
	ErrNotFound = errors.New("blob: not found")
	// ErrCorrupt means the file's content no longer matches its name.
	ErrCorrupt = errors.New("blob: the content does not match its SHA-256")
	// ErrBadKey means the text is not a SHA-256 in lower-case hex.
	ErrBadKey = errors.New("blob: not a SHA-256 name")
	// ErrFull means the volume has MinFreeForPut or less free: no new file is written, so uploads
	// never take the installation below the /readyz threshold (10 %).
	ErrFull = errors.New("blob: the volume is too full for a new file")
)

// MinFreeForPut is the share of the volume that must stay free for a Put to write a new file.
const MinFreeForPut = 0.20

var keyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Store is the blob directory.
type Store struct {
	root *os.Root
	// free measures the free share of the volume; FreeFraction unless a test sets another.
	free func() (float64, error)
}

// Open opens (and creates, if missing) the directory.
func Open(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("blob: no directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("blob: creating the directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("blob: opening the directory: %w", err)
	}
	s := &Store{root: root}
	s.free = s.FreeFraction
	return s, nil
}

// Close releases the directory.
func (s *Store) Close() error { return s.root.Close() }

// path spreads the files over 256 subdirectories by the first two hex digits.
func path(key string) (dir, name string) { return key[:2], key[:2] + "/" + key }

// Put stores data and returns its name, the SHA-256 in hex. Storing the same content twice is one file.
// The file is written under a temporary name and renamed, so a reader never sees half of it.
func (s *Store) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	dir, name := path(key)
	if fi, err := s.root.Stat(name); err == nil && fi.Mode().IsRegular() {
		return key, nil
	}
	if free, err := s.free(); err != nil {
		return "", fmt.Errorf("blob: measuring the free space: %w", err)
	} else if free <= MinFreeForPut {
		return "", ErrFull
	}
	if err := s.root.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("blob: %w", err)
	}
	tmp := dir + "/.tmp-" + rand.Text()
	if err := s.root.WriteFile(tmp, data, 0o600); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("blob: %w", err)
	}
	if err := s.root.Rename(tmp, name); err != nil {
		_ = s.root.Remove(tmp)
		return "", fmt.Errorf("blob: %w", err)
	}
	return key, nil
}

// Get reads a file and checks it against its name.
func (s *Store) Get(key string) ([]byte, error) {
	if !keyPattern.MatchString(key) {
		return nil, ErrBadKey
	}
	_, name := path(key)
	data, err := s.root.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != key {
		return nil, ErrCorrupt
	}
	return data, nil
}

// Remove deletes a file; a file that is not there is no error. The caller makes sure no row refers
// to it any more and that no writer can refer to it while it goes (feedback.RemoveImages).
func (s *Store) Remove(key string) error {
	if !keyPattern.MatchString(key) {
		return ErrBadKey
	}
	_, name := path(key)
	if err := s.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}

// Writable reports whether a file can be created in the directory (the /readyz check).
func (s *Store) Writable() error {
	tmp := ".ready-" + rand.Text()
	if err := s.root.WriteFile(tmp, nil, 0o600); err != nil {
		return fmt.Errorf("blob: the directory is not writable: %w", err)
	}
	return s.root.Remove(tmp)
}
