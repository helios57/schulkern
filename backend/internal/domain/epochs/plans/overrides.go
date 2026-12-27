package plans

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The requests to the owners of soft rules this feature registers with core (slice 2D.4; ADR-23, ADR-24;
// UJ-15.E2, UJ-16.S24): the removal of an enrolment after the window, which the student's coach owns, and a place over the
// maximum, which the offering's teachers own. The school admin decides both.
const (
	// KindWithdrawRequest and KindOverMaximumRequest are the kinds of request (override_requests.kind).
	KindWithdrawRequest    = "epochs.withdraw"
	KindOverMaximumRequest = "epochs.enrol_over_maximum"
	// The notices: the request told to the owners, the decision told to the requester (Params.Before the student's name or
	// "approved"/"declined", After the title, Message the requester or decider, Subject the reason).
	KindWithdrawRequested = "epochs.withdraw_requested"
	// KindWithdrawRequestedSelf is the same notice when the student asks herself.
	KindWithdrawRequestedSelf = "epochs.withdraw_requested_self"
	KindWithdrawDecided       = "epochs.withdraw_decided"
	KindCapacityRequested     = "epochs.capacity_requested"
	KindCapacityDecided       = "epochs.capacity_decided"
	// KindPlanRemoved tells whom an enrolment's removal after the window concerns (subject the student, related the
	// offering, After the title, Message the actor, Subject the reason).
	KindPlanRemoved = "epochs.plan_removed"
)

// Overrides is the registry of the requests this service stores into.
func (s *Service) Overrides() *override.Registry { return s.overrides }

// lockPlanOf takes the lock a command takes first, the plan of the student for the epoch of the offering, before the decision
// locks the request (the order of a command that asks again while the plan is locked).
func lockPlanOf(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
	if r.StudentID == "" || r.TargetID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans WHERE student_id = $2::uuid
		  AND epoch_id = (SELECT epoch_id FROM module_offerings WHERE offering_id = $1::uuid) FOR UPDATE`, r.TargetID, r.StudentID)
	return err
}

// teachersOf lists the teachers of an offering.
func teachersOf(ctx context.Context, db override.Querier, offering string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, offering)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// describe reads the title of the offering a request names and its confirmed participants; `delta` is an SQL expression of the
// change the request brings ($1 the offering is `o`, $2 the student).
func describe(ctx context.Context, db override.Querier, r override.Request, delta string) (d override.Detail, err error) {
	var change int32
	err = db.QueryRow(ctx, `
		SELECT m.title || coalesce(' · ' || o.group_label, ''),
		       (SELECT count(*) FROM enrolments WHERE offering_id = o.offering_id AND status = 'CONFIRMED' AND NOT trial)::integer, `+delta+`
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`, r.TargetID, r.StudentID).
		Scan(&d.Subject, &d.Before, &change)
	d.After = d.Before + change
	return d, err
}

// replayWithdraw runs the stored removal as the decider, with her reason.
func (s *Service) replayWithdraw(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r override.Request, reason string, skip []string) error {
	var req epochsv1.WithdrawRequest
	if err := proto.Unmarshal(r.Payload, &req); err != nil {
		return err
	}
	req.OverrideReason, req.SendRequest, req.StudentId = reason, false, r.StudentID
	return s.withdrawIn(ctx, tx, now, decider, r.StudentID, true, &req, skip, nil, &epochsv1.WithdrawResponse{})
}

// removedAfterWindow writes the audit row and the notices of an enrolment removed after the window with the owner's
// reason (slice 2D.4; UJ-15.E2): the student herself, her guardians with custody or academic view, her coach and the
// offering's teachers, never the actor and never `skip` (the requester, who gets the notice of the decision).
func (s *Service) removedAfterWindow(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering, reason string, skip, warnings []string) error {
	title, err := titleOf(ctx, tx, offering)
	if err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.RemovedOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offering, Field: "offering", Before: title, After: strings.Join(warnings, ","),
		Reason: reason, Override: true}); err != nil {
		return err
	}
	return s.tellCircle(ctx, tx, p, now, student, offering, KindPlanRemoved, notify.Params{After: title, Subject: reason}, skip)
}
