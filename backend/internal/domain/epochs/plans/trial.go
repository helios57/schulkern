package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Trial participation (slices 2B.8 and 2F.8; REQ-CUST-ACAD-021; UJ-15.S28, S29, UJ-16.S46, E38, E39; DATA-MODEL §4,
// "Trial"; PROFILES §3, "Decide a trial"): a trial is saved CONFIRMED at once (Enrol). After it the module is enrolled
// definitively (ConvertTrial) or removed entirely (Withdraw, cancel_reason REMOVED). While the coach has not confirmed the
// plan the student (a guardian for a child without a login), the offering's teachers and the coach decide; once it is
// confirmed only the coach (also her deputy) and the school admin do (`plan_confirmed`).

// standing is how the caller stands to an enrolment.
type standing int

const (
	// standingNone: no right and no business with the enrolment (the usual PERMISSION_DENIED).
	standingNone standing = iota
	// standingFamily: the student herself, or a guardian who acts for a child without a login.
	standingFamily
	// standingOwner: the student's coach (also her deputy of the day) or the school admin.
	standingOwner
	// standingTeacher: a teacher of the offering who is not the student's coach.
	standingTeacher
	// standingOffice: the secretary (or any other office role) who is neither coach nor school admin.
	standingOffice
)

// enrolmentRef is what the rules about who changes an enrolment need to know of it.
type enrolmentRef struct {
	student, offering, planState string
	trial                        bool
	status                       string
}

// refOf reads the enrolment of a plan; found is false for an unknown or a cancelled enrolment. The plan state is read as it is:
// a caller that decides on it holds the plan lock first (lockForEnrolment).
func refOf(ctx context.Context, db querier, enrolment string) (ref enrolmentRef, found bool, err error) {
	if !isUUID(enrolment) {
		return ref, false, nil
	}
	err = db.QueryRow(ctx, `
		SELECT pl.student_id::text, en.offering_id::text, pl.state, en.trial, en.status
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.enrolment_id = $1::uuid AND en.status <> 'CANCELLED'`, enrolment).
		Scan(&ref.student, &ref.offering, &ref.planState, &ref.trial, &ref.status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ref, false, nil
	}
	return ref, err == nil, err
}

// standingOf tells how the caller stands to the enrolment of ref.
func standingOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, ref enrolmentRef) (standing, error) {
	if _, canAct, staff, err := studentFor(ctx, tx, now, p, ref.student); err == nil && canAct && !staff {
		return standingFamily, nil
	}
	owner, err := ownsRemoval(ctx, tx, now, p, ref.student)
	if err != nil {
		return standingNone, err
	}
	if owner {
		return standingOwner, nil
	}
	var teaches bool
	if err := tx.QueryRow(ctx, `SELECT $3 AND EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`,
		ref.offering, p.UserID, p.Roles.Has(authz.RoleTeacher)).Scan(&teaches); err != nil {
		return standingNone, err
	}
	switch {
	case teaches:
		return standingTeacher, nil
	case p.Roles&authz.Office != 0:
		return standingOffice, nil
	}
	return standingNone, nil
}

// trialActor decides who may decide a trial (PROFILES §3, "Decide a trial") and reports how the caller acts: staff true for the
// coach, the school admin and a teacher of the offering (a notice goes to the family, an audit row is written, the plan keeps its
// state), false for the student and her guardians (a change of her own). Anyone else, and the secretary, are PERMISSION_DENIED
// "student"; the answer `plan_confirmed` is PERMISSION_DENIED for a teacher and the secretary, FAILED_PRECONDITION for the family.
func trialActor(st standing, planState string) (staff bool, err error) {
	confirmed := planState == "CONFIRMED"
	switch {
	case st == standingFamily:
		if confirmed {
			return false, status.Error(codes.FailedPrecondition, ReasonPlanConfirmed)
		}
		return false, nil
	case st == standingOwner:
		return true, nil
	case st == standingTeacher && !confirmed:
		return true, nil
	case (st == standingTeacher || st == standingOffice) && confirmed:
		return false, status.Error(codes.PermissionDenied, ReasonPlanConfirmed)
	}
	return false, status.Error(codes.PermissionDenied, "student")
}

