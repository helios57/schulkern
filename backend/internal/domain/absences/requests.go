package absences

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
)

// The requests of the feature (ADR-23; PROFILES §3, *Soft Rules and Their Owners*).
const (
	// KindPast is a report about days that are over: the secretary confirms or declines it, and the family reads the decision.
	KindPast = "absences.past"
	// KindRestricted is a report of a guardian whom a pickup restriction names on one of its days (REQ-CUST-SAFE-012): nothing cascades until
	// the office has called the other guardian and confirms it. Nobody tells her of the decision; her page shows it only when no restriction
	// covers these days any more.
	KindRestricted = "absences.restricted"
	// WarnRestricted is the warning of such a request: call the other guardian first.
	WarnRestricted = "PICKUP_RESTRICTION"
)

func parseStored(payload []byte) (report, error) {
	w := &absencesv1.StoredReport{}
	if err := proto.Unmarshal(payload, w); err != nil {
		return report{}, fmt.Errorf("absences: reading a stored report: %w", err)
	}
	s, err := cleanSpan(w.GetDays())
	return report{span: s, category: w.GetCategoryId(), note: w.GetNote(), was: w.GetWasAbsenceId()}, err
}

func (r report) stored() ([]byte, error) {
	return proto.MarshalOptions{Deterministic: true}.Marshal(&absencesv1.StoredReport{Days: r.wire(), CategoryId: r.category, Note: r.note, WasAbsenceId: r.was})
}

