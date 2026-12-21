package plans_test

import (
	"context"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-15.E2, UJ-15.E27, UJ-17.S45: a removal after the window or the request for it that fails in the middle (audit row,
// notice, live event, request row) answers INTERNAL and leaves the plan, the audit trail and the requests as they were.
func TestWithdrawAfterTheWindow_writesThatFail(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	enrolment := held.Enrolment.Id
	if _, err := w.svc.SubmitPlan(w.as(w.studentUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))

	remove := func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "Im Gespräch vereinbart" }
	ask := func(r *epochsv1.WithdrawRequest) { r.SendRequest = true; r.RequestReason = "zu viel" }
	steps := []struct {
		table, op string
		who       string
		edit      func(*epochsv1.WithdrawRequest)
	}{
		{"admin_audit_log", "INSERT", w.admin, remove},
		{"notifications", "INSERT", w.admin, remove},
		{"domain_events", "INSERT", w.admin, remove},
		{"enrolments", "UPDATE", w.admin, remove},
		{"override_requests", "INSERT", w.studentUser, ask},
		{"notifications", "INSERT", w.studentUser, ask},
		{"domain_events", "INSERT", w.studentUser, ask},
	}
	for _, c := range steps {
		undo := w.plant(c.table, c.op)
		if _, err := w.withdraw(c.who, enrolment, c.edit); code(err) != codes.Internal {
			t.Errorf("withdraw with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status <> 'CANCELLED'`, enrolment) != 1 ||
		w.count(`SELECT count(*) FROM override_requests`) != 0 ||
		w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF'`) != 0 {
		t.Fatal("a failed removal left a trace")
	}
	// With the database healthy again the same removal goes through.
	if _, err := w.withdraw(w.admin, enrolment, remove); err != nil {
		t.Fatalf("the removal once the database works: %v", err)
	}
}

// UJ-16.S33, UJ-17.S75: an unlock or its removal that fails in the middle answers INTERNAL and changes nothing; a grid
// that does not exist is NOT_FOUND, a school year that is over refuses, and removing what is not unlocked is refused.
func TestUnlock_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	coach := s.as(w.coach)
	for _, c := range []struct{ table, op string }{
		{"student_grid_unlocks", "INSERT"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if _, err := s.unlock(coach, w, w.upper, true); code(err) != codes.Internal {
			t.Errorf("unlock with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*) FROM student_grid_unlocks`) != 0 {
		t.Fatal("a failed unlock left a row")
	}
	if _, err := s.unlock(coach, w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{
		{"student_grid_unlocks", "DELETE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if _, err := s.unlock(coach, w, w.upper, false); code(err) != codes.Internal {
			t.Errorf("removal with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*) FROM student_grid_unlocks`) != 1 {
		t.Fatal("a failed removal took the unlock away")
	}
	if _, err := s.unlock(coach, w, key(), true); code(err) != codes.NotFound {
		t.Errorf("a grid that does not exist: %v", err)
	}
	if _, err := s.unlock(coach, w, w.upper, true); code(err) != codes.FailedPrecondition {
		t.Errorf("unlocking twice: %v", err)
	}
	if _, err := s.unlock(coach, w, w.upper, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.unlock(coach, w, w.upper, false); code(err) != codes.FailedPrecondition {
		t.Errorf("removing what is not unlocked: %v", err)
	}
	if _, err := s.unlock(coach, w, w.def, true); code(err) != codes.FailedPrecondition {
		t.Errorf("the default grid: %v", err)
	}
}

// UJ-15.E2, UJ-17.S45: a decision that fails in the middle (the enrolment, the plan, the audit row, the notice, the live
// event) answers INTERNAL, the enrolment stays pending, and the decision works once the database does.
func TestDecideEnrolment_writesThatFail(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	for _, c := range []struct{ table, op string }{
		{"enrolments", "UPDATE"}, {"epoch_plans", "UPDATE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		for _, accept := range []bool{true, false} {
			undo := w.plant(c.table, c.op)
			if _, err := w.decide(w.teacher, id, accept, "Passt"); code(err) != codes.Internal {
				t.Errorf("decision (accept %t) with %s %s failing: %v", accept, c.table, c.op, err)
			}
			undo()
		}
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'PENDING' AND decided_by IS NULL`, id) != 1 ||
		w.count(`SELECT count(*) FROM admin_audit_log WHERE action IN ('ENROLMENT_ACCEPTED', 'ENROLMENT_REJECTED')`) != 0 {
		t.Fatal("a failed decision left a trace")
	}
	if got, err := w.decide(w.teacher, id, true, "Passt"); err != nil || got.Decided == nil {
		t.Fatalf("the decision once the database works: %v %v", got, err)
	}
}

// UJ-17.S38: a draw that fails in the middle (the places, the notices, the live events) returns the error to the job runner
// and keeps every request requested; the retry after the fault draws once, with the same result for the same seed.
func TestDraw_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	offering := s.offer("Töpfern", 2, 4, 4, 2, true)
	for _, p := range people {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering}); err != nil {
			t.Fatal(err)
		}
	}
	epoch, closes := s.closes()
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, mustDates(t, s, epoch)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{
		{"enrolments", "UPDATE"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := s.draw(closes); err == nil {
			t.Errorf("a draw with %s %s failing succeeded", c.table, c.op)
		}
		undo()
		if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'REQUESTED'`, offering) != 3 {
			t.Fatalf("a failed draw with %s %s changed a place", c.table, c.op)
		}
	}
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, offering) != 2 ||
		s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, offering) != 1 {
		t.Fatal("the draw after the fault: two places, one on the waiting list")
	}
}

// UJ-17.S38, UJ-17.S39: a place over the maximum and a move to another group that fail in the middle (the places, the audit
// row, the notices, the live events) answer INTERNAL and leave the places as they were; both work once the database does.
func TestAdminEnrolments_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(2, 3)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	var waiting string
	for _, u := range people[:3] {
		if st, _ := s.status(u, offering); st == "WAITLISTED" {
			waiting = u
		}
	}
	if waiting == "" {
		t.Fatal("the draw left nobody on the waiting list")
	}
	over := func() error {
		_, err := admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: s.studentOf(waiting), Reason: "Platz da"})
		return err
	}
	for _, c := range []struct{ table, op string }{
		{"enrolments", "UPDATE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := over(); code(err) != codes.Internal {
			t.Errorf("a place over the maximum with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if st, _ := s.status(waiting, offering); st != "WAITLISTED" {
		t.Fatalf("a failed place changed her status to %s", st)
	}
	if err := over(); err != nil {
		t.Fatalf("the place once the database works: %v", err)
	}

	// The move of a confirmed student to the next group.
	next := s.offer("Töpfern", 2, 5, 5, 0, true)
	var confirmed string
	for _, u := range people[:3] {
		if st, _ := s.status(u, offering); st == "CONFIRMED" {
			confirmed = u
			break
		}
	}
	move := func() error {
		_, err := admin.MoveEnrolment(adminCtx, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: s.studentOf(confirmed),
			TargetOfferingId: next, Reason: "Gruppe passt besser"})
		return err
	}
	for _, c := range []struct{ table, op string }{
		{"enrolments", "UPDATE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := move(); code(err) != codes.Internal {
			t.Errorf("a move with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if st, _ := s.status(confirmed, offering); st != "CONFIRMED" {
		t.Fatalf("a failed move changed her status to %s", st)
	}
	if err := move(); err != nil {
		t.Fatalf("the move once the database works: %v", err)
	}
}

// UJ-17.S45: what staff do for a student (enrol, submit, set the target band, confirm) tells the circle in the same
// transaction; when the audit row, the notice or the live event cannot be written the call answers INTERNAL and nothing
// is changed, and it works once the database does.
func TestOnBehalf_writesThatFail(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	free := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	faults := []struct{ table, op string }{{"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}}
	for _, c := range faults {
		undo := w.plant(c.table, c.op)
		if _, err := w.behalf(secretary, free, "", false); code(err) != codes.Internal {
			t.Errorf("an enrolment on behalf with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, free) != 0 {
		t.Fatal("a failed enrolment on behalf left a row")
	}
	if _, err := w.behalf(secretary, free, "", false); err != nil {
		t.Fatal(err)
	}
	submit := func(who string) error {
		_, err := w.svc.SubmitPlan(w.as(who), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: w.student})
		return err
	}
	for _, c := range faults {
		undo := w.plant(c.table, c.op)
		if err := submit(secretary); code(err) != codes.Internal {
			t.Errorf("a submission on behalf with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if got := w.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, w.student); got != "DRAFT" {
		t.Fatalf("a failed submission left the plan %s", got)
	}
	if err := submit(secretary); err != nil {
		t.Fatal(err)
	}

	coach := plans.NewCoachService(w.svc)
	band := func() error {
		_, err := coach.SetTargetBand(w.as(w.coach), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: w.student, Band: 2})
		return err
	}
	confirm := func() error {
		_, err := coach.ConfirmPlan(w.as(w.coach), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: w.student, OverrideReason: "besprochen"})
		return err
	}
	for _, c := range []struct{ table, op string }{{"epoch_plans", "UPDATE"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if err := band(); code(err) != codes.Internal {
			t.Errorf("a target band with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	for _, c := range append(faults, struct{ table, op string }{"epoch_plans", "UPDATE"}) {
		undo := w.plant(c.table, c.op)
		if err := confirm(); code(err) != codes.Internal {
			t.Errorf("a confirmation with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if got := w.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, w.student); got != "SUBMITTED" {
		t.Fatalf("a failed confirmation left the plan %s", got)
	}
	if err := band(); err != nil {
		t.Fatalf("the band once the database works: %v", err)
	}
	if err := confirm(); err != nil {
		t.Fatalf("the confirmation once the database works: %v", err)
	}
}

// The reads of the coach, the teacher, the office and the pending list answer INTERNAL when a table they join cannot be
// read, never an empty page: every call works first, and at least one fails without the table.
func TestReads_unreadableTables(t *testing.T) {
	t.Parallel()
	// One clone for all tables: the calls only read, and each table is put back after its run.
	w := decideSite(t, 0)
	w.pending(w.studentUser)
	epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	admin, coach, teacher := plans.NewAdminService(w.svc), plans.NewCoachService(w.svc), plans.NewTeacherService(w.svc)
	calls := map[string]func() error{
		"coachees": func() error {
			_, err := coach.ListCoachees(w.as(w.coach), &epochsv1.ListCoacheesRequest{})
			return err
		},
		"coachee plan": func() error {
			_, err := coach.GetCoacheePlan(w.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.student, EpochId: epoch})
			return err
		},
		"pending": func() error {
			_, err := w.svc.ListPendingEnrolments(w.as(w.coach), &epochsv1.ListPendingEnrolmentsRequest{})
			return err
		},
		"plan on behalf": func() error {
			_, err := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student})
			return err
		},
		"teacher week": func() error {
			_, err := teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{})
			return err
		},
		"teacher offering": func() error {
			_, err := teacher.GetTeacherOffering(w.as(w.teacher), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
			return err
		},
		"student week": func() error {
			_, err := teacher.GetStudentWeekPlan(w.as(w.teacher), &epochsv1.GetStudentWeekPlanRequest{StudentId: w.student, EpochId: epoch})
			return err
		},
		"overview": func() error {
			_, err := admin.GetEnrolmentOverview(w.as(w.admin), &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch})
			return err
		},
		"offering enrolments": func() error {
			_, err := admin.GetOfferingEnrolments(w.as(w.admin), &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: w.offering})
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err != nil {
			t.Fatalf("%s before the fault: %v", name, err)
		}
	}
	for _, table := range []string{"student_enrollments", "classes", "school_levels", "time_grids", "student_grid_unlocks", "enrolments", "epoch_plans",
		"module_offering_teachers", "module_offerings", "epochs", "student_guardians"} {
		t.Run(table, func(t *testing.T) {
			if _, err := w.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := w.pool.Exec(context.Background(), `ALTER TABLE gone_`+table+` RENAME TO `+table); err != nil {
					t.Fatal(err)
				}
			}()
			failed := 0
			for name, call := range calls {
				if err := call(); err != nil {
					if code(err) != codes.Internal {
						t.Errorf("%s without %s: %v", name, table, err)
					}
					failed++
				}
			}
			if failed == 0 {
				t.Errorf("no call failed without %s", table)
			}
		})
	}
}
