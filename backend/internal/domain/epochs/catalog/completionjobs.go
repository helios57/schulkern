package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The jobs after an epoch (slice 2F.10; REQ-CUST-ACAD-018; UJ-16.S52, UJ-15.E32): three reminders of the completions that are
// open, and the notice on the first day of the next epoch. "Next" is the epoch that begins next, also the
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

// The days of the three reminders (head of the partner school, 2026-12-18): so many after the closing week, after the first one and before the next epoch.
const (
	firstReminderDays  = 7
	secondReminderDays = 14
	thirdReminderDays  = 7
)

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

// CompletionJobsOf reads what CompletionJobs needs.
func CompletionJobsOf(ctx context.Context, db DB, e Epoch) (map[string]time.Time, error) {
	next, ok, err := NextEpoch(ctx, db, e)
	if err != nil {
		return nil, err
	}
	return CompletionJobs(e, next, ok), nil
}
