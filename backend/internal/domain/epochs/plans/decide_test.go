package plans_test

import (
	"time"

	"context"
	"github.com/helios57/schulkern/backend/internal/clock"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Deciding pending enrolments (slice 2C.2) against a clone of the fixtures: who may decide, accept and
// reject, the places, the notices and the teacher's week.

type decideWorld struct {
	*site
	offering, teacher, outsider, admin string
	student, studentUser, coach        string
}

// decideSite makes a limited offering (max places) of a module whose owner teaches it, and a student who
// is neither taught by the outsider nor coached by her.
func decideSite(t *testing.T, max int) *decideWorld {
	s := newSite(t)
	w := &decideWorld{site: s}
	w.offering = s.offer("Töpfern", 2, 3, 3, max, true)
	w.teacher = s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	w.studentUser = s.students(1)[0]
	w.student = s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, w.studentUser)
	w.coach = s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, w.student)
	w.outsider = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), w.teacher, w.coach)
	w.admin = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	return w
}

func (w *decideWorld) decide(who string, enrolment string, accept bool, comment string) (*epochsv1.DecideEnrolmentResponse, error) {
	return w.svc.DecideEnrolment(w.as(who), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: enrolment, Accept: accept, Comment: comment})
}

// pending makes the student's enrolment a pending one with a warning; she enrolled inside the window, also when it is over by now.
func (w *decideWorld) pending(student string) string {
	w.t.Helper()
	now := w.clock.Now()
	if _, closes := w.closes(); !now.Before(closes) {
		w.clock.Set(closes.Add(-time.Hour))
		defer w.clock.Set(now)
	}
	got, err := w.enrol(w.as(student), w.offering, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.exec(`UPDATE enrolments SET status = 'PENDING', warnings = '{RULE_AGREEMENT}', student_note = 'Bitte' WHERE enrolment_id = $1::uuid`, got.Enrolment.Id)
	return got.Enrolment.Id
}

func TestDecideEnrolment_acceptAndReject(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)

	// The list: the teacher and the coach and the school admin see it, with the rules and the note.
	for _, who := range []string{w.teacher, w.coach, w.admin} {
		list, err := w.svc.ListPendingEnrolments(w.as(who), &epochsv1.ListPendingEnrolmentsRequest{})
		if err != nil || len(list.Items) != 1 || list.Items[0].StudentNote != "Bitte" || list.Items[0].EnrolmentId != id || list.Items[0].OfferingTitle != "Töpfern" {
			t.Fatalf("the list of %s: %v %v", who, list, err)
		}
	}
	if list, err := w.svc.ListPendingEnrolments(w.as(w.outsider), &epochsv1.ListPendingEnrolmentsRequest{}); err != nil || len(list.Items) != 0 {
		t.Fatalf("the outsider's list: %v %v", list, err)
	}
	if _, err := w.svc.ListPendingEnrolments(w.as(w.outsider), &epochsv1.ListPendingEnrolmentsRequest{OfferingId: w.offering}); code(err) != codes.PermissionDenied {
		t.Fatalf("an offering that is not hers: %v", err)
	}
	if _, err := w.svc.ListPendingEnrolments(w.as(w.outsider), &epochsv1.ListPendingEnrolmentsRequest{StudentId: w.student}); code(err) != codes.PermissionDenied {
		t.Fatalf("a student that is not hers: %v", err)
	}
	if _, err := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad ID: %v", err)
	}
	if list, err := w.svc.ListPendingEnrolments(w.as(w.coach), &epochsv1.ListPendingEnrolmentsRequest{StudentId: w.student}); err != nil || len(list.Items) != 1 {
		t.Fatalf("the coach's student list: %v %v", list, err)
	}
	if list, err := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{OfferingId: w.offering}); err != nil || len(list.Items) != 1 {
		t.Fatalf("the teacher's offering list: %v %v", list, err)
	}

	// Every teacher reads the offering, the participants and the waiting decision of a colleague, read-only (slice
	// 2D.12; UJ-16.S32); the owner and the school admin act.
	colleague, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(w.outsider), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
	if err != nil || !colleague.ReadOnly || colleague.Offering.Editable || len(colleague.Pending) != 1 || colleague.Pending[0].StudentNote != "Bitte" {
		t.Fatalf("a colleague reads: %v %v", colleague, err)
	}
	// Who may decide is per item: the coach of the student decides although she does not teach the offering.
	if viaCoach, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(w.coach), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering}); err != nil ||
		!viaCoach.ReadOnly || len(viaCoach.Pending) != 1 || !viaCoach.Pending[0].CanDecide {
		t.Fatalf("the coach decides her coachee's enrolment: %v %v", viaCoach, err)
	}
	if colleague.Pending[0].CanDecide {
		t.Fatal("a colleague only reads")
	}
	for _, who := range []string{w.teacher, w.admin} {
		if own, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(who), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering}); err != nil || own.ReadOnly || !own.Offering.Editable || len(own.Pending) != 1 || !own.Pending[0].CanDecide {
			t.Fatalf("the owner reads: %v %v", own, err)
		}
	}

	// Denied: another teacher; a student; no session; an unknown enrolment; bad input.
	if _, err := w.decide(w.outsider, id, true, ""); code(err) != codes.PermissionDenied {
		t.Fatalf("E1: %v", err)
	}
	if _, err := w.svc.DecideEnrolment(context.Background(), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: id, Accept: true}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if _, err := w.decide(w.teacher, key(), true, ""); code(err) != codes.NotFound {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := w.decide(w.teacher, "x", true, ""); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad ID: %v", err)
	}
	// E2: a rejection needs its comment; the enrolment stays pending.
	for _, c := range []string{"", "  ", strings.Repeat("x", 501)} {
		if _, err := w.decide(w.coach, id, false, c); code(err) != codes.InvalidArgument {
			t.Fatalf("comment %q: %v", c, err)
		}
	}
	if _, err := w.decide(w.teacher, id, true, strings.Repeat("x", 501)); code(err) != codes.InvalidArgument {
		t.Fatal("a long comment")
	}
	if st, _ := w.status(w.studentUser, w.offering); st != "PENDING" {
		t.Fatalf("still pending: %s", st)
	}

	// Rejected by the coach: REJECTED with the comment; the plan no longer holds it; the student is told
	// (the coach, who acted, is not); the offering page shows it and she cannot pick it again.
	k := key()
	req := &epochsv1.DecideEnrolmentRequest{IdempotencyKey: k, EnrolmentId: id, Comment: " nächstes Jahr "}
	got, err := w.svc.DecideEnrolment(w.as(w.coach), req)
	d := got.GetDecided()
	if err != nil || d.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REJECTED || d.DecisionComment != "nächstes Jahr" || d.DecidedByName == "" {
		t.Fatalf("rejected: %v %v", got, err)
	}
	if again, err := w.svc.DecideEnrolment(w.as(w.coach), req); err != nil || again.Decided.Status != d.Status {
		t.Fatalf("a repeated tap: %v %v", again, err)
	}
	if w.notices(w.studentUser, plans.KindEnrolmentRejected) != 1 || w.notices(w.coach, plans.KindEnrolmentRejected) != 0 {
		t.Fatal("the rejection notices")
	}
	// One audit row for the decision (REQ-CUST-GOV-015), not one per tap: who, the offering and the comment.
	if w.auditRows("ENROLMENT_REJECTED") != 1 || w.auditRows("ENROLMENT_ACCEPTED") != 0 ||
		w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLMENT_REJECTED' AND after_value = 'Töpfern' AND reason = 'nächstes Jahr' AND actor_user_id = $1::uuid`, w.coach) != 1 {
		t.Fatal("the audit row of the rejection")
	}
	plan, err := w.svc.GetPlan(w.as(w.studentUser), &epochsv1.GetPlanRequest{})
	if err != nil || len(plan.Plan.Enrolments) != 0 || len(plan.Plan.Rejected) != 1 || plan.Plan.Rejected[0].DecisionComment != "nächstes Jahr" {
		t.Fatalf("the plan: %v %v", plan, err)
	}
	info, err := w.svc.GetOfferingInfo(w.as(w.studentUser), &epochsv1.GetOfferingInfoRequest{OfferingId: w.offering})
	if err != nil || info.Rejected == nil || info.Enrolment != nil || info.Rejected.DecidedByName == "" {
		t.Fatalf("the offering page: %v %v", info, err)
	}
	if _, err := w.enrol(w.as(w.studentUser), w.offering, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("picking a rejected offering again: %v", err)
	}
	if _, err := w.decide(w.teacher, id, true, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("deciding twice: %v", err)
	}
	if list, _ := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{}); len(list.Items) != 0 {
		t.Fatal("a decided enrolment leaves the list")
	}
}

