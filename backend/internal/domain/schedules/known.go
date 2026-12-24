package schedules

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// New half-days say where a child is planned to be (REQ-CUST-SAFE-012). A guardian whom a pickup restriction names reads them from their first day on:
// then they are the regular timetable. Until then her pages show the week that holds as if it went on, her own request as one that is open, and
// nothing of what somebody else asked.

// unknowing reports whether a pickup restriction names the reader for the student from today on.
func unknowing(ctx context.Context, db Querier, today time.Time, p session.Principal, student string) (bool, error) {
	named, err := people.RestrictedFor(ctx, db, people.Days{From: today}, p.UserID)
	return named[student], err
}

// timetableFor is the student's timetable as the reader may know it; unknowing tells that coming changes are left out.
func timetableFor(ctx context.Context, db Querier, today time.Time, p session.Principal, student string) (t timetable, hidden bool, err error) {
	if t, err = loadTimetable(ctx, db, student); err != nil {
		return t, false, err
	}
	if hidden, err = unknowing(ctx, db, today, p, student); err != nil || !hidden {
		return t, hidden, err
	}
	// The approvals whose first day has not come are taken back, the last one first.
	rows, err := db.Query(ctx, `
		SELECT effective_from, decided_from::text, decided_to::text FROM schedule_change_requests
		WHERE student_id = $1::uuid AND state = 'APPROVED' AND effective_from > $2::date ORDER BY decided_at DESC, request_id DESC`, student, iso(today))
	if err != nil {
		return t, true, err
	}
	var from time.Time
	var before, after string
	_, err = pgx.ForEachRow(rows, []any{&from, &before, &after}, func() error {
		was, err := halfdays.Parse(before)
		if err != nil {
			return err
		}
		is, err := halfdays.Parse(after)
		if err != nil {
			return err
		}
		for i := range t.rows {
			if !t.rows[i].from.Before(from) {
				t.rows[i].mask = delta(is, was, t.rows[i].mask)
			}
		}
		return nil
	})
	// Rows that a change split are one again.
	joined := t.rows[:0:0]
	for _, r := range t.rows {
		if n := len(joined) - 1; n >= 0 && r.from.After(today) && joined[n].to.Equal(r.from) && joined[n].mask == r.mask && t.sameEnrolment(joined[n].from, r.from) {
			joined[n].to = r.to
			continue
		}
		joined = append(joined, r)
	}
	t.rows, t.version = joined, 0
	return t, true, err
}

func (t timetable) sameEnrolment(a, b time.Time) bool {
	x, ok := t.enrolment(a)
	y, also := t.enrolment(b)
	return ok && also && x.from.Equal(y.from)
}

// known are the requests as a reader may know them who must not learn of coming changes.
func known(list []request, today time.Time) []request {
	var out []request
	for _, r := range list {
		coming := r.from.After(today)
		switch {
		case r.state == approved && !coming:
		case !r.own:
			continue
		case r.state == approved:
			r.state, r.deciderName, r.decidedAt = submitted, "", nil
		}
		out = append(out, r)
	}
	return out
}
