package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/audit"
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
		{ActorUserID: karin, Action: audit.PersonCreated, SubjectKind: audit.KindStudent, SubjectID: nora},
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
	if first.SubjectName != "Nora Keller" || first.ActorName != "Karin Tobler" || first.Action != audit.PersonCreated || !first.At.Equal(at) {
		t.Fatalf("oldest: %+v", first)
	}
	if rows, err := audit.Recent(ctx, pool, 1); err != nil || len(rows) != 1 {
		t.Fatalf("limit 1: %d, %v", len(rows), err)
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
