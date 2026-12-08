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
// keys is capped, so a flood of made-up addresses cannot fill the memory.
// The zero value is ready. It is per process and forgets on a restart.
type Limiter struct {
	mu        sync.Mutex
	hits      map[string][]time.Time
	lastSweep time.Time
}

// limiterMaxKeys caps the keys the limiter remembers. When it is full, a key
// it does not know is refused until the sweep has made room.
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
		l.hits = map[string][]time.Time{}
	}
	cutoff := now.Add(-window)
	l.sweepLocked(cutoff, now)

	hits, known := l.hits[key]
	keep := 0
	for keep < len(hits) && !hits[keep].After(cutoff) {
		keep++
	}
	hits = hits[keep:]

	allowed := len(hits) < limit && (known || len(l.hits) < limiterMaxKeys)
	if allowed {
		hits = append(hits, now)
	}
	if len(hits) > 0 {
		l.hits[key] = hits
	} else {
		delete(l.hits, key)
	}
	d := Decision{Allowed: allowed, Remaining: max(limit-len(hits), 0)}
	if d.Remaining == 0 && len(hits) > 0 {
		d.FreeAt = hits[0].Add(window)
	}
	if !allowed && len(hits) == 0 {
		// Refused because the limiter is full: no hit of this key ages out, so say "after the window".
		d.Remaining, d.FreeAt = 0, now.Add(window)
	}
	return d
}

// sweepLocked drops the keys whose newest hit has left the window, at most once a minute.
func (l *Limiter) sweepLocked(cutoff, now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < limiterSweepInterval && !now.Before(l.lastSweep) {
		return
	}
	l.lastSweep = now
	for key, hits := range l.hits {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(l.hits, key)
		}
	}
}

// size is the number of keys the limiter remembers.
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}
