package schedules

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Service implements ScheduleService.
type Service struct {
	schedulesv1.UnimplementedScheduleServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// hooks are what the other features say about a change (their effects, the epochs); nil knows nothing.
	hooks *halfdays.Hooks
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *halfdays.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, hooks: hooks}
}

// Querier reads in a transaction or the pool.
type Querier = halfdays.Querier

// dayOf is the school's date in Zurich of an instant.
func dayOf(t time.Time) time.Time {
	t = t.In(clock.Zurich)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// iso is a day as a query parameter.
func iso(t time.Time) string { return t.Format(time.DateOnly) }

func dateProto(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// day reads a calendar date; ok is false for anything else.
func day(d *commonv1.LocalDate) (time.Time, bool) {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) &&
		t.Day() == int(d.GetDay())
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

// done maps an error to the answer: a status error as it is, anything else is INTERNAL (logged without detail).
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "schedules", what, err)
}

// read runs a read in one snapshot.
func (s *Service) read(ctx context.Context, do func(tx pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, do)
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in processed_commands in the
// change's own transaction, so a repeated request gets the first answer. A refused command stores nothing, so the same key
// works again with an override.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// student is a student as the pages of the feature name her, with what the caller may do.
type student struct {
	id, first, last, class string
	// guardian: the caller is a guardian with custody: she sees the requests and sends one.
	guardian bool
}

func (st student) name() string { return st.first + " " + st.last }

var errStudent = status.Error(codes.NotFound, "student")

// studentFor reads the student and decides whether the caller sees her timetable (PROFILES §3, "View child schedule &
// calendar"): the office every student, a teacher every enrolled one, a student her own, a guardian her children with custody,
// academic view or an information-only link. A link that gives none of the three (billing or pickup alone) shows nothing.
func studentFor(ctx context.Context, db Querier, today time.Time, p session.Principal, id string) (student, error) {
	if id != "" && !isUUID(id) {
		return student{}, status.Error(codes.InvalidArgument, "student_id")
	}
	var st student
	var account string
	var enrolled bool
	err := db.QueryRow(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name, coalesce(s.user_id::text, ''), coalesce(c.name, ''), e.student_id IS NOT NULL
		FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $3::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		WHERE CASE WHEN $1 = '' THEN s.user_id = $2::uuid ELSE s.student_id = NULLIF($1, '')::uuid END`, id, p.UserID, iso(today)).
		Scan(&st.id, &st.first, &st.last, &account, &st.class, &enrolled)
	if errors.Is(err, pgx.ErrNoRows) {
		return student{}, errStudent
	}
	if err != nil {
		return student{}, err
	}
	rel, err := people.Relations(ctx, db, today, p.UserID)
	if err != nil {
		return student{}, err
	}
	// Whoever a pickup restriction names learns nothing about where the student is, in no role (REQ-CUST-SAFE-012).
	if rel.WhereaboutsWithheld(st.id) {
		return student{}, status.Error(codes.PermissionDenied, "student")
	}
	g := rel.Guardian[st.id]
	st.guardian = p.Roles.Has(authz.RoleGuardian) && g.Custody && !g.InfoOnly
	switch {
	case p.Roles&authz.Office != 0,
		p.Roles.Has(authz.RoleTeacher) && enrolled,
		p.Roles.Has(authz.RoleStudentOS) && account == p.UserID,
		p.Roles.Has(authz.RoleGuardian) && g.SeesTimetable():
		return st, nil
	}
	return student{}, errStudent
}

// localeOf is the language of an account, for the lines other features write into a preview.
func localeOf(ctx context.Context, db Querier, userID string) (i18n.Locale, error) {
	var tag string
	err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, userID).Scan(&tag)
	return i18n.Parse(tag), err
}

// GetSchedule returns a student's timetable, the approved ones ahead and the requests the caller may see.
func (s *Service) GetSchedule(ctx context.Context, req *schedulesv1.GetScheduleRequest) (*schedulesv1.GetScheduleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	today := dayOf(s.clock.Now())
	out := &schedulesv1.GetScheduleResponse{}
	err = s.read(ctx, func(tx pgx.Tx) error {
		st, err := studentFor(ctx, tx, today, p, req.GetStudentId())
		if err != nil {
			return err
		}
		out.StudentId, out.FirstName, out.Name, out.ClassName = st.id, st.first, st.name(), st.class
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT name FROM released_years WHERE period @> $1::date), '')`, iso(today)).Scan(&out.YearName); err != nil {
			return err
		}
		t, err := loadTimetable(ctx, tx, st.id)
		if err != nil {
			return err
		}
		parts, err := settings.ReadParts(ctx, tx)
		if err != nil {
			return err
		}
		out.HasMidday = parts.HasMidday()
		if e, ok := t.enrolment(today); ok {
			out.EnrolledThrough = dateProto(e.to.AddDate(0, 0, -1))
			for i, sp := range t.from(today) {
				if i == 0 {
					sp.from = t.start(today)
					out.Current = sp.proto()
				} else {
					out.Upcoming = append(out.Upcoming, sp.proto())
				}
			}
		}
		if out.SeesRequests = st.guardian || p.Roles.Has(authz.RoleSchoolAdmin); !out.SeesRequests {
			return nil
		}
		list, err := loadRequests(ctx, tx, p, `r.student_id = $1::uuid ORDER BY r.requested_at DESC, r.request_id DESC LIMIT 20`, st.id)
		if err != nil {
			return err
		}
		open := false
		for _, r := range list {
			open = open || (r.own && r.state == submitted)
			out.Requests = append(out.Requests, r.proto(p.Roles.Has(authz.RoleSchoolAdmin)))
		}
		out.CanRequest = st.guardian && out.Current != nil && !open
		return nil
	})
	if err != nil {
		return nil, s.done("reading a timetable", err)
	}
	return out, nil
}
