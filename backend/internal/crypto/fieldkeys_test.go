package crypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestSealOpen_roundTripBoundToItsField(t *testing.T) {
	keys, err := ParseKeys(NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	aad := AAD("0199a6b2-user", "totp_secret")
	sealed, err := keys.Seal([]byte("JBSWY3DPEHPK3PXP"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("JBSWY3DPEHPK3PXP")) {
		t.Fatal("the plaintext is visible in the ciphertext")
	}
	if sealed[0] != 0 || sealed[1] != 1 {
		t.Fatalf("the ciphertext does not start with the key version 1: % x", sealed[:2])
	}
	plain, err := keys.Open(sealed, aad)
	if err != nil || string(plain) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("Open = %q, %v", plain, err)
	}
	again, _ := keys.Seal([]byte("JBSWY3DPEHPK3PXP"), aad)
	if bytes.Equal(again, sealed) {
		t.Fatal("two seals of the same text are equal: the nonce is not fresh")
	}

	// Another row, another field, a flipped bit, a cut text: nothing opens.
	flipped := bytes.Clone(sealed)
	flipped[len(flipped)-1] ^= 1
	for name, c := range map[string]struct {
		sealed []byte
		aad    Binding
	}{
		"other row":   {sealed, AAD("0199a6b2-other", "totp_secret")},
		"other field": {sealed, AAD("0199a6b2-user", "health")},
		"flipped bit": {flipped, aad},
		"too short":   {sealed[:5], aad},
	} {
		if _, err := keys.Open(c.sealed, c.aad); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: Open = %v, want ErrOpen", name, err)
		}
	}
	if _, err := keys.Seal([]byte("x"), Binding{}); err == nil {
		t.Error("Seal without an AAD must fail")
	}
}

func TestKeys_firstSealsAllOpen(t *testing.T) {
	old := "v1:" + strings.Repeat("11", 32)
	k1, err := ParseKeys(old)
	if err != nil {
		t.Fatal(err)
	}
	sealedV1, _ := k1.Seal([]byte("geheim"), AAD("u", "f"))
	// After a rotation the new key seals and the old one still opens.
	k2, err := ParseKeys("v2:" + strings.Repeat("22", 32) + ", " + old)
	if err != nil {
		t.Fatal(err)
	}
	if k2.Version() != 2 {
		t.Fatalf("Version = %d, want 2", k2.Version())
	}
	if plain, err := k2.Open(sealedV1, AAD("u", "f")); err != nil || string(plain) != "geheim" {
		t.Fatalf("the old key does not open its text: %q, %v", plain, err)
	}
	sealedV2, _ := k2.Seal([]byte("geheim"), AAD("u", "f"))
	if sealedV2[1] != 2 {
		t.Fatalf("the new text is not sealed with v2: % x", sealedV2[:2])
	}
	// Without the new key the new text does not open.
	if _, err := k1.Open(sealedV2, AAD("u", "f")); !errors.Is(err, ErrOpen) {
		t.Fatalf("an unknown key version opened: %v", err)
	}
}

func TestParseKeys_refusesWhatIsNoKeyWithoutRepeatingIt(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	for _, spec := range []string{
		"", secret, "1:" + secret, "v0:" + secret, "vx:" + secret, "v70000:" + secret,
		"v1:" + secret[:62], "v1:" + strings.Repeat("zz", 32), "v1:" + secret + ",v1:" + secret,
	} {
		_, err := ParseKeys(spec)
		if err == nil {
			t.Errorf("ParseKeys(%q) took it", spec)
			continue
		}
		if strings.Contains(err.Error(), secret[:16]) {
			t.Errorf("the error repeats the key: %v", err)
		}
	}
	var none Keys
	if _, err := none.Seal([]byte("x"), AAD("u", "f")); err == nil {
		t.Error("Seal without a key must fail")
	}
}

// An ID in another spelling binds the same row; a key is named by its number and a check value that differs for another key and shows nothing of it.
func TestAAD_everySpellingIsTheSameRow(t *testing.T) {
	keys, err := ParseKeys("v2:" + strings.Repeat("ab", 32) + ",v1:" + strings.Repeat("cd", 32))
	if err != nil {
		t.Fatal(err)
	}
	const id = "0199a6b2-1111-7000-8000-00000000abcd"
	sealed, err := keys.Seal([]byte("x"), AAD(strings.ToUpper(id), "note"))
	if err != nil {
		t.Fatal(err)
	}
	for _, spelling := range []string{id, strings.ToUpper(id), "{" + id + "}", strings.ReplaceAll(id, "-", "")} {
		if _, err := keys.Open(sealed, AAD(spelling, "note")); err != nil {
			t.Errorf("%s: %v", spelling, err)
		}
	}
	other, _ := ParseKeys("v2:" + strings.Repeat("ac", 32))
	a, b := keys.IDs(), other.IDs()
	if len(a) != 2 || a[0].Version != 2 || a[1].Version != 1 || len(a[0].Check) != 8 || a[0].Check == a[1].Check || a[0].Check == b[0].Check || strings.Contains(strings.Repeat("ab", 32), a[0].Check) {
		t.Errorf("the names of the keys: %+v, %+v", a, b)
	}
	if !keys.Has(1) || keys.Has(3) || (*Keys)(nil).IDs() != nil {
		t.Error("which keys are there")
	}
}

// A value given up opens with no key, says so, keeps its bytes behind the mark and counts for no key; a value too short for a number can be given up too.
func TestGiveUp(t *testing.T) {
	keys, err := ParseKeys(NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	aad := AAD("0199a6b2-user", "totp_secret")
	sealed, err := keys.Seal([]byte("JBSWY3DPEHPK3PXP"), aad)
	if err != nil {
		t.Fatal(err)
	}
	for _, held := range [][]byte{sealed, {7}, {}} {
		up := GiveUp(held)
		if GivenUp(held) || !GivenUp(up) || keys.IsCurrent(up) || !bytes.Equal(up[2:], held) {
			t.Errorf("%x: %x", held, up)
		}
		if _, err := keys.Open(up, aad); !errors.Is(err, ErrGivenUp) {
			t.Errorf("%x opens: %v", up, err)
		}
	}
}
