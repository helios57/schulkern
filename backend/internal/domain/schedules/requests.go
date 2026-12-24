package schedules

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// The stored states of a request (schedule_change_requests.state).
const (
	submitted = "SUBMITTED"
	approved  = "APPROVED"
	rejected  = "REJECTED"
	withdrawn = "WITHDRAWN"
)

// maxReason is the longest reason of a request or a decision.
const maxReason = 500

var states = map[string]schedulesv1.ScheduleRequestState{
	submitted: schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_SUBMITTED,
	approved:  schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_APPROVED,
	rejected:  schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_REJECTED,
	withdrawn: schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_WITHDRAWN,
}

// request is a stored request with the names its readers see.
type request struct {
	id, student, first, name, class string
	requester, requesterName        string
	requestedAt                     time.Time
	base, wished                    halfdays.Mask
	from                            time.Time
	reason, state                   string
	deciderName                     string
	decidedAt                       *time.Time
	decidedFrom, decidedTo          halfdays.Mask
	rejectReason, overrideReason    string
	version                         int64
	own                             bool
}

// proto is the request as a reader gets it; the reason of an exception is for the school admin alone.
func (r request) proto(admin bool) *schedulesv1.ScheduleRequest {
	out := &schedulesv1.ScheduleRequest{Id: r.id, StudentId: r.student, StudentName: r.name, StudentFirstName: r.first, ClassName: r.class,
		State: states[r.state], Before: r.base.String(), After: r.wished.String(), EffectiveFrom: dateProto(r.from), Reason: r.reason,
		RequestedByName: r.requesterName, Own: r.own, RequestedAt: timestamppb.New(r.requestedAt), DecidedByName: r.deciderName, RejectReason: r.rejectReason}
	if r.state == approved {
		out.Before, out.After = r.decidedFrom.String(), r.decidedTo.String()
	}
	if r.decidedAt != nil {
		out.DecidedAt = timestamppb.New(*r.decidedAt)
	}
	if admin {
		out.OverrideReason = r.overrideReason
	}
	return out
}

