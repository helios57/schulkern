package plans_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The coach's work on her coachees' plans (slice 2C.1) against a clone of the fixtures: the list, the
// plan as a week, confirm (below the minimum only with a reason), return with a note, the target band,
// and who may act.

func (s *site) auditRows(action string) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM admin_audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func TestCoach(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	petra := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	karin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	ctx, other, admin := s.as(lukas), s.as(petra), s.as(karin)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	mirjam := s.user("mirjam@example.ch")

	// The list: ten coachees of Lukas, none with a plan; the bands and the minimum come from the level of each.
	list, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})
	if err != nil || len(list.Coachees) != 10 || list.Epoch == nil {
		t.Fatalf("list: %v %v", list, err)
	}
	for _, c := range list.Coachees {
		if c.HasPlan || c.BelowMinimum || c.State != epochsv1.PlanState_PLAN_STATE_DRAFT || c.TargetMinTenths != 160 || len(c.Bands) != 3 || c.MinimumTenths != 160 {
			t.Fatalf("a coachee without a plan: %v", c)
		}
	}
	if got, err := coach.ListCoachees(other, &epochsv1.ListCoacheesRequest{EpochId: list.Epoch.Id}); err != nil || len(got.Coachees) == 0 || got.Coachees[0].StudentId == nora {
		t.Fatalf("Petra's own coachees: %v %v", got, err)
	}
	if _, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad epoch: %v", err)
	}

	// Nora submits a plan of one module (1.5 WS: below the minimum of 16).
	if _, err := s.enrol(s.as(noraUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(s.as(noraUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	var row *epochsv1.Coachee
	list, _ = coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})
	for _, c := range list.Coachees {
		if c.StudentId == nora {
			row = c
		}
	}
	if row == nil || !row.HasPlan || row.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED || !row.BelowMinimum || row.TotalTenths != 15 {
		t.Fatalf("Nora's row: %v", row)
	}

	// The plan as a week, with the windows, the offerings and the band the plan holds.
	plan, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: nora})
	if err != nil || !plan.HasPlan || plan.Band != 1 || len(plan.Grid.Windows) == 0 || len(plan.Grid.Offerings) == 0 || plan.Name == "" || plan.FirstName == "" {
		t.Fatalf("the plan: %v %v", plan, err)
	}

	// Only her coach (and the school admin) acts: everyone else is PERMISSION_DENIED.
	for name, err := range map[string]error{
		"get":     second(coach.GetCoacheePlan(other, &epochsv1.GetCoacheePlanRequest{StudentId: nora})),
		"confirm": second(coach.ConfirmPlan(other, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "r"})),
		"return":  second(coach.ReturnPlan(other, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "n"})),
		"band":    second(coach.SetTargetBand(other, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2})),
		"unknown": second(coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: key()})),
	} {
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Error("a bad student ID")
	}
	if _, err := coach.GetCoacheePlan(context.Background(), &epochsv1.GetCoacheePlanRequest{StudentId: nora}); code(err) != codes.Unauthenticated {
		t.Error("no session")
	}
	if _, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: nora, EpochId: key()}); code(err) != codes.NotFound {
		t.Error("an unknown epoch")
	}

	// The target band: one of the three; the student and her mother are told, the coach is not.
	if _, err := coach.SetTargetBand(ctx, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 4}); code(err) != codes.InvalidArgument {
		t.Fatalf("a fourth band: %v", err)
	}
	set, err := coach.SetTargetBand(ctx, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2})
	if err != nil || set.Plan.TargetMinTenths != 220 || set.Plan.TargetMaxTenths != 240 || set.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED {
		t.Fatalf("band 2: %v %v", set, err)
	}
	if s.notices(noraUser, plans.KindPlanBand) != 1 || s.notices(mirjam, plans.KindPlanBand) != 1 || s.notices(lukas, plans.KindPlanBand) != 0 {
		t.Fatal("the band notices")
	}
	if _, err := coach.SetTargetBand(ctx, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2}); err != nil || s.notices(noraUser, plans.KindPlanBand) != 1 {
		t.Fatalf("the same band again tells nobody: %v", err)
	}

	// Confirming below the minimum needs a reason; with one the plan is confirmed with the override and
	// one audit row, and the family is told.
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora}); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "workload_low") {
		t.Fatalf("no reason: %v", err)
	}
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: strings.Repeat("x", 501)}); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	k := key()
	done, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: k, StudentId: nora, OverrideReason: "schriftliche Vereinbarung"})
	if err != nil || done.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || !done.Plan.Override {
		t.Fatalf("confirmed: %v %v", done, err)
	}
	if again, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: k, StudentId: nora, OverrideReason: "schriftliche Vereinbarung"}); err != nil || again.Plan.State != done.Plan.State || s.auditRows("PLAN_CONFIRMED_OVERRIDE") != 1 {
		t.Fatalf("a repeated tap: %v %v", again, err)
	}
	if s.notices(noraUser, plans.KindPlanConfirmed) != 1 || s.notices(mirjam, plans.KindPlanConfirmed) != 1 {
		t.Fatal("the confirm notices")
	}
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "r"}); code(err) != codes.FailedPrecondition {
		t.Fatal("confirming a confirmed plan")
	}

	// Sending back needs a note; the plan is a draft with it, the enrolments stay, a resubmit clears it.
	if _, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: " "}); code(err) != codes.InvalidArgument {
		t.Fatal("no note")
	}
	back, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "Magst du noch Lernzeit nehmen?"})
	if err != nil || back.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || !back.Plan.Returned || back.Plan.CoachNote == "" || len(back.Plan.Enrolments) != 1 || back.Plan.Override || back.Plan.ReturnedByName == "" {
		t.Fatalf("returned: %v %v", back, err)
	}
	if s.notices(noraUser, plans.KindPlanReturned) != 1 || s.notices(mirjam, plans.KindPlanReturned) != 1 {
		t.Fatal("the return notices")
	}
	if _, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "nochmals"}); code(err) != codes.FailedPrecondition {
		t.Fatal("returning a draft")
	}
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "r"}); code(err) != codes.FailedPrecondition {
		t.Fatal("confirming a draft")
	}
	list, _ = coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})
	for _, c := range list.Coachees {
		if c.StudentId == nora && !c.Returned {
			t.Fatalf("the list marks the returned plan: %v", c)
		}
	}
	if got, _ := s.svc.GetPlan(s.as(noraUser), &epochsv1.GetPlanRequest{}); !got.Plan.Returned || got.Plan.CoachNote == "" {
		t.Fatalf("Nora sees the note: %v", got.Plan)
	}
	if _, err := s.svc.SubmitPlan(s.as(noraUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(s.as(noraUser), &epochsv1.GetPlanRequest{}); got.Plan.Returned || got.Plan.CoachNote != "" {
		t.Fatalf("a resubmit clears the note: %v", got.Plan)
	}

	// The school admin acts for any student and the coach is told then.
	if _, err := coach.SetTargetBand(admin, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 3}); err != nil || s.notices(lukas, plans.KindPlanBand) != 1 {
		t.Fatalf("the admin's band: %v", err)
	}
	// A plan at or above the minimum is confirmed without a reason and without an audit row.
	s.exec(`UPDATE epoch_plans SET target_min_ws = 1 WHERE student_id = $1::uuid`, nora)
	s.exec(`UPDATE module_offerings SET workload_ws = 16 WHERE offering_id = $1::uuid`, math)
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: strings.Repeat("x", 501)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a note that is too long: %v", err)
	}
	if got, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: " Gut geplant. "}); err != nil || got.Plan.Override || s.auditRows("PLAN_CONFIRMED_OVERRIDE") != 1 ||
		got.Plan.CoachNote != "Gut geplant." || got.Plan.Returned {
		t.Fatalf("at the minimum, with a note: %v %v", got, err)
	}
	// The confirmed plan is binding for the student; once the coach sends it back she changes it again.
	if _, err := s.svc.Withdraw(s.as(noraUser), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: plan.Plan.Enrolments[0].Id}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a change of a confirmed plan: %v", err)
	}
	if _, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "Wie besprochen."}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Withdraw(s.as(noraUser), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: plan.Plan.Enrolments[0].Id}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(s.as(noraUser), &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || got.Plan.Override {
		t.Fatalf("a change after the return: %v", got.Plan)
	}
}

