package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Self modules (slice 2D.1; UJ-02.S3, UJ-15.S21, S23, E10, UJ-16.E5) against a clone of the fixtures: the
// proposal, the revision and the approval with their notices, the plan's total and the occupied window, and
// who may propose, read and decide.

type selfWorld struct {
	*site
	self                                  *plans.SelfModuleService
	nora, noraUser, mirjam, lukas, petra  string
	admin, secretary                      string
	noraCtx, lukasCtx, petraCtx, adminCtx context.Context
}

func newSelfWorld(t *testing.T) *selfWorld {
	s := newSite(t)
	w := &selfWorld{site: s, self: plans.NewSelfModuleService(s.svc)}
	w.nora = s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	w.noraUser = s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, w.nora)
	w.mirjam = s.user("mirjam@example.ch")
	w.lukas = s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	w.petra = s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	w.admin = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	w.secretary = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	w.noraCtx, w.lukasCtx, w.petraCtx, w.adminCtx = s.as(w.noraUser), s.as(w.lukas), s.as(w.petra), s.as(w.admin)
	return w
}

func fields(title string, tenths, weekday, window int32) *epochsv1.SelfModuleFields {
	return &epochsv1.SelfModuleFields{Title: title, Goals: "Ziele", Commitments: "Check-ins", WorkloadTenths: tenths, Weekday: weekday, Window: window}
}

func (w *selfWorld) propose(ctx context.Context, student string, f *epochsv1.SelfModuleFields) (*epochsv1.SelfModule, error) {
	got, err := w.self.ProposeSelfModule(ctx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: student, Fields: f})
	if err != nil {
		return nil, err
	}
	return got.SelfModule, nil
}

func (w *selfWorld) decide(ctx context.Context, id string, approve bool, comment string) (*epochsv1.SelfModule, error) {
	got, err := w.self.DecideSelfModule(ctx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: id, Approve: approve, Comment: comment})
	if err != nil {
		return nil, err
	}
	return got.SelfModule, nil
}

