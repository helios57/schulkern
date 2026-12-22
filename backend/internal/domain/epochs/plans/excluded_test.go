package plans_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.S22 (slice 2G.6): a module that does not count keeps its enrolment and is in no sum of the plan: neither its hours nor its module, for
// the student and in the coach's list; removing it never warns that the plan is too small.
func TestExcludedModuleInThePlan(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	student := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	for _, o := range []string{math, history} {
		if _, err := s.enrol(nora, o, ""); err != nil {
			t.Fatal(err)
		}
	}
	plan := func() *epochsv1.Plan {
		t.Helper()
		got, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Plan
	}
	of := func(title string) int32 {
		var n int32
		if err := s.pool.QueryRow(t.Context(), `SELECT (workload_ws * 10)::integer FROM modules WHERE title = $1`, title).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	both, only := of("Mathematik: Prozentrechnen")+of("Geschichte: Entdeckungen"), of("Mathematik: Prozentrechnen")
	if p := plan(); p.TotalTenths != both || p.ModuleCount != 2 {
		t.Fatalf("before: %d tenths, %d modules, want %d", p.TotalTenths, p.ModuleCount, both)
	}
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE title = 'Geschichte: Entdeckungen'`)
	p := plan()
	if p.TotalTenths != only || p.ModuleCount != 1 || len(p.Enrolments) != 2 {
		t.Errorf("marked: %d tenths, %d modules, %d enrolments, want %d", p.TotalTenths, p.ModuleCount, len(p.Enrolments), only)
	}
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range grid.Offerings {
		if o.ExcludedFromEvaluation != (o.Id == history) {
			t.Errorf("%s carries the mark: %v", o.ModuleTitle, o.ExcludedFromEvaluation)
		}
	}
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
	list, err := plans.NewCoachService(s.svc).ListCoachees(s.as(coach), &epochsv1.ListCoacheesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Coachees {
		if c.StudentId == student && c.TotalTenths != only {
			t.Errorf("the coach's list: %d", c.TotalTenths)
		}
	}
	// The plan is confirmed and stands below its lowest value: taking history out changes no sum and warns of nothing, taking mathematics out does.
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
	out := func(offering string) []string {
		t.Helper()
		id := ""
		for _, e := range plan().Enrolments {
			if e.OfferingId == offering {
				id = e.Id
			}
		}
		got, err := s.svc.Withdraw(s.as(coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: id, StudentId: student})
		if err != nil {
			t.Fatal(err)
		}
		return got.Warnings
	}
	if w := out(history); len(w) != 0 {
		t.Errorf("a module that does not count: %v", w)
	}
	if w := out(math); len(w) != 1 || w[0] != plans.WarnWorkloadLow {
		t.Errorf("a module that counts: %v", w)
	}
}
