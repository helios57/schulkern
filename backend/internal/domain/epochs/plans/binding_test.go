package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// A plan the coach confirmed is binding (slice 2D.6; owner, 2026-12-10; ADR-27; UJ-15.S37, E26) against a
// clone of the fixtures: every change of the student or a guardian is refused with FAILED_PRECONDITION
// plan_confirmed and leaves everything as it was, with nobody told; the coach and the office still change the
// plan on the student's behalf and it stays confirmed; once the coach sends it back the student changes it
// again, and a change of a submitted plan returns it to a draft.

// refused checks that a command was refused because the plan is confirmed.
func refused(t *testing.T, what string, err error) {
	t.Helper()
	if code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), plans.ReasonPlanConfirmed) {
		t.Errorf("%s on a confirmed plan: %v", what, err)
	}
}

// snapshot is everything a refused command must leave as it was: the plans, the enrolments, the self
// modules, the notices and the live events.
func (s *site) snapshot() string {
	s.t.Helper()
	return s.id(`SELECT concat_ws('|',
		(SELECT string_agg(plan_id::text || state || row_version, ',' ORDER BY plan_id) FROM epoch_plans),
		(SELECT string_agg(enrolment_id::text || status || trial || coalesce(alternative_offering_id::text, '') || row_version, ',' ORDER BY enrolment_id) FROM enrolments),
		(SELECT string_agg(self_module_id::text || state || row_version, ',' ORDER BY self_module_id) FROM self_modules),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM domain_events))`)
}

