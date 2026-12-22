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
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"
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
	ids     []KeyID
}

// KeyID names a field key without showing it: its number and a short check value of it, so a server, a job and a backup can tell whether they mean the same key.
// Eight hex digits of an HMAC under the key say nothing about 256 random bits.
type KeyID struct {
	Version uint16 `json:"version"`
	Check   string `json:"check,omitempty"`
}

func checkOf(raw []byte) string {
	mac := hmac.New(sha256.New, raw)
	mac.Write([]byte("schulkern: which field key is this"))
	return hex.EncodeToString(mac.Sum(nil)[:4])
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
		k.ids = append(k.ids, KeyID{Version: uint16(version), Check: checkOf(raw)})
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

// Binding is the additional authenticated data of a field. Only AAD makes one, so a value is always bound in the same way.
type Binding struct{ text string }

// AAD binds a value to its row and field: id ":" field (AGENTS.md §5). An ID has many spellings, and the database takes them all: the binding always holds the one
// that the database gives back, so a value saved under another spelling opens again.
func AAD(id, field string) Binding {
	if x, err := uuid.Parse(id); err == nil {
		id = x.String()
	}
	return Binding{id + ":" + field}
}

// Version is the version of the key that seals.
func (k *Keys) Version() uint16 { return k.current }

// IDs names the keys in their order: the first one seals.
func (k *Keys) IDs() []KeyID {
	if k == nil {
		return nil
	}
	return slices.Clone(k.ids)
}

// Has reports whether a key of this number is configured.
func (k *Keys) Has(version uint16) bool { return k.aeads[version] != nil }

// IsCurrent reports whether the key that seals now sealed this value; false for one of an older key (`schulkern rotate-keys`).
func (k *Keys) IsCurrent(sealed []byte) bool {
	return len(sealed) >= versionSize && binary.BigEndian.Uint16(sealed) == k.current
}

// Seal encrypts plaintext for the field aad names: version (2 bytes) || nonce || sealed text.
func (k *Keys) Seal(plaintext []byte, aad Binding) ([]byte, error) {
	aead := k.aeads[k.current]
	if aead == nil {
		return nil, errors.New("crypto: no field key is configured (SCHULKERN_FIELD_KEYS)")
	}
	if aad.text == "" {
		return nil, errors.New("crypto: a field needs its AAD")
	}
	out := make([]byte, versionSize+nonceSize, versionSize+nonceSize+len(plaintext)+aead.Overhead())
	binary.BigEndian.PutUint16(out, k.current)
	if _, err := rand.Read(out[versionSize:]); err != nil {
		panic("crypto: crypto/rand: " + err.Error())
	}
	return aead.Seal(out, out[versionSize:], plaintext, []byte(aad.text)), nil
}

// ErrGivenUp is the answer to a value that the operator gave up (GiveUp): it never opens again, and whoever keeps it enters it anew.
var ErrGivenUp = errors.New("crypto: the value was given up")

// GiveUp marks a value that no key opens any more as given up: the number 0, which no key has, in front of the bytes as they were. Nothing that asks which keys the
// stored values need counts it, and with the bytes behind the mark it can still be brought back.
func GiveUp(sealed []byte) []byte { return append(make([]byte, versionSize), sealed...) }

// GivenUp reports whether the value was given up.
func GivenUp(sealed []byte) bool {
	return len(sealed) >= versionSize && binary.BigEndian.Uint16(sealed) == 0
}

// Open decrypts what Seal returned for the same aad. Any failure is ErrOpen, a key that is not configured ErrKeyUnavailable, a value given up ErrGivenUp.
func (k *Keys) Open(sealed []byte, aad Binding) ([]byte, error) {
	if GivenUp(sealed) {
		return nil, ErrGivenUp
	}
	if len(sealed) < versionSize+nonceSize {
		return nil, ErrOpen
	}
	aead := k.aeads[binary.BigEndian.Uint16(sealed)]
	if aead == nil {
		return nil, ErrKeyUnavailable
	}
	plain, err := aead.Open(nil, sealed[versionSize:versionSize+nonceSize], sealed[versionSize+nonceSize:], []byte(aad.text))
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}
