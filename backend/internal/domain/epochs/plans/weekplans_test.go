package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Week plans for coaches and teachers (slice 2D.9; REQ-CUST-ACAD-040, -041; UJ-16.S30, S31, E21, E22): the coach
// of today reads her coachees' plans in any epoch of any school year and acts on those of the current school year;
// a former coach and every other teacher read any student's plan without actions; reading tells nobody.

// offerIn creates and releases an offering of a module in the epoch with the number, as the school admin.
func (s *site) offerIn(epoch int, module string, weekday, window int) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, epoch),
			Weekday: int32(weekday), FirstWindow: int32(window), LastWindow: int32(window)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id
}

// coacheeOf finds a student in the coach's list.
func coacheeOf(list *epochsv1.ListCoacheesResponse, student string) *epochsv1.Coachee {
	for _, c := range list.Coachees {
		if c.StudentId == student {
			return c
		}
	}
	return nil
}

// UJ-16.S30 UJ-16.E21
func TestWeekPlans_coachInEveryEpoch(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	user := func(first, last string) string {
		return s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last)
	}
	lukas, petra, simon := user("Lukas", "Meier"), user("Petra", "Lang"), user("Simon", "Hunziker")
	yara := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Yara' AND last_name = 'Sommer'`)
	yaraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, yara)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	epoch1 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)

	// Epoch 1: Yara picks Kochen in its window, submits, and Petra Lang, her coach then, confirms the plan.
	cooking := s.offerIn(1, "Holzwerkstatt III", 1, 2)
	s.clock.Set(time.Date(2026, 7, 25, 10, 0, 0, 0, clock.Zurich))
	if _, err := s.enrol(s.as(yaraUser), cooking, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(s.as(yaraUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: epoch1}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 8, 20, 10, 0, 0, 0, clock.Zurich))
	if _, err := coach.ConfirmPlan(s.as(petra), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, OverrideReason: "Epoche 1"}); err != nil {
		t.Fatal(err)
	}
	// On 2026-10-12 the office has moved Yara to Lukas Meier.
	s.clock.Set(time.Date(2026, 10, 12, 10, 0, 0, 0, clock.Zurich))
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, yara, lukas)
	notices := s.count(`SELECT count(*) FROM notifications`)
	audits := s.count(`SELECT count(*) FROM admin_audit_log`)

	// The list of Epoch 1, which is over: eleven coachees, Yara's plan confirmed; the epoch choice lists every epoch
	// of the school year, the current year first.
	list, err := coach.ListCoachees(s.as(lukas), &epochsv1.ListCoacheesRequest{EpochId: epoch1})
	if err != nil || len(list.Coachees) != 11 || list.Epoch.Id != epoch1 || list.Epoch.State != epochsv1.EpochState_EPOCH_STATE_DONE {
		t.Fatalf("Epoch 1: %v %v", list, err)
	}
	if c := coacheeOf(list, yara); c == nil || !c.HasPlan || c.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("Yara's row: %v", c)
	}
	if len(list.Epochs) != 5 || !list.Epochs[0].CurrentYear || list.Epochs[0].Epoch.Number != 1 || list.Epochs[0].YearFirstDay.GetYear() != 2026 {
		t.Fatalf("the epoch choice: %v", list.Epochs)
	}
	// Her detail: the week of Epoch 1, confirmed by Petra Lang, her coach of today; an epoch of the current
	// school year takes the actions.
	plan, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: yara, EpochId: epoch1})
	if err != nil || !plan.HasPlan || plan.ReadOnly || plan.Plan.ConfirmedByName != "Petra Lang" || plan.CoachName != "Lukas Meier" ||
		plan.ClassName != "OS 8/9" || len(plan.Plan.Enrolments) != 1 || plan.Grid.Epoch.Id != epoch1 {
		t.Fatalf("Yara's Epoch 1: %v %v", plan, err)
	}
	// Epoch 3 has not started: Nora has no plan yet.
	if got, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: nora, EpochId: epoch3}); err != nil || got.HasPlan || got.ReadOnly {
		t.Fatalf("Nora's Epoch 3: %v %v", got, err)
	}
	// Reading told nobody and wrote no audit row.
	if s.count(`SELECT count(*) FROM notifications`) != notices || s.count(`SELECT count(*) FROM admin_audit_log`) != audits {
		t.Fatal("reading wrote a notice or an audit row")
	}

	// UJ-16.E21: Petra Lang, her former coach, reads no coach view and acts on nothing; nor does Simon Hunziker.
	for name, err := range map[string]error{
		"Petra reads":   second(coach.GetCoacheePlan(s.as(petra), &epochsv1.GetCoacheePlanRequest{StudentId: yara, EpochId: epoch1})),
		"Petra returns": second(coach.ReturnPlan(s.as(petra), &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, Note: "n"})),
		"Petra's band":  second(coach.SetTargetBand(s.as(petra), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, Band: 1})),
		"Simon":         second(coach.ConfirmPlan(s.as(simon), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, OverrideReason: "r"})),
	} {
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if c := coacheeOf(must(coach.ListCoachees(s.as(petra), &epochsv1.ListCoacheesRequest{EpochId: epoch1})), yara); c != nil {
		t.Error("Yara is still in Petra's list")
	}
	// Petra reads it as every teacher does, without actions.
	teacher := plans.NewTeacherService(s.svc)
	read, err := teacher.GetStudentWeekPlan(s.as(petra), &epochsv1.GetStudentWeekPlanRequest{StudentId: yara, EpochId: epoch1})
	if err != nil || !read.Plan.View.ReadOnly || read.Plan.View.Plan.ConfirmedByName != "Petra Lang" || read.Plan.View.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("Petra reads Yara's Epoch 1: %v %v", read, err)
	}
	if s.count(`SELECT count(*) FROM notifications`) != notices {
		t.Fatal("a refused command told somebody")
	}
	// The coach of today acts on a past epoch of the current school year (no extra stop, REQ-CUST-ACAD-040); only its target stays as it
	// was (UJ-16.E83).
	if _, err := coach.SetTargetBand(s.as(lukas), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, Band: 2}); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "epoch_over" {
		t.Fatalf("Lukas sets the band of Epoch 1: %v", err)
	}
	if _, err := coach.ReturnPlan(s.as(lukas), &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: yara, EpochId: epoch1, Note: "Bitte ansehen"}); err != nil {
		t.Fatalf("Lukas returns the plan of Epoch 1: %v", err)
	}
}

