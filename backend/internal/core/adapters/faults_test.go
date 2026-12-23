package adapters_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// failing is a real transaction that the database aborts at its nth statement: before it, a
// division by zero runs, so the statement fails in PostgreSQL itself. No statement is faked.
type failing struct {
	pgx.Tx
	n, calls int
}

func (f *failing) trip(ctx context.Context) {
	f.calls++
	if f.calls == f.n {
		_, _ = f.Tx.Exec(ctx, `SELECT 1/0`)
	}
}

func (f *failing) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.trip(ctx)
	return f.Tx.Exec(ctx, sql, args...)
}

func (f *failing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	f.trip(ctx)
	return f.Tx.Query(ctx, sql, args...)
}

func (f *failing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.trip(ctx)
	return f.Tx.QueryRow(ctx, sql, args...)
}

func (f *failing) CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, src pgx.CopyFromSource) (int64, error) {
	f.trip(ctx)
	return f.Tx.CopyFrom(ctx, table, columns, src)
}

// everyStatementFails runs do on a transaction that fails at its 1st, 2nd, … statement until do
// runs through: every failure must reach the caller (none is swallowed), and the transaction is
// rolled back each time.
func everyStatementFails(t *testing.T, name string, pool interface {
	Begin(context.Context) (pgx.Tx, error)
}, do func(pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	for n := 1; ; n++ {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f := &failing{Tx: tx, n: n}
		err = do(f)
		_ = tx.Rollback(ctx)
		if f.calls < n {
			if err != nil {
				t.Fatalf("%s: %v without a failed statement", name, err)
			}
			return
		}
		if err == nil {
			t.Fatalf("%s: statement %d failed and the run went on", name, n)
		}
		if n > 5000 {
			t.Fatalf("%s: too many statements", name)
		}
	}
}

// replaceField sets a field of the CSV line that starts with the ID.
func replaceField(file, id string, index int, value string) string {
	lines := strings.Split(file, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, id+";") {
			fields := strings.Split(l, ";")
			fields[index] = value
			lines[i] = strings.Join(fields, ";")
		}
	}
	return strings.Join(lines, "\n")
}

// A failure of any statement of a dry run, a commit or a read of a run reaches the caller, so the
// transaction never commits half a sync. The files touch every kind of write: a corrected field
// whose source changes, a grade, a student without an enrolment, a student and a staff member back
// in the files, new students, guardians, a class and staff, a new name and class teacher, missing
// people.
func TestRun_everyFailedStatementStopsIt(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	now := testfx.FixtureStart()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	for _, sql := range []string{
		`INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_at)
		 SELECT 'STUDENT', student_id, 'first_name', 'Norah', 'Pass', $1 FROM students WHERE external_id = 'S-1042'`,
		`UPDATE students SET first_name = 'Nora' WHERE external_id = 'S-1042'`,
		`UPDATE students SET missing_since = $1 WHERE external_id = 'S-1019'`,
		`UPDATE users SET missing_since = $1 WHERE external_id = 'P-104'`,
		`DELETE FROM student_enrollments WHERE student_id = (SELECT student_id FROM students WHERE external_id = 'S-1001')`,
	} {
		args := []any{now}
		if !strings.Contains(sql, "$1") {
			args = nil
		}
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	studentsCSV, staffCSV := seed.RosterFiles()
	students := replaceField(string(studentsCSV), "S-1036", 4, "10")
	students = replaceField(students, "S-1042", 1, "Norha")
	students += "S-1019;Levin;Kaufmann;2015-03-01;7;5./6. Klasse;;Nicole;Kaufmann;nicole.kaufmann@example.ch;;;\n" +
		"S-2001;Aline;Neu;2015-04-01;6;Neue Klasse;;Bea;Neu;bea.neu@example.ch;;;\n"
	staff := replaceField(string(staffCSV), "P-101", 2, "Hofer-Neu")
	staff = replaceField(staff, "P-101", 5, "3./4. Klasse")
	staff = strings.Replace(staff, "P-106;Daniel;Ryser;daniel.ryser@example.ch;teacher;5./6. Klasse\n", "", 1)
	staff += "P-201;Hanna;Neu;hanna.neu@example.ch;teacher;Neue Klasse\n"

	var karin string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	actor := adapters.Actor{UserID: karin, Roles: authz.RoleSchoolAdmin}
	req := &corev1.DryRunRosterRequest{StudentsCsv: []byte(students), StaffCsv: []byte(staff)}
	files := mustMarshal(t, req)

	everyStatementFails(t, "dry run", pool, func(tx pgx.Tx) error {
		_, err := adapters.DryRunIn(ctx, tx, req, files, actor, "", keys, now, today)
		return err
	})
	var id string
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		id, err = adapters.DryRunIn(ctx, tx, req, files, actor, "", keys, now, today)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	everyStatementFails(t, "commit", pool, func(tx pgx.Tx) error {
		_, err := adapters.ApplyRunIn(ctx, tx, id, actor, "", keys, nil, now, today)
		return err
	})
	everyStatementFails(t, "read", pool, func(tx pgx.Tx) error { _, err := adapters.LoadRun(ctx, tx, id); return err })

	// The run commits once nothing fails, and what it wrote is there.
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := adapters.ApplyRunIn(ctx, tx, id, actor, "", keys, nil, now, today)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	run, err := adapters.LoadRun(ctx, pool, id)
	if err != nil || run.GetStatus() != corev1.SyncRunStatus_SYNC_RUN_STATUS_APPLIED {
		t.Fatalf("%v, %v", run, err)
	}
	var check string
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT grade FROM student_enrollments e JOIN students s USING (student_id) WHERE s.external_id = 'S-1036' AND e.active_period @> $1::date)::text
		    || ':' || (SELECT grade FROM student_enrollments e JOIN students s USING (student_id) WHERE s.external_id = 'S-1001')::text
		    || ':' || (SELECT source_value FROM field_overrides)
		    || ':' || (SELECT count(*) FROM users WHERE missing_since IS NOT NULL)::text
		    || ':' || (SELECT count(*) FROM students WHERE missing_since IS NOT NULL)::text`, today).Scan(&check); err != nil {
		t.Fatal(err)
	}
	if check != "10:2:Norha:1:0" {
		t.Fatalf("after the commit: %s", check)
	}
	if c := findChange(run, "Ben Aeschlimann", "grade"); c == nil || c.GetBefore() != "" || c.GetAfter() != "2" {
		t.Errorf("the student without an enrolment: %v", c)
	}
}

func findChange(r *corev1.SyncRun, name, field string) *corev1.RosterChange {
	for _, c := range r.GetChanges() {
		if c.GetPersonName() == name && c.GetField() == field {
			return c
		}
	}
	return nil
}

func mustMarshal(t *testing.T, m *corev1.DryRunRosterRequest) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