// ConvertTrial turns a trial enrolment into a regular one (*Definitiv einschreiben*): the flag is cleared and the normal rules
// run again as for a new pick (the module's rules, a clash, places, the enrolment window). Without a warning the enrolment is
// REQUESTED in a limited offering (CONFIRMED after the draw with a free place) and CONFIRMED in an unlimited one, so it counts its
// WS from now on; with a warning it waits as PENDING, unless a decider (the student's coach, the school admin, a teacher of the
// offering) turns it: her own warnings are accepted in the same step. The student's own change while the window is open tells
// nobody (PROFILES §3); staff's decision is audited and told to the student's circle and the offering's teachers, and the plan
// keeps its state.
func (s *Service) ConvertTrial(ctx context.Context, req *epochsv1.ConvertTrialRequest) (*epochsv1.ConvertTrialResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	if a := req.GetAlternativeOfferingId(); a != "" && !isUUID(a) {
		return nil, status.Error(codes.InvalidArgument, "alternative_offering_id")
	}
	if id := req.GetStudentId(); id != "" && !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	out := &epochsv1.ConvertTrialResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ConvertTrial", out, func(tx pgx.Tx, now time.Time) error {
		first, found, err := refOf(ctx, tx, req.GetEnrolmentId())
		if err != nil {
			return err
		}
		if !found || (req.GetStudentId() != "" && req.GetStudentId() != first.student) {
			// An unknown enrolment, or one of another student: the usual answers of a student's own call.
			if _, err := studentOf(ctx, tx, now, p, req.GetStudentId()); err != nil {
				return err
			}
			return status.Error(codes.NotFound, "enrolment")
		}
		student := first.student
		// The plan row first (lock.go): the state read below is the one the coach's confirmation sees.
		if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
			return err
		}
		ref, found, err := refOf(ctx, tx, req.GetEnrolmentId())
		if err != nil {
			return err
		}
		if !found {
			return status.Error(codes.NotFound, "enrolment")
		}
		st, err := standingOf(ctx, tx, now, p, ref)
		if err != nil {
			return err
		}
		if st == standingNone {
			// Another student's trial does not exist for her; staff without a right are refused as before.
			if _, err := studentOf(ctx, tx, now, p, req.GetStudentId()); err != nil {
				return err
			}
			return status.Error(codes.NotFound, "enrolment")
		}
		staff, err := trialActor(st, ref.planState)
		if err != nil {
			return err
		}
		var planID, epochID, moduleID string
		var max int
		var state string
		if err := tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, pl.epoch_id::text, o.module_id::text, en.status, coalesce(o.max_participants, 0)
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id
			WHERE en.enrolment_id = $1::uuid AND en.status <> 'CANCELLED'
			FOR UPDATE OF en`, req.GetEnrolmentId()).Scan(&planID, &epochID, &moduleID, &state, &max); err != nil {
			return err
		}
		if !ref.trial || (state != Pending && state != Confirmed) {
			return status.Error(codes.FailedPrecondition, "not_trial")
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		closed, err := openWindow(e, now)
		if err != nil {
			return err
		}
		if closed && !staff {
			return status.Error(codes.FailedPrecondition, ReasonEnrolmentClosed)
		}
		active, err := activeChoices(ctx, tx, planID)
		if err != nil {
			return err
		}
		me, err := choiceOf(ctx, tx, ref.offering)
		if err != nil {
			return err
		}
		var beside []choice
		for _, m := range active {
			if m.id != req.GetEnrolmentId() && m.takes(me) && (m.status == Pending || m.status == Requested || m.status == Confirmed) {
				beside = append(beside, m)
			}
		}
		busy, err := selfBusy(ctx, tx, planID)
		if err != nil {
			return err
		}
		for _, m := range busy {
			if me.takes(m) {
				beside = append(beside, m)
			}
		}
		rules, err := rulesFor(ctx, tx, student, moduleID, e, catalog.Day(now))
		if err != nil {
			return err
		}
		warnings := warningsOf(rules, len(beside) > 0, closed)
		next := stateOfPick(warnings, max)
		// A decider accepts her own entry with a warning in the same step (the coach, the school admin, the offering's teacher).
		accepted := staff && len(warnings) > 0
		if accepted {
			next = Requested
			if max == 0 {
				next = Confirmed
			}
		}
		position := 0
		if next == Requested {
			if next, position, err = afterDraw(ctx, tx, ref.offering, student, max, now); err != nil {
				return err
			}
		}
		alternative := ""
		if next == Requested || next == Waitlisted {
			if alternative = req.GetAlternativeOfferingId(); alternative != "" {
				if err := checkAlternative(ctx, tx, catalog.Day(now), student, ref.offering, alternative); err != nil {
					return err
				}
			}
		}
		decidedBy := ""
		var covers []string
		if accepted {
			decidedBy, covers = p.UserID, causesOf(rules, beside, closed).stored()
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET trial = false, status = $2, warnings = $3, alternative_offering_id = NULLIF($4, '')::uuid,
			       draw_position = NULLIF($5, 0), student_note = NULL,
			       decided_by = NULLIF($7, '')::uuid, decided_at = CASE WHEN $7 <> '' THEN $6::timestamptz END, decision_comment = NULL,
			       accepted_causes = $8, updated_at = $6, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, req.GetEnrolmentId(), next, append([]string{}, warnings...), alternative, position, now, decidedBy, covers); err != nil {
			return err
		}
		if staff {
			if err := s.touched(ctx, tx, now, student, ref.offering); err != nil {
				return err
			}
			if err := s.onTrialDecided(ctx, tx, p, now, student, ref.offering, outcomeTrialEnrolled, accepted); err != nil {
				return err
			}
		} else if err := s.changed(ctx, tx, p, now, planID, student, ref.offering); err != nil {
			return err
		}
		if out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID); err != nil {
			return err
		}
		for _, en := range out.Plan.Enrolments {
			if en.Id == req.GetEnrolmentId() {
				out.Enrolment = en
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("converting a trial", err)
	}
	return out, nil
}

// The outcomes of the notice KindStaffEnrolment (Params.Before) of a trial that staff decided.
const (
	outcomeTrialEnrolled = "trial_enrolled"
	outcomeTrialRemoved  = "trial_removed"
)

// onTrialDecided writes the audit row and the notice of a trial that staff enrolled definitively, removed or brought back: the student's circle
// (herself, her guardians with custody or academic view, her coach) and the offering's teachers are told who acted, never the
// actor (PROFILES §3, "Changes and who is informed"). warned: a warning of the enrolment was accepted in the same step.
func (s *Service) onTrialDecided(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering, outcome string, warned bool) error {
	title, err := titleOf(ctx, tx, offering)
	if err != nil {
		return err
	}
	entry := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offering,
		Field: "offering", Override: warned}
	if outcome != outcomeTrialRemoved {
		entry.Action, entry.After = audit.EnrolledOnBehalf, title
	} else {
		entry.Action, entry.Before = audit.RemovedOnBehalf, title
	}
	if err := audit.Append(ctx, tx, now, entry); err != nil {
		return err
	}
	return s.tellBehalf(ctx, tx, p, now, student, offering, title, outcome)
}