// UJ-15.E26 UJ-15.S37
func TestConfirmedPlanIsBinding(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	self := plans.NewSelfModuleService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	theater := s.offer("Theater", 3, 1, 1, 0, true)
	limited := s.offer("Töpfern", 2, 4, 4, 6, true)
	zeichnen := s.offer("Zeichnen", 2, 4, 4, 0, true)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora))
	lukasID := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)

	// Nora's plan: Mathematik (confirmed), Töpfern (a place asked for), a trial in Geschichte and a self module
	// her coach sent back for a revision. She submits it and Lukas confirms it.
	held, err := s.enrol(noraCtx, math, "")
	if err != nil {
		t.Fatal(err)
	}
	asked, err := s.enrol(noraCtx, limited, "")
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("Töpfern: %v %v", asked, err)
	}
	tried, err := s.trial(noraCtx, history, "")
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := self.DecideSelfModule(lukas, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Comment: "Bitte genauer."}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}

	// Every change of hers is refused, and nothing changes.
	before := s.snapshot()
	enrol := func(ctx context.Context, student, offering, replace string, trial bool) error {
		_, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: offering, ReplaceEnrolmentId: replace, Trial: trial})
		return err
	}
	refused(t, "a pick", enrol(noraCtx, "", theater, "", false))
	refused(t, "a pick that replaces a choice", enrol(noraCtx, "", zeichnen, asked.Enrolment.Id, false))
	refused(t, "a trial", enrol(noraCtx, "", zeichnen, "", true))
	_, err = s.svc.Withdraw(noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: held.Enrolment.Id})
	refused(t, "a removal", err)
	_, err = s.svc.Withdraw(noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id})
	refused(t, "taking back a pending trial", err)
	_, err = s.svc.SetAlternative(noraCtx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: zeichnen})
	refused(t, "an alternative", err)
	_, err = s.convert(noraCtx, tried.Enrolment.Id, "")
	refused(t, "a trial turned regular", err)
	_, err = self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), Fields: fields("Podcast", 10, 0, 0)})
	refused(t, "a self-module proposal", err)
	_, err = self.ResubmitSelfModule(noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	refused(t, "a self-module revision", err)
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); code(err) != codes.FailedPrecondition {
		t.Errorf("submitting a confirmed plan: %v", err)
	}
	if after := s.snapshot(); after != before {
		t.Fatalf("a refused change changed something:\n%s\n%s", before, after)
	}
	// She still reads everything.
	if got, err := s.svc.GetPlan(noraCtx, &epochsv1.GetPlanRequest{}); err != nil || !got.CanAct || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("her plan: %v %v", got, err)
	}
	if _, err := s.svc.SearchOfferings(noraCtx, &epochsv1.SearchOfferingsRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.GetOfferingInfo(noraCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: theater}); err != nil {
		t.Fatal(err)
	}

	// Her coach and the office change it on her behalf: the plan stays confirmed, and the school admin may
	// propose a self module for her.
	if err := enrol(lukas, nora, theater, "", false); err != nil {
		t.Fatalf("the coach on her behalf: %v", err)
	}
	if _, err := s.svc.Withdraw(admin, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: nora, EnrolmentId: held.Enrolment.Id}); err != nil {
		t.Fatalf("the office on her behalf: %v", err)
	}
	if _, err := self.ProposeSelfModule(admin, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: nora, Fields: fields("Podcast", 10, 0, 0)}); err != nil {
		t.Fatalf("the school admin proposes for her: %v", err)
	}
	if got, _ := s.svc.GetPlan(noraCtx, &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("changes by staff keep the plan confirmed: %v", got.Plan)
	}
	if s.notices(lukasID, plans.KindPlanReopened) != 0 {
		t.Fatal("nobody reopened the plan")
	}

	// Lukas sends it back: she changes it again, and the plan is a draft until she submits it.
	if _, err := coach.ReturnPlan(lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "Wie besprochen: Töpfern statt Zeichnen."}); err != nil {
		t.Fatal(err)
	}
	if err := enrol(noraCtx, "", zeichnen, asked.Enrolment.Id, false); err != nil {
		t.Fatalf("a change after the return: %v", err)
	}
	if _, err := self.ResubmitSelfModule(noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)}); err != nil {
		t.Fatalf("a revision after the return: %v", err)
	}
	if got, _ := s.svc.GetPlan(noraCtx, &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || s.notices(lukasID, plans.KindPlanReopened) != 0 {
		t.Fatalf("a returned plan stays a draft: %v", got.Plan)
	}

	// A submitted plan is not binding: her change returns it to a draft and Lukas is told.
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Withdraw(noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(noraCtx, &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || s.notices(lukasID, plans.KindPlanReopened) != 1 {
		t.Fatalf("a submitted plan is a draft again: %v", got.Plan)
	}
}

// UJ-15.E26
func TestConfirmedPlanIsBinding_guardian(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	self := plans.NewSelfModuleService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	mirjam := s.as(s.user("mirjam@example.ch"))
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	leoCoach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, leo))

	limited := s.offer("Töpfern", 2, 4, 4, 6, true)
	zeichnen := s.offer("Zeichnen", 2, 4, 4, 0, true)
	theater := s.offer("Theater", 3, 1, 1, 0, true)

	// Mirjam builds the plan of Leo (no login): Mathematik, Töpfern (a place asked for), a trial in Theater and a
	// self module his coach sent back for a revision. She submits it; his coach confirms it.
	got, err := s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: math})
	if err != nil {
		t.Fatal(err)
	}
	asked, err := s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: limited})
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("Töpfern: %v %v", asked, err)
	}
	tried, err := s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: theater, Trial: true})
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := self.ProposeSelfModule(mirjam, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: leo, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := self.DecideSelfModule(leoCoach, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Comment: "Bitte genauer."}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(mirjam, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: leo}); err != nil {
		t.Fatal(err)
	}
	if _, err := coach.ConfirmPlan(leoCoach, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: leo, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}

	// Her changes are refused and nothing changes.
	before := s.snapshot()
	_, err = s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: history})
	refused(t, "the guardian's pick", err)
	_, err = s.svc.Withdraw(mirjam, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: got.Enrolment.Id})
	refused(t, "the guardian's removal", err)
	_, err = s.svc.SetAlternative(mirjam, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: zeichnen})
	refused(t, "the guardian's alternative", err)
	_, err = s.svc.ConvertTrial(mirjam, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: tried.Enrolment.Id})
	refused(t, "the guardian's trial turned regular", err)
	_, err = self.ProposeSelfModule(mirjam, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: leo, Fields: fields("Vogelhaus bauen", 10, 0, 0)})
	refused(t, "the guardian's self-module proposal", err)
	_, err = self.ResubmitSelfModule(mirjam, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	refused(t, "the guardian's self-module revision", err)
	if after := s.snapshot(); after != before {
		t.Fatalf("a refused change changed something:\n%s\n%s", before, after)
	}

	// His coach enrols him on his behalf: allowed, and the plan stays confirmed.
	if _, err := s.svc.Enrol(leoCoach, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: history}); err != nil {
		t.Fatalf("the coach on his behalf: %v", err)
	}
	if p, _ := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); p.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || !p.CanAct {
		t.Fatalf("Leo's plan after the coach's change: %v", p)
	}
}

// A removal after the window on a confirmed plan is not a closed window and no request: the student is sent to the
// coach (owner, 2026-12-10, ADR-27); on a plan that is not confirmed the window decides as before.
func TestConfirmedPlanWithdrawAfterWindow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora))
	held, err := s.enrol(noraCtx, math, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	withdraw := func() error {
		_, err := s.svc.Withdraw(noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: held.Enrolment.Id, SendRequest: true})
		return err
	}
	s.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	// A plan that is not confirmed: the closed window is a warning and the removal a request to the coach (UJ-15.E2).
	if err := withdraw(); err != nil {
		t.Fatalf("a submitted plan after the window: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM override_requests WHERE status = 'PENDING' AND kind = $1`, plans.KindWithdrawRequest); n != 1 {
		t.Fatalf("the request: %d", n)
	}
	if _, err := coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	if err := withdraw(); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != plans.ReasonPlanConfirmed {
		t.Fatalf("a confirmed plan after the window: %v", err)
	}
	// No second request came of it (UJ-15.E27).
	if n := s.count(`SELECT count(*) FROM override_requests`); n != 1 {
		t.Fatalf("requests after the refusal: %d", n)
	}
}