// must is the answer of a call that must not fail.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// UJ-16.S30: a plan of another school year shows without actions, on the class of that year; a change of it is
// NOT_FOUND "epoch" (only the current school year changes).
func TestWeekPlans_otherSchoolYears(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	// The school year 2025/26 with one epoch and Nora's confirmed plan in it, in the class 5./6. Klasse of that
	// year; and 2027/28 with one epoch.
	old := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2025/26', '[2025-08-18,2026-07-04)', '2026-08-17') RETURNING academic_year_id::text`)
	later := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2026-08-17') RETURNING academic_year_id::text`)
	epoch := func(year, from, to string) string {
		return s.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
			VALUES ($1::uuid, 1, daterange($2::date, $3::date), tstzrange($2::date - 20, $2::date - 10), daterange($3::date - 5, $3::date), 1)
			RETURNING epoch_id::text`, year, from, to)
	}
	oldEpoch, laterEpoch := epoch(old, "2025-08-18", "2025-10-10"), epoch(later, "2027-08-16", "2027-10-08")
	class := s.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) VALUES ($1::uuid, '5./6. Klasse', $2::uuid) RETURNING class_id::text`, old, lukas)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id) VALUES ($1::uuid, '[2025-08-18,2026-07-04)', 8, $2::uuid, $3::uuid)`, nora, class, lukas)
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at, confirmed_by, confirmed_at)
		VALUES ($1::uuid, $2::uuid, 'CONFIRMED', 16, 18, '2025-08-01', '2025-08-01', $3::uuid, '2025-08-01')`, nora, oldEpoch, lukas)

	list, err := coach.ListCoachees(s.as(lukas), &epochsv1.ListCoacheesRequest{EpochId: oldEpoch})
	if err != nil || list.Epoch.Id != oldEpoch || coacheeOf(list, nora).State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the list of 2025/26: %v %v", list, err)
	}
	// The choice: 2026/27 first, then 2027/28, then 2025/26.
	if n := len(list.Epochs); n != 7 || list.Epochs[5].Epoch.Id != laterEpoch || list.Epochs[6].Epoch.Id != oldEpoch || list.Epochs[6].CurrentYear || !list.Epochs[0].CurrentYear {
		t.Fatalf("the epoch choice: %v", list.Epochs)
	}
	got, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: nora, EpochId: oldEpoch})
	if err != nil || !got.ReadOnly || got.ClassName != "5./6. Klasse" || got.Plan.ConfirmedByName != "Lukas Meier" || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("Nora's plan of 2025/26: %v %v", got, err)
	}
	if got, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: nora, EpochId: laterEpoch}); err != nil || !got.ReadOnly || got.HasPlan {
		t.Fatalf("Nora's plan of 2027/28: %v %v", got, err)
	}
	for _, e := range []string{oldEpoch, laterEpoch} {
		for name, err := range map[string]error{
			"return":  second(coach.ReturnPlan(s.as(lukas), &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, EpochId: e, Note: "n"})),
			"band":    second(coach.SetTargetBand(s.as(lukas), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: nora, EpochId: e, Band: 2})),
			"confirm": second(coach.ConfirmPlan(s.as(lukas), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, EpochId: e, OverrideReason: "r"})),
		} {
			if code(err) != codes.NotFound {
				t.Errorf("%s in another year: %v", name, err)
			}
		}
	}
	// Without a current school year every epoch is read-only.
	s.clock.Set(time.Date(2029, 1, 10, 10, 0, 0, 0, clock.Zurich))
	if got, err := coach.ListCoachees(s.as(lukas), &epochsv1.ListCoacheesRequest{EpochId: oldEpoch}); err != nil || len(got.Epochs) != 7 || got.Epochs[0].CurrentYear {
		t.Fatalf("no current year: %v %v", got, err)
	}
}