func TestDecideEnrolment_places(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 1)
	people := w.students(3)

	// Before the draw an accepted enrolment in a limited offering asks for a place.
	first := w.pending(people[0])
	got, err := w.decide(w.teacher, first, true, "")
	if err != nil || got.Decided.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED || got.Decided.DecisionComment != "" {
		t.Fatalf("before the draw: %v %v", got, err)
	}
	if w.notices(people[0], plans.KindEnrolmentAccepted) != 1 {
		t.Fatal("the acceptance notice")
	}
	if w.auditRows("ENROLMENT_ACCEPTED") != 1 {
		t.Fatal("the audit row of the acceptance")
	}

	// After the draw a free place is taken, a full offering waitlists at the end (UJ-16.E3).
	w.exec(`UPDATE enrolments SET status = 'REQUESTED' WHERE enrolment_id = $1::uuid`, first)
	if _, err := w.enrol(w.as(people[1]), w.offering, ""); err != nil {
		t.Fatal(err)
	}
	_, closes := w.closes()
	if err := w.draw(closes); err != nil {
		t.Fatal(err)
	}
	late := w.pending(w.students(3)[2])
	got, err = w.decide(w.coach2(people[2]), late, true, "Gerne")
	if err != nil {
		t.Fatal(err)
	}
	st := got.Decided.Status
	if st != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED || got.Decided.WaitlistPosition < 1 {
		t.Fatalf("a full offering: %v", got.Decided)
	}
	if w.notices(people[2], plans.KindEnrolmentWaitlisted) != 1 {
		t.Fatal("the waitlist notice")
	}
	// A trial needs no decision: it is CONFIRMED at once, holds no place and is not asked for again.
	w.clock.Set(closes.Add(-time.Hour))
	trial, err := w.trial(w.as(w.students(4)[3]), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(closes)
	if trial.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || !trial.Enrolment.Trial {
		t.Fatalf("a trial: %v", trial.Enrolment)
	}
	if _, err := w.decide(w.admin, trial.Enrolment.Id, true, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("deciding a trial: %v", err)
	}
}

