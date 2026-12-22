package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// The encryption of a push (RFC 8291, aes128gcm of RFC 8188) and its signature (RFC 8292) with the standard library alone. The push service
// carries the message and cannot read it.

const (
	saltSize = 16
	// recordSize is the size of a record as the header names it. A push is one record.
	recordSize = 4096
	// maxText is what fits into one record beside its end mark and the tag, and what every push service takes.
	maxText = 3000
)

// encrypt seals text for one device.
func encrypt(text, device, auth []byte) ([]byte, error) {
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails (crypto/rand)
	return encryptWith(text, device, auth, own, salt)
}

// encryptWith is encrypt with the sender's key pair and salt of this one message.
func encryptWith(text, device, auth []byte, own *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(text) > maxText {
		return nil, errors.New("push: the text is too long")
	}
	theirs, err := ecdh.P256().NewPublicKey(device)
	if err != nil {
		return nil, fmt.Errorf("push: the key of the device: %w", err)
	}
	shared, err := own.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	public := own.PublicKey().Bytes()
	secret, err1 := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(device)+string(public), 32)
	contentKey, err2 := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, err3 := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(contentKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(public)))
	out = append(out, public...)
	// 0x02 ends the last record.
	return aead.Seal(out, nonce, append(append([]byte{}, text...), 2), nil), nil
}

// tokenLife is how long a signature is good for; a push service takes at most a day.
const tokenLife = 12 * time.Hour

// authorization signs a push to a push service in the name of the school (the header Authorization).
func authorization(endpoint *url.URL, contact string, private *ecdsa.PrivateKey, public []byte, now time.Time) (string, error) {
	claims, err := json.Marshal(struct {
		Audience string `json:"aud"`
		Expires  int64  `json:"exp"`
		Subject  string `json:"sub"`
	}{endpoint.Scheme + "://" + endpoint.Host, now.Add(tokenLife).Unix(), contact})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, private, sum[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return "vapid t=" + text + "." + base64.RawURLEncoding.EncodeToString(signature) + ", k=" + base64.RawURLEncoding.EncodeToString(public), nil
}

// newPair makes the key pair of the installation.
func newPair() (private, public []byte, err error) {
	pair, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	private, err1 := pair.Bytes()
	public, err2 := pair.PublicKey.Bytes()
	return private, public, errors.Join(err1, err2)
}
