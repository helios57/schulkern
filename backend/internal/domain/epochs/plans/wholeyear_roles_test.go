package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// wholeWorld is Nora enrolled in a whole-year series *Zeichnen* (every epoch, year planning open on 2026-08-20; Epoch 1 waits as
// PENDING because its window is closed).
type wholeWorld struct {
	*site
	noraID, noraUser, coachID, teacherID string
	nora, guardian, coach, admin         context.Context
	offerings                            []string
}

func newWholeWorld(t *testing.T) *wholeWorld {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 8, 20, 9, 0, 0, 0, clock.Zurich))
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
	w := &wholeWorld{site: s}
	w.noraID = s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	w.noraUser = s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, w.noraID)
	w.nora = s.as(w.noraUser)
	w.guardian = s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL AND (sg.custody OR sg.academic_view) AND NOT sg.info_only ORDER BY g.user_id LIMIT 1`, w.noraID))
	w.coachID = s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, w.noraID)
	w.coach = s.as(w.coachID)
	w.admin = s.schoolAdmin()
	w.teacherID = s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)
	for n := 1; n <= 5; n++ {
		w.offerings = append(w.offerings, s.offerInEpoch(n, "Zeichnen", 2, 3, 3, 0))
	}
	if err := s.wholeSeries(w.offerings[0], w.offerings[1:]...); err != nil {
		t.Fatal(err)
	}
	if _, err := s.enrol(w.nora, w.offerings[1], ""); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *wholeWorld) enrolmentIn(offering string) string {
	return w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, w.noraID, offering)
}

func (w *wholeWorld) active() int { return enrolled(w.t, w.site, w.noraID, w.offerings...) }

// otherTeacher is a teacher who is neither the owner of Zeichnen nor Nora's coach.
func (w *wholeWorld) otherTeacher() string {
	return w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND user_id <> $3::uuid AND user_id <> $4::uuid ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), int32(authz.RoleSchoolAdmin), w.teacherID, w.coachID)
}

// UJ-15.E30 UJ-15.E64 (Go side): a pick that names an enrolment of a whole-year series as the one to replace answers series_whole_year and
// changes nothing; a wider offering over a member of it clashes and waits beside it: only RemoveFromSeries ends a member.
func TestWholeYearSeries_replaceAndSubsume(t *testing.T) {
	t.Parallel()
	w := newWholeWorld(t)
	four := w.offerings[3]
	other := w.offerInEpoch(4, "Töpfern", 2, 4, 4, 0)
	if _, err := w.enrol(w.nora, other, w.enrolmentIn(four)); code(err) != codes.FailedPrecondition || msg(err) != plans.ReasonSeriesWholeYear {
		t.Fatalf("replace: %v", err)
	}
	// Töpfern over windows 2-3 on the weekday of Zeichnen (window 3) lies over it.
	wide := w.offerInEpoch(4, "Töpfern", 2, 2, 3, 0)
	got, err := w.enrol(w.nora, wide, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(got.Enrolment.Warnings, plans.WarnClash) || len(got.RemovedEnrolmentIds) != 0 {
		t.Fatalf("over a member: %v %v", got, err)
	}
	if w.active() != 5 || enrolled(t, w.site, w.noraID, other) != 0 {
		t.Fatal("a refusal changed an enrolment")
	}
}

// UJ-15.E30 (Go side): Withdraw is refused for every calling role under the plan lock, SetAlternative and MoveEnrolment too; a confirmed
// plan stops EnrolSeries with plan_confirmed.
func TestWholeYearSeries_everyRoleRefused(t *testing.T) {
	t.Parallel()
	w := newWholeWorld(t)
	enrolment := w.enrolmentIn(w.offerings[3])
	secretary := w.as(w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	owner, foreign := w.as(w.teacherID), w.as(w.otherTeacher())
	for who, ctx := range map[string]context.Context{"nora": w.nora, "guardian": w.guardian, "coach": w.coach, "admin": w.admin,
		"secretary": secretary, "teacher": owner, "foreign teacher": foreign} {
		if err := w.withdrawErr(ctx, enrolment); err == nil || (msg(err) != plans.ReasonSeriesWholeYear && code(err) != codes.PermissionDenied) {
			t.Errorf("withdraw as %s: %v", who, err)
		}
		req := &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment, StudentId: w.noraID}
		if _, err := w.svc.Withdraw(ctx, req); err == nil {
			t.Errorf("withdraw on behalf as %s was done", who)
		}
		if _, err := w.svc.SetAlternative(ctx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: enrolment}); err == nil {
			t.Errorf("alternative as %s was done", who)
		}
	}
	if _, err := plans.NewAdminService(w.svc).MoveEnrolment(w.admin, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: w.offerings[3], StudentId: w.noraID,
		TargetOfferingId: w.offerInEpoch(4, "Töpfern", 2, 4, 4, 0), Reason: "x"}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("move: %v", err)
	}
	if w.active() != 5 {
		t.Fatal("a refusal removed an enrolment")
	}
	// A confirmed plan of one epoch refuses the whole action for the student.
	w.confirmEpochPlan(w.nora, w.noraID, 4)
	if _, err := w.enrolSeries(w.nora, w.offerings[2], 3, ""); code(err) != codes.FailedPrecondition || msg(err) != plans.ReasonPlanConfirmed {
		t.Fatalf("EnrolSeries on a confirmed plan: %v", err)
	}
}

// UJ-16.S38 UJ-16.E31 (Go side): who may end the series. The coach's deputy in her period acts as the coach, the teacher of only the
// later epochs ends from her first epoch on and no earlier, a foreign teacher, the secretary, the student and a guardian are denied;
// the school admin may; every person is told once, never the one who did it.
func TestWholeYearSeries_whoMayRemove(t *testing.T) {
	t.Parallel()
	w := newWholeWorld(t)
	w.clock.Set(time.Date(2027, 1, 12, 9, 0, 0, 0, clock.Zurich))
	later := w.otherTeacher()
	for _, o := range w.offerings[3:] {
		w.mustExec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, o, later)
	}
	remove := func(ctx context.Context, from int32) error {
		_, err := w.svc.RemoveFromSeries(ctx, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.noraID, OfferingId: w.offerings[4], FromEpochNumber: from, Reason: "Wechsel"})
		return err
	}
	read := func(ctx context.Context) error {
		_, err := w.svc.GetSeriesEnrolments(ctx, &epochsv1.GetSeriesEnrolmentsRequest{StudentId: w.noraID, OfferingId: w.offerings[4]})
		return err
	}
	// A teacher of the later epochs reads the series and ends only epochs she teaches in full.
	if err := read(w.as(later)); err != nil {
		t.Fatalf("the later teacher reads: %v", err)
	}
	if err := remove(w.as(later), 3); code(err) != codes.PermissionDenied {
		t.Fatalf("from an epoch she does not teach: %v", err)
	}
	// A deputy in her period acts as the coach; before it she is refused.
	deputyUser := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND user_id NOT IN ($3::uuid, $4::uuid, $5::uuid) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), int32(authz.RoleSchoolAdmin), w.teacherID, w.coachID, later)
	d := &deputy{s: w.site, coach: w.coachID, user: deputyUser}
	d.period("before")
	if err := remove(w.as(deputyUser), 5); code(err) != codes.PermissionDenied {
		t.Fatalf("deputy before her period: %v", err)
	}
	d.period("in")
	if err := read(w.as(deputyUser)); err != nil {
		t.Fatalf("deputy reads: %v", err)
	}
	if err := remove(w.as(deputyUser), 4); err != nil {
		t.Fatalf("deputy in her period: %v", err)
	}
	if w.active() != 3 {
		t.Fatalf("epochs 4 and 5 should have ended, %d held", w.active())
	}
	// The teacher of only the later epochs: nothing is left of hers, the owner of the whole series ends the rest.
	if err := remove(w.as(w.teacherID), 3); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	if w.active() != 2 {
		t.Fatalf("epochs 1 and 2 stay, %d held", w.active())
	}
	// Told once each, never the one who did it: Nora, her coach, the owner of the series (not the deputy and not the later teacher, who
	// taught only epochs that ended in the first call, where the deputy acted and the owner was told, and in the second call the owner acted).
	for who, user := range map[string]string{"nora": w.noraUser, "coach": w.coachID, "owner": w.teacherID, "later teacher": later} {
		if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, user); n < 1 || n > 2 {
			t.Errorf("%s was told %d times over two removals", who, n)
		}
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, deputyUser); n != 0 {
		t.Errorf("the deputy who acted was told %d times", n)
	}
	if n := w.count(`SELECT count(*) FROM (SELECT user_id FROM notifications WHERE kind = $1 GROUP BY user_id, related_id HAVING count(*) > 1) x`, plans.KindSeriesRemoved); n != 0 {
		t.Errorf("%d people were told twice about one removal", n)
	}
	// The admin and the denied roles on what is left (Epoch 3 had ended in the second call; two epochs stay).
	secretary := w.as(w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	for who, ctx := range map[string]context.Context{"nora": w.nora, "guardian": w.guardian, "secretary": secretary, "foreign teacher": w.as(deputyUser)} {
		d.period("after")
		if err := remove(ctx, 3); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
		if err := read(ctx); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", who, err)
		}
	}
}

// UJ-16.S38 (Go side): rejecting the PENDING enrolment of one epoch of a whole-year series never splits the year: it ends that epoch and
// every later one as RemoveFromSeries does, with the rejection comment as the reason, one audit row each and one notice per person.
func TestWholeYearSeries_rejectEndsTheYear(t *testing.T) {
	t.Parallel()
	w := newWholeWorld(t)
	pending := w.enrolmentIn(w.offerings[0])
	if _, err := w.svc.DecideEnrolment(w.as(w.otherTeacher()), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: pending, Comment: "Nein"}); code(err) != codes.PermissionDenied {
		t.Fatalf("a foreign teacher: %v", err)
	}
	got, err := w.svc.DecideEnrolment(w.as(w.teacherID), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: pending, Comment: "Kein Platz im Atelier"})
	if err != nil || got.Decided.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REJECTED {
		t.Fatalf("reject: %v %v", got, err)
	}
	if w.active() != 1 || w.count(`SELECT count(*) FROM enrolments WHERE status = 'REJECTED' AND offering_id = $1::uuid`, w.offerings[0]) != 1 {
		t.Fatalf("%d epochs left in the series, want only the rejected one", w.active())
	}
	// The rejection stands: a new enrolment is refused, the later epochs are ended.
	if _, err := w.svc.Enrol(w.nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: w.offerings[0]}); code(err) != codes.FailedPrecondition || msg(err) != "rejected" {
		t.Errorf("enrolling again after the rejection: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND reason = 'Kein Platz im Atelier'`); n != 4 {
		t.Errorf("audit rows: %d", n)
	}
	for who, user := range map[string]string{"nora": w.noraUser, "coach": w.coachID} {
		if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, user); n != 1 {
			t.Errorf("%s was told %d times", who, n)
		}
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, w.teacherID); n != 0 {
		t.Errorf("the teacher who rejected was told %d times", n)
	}
}

// UJ-16.E38 (Go side): the teacher of a whole-year series ends only epochs whose plan the coach has not confirmed; the coach ends them all.
func TestWholeYearSeries_teacherEndsOnlyUnconfirmedEpochs(t *testing.T) {
	t.Parallel()
	w := newWholeWorld(t)
	w.confirmEpochPlan(w.nora, w.noraID, 4)
	remove := func(who context.Context, from int32) error {
		_, err := w.svc.RemoveFromSeries(who, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.noraID, OfferingId: w.offerings[3],
			FromEpochNumber: from, OnlyThisEpoch: true, Reason: "Wechsel"})
		return err
	}
	teacher := w.as(w.teacherID)
	if err := remove(teacher, 4); code(err) != codes.PermissionDenied || msg(err) != plans.ReasonPlanConfirmed {
		t.Fatalf("the teacher, epoch 4 confirmed: %v", err)
	}
	if w.active() != 5 {
		t.Fatal("a refusal removed an enrolment")
	}
	if err := remove(teacher, 3); err != nil {
		t.Fatalf("the teacher, epoch 3 not confirmed: %v", err)
	}
	if err := remove(w.coach, 4); err != nil {
		t.Fatalf("the coach, epoch 4 confirmed: %v", err)
	}
}
