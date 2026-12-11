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
	"sync"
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
	return inSlots(ctx, sem, wait, 1, func(int) bool { fn(); return false })
}

// inSlots runs fn(0) … fn(n-1), each computation in a slot of the semaphore. It waits at most wait
// for a first slot, like inSlot, then also takes the slots that are free at that moment (up to n)
// and runs the n computations in the slots it holds, one after the other in each. So a batch never
// waits for a slot that its own earlier computations hold: ten recovery codes in four slots cannot
// run into ErrBusy because of themselves, however long one computation takes (under load, or with
// the race detector of the test build). Once it holds a slot the batch runs to its end, unless fn
// returns true (the batch has its answer: no further computation starts) or the caller's context
// ends (before the next computation, with its error).
func inSlots(ctx context.Context, sem chan struct{}, wait time.Duration, n int, fn func(int) (enough bool)) error {
	if n <= 0 {
		return nil
	}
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
	held := 1
more:
	for held < n {
		select {
		case sem <- struct{}{}:
			held++
		default:
			break more
		}
	}
	var next, done atomic.Int32
	var answered atomic.Bool
	var wg sync.WaitGroup
	for range held {
		wg.Go(func() {
			defer func() { <-sem }()
			for i := int(next.Add(1)) - 1; i < n && ctx.Err() == nil && !answered.Load(); i = int(next.Add(1)) - 1 {
				compute(func() {
					if fn(i) {
						answered.Store(true)
					}
				})
				done.Add(1)
			}
		})
	}
	wg.Wait()
	if int(done.Load()) < n && !answered.Load() {
		return ctx.Err()
	}
	return nil
}

// compute runs fn as one computation in a slot the caller holds, counted in busy, peak and total.
func compute(fn func()) {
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
	return phc(p, salt, hash), nil
}

// HashAll returns the PHC strings of secrets under p, each with a fresh salt of its own, like Hash
// for each one. The batch waits for one slot like a single Hash and then keeps the slots it holds
// until every secret is hashed (inSlots), so it never gets ErrBusy because of its own secrets.
func HashAll(ctx context.Context, secrets []string, p Params) ([]string, error) {
	salts := make([][]byte, len(secrets))
	for i := range salts {
		salts[i] = make([]byte, p.SaltLength)
		if _, err := rand.Read(salts[i]); err != nil {
			return nil, fmt.Errorf("passwords: generating salt: %w", err)
		}
	}
	hashes := make([]string, len(secrets))
	if err := inSlots(ctx, slots, SlotWait, len(secrets), func(i int) bool {
		hash := argon2.IDKey([]byte(secrets[i]), salts[i], p.Iterations, p.Memory, p.Parallelism, p.KeyLength)
		hashes[i] = phc(p, salts[i], hash)
		return false
	}); err != nil {
		return nil, err
	}
	return hashes, nil
}

// phc is the PHC string of an Argon2id hash under p with its salt.
func phc(p Params, salt, hash []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Iterations, p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash))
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

// VerifyAny returns the index of the PHC string in encoded that secret matches, or -1 when none
// does; each is computed with the parameters stored in it, like Verify. The strings are verified as
// one batch (inSlots): it waits for one slot like a single Verify, keeps the slots it got, and
// starts no further computation once one matched. A string that is no Argon2id hash is an error.
func VerifyAny(ctx context.Context, encoded []string, secret string) (int, error) {
	type phcHash struct {
		p            Params
		salt, stored []byte
	}
	hashes := make([]phcHash, len(encoded))
	for i, e := range encoded {
		p, salt, stored, err := decodePHC(e)
		if err != nil {
			return -1, err
		}
		hashes[i] = phcHash{p, salt, stored}
	}
	var matched atomic.Int32
	matched.Store(-1)
	if err := inSlots(ctx, slots, SlotWait, len(hashes), func(i int) bool {
		h := hashes[i]
		candidate := argon2.IDKey([]byte(secret), h.salt, h.p.Iterations, h.p.Memory, h.p.Parallelism, uint32(len(h.stored)))
		if subtle.ConstantTimeCompare(h.stored, candidate) == 1 {
			matched.CompareAndSwap(-1, int32(i))
			return true
		}
		return false
	}); err != nil {
		return -1, err
	}
	return int(matched.Load()), nil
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
