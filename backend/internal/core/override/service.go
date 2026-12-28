package override

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// DecidedDays is how long the decided requests stay in the list.
const DecidedDays = 30

// Service implements OverrideService.
type Service struct {
	corev1.UnimplementedOverrideServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	reg   *Registry
	// wake starts the job runner after a commit that queued the neutral emails of notices.
	wake func()
}

// NewService returns the service. wake is the job runner's Wake (nil for none).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, reg *Registry, wake func()) *Service {
	if reg != nil && reg.log == nil {
		reg.log = log
	}
	return &Service{pool: pool, clock: c, log: log, reg: reg, wake: wake}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "override", what, err)
}

const selectRequest = `
	SELECT r.request_id::text, r.kind, r.payload, r.warnings, r.status, coalesce(r.student_id::text, ''), coalesce(r.target_id::text, ''),
	       r.requested_by::text, r.also_requested_by::text[], r.requested_at, coalesce(r.request_reason, ''),
	       coalesce(s.first_name || ' ' || s.last_name, ''), coalesce(c.name, ''), ru.first_name || ' ' || ru.last_name,
	       coalesce(du.first_name || ' ' || du.last_name, ''), r.decided_at, coalesce(r.decision_reason, ''),
	       s.user_id IS NOT DISTINCT FROM r.requested_by,
	       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM unnest(r.also_requested_by) WITH ORDINALITY a(id, n) JOIN users u ON u.user_id = a.id ORDER BY a.n),
	       ARRAY(SELECT coalesce(r.also_reasons[a.n], '') FROM unnest(r.also_requested_by) WITH ORDINALITY a(id, n) JOIN users u ON u.user_id = a.id ORDER BY a.n)
	FROM override_requests r
	LEFT JOIN students s ON s.student_id = r.student_id
	JOIN users ru ON ru.user_id = r.requested_by
	LEFT JOIN users du ON du.user_id = r.decided_by
	LEFT JOIN student_enrollments e ON e.student_id = r.student_id AND e.active_period @> $1::date
	LEFT JOIN classes c ON c.class_id = e.class_id`

// row is a request with the names the list shows.
type row struct {
	Request
	student, class, requester, decider, decision string
	decidedAt                                    *time.Time
	self                                         bool
	alsoNames, alsoReasons                       []string
}

func scanRow(r pgx.CollectableRow) (x row, err error) {
	err = r.Scan(&x.ID, &x.Kind, &x.Payload, &x.Warnings, &x.Status, &x.StudentID, &x.TargetID, &x.RequestedBy, &x.Also, &x.RequestedAt, &x.Reason,
		&x.student, &x.class, &x.requester, &x.decider, &x.decidedAt, &x.decision, &x.self, &x.alsoNames, &x.alsoReasons)
	return x, err
}

// owners reads who owns the rule of a request now: nobody for a kind that is not registered (its feature is off).
func (r *Registry) owners(ctx context.Context, db Querier, now time.Time, x Request) (Kind, []string, bool, error) {
	k, ok := r.kind(x.Kind)
	if !ok {
		return Kind{}, nil, false, nil
	}
	ids, err := k.Owners(ctx, db, now, x)
	return k, ids, true, err
}

