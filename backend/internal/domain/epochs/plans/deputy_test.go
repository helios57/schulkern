package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// A coach's deputy (slice 2D.19; REQ-CUST-GOV-030; UJ-16.S35, E29) against a clone of the fixtures: Petra Lang stands
// in for Lukas Meier from 06.10. to 08.10.2026. In that period she has the coach's rights on his coachees of the day
// and their decisions in her lists; before and after, and for a student who is no longer his, she has none.
func TestCoachDeputy_rights(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach, teacher := plans.NewCoachService(s.svc), plans.NewTeacherService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	theater := s.offer("Theater", 2, 1, 1, 0, true)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	petra := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	simon := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	jonas := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Jonas' AND last_name = 'Flury'`)
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at)
		VALUES ($1::uuid, $2::uuid, daterange('2026-10-06', '2026-10-08', '[]'), $3)`, lukas, petra, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	ctx := s.as(petra)
	confirm := func(student string) error {
		_, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: student, OverrideReason: "Probe"})
		return err
	}
	own, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})
	if err != nil {
		t.Fatal(err)
	}

	// Before the first day: nothing of his. Her live stream opens now, with the scopes of a teacher.
	s.clock.Set(time.Date(2026, 10, 5, 23, 59, 0, 0, clock.Zurich))
	hub := events.NewHub()
	stream, _ := hub.SubscribeAs(events.Owner{UserID: petra, SessionID: "s"}, events.Scopes(session.Principal{UserID: petra, SessionID: "s", Roles: authz.RoleTeacher}))
	defer hub.Unsubscribe(stream)
	if _, err := s.enrol(s.as(noraUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(s.as(noraUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if got, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{}); err != nil || len(got.DeputyFor) != 0 {
		t.Fatalf("before: %v %v", got.GetDeputyFor(), err)
	}
	if err := confirm(nora); code(err) != codes.PermissionDenied {
		t.Fatalf("confirm before the first day: %v", err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindPlanSubmitted, petra) != 0 {
		t.Fatal("told before her period")
	}

	// In the period: his ten coachees under *In Stellvertretung für Lukas Meier*, his plans to confirm marked, the rights.
	s.clock.Set(time.Date(2026, 10, 6, 8, 0, 0, 0, clock.Zurich))
	list, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})
	if err != nil || len(list.DeputyFor) != 1 || list.DeputyFor[0].CoachName != "Lukas Meier" || len(list.DeputyFor[0].Coachees) != 10 ||
		list.DeputyFor[0].LastDay.GetDay() != 8 || len(list.Coachees) != len(own.Coachees) {
		t.Fatalf("in the period: %v %v", list, err)
	}
	week, err := teacher.GetTeacherWeek(ctx, &epochsv1.GetTeacherWeekRequest{})
	if err != nil || int(week.Coachees) != len(own.Coachees) || len(week.PlansToConfirm) != 1 || week.PlansToConfirm[0].StudentId != nora ||
		week.PlansToConfirm[0].DeputyFor != "Lukas Meier" {
		t.Fatalf("the week: %v %v", week.GetPlansToConfirm(), err)
	}
	if plan, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: nora}); err != nil || plan.ReadOnly {
		t.Fatalf("the coachee's plan: %v", err)
	}
	if err := confirm(nora); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	// The coach is told as when another person acted.
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindPlanConfirmed, lukas) != 1 {
		t.Fatal("the coach is not told")
	}
	// On Nora's behalf: accepted as the coach accepts her own entry, the plan stays confirmed.
	got, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: nora, OfferingId: theater})
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || got.Enrolment.EnteredByName != "Petra Lang" {
		t.Fatalf("on behalf: %v %v", got, err)
	}
	if p, err := s.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: nora}); err != nil || !p.Decides || p.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the plan: %v %v", p, err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.staff_enrolment' AND user_id = $1::uuid`, lukas) != 1 {
		t.Fatal("the coach is not told of the entry")
	}
	// A student who submits in the period tells the deputy too.
	jonasUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, jonas)
	if _, err := s.enrol(s.as(jonasUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(s.as(jonasUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindPlanSubmitted, petra) != 1 {
		t.Fatal("the deputy is not told of the submitted plan")
	}
	// The stream opened before her first day receives the plan event of his coachee on that day, without a job: the
	// event goes to every teacher (scope teachers), so nothing about it is checked at delivery.
	var e events.Event
	if err := s.pool.QueryRow(context.Background(), `
		SELECT scopes, type, entity_id::text, row_version, payload FROM domain_events WHERE type = $1 AND entity_id = $2::uuid
		ORDER BY created_at DESC, event_id DESC LIMIT 1`, plans.PlanEventType, jonas).Scan(&e.Scopes, &e.Type, &e.EntityID, &e.RowVersion, &e.Payload); err != nil {
		t.Fatal(err)
	}
	e.Seq = 1
	hub.Publish([]events.Event{e})
	select {
	case b := <-stream.Events():
		if got := b[0]; got.EntityID != jonas {
			t.Fatalf("another event: %v", got)
		}
	default:
		t.Fatalf("the stream did not get the plan event (scopes %v)", e.Scopes)
	}
	// A coach change in the period: Jonas is no longer Lukas Meier's, so no longer hers.
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, jonas, simon); err != nil {
		t.Fatal(err)
	}
	if err := confirm(jonas); code(err) != codes.PermissionDenied {
		t.Fatalf("a student of another coach: %v", err)
	}
	if list, _ := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{}); len(list.DeputyFor[0].Coachees) != 9 {
		t.Fatalf("after the coach change: %d", len(list.DeputyFor[0].Coachees))
	}

	// After the last day: nothing of his, without a job.
	s.clock.Set(time.Date(2026, 10, 9, 0, 0, 1, 0, clock.Zurich))
	if list, err := coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{}); err != nil || len(list.DeputyFor) != 0 {
		t.Fatalf("after: %v", err)
	}
	if _, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "x"}); code(err) != codes.PermissionDenied {
		t.Fatalf("return after the last day: %v", err)
	}
	if _, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: nora, OfferingId: math}); code(err) != codes.PermissionDenied {
		t.Fatalf("on behalf after the last day: %v", err)
	}
	if week, err := teacher.GetTeacherWeek(ctx, &epochsv1.GetTeacherWeekRequest{}); err != nil || len(week.PlansToConfirm) != 0 {
		t.Fatalf("the week after: %v %v", week.GetPlansToConfirm(), err)
	}
	// The coach keeps every right.
	if _, err := coach.ReturnPlan(s.as(lukas), &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "zurück"}); err != nil {
		t.Fatalf("the coach: %v", err)
	}
}
