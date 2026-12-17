package httpapi

import (
	"sync"
	"time"
)

// Limiter is the in-memory rate limit: at most `limit` hits per key within a
// sliding window (AUTH-AND-SECURITY §1: per-account limits are in memory).
//
// Ported from lernja-gateway/internal/ratelimit (FallbackLimiter and its
// localFallback; the JetStream limiter is not ported). Kept: the sliding log
// per key, the sweep of idle keys once a minute. Changed: the instant is the
// caller's (the injected clock), the answer says how many hits are left and
// when the next one is free (the login page shows both), and the number of
// keys is capped, so a flood of made-up addresses cannot fill the memory:
// when it is full, a new key evicts the oldest key, and nobody is refused for
// a full limiter. The zero value is ready. It is per process and forgets on a
// restart.
type Limiter struct {
	mu        sync.Mutex
	hits      map[string]*limiterKey
	order     []limiterEntry // keys in the order they were added; entries of dropped keys are skipped
	seq       uint64
	lastSweep time.Time
}

type limiterKey struct {
	hits []time.Time
	seq  uint64
}

type limiterEntry struct {
	key string
	seq uint64
}

// limiterMaxKeys caps the keys the limiter remembers. When it is full, a key
// it does not know evicts the oldest one.
const limiterMaxKeys = 50_000

const limiterSweepInterval = time.Minute

// Decision is the answer of Take.
type Decision struct {
	// Allowed reports whether the hit was within the limit; it was recorded only then.
	Allowed bool
	// Remaining is how many more hits the key has in the current window.
	Remaining int
	// FreeAt is when the key has a hit again; the zero time while Remaining > 0.
	FreeAt time.Time
}

// Take records a hit for key at now when the key has fewer than limit hits in
// the window that ends at now.
func (l *Limiter) Take(key string, limit int, window time.Duration, now time.Time) Decision {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string]*limiterKey{}
	}
	cutoff := now.Add(-window)
	l.sweepLocked(cutoff, now)

	var hits []time.Time
	entry, known := l.hits[key]
	if known {
		hits = entry.hits
	}
	keep := 0
	for keep < len(hits) && !hits[keep].After(cutoff) {
		keep++
	}
	hits = hits[keep:]

	allowed := len(hits) < limit
	if allowed {
		hits = append(hits, now)
	}
	switch {
	case len(hits) == 0:
		delete(l.hits, key)
	case known:
		entry.hits = hits
	default:
		for len(l.hits) >= limiterMaxKeys {
			l.evictOldestLocked()
		}
		l.seq++
		l.hits[key] = &limiterKey{hits: hits, seq: l.seq}
		l.order = append(l.order, limiterEntry{key: key, seq: l.seq})
	}
	d := Decision{Allowed: allowed, Remaining: max(limit-len(hits), 0)}
	if d.Remaining == 0 && len(hits) > 0 {
		d.FreeAt = hits[0].Add(window)
	}
	return d
}

// Undo takes back the newest hit of key, for a hit that turned out not to count (the calendar route gives a miss token back when
// the secret was a real one).
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if k, ok := l.hits[key]; ok && len(k.hits) > 0 {
		k.hits = k.hits[:len(k.hits)-1]
	}
}

// evictOldestLocked drops the key that was added first and is still remembered.
func (l *Limiter) evictOldestLocked() {
	for len(l.order) > 0 {
		e := l.order[0]
		l.order = l.order[1:]
		if k, ok := l.hits[e.key]; ok && k.seq == e.seq {
			delete(l.hits, e.key)
			return
		}
	}
}

// sweepLocked drops the keys whose newest hit has left the window, at most once a minute, and
// the entries of dropped keys from the order.
func (l *Limiter) sweepLocked(cutoff, now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < limiterSweepInterval && !now.Before(l.lastSweep) {
		return
	}
	l.lastSweep = now
	for key, k := range l.hits {
		if len(k.hits) == 0 || !k.hits[len(k.hits)-1].After(cutoff) {
			delete(l.hits, key)
		}
	}
	order := make([]limiterEntry, 0, len(l.hits))
	for _, e := range l.order {
		if k, ok := l.hits[e.key]; ok && k.seq == e.seq {
			order = append(order, e)
		}
	}
	l.order = order
}

// size is the number of keys the limiter remembers.
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}