// UJ-16.S31 UJ-16.E22
func TestWeekPlans_everyTeacherReads(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	teacher := plans.NewTeacherService(s.svc)
	coach := plans.NewCoachService(s.svc)
	user := func(first, last string) string {
		return s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last)
	}
	lukas, simon := user("Lukas", "Meier"), user("Simon", "Hunziker")
	admin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	sofia := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Sofia' AND last_name = 'Berisha'`)
	sofiaUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, sofia)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	mirjam := s.user("mirjam@example.ch")
	holz := s.offer("Holzwerkstatt II", 2, 4, 5, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	// A personal offering for Sofia, Fri W1, which she takes.
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	made, err := s.off.CreateOffering(s.as(admin), &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 5, FirstWindow: 1, LastWindow: 1,
			PersonalForStudentId: sofia}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(s.as(admin), &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		t.Fatal(err)
	}
	personal := made.Offering.Id
	for _, o := range []string{holz, history, personal} {
		if _, err := s.enrol(s.as(sofiaUser), o, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.svc.SubmitPlan(s.as(sofiaUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	notices := s.count(`SELECT count(*) FROM notifications`)
	audits := s.count(`SELECT count(*) FROM admin_audit_log`)

	// The search: name and class of students enrolled today.
	found, err := teacher.FindStudents(s.as(lukas), &epochsv1.FindStudentsRequest{Query: " ben "})
	if err != nil || len(found.Students) == 0 {
		t.Fatalf("find ben: %v %v", found, err)
	}
	ben := slices.IndexFunc(found.Students, func(o *epochsv1.StudentOption) bool { return o.Name == "Ben Kaufmann" })
	if ben < 0 || found.Students[ben].ClassName != "5./6. Klasse" {
		t.Fatalf("Ben Kaufmann · 5./6. Klasse: %v", found.Students)
	}
	if got, err := teacher.FindStudents(s.as(lukas), &epochsv1.FindStudentsRequest{Query: "  "}); err != nil || len(got.Students) != 0 {
		t.Fatalf("an empty search: %v %v", got, err)
	}
	if got, err := teacher.FindStudents(s.as(lukas), &epochsv1.FindStudentsRequest{Query: "e"}); err != nil || len(got.Students) != 20 {
		t.Fatalf("at most 20 hits: %d %v", len(got.Students), err)
	}

	// Sofia's plan as her coach sees it, read-only, her personal offering in the grid, the plan and the total.
	read, err := teacher.GetStudentWeekPlan(s.as(lukas), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia})
	if err != nil {
		t.Fatal(err)
	}
	view := read.Plan.View
	viaCoach := must(coach.GetCoacheePlan(s.as(simon), &epochsv1.GetCoacheePlanRequest{StudentId: sofia}))
	if !view.ReadOnly || viaCoach.ReadOnly || view.Name != "Sofia Berisha" || view.ClassName != "OS 8/9" || view.CoachName != "Simon Hunziker" ||
		view.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED || len(view.Plan.Enrolments) != 3 || view.Plan.TotalTenths != viaCoach.Plan.TotalTenths ||
		len(view.Grid.Offerings) != len(viaCoach.Grid.Offerings) || view.Grid.Epoch.Number != 2 {
		t.Fatalf("Sofia's plan for Lukas: %v", view)
	}
	if !slices.ContainsFunc(view.Grid.Offerings, func(o *epochsv1.Offering) bool { return o.Id == personal }) {
		t.Fatal("the personal offering is missing from the view")
	}
	// Its weekly hours count in her total and against her band.
	own := s.count(`SELECT (workload_ws * 10)::integer FROM module_offerings WHERE offering_id = $1::uuid`, personal)
	all := s.count(`SELECT sum((workload_ws * 10)::integer)::integer FROM module_offerings WHERE offering_id = ANY($1::uuid[])`,
		[]string{holz, history, personal})
	if own == 0 || int(view.Plan.TotalTenths) != all {
		t.Fatalf("the total %d holds the personal offering's %d of %d", view.Plan.TotalTenths, own, all)
	}
	// The school admin reads it as well.
	if _, err := teacher.GetStudentWeekPlan(s.as(admin), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia}); err != nil {
		t.Fatal(err)
	}
	// Lukas reads her grid with the personal offering (PlanService.GetWeekGrid).
	grid, err := s.svc.GetWeekGrid(s.as(lukas), &epochsv1.GetWeekGridRequest{StudentId: sofia})
	if err != nil || !slices.ContainsFunc(grid.Offerings, func(o *epochsv1.Offering) bool { return o.Id == personal }) {
		t.Fatalf("Lukas reads Sofia's grid: %v %v", grid, err)
	}
	// Reading tells nobody and writes no audit row.
	if s.count(`SELECT count(*) FROM notifications`) != notices || s.count(`SELECT count(*) FROM admin_audit_log`) != audits {
		t.Fatal("reading wrote a notice or an audit row")
	}

	// UJ-16.E22: no command for Lukas; families of other children are refused.
	handarbeit := s.offer("Zeichnen", 2, 3, 3, 0, true)
	for name, err := range map[string]error{
		"confirm":                    second(coach.ConfirmPlan(s.as(lukas), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: sofia, OverrideReason: "r"})),
		"return":                     second(coach.ReturnPlan(s.as(lukas), &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: sofia, Note: "n"})),
		"enrol":                      second(s.svc.Enrol(s.as(lukas), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: sofia, OfferingId: handarbeit})),
		"Nora":                       second(teacher.GetStudentWeekPlan(s.as(noraUser), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia})),
		"Mirjam":                     second(teacher.GetStudentWeekPlan(s.as(mirjam), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia})),
		"grid":                       second(s.svc.GetWeekGrid(s.as(noraUser), &epochsv1.GetWeekGridRequest{StudentId: sofia})),
		"unknown":                    second(teacher.GetStudentWeekPlan(s.as(lukas), &epochsv1.GetStudentWeekPlanRequest{StudentId: key()})),
		"grid of an unknown student": second(s.svc.GetWeekGrid(s.as(lukas), &epochsv1.GetWeekGridRequest{StudentId: key()})),
	} {
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, handarbeit) != 0 {
		t.Fatal("Lukas enrolled Sofia")
	}
	if _, err := teacher.GetStudentWeekPlan(s.as(lukas), &epochsv1.GetStudentWeekPlanRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad student ID: %v", err)
	}
	if _, err := teacher.GetStudentWeekPlan(s.as(lukas), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia, EpochId: key()}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	if _, err := teacher.GetStudentWeekPlan(context.Background(), &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := teacher.FindStudents(context.Background(), &epochsv1.FindStudentsRequest{Query: "ben"}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}

	// When Simon Hunziker confirms, the live event reaches every teacher (IDs only) and the circle, not the
	// families of other children.
	if _, err := coach.ConfirmPlan(s.as(simon), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: sofia, OverrideReason: "r"}); err != nil {
		t.Fatal(err)
	}
	var scopes []string
	if err := s.pool.QueryRow(context.Background(), `SELECT scopes FROM domain_events WHERE type = $1 AND entity_id = $2::uuid ORDER BY event_id DESC LIMIT 1`,
		plans.PlanEventType, sofia).Scan(&scopes); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(scopes, "teachers") || !slices.Contains(scopes, "user:"+sofiaUser) || slices.Contains(scopes, "user:"+mirjam) || slices.Contains(scopes, "school") {
		t.Fatalf("the scopes of PlanChanged: %v", scopes)
	}
}

// A table that cannot be read makes the teacher's reads INTERNAL.
func TestWeekPlans_failures(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"students", "student_enrollments", "academic_years", "epochs", "time_windows", "epoch_plans", "level_workload_bands", "module_offerings", "users"} {
		t.Run(table, func(t *testing.T) {
			s := newSite(t)
			teacher := plans.NewTeacherService(s.svc)
			coach := plans.NewCoachService(s.svc)
			lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
			sofia := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Sofia' AND last_name = 'Berisha'`)
			nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
			if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, err := range []error{
				second(teacher.FindStudents(lukas, &epochsv1.FindStudentsRequest{Query: "ben"})),
				second(teacher.GetStudentWeekPlan(lukas, &epochsv1.GetStudentWeekPlanRequest{StudentId: sofia})),
				second(coach.ListCoachees(lukas, &epochsv1.ListCoacheesRequest{})),
				second(coach.GetCoacheePlan(lukas, &epochsv1.GetCoacheePlanRequest{StudentId: nora})),
				second(s.svc.GetWeekGrid(lukas, &epochsv1.GetWeekGridRequest{StudentId: sofia})),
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
