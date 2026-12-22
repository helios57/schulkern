// Package blob is the file store (REQ-TECH-DB-006): content-addressed files under one directory
// (SCHULKERN_BLOB_DIR), opened as an os.Root so no name can leave it. A file is named by the
// SHA-256 of its content and verified against it on every read.
package blob

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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
	// ErrTooLarge means a stream holds more than the caller allows.
	ErrTooLarge = errors.New("blob: the file is too large")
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

// HeadBytes is how much of a stream Receive hands to the caller's check before anything is written.
const HeadBytes = 512

// Received is a stream that lies in the store under a temporary name. Store gives it its name; Discard drops it, and after Store does
// nothing.
type Received struct {
	// Key is the SHA-256 of the content and Size its length.
	Key  string
	Size int64

	s   *Store
	tmp string
}

// Receive takes a stream without holding it in memory (REQ-TECH-SYS-005). check judges the first HeadBytes (the magic bytes) before a
// byte is written; a stream of more than max bytes is ErrTooLarge. A refused or broken stream leaves no file.
func (s *Store) Receive(r io.Reader, max int64, check func(head []byte) error) (*Received, error) {
	head := make([]byte, HeadBytes)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("blob: reading the stream: %w", err)
	}
	head = head[:n]
	if err := check(head); err != nil {
		return nil, err
	}
	if free, err := s.free(); err != nil {
		return nil, fmt.Errorf("blob: measuring the free space: %w", err)
	} else if free <= MinFreeForPut {
		return nil, ErrFull
	}
	x := &Received{s: s, tmp: ".tmp-" + rand.Text()}
	f, err := s.root.OpenFile(x.tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	sum := sha256.New()
	x.Size, err = io.Copy(io.MultiWriter(f, sum), io.LimitReader(io.MultiReader(bytes.NewReader(head), r), max+1))
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		x.Discard()
		return nil, fmt.Errorf("blob: writing the stream: %w", err)
	}
	if x.Size > max {
		x.Discard()
		return nil, ErrTooLarge
	}
	x.Key = hex.EncodeToString(sum.Sum(nil))
	return x, nil
}

// Store names the file. The caller holds LockWrite in the transaction that refers to it.
func (x *Received) Store() error {
	dir, name := path(x.Key)
	if err := x.s.root.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	if err := x.s.root.Rename(x.tmp, name); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	x.tmp = ""
	return nil
}

// Discard drops a stream that was not stored.
func (x *Received) Discard() {
	if x.tmp != "" {
		_ = x.s.root.Remove(x.tmp)
	}
}

// OpenChecked opens a file for streaming after it was checked against its name, without holding it in memory. The caller closes it.
func (s *Store) OpenChecked(key string) (*os.File, error) {
	if !keyPattern.MatchString(key) {
		return nil, ErrBadKey
	}
	_, name := path(key)
	f, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, f); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("blob: %w", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != key {
		_ = f.Close()
		return nil, ErrCorrupt
	}
	return f, nil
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
// to it any more and that no writer can refer to it while it goes: RemoveUnused does both.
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
