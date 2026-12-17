package httpapi

import (
	"context"
	"net/http"
	"strings"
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

// The budget of calendar lookups for the whole installation: 600 a minute, taken before the database is asked, so it caps the load
// whatever the secret is. One global key, no client address: behind the TLS proxy every request has the same one, and the rules say
// never per IP (AUTH-AND-SECURITY §1). A secret has 256 bits, so guessing it is hopeless and the budget only bounds database load
// (REQ-TECH-SEC-012). Calendar clients renew about once an hour, so even a few thousand subscriptions stay far below it.
const (
	icalLimit  = 600
	icalWindow = time.Minute
	icalKey    = "ical"
)

// icalRedacted is the path the log shows for every fetch: the secret never reaches a log (REQ-TECH-SEC-004).
const icalRedacted = "/ical/v1/[REDACTED].ics"

// icalRoutes registers GET /ical/v1/{file}: no session, the secret in the URL decides. The answer is `private, no-store`; an unknown
// secret is 404 and so is everything else under /ical/. Hits are logged as the redacted path with the code, nothing of the secret.
func icalRoutes(mux *http.ServeMux, src ICalSource, clk clock.Clock, log *slog.Logger) {
	var budget Limiter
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

func serveICal(w http.ResponseWriter, r *http.Request, src ICalSource, clk clock.Clock, misses *Limiter) int {
	// A calendar client asks about once an hour: the connection is not kept for it.
	w.Header().Set("Connection", "close")
	if !misses.Take(icalKey, icalLimit, icalWindow, clk.Now()).Allowed {
		w.Header().Set("Retry-After", "60")
		writeText(w, http.StatusTooManyRequests, "too many requests")
		return http.StatusTooManyRequests
	}
	body, found, err := src.Fetch(r.Context(), r.PathValue("file"))
	switch {
	case err != nil:
		writeText(w, http.StatusServiceUnavailable, "not ready")
		return http.StatusServiceUnavailable
	case !found:
		writeText(w, http.StatusNotFound, "not found")
		return http.StatusNotFound
	}
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", `inline; filename="kalender.ics"`)
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	if !strings.EqualFold(r.Method, http.MethodHead) {
		_, _ = w.Write(body)
	}
	return http.StatusOK
}
