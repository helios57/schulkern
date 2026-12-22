// Package passkeytest is a software authenticator for tests (slice 5C.1): it answers the options of a passkey
// ceremony as a browser with a device does, with real ES256 signatures and the attestation "none". The journeys use
// the browser's own virtual authenticator; this one lets a Go test send what no browser would (another origin, no
// user verification, a copied key).
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"
)

// Device is an authenticator with at most one passkey.
type Device struct {
	t testing.TB
	// Origin is the page the ceremony runs on, RPID the domain the passkey is for.
	Origin string
	RPID   string
	// Verified is whether the device checks the person (fingerprint, face, PIN); Counter its signature counter,
	// which every answer moves on by one while Counting.
	Verified bool
	Counter  uint32
	Counting bool

	ID     []byte
	Handle []byte
	key    *ecdsa.PrivateKey
}

// New returns a device that verifies its person, on a page at origin of the domain rpID.
func New(t testing.TB, origin, rpID string) *Device {
	return &Device{t: t, Origin: origin, RPID: rpID, Verified: true, Counting: true}
}

var b64 = base64.RawURLEncoding

func (d *Device) must(err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(err)
	}
}

// clientData is what the browser signs over: the kind of ceremony, its challenge and the page's origin.
func (d *Device) clientData(kind, challenge string) []byte {
	raw, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": d.Origin, "crossOrigin": false})
	d.must(err)
	return raw
}

// authData is the authenticator data without a credential.
func (d *Device) authData(flags byte) []byte {
	flags |= 0x01 // the person is there
	if d.Verified {
		flags |= 0x04
	}
	if d.Counting {
		d.Counter++
	}
	rp := sha256.Sum256([]byte(d.RPID))
	return binary.BigEndian.AppendUint32(append(rp[:], flags), d.Counter)
}

// Create answers the options of a registration (POST /auth/passkey/begin) with a new passkey.
func (d *Device) Create(options []byte) []byte {
	d.t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			User      struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"publicKey"`
	}
	d.must(json.Unmarshal(options, &o))
	var err error
	d.Handle, err = b64.DecodeString(o.PublicKey.User.ID)
	d.must(err)
	d.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	d.must(err)
	d.ID = make([]byte, 32)
	_, err = rand.Read(d.ID)
	d.must(err)

	// The public key as COSE_Key in CBOR: EC2, ES256, P-256, x, y.
	point, err := d.key.PublicKey.Bytes()
	d.must(err)
	cose := append([]byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, point[1:33]...)
	cose = append(append(cose, 0x22, 0x58, 0x20), point[33:65]...)
	data := append(d.authData(0x40), make([]byte, 16)...) // a credential follows; no AAGUID
	data = binary.BigEndian.AppendUint16(data, uint16(len(d.ID)))
	data = append(append(data, d.ID...), cose...)
	// The attestation object in CBOR: {"fmt": "none", "attStmt": {}, "authData": data}.
	object := append([]byte{0xa3, 0x63}, "fmt"...)
	object = append(append(object, 0x64), "none"...)
	object = append(append(object, 0x67), "attStmt"...)
	object = append(append(object, 0xa0, 0x68), "authData"...)
	object = append(object, 0x58, byte(len(data)))
	object = append(object, data...)
	return d.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(d.clientData("webauthn.create", o.PublicKey.Challenge)),
		"attestationObject": b64.EncodeToString(object),
		"transports":        []string{"internal"},
	})
}

// Get answers the options of a sign-in or a check with the device's passkey.
func (d *Device) Get(options []byte) []byte {
	d.t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	d.must(json.Unmarshal(options, &o))
	client := d.clientData("webauthn.get", o.PublicKey.Challenge)
	data := d.authData(0)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, d.key, digest[:])
	d.must(err)
	return d.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(client),
		"authenticatorData": b64.EncodeToString(data),
		"signature":         b64.EncodeToString(signature),
		"userHandle":        b64.EncodeToString(d.Handle),
	})
}

// credential is PublicKeyCredential.toJSON() of an answer.
func (d *Device) credential(response map[string]any) []byte {
	raw, err := json.Marshal(map[string]any{
		"id": b64.EncodeToString(d.ID), "rawId": b64.EncodeToString(d.ID), "type": "public-key",
		"authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{}, "response": response,
	})
	d.must(err)
	return raw
}