// ownerNames are the names of the accounts.
func ownerNames(ctx context.Context, db Querier, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY last_name, first_name, user_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func day(now time.Time) string { return now.In(clock.Zurich).Format(time.DateOnly) }

// ListOverrideRequests lists the open requests the caller owns, or all for the school admin; with decided the
// decided ones of the last DecidedDays.
func (s *Service) ListOverrideRequests(ctx context.Context, req *corev1.ListOverrideRequestsRequest) (*corev1.ListOverrideRequestsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetStudentId() != "" && !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	if req.GetTargetId() != "" && !isUUID(req.GetTargetId()) {
		return nil, status.Error(codes.InvalidArgument, "target_id")
	}
	now := s.clock.Now()
	out := &corev1.ListOverrideRequestsResponse{}
	where, order := `r.status = 'PENDING' AND $4::timestamptz IS NOT NULL`, `r.requested_at, r.request_id`
	if req.GetDecided() {
		where, order = `r.status <> 'PENDING' AND r.decided_at > $4::timestamptz - make_interval(days => `+strconv.Itoa(DecidedDays)+`)`, `r.decided_at DESC, r.request_id`
	}
	rows, err := s.pool.Query(ctx, selectRequest+` WHERE `+where+`
		  AND ($2 = '' OR r.student_id = NULLIF($2, '')::uuid) AND ($3 = '' OR r.target_id = NULLIF($3, '')::uuid)
		ORDER BY `+order, day(now), req.GetStudentId(), req.GetTargetId(), now)
	if err != nil {
		return nil, s.done("listing", err)
	}
	all, err := pgx.CollectRows(rows, scanRow)
	if err != nil {
		return nil, s.done("listing", err)
	}
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	for _, x := range all {
		k, ids, known, err := s.reg.owners(ctx, s.pool, now, x.Request)
		if err != nil {
			if unreadable(err) {
				s.skipped(x.ID, x.Kind, "reading the owners")
				continue
			}
			return nil, s.done("reading the owners", err)
		}
		mine := admin || containsID(ids, p.UserID)
		if !mine {
			continue
		}
		m, err := s.messageFor(ctx, s.pool, now, p.UserID, x, k, ids, known, nil)
		if err != nil {
			if unreadable(err) {
				s.skipped(x.ID, x.Kind, "describing")
				continue
			}
			return nil, s.done("describing", err)
		}
		m.Decidable = known && x.Status == Pending
		out.Requests = append(out.Requests, m)
	}
	return out, nil
}

// unreadable tells an error that is about the one request (its record is gone, a value is out of range or breaks a constraint:
// SQLSTATE classes 22 and 23) and not about the database (a deadlock, a timeout, a shutdown): the list leaves that request out
// instead of failing for everyone, and every other error fails as before.
func unreadable(err error) bool {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return strings.HasPrefix(pg.Code, "22") || strings.HasPrefix(pg.Code, "23")
	}
	return errors.Is(err, pgx.ErrNoRows)
}