// coach2 is the coach of the student of a user.
func (w *decideWorld) coach2(studentUser string) string {
	return w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id)
		JOIN students s ON s.student_id = se.student_id WHERE s.user_id = $1::uuid`, studentUser)
}

// Every teacher reads a personal offering (question 11, slice 2D.9; UJ-16.E22), so a teacher who neither teaches it
// nor coaches its student is refused its decision like for any offering: PERMISSION_DENIED, not NOT_FOUND.
func TestDecideEnrolment_personalOfferingIsDeniedOutsideTheCircle(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	other := w.id(`SELECT s.student_id::text FROM students s JOIN student_enrollments se ON se.student_id = s.student_id JOIN classes c USING (class_id)
		WHERE s.student_id <> $1::uuid AND coalesce(se.coach_user_id, c.class_teacher_user_id) <> $2::uuid ORDER BY s.student_id LIMIT 1`, w.student, w.outsider)
	w.exec(`UPDATE module_offerings SET personal_for_student_id = $1::uuid WHERE offering_id = $2::uuid`, other, w.offering)
	if _, err := w.decide(w.outsider, id, true, ""); code(err) != codes.PermissionDenied {
		t.Fatalf("outside the circle: %v", err)
	}
	// ...but she reads the personal offering with its participants, read-only (slice 2D.12, question 11).
	pend, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(w.outsider), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
	if err != nil || !pend.ReadOnly || len(pend.Pending) != 1 {
		t.Fatalf("a teacher outside the circle reads its waiting decision: %v %v", pend, err)
	}
	w.exec(`UPDATE enrolments SET status = 'CONFIRMED' WHERE enrolment_id = $1::uuid`, id)
	read, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(w.outsider), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
	if err != nil || !read.ReadOnly || read.Offering.Id != w.offering || len(read.Participants) != 1 || read.Participants[0].StudentId != w.student {
		t.Fatalf("a teacher outside the circle reads the personal offering: %v %v", read, err)
	}
}

func TestTeacherService(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 2)
	id := w.pending(w.studentUser)
	teacher := plans.NewTeacherService(w.svc)
	week, err := teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{})
	if err != nil || len(week.Offerings) != 1 || week.Offerings[0].Id != w.offering || len(week.Pending) != 1 || len(week.Windows) == 0 || week.Epoch == nil {
		t.Fatalf("the week: %v %v", week, err)
	}
	coachWeek, err := teacher.GetTeacherWeek(w.as(w.coach), &epochsv1.GetTeacherWeekRequest{})
	if err != nil || coachWeek.Coachees == 0 || len(coachWeek.Pending) != 1 {
		t.Fatalf("the coach's week: %v %v", coachWeek, err)
	}
	w.exec(`UPDATE epoch_plans SET state = 'SUBMITTED'`)
	if coachWeek, _ = teacher.GetTeacherWeek(w.as(w.coach), &epochsv1.GetTeacherWeekRequest{}); len(coachWeek.PlansToConfirm) == 0 {
		t.Fatal("a submitted plan waits for her")
	}
	if _, err := w.decide(w.teacher, id, true, ""); err != nil {
		t.Fatal(err)
	}
	one, err := teacher.GetTeacherOffering(w.as(w.teacher), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
	if err != nil || one.Offering.Requested != 1 || len(one.Participants) != 1 || one.Participants[0].StudentId != w.student || len(one.Pending) != 0 {
		t.Fatalf("the offering: %v %v", one, err)
	}
	if other, err := teacher.GetTeacherOffering(w.as(w.outsider), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering}); err != nil || !other.ReadOnly || len(other.Participants) != 1 || one.ReadOnly {
		t.Fatalf("another teacher reads the offering read-only: %v %v", other, err)
	}
	if _, err := teacher.GetTeacherOffering(w.as(w.studentUser), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering}); code(err) != codes.PermissionDenied {
		t.Fatalf("a student does not read the offering: %v", err)
	}
	if _, err := teacher.GetTeacherOffering(w.as(w.admin), &epochsv1.GetTeacherOfferingRequest{OfferingId: key()}); code(err) != codes.NotFound {
		t.Fatalf("an unknown offering: %v", err)
	}
	if _, err := teacher.GetTeacherOffering(w.as(w.teacher), &epochsv1.GetTeacherOfferingRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad ID")
	}
	if _, err := teacher.GetTeacherWeek(context.Background(), &epochsv1.GetTeacherWeekRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
	if _, err := teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad epoch")
	}
}

func TestDecisionRenderers(t *testing.T) {
	t.Parallel()
	r := plans.DecisionRenderers()
	student := &notify.Student{FirstName: "Elin", LastName: "Bucher"}
	v := notify.View{Student: student, Params: notify.Params{Before: "Robotik-Labor", Message: "nächstes Jahr"}}
	if got := r[plans.KindEnrolmentRejected].Render(i18n.DeCH, v); got.What != "Einschreibung zurückgewiesen: Elin Bucher in «Robotik-Labor». «nächstes Jahr»" || got.Topic != "Einschreibung" {
		t.Errorf("rejected: %q", got.What)
	}
	v.Student = &notify.Student{FirstName: "Elin", LastName: "Bucher", Sight: authz.StudentSight{Guardian: true}}
	v.Params.Message = ""
	if got := r[plans.KindEnrolmentAccepted].Render(i18n.En, v); got.What != "Enrolment accepted: Elin in “Robotik-Labor”." {
		t.Errorf("accepted: %q", got.What)
	}
	if got := r[plans.KindEnrolmentAccepted].Render(i18n.DeCH, v); got.Link != "/plan" {
		t.Errorf("the family's link: %q", got.Link)
	}
	v.Student = &notify.Student{ID: "s1", FirstName: "Elin", LastName: "Bucher"}
	if got := r[plans.KindEnrolmentAccepted].Render(i18n.DeCH, v); got.Link != "/coachees?student=s1" {
		t.Errorf("the coach's link: %q", got.Link)
	}
	if got := r[plans.KindEnrolmentWaitlisted].Render(i18n.DeCH, notify.View{}); got.What != "" {
		t.Errorf("no student: %q", got.What)
	}
}

func TestDecideEnrolment_failures(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"enrolments", "module_offerings", "students", "notifications", "domain_events", "processed_commands", "epoch_plans", "module_offering_teachers", "time_windows", "epochs"} {
		t.Run(table, func(t *testing.T) {
			w := decideSite(t, 0)
			id := w.pending(w.studentUser)
			teacher := plans.NewTeacherService(w.svc)
			if _, err := w.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, err := range []error{
				second(w.decide(w.teacher, id, true, "")),
				second(w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{})),
				second(teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{})),
				second(teacher.GetTeacherOffering(w.as(w.teacher), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})),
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

// The epoch of the teacher's week: the first that has not ended, an epoch in its closing week yielding to
// the next while that one's window is open; a named epoch is the one asked for.
func TestTeacherService_epochOfTheWeek(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	teacher := plans.NewTeacherService(w.svc)
	number := func(at time.Time) int32 {
		w.clock.Set(at)
		got, err := teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Epoch.Number
	}
	for at, want := range map[time.Time]int32{
		time.Date(2026, 10, 6, 9, 0, 0, 0, clock.Zurich):  2, // Epoch 1 closes, the window of Epoch 2 is open
		time.Date(2026, 10, 12, 9, 0, 0, 0, clock.Zurich): 2, // between the epochs
		time.Date(2026, 11, 2, 9, 0, 0, 0, clock.Zurich):  2, // Epoch 2 runs
	} {
		if got := number(at); got != want {
			t.Errorf("%v: Epoch %d, want %d", at, got, want)
		}
	}
	// A day in the closing week of the last epoch of the year and one after the year's last epoch.
	for _, at := range []time.Time{time.Date(2027, 6, 24, 9, 0, 0, 0, clock.Zurich), time.Date(2026, 12, 16, 9, 0, 0, 0, clock.Zurich)} {
		number(at)
	}
	w.clock.Set(time.Date(2026, 10, 6, 9, 0, 0, 0, clock.Zurich))
	first := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	if got, err := teacher.GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{EpochId: first}); err != nil || got.Epoch.Number != 1 {
		t.Fatalf("a named epoch: %v %v", got, err)
	}
	if list, err := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{EpochId: first}); err != nil || len(list.Items) != 0 {
		t.Fatalf("a named epoch's list: %v %v", list, err)
	}
	if _, err := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Fatalf("an unknown epoch: %v", err)
	}
}

// A reused row (a rejected enrolment the school admin enrols over the maximum or puts on the waitlist) shows
// nothing of the old decision.
func TestDecideEnrolment_reusedRowLosesTheOldDecision(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 1)
	people := w.students(3)
	if _, err := w.enrol(w.as(people[0]), w.offering, ""); err != nil {
		t.Fatal(err)
	}
	_, closes := w.closes()
	if err := w.draw(closes); err != nil {
		t.Fatal(err)
	}
	admin := plans.NewAdminService(w.svc)
	adminCtx := w.as(w.admin)
	studentOf := func(user string) string {
		return w.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, user)
	}
	for i, user := range []string{people[1], people[2]} {
		id := w.pending(user)
		if _, err := w.decide(w.teacher, id, false, "nächstes Jahr"); err != nil {
			t.Fatal(err)
		}
		var err error
		if i == 0 {
			_, err = admin.AddToWaitlist(adminCtx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: w.offering, StudentId: studentOf(user)})
		} else {
			_, err = admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: w.offering, StudentId: studentOf(user), Reason: "Platz da"})
		}
		if err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status <> 'REJECTED'
			AND decided_by IS NULL AND decided_at IS NULL AND decision_comment IS NULL`, id); n != 1 {
			t.Fatalf("round %d: the old decision stays on the reused row", i)
		}
	}
}

