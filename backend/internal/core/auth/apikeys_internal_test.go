package auth

import (
	"strings"
	"testing"
)

// The form of a key and of its job's payload, and the typed recovery codes (slice 1D.20, 1C.1).
func TestAPIKeyForm(t *testing.T) {
	k := newAPIKey()
	if !wellFormed(k) || len(k) != APIKeyLength || strings.ToUpper(k[4:]) != k[4:] {
		t.Fatalf("a new key %q is not well formed", k[:4])
	}
	if newAPIKey() == k {
		t.Fatal("two keys are the same")
	}
	for _, payload := range [][]byte{{0x0a}, {0x0a, 0x05, 'a'}} {
		if _, _, _, err := decodeKeyJob(payload); err == nil {
			t.Errorf("%v decodes", payload)
		}
	}
	u, key, actor, err := decodeKeyJob(encodeKeyJob("u", "k", "a"))
	if err != nil || u != "u" || key != "k" || actor != "a" {
		t.Fatalf("round trip: %q %q %q %v", u, key, actor, err)
	}
	if got := normalizeRecoveryCode(" ab-cd oil "); got != "ABCD011" {
		t.Errorf("normalizeRecoveryCode: %q", got)
	}
	if _, err := (Setup{URI: strings.Repeat("x", 8000)}).QRCode(); err == nil {
		t.Error("a set-up address too long for a QR code")
	}
}
