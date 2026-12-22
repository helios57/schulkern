package health

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
)

// refusalWindow is how long the same refusal is counted instead of written again.
const refusalWindow = time.Minute

// maxRefusals is how many different refusals are remembered at once; beyond it every one is written.
const maxRefusals = 10_000

// refusal is who was refused what about whom.
type refusal struct{ user, role, student, field string }

// repeats is what became of a refusal since its entry.
type repeats struct {
	since time.Time
	n     int
}

type counted struct {
	refusal
	repeats
}

// refusals keeps the access log readable and its end free while somebody hammers at a closed door: the first refusal of a person, a child and a field is
// an entry at once; the same one within the next minute only counts, and the count becomes one entry of its own when the minute is over and anybody
// is refused or reads the log. The counts live in the memory of the process: a restart loses how often, never that it happened.
type refusals struct {
	mu   sync.Mutex
	open map[refusal]*repeats
	// over are the counts of the minutes that ended and are not in the log yet.
	over []counted
	// writing lets one refusal at a time wait for the end of the chain.
	writing sync.Mutex
}

func newRefusals() *refusals { return &refusals{open: map[refusal]*repeats{}} }

// again counts a refusal that was written within the last minute; false for one that has to be written now. It is remembered at once, so of several
// at the same moment one is written and the others are counted.
func (r *refusals) again(x refusal, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.open[x]
	if ok && !h.ended(now) {
		h.n++
		return true
	}
	if ok && h.n > 0 {
		r.over = append(r.over, counted{x, *h})
	}
	if ok || len(r.open) < maxRefusals {
		r.open[x] = &repeats{since: now}
	}
	return false
}

// ended reports whether the minute of a refusal is over; a clock that went back ends it too.
func (h repeats) ended(now time.Time) bool {
	return now.Sub(h.since) >= refusalWindow || now.Before(h.since)
}

// forget drops a refusal that is not in the log.
func (r *refusals) forget(x refusal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.open, x)
}

// first writes the entry of a refusal; false for an ID that is no student.
func (r *refusals) first(ctx context.Context, pool *pgxpool.Pool, x refusal, now time.Time) (known bool, err error) {
	r.writing.Lock()
	defer r.writing.Unlock()
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, x.student).Scan(&known); err != nil || !known {
			return err
		}
		_, err := accesslog.Append(ctx, tx, x.entry(now, purposeNoRight, ""))
		return err
	})
	return known, err
}

func (x refusal) entry(at time.Time, purpose, reason string) accesslog.Entry {
	return accesslog.Entry{At: at, Actor: x.user, Role: x.role, Action: accesslog.Denied, Student: x.student, Fields: []string{x.field}, Purpose: purpose, Reason: reason}
}

// write brings the counts of the minutes that are over to the log, each as one entry whose reason is the number.
func (r *refusals) write(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	r.mu.Lock()
	for x, h := range r.open {
		if h.ended(now) {
			if h.n > 0 {
				r.over = append(r.over, counted{x, *h})
			}
			delete(r.open, x)
		}
	}
	over := r.over
	r.over = nil
	r.mu.Unlock()
	if len(over) == 0 {
		return nil
	}
	slices.SortFunc(over, func(a, b counted) int { return a.since.Compare(b.since) })
	r.writing.Lock()
	defer r.writing.Unlock()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, c := range over {
			if _, err := accesslog.Append(ctx, tx, c.entry(now, purposeNoRightAgain, strconv.Itoa(c.n))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// The counts wait for the next try.
		r.mu.Lock()
		r.over = append(r.over, over...)
		r.mu.Unlock()
	}
	return err
}