func TestCoachRenderers(t *testing.T) {
	t.Parallel()
	r := plans.CoachRenderers()
	student := &notify.Student{FirstName: "Nora", LastName: "Keller"}
	for kind, want := range map[string]string{
		plans.KindPlanConfirmed: "Plan bestätigt: Nora Keller, Epoche 2. «Noch Lernzeit?»",
		plans.KindPlanReturned:  "Plan zurückgegeben: Nora Keller, Epoche 2. «Noch Lernzeit?»",
		plans.KindPlanBand:      "Ziel von Nora Keller: 22–24 → 16,5 WS.",
	} {
		v := notify.View{Kind: kind, Student: student, Params: notify.Params{Before: "2", Message: "Noch Lernzeit?"}}
		if kind == plans.KindPlanBand {
			v.Params = notify.Params{Before: "220-240", After: "165-165"}
		}
		got := r[kind].Render(i18n.DeCH, v)
		if got.What != want || got.Topic != "Epochenplan" {
			t.Errorf("%s: %q", kind, got.What)
		}
	}
	plain := notify.View{Kind: plans.KindPlanConfirmed, Student: student, Params: notify.Params{Before: "2"}}
	if got := r[plans.KindPlanConfirmed].Render(i18n.DeCH, plain); got.What != "Plan bestätigt: Nora Keller, Epoche 2." {
		t.Errorf("a confirmation without a note: %q", got.What)
	}
	family := notify.View{Kind: plans.KindPlanBand, Student: &notify.Student{FirstName: "Nora", LastName: "Keller"}, Params: notify.Params{Before: "220-240", After: "280-280"}}
	family.Student.Sight.Guardian = true
	if got := r[plans.KindPlanBand].Render(i18n.En, family); got.What != "Target of Nora: 22–24 → 28 WS." {
		t.Errorf("a family in English: %q", got.What)
	}
	if got := r[plans.KindPlanBand].Render(i18n.En, notify.View{Kind: plans.KindPlanBand, Params: notify.Params{Before: "x", After: "y"}}); got.What != "" {
		t.Errorf("no student: %q", got.What)
	}
	bad := notify.View{Kind: plans.KindPlanBand, Student: student, Params: notify.Params{Before: "a-b", After: "225-"}}
	if got := r[plans.KindPlanBand].Render(i18n.DeCH, bad); !strings.Contains(got.What, "a-b → 225-") {
		t.Errorf("an unreadable band is shown as stored: %q", got.What)
	}
}