// skipped logs a request the list left out; the log names the request and its kind, nothing of its content.
func (s *Service) skipped(id, kind, step string) {
	s.log.Warn("override: a request cannot be read and is left out", "request", id, "kind", kind, "step", step)
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// messageFor is a request as the list shows it to the reader. About her own child whoever works here reads only what she reads as a guardian (AGENTS
// §5): what somebody else asked for that child, but neither why nor what the family answered, unless she is one of those who asked.
func (s *Service) messageFor(ctx context.Context, db Querier, now time.Time, reader string, x row, k Kind, owners []string, known bool, detail *Detail) (*corev1.OverrideRequest, error) {
	m, err := s.message(ctx, db, now, x, k, owners, known, detail)
	if err != nil || x.StudentID == "" || x.RequestedBy == reader || slices.Contains(x.Also, reader) {
		return m, err
	}
	own, err := people.OwnChildren(ctx, db, now.In(clock.Zurich), reader)
	if err != nil || !own[x.StudentID] {
		return m, err
	}
	m.RequestReason, m.DecisionReason, m.Facts, m.Answers = "", "", nil, nil
	for _, a := range m.AlsoAsked {
		a.Reason = ""
	}
	return m, nil
}

// message is a request as the list shows it.
func (s *Service) message(ctx context.Context, db Querier, now time.Time, x row, k Kind, owners []string, known bool, detail *Detail) (*corev1.OverrideRequest, error) {
	m := &corev1.OverrideRequest{
		Id: x.ID, Kind: x.Kind, Status: statusOf(x.Status), RequesterName: x.requester, StudentId: x.StudentID, StudentName: x.student,
		ClassName: x.class, TargetId: x.TargetID, Warnings: x.Warnings, RequestedAt: timestamppb.New(x.RequestedAt), RequestReason: x.Reason,
		DeciderName: x.decider, DecisionReason: x.decision, Self: x.self,
	}
	for i, name := range x.alsoNames {
		m.AlsoAsked = append(m.AlsoAsked, &corev1.AlsoAsked{Name: name, Reason: x.alsoReasons[i]})
	}
	if x.decidedAt != nil {
		m.DecidedAt = timestamppb.New(*x.decidedAt)
	}
	if !known {
		return m, nil
	}
	m.OwnerRole = k.Owner
	var err error
	if m.OwnerNames, err = ownerNames(ctx, db, owners); err != nil {
		return nil, err
	}
	d := detail
	if d == nil {
		got, err := k.Describe(ctx, db, now, x.Request)
		if err != nil {
			return nil, err
		}
		d = &got
	}
	m.Subject, m.Facts = d.Subject, d.Facts
	// What a request changes is read while it is open; a decided one has changed it already.
	if x.Status == Pending {
		m.CountBefore, m.CountAfter = d.Before, d.After
		m.Warnings = slices.DeleteFunc(slices.Clone(m.Warnings), func(w string) bool { return slices.Contains(d.Lapsed, w) })
		for _, a := range d.Answers {
			m.Answers = append(m.Answers, &corev1.AnswerChange{Question: a.Question, Before: answerOf(a.Before), After: answerOf(a.After)})
		}
	}
	return m, nil
}

func answerOf(yes *bool) corev1.AnswerValue {
	switch {
	case yes == nil:
		return corev1.AnswerValue_ANSWER_VALUE_UNSPECIFIED
	case *yes:
		return corev1.AnswerValue_ANSWER_VALUE_YES
	}
	return corev1.AnswerValue_ANSWER_VALUE_NO
}

func statusOf(s string) corev1.OverrideStatus {
	switch s {
	case Approved:
		return corev1.OverrideStatus_OVERRIDE_STATUS_APPROVED
	case Declined:
		return corev1.OverrideStatus_OVERRIDE_STATUS_DECLINED
	}
	return corev1.OverrideStatus_OVERRIDE_STATUS_PENDING
}

// DecideOverrideRequest approves or declines a request.
func (s *Service) DecideOverrideRequest(ctx context.Context, req *corev1.DecideOverrideRequestRequest) (*corev1.DecideOverrideRequestResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if !isUUID(req.GetRequestId()) {
		return nil, status.Error(codes.InvalidArgument, "request_id")
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &corev1.DecideOverrideRequestResponse{}
	now := s.clock.Now()
	err = retried(func() error {
		proto.Reset(out)
		return s.once(ctx, p, req, reason, out, now)
	})
	if err != nil {
		return nil, s.done("deciding", err)
	}
	if s.wake != nil {
		s.wake()
	}
	return out, nil
}

func (s *Service) once(ctx context.Context, p session.Principal, req *corev1.DecideOverrideRequestRequest, reason string,
	out *corev1.DecideOverrideRequestResponse, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		key := req.GetIdempotencyKey()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "DecideOverrideRequest" {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			if err := proto.Unmarshal(stored, out); err != nil {
				return err
			}
			return s.again(ctx, tx, p.UserID, out, now)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := s.decide(ctx, tx, p, req, reason, out, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		// Only the ID is stored: the request holds what its owner has to know to decide, and that stands in no other table.
		response, err := proto.Marshal(&corev1.DecideOverrideRequestResponse{Request: &corev1.OverrideRequest{Id: out.GetRequest().GetId()}})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'DecideOverrideRequest', $3, $4)`, key, p.UserID, response, now)
		return err
	})
}

// again is the answer to a repeated decision: the request as it is now. One that is gone meanwhile is its ID alone.
func (s *Service) again(ctx context.Context, tx pgx.Tx, reader string, out *corev1.DecideOverrideRequestResponse, now time.Time) error {
	x, err := s.read(ctx, tx, now, out.GetRequest().GetId())
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	k, ids, known, err := s.reg.owners(ctx, tx, now, x.Request)
	if err != nil {
		return err
	}
	m, err := s.messageFor(ctx, tx, now, reader, x, k, ids, known, nil)
	var pg *pgconn.PgError
	if err != nil && (errors.As(err, &pg) && !unreadable(err) || ctx.Err() != nil) {
		return err
	}
	if err != nil {
		// What it changes cannot be read any more; that it was decided is true all the same.
		s.skipped(x.ID, x.Kind, "again")
		return nil
	}
	out.Request = m
	return nil
}

// decide locks the request, checks that the caller owns the rule, replays the command when approved and settles
// the request, in one transaction.
func (s *Service) decide(ctx context.Context, tx pgx.Tx, p session.Principal, req *corev1.DecideOverrideRequestRequest, reason string,
	out *corev1.DecideOverrideRequestResponse, now time.Time) error {
	var state string
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	// Read without a lock first: who owns the rule is settled before anything is locked, and a request the caller does not
	// own answers like one that does not exist, so no ID can be probed.
	x, err := s.read(ctx, tx, now, req.GetRequestId())
	if errors.Is(err, pgx.ErrNoRows) {
		if !admin {
			return status.Error(codes.PermissionDenied, "owner")
		}
		return status.Error(codes.NotFound, "request")
	}
	if err != nil {
		return err
	}
	k, ids, known, err := s.reg.owners(ctx, tx, now, x.Request)
	if err != nil {
		return err
	}
	if !admin && !containsID(ids, p.UserID) {
		return status.Error(codes.PermissionDenied, "owner")
	}
	// The locks of the command come first (the plan), then the request: the order of a command that asks again.
	if known && k.Lock != nil {
		if err := k.Lock(ctx, tx, now, x.Request); err != nil {
			return err
		}
	}
	err = tx.QueryRow(ctx, `SELECT status FROM override_requests WHERE request_id = $1::uuid FOR UPDATE`, req.GetRequestId()).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.NotFound, "request")
	}
	if err != nil {
		return err
	}
	// Read again under the lock: another person may have asked for the same meanwhile.
	if x, err = s.read(ctx, tx, now, req.GetRequestId()); err != nil {
		return err
	}
	if state != Pending {
		return status.Error(codes.FailedPrecondition, "decided")
	}
	if !known {
		return status.Error(codes.FailedPrecondition, "unavailable")
	}
	d, err := k.Describe(ctx, tx, now, x.Request)
	if err != nil {
		return err
	}
	next := Declined
	if req.GetApprove() {
		next = Approved
		if err := k.Replay(ctx, tx, now, p, x.Request, reason, append([]string{x.RequestedBy}, x.Also...)); err != nil {
			return s.replayFailed(x, err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE override_requests SET status = $2, decided_by = $3::uuid, decided_at = $4, decision_reason = $5, row_version = row_version + 1
		WHERE request_id = $1::uuid`, x.ID, next, p.UserID, now, reason); err != nil {
		return err
	}
	var who string
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&who); err != nil {
		return err
	}
	if k.Settled != nil {
		if err := k.Settled(ctx, tx, now, x.Request); err != nil {
			return err
		}
	}
	outcome := "declined"
	if req.GetApprove() {
		outcome = "approved"
	}
	told, err := k.listeners(ctx, tx, now, x.Request)
	if err != nil {
		return err
	}
	if k.Decided != "" && len(told) > 0 {
		if err := tell(ctx, tx, now, p.UserID, k.Decided, x.StudentID, x.TargetID,
			notify.Params{Before: outcome, After: d.Subject, Message: who, Subject: reason}, told); err != nil {
			return err
		}
	}
	if req.GetApprove() && !k.Apart {
		if err := s.answerOthers(ctx, tx, now, k, x, p.UserID, who, reason, d); err != nil {
			return err
		}
	}
	if !req.GetApprove() {
		subject, subjectID := audit.KindStudent, x.StudentID
		if subjectID == "" {
			subject, subjectID = audit.KindSchool, audit.SchoolID
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.OverrideDeclined,
			SubjectKind: subject, SubjectID: subjectID, RelatedID: x.TargetID, Field: "request", Before: x.Kind, After: d.Subject, Reason: reason}); err != nil {
			return err
		}
	}
	if err := changed(ctx, tx, now, x.ID, append(append(ids, p.UserID), told...)...); err != nil {
		return err
	}
	x.Status, x.decider, x.decision = next, who, reason
	x.decidedAt = &now
	m, err := s.messageFor(ctx, tx, now, p.UserID, x, k, ids, true, &d)
	if err != nil {
		return err
	}
	out.Request = m
	return nil
}