// Two deciders decide the same enrolment at once: one decision wins, the other is told it is no longer pending.
func TestDecideEnrolment_concurrentDeciders(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	type result struct {
		accept bool
		err    error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, accept := range []bool{true, false} {
		go func() {
			<-start
			who := w.teacher
			if !accept {
				who = w.admin
			}
			_, err := w.decide(who, id, accept, "Kommentar")
			results <- result{accept, err}
		}()
	}
	close(start)
	var won *result
	for range 2 {
		r := <-results
		switch {
		case r.err == nil && won == nil:
			won = &r
		case r.err == nil:
			t.Fatal("both decisions won")
		case code(r.err) != codes.FailedPrecondition:
			t.Fatalf("the other decider: %v", r.err)
		}
	}
	if won == nil {
		t.Fatal("no decision won")
	}
	want := "REJECTED"
	if won.accept {
		want = "CONFIRMED"
	}
	if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status = $2 AND decided_by IS NOT NULL`, id, want); n != 1 {
		t.Fatalf("the stored decision is not the winner's (%s)", want)
	}
	if w.notices(w.studentUser, plans.KindEnrolmentAccepted)+w.notices(w.studentUser, plans.KindEnrolmentRejected) != 1 {
		t.Fatal("exactly one notice")
	}
}

// A rejection stands: it cannot be withdrawn and re-enrolled, nor removed by a pick that covers its window.
func TestWithdraw_rejectedEnrolmentStays(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	if _, err := w.decide(w.teacher, id, false, "Nein"); err != nil {
		t.Fatal(err)
	}
	me := w.as(w.studentUser)
	if _, err := w.svc.Withdraw(me, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: id}); code(err) != codes.FailedPrecondition {
		t.Fatalf("withdrawing a rejected enrolment: %v", err)
	}
	if _, err := w.enrol(me, w.offering, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("enrolling again: %v", err)
	}
	// A two-window offering that covers the rejected one's second window leaves the rejection alone.
	wide := w.offer("Töpfern", 2, 2, 3, 0, true)
	if _, err := w.enrol(me, wide, ""); err != nil {
		t.Fatalf("the covering offering: %v", err)
	}
	if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'REJECTED'`, id); n != 1 {
		t.Fatal("the rejection was erased")
	}
}

