// Package crypto is the field encryption of the installation (AUTH-AND-SECURITY §5,
// REQ-TECH-SEC-005): AES-256-GCM with additional authenticated data that binds a
// ciphertext to its row and field, and a key version in front of every ciphertext.
//
// Ported from lernja-proto/sdk/go/crypto/aesgcm.go. Kept: AES-256-GCM from the
// standard library, a fresh random 96-bit nonce per seal, nonce || sealed text.
// Changed: AAD is required (a ciphertext copied into another row or field does not
// open), several keys with a version each (SCHULKERN_FIELD_KEYS "v2:<hex>,v1:<hex>":
// the first seals, all open), the version travels as a two-byte prefix, and the
// ciphertext is raw bytes for a bytea column instead of base64 text.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	keySize   = 32 // AES-256
	nonceSize = 12
	// versionSize is the prefix that names the key a ciphertext was sealed with.
	versionSize = 2
)

// ErrOpen means a ciphertext does not open: an unknown key version, a damaged text or an AAD
// that is not the one it was sealed with. The caller fails closed.
var ErrOpen = errors.New("crypto: the ciphertext does not open")

// ErrKeyUnavailable is the ErrOpen of a ciphertext whose key version is not in SCHULKERN_FIELD_KEYS (CiphertextKeyUnavailable,
// OPERATIONS-AND-DEPLOYMENT §5): the data is whole and opens again once the operator puts the key back.
var ErrKeyUnavailable = fmt.Errorf("%w: its key version is not configured", ErrOpen)

// Keys are the field keys of an installation. The zero value has no key and seals nothing.
// Safe for use by several goroutines.
type Keys struct {
	current uint16
	aeads   map[uint16]cipher.AEAD
}

// ParseKeys reads SCHULKERN_FIELD_KEYS: a comma-separated list of "v<version>:<64 hex digits>",
// the key that seals first. Versions are 1 to 65535 and unique. The error never repeats a key.
func ParseKeys(spec string) (*Keys, error) {
	k := &Keys{aeads: map[uint16]cipher.AEAD{}}
	for i, part := range strings.Split(spec, ",") {
		label, hexKey, ok := strings.Cut(strings.TrimSpace(part), ":")
		version, err := strconv.ParseUint(strings.TrimPrefix(label, "v"), 10, 16)
		if !ok || !strings.HasPrefix(label, "v") || err != nil || version == 0 {
			return nil, fmt.Errorf("crypto: key %d must look like v1:<64 hex digits>", i+1)
		}
		raw, err := hex.DecodeString(hexKey)
		if err != nil || len(raw) != keySize {
			return nil, fmt.Errorf("crypto: key v%d must be 64 hex digits (32 bytes)", version)
		}
		if _, dup := k.aeads[uint16(version)]; dup {
			return nil, fmt.Errorf("crypto: key v%d is listed twice", version)
		}
		block, _ := aes.NewCipher(raw) // a 32-byte key is always valid
		aead, _ := cipher.NewGCM(block)
		k.aeads[uint16(version)] = aead
		if i == 0 {
			k.current = uint16(version)
		}
	}
	return k, nil
}

// NewKeySpec returns a fresh random key as SCHULKERN_FIELD_KEYS ("v1:<hex>"). The test build
// generates its keys with it; an installation generates its once into the secret store.
func NewKeySpec() string {
	var raw [keySize]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("crypto: crypto/rand: " + err.Error())
	}
	return "v1:" + hex.EncodeToString(raw[:])
}

// AAD is the additional authenticated data of a field: id ":" field (AGENTS.md §5).
func AAD(id, field string) []byte { return []byte(id + ":" + field) }

// Version is the version of the key that seals.
func (k *Keys) Version() uint16 { return k.current }

// IsCurrent reports whether the key that seals now sealed this value; false for one of an older key (`schulkern rotate-keys`).
func (k *Keys) IsCurrent(sealed []byte) bool {
	return len(sealed) >= versionSize && binary.BigEndian.Uint16(sealed) == k.current
}

// Seal encrypts plaintext for the field aad names: version (2 bytes) || nonce || sealed text.
func (k *Keys) Seal(plaintext, aad []byte) ([]byte, error) {
	aead := k.aeads[k.current]
	if aead == nil {
		return nil, errors.New("crypto: no field key is configured (SCHULKERN_FIELD_KEYS)")
	}
	if len(aad) == 0 {
		return nil, errors.New("crypto: a field needs its AAD")
	}
	out := make([]byte, versionSize+nonceSize, versionSize+nonceSize+len(plaintext)+aead.Overhead())
	binary.BigEndian.PutUint16(out, k.current)
	if _, err := rand.Read(out[versionSize:]); err != nil {
		panic("crypto: crypto/rand: " + err.Error())
	}
	return aead.Seal(out, out[versionSize:], plaintext, aad), nil
}

// Open decrypts what Seal returned for the same aad. Any failure is ErrOpen, a key that is not configured ErrKeyUnavailable.
func (k *Keys) Open(sealed, aad []byte) ([]byte, error) {
	if len(sealed) < versionSize+nonceSize {
		return nil, ErrOpen
	}
	aead := k.aeads[binary.BigEndian.Uint16(sealed)]
	if aead == nil {
		return nil, ErrKeyUnavailable
	}
	plain, err := aead.Open(nil, sealed[versionSize:versionSize+nonceSize], sealed[versionSize+nonceSize:], aad)
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}