// UJ-02.S3 UJ-16.E5
func TestSelfModule_proposeReviseApprove(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	math := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	if _, err := w.enrol(w.noraCtx, math, ""); err != nil {
		t.Fatal(err)
	}
	total := func() int32 {
		got, err := w.svc.GetPlan(w.noraCtx, &epochsv1.GetPlanRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Plan.TotalTenths
	}
	if total() != 15 {
		t.Fatalf("the plan before: %d", total())
	}

	// The proposal: PROPOSED, the coach is told once, nobody else; the plan stays where it is.
	sm, err := w.propose(w.noraCtx, "", fields("Solar-Wetterstation", 15, 0, 0))
	if err != nil || sm.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED || sm.Fields.Title != "Solar-Wetterstation" ||
		sm.StudentId != w.nora || sm.SubmittedAt == "" || sm.StartsAt != "" {
		t.Fatalf("proposed: %v %v", sm, err)
	}
	if w.notices(w.lukas, plans.KindSelfProposed) != 1 || w.notices(w.noraUser, plans.KindSelfProposed) != 0 || w.notices(w.mirjam, plans.KindSelfProposed) != 0 {
		t.Fatal("the proposal tells the coach only")
	}
	if total() != 15 {
		t.Fatalf("a proposal counts nothing: %d", total())
	}
	plan, _ := w.svc.GetPlan(w.noraCtx, &epochsv1.GetPlanRequest{})
	if len(plan.Plan.SelfModules) != 1 || plan.Plan.SelfModules[0].Id != sm.Id {
		t.Fatalf("the plan lists it: %v", plan.Plan.SelfModules)
	}

	// Lukas' week lists it under the proposals; Petra's does not; the school admin's does.
	week := func(ctx context.Context) int {
		got, err := plans.NewTeacherService(w.svc).GetTeacherWeek(ctx, &epochsv1.GetTeacherWeekRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return len(got.SelfModules)
	}
	if week(w.lukasCtx) != 1 || week(w.petraCtx) != 0 || week(w.adminCtx) != 1 {
		t.Fatal("the teacher's week lists the proposal for the coach and the school admin")
	}

	// The review page: the student, the figures of the plan, and what the caller may do.
	got, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id})
	if err != nil || got.StudentName != "Norah Keller" || got.FirstName != "Norah" || got.CoachName != "Lukas Meier" || got.TotalTenths != 15 ||
		got.MinimumTenths != 160 || !got.CanDecide || got.CanAct || got.Epoch.Number != 2 || got.ClassName == "" {
		t.Fatalf("the review: %v %v", got, err)
	}
	if got, err := w.self.GetSelfModule(w.noraCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id}); err != nil || got.CanDecide || !got.CanAct {
		t.Fatalf("the student's view: %v %v", got, err)
	}

	// UJ-16.E5: a revision needs a comment, an approval does not; the proposal stays.
	if _, err := w.decide(w.lukasCtx, sm.Id, false, " "); code(err) != codes.InvalidArgument {
		t.Fatalf("a revision without a comment: %v", err)
	}
	if _, err := w.decide(w.lukasCtx, sm.Id, false, strings.Repeat("x", 501)); code(err) != codes.InvalidArgument {
		t.Fatalf("a long comment: %v", err)
	}
	if again, _ := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id}); again.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED {
		t.Fatal("it stays proposed")
	}
	rev, err := w.decide(w.lukasCtx, sm.Id, false, "Genauer beschreiben, was du abgibst.")
	if err != nil || rev.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_REVISION_REQUESTED || rev.DecisionComment != "Genauer beschreiben, was du abgibst." ||
		rev.DecidedByName != "Lukas Meier" || rev.DecidedAt == "" {
		t.Fatalf("revision: %v %v", rev, err)
	}
	if w.notices(w.noraUser, plans.KindSelfRevision) != 1 || w.notices(w.mirjam, plans.KindSelfRevision) != 1 || w.notices(w.lukas, plans.KindSelfRevision) != 0 {
		t.Fatal("the revision tells the student and her mother, not the coach who decided")
	}
	if _, err := w.decide(w.lukasCtx, sm.Id, true, ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "not_proposed") {
		t.Fatalf("a decision on a sent-back one: %v", err)
	}
	if week(w.lukasCtx) != 0 {
		t.Fatal("a sent-back proposal is no longer a to-do")
	}

	// The student revises and resubmits: PROPOSED again, the old decision gone, the coach told again.
	if _, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("", 15, 0, 0)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a revision without a title: %v", err)
	}
	re, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	if err != nil || re.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED || re.SelfModule.DecisionComment != "" || re.SelfModule.DecidedByName != "" {
		t.Fatalf("resubmitted: %v %v", re, err)
	}
	if w.notices(w.lukas, plans.KindSelfResubmitted) != 1 || week(w.lukasCtx) != 1 {
		t.Fatal("the resubmission tells the coach")
	}
	if _, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("X", 15, 0, 0)}); code(err) != codes.FailedPrecondition {
		t.Fatalf("not_revision: %v", err)
	}

	// The approval: with an optional comment; the plan counts its hours, the family is told.
	k := key()
	ok, err := w.self.DecideSelfModule(w.lukasCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: k, Id: sm.Id, Approve: true})
	if err != nil || ok.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED || ok.SelfModule.DecisionComment != "" {
		t.Fatalf("approved: %v %v", ok, err)
	}
	if _, err := w.self.DecideSelfModule(w.lukasCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: k, Id: sm.Id, Approve: true}); err != nil {
		t.Fatalf("a repeated tap: %v", err)
	}
	if w.notices(w.noraUser, plans.KindSelfApproved) != 1 || w.notices(w.mirjam, plans.KindSelfApproved) != 1 || w.notices(w.lukas, plans.KindSelfApproved) != 0 {
		t.Fatal("the approval tells the family once")
	}
	if total() != 30 {
		t.Fatalf("the approved self module counts 1.5 WS: %d", total())
	}
	list, _ := plans.NewCoachService(w.svc).ListCoachees(w.lukasCtx, &epochsv1.ListCoacheesRequest{})
	for _, c := range list.Coachees {
		if c.StudentId == w.nora && c.TotalTenths != 30 {
			t.Fatalf("the coach's list counts it: %v", c)
		}
	}
}