// loadRequests reads the requests a condition selects ($1… its arguments).
func loadRequests(ctx context.Context, db Querier, p session.Principal, cond string, args ...any) ([]request, error) {
	rows, err := db.Query(ctx, `
		SELECT r.request_id::text, r.student_id::text, s.first_name, s.first_name || ' ' || s.last_name,
		       coalesce((SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = r.student_id
		                 ORDER BY e.active_period @> r.effective_from DESC, lower(e.active_period) DESC LIMIT 1), ''),
		       r.requested_by::text, u.first_name || ' ' || u.last_name, r.requested_at, r.base_mask::text, r.wished_mask::text, r.effective_from,
		       r.reason, r.state, coalesce(d.first_name || ' ' || d.last_name, ''), r.decided_at, coalesce(r.decided_from, r.base_mask)::text,
		       coalesce(r.decided_to, r.wished_mask)::text, coalesce(r.reject_reason, ''), coalesce(r.override_reason, ''), r.row_version
		FROM schedule_change_requests r JOIN students s USING (student_id) JOIN users u ON u.user_id = r.requested_by
		LEFT JOIN users d ON d.user_id = r.decided_by
		WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (request, error) {
		var r request
		var masks [4]string
		if err := row.Scan(&r.id, &r.student, &r.first, &r.name, &r.class, &r.requester, &r.requesterName, &r.requestedAt, &masks[0], &masks[1],
			&r.from, &r.reason, &r.state, &r.deciderName, &r.decidedAt, &masks[2], &masks[3], &r.rejectReason, &r.overrideReason, &r.version); err != nil {
			return r, err
		}
		for i, to := range []*halfdays.Mask{&r.base, &r.wished, &r.decidedFrom, &r.decidedTo} {
			m, err := halfdays.Parse(masks[i])
			if err != nil {
				return r, err
			}
			*to = m
		}
		r.own = r.requester == p.UserID
		return r, nil
	})
}

// loadRequest reads one request; NOT_FOUND "request" for none.
func loadRequest(ctx context.Context, db Querier, p session.Principal, id string) (request, error) {
	list, err := loadRequests(ctx, db, p, `r.request_id = $1::uuid`, id)
	if err != nil {
		return request{}, err
	}
	if len(list) == 0 {
		return request{}, status.Error(codes.NotFound, "request")
	}
	return list[0], nil
}

// lockStudent serializes everything that changes a student's timetable or its requests: the student's row first, as every
// change of a person does.
func lockStudent(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id)
	return err
}

// wish reads the wished week and the first day of a change.
func wish(halfDays string, from *commonv1.LocalDate) (halfdays.Mask, time.Time, error) {
	m, err := halfdays.Parse(halfDays)
	if err != nil || m == 0 {
		return 0, time.Time{}, status.Error(codes.InvalidArgument, "half_days")
	}
	d, ok := day(from)
	if !ok {
		return 0, time.Time{}, status.Error(codes.InvalidArgument, "effective_from")
	}
	return m, d, nil
}

// PreviewScheduleChange says what a wished week would change; nothing is stored.
func (s *Service) PreviewScheduleChange(ctx context.Context, req *schedulesv1.PreviewScheduleChangeRequest) (*schedulesv1.PreviewScheduleChangeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	wished, from, err := wish(req.GetHalfDays(), req.GetEffectiveFrom())
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	today := dayOf(now)
	out := &schedulesv1.PreviewScheduleChangeResponse{}
	err = s.read(ctx, func(tx pgx.Tx) error {
		st, err := studentFor(ctx, tx, today, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !st.guardian {
			return status.Error(codes.PermissionDenied, "custody")
		}
		set, err := loadRules(ctx, tx, false)
		if err != nil {
			return err
		}
		t, _, err := timetableFor(ctx, tx, today, p, st.id)
		if err != nil {
			return err
		}
		var base halfdays.Mask
		if list := t.from(from); len(list) > 0 {
			base = list[0].mask
		}
		pieces, preview, err := s.judge(ctx, tx, set, t, proposal{student: st.id, base: base, wished: wished, from: from, asked: today})
		if err != nil {
			return err
		}
		if preview.Problem == 0 && from.Before(today) {
			preview.Problem = schedulesv1.ScheduleProblem_SCHEDULE_PROBLEM_PAST
		}
		out.Preview = preview
		return s.effects(ctx, tx, now, p.UserID, st.id, pieces, preview)
	})
	if err != nil {
		return nil, s.done("the preview", err)
	}
	return out, nil
}

// RequestScheduleChange stores a guardian's request and tells the school admins.
func (s *Service) RequestScheduleChange(ctx context.Context, req *schedulesv1.RequestScheduleChangeRequest) (*schedulesv1.RequestScheduleChangeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	wished, from, err := wish(req.GetHalfDays(), req.GetEffectiveFrom())
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &schedulesv1.RequestScheduleChangeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RequestScheduleChange", out, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		st, err := studentFor(ctx, tx, today, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !st.guardian {
			return status.Error(codes.PermissionDenied, "custody")
		}
		if err := lockStudent(ctx, tx, st.id); err != nil {
			return err
		}
		t, hidden, err := timetableFor(ctx, tx, today, p, st.id)
		if err != nil {
			return err
		}
		weeks := t.from(from)
		if len(weeks) == 0 || from.Before(today) {
			return status.Error(codes.InvalidArgument, "effective_from")
		}
		if weeks[0].mask == wished {
			return status.Error(codes.InvalidArgument, "half_days")
		}
		if hidden {
			// On her page the approved request is still open.
			var waits bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schedule_change_requests WHERE student_id = $1::uuid AND requested_by = $2::uuid AND state = 'APPROVED' AND effective_from > $3::date)`,
				st.id, p.UserID, iso(today)).Scan(&waits); err != nil {
				return err
			}
			if waits {
				return status.Error(codes.FailedPrecondition, "open_request")
			}
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO schedule_change_requests (student_id, requested_by, requested_at, base_mask, wished_mask, effective_from, reason)
			VALUES ($1::uuid, $2::uuid, $3, $4::text::bit(10), $5::text::bit(10), $6::date, $7) RETURNING request_id::text`,
			st.id, p.UserID, now, weeks[0].mask.String(), wished.String(), iso(from), reason).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return status.Error(codes.FailedPrecondition, "open_request")
		}
		if err != nil {
			return err
		}
		r, err := loadRequest(ctx, tx, p, id)
		if err != nil {
			return err
		}
		out.Request = r.proto(false)
		if err := tellRequested(ctx, tx, now, p, r); err != nil {
			return err
		}
		return changed(ctx, tx, now, r, false)
	})
	if err != nil {
		return nil, s.done("requesting a change", err)
	}
	return out, nil
}

// ListScheduleRequests lists the open requests with their preview on the timetable of now, and the ones decided last.
func (s *Service) ListScheduleRequests(ctx context.Context, _ *schedulesv1.ListScheduleRequestsRequest) (*schedulesv1.ListScheduleRequestsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &schedulesv1.ListScheduleRequestsResponse{}
	err = s.read(ctx, func(tx pgx.Tx) error {
		set, err := loadRules(ctx, tx, false)
		if err != nil {
			return err
		}
		open, err := loadRequests(ctx, tx, p, `r.state = 'SUBMITTED' ORDER BY r.requested_at, r.request_id`)
		if err != nil {
			return err
		}
		for _, r := range open {
			x := r.proto(true)
			t, err := loadTimetable(ctx, tx, r.student)
			if err != nil {
				return err
			}
			var pieces []piece
			if pieces, x.Preview, err = s.judge(ctx, tx, set, t, r.proposal()); err != nil {
				return err
			}
			x.Preview.InPast = x.Preview.Problem == 0 && r.from.Before(dayOf(now))
			if err := s.effects(ctx, tx, now, p.UserID, r.student, pieces, x.Preview); err != nil {
				return err
			}
			told, err := concerned(ctx, tx, dayOf(now), r, false)
			if err != nil {
				return err
			}
			declined, err := concerned(ctx, tx, dayOf(now), r, true)
			if err != nil {
				return err
			}
			x.FamilyNames, x.StaffNames, x.DeclinedFamilyNames = told.names(true, p.UserID), told.names(false, p.UserID), declined.names(true, p.UserID)
			out.Open = append(out.Open, x)
		}
		done, err := loadRequests(ctx, tx, p, `r.state <> 'SUBMITTED' ORDER BY r.decided_at DESC, r.request_id DESC LIMIT 50`)
		if err != nil {
			return err
		}
		for _, r := range done {
			out.Decided = append(out.Decided, r.proto(true))
		}
		return nil
	})
	if err != nil {
		return nil, s.done("listing the requests", err)
	}
	return out, nil
}

func (r request) proposal() proposal {
	return proposal{student: r.student, base: r.base, wished: r.wished, from: r.from, asked: dayOf(r.requestedAt)}
}

// lockOpen locks the student and then the request of a decision, and refuses one that is decided already: two decisions, or a
// decision and a withdrawal, of one student run one after the other.
func lockOpen(ctx context.Context, tx pgx.Tx, p session.Principal, id string) (request, error) {
	if !isUUID(id) {
		return request{}, status.Error(codes.InvalidArgument, "request_id")
	}
	r, err := loadRequest(ctx, tx, p, id)
	if err != nil {
		return request{}, err
	}
	if err := lockStudent(ctx, tx, r.student); err != nil {
		return request{}, err
	}
	// Read again under the lock: what the first read saw may be decided by now.
	return loadRequest(ctx, tx, p, id)
}

var errDecided = status.Error(codes.FailedPrecondition, "decided")

// ApproveScheduleChange approves a request on the timetable its preview showed.
func (s *Service) ApproveScheduleChange(ctx context.Context, req *schedulesv1.ApproveScheduleChangeRequest) (*schedulesv1.ApproveScheduleChangeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > maxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &schedulesv1.ApproveScheduleChangeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ApproveScheduleChange", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockOpen(ctx, tx, p, req.GetRequestId())
		if err != nil {
			return err
		}
		if r.state != submitted {
			return errDecided
		}
		set, err := loadRules(ctx, tx, true)
		if err != nil {
			return err
		}
		t, err := loadTimetable(ctx, tx, r.student)
		if err != nil {
			return err
		}
		if t.version != req.GetScheduleVersion() {
			return status.Error(codes.Aborted, "schedule_changed")
		}
		pieces, preview, err := s.judge(ctx, tx, set, t, r.proposal())
		if err != nil {
			return err
		}
		if preview.Problem != 0 {
			return status.Error(codes.FailedPrecondition, "not_enrolled")
		}
		if len(preview.Warnings) == 0 {
			reason = ""
		} else if reason == "" {
			return status.Error(codes.FailedPrecondition, "reason_required")
		}
		if err := apply(ctx, tx, r.student, pieces, ruling{minimum: set.minimum, reason: reason, requestID: r.id, by: p.UserID, at: now, version: t.version + 1}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE schedule_change_requests SET state = 'APPROVED', decided_by = $2::uuid, decided_at = $3, decided_from = $4::text::bit(10),
			       decided_to = $5::text::bit(10), override_reason = NULLIF($6, ''), row_version = row_version + 1
			WHERE request_id = $1::uuid`, r.id, p.UserID, now, preview.Before, preview.After, reason); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ScheduleChanged, SubjectKind: audit.KindStudent,
			SubjectID: r.student, Field: "half_days", Before: preview.Before, After: preview.After + " " + iso(r.from), Reason: reason, Override: reason != ""}); err != nil {
			return err
		}
		if r, err = loadRequest(ctx, tx, p, r.id); err != nil {
			return err
		}
		out.Request = r.proto(true)
		if err := tellDecided(ctx, tx, now, p, r); err != nil {
			return err
		}
		if err := s.hooks.HalfDaysChanged(ctx, tx, now, p.UserID, changeOf(r.student, pieces)); err != nil {
			return err
		}
		return changed(ctx, tx, now, r, true)
	})
	if err != nil {
		return nil, s.done("approving a request", err)
	}
	return out, nil
}

