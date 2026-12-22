package staff

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

func exitProto(x *Exit) *corev1.StaffExit {
	if x == nil {
		return nil
	}
	return &corev1.StaffExit{LastDay: dayProto(x.LastDay), SuccessorUserId: x.SuccessorID, SuccessorName: x.SuccessorName, Message: x.Message,
		OverrideReason: x.OverrideNote, Version: x.Version, State: corev1.StaffExitState(corev1.StaffExitState_value["STAFF_EXIT_STATE_"+x.State])}
}

func dayProto(d time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

// dayOf is a day as a date at midnight UTC; the zero time for none and for one the calendar does not have.
func dayOf(d *commonv1.LocalDate) time.Time {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	if d == nil || t.Year() != int(d.GetYear()) || int32(t.Month()) != d.GetMonth() || int32(t.Day()) != d.GetDay() {
		return time.Time{}
	}
	return t
}

// PreviewStaffExit reads what an exit would do. See the contract in staff.proto.
func (s *Service) PreviewStaffExit(ctx context.Context, req *corev1.PreviewStaffExitRequest) (*corev1.PreviewStaffExitResponse, error) {
	if _, _, err := principal(ctx); err != nil {
		return nil, err
	}
	fail := func(err error) (*corev1.PreviewStaffExitResponse, error) { return nil, s.fail(err, "PreviewStaffExit") }
	if !isUUID(req.GetUserId()) {
		return fail(ErrNotFound)
	}
	day := dayOf(req.GetLastDay())
	if day.IsZero() {
		return fail(ErrLastDay)
	}
	var roles int32
	err := s.pool.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, req.GetUserId(), int32(authz.StaffRoles)).Scan(&roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(ErrNotFound)
	}
	if err != nil {
		return fail(err)
	}
	items, err := s.people.Holds(ctx, s.pool, req.GetUserId(), day.AddDate(0, 0, 1))
	if err != nil {
		return fail(err)
	}
	out := &corev1.PreviewStaffExitResponse{}
	for _, i := range items {
		out.Items = append(out.Items, &corev1.HandoverItem{Kind: i.Kind, Count: int32(i.Count), Names: i.Names})
	}
	for _, r := range authz.Role(roles).Each() {
		if r.Staff() {
			out.EndingRoles = append(out.EndingRoles, corev1.Role(corev1.Role_value["ROLE_"+r.Names()[0]]))
		}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.first_name || ' ' || st.last_name FROM guardians g JOIN student_guardians sg USING (guardian_id) JOIN students st USING (student_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date ORDER BY st.first_name, st.last_name, st.student_id`,
		req.GetUserId(), dayText(s.clock.Now()))
	if err != nil {
		return fail(fmt.Errorf("staff: reading the children: %w", err))
	}
	if out.Children, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return fail(fmt.Errorf("staff: reading the children: %w", err))
	}
	return out, nil
}

// PlanStaffExit plans or changes an exit. See the contract in staff.proto.
func (s *Service) PlanStaffExit(ctx context.Context, req *corev1.PlanStaffExitRequest) (*corev1.PlanStaffExitResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	in := ExitPlan{UserID: req.GetUserId(), SuccessorID: req.GetSuccessorUserId(), LastDay: dayOf(req.GetLastDay()), Message: req.GetMessage(),
		OverrideNote: req.GetOverrideReason(), Version: req.GetVersion()}
	out := &corev1.PlanStaffExitResponse{}
	var warnings []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "PlanStaffExit", out, func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		x, warned, err := PlanExit(ctx, tx, now, actor, p.SessionID, in, batch)
		if err != nil {
			warnings = warned
			return err
		}
		out.Exit = exitProto(x)
		return people.Announce(ctx, tx, now, x.UserID)
	})
	if len(warnings) > 0 {
		// Nothing is stored: the same command with a reason goes through.
		return &corev1.PlanStaffExitResponse{Warnings: warnings}, nil
	}
	return out, err
}

// LiftStaffExit lifts a planned exit. See the contract in staff.proto.
func (s *Service) LiftStaffExit(ctx context.Context, req *corev1.LiftStaffExitRequest) (*corev1.LiftStaffExitResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.LiftStaffExitResponse{}
	return out, s.command(ctx, p, req.GetIdempotencyKey(), "LiftStaffExit", out, func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		x, err := LiftExit(ctx, tx, now, actor, p.SessionID, req.GetUserId(), req.GetVersion(), batch)
		if err != nil {
			return err
		}
		return people.Announce(ctx, tx, now, x.UserID)
	})
}
