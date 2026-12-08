// Package passwords hashes secrets a person types (recovery codes and passwords) with
// Argon2id, m = 19456 KiB, t = 2, p = 1 (REQ-TECH-SEC-001, AGENTS.md §3). Never m = 64 MiB: the
// working set is the cost, and a class signing in at once must fit the container (lernja measured
// OOM kills at 64 MiB).
//
// Ported from lernja-proto/sdk/go/passwords/argon2id.go. Kept: the parameters, the PHC string
// "$argon2id$v=19$m=…,t=…,p=…$<salt>$<hash>", a fresh 16-byte salt, Verify reading the stored
// parameters, the constant-time comparison. New: a process-wide semaphore of 4 slots around every
// hash and verify, so at most 4 × 19 MiB are in use however many requests arrive at once (lernja
// has none). Also ported: NeedsMigration, MigrateOnLogin and AtLeastMinimum, which move a password
// onto the policy at its next successful sign-in (in either direction), and the dummy hash that the
// path of an unknown account verifies against, so it costs what a known one costs.
package passwords

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/argon2"
)

// Params are the cost parameters of Argon2id.
type Params struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultParams is OWASP 2024 "m=19456 (19 MiB), t=2, p=1".
var DefaultParams = Params{Memory: 19 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}

// Slots is the number of Argon2id computations that may run at once in this process.
const Slots = 4

var (
	slots = make(chan struct{}, Slots)
	// busy and peak count the computations under way and the most there ever were (the test of
	// the semaphore reads peak).
	busy, peak atomic.Int32
	// total counts every computation that ran (Stats).
	total atomic.Int64
)

// DummyHash is a PHC string under DefaultParams of a secret nobody knows. A sign-in for an address
// without an account (or without a password) verifies against it, so it takes the time and memory a
// real one takes and tells nobody whether the account exists (lernja's dummyPasswordHash;
// TestDummyHash_isOnThePolicy pins it to DefaultParams).
const DummyHash = "$argon2id$v=19$m=19456,t=2,p=1$LhIpi8/LRNAtqCrQakHzlQ$KIWo/kj56053mcFUnjc3mCQRgLcpkeqKftHPWx5ToZM"

// Usage is a snapshot of the semaphore: the computations running now, the most that ever ran at
// once (since the last ResetPeak) and how many ran in all.
type Usage struct {
	Busy, Peak int32
	Total      int64
}

// Stats returns the semaphore's usage (the tests of the sign-in and the profile read it).
func Stats() Usage { return Usage{Busy: busy.Load(), Peak: peak.Load(), Total: total.Load()} }

// ResetPeak starts a new measurement of the peak.
func ResetPeak() { peak.Store(busy.Load()) }

// withSlot runs fn in one of the process's Slots (inSlot).
func withSlot(ctx context.Context, fn func()) error { return inSlot(ctx, slots, SlotWait, fn) }

// SlotWait is the longest a computation waits for a free slot. A request that would wait longer
// gets ErrBusy (the HTTP side answers 503 with Retry-After): under a flood the queue stays short and
// no request holds its connection while everyone else hashes.
const SlotWait = 2 * time.Second

// ErrBusy means every slot stayed taken for SlotWait: the caller may try again shortly.
var ErrBusy = errors.New("passwords: every Argon2id slot is busy")

// inSlot runs fn when one of the semaphore's slots is free, waiting at most wait (a time limit as a
// context, AGENTS.md §5). The end of the caller's own context wins over ErrBusy.
func inSlot(ctx context.Context, sem chan struct{}, wait time.Duration, fn func()) error {
	select {
	case sem <- struct{}{}:
	default:
		waitCtx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		select {
		case sem <- struct{}{}:
		case <-waitCtx.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			return ErrBusy
		}
	}
	defer func() { <-sem }()
	n := busy.Add(1)
	for {
		p := peak.Load()
		if n <= p || peak.CompareAndSwap(p, n) {
			break
		}
	}
	fn()
	total.Add(1)
	busy.Add(-1)
	return nil
}

