package catalog

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// The jobs after an epoch (slice 2F.10; REQ-CUST-ACAD-018; UJ-16.S52, UJ-15.E32): up to three reminders of the completions that are
// open, on days the school sets, and the notice on the first day of the next epoch. "Next" is the epoch that begins next, also the
// first one of the next school year; the third reminder and the notice wait until it is saved.

// The kinds of the jobs. Their payload is that of JobEnrolmentOpen (the epoch ID and the instant), so a job for a day that moved since
// is recognised and does nothing.
const (
	JobCompletionReminder1 = "epochs.completion_reminder_1"
	JobCompletionReminder2 = "epochs.completion_reminder_2"
	JobCompletionReminder3 = "epochs.completion_reminder_3"
	JobCompletionNotice    = "epochs.completion_notice"
	// JobCompletionsBackfill queues the jobs above once for the epochs that existed before them.
	JobCompletionsBackfill = "epochs.completions_backfill"
)

// CompletionReminders is the school's setting of the reminders: how many there are (the first ones count), the days after the closing
// week, the days after the first reminder and the days before the next epoch.
type CompletionReminders struct {
	Count, First, Second, Third int
	// Version is that of the saved setting, 0 for none.
	Version int64
}

// DefaultCompletionReminders hold for a school that set none.
var DefaultCompletionReminders = CompletionReminders{Count: 3, First: 7, Second: 14, Third: 7}

// ReadCompletionReminders reads the reminders that hold.
func ReadCompletionReminders(ctx context.Context, db Reader) (CompletionReminders, error) {
	r := DefaultCompletionReminders
	err := db.QueryRow(ctx, `SELECT count, first_days, second_days, third_days, row_version FROM completion_reminder_settings`).
		Scan(&r.Count, &r.First, &r.Second, &r.Third, &r.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return r, fmt.Errorf("epochs: reading the completion reminders: %w", err)
	}
	return r, nil
}

// NextEpoch is the epoch that begins next after e, in any school year; ok is false while none is saved. For a student or a guardian an epoch of a year
// nobody has released is none (as in Find).
func NextEpoch(ctx context.Context, db DB, e Epoch) (next Epoch, ok bool, err error) {
	next, err = scanEpoch(db.QueryRow(ctx, selectEpoch+` WHERE lower(active_period) > $1::date AND ($2 OR year_released(academic_year_id)) ORDER BY lower(active_period), number LIMIT 1`,
		e.First.Format(time.DateOnly), StaffReads(ctx)))
	if errors.Is(err, pgx.ErrNoRows) {
		return Epoch{}, false, nil
	}
	if err != nil {
		return Epoch{}, false, fmt.Errorf("epochs: reading the next epoch: %w", err)
	}
	return next, true, nil
}

// StartOf is the start (Europe/Zurich) of the day n days after d.
func StartOf(d time.Time, n int) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day()+n, 0, 0, 0, 0, clock.Zurich)
}

// CompletionJobs are the instants of the jobs after an epoch by their kind; a job that does not take place is missing.
func CompletionJobs(e Epoch, next Epoch, hasNext bool, r CompletionReminders) map[string]time.Time {
	out := map[string]time.Time{}
	if r.Count >= 1 {
		out[JobCompletionReminder1] = StartOf(e.ClosingLast, r.First)
	}
	if r.Count >= 2 {
		out[JobCompletionReminder2] = StartOf(e.ClosingLast, r.First+r.Second)
	}
	if hasNext {
		if r.Count >= 3 {
			out[JobCompletionReminder3] = StartOf(next.First, -r.Third)
		}
		out[JobCompletionNotice] = StartOf(next.First, 0)
	}
	return out
}

// CompletionJobsOf reads what CompletionJobs needs.
func CompletionJobsOf(ctx context.Context, db DB, e Epoch) (map[string]time.Time, error) {
	r, err := ReadCompletionReminders(ctx, db)
	if err != nil {
		return nil, err
	}
	next, ok, err := NextEpoch(ctx, db, e)
	if err != nil {
		return nil, err
	}
	return CompletionJobs(e, next, ok, r), nil
}

// CompletionPayload is the payload of a job after an epoch: the epoch and the instant it is for (OpenPayload reads it).
func CompletionPayload(epochID string, due time.Time) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	return protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), uint64(due.Unix()))
}

// ScheduleCompletionJobs queues the jobs after every epoch for the days that hold now, each once per epoch and instant and never for an
// instant that has passed, except the notice of the epoch before begun ("" for none): an epoch that got a first day which is not in the
// future any more, on whose first day nobody could be told. Saving an epoch moves its own days and those of the epoch before it, and a change of the school's setting
// moves all, so each of them calls it; a job queued for an earlier day finds its day moved and does nothing.
func ScheduleCompletionJobs(ctx context.Context, db DB, now time.Time, begun string) error {
	all, err := everyEpoch(ctx, db)
	if err != nil {
		return err
	}
	r, err := ReadCompletionReminders(ctx, db)
	if err != nil {
		return err
	}
	for i, e := range all {
		var next Epoch
		hasNext := false
		for _, n := range all[i+1:] {
			if n.First.After(e.First) {
				next, hasNext = n, true
				break
			}
		}
		at := CompletionJobs(e, next, hasNext, r)
		for _, kind := range []string{JobCompletionReminder1, JobCompletionReminder2, JobCompletionReminder3, JobCompletionNotice} {
			due, ok := at[kind]
			late := kind == JobCompletionNotice && begun != "" && next.ID == begun
			if !ok || (!due.After(now) && !late) {
				continue
			}
			if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: kind, Payload: CompletionPayload(e.ID, due), RunAt: due,
				IdempotencyKey: kind + ":" + e.ID + ":" + strconv.FormatInt(due.Unix(), 10)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnqueueCompletionsBackfill queues the backfill once (a start of the feature asks for it each time, the key makes it one job).
func EnqueueCompletionsBackfill(ctx context.Context, db jobs.DB, now time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobCompletionsBackfill, IdempotencyKey: JobCompletionsBackfill + ":v1"})
}
