package plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Submitting a plan (slice 2B.7; REQ-CUST-ACAD-008; UJ-15.E5, UJ-13.S2; DATA-MODEL §4, "Epoch plan"): the
// student, or a guardian for a child without a login, sends a DRAFT to the coach, who is told. A later
// change of the student or a guardian returns a submitted plan to DRAFT and tells the coach again (PROFILES
// §3, "Changes and who is informed"). A plan the coach confirmed is binding (slice 2D.6; owner, 2026-12-10;
// ADR-27; UJ-15.S37, E26): the student and the guardians cannot change it any more, every such command is
// refused with FAILED_PRECONDITION plan_confirmed, and the way forward is the coach, who changes it on the
// student's behalf or sends it back (ReturnPlan).

// ReasonPlanConfirmed is the reason of the refusal of a change by the student or a guardian to a confirmed plan.
const ReasonPlanConfirmed = "plan_confirmed"

// The notices to the coach: a plan submitted, and a plan that is a draft again because it was changed.
const (
	KindPlanSubmitted = "epochs.plan_submitted"
	KindPlanReopened  = "epochs.plan_reopened"
)

// PlanEventType is the type of the live event of a submitted or reopened plan (scope: the office, the coach and the student's circle).
const PlanEventType = "schulkern.epochs.v1.PlanChanged"

// SubmitPlan sends a draft plan to the coach.
func (s *Service) SubmitPlan(ctx context.Context, req *epochsv1.SubmitPlanRequest) (*epochsv1.SubmitPlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SubmitPlanResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SubmitPlan", out, func(tx pgx.Tx, now time.Time) error {
		student, staff, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		var planID, state string
		var active int
		err = tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, pl.state,
			       (SELECT count(*) FROM enrolments en WHERE en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED'))::integer
			FROM epoch_plans pl WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid FOR UPDATE OF pl`, student, e.ID).Scan(&planID, &state, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.FailedPrecondition, "empty_plan")
		}
		if err != nil {
			return err
		}
		if state != "DRAFT" {
			return status.Error(codes.FailedPrecondition, "not_draft")
		}
		if active == 0 {
			return status.Error(codes.FailedPrecondition, "empty_plan")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE epoch_plans SET state = 'SUBMITTED', submitted_at = $2, coach_note = NULL, returned_by = NULL, returned_at = NULL,
			    updated_at = $2, row_version = row_version + 1
			WHERE plan_id = $1::uuid`, planID, now); err != nil {
			return err
		}
		if staff {
			err = s.onBehalfSubmitted(ctx, tx, p, now, student, fmt.Sprint(e.Number))
		} else {
			err = s.tellCoach(ctx, tx, p, now, student, KindPlanSubmitted, e.Number)
		}
		if err != nil {
			return err
		}
		if out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, e.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, s.done("submitting", err)
	}
	return out, nil
}

// changed is called by every change of the student or a guardian to a plan (Enrol, also as a trial, with an
// alternative, replacing a choice or undoing a removal; Withdraw; SetAlternative; ConvertTrial), in the
// change's transaction after the caller locked the plan row: a confirmed plan refuses the change, so the
// whole transaction rolls back with nothing changed and nobody told; otherwise the places of the offerings
// touched changed (live), and a submitted plan is a draft again, which the coach is told.
func (s *Service) changed(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, planID, student string, offerings ...string) error {
	if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID); err != nil {
		return err
	}
	if err := s.touched(ctx, tx, now, student, offerings...); err != nil {
		return err
	}
	var number int
	err := tx.QueryRow(ctx, `
		WITH reopened AS (
		    UPDATE epoch_plans SET state = 'DRAFT', submitted_at = NULL, confirmed_by = NULL, confirmed_at = NULL, override_reason = NULL,
		        override_by = NULL, override_at = NULL, updated_at = $2, row_version = row_version + 1,
		        coach_note = CASE WHEN returned_at IS NULL THEN NULL ELSE coach_note END
		    WHERE plan_id = $1::uuid AND state = 'SUBMITTED' RETURNING epoch_id)
		SELECT e.number FROM reopened r JOIN epochs e ON e.epoch_id = r.epoch_id`, planID, now).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.tellCoach(ctx, tx, p, now, student, KindPlanReopened, number)
}

// notBound refuses a change by the student or a guardian to a plan the coach confirmed. The query reads the
// state of the plan (one row, or none for a plan that does not exist yet) and locks it, so a confirmation
// cannot slip in between the check and the change.
func notBound(ctx context.Context, tx pgx.Tx, query string, args ...any) error {
	var state string
	err := tx.QueryRow(ctx, query, args...).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state == "CONFIRMED" {
		return status.Error(codes.FailedPrecondition, ReasonPlanConfirmed)
	}
	return nil
}

// touched tells everyone who sees the offerings that their places changed (each once); the office's people pages
// follow the plan of student. A change by staff
// on the student's behalf leaves the state of the plan as it is (PROFILES §3).
func (s *Service) touched(ctx context.Context, tx pgx.Tx, now time.Time, student string, offerings ...string) error {
	if len(offerings) > 0 {
		// The office's counts of plans (the dashboard, the person page) follow every pick.
		if err := officeFollows(ctx, tx, now, student); err != nil {
			return err
		}
	}
	slices.Sort(offerings)
	for _, id := range slices.Compact(offerings) {
		if err := touch(ctx, tx, now, id); err != nil {
			return err
		}
	}
	return nil
}

// tellCoach writes the notice to the coach of the student and the coach's deputy of the day (slice 2D.19; never to the
// actor) and sends the office's live event.
func (s *Service) tellCoach(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, kind string, epoch int) error {
	coach, err := coachOf(ctx, tx, student, now)
	if err != nil {
		return err
	}
	deputy, err := deputyOf(ctx, tx, now, coach, student)
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if coach != "" {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student,
			Params: notify.Params{Before: fmt.Sprint(epoch)}}, coach, deputy); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	// The student's circle sees the state of her plan live in *Meine Woche* (slice 2C.4; UJ-15.S15): her own
	// account, her guardians with custody or academic view (not information only) and her coach.
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	for _, u := range []string{coach, deputy} {
		if u != "" && !slices.Contains(circle, u) {
			circle = append(circle, u)
		}
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// touch tells everyone who sees the offering that its places changed.
func touch(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	var module, epoch, personal string
	var version int64
	err := tx.QueryRow(ctx, `
		SELECT module_id::text, epoch_id::text, coalesce(personal_for_student_id::text, ''), row_version
		FROM module_offerings WHERE offering_id = $1::uuid`, id).Scan(&module, &epoch, &personal, &version)
	if err != nil {
		return err
	}
	return offeringChanged(ctx, tx, now, id, module, epoch, personal, version)
}

// coachNameOf is the name of the student's coach of today (catalog.CoachSQL), "" for none.
func coachNameOf(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, student string, now time.Time) (string, error) {
	var name string
	err := db.QueryRow(ctx, `SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = `+catalog.CoachSQL("$1::uuid", "$2::date"),
		student, catalog.Day(now).Format(time.DateOnly)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// PlanRenderers are the texts of the two notices to the coach in the notification list: about a student,
// listed only while the reader may see her.
func PlanRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, View: authz.RoleTeacher, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/"}
			if v.Student != nil {
				t.What = i18n.T(l, key, map[string]string{"student": v.Student.Name(), "epoch": v.Params.Before})
			}
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindPlanSubmitted: text(i18n.NoticePlanSubmitted),
		KindPlanReopened:  text(i18n.NoticePlanReopened),
	}
}