// On a confirmed plan the answer is plan_confirmed before every other business refusal (a closed or not yet open window,
// not a requested enrolment, not a trial); on a submitted plan the old reason stands (owner, 2026-12-10, ADR-27).
// UJ-15.E26
func TestConfirmedPlanRefusalComesFirst(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	limited := s.offer("Töpfern", 2, 4, 4, 6, true)
	zeichnen := s.offer("Zeichnen", 2, 4, 4, 0, true)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora))
	held, err := s.enrol(noraCtx, math, "")
	if err != nil {
		t.Fatal(err)
	}
	asked, err := s.enrol(noraCtx, limited, "")
	if err != nil {
		t.Fatal(err)
	}
	tried, err := s.trial(noraCtx, history, "")
	if err != nil {
		t.Fatal(err)
	}
	self := plans.NewSelfModuleService(s.svc)
	proposed, err := self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := self.DecideSelfModule(lukas, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Comment: "Bitte genauer."}); err != nil {
		t.Fatal(err)
	}
	epoch := proposed.SelfModule.EpochId
	over := time.Date(2027, 1, 4, 9, 0, 0, 0, clock.Zurich)
	if _, err := s.svc.SubmitPlan(noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	// Each command with the business refusal it meets: the window closed, not open yet, not requested, not a trial.
	closed := time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich)
	notOpen := time.Date(2026, 1, 5, 9, 0, 0, 0, clock.Zurich)
	cases := []struct {
		name string
		at   time.Time
		want string
		call func() error
	}{
		{"an alternative after the window", closed, "window_closed", func() error {
			_, err := s.svc.SetAlternative(noraCtx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: zeichnen})
			return err
		}},
		{"an alternative on an enrolment not asked for", closed, "not_requested", func() error {
			_, err := s.svc.SetAlternative(noraCtx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: held.Enrolment.Id})
			return err
		}},
		{"a trial turned regular after the window", closed, plans.ReasonEnrolmentClosed, func() error {
			_, err := s.convert(noraCtx, tried.Enrolment.Id, "")
			return err
		}},
		{"a self module after the window", closed, plans.ReasonEnrolmentClosed, func() error {
			_, err := self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: epoch, Fields: fields("Vogelhaus", 10, 0, 0)})
			return err
		}},
		{"a trial turned regular that is none", closed, "not_trial", func() error {
			_, err := s.convert(noraCtx, held.Enrolment.Id, "")
			return err
		}},
		{"a pick before the window opens", notOpen, "window_not_open", func() error {
			_, err := s.svc.Enrol(noraCtx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: zeichnen})
			return err
		}},
		{"a replacement after the window", closed, plans.ReasonEnrolmentClosed, func() error {
			_, err := s.svc.Enrol(noraCtx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: zeichnen, ReplaceEnrolmentId: held.Enrolment.Id})
			return err
		}},
	}
	for _, c := range cases {
		s.clock.Set(c.at)
		if err := c.call(); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != c.want {
			t.Errorf("%s on a submitted plan: %v, want %s", c.name, err, c.want)
		}
	}
	// The coach confirms, and the binding plan answers first everywhere.
	s.clock.Set(closed)
	if _, err := coach.ConfirmPlan(lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	before := s.snapshot()
	for _, c := range cases {
		s.clock.Set(c.at)
		refused(t, c.name, c.call())
	}
	s.clock.Set(closed)
	_, err = s.convert(noraCtx, tried.Enrolment.Id, "")
	refused(t, "a trial turned regular after the window", err)
	// A self module: the binding plan answers before an invalid window and before the epoch's end.
	_, err = self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: epoch, Fields: fields("Podcast", 10, 9, 9)})
	refused(t, "a self-module proposal in no window", err)
	_, err = self.ResubmitSelfModule(noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Fields: fields("Solar-Wetterstation", 15, 9, 9)})
	refused(t, "a self-module revision in no window", err)
	s.clock.Set(over)
	_, err = self.ProposeSelfModule(noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: epoch, Fields: fields("Podcast", 10, 0, 0)})
	refused(t, "a self-module proposal after the epoch", err)
	_, err = self.ResubmitSelfModule(noraCtx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: proposed.SelfModule.Id, Fields: fields("Solar-Wetterstation", 15, 0, 0)})
	refused(t, "a self-module revision after the epoch", err)
	if after := s.snapshot(); after != before {
		t.Fatalf("a refused change changed something:\n%s\n%s", before, after)
	}
}