// UJ-15.S21
func TestSelfModule_occupiesItsWindow(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	film := w.offer("Theater", 4, 3, 3, 0, true)
	sm, err := w.propose(w.noraCtx, "", fields("Kurzfilm", 20, 4, 3))
	if err != nil || sm.Fields.Weekday != 4 || sm.Fields.Window != 3 || sm.StartsAt != "11:00" || sm.EndsAt != "12:00" {
		t.Fatalf("a window: %v %v", sm, err)
	}
	// Before the approval the window is free: the pick is confirmed at once.
	free, err := w.enrol(w.noraCtx, film, "")
	if err != nil || free.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("a free window: %v %v", free, err)
	}
	if _, err := w.svc.Withdraw(w.noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: free.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.decide(w.lukasCtx, sm.Id, true, "Guter Plan."); err != nil {
		t.Fatal(err)
	}
	// After it the window is occupied: a further pick is the warning CLASH, saved as PENDING; the offering page and
	// the search list name the self module.
	busy, err := w.enrol(w.noraCtx, film, "")
	if err != nil || busy.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || len(busy.Enrolment.Warnings) != 1 || busy.Enrolment.Warnings[0] != plans.WarnClash {
		t.Fatalf("a held window: %v %v", busy, err)
	}
	if busy.Plan.TotalTenths != 20 || busy.Plan.SelfModules[0].State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED {
		t.Fatalf("the plan counts the self module: %v", busy.Plan)
	}
	info, err := w.svc.GetOfferingInfo(w.noraCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: film})
	if err != nil || len(info.ClashWith) != 1 || info.ClashWith[0].Title != "Kurzfilm" || info.ClashWith[0].StartsAt != "11:00" {
		t.Fatalf("the offering page: %v %v", info.GetClashWith(), err)
	}
	hits, err := w.svc.SearchOfferings(w.noraCtx, &epochsv1.SearchOfferingsRequest{OnlyFreeWindows: true})
	if err != nil || len(hits.Hits) != 0 {
		t.Fatalf("the free-windows filter hides the clashing offering: %v %v", hits, err)
	}
	// A trial converted into a regular enrolment meets the same window.
	if _, err := w.svc.Withdraw(w.noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: busy.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	tr, err := w.svc.Enrol(w.noraCtx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: film, Trial: true})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := w.svc.ConvertTrial(w.noraCtx, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: tr.Enrolment.Id})
	if err != nil || !strings.Contains(strings.Join(conv.Enrolment.Warnings, ","), plans.WarnClash) {
		t.Fatalf("converting a trial: %v %v", conv, err)
	}
}

// UJ-15.S23
func TestSelfModule_guardianForChildWithoutLogin(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	mael := w.id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	reto, sandra := w.user("reto@example.ch"), w.user("sandra@example.ch")
	coach := w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, mael)
	sm, err := w.propose(w.as(reto), mael, fields("Vogelhaus bauen", 10, 0, 0))
	if err != nil || sm.StudentId != mael {
		t.Fatalf("Reto proposes: %v %v", sm, err)
	}
	if w.notices(coach, plans.KindSelfProposed) != 1 {
		t.Fatal("Mael's coach is told")
	}
	if _, err := w.decide(w.as(coach), sm.Id, true, ""); err != nil {
		t.Fatal(err)
	}
	if w.notices(reto, plans.KindSelfApproved) != 1 || w.notices(sandra, plans.KindSelfApproved) != 1 || w.notices(coach, plans.KindSelfApproved) != 0 {
		t.Fatal("both guardians get the notice of the approval")
	}
	plan, err := w.svc.GetPlan(w.as(reto), &epochsv1.GetPlanRequest{StudentId: mael})
	if err != nil || plan.Plan.TotalTenths != 10 || len(plan.Plan.SelfModules) != 1 {
		t.Fatalf("Mael's plan counts 1 WS: %v %v", plan, err)
	}
	// A guardian of a child who has a login of her own proposes nothing for her.
	if _, err := w.propose(w.as(w.mirjam), w.nora, fields("Nein", 10, 0, 0)); code(err) != codes.PermissionDenied {
		t.Fatalf("Nora has a login: %v", err)
	}
	// An information-only guardian reads and does not propose.
	w.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid
		AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, mael, sandra)
	if _, err := w.propose(w.as(sandra), mael, fields("Nein", 10, 0, 0)); code(err) != codes.PermissionDenied {
		t.Fatalf("information only: %v", err)
	}
	if got, err := w.self.GetSelfModule(w.as(sandra), &epochsv1.GetSelfModuleRequest{Id: sm.Id}); err != nil || got.CanAct {
		t.Fatalf("information only reads: %v %v", got, err)
	}
}