// ask stores a report as a request of its own: with its own days, category and note, its own decision and its own notice, also when somebody
// else has asked about the same days. Only the very same report of the same person is the request that waits already.
func (s *Service) ask(ctx context.Context, tx pgx.Tx, now time.Time, kind string, p session.Principal, r report) (*absencesv1.Absence, error) {
	payload, err := r.stored()
	if err != nil {
		return nil, err
	}
	var id string
	if err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT request_id::text FROM override_requests WHERE status = 'PENDING' AND kind = $1 AND student_id = $2::uuid AND requested_by = $3::uuid AND payload = $4 LIMIT 1), '')`,
		kind, r.student, p.UserID, payload).Scan(&id); err != nil {
		return nil, err
	}
	if id == "" {
		warning := WarnPastDate
		if kind == KindRestricted {
			warning = WarnRestricted
		}
		if id, err = s.Requests.Create(ctx, tx, now, override.New{Kind: kind, Payload: payload, Warnings: []string{warning}, StudentID: r.student, Requester: p.UserID}); err != nil {
			return nil, err
		}
	}
	return s.recalled(ctx, tx, now, p, &absencesv1.Absence{RequestId: id})
}

// waiting is a report that is a request, for the page of whoever made it.
type waiting struct {
	report
	id, kind, name, status, reporterID, reporter string
	decider, reason                              string
	at                                           time.Time
	category                                     *absencesv1.AbsenceCategory
}

// readReports reads the stored reports of a person, newest first.
func readReports(ctx context.Context, db command.Querier, reporter, where string, args ...any) ([]waiting, error) {
	rows, err := db.Query(ctx, `
		SELECT r.request_id::text, r.kind, r.payload, r.status, r.student_id::text, s.first_name || ' ' || s.last_name, r.requested_by::text, u.first_name || ' ' || u.last_name, r.requested_at,
		       coalesce(d.first_name || ' ' || d.last_name, ''), coalesce(r.decision_reason, '')
		FROM override_requests r JOIN students s USING (student_id) JOIN users u ON u.user_id = r.requested_by LEFT JOIN users d ON d.user_id = r.decided_by
		WHERE r.kind LIKE 'absences.%' AND r.requested_by = $1::uuid AND `+where+` ORDER BY r.requested_at DESC, r.request_id DESC`, append([]any{reporter}, args...)...)
	if err != nil {
		return nil, err
	}
	type stored struct {
		waiting
		payload []byte
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (x stored, err error) {
		err = row.Scan(&x.id, &x.kind, &x.payload, &x.status, &x.student, &x.name, &x.reporterID, &x.reporter, &x.at, &x.decider, &x.reason)
		return
	})
	if err != nil {
		return nil, err
	}
	out := make([]waiting, 0, len(all))
	for _, x := range all {
		r, err := parseStored(x.payload)
		if err != nil {
			return nil, err
		}
		x.span, x.note, x.was = r.span, r.note, r.was
		x.category = &absencesv1.AbsenceCategory{Id: r.category}
		if err := db.QueryRow(ctx, `SELECT coalesce(builtin, ''), coalesce(label, '') FROM absence_categories WHERE category_id = $1::uuid`, r.category).Scan(&x.category.Builtin, &x.category.Label); err != nil {
			return nil, err
		}
		out = append(out, x.waiting)
	}
	return out, nil
}

// wire is the report for whoever made it. held: a pickup restriction names her on one of the days; then she reads what she sent and that the
// school has it, whatever became of it.
func (w waiting) wire(held bool) *absencesv1.Absence {
	out := &absencesv1.Absence{RequestId: w.id, StudentId: w.student, StudentName: w.name, FirstDay: command.WireDay(w.First), LastDay: command.WireDay(w.Last), Half: wireHalf(w.Part),
		Category: w.category, Note: w.note, ReportedBy: w.reporter, ReportedAt: timestamppb.New(w.at), State: absencesv1.AbsenceState_ABSENCE_STATE_REQUESTED}
	switch {
	case held && w.kind == KindPast:
		out.State = absencesv1.AbsenceState_ABSENCE_STATE_SENT
	case held || (w.kind == KindRestricted && w.status == override.Pending):
		out.State = absencesv1.AbsenceState_ABSENCE_STATE_WITH_SCHOOL
	case w.status == override.Declined:
		out.State, out.DecidedBy, out.DecisionReason = absencesv1.AbsenceState_ABSENCE_STATE_DECLINED, w.decider, w.reason
	case w.status == override.Approved:
		out.State, out.DecidedBy = absencesv1.AbsenceState_ABSENCE_STATE_CONFIRMED, w.decider
	}
	return out
}

// always: a guardian whom the restriction named when she reported never gets a notice of what became of it.
func always(context.Context, override.Querier, time.Time, override.Request, string) (bool, error) {
	return true, nil
}

// held: nobody tells a guardian whom a restriction names on the days by now.
func held(ctx context.Context, db override.Querier, now time.Time, r override.Request, account string) (bool, error) {
	rep, err := parseStored(r.Payload)
	if err != nil {
		return true, err
	}
	return restricted(ctx, db, command.Today(now), rep.span, r.StudentID, account)
}

// settled tells the family's page of a decision (a declined one changes no absence), but no guardian whom a restriction names.
func settled(ctx context.Context, tx pgx.Tx, now time.Time, r override.Request) error {
	rep, err := parseStored(r.Payload)
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, r.StudentID, rep.span, "")
}

// officeOf reads who has one of the roles today; the school admins when nobody has.
func officeOf(roles authz.Role) func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
	return func(ctx context.Context, db override.Querier, now time.Time, _ override.Request) ([]string, error) {
		rows, err := db.Query(ctx, `
			SELECT user_id::text FROM users WHERE status <> 'LOCKED' AND roles & ($1::integer | $2::integer) <> 0 AND roles_at(user_id, roles, $3) & CASE
			    WHEN EXISTS (SELECT 1 FROM users WHERE status <> 'LOCKED' AND roles & $1 <> 0 AND roles_at(user_id, roles, $3) & $1 <> 0) THEN $1 ELSE $2 END <> 0
			ORDER BY user_id`, int32(roles), int32(authz.RoleSchoolAdmin), now)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	}
}

// callers reads who clears the report of a guardian whom a pickup restriction names: the office, which calls the other guardian; without
// another guardian with custody only the school admin decides (REQ-CUST-SAFE-012).
func callers(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
	rep, err := parseStored(r.Payload)
	if err != nil {
		return nil, err
	}
	reachable, err := others(ctx, db, command.Today(now), rep.span, r.StudentID, "")
	if err != nil {
		return nil, err
	}
	roles := authz.Office
	if len(reachable) == 0 {
		roles = authz.RoleSchoolAdmin
	}
	return officeOf(roles)(ctx, db, now, r)
}
