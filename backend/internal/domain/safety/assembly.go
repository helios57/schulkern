package safety

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// NewAttendance returns the service.
func NewAttendance(run command.Runner, o *onsite.Hooks, d *duty.Hooks) *Attendance {
	return &Attendance{run: run, onsite: o, duty: d}
}

// NewMissing returns the service.
func NewMissing(run command.Runner) *Missing { return &Missing{run: run, presence: &presence.Hooks{}} }

// WithPresence says of whom to ask who is absent.
func (s *Missing) WithPresence(h *presence.Hooks) *Missing {
	s.presence = h
	return s
}

func readCases(ctx context.Context, db command.Querier, where string, args ...any) ([]*missingCase, error) {
	rows, err := db.Query(ctx, cases+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*missingCase, error) {
		c := &missingCase{}
		return c, r.Scan(&c.id, &c.student, &c.first, &c.last, &c.class, &c.event, &c.site, &c.drill, &c.opened, &c.openedBy, &c.openedByName, &c.told, &c.office, &c.waitSince,
			&c.parentsTold, &c.parentsToldBy, &c.parentsTried, &c.parentsMissed, &c.police, &c.policeOff, &c.policeBy, &c.seenState, &c.seenBy, &c.seenAt, &c.seenReceived, &c.closed, &c.closedBy, &c.outcome, &c.outcomeName,
			&c.version, &c.coachID, &c.coachName, &c.source, &c.roll, &c.level, &c.lastSeen, &c.half, &c.windowEnds, &c.escalated, &c.taken, &c.takenBy, &c.outcomeNote, &c.policeByID,
			&c.since, &c.found, &c.outcomeUser, &c.seenHere)
	})
}

// NewRollCalls returns the service; keys open the important information of a child.
func NewRollCalls(run command.Runner, o *onsite.Hooks, d *duty.Hooks, keys *crypto.Keys) *RollCalls {
	return &RollCalls{run: run, onsite: o, duty: d, keys: keys}
}

// oneByOne lets everything that writes a statement about a child, a case or a look at a list come one after the other: replay reads the whole day of a child, on the
// lists of both half-days and of every site, and her cases of the days before. Whoever writes takes it before he reads what he decides from.
func oneByOne(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('safety.roll_calls'))`)
	return err
}

// closeLeft closes the cases of children who are not at the school any more: nobody looks for them here.
func closeLeft(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	list, err := readCases(ctx, tx, `WHERE m.closed_at IS NULL ORDER BY m.opened_at, m.case_id FOR UPDATE OF m`)
	if err != nil || len(list) == 0 {
		return err
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.student
	}
	_, left, err := attending.At(ctx, tx, command.Today(now), ids...)
	if err != nil {
		return err
	}
	for _, c := range list {
		if _, ok := left[c.student]; !ok || c.policeKnows() {
			continue
		}
		if err := endQuietly(ctx, tx, now, c, outcomeLeft); err != nil {
			return err
		}
	}
	return nil
}

// planDues queues the deadlines of today that are not over long ago: each time of day once, whichever levels have it.
func planDues(ctx context.Context, tx pgx.Tx, now time.Time, r rollRules) error {
	today := command.Today(now)
	open, err := presence.SchoolDays(ctx, tx, today, today)
	if err != nil || len(open) == 0 {
		return err
	}
	// The afternoon takes over what the morning left, on every list.
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return err
	}
	begins, _ := times.Window(settings.Afternoon)
	noon, err := atClock(today, shift(begins, grace))
	if err != nil {
		return err
	}
	if now.Sub(noon) <= time.Hour {
		if err := (rollDue{Day: command.ISO(today), Half: settings.Afternoon, What: dueDoubt}).queue(ctx, tx, now, noon); err != nil {
			return err
		}
	}
	rules := []rollRule{r.school}
	for _, x := range r.own {
		rules = append(rules, x)
	}
	for _, x := range rules {
		for _, half := range []settings.Part{settings.Morning, settings.Afternoon} {
			if x.due(half) == "" {
				continue
			}
			at, err := atClock(today, x.due(half))
			if err != nil {
				return err
			}
			// After a stop of the server a deadline of the last hour still counts.
			if now.Sub(at) > time.Hour {
				continue
			}
			if err := (rollDue{Day: command.ISO(today), Half: half, Due: x.due(half), What: dueFirst}).queue(ctx, tx, now, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func rollDay(ctx context.Context, db jobs.DB, now, day time.Time) error {
	at := time.Date(day.Year(), day.Month(), day.Day(), 0, 5, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: Name, Kind: JobRollDay, RunAt: at, IdempotencyKey: JobRollDay + ":" + command.ISO(day)})
}

// PlanDay is the job of a new day.
func (s *RollCalls) PlanDay(ctx context.Context, _ jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		if err := rollDay(ctx, tx, now, command.Today(now).AddDate(0, 0, 1)); err != nil {
			return err
		}
		if err := closeLeft(ctx, tx, now); err != nil {
			return err
		}
		r, err := readRollRules(ctx, tx, "")
		if err != nil {
			return err
		}
		return planDues(ctx, tx, now, r)
	}))
}

func readRollRules(ctx context.Context, db command.Querier, lock string) (rollRules, error) {
	r := rollRules{own: map[[2]string]rollRule{}}
	var minutes int
	if err := db.QueryRow(ctx, `SELECT window_minutes::int, tells_info_only, late_count::int, late_weeks::int, row_version FROM roll_call_settings`+lock).
		Scan(&minutes, &r.infoOnly, &r.lateCount, &r.lateWeeks, &r.version); err != nil {
		return r, err
	}
	r.window = time.Duration(minutes) * time.Minute
	rows, err := db.Query(ctx, `SELECT school, coalesce(site_id::text, ''), coalesce(level_id::text, ''), ticking, parents_wait, morning_due, afternoon_due FROM roll_call_rules`)
	if err != nil {
		return r, err
	}
	var school bool
	var site, level string
	var x rollRule
	_, err = pgx.ForEachRow(rows, []any{&school, &site, &level, &x.Ticking, &x.Wait, &x.Morning, &x.Afternoon}, func() error {
		if school {
			r.school = x
		} else {
			r.own[[2]string{site, level}] = x
		}
		return nil
	})
	return r, err
}

// NewTemplates returns the service.
func NewTemplates(run command.Runner) *Templates { return &Templates{run: run} }
