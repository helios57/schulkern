package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// *Bitte abmelden* (slice 2F.9; REQ-CUST-ACAD-018; UJ-16.S50, E40): a teacher's request on the completion sheet is the to-do *Abmelden*
// of the coach and her deputy, shows beside the cell of the coach's plan, and the coach's *Abmelden* ends the enrolment as REMOVED
// although the epoch runs.

// ask marks the enrolment as the teacher's request, as a sheet saved with REMOVAL_REQUESTED holds it.
func (w *decideWorld) ask(enrolment, teacher, comment string) {
	w.t.Helper()
	w.mustExec(`INSERT INTO module_completions (enrolment_id, status, comment, recorded_by, recorded_at, upgrades)
		VALUES ($1::uuid, 'REMOVAL_REQUESTED', $3, $2::uuid, $4, '')
		ON CONFLICT (enrolment_id) DO UPDATE SET status = 'REMOVAL_REQUESTED', comment = $3`, enrolment, teacher, comment, w.clock.Now())
}

func (w *decideWorld) todo(who string) []*epochsv1.RemovalToDo {
	w.t.Helper()
	got, err := plans.NewTeacherService(w.svc).GetTeacherWeek(w.as(who), &epochsv1.GetTeacherWeekRequest{})
	if err != nil {
		w.t.Fatal(err)
	}
	return got.RemovalsToDo
}

func TestRemovalRequested_coachRemovesIt(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	held, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	keep, err := w.enrol(student, w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	w.confirmPlan(w.studentUser)
	epoch, _ := w.closes()
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(e.First.Add(57 * time.Hour))
	deputy := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid, $4::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), w.teacher, w.coach, w.outsider)
	w.mustExec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange($3::date, $4::date), $5)`,
		w.coach, deputy, e.First.Format(time.DateOnly), e.Last.Format(time.DateOnly), w.clock.Now())

	// Nothing asked: no to-do.
	if len(w.todo(w.coach)) != 0 {
		t.Fatal("a to-do without a request")
	}
	w.ask(held.Enrolment.Id, w.teacher, "Falsch eingeschrieben, er hatte das Modul schon.")
	for who, want := range map[string]int{w.coach: 1, deputy: 1, w.teacher: 0, w.outsider: 0, w.admin: 0} {
		if got := w.todo(who); len(got) != want {
			t.Errorf("to-do of %s: %v", who, got)
		}
	}
	if got := w.todo(w.coach); got[0].EnrolmentId != held.Enrolment.Id || got[0].Name == "" || got[0].Title == "" {
		t.Errorf("to-do: %v", got)
	}
	// The coach's plan shows the request with the teacher and the comment; a teacher who is no coach of the student is refused (the family's plan messages have no such field).
	coachSvc := plans.NewCoachService(w.svc)
	view, err := coachSvc.GetCoacheePlan(w.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.student})
	if err != nil || len(view.RemovalRequests) != 1 || view.RemovalRequests[0].EnrolmentId != held.Enrolment.Id ||
		view.RemovalRequests[0].Comment != "Falsch eingeschrieben, er hatte das Modul schon." || view.RemovalRequests[0].TeacherName == "" {
		t.Fatalf("the coach's plan: %v %v", view, err)
	}
	if _, err := coachSvc.GetCoacheePlan(w.as(w.outsider), &epochsv1.GetCoacheePlanRequest{StudentId: w.student}); err == nil {
		t.Error("a teacher who is no coach reads the plan with its requests")
	}

	// E40: neither the teacher nor the student removes it, the secretary neither; the request stays and nobody is told.
	before := w.count(`SELECT count(*) FROM notifications`)
	if _, err := w.withdraw(w.teacher, held.Enrolment.Id, nil); code(err) != codes.PermissionDenied || message(err) != plans.ReasonPlanConfirmed {
		t.Errorf("the teacher: %v", err)
	}
	if _, err := w.withdraw(w.secretary(), held.Enrolment.Id, nil); code(err) != codes.PermissionDenied || message(err) != plans.ReasonPlanConfirmed {
		t.Errorf("the secretary: %v", err)
	}
	if _, err := w.withdraw(w.studentUser, held.Enrolment.Id, nil); code(err) != codes.FailedPrecondition || message(err) != plans.ReasonPlanConfirmed {
		t.Errorf("the student: %v", err)
	}
	if w.count(`SELECT count(*) FROM notifications`) != before || len(w.todo(w.coach)) != 1 || w.cancelReason(held.Enrolment.Id) != "" {
		t.Fatal("a refusal changed something")
	}

	// The coach's Abmelden: at once, without a reason, the plan stays confirmed, the hint is only a hint; REMOVED although the epoch runs.
	got, err := w.withdraw(w.coach, held.Enrolment.Id, nil)
	if err != nil || len(got.Plan.Enrolments) != 1 || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the coach's removal: %v %v", got, err)
	}
	if w.cancelReason(held.Enrolment.Id) != "REMOVED" {
		t.Fatalf("cancel_reason %q, want REMOVED", w.cancelReason(held.Enrolment.Id))
	}
	if len(w.todo(w.coach)) != 0 || len(w.todo(deputy)) != 0 {
		t.Error("the to-do stays after the removal")
	}
	view, err = coachSvc.GetCoacheePlan(w.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.student})
	if err != nil || len(view.RemovalRequests) != 0 {
		t.Fatalf("the request after the removal: %v %v", view, err)
	}
	// The student and the teacher are told once, like for any removal from a confirmed plan; the coach who acted is not.
	if w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 1 || w.noticeCount(plans.KindStaffEnrolment, w.teacher) != 1 || w.noticeCount(plans.KindStaffEnrolment, w.coach) != 0 {
		t.Error("who is told")
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND NOT override`) != 1 {
		t.Error("one audit row")
	}
	// An enrolment without a request ends as WITHDRAWN while the epoch runs, as before.
	if _, err := w.withdraw(w.coach, keep.Enrolment.Id, nil); err != nil || w.cancelReason(keep.Enrolment.Id) != "WITHDRAWN" {
		t.Errorf("without a request: %v %q", err, w.cancelReason(keep.Enrolment.Id))
	}
}