// answerOthers settles the other open requests about the same student and record with an approval: what they ask for has happened. Whoever
// asked is told the decision as the first one is.
func (s *Service) answerOthers(ctx context.Context, tx pgx.Tx, now time.Time, k Kind, x row, decider, who, reason string, d Detail) error {
	others, err := s.reg.open(ctx, tx, x.Kind, x.StudentID, x.TargetID)
	if err != nil {
		return err
	}
	for _, o := range others {
		if _, err := tx.Exec(ctx, `
			UPDATE override_requests SET status = $2, decided_by = $3::uuid, decided_at = $4, decision_reason = $5, row_version = row_version + 1
			WHERE request_id = $1::uuid`, o.ID, Approved, decider, now, reason); err != nil {
			return err
		}
		if k.Decided != "" {
			if err := tell(ctx, tx, now, decider, k.Decided, x.StudentID, x.TargetID,
				notify.Params{Before: "approved", After: d.Subject, Message: who, Subject: reason}, o.people()); err != nil {
				return err
			}
		}
		if err := s.reg.moved(ctx, tx, now, k, o, []string{decider}); err != nil {
			return err
		}
	}
	return nil
}

// read reads one request with its names.
func (s *Service) read(ctx context.Context, tx pgx.Tx, now time.Time, id string) (row, error) {
	rows, err := tx.Query(ctx, selectRequest+` WHERE r.request_id = $2::uuid`, day(now), id)
	if err != nil {
		return row{}, err
	}
	return pgx.CollectOneRow(rows, scanRow)
}

