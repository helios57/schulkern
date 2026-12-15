package override_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The requests to the owners of soft rules of slice 2D.4 against a clone of the fixtures (ADR-23; UJ-15.E2,
// UJ-16.S24, UJ-17.S45, S46, E21). Core knows no command: the test registers a kind of its own, which stands for
// what a feature registers.

const kindName = "test.command"

type site struct {
	t       *testing.T
	pool    *pgxpool.Pool
	clock   *clocktest.FakeClock
	reg     *override.Registry
	svc     *override.Service
	replays int
	settled int
	// settledErr is what the registered kind's Settled hook fails with while it is set.
	settledErr error
	// replayErr is what the registered kind's replay fails with while it is set.
	replayErr error
	owners    []string
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &site{t: t, pool: pool, clock: clocktest.NewFakeClock(time.Date(2026, 10, 12, 10, 0, 0, 0, clock.Zurich)), reg: override.NewRegistry()}
	s.reg.Register(override.Kind{
		Name: kindName, Owner: corev1.OwnerRole_OWNER_ROLE_COACH, Requested: "test.requested", Decided: "test.decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return s.owners, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			return override.Detail{Subject: "Chor", Before: 9, After: 8}, nil
		},
		Settled: func(context.Context, pgx.Tx, time.Time, override.Request) error {
			if s.settledErr != nil {
				return s.settledErr
			}
			s.settled++
			return nil
		},
		Replay: func(ctx context.Context, tx pgx.Tx, _ time.Time, _ session.Principal, _ override.Request, _ string, _ []string) error {
			if s.replayErr != nil {
				return s.replayErr
			}
			s.replays++
			_, err := tx.Exec(ctx, `SELECT 1`)
			return err
		},
	})
	s.svc = override.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.reg, nil)
	return s
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) user(p seed.Person) (string, context.Context) {
	s.t.Helper()
	id := s.id(`SELECT user_id::text FROM users WHERE email = $1`, p.Email)
	return id, session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: p.Roles})
}

// create stores one request as `requester` about the student.
func (s *site) create(requester, student, target string, now time.Time) string {
	s.t.Helper()
	var id string
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		var err error
		id, err = s.reg.Create(context.Background(), tx, now, override.New{Kind: kindName, Payload: []byte("x"), Warnings: []string{"WINDOW_CLOSED"},
			StudentID: student, TargetID: target, Requester: requester, Reason: "weil"})
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *site) decide(ctx context.Context, request string, approve bool, reason string) (*corev1.DecideOverrideRequestResponse, error) {
	return s.svc.DecideOverrideRequest(ctx, &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: request, Approve: approve, Reason: reason})
}

func code(err error) codes.Code { return status.Code(err) }

func message(err error) string { return status.Convert(err).Message() }

