package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // RFC 6238 TOTP uses HMAC-SHA1; every authenticator app expects it
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP (RFC 6238) on the standard library: HMAC-SHA1, 30-second steps, 6 digits, a code of the
// step before or after is accepted too (clock drift of the phone). Rewritten for this project;
// lernja used github.com/pquerna/otp, which AGENTS.md §4 does not allow.
const (
	// TOTPPeriod is the length of one step.
	TOTPPeriod = 30 * time.Second
	// TOTPDigits is the length of a code.
	TOTPDigits = 6
	// totpSecretBytes is the size of a secret: 160 bits, as RFC 4226 recommends for HMAC-SHA1.
	totpSecretBytes = 20
	// totpSkew is how many steps before and after the current one count.
	totpSkew = 1
)

// secretEncoding is the Base32 of authenticator apps: upper case, no padding.
var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() []byte {
	secret := make([]byte, totpSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		panic("auth: crypto/rand: " + err.Error())
	}
	return secret
}

// totpStep is the number of the step an instant falls into.
func totpStep(at time.Time) int64 { return at.Unix() / int64(TOTPPeriod/time.Second) }

// hotp is the code of one step (RFC 4226 §5.3, dynamic truncation).
func hotp(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", TOTPDigits, value%1_000_000)
}

// matchTOTP returns the step whose code is code, among the steps around now that are later than
// lastUsed (the replay guard: a code works once, and no older one after it). ok is false when
// none matches.
func matchTOTP(secret []byte, code string, now time.Time, lastUsed int64) (step int64, ok bool) {
	if len(code) != TOTPDigits {
		return 0, false
	}
	current := totpStep(now)
	for s := current - totpSkew; s <= current+totpSkew; s++ {
		// Every candidate is compared, also after a match: the time does not tell which one matched.
		if subtle.ConstantTimeCompare([]byte(hotp(secret, s)), []byte(code)) == 1 && s > lastUsed && !ok {
			step, ok = s, true
		}
	}
	return step, ok
}

// TOTPCode is the code an authenticator app shows at an instant for a secret in Base32 (as the
// set-up page shows it, with or without spaces). The tests compute codes from the test clock with it.
func TOTPCode(secretBase32 string, at time.Time) (string, error) {
	secret, err := secretEncoding.DecodeString(strings.ToUpper(strings.ReplaceAll(secretBase32, " ", "")))
	if err != nil {
		return "", fmt.Errorf("auth: the secret is not Base32: %w", err)
	}
	return hotp(secret, totpStep(at)), nil
}

// groupSecret writes a Base32 secret in groups of four, as people copy it by hand.
func groupSecret(secret []byte) string {
	text := secretEncoding.EncodeToString(secret)
	var b strings.Builder
	for i := 0; i < len(text); i += 4 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(text[i:min(i+4, len(text))])
	}
	return b.String()
}

// otpauthURI is the address the set-up QR code holds (Key Uri Format of Google Authenticator):
// otpauth://totp/<issuer>:<email>?secret=…&issuer=…&algorithm=SHA1&digits=6&period=30.
func otpauthURI(issuer, email string, secret []byte) string {
	q := url.Values{}
	q.Set("secret", secretEncoding.EncodeToString(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(TOTPDigits))
	q.Set("period", fmt.Sprint(int(TOTPPeriod/time.Second)))
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(email) + "?" + q.Encode()
}
