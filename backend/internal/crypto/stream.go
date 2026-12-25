package crypto

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// A file is sealed under a key of its own (FileKey), which stands sealed in a column like any other value: `schulkern rotate-keys` seals that key
// anew and never touches the file, and without the row nobody opens the file any more, wherever a copy of it lies.
//
// The file is a row of chunks, each sealed with AES-256-GCM: nothing is held whole in memory, and no byte is given out that was not checked. The
// nonce is the number of the chunk and whether it is the last one, so chunks can neither change places nor go missing at the end; the key seals
// one file only, so no nonce comes twice.

// FileKey seals one file.
type FileKey [32]byte

// NewFileKey returns a fresh random key.
func NewFileKey() FileKey {
	var k FileKey
	if _, err := rand.Read(k[:]); err != nil {
		panic("crypto: crypto/rand: " + err.Error())
	}
	return k
}

const fileChunk = 64 << 10

type fileStream struct {
	src  *bufio.Reader
	aead cipher.AEAD
	aad  []byte
	// size is how much of src a chunk takes.
	size int
	turn func(nonce, in []byte) ([]byte, error)
	buf  []byte
	rest []byte
	n    uint64
	done bool
	err  error
}

func newFileStream(key FileKey, aad Binding, r io.Reader) (*fileStream, error) {
	if aad.text == "" {
		return nil, errors.New("crypto: a file needs its AAD")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("crypto: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: %w", err)
	}
	return &fileStream{src: bufio.NewReaderSize(r, fileChunk+aead.Overhead()+1), aead: aead, aad: []byte(aad.text)}, nil
}

// SealFile returns the sealed form of what r holds.
func SealFile(key FileKey, aad Binding, r io.Reader) (io.Reader, error) {
	s, err := newFileStream(key, aad, r)
	if err != nil {
		return nil, err
	}
	s.size = fileChunk
	s.turn = func(nonce, in []byte) ([]byte, error) { return s.aead.Seal(s.buf[:0], nonce, in, s.aad), nil }
	return s, nil
}

// OpenFile returns what SealFile sealed for the same aad. A changed, a cut or an exchanged file ends with ErrOpen.
func OpenFile(key FileKey, aad Binding, r io.Reader) (io.Reader, error) {
	s, err := newFileStream(key, aad, r)
	if err != nil {
		return nil, err
	}
	s.size = fileChunk + s.aead.Overhead()
	s.turn = func(nonce, in []byte) ([]byte, error) {
		out, err := s.aead.Open(s.buf[:0], nonce, in, s.aad)
		if err != nil {
			return nil, ErrOpen
		}
		return out, nil
	}
	return s, nil
}

func (s *fileStream) Read(p []byte) (int, error) {
	for len(s.rest) == 0 {
		if s.err != nil {
			return 0, s.err
		}
		if s.done {
			return 0, io.EOF
		}
		s.rest, s.err = s.next()
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

// next turns the next chunk; one byte more than a chunk says whether it is the last one.
func (s *fileStream) next() ([]byte, error) {
	in, err := s.src.Peek(s.size + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	s.done = len(in) <= s.size
	in = in[:min(len(in), s.size)]
	var nonce [nonceSize]byte
	binary.BigEndian.PutUint64(nonce[:], s.n)
	if s.n++; s.done {
		nonce[nonceSize-1] = 1
	}
	if s.buf == nil {
		s.buf = make([]byte, 0, fileChunk+s.aead.Overhead())
	}
	out, err := s.turn(nonce[:], in)
	if err != nil {
		return nil, err
	}
	_, err = s.src.Discard(len(in))
	return out, err
}