func TestRequests(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	_, karin := s.user(seed.Karin)
	_, daniel := s.user(seed.TeacherNamed("Ryser").Person())
	requester, _ := s.user(seed.Andrea)
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	offering := uuid.New().String()
	s.owners = []string{lukas}
	now := s.clock.Now()

	// A request is stored and its owner told, the requester not.
	id := s.create(requester, student, offering, now)
	if again, err := s.reg.Pending(context.Background(), s.pool, kindName, student, offering); err != nil || again != id {
		t.Fatalf("the open request is found: %q %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.requested' AND user_id = $1::uuid`, lukas); n != 1 {
		t.Fatalf("the owner's notices: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.requested' AND user_id = $1::uuid`, requester); n != 0 {
		t.Fatalf("the requester told of her own request: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, override.EventType); n != 1 {
		t.Fatalf("the live event: %d", n)
	}

	// Asking twice is one request; a second person who asks for the same is recorded and gets the decision too.
	karinID, _ := s.user(seed.Karin)
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		for _, who := range []string{karinID, karinID, requester} {
			again, created, err := s.reg.Ask(context.Background(), tx, now, override.New{Kind: kindName, Payload: []byte("x"), StudentID: student, TargetID: offering, Requester: who})
			if err != nil || created || again != id {
				t.Fatalf("the same request again: %q %v %v", again, created, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT cardinality(also_requested_by) FROM override_requests WHERE request_id = $1::uuid`, id) != 1 {
		t.Fatal("the second person is recorded once, the first requester not at all")
	}
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		fresh, created, err := s.reg.Ask(context.Background(), tx, now, override.New{Kind: kindName, Payload: []byte("x"), StudentID: student, Requester: requester})
		if err != nil || !created || fresh == id {
			t.Fatalf("another request: %q %v %v", fresh, created, err)
		}
		return errors.New("rolled back") // the second request is not kept
	})
	if err == nil || err.Error() != "rolled back" {
		t.Fatalf("asking: %v", err)
	}

	// The owner and the school admin list it; another teacher does not.
	list := func(ctx context.Context, req *corev1.ListOverrideRequestsRequest) []*corev1.OverrideRequest {
		t.Helper()
		out, err := s.svc.ListOverrideRequests(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return out.Requests
	}
	mine := list(lukasCtx, &corev1.ListOverrideRequestsRequest{})
	if len(mine) != 1 || mine[0].Id != id || !mine[0].Decidable || mine[0].Subject != "Chor" || mine[0].CountBefore != 9 || mine[0].CountAfter != 8 ||
		mine[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_COACH || len(mine[0].OwnerNames) != 1 || mine[0].RequestReason != "weil" ||
		len(mine[0].Warnings) != 1 || mine[0].TargetId != offering || mine[0].StudentName == "" || mine[0].RequesterName == "" {
		t.Fatalf("the owner's list: %v", mine)
	}
	if got := list(karin, &corev1.ListOverrideRequestsRequest{}); len(got) != 1 {
		t.Fatalf("the school admin sees every request: %v", got)
	}
	if got := list(daniel, &corev1.ListOverrideRequestsRequest{}); len(got) != 0 {
		t.Fatalf("a teacher who owns nothing sees: %v", got)
	}
	if got := list(karin, &corev1.ListOverrideRequestsRequest{StudentId: uuid.New().String()}); len(got) != 0 {
		t.Fatalf("another student: %v", got)
	}
	if got := list(karin, &corev1.ListOverrideRequestsRequest{TargetId: offering}); len(got) != 1 {
		t.Fatalf("the offering's filter: %v", got)
	}
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad student ID: %v", err)
	}
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{TargetId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad target ID: %v", err)
	}

	// The dashboard's line: the number and the oldest request with its owner.
	n, oldest, err := s.reg.Summary(context.Background(), s.pool, now)
	if err != nil || n != 1 || oldest.OwnerRole != corev1.OwnerRole_OWNER_ROLE_COACH || oldest.OwnerName == "" {
		t.Fatalf("the summary: %d %v %v", n, oldest, err)
	}

	// A decision needs a reason, also a decline; a teacher who does not own the rule is refused; nothing changes.
	for _, approve := range []bool{true, false} {
		if _, err := s.decide(karin, id, approve, "  "); code(err) != codes.InvalidArgument || message(err) != "reason" {
			t.Fatalf("no reason (approve %v): %v", approve, err)
		}
	}
	if _, err := s.decide(daniel, id, true, "ok"); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the owner: %v", err)
	}
	if _, err := s.decide(karin, uuid.New().String(), true, "ok"); code(err) != codes.NotFound {
		t.Fatalf("an unknown request: %v", err)
	}
	if _, err := s.decide(daniel, uuid.New().String(), true, "ok"); code(err) != codes.PermissionDenied {
		t.Fatalf("an unknown request, as a teacher who owns nothing: %v", err)
	}
	if _, err := s.svc.DecideOverrideRequest(karin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: "x", RequestId: id, Reason: "ok"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad key: %v", err)
	}
	if _, err := s.svc.DecideOverrideRequest(karin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: "x", Reason: "ok"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad request ID: %v", err)
	}
	if s.replays != 0 || s.count(`SELECT count(*) FROM override_requests WHERE status = 'PENDING'`) != 1 {
		t.Fatal("a refused decision changed something")
	}

	// A replay that fails leaves the request open and the decider sees why.
	s.replayErr = status.Error(codes.NotFound, "enrolment")
	if _, err := s.decide(lukasCtx, id, true, "ok"); code(err) != codes.NotFound || message(err) != "enrolment" {
		t.Fatalf("a replay that fails: %v", err)
	}
	if s.count(`SELECT count(*) FROM override_requests WHERE status = 'PENDING'`) != 1 {
		t.Fatal("the request closed although its command failed")
	}
	// A failure that is no status gets a reason instead of a bare `internal`.
	s.replayErr = errors.New("the stored command broke")
	if _, err := s.decide(lukasCtx, id, true, "ok"); code(err) != codes.Internal || message(err) != "replay_failed" {
		t.Fatalf("a replay that fails without a status: %v", err)
	}
	s.replayErr = nil

	// A hook that fails stops the decision too.
	s.settledErr = status.Error(codes.Aborted, "hook")
	if _, err := s.decide(lukasCtx, id, false, "ok"); code(err) != codes.Aborted || s.count(`SELECT count(*) FROM override_requests WHERE status = 'PENDING'`) != 1 {
		t.Fatalf("a failing hook: %v", err)
	}
	s.settledErr = nil

	// Approved: the command runs once, the request is settled, the requester is told, a repeated key answers the same.
	key := uuid.New().String()
	approve := &corev1.DecideOverrideRequestRequest{IdempotencyKey: key, RequestId: id, Approve: true, Reason: "Hobelbank frei"}
	done, err := s.svc.DecideOverrideRequest(lukasCtx, approve)
	if err != nil || done.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_APPROVED || done.Request.DecisionReason != "Hobelbank frei" ||
		done.Request.DeciderName == "" || done.Request.DecidedAt == nil || done.Request.CountBefore != 0 || s.replays != 1 {
		t.Fatalf("approved: %v %v (replays %d)", done, err, s.replays)
	}
	if s.settled != 1 {
		t.Fatalf("the hook of a decision: %d", s.settled)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.decided' AND user_id = $1::uuid`, requester); n != 1 {
		t.Fatalf("the requester's notice: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.decided' AND user_id = $1::uuid`, karinID); n != 1 {
		t.Fatalf("the second person's notice: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.decided' AND user_id = $1::uuid`, lukas); n != 0 {
		t.Fatalf("the decider told of her own decision: %d", n)
	}
	if again, err := s.svc.DecideOverrideRequest(lukasCtx, approve); err != nil || again.Request.Id != id || s.replays != 1 {
		t.Fatalf("the same key again: %v %v (replays %d)", again, err, s.replays)
	}
	if _, err := s.svc.DecideOverrideRequest(karin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key, RequestId: id, Reason: "ok"}); code(err) != codes.InvalidArgument {
		t.Fatalf("another person's key: %v", err)
	}
	if _, err := s.decide(karin, id, false, "zu spät"); code(err) != codes.FailedPrecondition || message(err) != "decided" {
		t.Fatalf("a second decision: %v", err)
	}
	if s.replays != 1 {
		t.Fatal("a second decision ran the command again")
	}
	if got := list(lukasCtx, &corev1.ListOverrideRequestsRequest{}); len(got) != 0 {
		t.Fatalf("the open list after the decision: %v", got)
	}
	decided := list(karin, &corev1.ListOverrideRequestsRequest{Decided: true})
	if len(decided) != 1 || decided[0].Status != corev1.OverrideStatus_OVERRIDE_STATUS_APPROVED || decided[0].DecisionReason != "Hobelbank frei" || decided[0].CountBefore != 0 {
		t.Fatalf("the decided list: %v", decided)
	}
	if n, oldest, err := s.reg.Summary(context.Background(), s.pool, now); err != nil || n != 0 || oldest != nil {
		t.Fatalf("the summary after the decision: %d %v %v", n, oldest, err)
	}

	// A decided request leaves the list after 30 days.
	s.clock.Set(now.AddDate(0, 0, override.DecidedDays+1))
	if got := list(karin, &corev1.ListOverrideRequestsRequest{Decided: true}); len(got) != 0 {
		t.Fatalf("a request decided long ago: %v", got)
	}
	s.clock.Set(now)

	// Declined: nothing runs, the requester is told, the audit trail has the row.
	second := s.create(requester, student, offering, now)
	if n, _, _ := s.reg.Summary(context.Background(), s.pool, now); n != 1 {
		t.Fatal("the second request is open")
	}
	declined, err := s.decide(karin, second, false, "Werken läuft schon")
	if err != nil || declined.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_DECLINED || s.replays != 1 {
		t.Fatalf("declined: %v %v", declined, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.decided' AND user_id = $1::uuid`, requester); n != 2 {
		t.Fatalf("the requester's notices: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OVERRIDE_DECLINED' AND subject_id = $1::uuid AND reason = 'Werken läuft schon'`, student); n != 1 {
		t.Fatalf("the audit row: %d", n)
	}

	// A kind that is not registered (its feature is off) stays in the list, undecidable.
	orphan := s.id(`INSERT INTO override_requests (kind, payload, student_id, requested_by, requested_at) VALUES ('gone.kind', '\x00', $1::uuid, $2::uuid, $3) RETURNING request_id::text`,
		student, requester, now)
	got := list(karin, &corev1.ListOverrideRequestsRequest{})
	if len(got) != 1 || got[0].Id != orphan || got[0].Decidable || got[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_UNSPECIFIED {
		t.Fatalf("an unknown kind: %v", got)
	}
	if _, err := s.decide(karin, orphan, true, "ok"); code(err) != codes.FailedPrecondition || message(err) != "unavailable" {
		t.Fatalf("deciding an unknown kind: %v", err)
	}
	if n, oldest, err := s.reg.Summary(context.Background(), s.pool, now); err != nil || n != 1 || oldest.OwnerRole != corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN {
		t.Fatalf("the summary of an unknown kind: %d %v %v", n, oldest, err)
	}
	if _, err := s.reg.Create(context.Background(), nil, now, override.New{Kind: "gone.kind"}); err == nil {
		t.Fatal("a request of an unknown kind was stored")
	}

	// Nobody owns it (the student has no coach): only the school admin decides.
	s.owners = nil
	s.create(requester, student, offering, now)
	if got := list(lukasCtx, &corev1.ListOverrideRequestsRequest{}); len(got) != 0 {
		t.Fatalf("a request nobody owns, listed for a teacher: %v", got)
	}
	var nilRegistry *override.Registry
	if _, err := nilRegistry.Pending(context.Background(), s.pool, kindName, student, offering); err != nil {
		t.Fatal(err)
	}
}

func TestFailures(t *testing.T) {
	s := newSite(t)
	_, karin := s.user(seed.Karin)
	lukas, _ := s.user(seed.Lukas)
	requester, _ := s.user(seed.Andrea)
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	s.owners = nil
	s.create(requester, student, "", s.clock.Now())

	// No session at all; the school admin lists a request nobody owns and decides it.
	if _, err := s.svc.ListOverrideRequests(context.Background(), &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if _, err := s.svc.DecideOverrideRequest(context.Background(), &corev1.DecideOverrideRequestRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	got, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{})
	if err != nil || len(got.Requests) != 1 || len(got.Requests[0].OwnerNames) != 0 || got.Requests[0].TargetId != "" {
		t.Fatalf("a request nobody owns: %v %v", got, err)
	}
	_ = lukas

	// The database fails: INTERNAL, without detail.
	gone, cancel := context.WithCancel(karin)
	cancel()
	if _, err := s.svc.ListOverrideRequests(gone, &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Internal {
		t.Fatalf("a failing list: %v", err)
	}
	if _, err := s.decide(gone, got.Requests[0].Id, true, "ok"); code(err) != codes.Internal {
		t.Fatalf("a failing decision: %v", err)
	}
	if _, _, err := s.reg.Summary(gone, s.pool, s.clock.Now()); err == nil {
		t.Fatal("a failing summary")
	}
}

func TestKindsThatFail(t *testing.T) {
	s := newSite(t)
	_, karin := s.user(seed.Karin)
	requester, _ := s.user(seed.Andrea)
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	boom := errors.New("boom")
	owners := func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
		return nil, nil
	}
	describe := func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
		return override.Detail{Subject: "x"}, nil
	}
	replay := func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
		return nil
	}
	s.reg.Register(override.Kind{Name: "t.noowners", Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
		return nil, boom
	}, Describe: describe, Replay: replay})
	s.reg.Register(override.Kind{Name: "t.nodescribe", Owners: owners, Requested: "t.requested",
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			return override.Detail{}, boom
		}, Replay: replay})
	s.reg.Register(override.Kind{Name: "t.plain", Owners: owners, Describe: describe, Replay: replay})
	create := func(kind, student string) error {
		return pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			_, err := s.reg.Create(context.Background(), tx, s.clock.Now(), override.New{Kind: kind, Payload: []byte("x"), StudentID: student, Requester: requester})
			return err
		})
	}
	if err := create("t.noowners", student); !errors.Is(err, boom) {
		t.Fatalf("owners fail: %v", err)
	}
	if err := create("t.nodescribe", student); !errors.Is(err, boom) {
		t.Fatalf("describe fails: %v", err)
	}
	if err := create("t.plain", uuid.New().String()); err == nil {
		t.Fatal("a request for an unknown student")
	}
	if err := create("t.plain", student); err != nil {
		t.Fatalf("a kind without notices: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != 0 {
		t.Fatalf("a kind without notice kinds told someone: %d", n)
	}
	id := s.id(`SELECT request_id::text FROM override_requests WHERE kind = 't.plain'`)
	// The decision of a kind without a notice kind tells nobody; the kind that fails listing fails the call.
	if done, err := s.decide(karin, id, true, "ok"); err != nil || done.Request.Subject != "x" {
		t.Fatalf("a kind without notices: %v %v", done, err)
	}
	s.id(`INSERT INTO override_requests (kind, payload, student_id, requested_by, requested_at) VALUES ('t.noowners', '\x00', $1::uuid, $2::uuid, $3) RETURNING request_id::text`, student, requester, s.clock.Now())
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Internal {
		t.Fatalf("owners fail in the list: %v", err)
	}
	if _, _, err := s.reg.Summary(context.Background(), s.pool, s.clock.Now()); !errors.Is(err, boom) {
		t.Fatalf("owners fail in the summary: %v", err)
	}
	failing := s.id(`SELECT request_id::text FROM override_requests WHERE kind = 't.noowners'`)
	if _, err := s.decide(karin, failing, true, "ok"); code(err) != codes.Internal {
		t.Fatalf("owners fail in the decision: %v", err)
	}
	s.exec(`UPDATE override_requests SET kind = 't.nodescribe' WHERE request_id = $1::uuid`, failing)
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Internal {
		t.Fatalf("describe fails in the list: %v", err)
	}
	if _, err := s.decide(karin, failing, true, "ok"); code(err) != codes.Internal {
		t.Fatalf("describe fails in the decision: %v", err)
	}
}

func TestRetriedAfterADeadlock(t *testing.T) {
	calls := 0
	if err := override.Retried(func() error {
		calls++
		if calls < 3 {
			return &pgconn.PgError{Code: "40P01"}
		}
		return nil
	}); err != nil || calls != 3 {
		t.Fatalf("a deadlock runs again: %v after %d calls", err, calls)
	}
	calls = 0
	if err := override.Retried(func() error { calls++; return &pgconn.PgError{Code: "40P01"} }); err == nil || calls != 4 {
		t.Fatalf("the deadlock that stays: %v after %d calls", err, calls)
	}
	var none *override.Registry
	if _, err := none.Create(context.Background(), nil, time.Now(), override.New{Kind: "x"}); err == nil {
		t.Fatal("a request without a registry")
	}
	s := newSite(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.reg.Pending(gone, s.pool, kindName, uuid.New().String(), ""); err == nil {
		t.Fatal("a failing lookup")
	}
	if !override.Retryable(&pgconn.PgError{Code: "40P01"}) || !override.Retryable(&pgconn.PgError{Code: "40001"}) ||
		override.Retryable(errors.New("x")) || override.Retryable(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("only a deadlock and a serialization failure are retried")
	}
}

// A request that concerns no single student (an offering with many enrolments, slice 2D.5): the kind names only the record.
func TestRequestWithoutAStudent(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	_, karin := s.user(seed.Karin)
	requester, _ := s.user(seed.Andrea)
	target := uuid.New().String()
	s.reg.Register(override.Kind{
		Name: "test.cancel", Owner: corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN, Requested: "test.cancel_requested", Decided: "test.cancel_decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return []string{lukas}, nil
		},
		Describe: func(_ context.Context, _ override.Querier, _ time.Time, r override.Request) (override.Detail, error) {
			if r.StudentID != "" {
				t.Errorf("a student where there is none: %q", r.StudentID)
			}
			return override.Detail{Subject: "Töpfern"}, nil
		},
		Replay: func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
			return nil
		},
	})
	var id string
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		var err error
		id, _, err = s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: "test.cancel", Payload: []byte("x"), TargetID: target, Requester: requester, Reason: "zu klein"})
		if err != nil {
			return err
		}
		again, created, err := s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: "test.cancel", Payload: []byte("x"), TargetID: target, Requester: requester})
		if created || again != id {
			t.Fatalf("the same request again: %q %v", again, created)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The owner is told about her own account; the list shows the record and no student.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.cancel_requested' AND user_id = $1::uuid AND subject_kind = 'ACCOUNT' AND subject_id = $1::uuid`, lukas); n != 1 {
		t.Fatalf("the owner's notice: %d", n)
	}
	for _, ctx := range []context.Context{lukasCtx, karin} {
		l, err := s.svc.ListOverrideRequests(ctx, &corev1.ListOverrideRequestsRequest{TargetId: target})
		if err != nil || len(l.Requests) != 1 || l.Requests[0].StudentId != "" || l.Requests[0].StudentName != "" || l.Requests[0].Subject != "Töpfern" || !l.Requests[0].Decidable {
			t.Fatalf("the list: %v %v", l, err)
		}
	}
	if n, oldest, err := s.reg.Summary(context.Background(), s.pool, s.clock.Now()); err != nil || n != 1 || oldest == nil {
		t.Fatalf("the summary: %d %v %v", n, oldest, err)
	}
	// Approved: the requester is told about her own account.
	if done, err := s.decide(lukasCtx, id, true, "einverstanden"); err != nil || done.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_APPROVED {
		t.Fatalf("approved: %v %v", done, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'test.cancel_decided' AND user_id = $1::uuid AND subject_kind = 'ACCOUNT'`, requester); n != 1 {
		t.Fatalf("the requester's notice: %d", n)
	}
	// Declined: the audit row is about the school, since no student is named.
	other := s.id(`INSERT INTO override_requests (kind, payload, target_id, requested_by, requested_at) VALUES ('test.cancel', '\x00', $1::uuid, $2::uuid, $3) RETURNING request_id::text`,
		uuid.New().String(), requester, s.clock.Now())
	if _, err := s.decide(karin, other, false, "nein"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OVERRIDE_DECLINED' AND subject_kind = 'SCHOOL' AND related_id = (SELECT target_id FROM override_requests WHERE request_id = $1::uuid)`, other); n != 1 {
		t.Fatalf("the audit row: %d", n)
	}
}

// A request that closes itself when the change it asked for happens some other way, the Lock of a kind before the request
// is locked, and a request whose record is gone (slice 2D.27): the list and the summary leave it out.
func TestSupersedeLockAndUnreadable(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	_, karin := s.user(seed.Karin)
	requester, _ := s.user(seed.Andrea)
	target := uuid.New().String()
	locks := 0
	gone := false
	s.reg.Register(override.Kind{
		Name: "test.cancel", Owner: corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN, Requested: "test.cancel_requested", Decided: "test.cancel_decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return []string{lukas}, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			if gone {
				return override.Detail{}, pgx.ErrNoRows
			}
			return override.Detail{Subject: "Töpfern"}, nil
		},
		Lock: func(context.Context, pgx.Tx, time.Time, override.Request) error {
			locks++
			return nil
		},
		Replay: func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
			return nil
		},
	})
	ask := func() string {
		var id string
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			var err error
			id, _, err = s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: "test.cancel", Payload: []byte("x"), TargetID: target, Requester: requester, Reason: "zu klein"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := ask()
	// A decision takes the lock of the kind first.
	if _, err := s.decide(lukasCtx, id, false, "nein"); err != nil || locks != 1 {
		t.Fatalf("the decision took %d locks: %v", locks, err)
	}
	// What the request asked for happens by another way: it closes as approved with the marker, once, and the list shows it so.
	id = ask()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.reg.Supersede(context.Background(), tx, s.clock.Now(), lukas, "test.cancel", target)
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'APPROVED' AND decision_reason = $2 AND decided_by = $3::uuid`,
		id, override.ReasonSuperseded, lukas); n != 1 {
		t.Fatalf("the request is not closed: %d", n)
	}
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.reg.Supersede(context.Background(), tx, s.clock.Now(), lukas, "test.cancel", target)
	}); err != nil {
		t.Fatalf("nothing is open: %v", err)
	}
	// Its record is gone: the list leaves the request out, the summary still counts it.
	ask()
	gone = true
	if l, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); err != nil || len(l.Requests) != 0 {
		t.Fatalf("the list with an unreadable request: %v %v", l, err)
	}
	if n, oldest, err := s.reg.Summary(context.Background(), s.pool, s.clock.Now()); err != nil || n != 0 || oldest != nil {
		t.Fatalf("the summary leaves it out like the list: %d %v %v", n, oldest, err)
	}
	// A request without a decider closes the same way (a teacher cancelled the offering).
	gone = false
	other := ask()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.reg.Supersede(context.Background(), tx, s.clock.Now(), "", "test.cancel", target)
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'APPROVED' AND decided_by IS NULL AND decision_reason = $2`, other, override.ReasonSuperseded); n != 1 {
		t.Fatalf("the closure without a decider: %d", n)
	}
	if l, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{Decided: true}); err != nil || len(l.Requests) == 0 {
		t.Fatalf("the decided list: %v %v", l, err)
	}
}

