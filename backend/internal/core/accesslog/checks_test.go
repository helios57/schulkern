package accesslog_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func alarms(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(context.Background(), `SELECT coalesce(string_agg(split_part(convert_from(payload, 'UTF8'), E'\n', 1) || ' ' || split_part(convert_from(payload, 'UTF8'), E'\n', 2), ', ' ORDER BY created_at, payload), '') FROM background_jobs WHERE kind = $1`,
		alerts.Job).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A break is raised every day until everybody got the email; the page names the newest kept backup from before the last check that found nothing.
func TestRunCheck_theAlarmAndTheBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	backup := func(name string, at time.Time, head int64) {
		t.Helper()
		change(t, pool, `INSERT INTO backup_runs (kind, name, started_at, finished_at, ok, log_head, log_hash, log_incidents)
			SELECT 'BACKUP', $1, $2, $2, true, entry_no, entry_hash, 0 FROM audit.entries WHERE entry_no = $3`, name, at, head)
	}
	add(t, pool, card(now, leo))
	change(t, pool, `INSERT INTO access_log_checks (at, entries, last_no) VALUES ($1, 1, 0)`, now.AddDate(-accesslog.RetentionYears, 0, -1))
	backup("20270111T070000", now.Add(-time.Hour), 1)
	add(t, pool, card(now, nora))
	backup("20270111T080000", now, 2)
	backup("20270111T090000", now.Add(time.Hour), 2)
	backup("20270111T100000", now.Add(2*time.Hour), 2)
	change(t, pool, `UPDATE backup_runs SET removed_at = $1 WHERE name = '20270111T080000'`, now)
	run := func(at time.Time) accesslog.Stored {
		t.Helper()
		s, err := accesslog.RunCheck(ctx, pool, at)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if _, ok, err := accesslog.LatestCheck(ctx, pool, now.AddDate(-3, 0, 0)); ok || err != nil {
		t.Fatalf("before the first check: %t, %v", ok, err)
	}
	if s := run(now.Add(3 * time.Hour)); !s.Valid() || s.Entries != 2 || s.Backup != "" || !s.AlertedAt.IsZero() {
		t.Fatalf("the first check: %+v", s)
	}
	var kept int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM access_log_checks`).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("%d checks are kept (%v), want 1", kept, err)
	}
	if got := alarms(t, pool); got != "" {
		t.Fatalf("alarms of a whole chain: %s", got)
	}
	change(t, pool, `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 2`)
	backup("20270111T120000", now.Add(4*time.Hour), 2)
	s := run(now.Add(5 * time.Hour))
	if broken(s.Check) != "changed [2] missing []" || s.Backup != "20270111T100000" || !s.BackupAt.Equal(now.Add(2*time.Hour)) || !s.AlertedAt.IsZero() {
		t.Fatalf("the broken check: %+v", s)
	}
	all := []string{alerts.Operator, marc}
	mark := func(at time.Time, who string) {
		t.Helper()
		if err := accesslog.MarkAlerted(ctx, pool, at, who, all); err != nil {
			t.Fatal(err)
		}
	}
	mark(now.Add(6*time.Hour), marc)
	mark(now.Add(6*time.Hour), marc)
	if s = run(now.AddDate(0, 0, 1)); strings.Join(s.AlertedTo, " ") != marc || !s.AlertedAt.IsZero() {
		t.Errorf("one of two knows: %+v", s)
	}
	mark(now.AddDate(0, 0, 1), alerts.Operator)
	if s = run(now.AddDate(0, 0, 2)); len(s.AlertedTo) != 2 || !s.AlertedAt.Equal(now.AddDate(0, 0, 1)) {
		t.Errorf("both know: %+v", s)
	}
	if got := alarms(t, pool); got != "AuditChainBroken 2, AuditChainBroken 2, AuditChainBroken 2" {
		t.Errorf("one alarm a day: %s", got)
	}
	// Something else is broken: everybody hears of it again.
	change(t, pool, `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 1`)
	if s = run(now.AddDate(0, 0, 3)); broken(s.Check) != "changed [1 2] missing []" || len(s.AlertedTo) != 0 || !s.AlertedAt.IsZero() {
		t.Errorf("a second break: %+v", s)
	}
	// The checks stand in a table of the app: one from the future, written to keep the page green, counts as none, and nobody marks it.
	change(t, pool, `INSERT INTO access_log_checks (at, entries, last_no) VALUES ($1, 99, 99)`, now.AddDate(1, 0, 0))
	if got, ok, err := accesslog.LatestCheck(ctx, pool, now.AddDate(0, 0, 3)); err != nil || !ok || broken(got.Check) != broken(s.Check) || got.Overdue(now.AddDate(0, 0, 4)) || !got.Overdue(now.AddDate(0, 0, 4).Add(3*time.Hour)) {
		t.Errorf("beside a check from the future: %+v, %v", got, err)
	}
	if s = run(now.AddDate(0, 0, 3).Add(time.Hour)); s.Entries != 0 || broken(s.Check) != "changed [1 2] missing []" {
		t.Errorf("a check answers with its own result: %+v", s)
	}
	if s, err := accesslog.KeepMissing(ctx, pool, now.AddDate(0, 0, 4)); err != nil || !s.NoSchema || len(s.AlertedTo) != 0 || !strings.HasSuffix(alarms(t, pool), "AuditLogMissing 2") || s.Backup != "20270111T100000" {
		t.Errorf("a log that is gone: %+v, %v, %s", s, err, alarms(t, pool))
	}
}

// An end of the chain that a check or a backup saw must still stand in the log: an older log is broken, however whole its own chain is and also after it has grown
// past that number, until the operator closes it; the same loss is mailed once a day. The log then goes on after the highest number, so the loss stays a gap. The
// same break after a settlement is mailed at once.
func TestRunCheck_anOlderLogStandsThere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	step := 0
	run := func() accesslog.Stored {
		t.Helper()
		step++
		s, err := accesslog.RunCheck(ctx, pool, now.Add(time.Duration(step)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	again := func(entries int) {
		t.Helper()
		change(t, pool, `TRUNCATE audit.entries, audit.settled; UPDATE audit.head SET last_no = 0, last_hash = sha256('schulkern'::bytea), incidents = 0`)
		for range entries {
			add(t, pool, card(now, leo))
		}
	}
	settle := func() string {
		t.Helper()
		entry, broken, err := accesslog.Settle(ctx, pool, now.Add(time.Duration(step)*time.Minute), "Reto Keller", "Alte Sicherung")
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(entry, broken)
	}
	again(5)
	if s := run(); !s.Valid() {
		t.Fatalf("the first log: %+v", s)
	}
	again(3)
	if s := run(); broken(s.Check) != "changed [] missing [5]" || s.LostIncidents != 0 {
		t.Errorf("an older log: %+v", s)
	}
	// People go on, and the log is longer than the one that is gone: the loss stays open.
	for range 3 {
		add(t, pool, card(now, nora))
	}
	for range 2 {
		if s := run(); broken(s.Check) != "changed [] missing [5]" || s.LastNo != 6 {
			t.Errorf("the older log has grown: %+v", s)
		}
	}
	if got := settle(); got != "7 [5]" {
		t.Errorf("closed: %s", got)
	}
	if s := run(); !s.Valid() || s.LastNo != 7 || s.Entries != 7 || s.Incidents != 1 {
		t.Errorf("after closing it: %+v", s)
	}
	// Shorter again, and it does not know the incident: the next number is none that was used.
	again(4)
	if s := run(); broken(s.Check) != "changed [] missing [5]" || s.LostIncidents != 1 {
		t.Errorf("an older log without the incident: %+v", s)
	}
	if got := settle(); got != "8 [5]" {
		t.Errorf("closed: %s", got)
	}
	if s := run(); !s.Valid() || s.LastNo != 8 || s.Entries != 4 || s.Incidents != 2 {
		t.Errorf("the loss is a gap: %+v", s)
	}
	// Longer than any before, but another one.
	again(10)
	if s := run(); broken(s.Check) != "changed [] missing [7]" || s.LostIncidents != 2 {
		t.Errorf("another log: %+v", s)
	}
	if got := settle(); got != "11 [7]" {
		t.Errorf("closed: %s", got)
	}
	if s := run(); !s.Valid() || s.Incidents != 3 {
		t.Errorf("all incidents count: %+v", s)
	}
	// A backup saw more than any check.
	change(t, pool, `INSERT INTO backup_runs (kind, name, started_at, finished_at, ok, log_head, log_hash, log_incidents) VALUES ('BACKUP', '20270111T080000', $1, $1, true, 20, 'x', 3)`, now)
	if s := run(); broken(s.Check) != "changed [] missing [20]" {
		t.Errorf("shorter than a backup saw: %+v", s)
	}
	if got := settle(); got != "21 [12 20]" {
		t.Errorf("closed: %s", got)
	}
	if s := run(); !s.Valid() {
		t.Errorf("after closing it: %+v", s)
	}
	if got := alarms(t, pool); got != "AuditChainBroken 5, AuditChainSettled 7, AuditChainBroken 5, AuditChainSettled 8, AuditChainBroken 7, AuditChainSettled 11, AuditChainBroken 20, AuditChainSettled 21" {
		t.Errorf("each loss is mailed once: %s", got)
	}
}

// A log that comes back from a backup is an incident: it goes on after the highest number known, the gap is known, who did it and what is lost stands in an entry and
// in the mail; a second time is one more. A break that the backup held stays one.
func TestRestored(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	for range 3 {
		add(t, pool, card(now, leo))
	}
	restored := func(at time.Time, highest int64) accesslog.Logged {
		t.Helper()
		if err := accesslog.Restored(ctx, pool, at, "Reto Keller", "20270111T080000", accesslog.End{No: highest}); err != nil {
			t.Fatal(err)
		}
		return read(t, pool, at, accesslog.Query{Limit: 1})[0]
	}
	if e := restored(now, 7); e.No != 8 || e.Reason != "Reto Keller · 20270111T080000 · 4–7" || e.Role != "OPERATOR" || e.Purpose != "RESTORED" {
		t.Errorf("the entry: %+v", e)
	}
	if c := verify(t, pool); !c.Valid() || c.Incidents != 1 || c.LastNo != 9 {
		t.Errorf("the chain with a known gap: %+v", c)
	}
	change(t, pool, `INSERT INTO access_log_checks (at, entries, last_no, incidents) VALUES ($1, 5, 12, 4)`, now)
	if e := restored(now.Add(time.Minute), 7); e.No != 13 || !strings.HasSuffix(e.Reason, " · 10–12") {
		t.Errorf("what a check knew counts too: %+v", e)
	}
	if c := verify(t, pool); !c.Valid() || c.Incidents != 5 {
		t.Errorf("the next one: %+v", c)
	}
	if e := restored(now.Add(2*time.Minute), 0); e.No != 15 || e.Reason != "Reto Keller · 20270111T080000" {
		t.Errorf("nothing is lost: %+v", e)
	}
	change(t, pool, `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 2`)
	restored(now.Add(3*time.Minute), 30)
	if got := broken(verify(t, pool)); got != "changed [2] missing []" {
		t.Errorf("a break of the backup: %s", got)
	}
	if got := alarms(t, pool); got != "AuditLogRestored 8, AuditLogRestored 13, AuditLogRestored 15, AuditChainBroken 2, AuditLogRestored 31" {
		t.Errorf("everybody is told each time: %s", got)
	}
}

// Without a database every step says so.
func TestChecks_errors(t *testing.T) {
	t.Parallel()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for name, call := range map[string]func() error{
		"RunCheck":    func() error { _, err := accesslog.RunCheck(gone, pool, now); return err },
		"Restored":    func() error { return accesslog.Restored(gone, pool, now, "Reto", "x", accesslog.End{}) },
		"KeepMissing": func() error { _, err := accesslog.KeepMissing(gone, pool, now); return err },
		"LatestCheck": func() error { _, _, err := accesslog.LatestCheck(gone, pool, now); return err },
		"MarkAlerted": func() error { return accesslog.MarkAlerted(gone, pool, now, marc, nil) },
	} {
		if err := call(); err == nil || !strings.Contains(fmt.Sprint(err), "accesslog: ") {
			t.Errorf("%s without a database: %v", name, err)
		}
	}
}

// A step that fails in the middle says so, and the caller's transaction takes everything back.
func TestChecks_faults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	add(t, pool, card(now, leo))
	add(t, pool, card(now, leo))
	run := func(db pgx.Tx) error { _, err := accesslog.RunCheck(ctx, db, now); return err }
	missing := func(db pgx.Tx) error { _, err := accesslog.KeepMissing(ctx, db, now); return err }
	latest := func(db pgx.Tx) error { _, _, err := accesslog.LatestCheck(ctx, db, now); return err }
	settle := func(db pgx.Tx) error { _, _, err := accesslog.Settle(ctx, db, now, "Reto Keller", "Test"); return err }
	restored := func(db pgx.Tx) error {
		return accesslog.Restored(ctx, db, now, "Reto Keller", "20270111T080000", accesslog.End{No: 9})
	}
	const broken = `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 1; `
	for name, tc := range map[string]struct {
		sql  string
		call func(pgx.Tx) error
	}{
		"a check without the records of the backups":     {`ALTER TABLE backup_runs RENAME TO x`, run},
		"a log that is gone, without them":               {`ALTER TABLE backup_runs RENAME TO x`, missing},
		"a settlement without them":                      {broken + `ALTER TABLE backup_runs RENAME TO x`, settle},
		"a restore without them":                         {`ALTER TABLE backup_runs RENAME TO x`, restored},
		"the backup of a broken check":                   {`INSERT INTO access_log_checks (at, entries, last_no, changed) VALUES ('2027-01-11 08:00+01', 1, 2, '{1}'); ALTER TABLE backup_runs RENAME TO x`, latest},
		"a check that cannot be kept":                    {`ALTER TABLE access_log_checks ADD CHECK (entries < 0)`, run},
		"an alarm of a check that cannot be raised":      {broken + `ALTER TABLE background_jobs RENAME TO x`, run},
		"an alarm of a settlement that cannot be raised": {broken + `ALTER TABLE background_jobs RENAME TO x`, settle},
		"an alarm of a restore that cannot be raised":    {`ALTER TABLE background_jobs RENAME TO x`, restored},
		"a restore without the end of the chain":         {`DELETE FROM audit.head`, restored},
		"a restore whose end cannot be moved":            {`ALTER TABLE audit.head ADD CHECK (last_no < 5)`, restored},
		"a restore whose entry cannot be written":        {`ALTER TABLE audit.entries ADD CHECK (entry_no < 5)`, restored},
		"a restore whose gap cannot be noted":            {`ALTER TABLE audit.settled RENAME TO x`, restored},
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, tc.sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := tc.call(tx); err == nil || !strings.Contains(err.Error(), "accesslog: ") {
			t.Errorf("%s: %v", name, err)
		}
		_ = tx.Rollback(ctx)
	}
	// A backup from before the release that keeps the checks: the restore is noted all the same.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DROP TABLE access_log_checks`); err != nil {
		t.Fatal(err)
	}
	if err := restored(tx); err != nil {
		t.Error(err)
	}
	if c := verify(t, tx); !c.Valid() || c.LastNo != 10 || c.Incidents != 1 {
		t.Errorf("without the table of the checks: %+v", c)
	}
	_ = tx.Rollback(ctx)
	if c := verify(t, pool); !c.Valid() || c.Entries != 2 {
		t.Errorf("nothing is left of them: %+v", c)
	}
}