// UJ-15.E10: the server refuses what the form does not send.
func TestSelfModule_fields(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	fixed := w.id(`SELECT weekday::text FROM time_windows WHERE kind = 'FIXED' ORDER BY weekday LIMIT 1`)
	_ = fixed
	for name, tc := range map[string]struct {
		f    *epochsv1.SelfModuleFields
		want string
	}{
		"no title":      {fields(" ", 10, 0, 0), "title"},
		"long title":    {fields(strings.Repeat("t", 121), 10, 0, 0), "title"},
		"long goals":    {&epochsv1.SelfModuleFields{Title: "T", Goals: strings.Repeat("g", 2001), WorkloadTenths: 10}, "goals"},
		"long commit":   {&epochsv1.SelfModuleFields{Title: "T", Commitments: strings.Repeat("c", 2001), WorkloadTenths: 10}, "commitments"},
		"workload":      {fields("T", 25, 0, 0), "workload"},
		"no workload":   {fields("T", 0, 0, 0), "workload"},
		"unknown":       {fields("T", 10, 4, 9), "window"},
		"half a window": {fields("T", 10, 4, 0), "window"},
		"fixed block":   {fields("T", 10, 3, 3), "window"},
		"weekend":       {fields("T", 10, 6, 1), "window"},
	} {
		if _, err := w.propose(w.noraCtx, "", tc.f); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var n int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM self_modules`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("nothing saved: %d %v", n, err)
	}
	// Goals and commitments are optional; the title is trimmed.
	sm, err := w.propose(w.noraCtx, "", &epochsv1.SelfModuleFields{Title: "  Nur ein Titel ", WorkloadTenths: 30})
	if err != nil || sm.Fields.Title != "Nur ein Titel" || sm.Fields.Goals != "" {
		t.Fatalf("a bare proposal: %v %v", sm, err)
	}
	// An epoch that is over takes no proposal.
	epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	w.clock.Set(time.Date(2027, 3, 1, 10, 0, 0, 0, clock.Zurich))
	if _, err := w.self.ProposeSelfModule(w.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: epoch, Fields: fields("Zu spät", 10, 0, 0)}); code(err) != codes.FailedPrecondition {
		t.Fatalf("an epoch that is over: %v", err)
	}
	if _, err := w.self.ProposeSelfModule(w.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: "x", Fields: fields("T", 10, 0, 0)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad epoch: %v", err)
	}
	if _, err := w.self.ProposeSelfModule(w.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: "x", Fields: fields("T", 10, 0, 0)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad key: %v", err)
	}
}

// PROFILES §3: who proposes, who reads, who decides.
func TestSelfModule_rights(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	sm, err := w.propose(w.noraCtx, "", fields("Solar-Wetterstation", 15, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	jonas := w.id(`SELECT user_id::text FROM students WHERE first_name = 'Jonas' AND last_name = 'Flury'`)
	jonasCtx := w.as(jonas)
	secretary := w.as(w.secretary)
	// Anyone else proposes nothing for Nora, not even the coach and the secretary.
	for name, ctx := range map[string]context.Context{"jonas": jonasCtx, "petra": w.petraCtx, "lukas": w.lukasCtx, "secretary": secretary} {
		if _, err := w.propose(ctx, w.nora, fields("Nein", 10, 0, 0)); code(err) != codes.PermissionDenied {
			t.Errorf("%s proposes for Nora: %v", name, err)
		}
	}
	// Nobody who does not see the student reads the self module; an unknown ID looks the same.
	for name, ctx := range map[string]context.Context{"jonas": jonasCtx, "petra": w.petraCtx} {
		if _, err := w.self.GetSelfModule(ctx, &epochsv1.GetSelfModuleRequest{Id: sm.Id}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
	}
	if _, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: key()}); code(err) != codes.PermissionDenied {
		t.Error("an unknown ID")
	}
	if _, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: "x"}); code(err) != codes.InvalidArgument {
		t.Error("a bad ID")
	}
	if _, err := w.self.GetSelfModule(secretary, &epochsv1.GetSelfModuleRequest{Id: sm.Id}); err != nil {
		t.Errorf("the secretary reads: %v", err)
	}
	// Deciding: the student herself, her mother, another teacher, the secretary and a stranger may not.
	for name, ctx := range map[string]context.Context{"nora": w.noraCtx, "mirjam": w.as(w.mirjam), "petra": w.petraCtx, "secretary": secretary, "jonas": jonasCtx} {
		if _, err := w.decide(ctx, sm.Id, true, ""); code(err) != codes.PermissionDenied {
			t.Errorf("%s decides: %v", name, err)
		}
	}
	if _, err := w.decide(w.lukasCtx, key(), true, ""); code(err) != codes.PermissionDenied {
		t.Error("an unknown ID")
	}
	if _, err := w.decide(w.lukasCtx, "x", true, ""); code(err) != codes.InvalidArgument {
		t.Error("a bad ID")
	}
	// Only the student, a guardian of a child without a login and the school admin revise; the coach and another student do not.
	if _, err := w.decide(w.lukasCtx, sm.Id, false, "Mehr Details."); err != nil {
		t.Fatal(err)
	}
	resubmit := func(ctx context.Context) error {
		_, err := w.self.ResubmitSelfModule(ctx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
		return err
	}
	for name, ctx := range map[string]context.Context{"lukas": w.lukasCtx, "jonas": jonasCtx, "mirjam": w.as(w.mirjam), "secretary": secretary} {
		if err := resubmit(ctx); code(err) != codes.PermissionDenied {
			t.Errorf("%s resubmits: %v", name, err)
		}
	}
	if err := resubmit(w.noraCtx); err != nil {
		t.Fatalf("Nora resubmits: %v", err)
	}
	// The school admin decides too, and then the coach is told as well (PROFILES §3, the coach when the admin did it).
	if _, err := w.decide(w.adminCtx, sm.Id, true, "Einverstanden."); err != nil {
		t.Fatal(err)
	}
	if w.notices(w.lukas, plans.KindSelfApproved) != 1 || w.notices(w.noraUser, plans.KindSelfApproved) != 1 {
		t.Fatal("the school admin's decision tells the family and the coach")
	}
	// An unauthenticated call has no session.
	if _, err := w.self.GetSelfModule(context.Background(), &epochsv1.GetSelfModuleRequest{Id: sm.Id}); code(err) != codes.Unauthenticated {
		t.Error("no session")
	}
	if _, err := w.self.ProposeSelfModule(context.Background(), &epochsv1.ProposeSelfModuleRequest{}); code(err) != codes.Unauthenticated {
		t.Error("no session")
	}
}

// The notices are listed with the text of the reader's language and the link of the reader's role.
func TestSelfRenderers(t *testing.T) {
	t.Parallel()
	r := plans.SelfRenderers()
	if len(r) != 4 {
		t.Fatalf("four notices: %d", len(r))
	}
	student := &notify.Student{ID: "s", FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: true}}
	v := notify.View{Kind: plans.KindSelfApproved, RelatedID: "r1", Student: student, Params: notify.Params{Before: "Solar", Message: "Gut"}}
	own := r[plans.KindSelfApproved].Render(i18n.DeCH, v)
	if own.Link != "/plan/self-module/r1" || !strings.Contains(own.What, "Nora") || !strings.Contains(own.What, "«Gut»") {
		t.Fatalf("own: %+v", own)
	}
	v.Student = &notify.Student{ID: "s", FirstName: "Nora", LastName: "Keller"}
	coach := r[plans.KindSelfProposed].Render(i18n.En, v)
	if coach.Link != "/coachees/self-modules/r1" || !strings.Contains(coach.What, "Nora Keller") {
		t.Fatalf("coach: %+v", coach)
	}
	v.Student = nil
	if got := r[plans.KindSelfRevision].Render(i18n.FrCH, v); got.What != "" || got.Topic == "" {
		t.Fatalf("no student: %+v", got)
	}
}

// A write that fails in the middle of a change is INTERNAL and the whole change is rolled back; without a
// database every call is INTERNAL (UJ-02.S3).
func TestSelfModule_failures(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	sm, err := w.propose(w.noraCtx, "", fields("Solar-Wetterstation", 15, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	rev, err := w.decide(w.lukasCtx, sm.Id, false, "Mehr Details.")
	if err != nil || rev.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_REVISION_REQUESTED {
		t.Fatal(err)
	}
	propose := func() error { _, err := w.propose(w.noraCtx, "", fields("Zweites", 10, 0, 0)); return err }
	resubmit := func() error {
		_, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
		return err
	}
	for _, c := range []struct {
		table, op string
		calls     []func() error
	}{
		{"self_modules", "INSERT", []func() error{propose}},
		{"self_modules", "UPDATE", []func() error{resubmit}},
		{"notifications", "INSERT", []func() error{propose, resubmit}},
		{"domain_events", "INSERT", []func() error{propose, resubmit}},
	} {
		undo := w.plant(c.table, c.op)
		for i, call := range c.calls {
			if err := call(); code(err) != codes.Internal {
				t.Errorf("call %d with %s %s failing: %v", i, c.table, c.op, err)
			}
		}
		undo()
	}
	// Approving fails the same way while the proposal waits; nothing is saved.
	if _, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"self_modules", "notifications"} {
		op := "UPDATE"
		if table == "notifications" {
			op = "INSERT"
		}
		undo := w.plant(table, op)
		if _, err := w.decide(w.lukasCtx, sm.Id, true, ""); code(err) != codes.Internal {
			t.Errorf("deciding with %s failing: %v", table, err)
		}
		undo()
	}
	got, err := w.self.GetSelfModule(w.noraCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id})
	if err != nil || got.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED {
		t.Fatalf("rolled back: %v %v", got, err)
	}
	// The server's time of day comes with the grid (Als Nächstes of Meine Woche).
	grid, err := w.svc.GetWeekGrid(w.noraCtx, &epochsv1.GetWeekGridRequest{})
	if err != nil || grid.Now != "10:00" {
		t.Fatalf("the grid's time of day: %q %v", grid.GetNow(), err)
	}

	w.pool.Close()
	if _, err := w.self.GetSelfModule(w.noraCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id}); code(err) != codes.Internal {
		t.Errorf("get without a database: %v", err)
	}
	if err := propose(); code(err) != codes.Internal {
		t.Errorf("propose without a database: %v", err)
	}
	if _, err := plans.NewTeacherService(w.svc).GetTeacherWeek(w.lukasCtx, &epochsv1.GetTeacherWeekRequest{}); code(err) != codes.Internal {
		t.Errorf("the week without a database: %v", err)
	}
}

// ADR-23: approving a self module into a window the student's choices hold is said as a warning to the coach and
// done all the same; the other direction (a pick into an approved one's window) is the CLASH of the planner. A
// proposal holds no window until it is approved. Touching ends do not clash.
func TestSelfModule_clashOnApproval(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	film := w.offer("Theater", 4, 3, 3, 0, true)
	if _, err := w.enrol(w.noraCtx, film, ""); err != nil {
		t.Fatal(err)
	}
	sm, err := w.propose(w.noraCtx, "", fields("Kurzfilm", 20, 4, 3))
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: sm.Id})
	if err != nil || len(got.ClashWith) != 1 || got.ClashWith[0].Title != "Theater" || got.ClashWith[0].StartsAt != "11:00" || got.ClashWith[0].Weekday != 4 {
		t.Fatalf("the warning before the decision: %v %v", got.GetClashWith(), err)
	}
	done, err := w.self.DecideSelfModule(w.lukasCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Approve: true})
	if err != nil || done.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED || len(done.ClashWith) != 1 {
		t.Fatalf("approved with the warning: %v %v", done, err)
	}
	// A revision request says nothing about clashes; a window next to the choice (W2 ends at 10:45) clashes with nothing.
	next, err := w.propose(w.noraCtx, "", fields("Daneben", 10, 4, 2))
	if err != nil {
		t.Fatal(err)
	}
	if done, err = w.self.DecideSelfModule(w.lukasCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: next.Id, Approve: true}); err != nil || len(done.ClashWith) != 0 {
		t.Fatalf("touching ends: %v %v", done, err)
	}
	// Without a window there is nothing to clash with.
	bare, _ := w.propose(w.noraCtx, "", fields("Frei", 10, 0, 0))
	if got, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: bare.Id}); err != nil || len(got.ClashWith) != 0 {
		t.Fatalf("no window: %v %v", got.GetClashWith(), err)
	}
}

// A resubmission and a decision take no epoch that is over, like a proposal.
func TestSelfModule_epochOver(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	waiting, _ := w.propose(w.noraCtx, "", fields("Wartet", 10, 0, 0))
	back, _ := w.propose(w.noraCtx, "", fields("Zurück", 10, 0, 0))
	if _, err := w.decide(w.lukasCtx, back.Id, false, "Mehr."); err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2027, 3, 1, 10, 0, 0, 0, clock.Zurich))
	if _, err := w.decide(w.lukasCtx, waiting.Id, true, ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "epoch_over") {
		t.Errorf("deciding after the epoch: %v", err)
	}
	if _, err := w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: back.Id, Fields: fields("Zurück", 10, 0, 0)}); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "epoch_over") {
		t.Errorf("resubmitting after the epoch: %v", err)
	}
}

// Two approved self modules of one student in overlapping windows are a clash too; the same window of the
// other epoch's or another student's is not.
func TestSelfModule_clashWithAnotherSelfModule(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	first, _ := w.propose(w.noraCtx, "", fields("Kurzfilm", 20, 4, 3))
	if _, err := w.decide(w.lukasCtx, first.Id, true, ""); err != nil {
		t.Fatal(err)
	}
	second, _ := w.propose(w.noraCtx, "", fields("Podcast", 10, 4, 3))
	got, err := w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: second.Id})
	if err != nil || len(got.ClashWith) != 1 || got.ClashWith[0].Title != "Kurzfilm" {
		t.Fatalf("the warning: %v %v", got.GetClashWith(), err)
	}
	done, err := w.self.DecideSelfModule(w.lukasCtx, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: second.Id, Approve: true})
	if err != nil || len(done.ClashWith) != 1 {
		t.Fatalf("approved with the warning: %v %v", done, err)
	}
	// The first one is not its own clash.
	if got, _ = w.self.GetSelfModule(w.lukasCtx, &epochsv1.GetSelfModuleRequest{Id: first.Id}); len(got.ClashWith) != 1 || got.ClashWith[0].Title != "Podcast" {
		t.Fatalf("the other direction: %v", got.GetClashWith())
	}
}

// A proposal or resubmission the school admin makes on a student's behalf tells the family and the coach; the
// admin who made it is told nothing (PROFILES §3).
func TestSelfModule_staffProposalTellsFamily(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	sm, err := w.propose(w.adminCtx, w.nora, fields("Kurzfilm", 20, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if w.notices(w.noraUser, plans.KindSelfProposed) != 1 || w.notices(w.mirjam, plans.KindSelfProposed) != 1 ||
		w.notices(w.lukas, plans.KindSelfProposed) != 1 || w.notices(w.admin, plans.KindSelfProposed) != 0 {
		t.Fatal("the family and the coach are told of the proposal")
	}
	// The family's text names who proposed it.
	r := plans.SelfRenderers()[plans.KindSelfProposed]
	var msg string
	if err := w.pool.QueryRow(context.Background(), `SELECT (SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid)`, w.admin).Scan(&msg); err != nil {
		t.Fatal(err)
	}
	view := notify.View{Kind: plans.KindSelfProposed, RelatedID: sm.Id, Student: &notify.Student{ID: w.nora, FirstName: "Norah", LastName: "Keller", Sight: authz.StudentSight{Guardian: true}},
		Params: notify.Params{Before: "Kurzfilm", Message: msg}}
	if got := r.Render(i18n.DeCH, view).What; got != msg+" hat für Norah das Selbstmodul «Kurzfilm» vorgeschlagen." {
		t.Fatalf("the staff text: %q", got)
	}
	if got := r.Render(i18n.En, view).What; !strings.Contains(got, msg+" proposed") {
		t.Fatalf("the staff text in English: %q", got)
	}
	// The renderer is shared: a staff text before leaves the student's own proposal its own text (slice 2D.8).
	own := view
	own.Params.Message = ""
	if got := r.Render(i18n.DeCH, own).What; got != "Norah schlägt das Selbstmodul «Kurzfilm» vor." {
		t.Fatalf("the student's text after a staff text: %q", got)
	}
	if _, err := w.decide(w.lukasCtx, sm.Id, false, "Mehr."); err != nil {
		t.Fatal(err)
	}
	if _, err := w.self.ResubmitSelfModule(w.adminCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: sm.Id, Fields: fields("Kurzfilm", 20, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	if w.notices(w.noraUser, plans.KindSelfResubmitted) != 1 || w.notices(w.mirjam, plans.KindSelfResubmitted) != 1 || w.notices(w.lukas, plans.KindSelfResubmitted) != 1 {
		t.Fatal("the family and the coach are told of the resubmission")
	}
}

// A self module of an earlier school year opens by its epoch (slice 2D.8): reading it, its plan and its week
// works; a decision on it is refused because its epoch is over, not because the epoch is unknown.
func TestSelfModule_earlierYear(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	year := w.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2024/25', '[2024-08-01,2025-08-01)', '2026-08-17') RETURNING academic_year_id::text`)
	epoch := w.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2024-09-02,2024-10-19)', '[2024-08-19 08:00+02,2024-08-30 18:00+02)', '[2024-10-14,2024-10-19)', 7)
		RETURNING epoch_id::text`, year)
	id := w.id(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, created_at, updated_at, decided_at)
		VALUES ($1::uuid, $2::uuid, 'Vogelhaus bauen', 2, 'APPROVED', '2024-08-20T10:00:00Z', '2024-08-20T10:00:00Z', '2024-08-20T10:00:00Z', '2024-08-21T10:00:00Z')
		RETURNING self_module_id::text`, w.nora, epoch)
	got, err := w.self.GetSelfModule(w.noraCtx, &epochsv1.GetSelfModuleRequest{Id: id})
	if err != nil || got.Epoch.GetId() != epoch || got.SelfModule.Fields.Title != "Vogelhaus bauen" || got.TotalTenths != 20 {
		t.Fatalf("the self module of an earlier year: %v %v", got, err)
	}
	plan, err := w.svc.GetPlan(w.noraCtx, &epochsv1.GetPlanRequest{EpochId: epoch})
	if err != nil || plan.Plan.EpochId != epoch || len(plan.Plan.SelfModules) != 1 {
		t.Fatalf("the plan of an earlier year: %v %v", plan, err)
	}
	grid, err := w.svc.GetWeekGrid(w.noraCtx, &epochsv1.GetWeekGridRequest{EpochId: epoch})
	if err != nil || grid.Epoch.GetId() != epoch || len(grid.Epochs) != 1 {
		t.Fatalf("the week of an earlier year: %v %v", grid, err)
	}
	w.exec(`UPDATE self_modules SET state = 'PROPOSED', decided_at = NULL WHERE self_module_id = $1::uuid`, id)
	if _, err := w.decide(w.lukasCtx, id, true, ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "epoch_over") {
		t.Fatalf("a decision in an epoch that is over: %v", err)
	}
	if _, err := w.svc.GetPlan(w.noraCtx, &epochsv1.GetPlanRequest{EpochId: "00000000-0000-0000-0000-000000000000"}); code(err) != codes.NotFound {
		t.Fatalf("an unknown epoch: %v", err)
	}
}

