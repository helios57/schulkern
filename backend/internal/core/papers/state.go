package papers

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/documents"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// year is a school year; from is the first day that counts for it: the day after the year before, so what comes in the summer is for the year that begins.
type year struct {
	name        string
	from, until time.Time
}

// years are the released school years, the oldest first; the last one that has begun by from is today's.
type years struct {
	list  []year
	today int // -1 without one
}

func readYears(ctx context.Context, tx pgx.Tx, today time.Time) (years, error) {
	out := years{today: -1}
	rows, err := tx.Query(ctx, `SELECT name, coalesce(lag(upper(period)) OVER (ORDER BY period), lower(period)), upper(period) - 1 FROM released_years ORDER BY period`)
	if err != nil {
		return out, err
	}
	var y year
	_, err = pgx.ForEachRow(rows, []any{&y.name, &y.from, &y.until}, func() error {
		if out.list = append(out.list, y); !y.from.After(today) {
			out.today = len(out.list) - 1
		}
		return nil
	})
	return out, err
}

// start is the first day that counts for today's school year, zero without one.
func (y years) start() time.Time {
	if y.today < 0 {
		return time.Time{}
	}
	return y.list[y.today].from
}

// nameOf is the school year that a day counts for, "" for one before them all.
func (y years) nameOf(day time.Time) string {
	name := ""
	for _, x := range y.list {
		if !x.from.After(day) {
			name = x.name
		}
	}
	return name
}

// mark is what the office noted.
type mark struct {
	id, kind, what string
	note           string
	unreadable     bool
	day, until, at time.Time
}

// The marks.
const (
	notNeeded = "NOT_NEEDED"
	onPaper   = "PAPER"
	returned  = "RETURNED"
)

// record is what the school has of a person.
type record struct {
	files []documents.Document
	marks []mark
}

func (r record) mark(kindID, what string) (mark, bool) {
	i := slices.IndexFunc(r.marks, func(m mark) bool { return m.kind == kindID && m.what == what })
	if i < 0 {
		return mark{}, false
	}
	return r.marks[i], true
}

// state is how a person stands with a kind.
type state struct {
	status corev1.DocumentStatus
	// day is the day of the newest one that counts, ends the last day on which it holds, zero for one that does not run out; after it is over, of the last one.
	day, ends time.Time
	// runningOut: it runs out within the days of the kind, or has run out, and no new one waits to be checked.
	runningOut bool
}

// holds says whether something of a day holds today, and until when.
func (c school) holds(k kind, day, until time.Time) (bool, time.Time) {
	switch k.frequency {
	case yearly:
		return !day.Before(c.years.start()), time.Time{}
	case everyYears:
		until = day.AddDate(k.years, 0, -1)
		return !until.Before(c.today), until
	case untilDay:
		return !until.Before(c.today), until
	}
	return true, time.Time{}
}

// stands computes the state:
//
//	something waits to be checked            → waiting
//	something checked or on paper holds      → filed
//	noted as not needed                      → not needed
//	the kind is required, on and for her     → missing
//	else                                     → none
//
// What lies in the bin or is blocked counts for nothing.
func (c school) stands(k kind, x person, r record) state {
	var out state
	waiting, filed := false, false
	seen := func(day, until time.Time) {
		ok, ends := c.holds(k, day, until)
		if ok && !filed { // what holds comes before everything that is over
			filed, out.day, out.ends = true, time.Time{}, time.Time{}
		}
		if ok == filed {
			if day.After(out.day) {
				out.day = day
			}
			if ends.After(out.ends) {
				out.ends = ends
			}
		}
	}
	for _, d := range r.files {
		switch {
		case d.KindID != k.id || !d.RemovedAt.IsZero() || d.Blocked:
		case d.Waiting():
			waiting = true
		default:
			seen(d.Day, d.Until)
		}
	}
	for _, m := range r.marks {
		if m.kind == k.id && m.what == onPaper {
			seen(m.day, m.until)
		}
	}
	_, excused := r.mark(k.id, notNeeded)
	needed := k.required && !k.stopped && k.fits(x)
	out.runningOut = needed && !excused && !waiting && !out.ends.IsZero() && !out.ends.AddDate(0, 0, -k.warnDays).After(c.today)
	switch {
	case waiting:
		out.status = corev1.DocumentStatus_DOCUMENT_STATUS_WAITING
	case filed:
		out.status = corev1.DocumentStatus_DOCUMENT_STATUS_FILED
	case excused:
		out.status = corev1.DocumentStatus_DOCUMENT_STATUS_NOT_NEEDED
	case needed:
		out.status = corev1.DocumentStatus_DOCUMENT_STATUS_MISSING
	default:
		out.status = corev1.DocumentStatus_DOCUMENT_STATUS_NONE
	}
	return out
}

func (s state) missing() bool { return s.status == corev1.DocumentStatus_DOCUMENT_STATUS_MISSING }
