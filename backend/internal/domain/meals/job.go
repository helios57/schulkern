package meals

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// JobSettle runs once a night: it bills the month or quarter that begins, brings the lines of every subscription up to the calendar as it
// is now (holidays added, a student who left), and turns the page of an open kitchen list.
const JobSettle = "meals.settle"

// JobWaived credits a waived meal when its day is over, where somebody who pays had to wait for it, and tells them.
const JobWaived = "meals.waived"

func (s *Service) creditLater(ctx context.Context, tx pgx.Tx, now time.Time, overrideID string, day time.Time) error {
	payload, err := proto.Marshal(wrapperspb.String(overrideID))
	if err != nil {
		return err
	}
	t := day.AddDate(0, 0, 1)
	at := time.Date(t.Year(), t.Month(), t.Day(), 0, 5, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobWaived, RunAt: at, Payload: payload, IdempotencyKey: JobWaived + ":" + overrideID})
}

func (s *Service) waivedJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil {
		return jobs.Classify("payload", err)
	}
	now := s.clock.Now()
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		var student, message string
		var day time.Time
		var untold []string
		err = tx.QueryRow(ctx, `SELECT student_id::text, meal_date, waiver_untold::text[], coalesce(waiver_message, '') FROM meal_day_overrides WHERE override_id = $1::uuid AND waiver_untold IS NOT NULL`,
			id.Value).Scan(&student, &day, &untold, &message)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // done before, or the meal is gone
		}
		if err != nil {
			return err
		}
		if err := lockStudent(ctx, tx, student); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meal_day_overrides SET waiver_untold = NULL, waiver_message = NULL, row_version = row_version + 1 WHERE override_id = $1::uuid`, id.Value); err != nil {
			return err
		}
		if _, err := s.settle(ctx, tx, now, student, r, "", day); err != nil {
			return err
		}
		booking, billing, err := guardians(ctx, tx, student, dayOf(now))
		if err != nil {
			return err
		}
		told := slices.DeleteFunc(append(ids(booking), ids(billing)...), func(g string) bool { return slices.Contains(untold, g) })
		if err := tell(ctx, tx, now, "", student, KindWaived, notify.Params{After: iso(day), Message: message}, true, told...); err != nil {
			return err
		}
		return announce(ctx, tx, now, student, day, day)
	}))
}

// enqueue queues the run of the coming night, once per night.
func (s *Service) enqueue(ctx context.Context, db jobs.DB, now time.Time) error {
	t := dayOf(now).AddDate(0, 0, 1)
	at := time.Date(t.Year(), t.Month(), t.Day(), 0, 5, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: Name, Kind: JobSettle, RunAt: at, IdempotencyKey: JobSettle + ":" + iso(t)})
}

// settleJob is the handler of JobSettle: one transaction per student, so a command waits for one student at most.
func (s *Service) settleJob(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := s.enqueue(ctx, s.pool, now); err != nil {
		return jobs.Classify("database", err)
	}
	rows, err := s.pool.Query(ctx, `
		WITH running AS (SELECT coalesce(max(lower(period)), '-infinity') AS day FROM academic_years WHERE lower(period) <= $1::date),
		floor AS (SELECT coalesce(max(upper(period)), '-infinity') AS day FROM academic_years, running WHERE upper(period) <= running.day)
		SELECT student_id::text FROM meal_subscriptions, floor WHERE last_day IS NULL OR last_day >= floor.day
		UNION SELECT student_id::text FROM meal_day_overrides, floor WHERE extra AND meal_date >= floor.day ORDER BY 1`, iso(dayOf(now)))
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
			return s.settleStudent(ctx, tx, now, id, r, "")
		}); err != nil {
			return jobs.Classify("database", err)
		}
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := s.settleStaff(ctx, tx, now, r); err != nil {
			return err
		}
		// A new day: a kitchen list that stays open over night shows it.
		return announceKitchen(ctx, tx, now, dayOf(now), dayOf(now))
	}); err != nil {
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
