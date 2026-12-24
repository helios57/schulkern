package schedules

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// week is the week of a student: her half-days and the middays that were added to days with one of them (REQ-CUST-ACAD-003). added is always what the
// half-days can have (halfdays.Mask.Keep), so two weeks are equal when they mean the same.
type week struct {
	mask  halfdays.Mask
	added halfdays.Middays
}

// noted is a week as a notice keeps it: with the middays only in a school that has one, so a notice never speaks of a midday nobody sees.
func (w week) noted(midday bool) string {
	if !midday {
		return w.mask.String()
	}
	return w.mask.String() + "+" + w.added.String()
}

// middayGone stands behind the week of a notice about a request for middays alone, decided after the school gave up its midday.
const middayGone = " no midday"

func parseWeek(mask, added string) (w week, err error) {
	if w.mask, err = halfdays.Parse(mask); err != nil {
		return w, err
	}
	w.added, err = halfdays.ParseMiddays(added)
	return w, err
}

// span is a stretch of days [from, to) with the week a student attends. unset: she has no row for it and attends every
// half-day; start is then the first day of the gap or, of a row, the row's first day (from may be cut to a later day).
type span struct {
	from, to time.Time
	week
	unset bool
	start time.Time
}

func (sp span) proto() *schedulesv1.SchedulePeriod {
	return &schedulesv1.SchedulePeriod{From: dateProto(sp.from), Through: dateProto(sp.to.AddDate(0, 0, -1)), HalfDays: sp.mask.String(), AddedMiddays: sp.added.String(), Unset: sp.unset}
}

// timetable is a student's enrolment over time and the weeks in it. version grows with every change of a row.
type timetable struct {
	enrolments []span
	rows       []span
	version    int64
}

// loadTimetable reads a student's timetable. Enrolments that follow each other without a gap (a class change in the year) are one.
func loadTimetable(ctx context.Context, db Querier, student string) (timetable, error) {
	var t timetable
	rows, err := db.Query(ctx, `
		SELECT lower(r), upper(r) FROM (SELECT unnest(range_agg(active_period)) AS r FROM student_enrollments WHERE student_id = $1::uuid) x
		ORDER BY 1`, student)
	if err != nil {
		return t, err
	}
	if t.enrolments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sp span, err error) {
		err = r.Scan(&sp.from, &sp.to)
		return sp, err
	}); err != nil {
		return t, err
	}
	rows, err = db.Query(ctx, `
		SELECT lower(valid_period), upper(valid_period), halfdays_mask::text, middays::text, row_version FROM student_weekly_schedules
		WHERE student_id = $1::uuid ORDER BY 1`, student)
	if err != nil {
		return t, err
	}
	var version int64
	var mask, added string
	var sp span
	_, err = pgx.ForEachRow(rows, []any{&sp.from, &sp.to, &mask, &added, &version}, func() error {
		w, err := parseWeek(mask, added)
		if err != nil {
			return err
		}
		t.rows = append(t.rows, span{from: sp.from, to: sp.to, week: w, start: sp.from})
		t.version = max(t.version, version)
		return nil
	})
	return t, err
}

// enrolment is the enrolment that holds a day.
func (t timetable) enrolment(d time.Time) (span, bool) {
	for _, e := range t.enrolments {
		if !d.Before(e.from) && d.Before(e.to) {
			return e, true
		}
	}
	return span{}, false
}

// from lists the weeks from a day to the end of the enrolment that holds it, the gaps between the rows included; empty when no
// enrolment holds the day.
func (t timetable) from(d time.Time) []span {
	e, ok := t.enrolment(d)
	if !ok {
		return nil
	}
	var out []span
	at, start := d, e.from
	gap := func(to time.Time) {
		if at.Before(to) {
			out = append(out, span{from: at, to: to, week: week{mask: halfdays.All}, unset: true, start: start})
		}
	}
	for _, r := range t.rows {
		if !r.to.After(at) {
			start = later(start, r.to)
			continue
		}
		if !r.from.Before(e.to) {
			break
		}
		gap(r.from)
		cut := r
		cut.from = later(at, r.from)
		out = append(out, cut)
		at, start = r.to, r.to
	}
	gap(e.to)
	return out
}

// start is the first day of the week that holds on d (the row's, or the gap's).
func (t timetable) start(d time.Time) time.Time {
	if list := t.from(d); len(list) > 0 {
		return list[0].start
	}
	return d
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// delta is the change from base to wished, laid over a week: what the request adds and takes away, nothing else. An added midday that the half-days of
// the result cannot have, because one of them is gone or both are there, falls away.
func delta(base, wished, w week) week {
	mask := w.mask&^(base.mask&^wished.mask) | wished.mask&^base.mask
	added := w.added&^(base.added&^wished.added) | wished.added&^base.added
	return week{mask, mask.Keep(added)}
}

// piece is a stretch of the timetable under a change.
type piece struct {
	span
	after     week
	mandatory halfdays.Mask
}

// ruling is what the rows of a decision carry.
type ruling struct {
	minimum   int
	reason    string // "" without a warning
	requestID string
	by        string
	at        time.Time
	version   int64
}

// apply writes the pieces: a row that begins before the first day is split there and keeps its earlier part, a later one gets the new
// week in place, and a gap gets a row. A piece whose week does not change is left alone, so nothing of the history is lost.
func apply(ctx context.Context, tx pgx.Tx, student string, pieces []piece, r ruling) error {
	for _, p := range pieces {
		if p.after == p.week {
			continue
		}
		if !p.unset {
			if p.start.Before(p.from) {
				if _, err := tx.Exec(ctx, `
					UPDATE student_weekly_schedules SET valid_period = daterange(lower(valid_period), $3::date), row_version = $4
					WHERE student_id = $1::uuid AND lower(valid_period) = $2::date`, student, iso(p.start), iso(p.from), r.version); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `
				DELETE FROM student_weekly_schedules WHERE student_id = $1::uuid AND lower(valid_period) = $2::date`, student, iso(p.start)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO student_weekly_schedules (student_id, valid_period, halfdays_mask, min_halfdays, mandatory_mask, override_reason, request_id, decided_by, decided_at, row_version, middays)
			VALUES ($1::uuid, daterange($2::date, $3::date), $4::text::bit(10), $5, $6::text::bit(10), NULLIF($7, ''), NULLIF($8, '')::uuid, NULLIF($9, '')::uuid, $10, $11, $12::text::bit(5))`,
			student, iso(p.from), iso(p.to), p.after.mask.String(), r.minimum, p.mandatory.String(), r.reason, r.requestID, r.by, r.at, r.version, p.after.added.String()); err != nil {
			return err
		}
	}
	return nil
}

// Set writes a student's timetable from a day to the end of her enrolment without a request (the fixtures of the tests). The week keeps the
// school's minimum.
func Set(ctx context.Context, tx pgx.Tx, now time.Time, student string, from time.Time, halfDays halfdays.Mask) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, student); err != nil {
		return err
	}
	set, err := loadRules(ctx, tx, false)
	if err != nil {
		return err
	}
	t, err := loadTimetable(ctx, tx, student)
	if err != nil {
		return err
	}
	var pieces []piece
	for _, sp := range t.from(from) {
		pieces = append(pieces, piece{span: sp, after: week{mask: halfDays}})
	}
	return apply(ctx, tx, student, pieces, ruling{minimum: set.minimum, at: now, version: t.version + 1})
}
