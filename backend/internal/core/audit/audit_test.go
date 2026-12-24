package audit_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The trail takes complete entries only, keeps an entry whose subject is gone and lists newest first.
func TestAppendAndRecent(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	at := testfx.FixtureStart()
	if err := audit.Append(ctx, pool, at, audit.Entry{Action: audit.PersonCreated}); err == nil {
		t.Fatal("an entry without a subject was written")
	}
	if err := audit.Append(ctx, pool, at, audit.Entry{Action: audit.PersonCreated, SubjectKind: audit.KindStaff, SubjectID: "x"}); err == nil {
		t.Fatal("a subject that is no UUID was written")
	}
	var karin, nora string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE external_id = 'S-1042'`).Scan(&nora); err != nil {
		t.Fatal(err)
	}
	entries := []audit.Entry{
		{ActorUserID: karin, ActorRoles: authz.RoleSchoolAdmin, Action: audit.PersonCreated, SubjectKind: audit.KindStudent, SubjectID: nora},
		{Action: audit.PersonCreated, SubjectKind: audit.KindStaff, SubjectID: "00000000-0000-7000-8000-000000000000", Reason: "Test", Override: true},
	}
	for i, e := range entries {
		if err := audit.Append(ctx, pool, at.Add(time.Duration(i)*time.Minute), e); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := audit.Recent(ctx, pool, 5)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%+v, %v", rows, err)
	}
	gone, first := rows[0], rows[1]
	if gone.SubjectName != "" || gone.ActorName != "" || gone.Reason != "Test" || !gone.Override || gone.SubjectKind != audit.KindStaff {
		t.Fatalf("newest: %+v", gone)
	}
	if first.SubjectName != "Norah Keller" || first.ActorName != "Karin Tobler" || first.ActorRoles != authz.RoleSchoolAdmin || gone.ActorRoles != 0 || first.Action != audit.PersonCreated || !first.At.Equal(at) {
		t.Fatalf("oldest: %+v", first)
	}
	if rows, err := audit.Recent(ctx, pool, 1); err != nil || len(rows) != 1 {
		t.Fatalf("limit 1: %d, %v", len(rows), err)
	}
}

// Nobody changes or deletes an entry (REQ-CUST-GOV-015): every UPDATE and DELETE is refused by the
// database, but the retention purge, which empties before and after and changes nothing else.
func TestAppendOnly(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	if err := audit.Append(ctx, pool, testfx.FixtureStart(), audit.Entry{Action: audit.GuardianLinked, SubjectKind: audit.KindGuardian,
		SubjectID: "00000000-0000-7000-8000-000000000001", Field: "flags", Before: "custody", After: "custody,billing", Reason: "Brief"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE admin_audit_log SET reason = 'anders'`,
		`UPDATE admin_audit_log SET after_value = 'custody'`,
		`UPDATE admin_audit_log SET before_value = NULL, after_value = NULL, reason = NULL`,
		`UPDATE admin_audit_log SET before_value = NULL, after_value = NULL, actor_roles = 1`,
		`DELETE FROM admin_audit_log`,
	} {
		if _, err := pool.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE admin_audit_log SET before_value = NULL, after_value = NULL`); err != nil {
		t.Fatalf("the retention purge: %v", err)
	}
	rows, err := audit.Recent(ctx, pool, 5)
	if err != nil || len(rows) != 1 || rows[0].Before != "" || rows[0].After != "" || rows[0].Field != "flags" || rows[0].Reason != "Brief" {
		t.Fatalf("after the purge: %+v, %v", rows, err)
	}
}

// TRUNCATE fires no row trigger, so a statement trigger refuses it (migration 0029): a school's
// database keeps its trail; only a demo instance's own database (a row in demo_seed) may empty it,
// which `schulkern demo-reset` does.
func TestAppendOnly_truncateOnlyOnADemoDatabase(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	if err := audit.Append(ctx, pool, testfx.FixtureStart(), audit.Entry{Action: audit.PersonCreated, SubjectKind: audit.KindStudent,
		SubjectID: "00000000-0000-7000-8000-000000000002"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE admin_audit_log`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("TRUNCATE on a school's database: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE admin_audit_log CASCADE`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("TRUNCATE … CASCADE on a school's database: %v", err)
	}
	if rows, err := audit.Recent(ctx, pool, 5); err != nil || len(rows) != 1 {
		t.Fatalf("the trail after a refused TRUNCATE: %d rows, %v", len(rows), err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1)`, testfx.FixtureStart()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE admin_audit_log`); err != nil {
		t.Fatalf("TRUNCATE on a demo instance's database: %v", err)
	}
	if rows, err := audit.Recent(ctx, pool, 5); err != nil || len(rows) != 0 {
		t.Fatalf("the trail after the demo's TRUNCATE: %d rows, %v", len(rows), err)
	}
}

// Without its database the trail reports an error.
func TestRecent_databaseDown(t *testing.T) {
	pool := testfx.NewPool(t)
	pool.Close()
	if _, err := audit.Recent(context.Background(), pool, 5); err == nil {
		t.Fatal("Recent without a database")
	}
}

