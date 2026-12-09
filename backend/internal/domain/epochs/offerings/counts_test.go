package offerings_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The counts of the office's views (slice 2B.6; UJ-17.S68, UJ-02.S9).
// testNow is the instant of the counts tests (the epoch's window has not closed).
var testNow = time.Date(2026, 10, 1, 12, 0, 0, 0, clock.Zurich)

func TestOfferings_counts(t *testing.T) {
	s := newSite(t)
	karinCtx := s.as(s.only(authz.RoleSchoolAdmin, 0))
	karin, _ := session.PrincipalFrom(karinCtx)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.svc.CreateOffering(karinCtx, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch2, NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	offering := made.Offering.Id
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z', max_participants = 2 WHERE offering_id = $1::uuid`, offering)
	students := []string{}
	rows, err := s.pool.Query(context.Background(), `SELECT student_id::text FROM students ORDER BY student_id LIMIT 4`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		students = append(students, id)
	}
	rows.Close()
	for i, st := range []string{"CONFIRMED", "REQUESTED", "WAITLISTED", "CONFIRMED"} {
		trial := i == 3
		exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 22, 24, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz)`, students[i], epoch2)
		exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, created_at, updated_at)
			SELECT plan_id, $2::uuid, $3, $4, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz FROM epoch_plans WHERE student_id = $1::uuid`, students[i], offering, st, trial)
	}
	exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256) VALUES ($1::uuid, $2::uuid, '2026-10-01T10:00:00Z'::timestamptz, 1, 1, repeat('a', 64))`, epoch2, offering)

	list, err := offerings.Limited(context.Background(), s.pool, testNow, karin, epoch2)
	if err != nil || len(list) != 1 {
		t.Fatalf("limited: %v %v", list, err)
	}
	if o := list[0]; o.Enrolled != 1 || o.Requested != 1 || o.Waitlisted != 1 || !o.Drawn {
		t.Errorf("the counts (a trial holds no place): %v", o)
	}
	got, err := offerings.Get(context.Background(), s.pool, testNow, karin, offering)
	if err != nil || got.Enrolled != 1 {
		t.Fatalf("get: %v %v", got, err)
	}
	if _, err := offerings.Get(context.Background(), s.pool, testNow, karin, key()); code(err) != codes.NotFound {
		t.Fatalf("an unknown offering: %v", err)
	}
	if err := offerings.FillCounts(context.Background(), s.pool, testNow, nil); err != nil {
		t.Fatal(err)
	}
}

// A read that fails answers with the error, whichever of the three reads it is.
func TestOfferings_countsFail(t *testing.T) {
	s := newSite(t)
	list := []*epochsv1.Offering{{Id: key(), ModuleId: key()}}
	for _, table := range []string{"enrolments", "module_rules", "draw_runs"} {
		if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO moved_away`); err != nil {
			t.Fatal(err)
		}
		if err := offerings.FillCounts(context.Background(), s.pool, testNow, list); err == nil {
			t.Errorf("%s is gone and nothing failed", table)
		}
		if _, err := s.pool.Exec(context.Background(), `ALTER TABLE moved_away RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOfferings_countsGone(t *testing.T) {
	s := newSite(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	karin, _ := session.PrincipalFrom(s.as(s.only(authz.RoleSchoolAdmin, 0)))
	if _, err := offerings.Limited(gone, s.pool, testNow, karin, key()); err == nil {
		t.Error("limited without a database")
	}
	if _, err := offerings.Get(gone, s.pool, testNow, karin, key()); err == nil {
		t.Error("get without a database")
	}
}