// Withdrawing a confirmed place and accepting a pending enrolment at the same time never leaves a free place
// with someone waitlisted.
func TestWithdraw_concurrentWithAccept(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 1)
	people := w.students(3)
	// Two requests for the one place, so the draw runs; the loser leaves the waitlist again.
	for _, p := range []string{people[0], people[2]} {
		if _, err := w.enrol(w.as(p), w.offering, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := w.closes()
	if err := w.draw(closes); err != nil {
		t.Fatal(err)
	}
	// The window is open again for the withdrawal (a reopened window or a draw run early).
	w.clock.Set(closes.Add(-time.Minute))
	w.exec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'REMOVED', draw_position = NULL
		WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, w.offering, closes)
	holder := people[0]
	if st, _ := w.status(holder, w.offering); st != "CONFIRMED" {
		holder = people[2]
	}
	held := w.id(`SELECT en.enrolment_id::text FROM enrolments en WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED'`, w.offering)
	late := w.pending(people[1])
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		_, err := w.svc.Withdraw(w.as(holder), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: held})
		errs <- err
	}()
	go func() {
		<-start
		_, err := w.decide(w.coach2(people[1]), late, true, "")
		errs <- err
	}()
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	confirmed := w.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, w.offering)
	waitlisted := w.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, w.offering)
	if confirmed != 1 || waitlisted != 0 {
		t.Fatalf("confirmed %d, waitlisted %d", confirmed, waitlisted)
	}
}

