package meals

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// JobSettle runs once a night: it bills the month or quarter that begins, brings the lines of every subscription up to the calendar as it
// is now (holidays added, a student who left), and turns the page of an open kitchen list.
const JobSettle = "meals.settle"

// creditWaived credits the waived meals of a locked student whose day is over, where somebody who pays had to wait for it. Nobody gets a notice:
// whoever may know was told at the waiver, and a guardian whom a pickup restriction names reads it on her page (REQ-CUST-SAFE-012).
func (s *Service) creditWaived(ctx context.Context, tx pgx.Tx, now time.Time, student string, r rules) error {
	rows, err := tx.Query(ctx, `
		UPDATE meal_day_overrides SET waiver_untold = NULL, row_version = row_version + 1
		WHERE student_id = $1::uuid AND waiver_untold IS NOT NULL AND meal_date < $2::date RETURNING meal_date`, student, iso(dayOf(now)))
	if err != nil {
		return err
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return err
	}
	for _, day := range days {
		if _, err := s.settle(ctx, tx, now, student, r, "", day); err != nil {
			return err
		}
		if err := announce(ctx, tx, now, student, day, day); err != nil {
			return err
		}
	}
	return nil
}

// enqueue queues the run of the coming night, once per night.
func (s *Service) enqueue(ctx context.Context, db jobs.DB, now time.Time) error {
	t := dayOf(now).AddDate(0, 0, 1)
	at := time.Date(t.Year(), t.Month(), t.Day(), 0, 5, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: Name, Kind: JobSettle, RunAt: at, IdempotencyKey: JobSettle + ":" + iso(t)})
}

// settleJob is the handler of JobSettle: one transaction per student and per adult, so a command waits for one of them at most.
func (s *Service) settleJob(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := s.enqueue(ctx, s.pool, now); err != nil {
		return jobs.Classify("database", err)
	}
	rows, err := s.pool.Query(ctx, `
		WITH running AS (SELECT coalesce(max(lower(period)), '-infinity') AS day FROM released_years WHERE lower(period) <= $1::date),
		floor AS (SELECT coalesce(max(upper(period)), '-infinity') AS day FROM released_years, running WHERE upper(period) <= running.day)
		SELECT student_id::text FROM meal_subscriptions, floor WHERE last_day IS NULL OR last_day >= floor.day
		UNION SELECT student_id::text FROM meal_day_overrides, floor WHERE extra AND meal_date >= floor.day
		UNION SELECT student_id::text FROM meal_day_overrides WHERE waiver_untold IS NOT NULL ORDER BY 1`, iso(dayOf(now)))
	if err != nil {
		return jobs.Classify("database", err)
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return jobs.Classify("database", err)
	}
	for _, id := range students {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			r, err := readRules(ctx, tx, true)
			if err != nil {
				return err
			}
			if err := lockStudent(ctx, tx, id); err != nil {
				return err
			}
			if err := s.creditWaived(ctx, tx, now, id, r); err != nil {
				return err
			}
			return s.settleStudent(ctx, tx, now, id, r, "")
		}); err != nil {
			return jobs.Classify("database", err)
		}
	}
	adults, err := adultsToSettle(ctx, s.pool, dayOf(now))
	if err != nil {
		return jobs.Classify("database", err)
	}
	for _, w := range adults {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			r, err := readRules(ctx, tx, true)
			if err != nil {
				return err
			}
			return s.settlePerson(ctx, tx, now, w, r)
		}); err != nil {
			return jobs.Classify("database", err)
		}
	}
	// A new day: a kitchen list that stays open over night shows it.
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return announceKitchen(ctx, tx, now, dayOf(now), dayOf(now)) }); err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// settleStudent brings a locked student to the calendar as it is now and announces it when a line changed. A single meal on a day without lunch
// costs nothing and stays: it is a meal again when the calendar is corrected.
func (s *Service) settleStudent(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string) error {
	if err := follow(ctx, tx, now, studentID, r); err != nil {
		return err
	}
	moved, err := s.absences.follow(ctx, tx, now, studentID, r, actor)
	if err != nil {
		return err
	}
	changed, err := settle(ctx, tx, now, studentID, r, actor, time.Time{})
	if err != nil || (!changed && !moved) {
		return err
	}
	var silent []string
	if !changed {
		// Only an absence moved: not for whom it must not reach.
		if silent, err = unaware(ctx, tx, now, studentID, dayOf(now), dayOf(now).AddDate(1, 0, 0)); err != nil {
			return err
		}
	}
	return announce(ctx, tx, now, studentID, dayOf(now), time.Time{}, silent...)
}