// UJ-17.S57: enrolling several students into a window that a student's approved self module holds names the self module in the
// clash (its title), never an empty one.
func TestSelfModule_theClashOfSeveralNamesIt(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	film := w.offer("Theater", 4, 3, 3, 0, true)
	sm, err := w.propose(w.noraCtx, "", fields("Kurzfilm", 20, 4, 3))
	if err != nil {
		t.Fatal(err)
	}
	// She has a plan (a pick and its removal), as a student with a clash does.
	free, err := w.enrol(w.noraCtx, w.offer("Zeichnen", 2, 1, 1, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Withdraw(w.noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: free.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.decide(w.lukasCtx, sm.Id, true, "Guter Plan."); err != nil {
		t.Fatal(err)
	}
	got, err := w.run(w.adminCtx, film, []string{w.nora}, "", true)
	if err != nil || len(got.Results) != 1 || got.Results[0].Overlap == nil || got.Results[0].Overlap.Title != "Kurzfilm" {
		t.Fatalf("the clash with the self module: %v %v", got, err)
	}
}

// UJ-02.S3: an approved self module is a module of the plan, a proposed one is not yet (REQ-CUST-ACAD-021).
func TestSelfModule_moduleCountCountsOnlyApproved(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	count := func() int32 {
		got, err := w.svc.GetPlan(w.noraCtx, &epochsv1.GetPlanRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Plan.ModuleCount
	}
	approved, err := w.propose(w.noraCtx, "", fields("Solar-Wetterstation", 15, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.propose(w.noraCtx, "", fields("Podcast", 10, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Fatalf("two proposals count no module: %d", n)
	}
	if _, err := w.decide(w.lukasCtx, approved.Id, true, ""); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Fatalf("the approved one counts, the proposed one does not: %d", n)
	}
}

// A window made a fixed block at the same moment a self module takes it: the proposal and the revision wait for the save of the
// windows and then refuse the window.
func TestSelfModule_aWindowFixedWhileItIsProposed(t *testing.T) {
	w := newSelfWorld(t)
	ctx := context.Background()
	m, err := w.propose(w.noraCtx, w.nora, fields("Buchprojekt", 10, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.decide(w.lukasCtx, m.Id, false, "Bitte mit einem Zeitfenster."); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		window int32
		take   func(window int32) error
	}{
		"the proposal": {4, func(n int32) error { return second(w.propose(w.noraCtx, w.nora, fields("Podcast", 10, 4, n))) }},
		"the revision": {5, func(n int32) error {
			return second(w.self.ResubmitSelfModule(w.noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: m.Id, Fields: fields("Buchprojekt", 10, 4, n)}))
		}},
	} {
		tx, err := w.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if err := settings.LockWindows(ctx, tx, ""); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.take(c.window) }()
		testfx.Eventually(t, name+" waits for the windows", func() bool {
			return w.count(`SELECT count(*)::integer FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
		})
		if _, err := tx.Exec(ctx, `UPDATE time_windows SET kind = 'FIXED', label = 'Mittag' WHERE grid_id = default_time_grid_id() AND weekday = 4 AND position = $1`, c.window); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "window") {
			t.Errorf("%s in a window made a fixed block at the same time: %v", name, err)
		}
	}
}
