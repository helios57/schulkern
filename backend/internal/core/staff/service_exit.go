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
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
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

// exitAnswer is an exit with what is open and who took over what. A handover with nothing left is done, also when everything went to
// somebody by hand.
func (s *Service) exitAnswer(ctx context.Context, db people.Querier, x *Exit) (*corev1.StaffExit, error) {
	out := exitProto(x)
	if x == nil {
		return nil, nil
	}
	if x.State == Planned {
		out.AccessOpen = x.ToldOpen
		return out, nil
	}
	if x.State == Ended {
		items, err := s.people.Open(ctx, db, x.UserID, x.LastDay)
		if err != nil {
			return nil, err
		}
		if out.Open = itemsProto(items); len(items) == 0 {
			out.State = corev1.StaffExitState_STAFF_EXIT_STATE_DONE
		}
	}
	rows, err := db.Query(ctx, `
		SELECT u.first_name || ' ' || u.last_name, p.taker_id::text, p.kind, p.count, p.names FROM staff_exit_parts p JOIN users u ON u.user_id = p.taker_id
		WHERE p.exit_id = $1::uuid ORDER BY min(p.taken_at) OVER (PARTITION BY p.taker_id), p.taker_id,
		      array_position(ARRAY['classes', 'coachees', 'deputies', 'offerings', 'sheets', 'modules', 'special_offerings'], p.kind), p.kind`, x.ID)
	if err != nil {
		return nil, fmt.Errorf("staff: reading a handover: %w", err)
	}
	var name, taker, last string
	var item corev1.HandoverItem
	if _, err := pgx.ForEachRow(rows, []any{&name, &taker, &item.Kind, &item.Count, &item.Names}, func() error {
		if taker != last {
			out.Handed, last = append(out.Handed, &corev1.HandedOver{Name: name}), taker
		}
		to := out.Handed[len(out.Handed)-1]
		to.Items = append(to.Items, &corev1.HandoverItem{Kind: item.Kind, Count: item.Count, Names: item.Names})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("staff: reading a handover: %w", err)
	}
	return out, nil
}

func itemsProto(items []people.HandoverItem) []*corev1.HandoverItem {
	var out []*corev1.HandoverItem
	for _, i := range items {
		out = append(out, &corev1.HandoverItem{Kind: i.Kind, Count: int32(i.Count), Names: i.Names})
	}
	return out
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
	items, err := s.people.Holds(ctx, s.pool, req.GetUserId(), day)
	if err != nil {
		return fail(err)
	}
	out := &corev1.PreviewStaffExitResponse{Items: itemsProto(items)}
	if out.PreparedYear, err = schoolyear.PreparedYearOf(ctx, s.pool, req.GetUserId()); err != nil {
		return fail(err)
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
		OverrideNote: req.GetOverrideReason(), Version: req.GetVersion(), ReplacementID: req.GetReplacementUserId()}
	out := &corev1.PlanStaffExitResponse{}
	var warnings Warnings
	err = s.command(ctx, p, req.GetIdempotencyKey(), "PlanStaffExit", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		// A visitor of the demo sends no mail to a person who is no persona of it.
		for _, id := range []string{in.UserID, in.SuccessorID, in.ReplacementID} {
			if err := checkDemo(ctx, tx, s.domain, p.SessionID, id); err != nil {
				return err
			}
		}
		x, warned, err := s.PlanExit(ctx, tx, now, actor, p.SessionID, in, batch)
		if err != nil {
			warnings = warned
			return err
		}
		if out.Exit, err = s.exitAnswer(ctx, tx, x); err != nil {
			return err
		}
		return people.Announce(ctx, tx, now, x.UserID)
	}, func(tx pgx.Tx) error {
		x, err := CurrentExit(ctx, tx, req.GetUserId())
		if err != nil {
			return err
		}
		out.Exit, err = s.exitAnswer(ctx, tx, x)
		return err
	})
	if len(warnings.Codes) > 0 {
		// Nothing is stored: the same command with what the warnings ask for goes through.
		return &corev1.PlanStaffExitResponse{Warnings: warnings.Codes, SuccessorFor: warnings.For}, nil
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
	return out, s.command(ctx, p, req.GetIdempotencyKey(), "LiftStaffExit", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		if err := checkDemo(ctx, tx, s.domain, p.SessionID, req.GetUserId()); err != nil {
			return err
		}
		x, err := LiftExit(ctx, tx, now, actor, p.SessionID, req.GetUserId(), req.GetVersion(), batch)
		if err != nil {
			return err
		}
		return people.Announce(ctx, tx, now, x.UserID)
	}, nil)
}

// CompleteStaffHandover hands over what stayed open. See the contract in staff.proto.
func (s *Service) CompleteStaffHandover(ctx context.Context, req *corev1.CompleteStaffHandoverRequest) (*corev1.CompleteStaffHandoverResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var handed people.HandedOver
	out := &corev1.CompleteStaffHandoverResponse{}
	if err := s.command(ctx, p, req.GetIdempotencyKey(), "CompleteStaffHandover", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		for _, id := range []string{req.GetUserId(), req.GetSuccessorUserId()} {
			if err := checkDemo(ctx, tx, s.domain, p.SessionID, id); err != nil {
				return err
			}
		}
		x, h, err := s.CompleteHandover(ctx, tx, now, actor, p.SessionID, Completion{UserID: req.GetUserId(), SuccessorID: req.GetSuccessorUserId(),
			OverrideNote: req.GetOverrideReason(), Version: req.GetVersion()}, batch)
		if err != nil {
			return err
		}
		handed = h
		out.Exit, err = s.exitAnswer(ctx, tx, x)
		return err
	}, func(tx pgx.Tx) error {
		x, err := CurrentExit(ctx, tx, req.GetUserId())
		if err != nil {
			return err
		}
		out.Exit, err = s.exitAnswer(ctx, tx, x)
		return err
	}); errors.Is(err, errWarned) {
		// Nothing went over: the same command with a reason goes through.
		return &corev1.CompleteStaffHandoverResponse{Warnings: []string{WarningSuccessorNoTeacher}}, nil
	} else if err != nil {
		return nil, err
	}
	if len(handed.Facts) > 0 {
		s.people.Told(ctx, handed.Facts...)
	}
	return out, nil
}
