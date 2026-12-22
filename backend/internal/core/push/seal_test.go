package push

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"
)

func raw(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The worked example of RFC 8291, section 5 and appendix A.
func TestEncrypt_theExampleOfTheStandard(t *testing.T) {
	own, err := ecdh.P256().NewPrivateKey(raw(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encryptWith([]byte("When I grow up, I want to be a watermelon"),
		raw(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"), raw(t, "BTBZMqHH6r4Tts7J_aSIgg"), own, raw(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if err != nil || base64.RawURLEncoding.EncodeToString(got) != want {
		t.Errorf("%s %v", base64.RawURLEncoding.EncodeToString(got), err)
	}
	if _, err := encrypt(make([]byte, maxText+1), nil, nil); err == nil {
		t.Error("a text that is too long")
	}
	if _, err := encrypt(nil, []byte("x"), nil); err == nil {
		t.Error("a key that is none")
	}
}

// RFC 8292: the push service can check the signature with the public key beside it, for itself alone and for half a day.
func TestAuthorization(t *testing.T) {
	private, public, err := newPair()
	if err != nil {
		t.Fatal(err)
	}
	pair, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), private)
	if err != nil {
		t.Fatal(err)
	}
	at, _ := url.Parse("https://web.push.apple.com/device/abc")
	now := time.Unix(1_800_000_000, 0)
	header, err := authorization(at, "https://schule.example.ch", pair, public, now)
	if err != nil {
		t.Fatal(err)
	}
	signed, k, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	parts := strings.Split(signed, ".")
	if !ok || len(parts) != 3 || k != base64.RawURLEncoding.EncodeToString(public) {
		t.Fatalf("%q", header)
	}
	if got := string(raw(t, parts[0])); got != `{"typ":"JWT","alg":"ES256"}` {
		t.Errorf("header %s", got)
	}
	if got := string(raw(t, parts[1])); got != `{"aud":"https://web.push.apple.com","exp":1800043200,"sub":"https://schule.example.ch"}` {
		t.Errorf("claims %s", got)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
	sig := raw(t, parts[2])
	if err != nil || len(sig) != 64 || !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the signature does not hold")
	}
}

func TestKnownService(t *testing.T) {
	for address, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                    true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":     true,
		"https://web.push.apple.com/abc":                             true,
		"https://wns2-db5p.notify.windows.com/w/?token=abc":          true,
		"http://fcm.googleapis.com/fcm/send/abc":                     false,
		"https://fcm.googleapis.com:8443/abc":                        false,
		"https://user@fcm.googleapis.com/abc":                        false,
		"https://fcm.googleapis.com.example.ch/abc":                  false,
		"https://evilfcm.googleapis.com/abc":                         false,
		"https://push.apple.com.example.ch/abc":                      false,
		"https://notify.windows.com/abc":                             false,
		"https://127.0.0.1/abc":                                      false,
		"https://[::1]/abc":                                          false,
		"https://postgres:5432/abc":                                  false,
		"https://example.ch/https://fcm.googleapis.com/fcm/send/abc": false,
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := KnownService(u); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}