// A table that cannot be read or written makes the call INTERNAL, and a plan that was not saved yet is
// not submitted; a database that is gone answers INTERNAL everywhere.
func TestCoach_failures(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"time_windows", "module_offerings", "epoch_plans", "enrolments", "students", "epochs", "level_workload_bands", "notifications", "admin_audit_log", "domain_events", "processed_commands"} {
		t.Run(table, func(t *testing.T) {
			s := newSite(t)
			coach := plans.NewCoachService(s.svc)
			math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
			lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
			nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
			noraCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora))
			if _, err := s.enrol(noraCtx, math, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, err := range []error{
				second(coach.ListCoachees(lukas, &epochsv1.ListCoacheesRequest{})),
				second(coach.GetCoacheePlan(lukas, &epochsv1.GetCoacheePlanRequest{StudentId: nora})),
				second(coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "r"})),
				second(coach.ReturnPlan(lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "n"})),
				second(coach.SetTargetBand(lukas, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2})),
			} {
				if code(err) == codes.Internal {
					failed++
				}
			}
			if failed == 0 {
				t.Errorf("no call failed without %s", table)
			}
		})
	}
}

func TestCoach_plantedFailures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora))
	if _, err := s.enrol(noraCtx, math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	reset := func() {
		s.exec(`UPDATE epoch_plans SET state = 'SUBMITTED', coach_note = NULL, returned_at = NULL, target_min_ws = 16, target_max_ws = 18 WHERE student_id = $1::uuid`, nora)
	}
	reset()
	calls := map[string]func() error{
		"confirm": func() error {
			return second(coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "r"}))
		},
		"return": func() error {
			return second(coach.ReturnPlan(lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "n"}))
		},
		"band": func() error {
			return second(coach.SetTargetBand(lukas, &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2}))
		},
	}
	for _, c := range []struct {
		table, op string
		calls     []string
	}{
		{"epoch_plans", "UPDATE", []string{"confirm", "return", "band"}},
		{"admin_audit_log", "INSERT", []string{"confirm"}},
		{"notifications", "INSERT", []string{"confirm", "return", "band"}},
		{"domain_events", "INSERT", []string{"confirm", "return", "band"}},
	} {
		undo := s.plant(c.table, c.op)
		for _, name := range c.calls {
			if err := calls[name](); code(err) != codes.Internal {
				t.Errorf("%s with %s %s failing: %v", name, c.table, c.op, err)
			}
		}
		undo()
	}
	// Nothing was saved: the plan is still submitted.
	if got, _ := s.svc.GetPlan(noraCtx, &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED {
		t.Fatalf("rolled back: %v", got.Plan)
	}
	// A student whose plan row does not exist cannot be confirmed or returned.
	other := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	if _, err := coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: other, OverrideReason: "r"}); code(err) != codes.FailedPrecondition {
		t.Errorf("no plan: %v", err)
	}
	s.pool.Close()
	if _, err := coach.ListCoachees(lukas, &epochsv1.ListCoacheesRequest{}); code(err) != codes.Internal {
		t.Errorf("list without a database: %v", err)
	}
}

// A plan made later starts with the band the coach set on the student's latest plan.
func TestCoach_bandCarriesOver(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	if _, err := s.enrol(s.as(noraUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := coach.SetTargetBand(s.as(lukas), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, Band: 2}); err != nil {
		t.Fatal(err)
	}
	next := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	got, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: nora, EpochId: next})
	if err != nil || got.HasPlan || got.Plan.TargetMinTenths != 220 || got.Plan.TargetMaxTenths != 240 {
		t.Fatalf("Epoch 3 starts with the band 22-24: %v %v", got, err)
	}
}
