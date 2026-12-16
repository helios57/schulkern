package plans_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Every coach right for a coach's deputy (slice 2D.19; REQ-CUST-GOV-030): before her period she is refused, in it she
// acts as the coach, after it she is refused again. The period is moved by hand around the day of the clock.

// deputize makes the user the coach's deputy; period moves it: "before" starts tomorrow, "in" holds today, "after" ended
// yesterday.
type deputy struct {
	s           *site
	coach, user string
	appointed   bool
}

func (d *deputy) period(when string) {
	d.s.t.Helper()
	day := d.s.clock.Now().In(clock.Zurich).Format(time.DateOnly)
	ranges := map[string]string{
		"before": `daterange($3::date + 1, $3::date + 5, '[]')`,
		"in":     `daterange($3::date - 1, $3::date + 1, '[]')`,
		"after":  `daterange($3::date - 5, $3::date - 1, '[]')`,
	}
	if !d.appointed {
		d.s.mustExec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, `+ranges[when]+`, $4)`,
			d.coach, d.user, day, d.s.clock.Now())
		d.appointed = true
		return
	}
	d.s.mustExec(`UPDATE coach_deputies SET period = `+ranges[when]+` WHERE coach_user_id = $1::uuid AND deputy_user_id = $2::uuid`,
		d.coach, d.user, day)
}

// A pending enrolment decided, the target band, the removal after the window and its request, the notice of a secretary's
// entry that waits.
func TestCoachDeputy_decisions(t *testing.T) {
	w := decideSite(t, 0)
	coach := plans.NewCoachService(w.svc)
	d := &deputy{s: w.site, coach: w.coach, user: w.outsider}
	d.period("before")
	band := func() error {
		_, err := coach.SetTargetBand(w.as(w.outsider), &epochsv1.SetTargetBandRequest{IdempotencyKey: key(), StudentId: w.student, Band: 1})
		return err
	}

	// DecideEnrolment and SetTargetBand: refused before, done in the period, refused after.
	id := w.pending(w.studentUser)
	if _, err := w.decide(w.outsider, id, true, ""); code(err) != codes.PermissionDenied {
		t.Fatalf("decide before: %v", err)
	}
	if err := band(); code(err) != codes.PermissionDenied {
		t.Fatalf("band before: %v", err)
	}
	d.period("after")
	if err := band(); code(err) != codes.PermissionDenied {
		t.Fatalf("band after: %v", err)
	}
	if list, err := w.svc.ListPendingEnrolments(w.as(w.outsider), &epochsv1.ListPendingEnrolmentsRequest{}); err != nil || len(list.Items) != 0 {
		t.Fatalf("the list after: %v %v", list, err)
	}
	d.period("in")
	list, err := w.svc.ListPendingEnrolments(w.as(w.outsider), &epochsv1.ListPendingEnrolmentsRequest{})
	if err != nil || len(list.Items) != 1 || !list.Items[0].CanDecide || list.Items[0].DeputyFor == "" {
		t.Fatalf("the list in the period: %v %v", list, err)
	}
	if got, err := w.decide(w.outsider, id, true, ""); err != nil || got.Decided.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("decide in the period: %v %v", got, err)
	}
	if err := band(); err != nil {
		t.Fatalf("band in the period: %v", err)
	}

	// The secretary's entry with a warning waits: the deputy of the day is told, as the coach is (PROFILES §3).
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	free := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	w.rule(free)
	if got, err := w.behalf(secretary, free, "", false); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("the secretary's entry: %v %v", got, err)
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.outsider) != 1 || w.noticeCount(plans.KindStaffEnrolment, w.coach) != 1 {
		t.Fatal("the deputy and the coach are told of the entry that waits")
	}
	if _, err := w.svc.SubmitPlan(w.as(w.studentUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}

	// After the window: the student's removal request goes to the coach and the deputy; the deputy removes with a reason.
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	d.period("in")
	if asked, err := w.withdraw(w.studentUser, id, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true }); err != nil || !asked.Requested {
		t.Fatalf("the request: %v %v", asked, err)
	}
	if w.noticeCount(plans.KindWithdrawRequestedSelf, w.outsider) != 1 || w.noticeCount(plans.KindWithdrawRequestedSelf, w.coach) != 1 {
		t.Fatal("the owners of the request")
	}
	d.period("after")
	if _, err := w.withdraw(w.outsider, id, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "Lager" }); err == nil ||
		w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CANCELLED'`, id) != 0 {
		t.Fatalf("removed after the period: %v", err)
	}
	d.period("in")
	got, err := w.withdraw(w.outsider, id, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "Lager" })
	if err != nil {
		t.Fatalf("the deputy removes: %v", err)
	}
	for _, en := range got.Plan.Enrolments {
		if en.Id == id && en.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CANCELLED {
			t.Fatalf("still enrolled: %v", en)
		}
	}

	// After the epoch ended nobody enrols in it, not even staff who decide.
	w.clock.Set(time.Date(2026, 12, 19, 9, 0, 0, 0, clock.Zurich))
	d.period("in")
	if _, err := w.behalf(w.outsider, free, "", false); code(err) != codes.FailedPrecondition {
		t.Fatalf("an ended epoch: %v", err)
	}
}

// A self module decided by the deputy, and the proposal told to her in her period.
func TestCoachDeputy_selfModule(t *testing.T) {
	w := newSelfWorld(t)
	d := &deputy{s: w.site, coach: w.lukas, user: w.petra}
	d.period("before")
	sm, err := w.propose(w.noraCtx, "", fields("Solar-Wetterstation", 15, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	decide := func() error {
		_, err := w.self.DecideSelfModule(w.petraCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Approve: true})
		return err
	}
	if err := decide(); code(err) != codes.PermissionDenied {
		t.Fatalf("before: %v", err)
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSelfProposed, w.petra) != 0 {
		t.Fatal("told before her period")
	}
	d.period("after")
	if err := decide(); code(err) != codes.PermissionDenied {
		t.Fatalf("after: %v", err)
	}
	d.period("in")
	other, err := w.propose(w.noraCtx, "", fields("Fotobuch", 10, 0, 0))
	if err != nil || other == nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSelfProposed, w.petra) != 1 {
		t.Fatal("the proposal in her period is not told to her")
	}
	if err := decide(); err != nil {
		t.Fatalf("in the period: %v", err)
	}
}

// Another level unlocked for one student and for several by the deputy.
func TestCoachDeputy_unlocks(t *testing.T) {
	s := newSite(t)
	w := s.unlockWorld()
	other := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), w.coach)
	d := &deputy{s: s, coach: w.coach, user: other}
	ctx := s.as(other)
	many := func() error {
		_, err := s.svc.UnlockGridForStudents(ctx, &epochsv1.UnlockGridForStudentsRequest{IdempotencyKey: key(), StudentIds: []string{w.student}, EpochId: w.epoch, GridId: w.upper})
		return err
	}
	for _, when := range []string{"before", "after"} {
		d.period(when)
		if _, err := s.unlock(ctx, w, w.upper, true); code(err) != codes.PermissionDenied {
			t.Fatalf("one %s: %v", when, err)
		}
		if err := many(); code(err) != codes.PermissionDenied {
			t.Fatalf("several %s: %v", when, err)
		}
	}
	d.period("in")
	if _, err := s.unlock(ctx, w, w.upper, true); err != nil {
		t.Fatalf("one in the period: %v", err)
	}
	if _, err := s.unlock(ctx, w, w.upper, false); err != nil {
		t.Fatalf("taken back in the period: %v", err)
	}
	if err := many(); err != nil {
		t.Fatalf("several in the period: %v", err)
	}
}