// List combines its filters and continues behind a cursor; Actors names the people who acted.
func TestListAndActors(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var karin string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	at := testfx.FixtureStart()
	for i, e := range []audit.Entry{
		{ActorUserID: karin, Action: audit.FieldCorrected, Reason: "r0", Override: true},
		{ActorUserID: karin, Action: audit.RolesChanged},
		{Action: audit.FieldCorrected, Reason: "r2", Override: true},
	} {
		e.SubjectKind, e.SubjectID = audit.KindStaff, karin
		if err := audit.Append(ctx, pool, at.Add(time.Duration(i)*time.Hour), e); err != nil {
			t.Fatal(err)
		}
	}
	f := audit.Filter{From: at, To: at.Add(3 * time.Hour), ActorUserID: karin, Actions: []audit.Action{audit.FieldCorrected, audit.RolesChanged}}
	rows, total, err := audit.List(ctx, pool, f, 1)
	if err != nil || total != 2 || len(rows) != 1 || rows[0].Action != audit.RolesChanged {
		t.Fatalf("first page: %+v, %d, %v", rows, total, err)
	}
	f.After = &audit.Cursor{At: rows[0].At, ID: rows[0].ID}
	f.OverridesOnly = true
	if rows, total, err = audit.List(ctx, pool, f, 5); err != nil || total != 1 || len(rows) != 1 || rows[0].Reason != "r0" {
		t.Fatalf("behind the cursor, overrides: %+v, %d, %v", rows, total, err)
	}
	actors, err := audit.Actors(ctx, pool)
	if err != nil || len(actors) != 1 || actors[0].UserID != karin || actors[0].Name != "Karin Tobler" {
		t.Fatalf("actors: %+v, %v", actors, err)
	}
	pool.Close()
	if _, _, err := audit.List(ctx, pool, audit.Filter{}, 1); err == nil {
		t.Fatal("List without a database")
	}
	if _, err := audit.Actors(ctx, pool); err == nil {
		t.Fatal("Actors without a database")
	}
}

// A row appended within a call made with a personal API key names the key (slice 1D.20), and the trace knows of it.
func TestAppend_namesTheAPIKeyOfTheCall(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var karin string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	trace := &audit.Trace{Via: "Claude Datenübernahme"}
	at := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	if err := audit.Append(audit.WithTrace(ctx, trace), pool, at, audit.Entry{ActorUserID: karin, Action: audit.APICall,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "/x/Y", After: "OK"}); err != nil {
		t.Fatal(err)
	}
	if !trace.Appended() {
		t.Fatal("the trace does not know of the row")
	}
	rows, err := audit.Recent(ctx, pool, 1)
	if err != nil || len(rows) != 1 || rows[0].ViaAPIKey != "Claude Datenübernahme" || rows[0].Action != audit.APICall {
		t.Fatalf("Recent: %+v %v", rows, err)
	}
	// Without a trace, a row has no key.
	if err := audit.Append(ctx, pool, at.Add(time.Minute), audit.Entry{ActorUserID: karin, Action: audit.APICall,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID}); err != nil {
		t.Fatal(err)
	}
	if rows, _ := audit.Recent(ctx, pool, 1); rows[0].ViaAPIKey != "" {
		t.Fatalf("a row without a key: %+v", rows[0])
	}
}

// REQ-CUST-SAFE-012: whoever a pickup restriction names reads no entry about it, also when she is nobody's guardian and named by her account, chosen
// only later, and after the end of the restriction. Everybody else reads them, and she the others.
func TestList_aRestrictionNamesTheReader(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	id := func(sql string) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	mael, leo := id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`), id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	lukas, karin, reto := id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`), id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`), id(`SELECT user_id::text FROM users WHERE email = 'reto@example.ch'`)
	guardian := id(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'reto@example.ch'`)
	at := testfx.FixtureStart()
	for i, e := range []audit.Entry{
		{Action: audit.PickupRestrictionRecorded, SubjectID: mael, After: "Peter"}, // nobody knew yet that it is his account
		{Action: audit.PickupRestrictionChanged, SubjectID: mael, NamedID: lukas, After: "Peter (Lukas)"},
		{Action: audit.PickupRestrictionEnded, SubjectID: mael, NamedID: lukas},
		{Action: audit.PickupRestrictionRecorded, SubjectID: leo, RelatedID: guardian},
		{Action: audit.StudentLevelSet, SubjectID: mael},
	} {
		e.ActorUserID, e.SubjectKind = karin, audit.KindStudent
		if err := audit.Append(ctx, pool, at.Add(time.Duration(i)*time.Minute), e); err != nil {
			t.Fatal(err)
		}
	}
	for reader, want := range map[string]int{karin: 5, lukas: 2, reto: 4} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, total, err := audit.List(ctx, tx, audit.Filter{Reader: reader}, 10)
		_ = tx.Rollback(ctx)
		recent, err2 := audit.RecentFor(ctx, pool, reader, 10)
		if err != nil || err2 != nil || total != want || len(recent) != want {
			t.Errorf("a reader finds %d in the trail and %d on the dashboard, want %d (%v, %v)", total, len(recent), want, err, err2)
		}
	}
}
