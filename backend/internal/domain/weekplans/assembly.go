package weekplans

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// keepYears reads how many years the plans stay after a child has left, and the version.
func keepYears(ctx context.Context, db command.Querier) (years int, version int64, err error) {
	if err = db.QueryRow(ctx, `SELECT keep_years, row_version FROM week_plan_settings`).Scan(&years, &version); err != nil {
		err = fmt.Errorf("weekplans: reading how long the plans stay: %w", err)
	}
	return years, version, err
}

// Maintain deletes the week plans of the children who left longer ago than the school keeps them, with everything in them, and the pictures that no task and no
// collection has any more. It is the feature's nightly maintenance, whether the feature is on or off. One child is one transaction, so a run that is interrupted
// goes on the next night. Only who has left for certain counts (attending.At): between two school years nothing runs out.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	fail := func(err error) error { return fmt.Errorf("weekplans: maintenance: %w", err) }
	years, _, err := keepYears(ctx, pool)
	if err != nil {
		return err
	}
	today := command.Today(now)
	_, left, err := attending.At(ctx, pool, today)
	if err != nil {
		return fail(err)
	}
	var due []string
	for id, x := range left {
		if !goneOn(x.Last, years).After(today) {
			due = append(due, id)
		}
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT student_id::text FROM week_plans WHERE student_id = ANY($1::uuid[]) ORDER BY 1`, due)
	if err != nil {
		return fail(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fail(err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			// The tasks first: they name the areas, which go with the plans.
			if _, err := tx.Exec(ctx, `DELETE FROM week_plan_tasks WHERE plan_id IN (SELECT plan_id FROM week_plans WHERE student_id = $1::uuid)`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM week_plans WHERE student_id = $1::uuid`, id)
			return err
		}); err != nil {
			return fail(err)
		}
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return forgetPictures(ctx, tx, now) }); err != nil {
		return fail(err)
	}
	return nil
}

// forgetPictures removes the pictures that nothing has any more. They are held before it looks a second time: a save that takes one meanwhile holds it too.
func forgetPictures(ctx context.Context, tx pgx.Tx, now time.Time) error {
	const unused = `NOT x.school AND x.uploaded_at <= $1 AND NOT EXISTS (SELECT 1 FROM week_plan_tasks t WHERE t.picture_id = x.picture_id)`
	before := now.Add(-waitingFor)
	rows, err := tx.Query(ctx, `SELECT x.picture_id::text FROM week_plan_pictures x WHERE `+unused+` ORDER BY 1 FOR UPDATE SKIP LOCKED`, before)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return err
	}
	if rows, err = tx.Query(ctx, `DELETE FROM week_plan_pictures x WHERE `+unused+` AND x.picture_id = ANY($2::uuid[]) RETURNING x.file_sha256`, before, ids); err != nil {
		return err
	}
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	return blob.MarkUnused(ctx, tx, now, files)
}

// NewService returns the service. hooks may be nil: no child has a goal then.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *people.Hooks, blobs *blob.Store) *Service {
	return &Service{run: command.Runner{Feature: Name, Pool: pool, Clock: c, Log: log}, keys: keys, people: hooks, blobs: blobs, printing: make(chan struct{}, 1), sendWithin: sendWithin}
}

// Settings returns the service of the settings.
func (s *Service) Settings() *Settings { return &Settings{run: s.run} }
