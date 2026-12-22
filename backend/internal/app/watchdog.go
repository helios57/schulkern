package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The watchdog (REQ-TECH-OPS-005, OPERATIONS-AND-DEPLOYMENT §5.4): a job that runs every hour on
// one instance (the job queue claims it once) and emails the operator (SCHULKERN_OPERATOR_EMAIL).
// Slice K8 checks the age of the newest backup; the other alerts arrive with their slices. The
// mails are plain English text for the operator and name no person.
const (
	JobWatchdog          = "ops.watchdog"
	JobBackupAgeAlert    = "ops.backup_age_alert"
	JobRestoreTestReport = "ops.restore_test_report"
	JobLogCheckAlert     = "ops.access_log_check_alert"

	// MaxBackupAge is the age of the newest successful backup after which the operator is alerted.
	MaxBackupAge = 26 * time.Hour
	// WatchdogInterval is the pause between two looks of the watchdog.
	WatchdogInterval = time.Hour
)

type watchdog struct {
	pool     *pgxpool.Pool
	clock    clock.Clock
	log      *slog.Logger
	mailer   notify.Mailer
	operator string // empty: no alert mail (development)
	wake     func()
}

func (w *watchdog) register(r *jobs.Runner) {
	r.Register(JobWatchdog, w.look)
	r.Register(JobBackupAgeAlert, w.backupAgeAlert)
	r.Register(JobRestoreTestReport, w.restoreTestReport)
	r.Register(JobLogCheckAlert, w.logCheckAlert)
}

// slotKey names the watchdog run of the hour of t, so that every instance enqueues the same one.
func slotKey(t time.Time) string {
	return JobWatchdog + ":" + t.UTC().Truncate(WatchdogInterval).Format("2006-01-02T15")
}

// start enqueues the run of the current hour; a run that already happened in this hour is not
// repeated, and the chain goes on from there.
func (w *watchdog) start(ctx context.Context) error {
	now := w.clock.Now()
	if err := jobs.Enqueue(ctx, w.pool, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobWatchdog, IdempotencyKey: slotKey(now)}); err != nil {
		return err
	}
	w.wake()
	return nil
}

// lastBackup returns the end of the newest successful backup, or the start of the installation
// (its first migration) when there is none, and a key that names that state.
func lastBackup(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (since time.Time, key string, err error) {
	var id string
	err = db.QueryRow(ctx, `SELECT run_id::text, finished_at FROM backup_runs WHERE kind = 'BACKUP' AND ok ORDER BY finished_at DESC LIMIT 1`).Scan(&id, &since)
	if errors.Is(err, pgx.ErrNoRows) {
		err = db.QueryRow(ctx, `SELECT min(applied_at) FROM schema_migrations`).Scan(&since)
		return since, "none", err
	}
	return since, id, err
}

// look is one run: it checks, queues an alert when one is due (once per state: the key) and
// queues the next run.
func (w *watchdog) look(ctx context.Context, _ jobs.Job) error {
	now := w.clock.Now()
	since, key, err := lastBackup(ctx, w.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	checked, err := w.lastLogCheck(ctx, now)
	if err != nil {
		return jobs.Classify("database", err)
	}
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if now.Sub(checked) > accesslog.MaxAge {
			if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobLogCheckAlert, IdempotencyKey: JobLogCheckAlert + ":" + now.UTC().Format(time.DateOnly)}); err != nil {
				return err
			}
		}
		if now.Sub(since) > MaxBackupAge {
			if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobBackupAgeAlert, IdempotencyKey: JobBackupAgeAlert + ":" + key}); err != nil {
				return err
			}
		}
		next := now.Truncate(WatchdogInterval).Add(WatchdogInterval)
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobWatchdog, RunAt: next, IdempotencyKey: slotKey(next)})
	})
}