// replayFailed keeps what the decider is told when the stored command fails: a status of the command as it is, a deadlock or
// a cancelled call for the retry, and for any other error the reason `replay_failed` (logged) instead of an `internal` without one.
func (s *Service) replayFailed(x row, err error) error {
	if _, ok := status.FromError(err); ok || retryable(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	s.log.Error("override: the stored command failed", "class", "replay", "request", x.ID, "kind", x.Kind)
	return status.Error(codes.Internal, "replay_failed")
}

// Summary is the dashboard's line (slice 2D.4; UJ-17.S45): how many requests are open and who holds the oldest; only those that the account
// `owner` decides, or every one for the school admin ("").
func (r *Registry) Summary(ctx context.Context, db Querier, now time.Time, owner string) (int, *corev1.OldestRequest, error) {
	rows, err := db.Query(ctx, `
		SELECT request_id::text, kind, payload, warnings, status, coalesce(student_id::text, ''), coalesce(target_id::text, ''), requested_by::text, requested_at,
		       coalesce(request_reason, '')
		FROM override_requests WHERE status = 'PENDING' ORDER BY requested_at, request_id`)
	if err != nil {
		return 0, nil, err
	}
	open, err := pgx.CollectRows(rows, func(x pgx.CollectableRow) (q Request, err error) {
		err = x.Scan(&q.ID, &q.Kind, &q.Payload, &q.Warnings, &q.Status, &q.StudentID, &q.TargetID, &q.RequestedBy, &q.RequestedAt, &q.Reason)
		return q, err
	})
	if err != nil || len(open) == 0 {
		return 0, nil, err
	}
	// The same rule as the list: a request whose owners or record cannot be read is left out of the count and of the oldest line.
	var oldest *corev1.OldestRequest
	count := 0
	for _, x := range open {
		k, ids, known, err := r.owners(ctx, db, now, x)
		if err == nil && known {
			_, err = k.Describe(ctx, db, now, x)
		}
		if err != nil {
			if !unreadable(err) {
				return 0, nil, err
			}
			if r != nil && r.log != nil {
				r.log.Warn("override: a request cannot be read and is left out of the count", "request", x.ID, "kind", x.Kind)
			}
			continue
		}
		if owner != "" && !containsID(ids, owner) {
			continue
		}
		count++
		if oldest != nil {
			continue
		}
		oldest = &corev1.OldestRequest{RequestedAt: timestamppb.New(x.RequestedAt), OwnerRole: corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN}
		if known {
			oldest.OwnerRole = k.Owner
			names, err := ownerNames(ctx, db, ids)
			if err != nil {
				return 0, nil, err
			}
			if len(names) > 0 {
				oldest.OwnerName = strings.Join(names, ", ")
			}
		}
	}
	return count, oldest, nil
}
