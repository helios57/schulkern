// Package passwords hashes secrets a person types (recovery codes now, passwords in Phase 3) with
// Argon2id, m = 19456 KiB, t = 2, p = 1 (REQ-TECH-SEC-001, AGENTS.md §3). Never m = 64 MiB: the
// working set is the cost, and a class signing in at once must fit the container (lernja measured
// OOM kills at 64 MiB).
//
// Ported from lernja-proto/sdk/go/passwords/argon2id.go. Kept: the parameters, the PHC string
// "$argon2id$v=19$m=…,t=…,p=…$<salt>$<hash>", a fresh 16-byte salt, Verify reading the stored
// parameters, the constant-time comparison. New: a process-wide semaphore of 4 slots around every
// hash and verify, so at most 4 × 19 MiB are in use however many requests arrive at once (lernja
// has none). Not yet ported: NeedsRehash and MigrateOnLogin, which the password login of Phase 3
// brings.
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
)

// withSlot runs fn when one of the Slots is free, or returns the context's error first.
func withSlot(ctx context.Context, fn func()) error {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-slots }()
	n := busy.Add(1)
	for {
		p := peak.Load()
		if n <= p || peak.CompareAndSwap(p, n) {
			break
		}
	}
	fn()
	busy.Add(-1)
	return nil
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