// A kind whose owners cannot be read leaves its request out of the list and the summary's owner line; a Lock that fails and a
// Supersede on a database that fails stop the call (slice 2D.27).
func TestUnreadableOwnersAndFailingLocks(t *testing.T) {
	s := newSite(t)
	_, karin := s.user(seed.Karin)
	requester, _ := s.user(seed.Andrea)
	target := uuid.New().String()
	boom := errors.New("the lock failed")
	readable := false
	describe := func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
		return override.Detail{Subject: "x"}, nil
	}
	replay := func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
		return nil
	}
	s.reg.Register(override.Kind{Name: "t.owners", Owner: corev1.OwnerRole_OWNER_ROLE_TEACHER, Describe: describe, Replay: replay,
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			if readable {
				return nil, nil
			}
			return nil, pgx.ErrNoRows
		}})
	s.reg.Register(override.Kind{Name: "t.lock", Owner: corev1.OwnerRole_OWNER_ROLE_TEACHER, Describe: describe, Replay: replay,
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return nil, nil
		},
		Lock: func(context.Context, pgx.Tx, time.Time, override.Request) error { return boom }})
	add := func(kind string) string {
		return s.id(`INSERT INTO override_requests (kind, payload, target_id, requested_by, requested_at) VALUES ($1, '\x00', $2::uuid, $3::uuid, $4) RETURNING request_id::text`,
			kind, target, requester, s.clock.Now())
	}
	add("t.owners")
	if l, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); err != nil || len(l.Requests) != 0 {
		t.Fatalf("the list with owners that cannot be read: %v %v", l, err)
	}
	if n, oldest, err := s.reg.Summary(context.Background(), s.pool, s.clock.Now()); err != nil || n != 0 || oldest != nil {
		t.Fatalf("the summary leaves out what cannot be read: %d %v %v", n, oldest, err)
	}
	locked := add("t.lock")
	if _, err := s.decide(karin, locked, true, "ok"); !errors.Is(err, boom) && code(err) != codes.Internal {
		t.Fatalf("a failing lock: %v", err)
	}
	if s.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING'`, locked) != 1 {
		t.Fatal("a failed lock closed the request")
	}
	// An error that is not about the one request (the database) still fails the list, in either read.
	s.exec(`DELETE FROM override_requests`)
	s.reg.Register(override.Kind{Name: "t.boom", Owner: corev1.OwnerRole_OWNER_ROLE_TEACHER, Replay: replay,
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return nil, boom
		},
		Describe: describe})
	add("t.boom")
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Internal {
		t.Fatalf("owners that fail: %v", err)
	}
	s.exec(`DELETE FROM override_requests`)
	s.reg.Register(override.Kind{Name: "t.boom", Owner: corev1.OwnerRole_OWNER_ROLE_TEACHER, Replay: replay,
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return nil, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			return override.Detail{}, boom
		}})
	add("t.boom")
	if _, err := s.svc.ListOverrideRequests(karin, &corev1.ListOverrideRequestsRequest{}); code(err) != codes.Internal {
		t.Fatalf("a description that fails: %v", err)
	}
	failing, cancel := context.WithCancel(context.Background())
	cancel()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.reg.Supersede(failing, tx, s.clock.Now(), requester, "t.lock", target)
	}); err == nil {
		t.Fatal("a Supersede on a cancelled context")
	}
	// Asking and creating on a database that fails return the error, whichever read meets it.
	for _, run := range []func(tx pgx.Tx) error{
		func(tx pgx.Tx) error {
			_, _, err := s.reg.Ask(failing, tx, s.clock.Now(), override.New{Kind: "t.lock", Payload: []byte("x"), TargetID: target, Requester: requester})
			return err
		},
		func(tx pgx.Tx) error {
			_, err := s.reg.Create(failing, tx, s.clock.Now(), override.New{Kind: "t.lock", Payload: []byte("x"), TargetID: target, Requester: requester})
			return err
		},
		func(tx pgx.Tx) error {
			_, err := s.reg.Pending(failing, tx, "t.lock", "", target)
			return err
		},
	} {
		if err := pgx.BeginFunc(context.Background(), s.pool, run); err == nil {
			t.Fatal("a write on a cancelled context")
		}
	}
}

// Only an error about the one request leaves it out of the list: a missing record and SQLSTATE classes 22 and 23; a deadlock, a
// timeout or a shutdown fail the list as before (slice 2D.27).
func TestUnreadableIsOnlyAboutTheRequest(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{pgx.ErrNoRows, true},
		{&pgconn.PgError{Code: "22P02"}, true},
		{&pgconn.PgError{Code: "23503"}, true},
		{&pgconn.PgError{Code: "40P01"}, false},
		{&pgconn.PgError{Code: "57014"}, false},
		{&pgconn.PgError{Code: "57P01"}, false},
		{context.Canceled, false},
		{errors.New("x"), false},
	} {
		if got := override.Unreadable(c.err); got != c.want {
			t.Errorf("%v: %v, want %v", c.err, got, c.want)
		}
	}
}
