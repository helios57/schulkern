package importantinfo_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The text lies in core, sealed for the child and the field; a list of any feature reads it here (REQ-CUST-GOV-070).
func TestImportantInfo(t *testing.T) {
	t.Parallel()
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	var leo, nora, mirjam string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'),
		(SELECT student_id::text FROM students WHERE first_name = 'Norah'), (SELECT user_id::text FROM users WHERE first_name = 'Mirjam')`).Scan(&leo, &nora, &mirjam); err != nil {
		t.Fatal(err)
	}
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(ctx, pool, do) }
	if x, err := importantinfo.Of(ctx, pool, keys, leo); err != nil || x.Stored || x.Version != 0 {
		t.Fatalf("nobody wrote any: %+v, %v", x, err)
	}
	if err := in(func(tx pgx.Tx) error {
		v, changed, err := importantinfo.Save(ctx, tx, keys, now, leo, mirjam, 0, "Diabetes")
		if v != 1 || !changed {
			t.Errorf("saved: %d, %t", v, changed)
		}
		if v, changed, err := importantinfo.Save(ctx, tx, keys, now, leo, mirjam, 1, "Diabetes"); err != nil || changed || v != 1 {
			t.Errorf("the same again: %d, %t, %v", v, changed, err)
		}
		if _, _, err := importantinfo.Save(ctx, tx, keys, now, leo, mirjam, 0, "x"); !errors.Is(err, importantinfo.ErrStale) {
			t.Errorf("an old version: %v", err)
		}
		return errors.Join(err, consent.Give(ctx, tx, now, leo, consent.EmergencyList, mirjam))
	}); err != nil {
		t.Fatal(err)
	}
	all, err := importantinfo.OfEach(ctx, pool, keys, []string{leo, nora})
	if x := all[leo]; err != nil || len(all) != 1 || x.Value != "Diabetes" || !x.OnList || x.By != "Mirjam Keller" || !x.At.Equal(now) {
		t.Errorf("read: %+v, %v", all, err)
	}
	// A value copied to another child does not open, and the log says so.
	if _, err := pool.Exec(ctx, `INSERT INTO student_important_infos (student_id, text_sealed, updated_at) SELECT $1::uuid, text_sealed, $2 FROM student_important_infos`, nora, now); err != nil {
		t.Fatal(err)
	}
	if all, err = importantinfo.OfEach(ctx, pool, keys, []string{leo, nora}); err != nil || !errors.Is(all[nora].Failure, crypto.ErrOpen) || all[nora].Value != "" {
		t.Fatalf("copied: %+v, %v", all, err)
	}
	read := map[string]importantinfo.Text{leo: all[leo].Text, nora: all[nora].Text, "none": {}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	entry := accesslog.Entry{At: now, Actor: mirjam, Role: "GUARDIAN", Action: accesslog.Read, Purpose: "TEST"}
	if err := in(func(tx pgx.Tx) error { return importantinfo.Record(ctx, tx, log, entry, importantinfo.Field, read) }); err != nil {
		t.Fatal(err)
	}
	var entries string
	if err := pool.QueryRow(ctx, `SELECT string_agg(s.first_name || ' ' || action || ' ' || fields[1], ', ' ORDER BY s.first_name) FROM audit.entries JOIN students s USING (student_id)`).
		Scan(&entries); err != nil || entries != "Leo READ important_info, Norah FAILED important_info" {
		t.Errorf("the log: %q, %v", entries, err)
	}
	// A value the operator gave up raises no alarm, but it is a failure too.
	lost := map[string]importantinfo.Text{leo: {Stored: true, Failure: crypto.ErrGivenUp}}
	if err := in(func(tx pgx.Tx) error { return importantinfo.Record(ctx, tx, log, entry, importantinfo.Field, lost) }); err != nil {
		t.Error(err)
	}
	other := map[string]importantinfo.Text{leo: {Stored: true, Failure: crypto.ErrKeyUnavailable}}
	if err := in(func(tx pgx.Tx) error { return importantinfo.Record(ctx, tx, log, entry, importantinfo.Field, other) }); err != nil {
		t.Error(err)
	}

	// The report of a guardian: one at a time, each with a version of its own.
	var first int64
	if err := in(func(tx pgx.Tx) error {
		if err := importantinfo.SaveReport(ctx, tx, keys, now, leo, mirjam, "Asthma"); err != nil {
			return err
		}
		r, err := importantinfo.ReportOf(ctx, tx, keys, leo)
		if first = r.Version; r.Value != "Asthma" || r.ByID != mirjam || r.By != "Mirjam Keller" || first == 0 {
			t.Errorf("the report: %+v", r)
		}
		return errors.Join(err, importantinfo.SaveReport(ctx, tx, keys, now, leo, mirjam, ""))
	}); err != nil {
		t.Fatal(err)
	}
	if r, err := importantinfo.ReportOf(ctx, pool, keys, leo); err != nil || r.Stored || r.Version <= first {
		t.Errorf("the next report: %+v, %v", r, err)
	}
	if err := in(func(tx pgx.Tx) error {
		was, err := importantinfo.DropReport(ctx, tx, leo)
		if !was || err != nil {
			t.Errorf("dropped: %t, %v", was, err)
		}
		was, err = importantinfo.DropReport(ctx, tx, leo)
		if was {
			t.Error("dropped twice")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Without the database, and without a key to seal with, every call says so and names nobody.
func TestImportantInfo_failures(t *testing.T) {
	t.Parallel()
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	keys, _ := crypto.ParseKeys(crypto.NewKeySpec())
	const id = "00000000-0000-0000-0000-000000000001"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := importantinfo.Save(ctx, tx, &crypto.Keys{}, now, id, "", 0, "x"); err == nil {
		t.Error("sealed without a key")
	}
	if err := importantinfo.SaveReport(ctx, tx, &crypto.Keys{}, now, id, id, "x"); err == nil {
		t.Error("a report sealed without a key")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	_, one := importantinfo.Of(ctx, tx, keys, id)
	_, two := importantinfo.ReportOf(ctx, tx, keys, id)
	_, three := importantinfo.DropReport(ctx, tx, id)
	_, _, four := importantinfo.Save(ctx, tx, keys, now, id, "", 0, "x")
	five := importantinfo.SaveReport(ctx, tx, keys, now, id, id, "x")
	six := importantinfo.Record(ctx, tx, slog.New(slog.DiscardHandler), accesslog.Entry{}, importantinfo.Field, map[string]importantinfo.Text{id: {Stored: true}})
	for i, err := range []error{one, two, three, four, five, six} {
		if !errors.Is(err, pgx.ErrTxClosed) || strings.Contains(err.Error(), id) {
			t.Errorf("call %d: %v", i+1, err)
		}
	}
}

// Who of the staff reads the text (PROFILES §3): the office, the coach, and her deputy during her days; nobody about her own child, and no other teacher.
func TestStaffReads(t *testing.T) {
	t.Parallel()
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	var leo, coach, other, mirjam string
	if err := pool.QueryRow(ctx, `SELECT s.student_id::text, coalesce(e.coach_user_id, c.class_teacher_user_id)::text, (SELECT user_id::text FROM users WHERE last_name = 'Lang'), (SELECT user_id::text FROM users WHERE first_name = 'Mirjam')
		FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id) WHERE s.first_name = 'Leo' AND s.last_name = 'Keller' AND e.active_period @> '2027-01-11'::date`).Scan(&leo, &coach, &other, &mirjam); err != nil {
		t.Fatal(err)
	}
	const nobody = "00000000-0000-7000-8000-000000000001"
	for _, c := range []struct {
		name, user, student string
		roles, want         authz.Role
	}{
		{"her coach", coach, leo, authz.RoleTeacher, authz.RoleTeacher},
		{"another teacher", other, leo, authz.RoleTeacher, 0},
		{"the care staff", nobody, leo, authz.RoleCareStaff, 0},
		{"the secretary", nobody, leo, authz.RoleSecretary | authz.RoleTeacher, authz.RoleSecretary},
		{"the school admin", nobody, leo, authz.RoleSchoolAdmin, authz.RoleSchoolAdmin},
		{"her mother in the office", mirjam, leo, authz.RoleSchoolAdmin | authz.RoleGuardian, 0},
		{"the office about nobody", nobody, nobody, authz.RoleSchoolAdmin, 0},
		{"a teacher about nobody", coach, nobody, authz.RoleTeacher, 0},
	} {
		if got, err := importantinfo.StaffReads(ctx, pool, now, c.user, c.roles, c.student); err != nil || got != c.want {
			t.Errorf("%s: %v, %v, want %v", c.name, got.Names(), err, c.want.Names())
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_by, set_at) VALUES ($1::uuid, $2::uuid, '[2027-01-11,2027-01-12)', $1::uuid, '2027-01-10')`, coach, other); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[time.Time]authz.Role{now: authz.RoleTeacher, now.AddDate(0, 0, 1): 0} {
		if got, err := importantinfo.StaffReads(ctx, pool, at, other, authz.RoleTeacher, leo); err != nil || got != want {
			t.Errorf("her deputy on %s: %v, %v, want %v", at.Format(time.DateOnly), got.Names(), err, want.Names())
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := importantinfo.StaffReads(gone, pool, now, coach, authz.RoleTeacher, leo); err == nil {
		t.Error("an answer without a database")
	}
}
