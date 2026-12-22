package accesslog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/alerts"
)

// MaxAge is how old the latest check may be: a check that does not run is as bad as a broken chain.
const MaxAge = 26 * time.Hour

// Stored is a check that is kept: the DPO's page shows the latest.
type Stored struct {
	Check
	At time.Time
	// NoSchema says that the schema audit was gone.
	NoSchema bool
	// AlertedTo are the recipients of the email about what this check found (an account's ID or alerts.Operator), AlertedAt when the last one of them got it, zero
	// before.
	AlertedTo []string
	AlertedAt time.Time
	// Backup is the newest kept backup from before the last check that found nothing, BackupAt when it ended; "" without a problem or for none.
	Backup   string
	BackupAt time.Time
}

// Overdue reports whether the check is too old to say anything about now.
func (s Stored) Overdue(now time.Time) bool { return now.Sub(s.At) > MaxAge }

// CheckDB is a transaction, a connection or a pool.
type CheckDB interface {
	Execer
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// RunCheck checks the whole chain now and keeps the result; older ones go with the retention of the log. A break raises the alarm in the same transaction, once
// a day until everybody got it. Who got the email about the same breaks before is carried over. An end of the chain that a check or a backup saw since the last
// incident and that does not stand in the log any more is a break too, until the operator closes it: an older log stands there.
func RunCheck(ctx context.Context, tx CheckDB, now time.Time) (Stored, error) {
	k, err := seenUpTo(ctx, tx, now)
	if err != nil {
		return Stored{}, err
	}
	c, err := verify(ctx, tx, k)
	if err != nil {
		return Stored{}, err
	}
	return keep(ctx, tx, Stored{Check: c, At: now})
}

// KeepMissing stores that the schema audit is gone, which is an alarm of its own.
func KeepMissing(ctx context.Context, tx CheckDB, now time.Time) (Stored, error) {
	k, err := seenUpTo(ctx, tx, now)
	if err != nil {
		return Stored{}, err
	}
	no, incidents := k.highest()
	return keep(ctx, tx, Stored{Check: Check{LastNo: no, Incidents: incidents}, At: now, NoSchema: true})
}

func keep(ctx context.Context, tx CheckDB, s Stored) (Stored, error) {
	last, ok, err := LatestCheck(ctx, tx, s.At)
	if err != nil {
		return Stored{}, err
	}
	if ok && last.episode() == s.episode() {
		s.AlertedTo, s.AlertedAt = last.AlertedTo, last.AlertedAt
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO access_log_checks (at, entries, last_no, last_hash, changed, missing, incidents, lost_incidents, no_schema, alerted_to, alerted_at)
		VALUES ($1, $2, $3, $4, coalesce($5::bigint[], '{}'), coalesce($6::bigint[], '{}'), $7, $8, $9, coalesce($10::text[], '{}'), $11)`,
		s.At, s.Entries, s.LastNo, s.LastHash, s.Changed, s.Missing, s.Incidents, s.LostIncidents, s.NoSchema, s.AlertedTo, instant(s.AlertedAt)); err != nil {
		return Stored{}, fmt.Errorf("accesslog: keeping the check: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM access_log_checks WHERE at < $1`, s.At.AddDate(-RetentionYears, 0, 0)); err != nil {
		return Stored{}, fmt.Errorf("accesslog: keeping the check: %w", err)
	}
	if a := (alerts.Alarm{Kind: alerts.ChainBroken, Episode: s.episode()}); s.NoSchema || !s.Valid() {
		a.Entry, _ = s.First()
		if s.NoSchema {
			a.Kind, a.Entry = alerts.LogMissing, s.LastNo
		}
		if err := alerts.Raise(ctx, tx, s.At, a); err != nil {
			return Stored{}, fmt.Errorf("accesslog: raising the alarm: %w", err)
		}
	}
	return s, s.findBackup(ctx, tx)
}

// episode names what this check found: the same breaks before and after a settlement are two.
func (s Stored) episode() string {
	sum := sha256.Sum256(fmt.Append(nil, s.Broken(), s.Incidents, s.LostIncidents, s.NoSchema))
	return hex.EncodeToString(sum[:8])
}

func instant(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// LatestCheck returns the latest check up to now; ok is false when there is none. The checks stand in a table of the app, so one that claims to be from the
// future counts as none.
func LatestCheck(ctx context.Context, db Execer, now time.Time) (s Stored, ok bool, err error) {
	var alerted *time.Time
	err = db.QueryRow(ctx, `SELECT at, entries, last_no, last_hash, changed, missing, incidents, lost_incidents, no_schema, alerted_to, alerted_at
		FROM access_log_checks WHERE at <= $1 ORDER BY at DESC, check_id DESC LIMIT 1`, now).
		Scan(&s.At, &s.Entries, &s.LastNo, &s.LastHash, &s.Changed, &s.Missing, &s.Incidents, &s.LostIncidents, &s.NoSchema, &s.AlertedTo, &alerted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Stored{}, false, nil
	}
	if err != nil {
		return Stored{}, false, fmt.Errorf("accesslog: reading the latest check: %w", err)
	}
	if alerted != nil {
		s.AlertedAt = *alerted
	}
	return s, true, s.findBackup(ctx, db)
}

// findBackup looks for the newest backup that is still kept, holds the log and was made before the last check that found nothing. The rule is the same whatever
// happened to the log.
func (s *Stored) findBackup(ctx context.Context, db Execer) error {
	if s.Valid() && !s.NoSchema {
		return nil
	}
	err := db.QueryRow(ctx, `
		SELECT name, finished_at FROM backup_runs
		WHERE kind = 'BACKUP' AND ok AND removed_at IS NULL AND log_head IS NOT NULL
		  AND finished_at <= (SELECT max(at) FROM access_log_checks WHERE at <= $1 AND NOT no_schema AND lost_incidents = 0 AND cardinality(changed || missing) = 0)
		ORDER BY finished_at DESC LIMIT 1`, s.At).Scan(&s.Backup, &s.BackupAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("accesslog: looking for the backup: %w", err)
	}
	return nil
}

// MarkAlerted notes that a recipient got the email about the latest check; with the last of all the alarm has arrived.
func MarkAlerted(ctx context.Context, db CheckDB, now time.Time, recipient string, all []string) error {
	if _, err := db.Exec(ctx, `
		UPDATE access_log_checks SET alerted_to = array_append(array_remove(alerted_to, $1), $1),
		       alerted_at = CASE WHEN $2::text[] <@ array_append(alerted_to, $1) THEN coalesce(alerted_at, $3) END
		WHERE check_id = (SELECT check_id FROM access_log_checks WHERE at <= $3 ORDER BY at DESC, check_id DESC LIMIT 1)`, recipient, all, now); err != nil {
		return fmt.Errorf("accesslog: noting the alert: %w", err)
	}
	return nil
}
