package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"log/slog"

	"github.com/helios57/schulkern/backend/internal/clock"
)

// ICalSource is what the calendar route reads (internal/core/ical.Service).
type ICalSource interface {
	// Fetch answers the file name of a subscription URL: the calendar as it stands now, or found false for an unknown, renewed
	// or no longer allowed secret.
	Fetch(ctx context.Context, file string) (body []byte, found bool, err error)
}

// The budgets of calendar lookups (REQ-TECH-SEC-012, AUTH-AND-SECURITY §1). Only a miss, a secret nobody holds, counts against
// the one budget of the whole installation, 600 a minute: no client address is used, because behind the TLS proxy every request
// has the same one. A secret has 256 bits, so guessing is hopeless and the budget only bounds the database load of a flood. A
// secret that was found has a budget of its own, 60 a minute, keyed by its hash, so a flood of made-up secrets never refuses a
// real one. A lookup of a secret not known as real takes a miss token before the database is asked and gives it back when the
// secret turns out to be real; a secret known as real (found since the start, until a lookup finds it gone) needs no miss token.
const (
	icalMissLimit  = 600
	icalValidLimit = 60
	icalWindow     = time.Minute
	icalMissKey    = "ical-miss"
)

// icalKnown is the set of secrets (their hashes) a lookup found. Only a found secret enters, so made-up secrets cannot grow it;
// it holds at most the subscriptions of the school.
type icalKnown struct {
	mu sync.Mutex
	m  map[string]struct{}
}

func (k *icalKnown) has(h string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	_, ok := k.m[h]
	return ok
}

func (k *icalKnown) set(h string, in bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !in {
		delete(k.m, h)
		return
	}
	if k.m == nil {
		k.m = map[string]struct{}{}
	}
	k.m[h] = struct{}{}
}

type icalBudgets struct {
	misses, valid Limiter
	known         icalKnown
}

// icalRedacted is the path the log shows for every fetch: the secret never reaches a log (REQ-TECH-SEC-004).
const icalRedacted = "/ical/v1/[REDACTED].ics"

// icalRoutes registers GET /ical/v1/{file}: no session, the secret in the URL decides. The answer is `private, no-store`; an unknown
// secret is 404 and so is everything else under /ical/. Hits are logged as the redacted path with the code, nothing of the secret.
func icalRoutes(mux *http.ServeMux, src ICalSource, clk clock.Clock, log *slog.Logger) {
	var budget icalBudgets
	mux.HandleFunc("GET /ical/", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, http.StatusNotFound, "not found")
	})
	if src == nil {
		return
	}
	mux.HandleFunc("GET /ical/v1/{file}", func(w http.ResponseWriter, r *http.Request) {
		code := serveICal(w, r, src, clk, &budget)
		if log != nil {
			log.Info("ical: fetch", "path", icalRedacted, "code", code)
		}
	})
}

func serveICal(w http.ResponseWriter, r *http.Request, src ICalSource, clk clock.Clock, b *icalBudgets) int {
	// A calendar client asks about once an hour: the connection is not kept for it.
	w.Header().Set("Connection", "close")
	now := clk.Now()
	sum := sha256.Sum256([]byte(r.PathValue("file")))
	hash := hex.EncodeToString(sum[:])
	known := b.known.has(hash)
	if !known && !b.misses.Take(icalMissKey, icalMissLimit, icalWindow, now).Allowed {
		return tooManyICal(w)
	}
	body, found, err := src.Fetch(r.Context(), r.PathValue("file"))
	if found && !known {
		b.misses.Undo(icalMissKey)
	}
	if err == nil {
		b.known.set(hash, found)
	}
	switch {
	case err != nil:
		writeText(w, http.StatusServiceUnavailable, "not ready")
		return http.StatusServiceUnavailable
	case !found:
		writeText(w, http.StatusNotFound, "not found")
		return http.StatusNotFound
	case !b.valid.Take(hash, icalValidLimit, icalWindow, now).Allowed:
		return tooManyICal(w)
	}
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", `inline; filename="kalender.ics"`)
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	tag := icalTag(body)
	h.Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return http.StatusNotModified
	}
	w.WriteHeader(http.StatusOK)
	if !strings.EqualFold(r.Method, http.MethodHead) {
		_, _ = w.Write(body)
	}
	return http.StatusOK
}

// icalTag names a calendar by what stands in it. The time it was written (DTSTAMP) is in every entry and says nothing about a change.
func icalTag(body []byte) string {
	sum := sha256.New()
	for line := range bytes.Lines(body) {
		if !bytes.HasPrefix(line, []byte("DTSTAMP:")) {
			sum.Write(line)
		}
	}
	return `"` + hex.EncodeToString(sum.Sum(nil)[:16]) + `"`
}

func tooManyICal(w http.ResponseWriter) int {
	w.Header().Set("Retry-After", "60")
	writeText(w, http.StatusTooManyRequests, "too many requests")
	return http.StatusTooManyRequests
}