// backupAgeAlert mails the operator, unless a backup has succeeded since the alert was queued.
func (w *watchdog) backupAgeAlert(ctx context.Context, _ jobs.Job) error {
	now := w.clock.Now()
	since, key, err := lastBackup(ctx, w.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	if now.Sub(since) <= MaxBackupAge {
		return nil
	}
	last := "no backup has been recorded since the installation started " + since.In(clock.Zurich).Format("2006-01-02 15:04 MST")
	if key != "none" {
		last = "the newest successful backup finished " + since.In(clock.Zurich).Format("2006-01-02 15:04 MST")
	}
	return w.send(ctx, "Schulkern alert: no backup for more than 26 hours",
		fmt.Sprintf("The backups of this installation are overdue: %s, %s ago.\n\n"+
			"Check the backup CronJobs and the backup volume (OPERATIONS-AND-DEPLOYMENT §5). Earlier backups are kept.\n"+
			"This alert is sent once; the next one follows if the next backup is overdue again.\n",
			last, now.Sub(since).Round(time.Minute)))
}

// lastLogCheck is when the access log was checked last, or the start of the installation when it never was; now for an installation without the log, which has
// nothing to check (one that lost it has an alarm of its own).
func (w *watchdog) lastLogCheck(ctx context.Context, now time.Time) (time.Time, error) {
	check, ok, err := accesslog.LatestCheck(ctx, w.pool, now)
	if ok || err != nil {
		return check.At, err
	}
	if ok, err = accesslog.Installed(ctx, w.pool); !ok || err != nil {
		return now, err
	}
	var since time.Time
	err = w.pool.QueryRow(ctx, `SELECT min(applied_at) FROM schema_migrations`).Scan(&since)
	return since, err
}

// logCheckAlert mails the operator that the check of the access log does not run, unless it did since the alert was queued.
func (w *watchdog) logCheckAlert(ctx context.Context, _ jobs.Job) error {
	now := w.clock.Now()
	checked, err := w.lastLogCheck(ctx, now)
	if err != nil {
		return jobs.Classify("database", err)
	}
	if now.Sub(checked) <= accesslog.MaxAge {
		return nil
	}
	return w.send(ctx, "Schulkern alert: the access log was not checked for more than 26 hours",
		"The hash chain of the access log was not checked since "+checked.In(clock.Zurich).Format("2006-01-02 15:04 MST")+".\n\n"+
			"Look for a dead job "+JobLogCheck+" in the log of the app and run `schulkern check-access-log` (OPERATIONS-AND-DEPLOYMENT §5.4).\n")
}

// restoreTestReport mails the result of every restore test that has not been reported.
func (w *watchdog) restoreTestReport(ctx context.Context, _ jobs.Job) error {
	rows, err := w.pool.Query(ctx, `
		SELECT run_id::text, name, ok, coalesce(error_class, ''), finished_at - started_at, coalesce(tables, 0), coalesce(row_count, 0), coalesce(blobs, 0), coalesce(log_result, 'the access log: not recorded')
		FROM backup_runs WHERE kind = 'RESTORE_TEST' AND reported_at IS NULL ORDER BY finished_at`)
	if err != nil {
		return jobs.Classify("database", err)
	}
	type run struct {
		id, name, class string
		log             string
		ok              bool
		took            time.Duration
		tables, blobs   int
		rows            int64
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (run, error) {
		var x run
		err := r.Scan(&x.id, &x.name, &x.ok, &x.class, &x.took, &x.tables, &x.rows, &x.blobs, &x.log)
		return x, err
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	for _, x := range found {
		subject := "Schulkern restore test: passed"
		body := fmt.Sprintf("The weekly restore test restored the backup %s into a scratch database in %s (limit 30 minutes).\n"+
			"Row counts match (%d tables, %d rows); blob hashes match (%d blobs); %s.\n",
			x.name, x.took.Round(time.Second), x.tables, x.rows, x.blobs, x.log)
		if !x.ok {
			subject = "Schulkern restore test: failed"
			body = fmt.Sprintf("The weekly restore test failed after %s (class: %s, backup: %q).\n"+
				"See the log of the restore-test Job and OPERATIONS-AND-DEPLOYMENT §5.\n", x.took.Round(time.Second), x.class, x.name)
		}
		if err := w.send(ctx, subject, body); err != nil {
			return err
		}
		if _, err := w.pool.Exec(ctx, `UPDATE backup_runs SET reported_at = $2 WHERE run_id = $1::uuid`, x.id, w.clock.Now()); err != nil {
			return jobs.Classify("database", err)
		}
	}
	return nil
}

func (w *watchdog) send(ctx context.Context, subject, text string) error {
	if w.operator == "" {
		w.log.Warn("watchdog: no SCHULKERN_OPERATOR_EMAIL, the operator mail is not sent", "subject", subject)
		return nil
	}
	return w.mailer.Send(ctx, notify.Message{To: []string{w.operator}, Subject: subject, Text: text})
}