// MinimumParams is the floor a policy must reach (OWASP 2024: m = 19 MiB, t = 2, p = 1).
var MinimumParams = Params{Memory: 19 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}

// AtLeastMinimum reports whether p is at least MinimumParams on every cost axis.
func AtLeastMinimum(p Params) bool {
	return p.Memory >= MinimumParams.Memory && p.Iterations >= MinimumParams.Iterations &&
		p.Parallelism >= MinimumParams.Parallelism && p.KeyLength >= MinimumParams.KeyLength &&
		p.SaltLength >= MinimumParams.SaltLength
}

// NeedsMigration reports whether encoded was made with parameters that differ from p on any cost
// axis, in either direction: a hash stronger than the policy keeps its higher cost (and memory)
// forever unless it is moved too.
func NeedsMigration(encoded string, p Params) (bool, error) {
	current, salt, hash, err := decodePHC(encoded)
	if err != nil {
		return false, err
	}
	return current.Memory != p.Memory || current.Iterations != p.Iterations || current.Parallelism != p.Parallelism ||
		uint32(len(hash)) != p.KeyLength || uint32(len(salt)) != p.SaltLength, nil
}

// MigrateOnLogin hashes secret anew under p when encoded is not on p, and returns the new PHC
// string with ok = true; ok = false means nothing needs to be written. Call it only after Verify
// returned true: it trusts that secret is the one of encoded. It refuses a policy below
// MinimumParams, so a mistaken retune weakens nothing.
func MigrateOnLogin(ctx context.Context, encoded, secret string, p Params) (updated string, ok bool, err error) {
	if !AtLeastMinimum(p) {
		return "", false, fmt.Errorf("passwords: refusing to migrate to parameters below the minimum (m=%d,t=%d,p=%d)", p.Memory, p.Iterations, p.Parallelism)
	}
	needs, err := NeedsMigration(encoded, p)
	if err != nil || !needs {
		return "", false, err
	}
	updated, err = Hash(ctx, secret, p)
	if err != nil {
		return "", false, err
	}
	return updated, true, nil
}

// Hash returns the PHC string of secret under p, with a fresh salt.
func Hash(ctx context.Context, secret string, p Params) (string, error) {
	salt := make([]byte, p.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("passwords: generating salt: %w", err)
	}
	var hash []byte
	if err := withSlot(ctx, func() {
		hash = argon2.IDKey([]byte(secret), salt, p.Iterations, p.Memory, p.Parallelism, p.KeyLength)
	}); err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Iterations, p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash)), nil
}

// Verify reports whether secret matches the PHC string encoded, computed with the parameters
// stored in it. A string that is no Argon2id hash is an error.
func Verify(ctx context.Context, encoded, secret string) (bool, error) {
	p, salt, stored, err := decodePHC(encoded)
	if err != nil {
		return false, err
	}
	var candidate []byte
	if err := withSlot(ctx, func() {
		candidate = argon2.IDKey([]byte(secret), salt, p.Iterations, p.Memory, p.Parallelism, uint32(len(stored)))
	}); err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(stored, candidate) == 1, nil
}

var errInvalidFormat = errors.New("passwords: not an Argon2id hash")

// decodePHC parses "$argon2id$v=19$m=<mem>,t=<iter>,p=<par>$<b64salt>$<b64hash>".
func decodePHC(s string) (Params, []byte, []byte, error) {
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return Params{}, nil, nil, errInvalidFormat
	}
	var p Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Iterations, &p.Parallelism); err != nil ||
		p.Memory == 0 || p.Iterations == 0 || p.Parallelism == 0 {
		return Params{}, nil, nil, errInvalidFormat
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return Params{}, nil, nil, errInvalidFormat
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return Params{}, nil, nil, errInvalidFormat
	}
	return p, salt, hash, nil
}