// A teacher who is not the coach filters the pending list by a student and sees the rows of her offerings.
func TestListPendingEnrolments_studentFilterForTheTeacher(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	w.pending(w.studentUser)
	list, err := w.svc.ListPendingEnrolments(w.as(w.teacher), &epochsv1.ListPendingEnrolmentsRequest{StudentId: w.student})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("the teacher's student filter: %v %v", list, err)
	}
}

// Removing an accepted enrolment and enrolling again keeps the acceptance while it covers everything that stands against the enrolment, in the
// state an acceptance has now; another rule makes it a new pending request.
func TestEnrol_restoredEnrolmentKeepsItsAcceptance(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 1)
	w.exec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Töpfern'`)
	me := w.as(w.studentUser)
	got, err := w.enrol(me, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	id := got.Enrolment.Id
	if _, err := w.decide(w.teacher, id, true, "Gerne"); err != nil {
		t.Fatal(err)
	}
	for round, changed := range []bool{false, true} {
		if _, err := w.svc.Withdraw(me, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: id}); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if changed {
			w.exec(`UPDATE module_rules SET kind = 'GRADE_RANGE', grade_from = 0, grade_to = 0`)
		}
		again, err := w.enrol(me, w.offering, "")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if again.Enrolment.Id != id {
			t.Fatalf("round %d: the row is not reused", round)
		}
		want, decided := plans.Requested, 1
		if changed {
			want, decided = plans.Pending, 0
		}
		if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status = $2
			AND (decided_by IS NOT NULL AND decision_comment = 'Gerne')::integer = $3`, id, want, decided); n != 1 {
			var st, wn string
			var by bool
			_ = w.pool.QueryRow(context.Background(), `SELECT status, warnings::text, decided_by IS NOT NULL FROM enrolments WHERE enrolment_id = $1::uuid`, id).Scan(&st, &wn, &by)
			t.Fatalf("round %d (another rule %v): want %s with decision %d; got %s %s %v", round, changed, want, decided, st, wn, by)
		}
	}
}