// A request stays a to-do after its epoch, because a sheet may be filled in weeks later, until the coach takes the student out.
func TestRemovalRequested_staysAfterTheEpochUntilTheCoachActs(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	w.confirmPlan(w.studentUser)
	w.ask(held.Enrolment.Id, w.teacher, "")
	if len(w.todo(w.coach)) != 1 {
		t.Fatal("the request before the end of the epoch")
	}
	epoch, _ := w.closes()
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(e.Last.AddDate(0, 0, 3).Add(9 * time.Hour))
	if len(w.todo(w.coach)) != 1 {
		t.Error("the request is gone with the epoch")
	}
	if _, err := w.svc.Withdraw(w.as(w.coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: held.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if len(w.todo(w.coach)) != 0 {
		t.Error("the enrolment is gone and still a to-do")
	}
}

// RemoveFromSeries: the epoch a teacher reported with *Bitte abmelden* ends REMOVED, the later epochs follow the rule (WITHDRAWN for a
// running epoch, REMOVED for one that has not started) — here the reported epoch is the running one.
func TestRemovalRequested_seriesEndsTheReportedEpochAsRemoved(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.clock.Set(time.Date(2026, 8, 20, 9, 0, 0, 0, clock.Zurich))
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	coachID := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, noraID)
	three, four := s.offerInEpoch(3, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(4, "Zeichnen", 2, 3, 3, 0)
	if err := s.wholeSeries(three, four); err != nil {
		t.Fatal(err)
	}
	if _, err := s.enrol(nora, three, ""); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 1, 12, 9, 0, 0, 0, clock.Zurich))
	enrolment := s.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, noraID, three)
	s.mustExec(`INSERT INTO module_completions (enrolment_id, status, comment, recorded_by, recorded_at, upgrades) VALUES ($1::uuid, 'REMOVAL_REQUESTED', '', $2::uuid, $3, '')`,
		enrolment, s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`), s.clock.Now())
	if _, err := s.svc.RemoveFromSeries(s.as(coachID), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: noraID, OfferingId: four, FromEpochNumber: 3, Reason: "Falsch eingeschrieben"}); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range []string{three, four} {
		got[o] = s.id(`SELECT coalesce(en.cancel_reason, '') FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, noraID, o)
	}
	if got[three] != "REMOVED" || got[four] != "REMOVED" {
		t.Errorf("the reported epoch and the later one: %v", got)
	}
}

// UJ-16.E61: after the last day of the school year the plans of the year are read-only, but what a sheet reports in the summer the coach of
// the year still takes out; the module without a completion stays on its teacher's list.
func TestRemovalRequested_inTheSummer(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	held, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	history := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	if _, err := w.enrol(student, history, ""); err != nil {
		t.Fatal(err)
	}
	w.ask(held.Enrolment.Id, w.teacher, "Er war nie da.")
	w.clock.Set(w.last().Add(3 * 24 * time.Hour))
	if got := w.todo(w.coach); len(got) != 1 || got[0].EnrolmentId != held.Enrolment.Id {
		t.Fatalf("the coach's list in the summer: %v", got)
	}
	open, err := plans.NewTeacherService(w.svc).GetTeacherWeek(w.as(w.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, history)), &epochsv1.GetTeacherWeekRequest{})
	if err != nil || len(open.CompletionsToRecord) != 1 || open.CompletionsToRecord[0].OfferingId != history {
		t.Errorf("the teacher's open completions in the summer: %v %v", open.GetCompletionsToRecord(), err)
	}
	take := func(who string) error {
		return second(w.svc.Withdraw(w.as(who), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: held.Enrolment.Id}))
	}
	if err := take(w.outsider); err == nil {
		t.Error("a teacher who is not her coach took it out")
	}
	if err := take(w.coach); err != nil {
		t.Fatalf("the coach in the summer: %v", err)
	}
	if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CANCELLED' AND cancel_reason = 'REMOVED'`, held.Enrolment.Id); n != 1 {
		t.Error("the enrolment is not removed")
	}
	if got := w.todo(w.coach); len(got) != 0 {
		t.Errorf("still on the list: %v", got)
	}
}

// last is the last day of the school year.
func (w *decideWorld) last() time.Time {
	w.t.Helper()
	var day time.Time
	if err := w.pool.QueryRow(context.Background(), `SELECT upper(period) - 1 FROM academic_years ORDER BY upper(period) DESC LIMIT 1`).Scan(&day); err != nil {
		w.t.Fatal(err)
	}
	return day
}