// people of a student who are told of a decision (PROFILES §3, *Changes and who is informed*).
type person struct {
	id, name string
	family   bool
}

type circle []person

// concerned are the guardians with custody today, in every household, and the class teacher and the coach of today. The half-days say where the child
// is planned to be, so whom a pickup restriction names from the first day on is not told (REQ-CUST-SAFE-012), except that her own request was declined.
func concerned(ctx context.Context, db Querier, today time.Time, r request, decline bool) (circle, error) {
	asked := ""
	if decline {
		asked = r.requester
	}
	rows, err := db.Query(ctx, `
		WITH who AS (
			SELECT g.user_id, true AS family FROM student_guardians sg JOIN guardians g USING (guardian_id)
			WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only
			  AND (NOT pickup_restricted(sg.student_id, g.user_id, daterange($3::date, NULL)) OR g.user_id = NULLIF($4, '')::uuid)
			UNION ALL
			SELECT x.user_id, false FROM student_enrollments e JOIN classes c USING (class_id)
			CROSS JOIN LATERAL (VALUES (c.class_teacher_user_id), (e.coach_user_id)) x (user_id)
			WHERE e.student_id = $1::uuid AND e.active_period @> $2::date AND x.user_id IS NOT NULL)
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, bool_or(who.family) FROM who JOIN users u USING (user_id)
		GROUP BY u.user_id, u.first_name, u.last_name ORDER BY 3 DESC, 2, 1`, r.student, iso(today), iso(r.from), asked)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x person, err error) {
		err = r.Scan(&x.id, &x.name, &x.family)
		return x, err
	})
}

func (c circle) ids(family bool) []string {
	var out []string
	for _, x := range c {
		if x.family == family {
			out = append(out, x.id)
		}
	}
	return out
}

// names are the people told, without the one who decides.
func (c circle) names(family bool, actor string) []string {
	var out []string
	for _, x := range c {
		if x.family == family && x.id != actor && !slices.Contains(out, x.name) {
			out = append(out, x.name)
		}
	}
	return out
}
