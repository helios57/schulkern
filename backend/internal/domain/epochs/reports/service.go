// Package reports serves schulkern.epochs.v1.ReportService (slice 2G.1; REQ-CUST-ACAD-019; UJ-02.S8, UJ-15.E6, E11, E13, S17, S68,
// UJ-16.S22; board Reports): the evaluation of a student's epoch, computed when it is asked for from her enrolments, her self modules and
// their completions. Nothing is stored. facts.go reads, figures.go computes, and every reader (the screen, the PDFs, the statistics)
// uses the two, so they never show different numbers.
package reports

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Service implements ReportService.
type Service struct {
	epochsv1.UnimplementedReportServiceServer
	db    catalog.DB
	clock clock.Clock
	log   *slog.Logger
	// run runs the two commands of the service; a service on another handle than the pool only reads.
	run command.Runner
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	s := NewServiceOn(pool, c, log)
	s.run = command.Runner{Feature: "epochs", Pool: pool, Clock: c, Log: log}
	return s
}

// NewServiceOn returns the service on any database handle, for example one that counts the queries.
func NewServiceOn(db catalog.DB, c clock.Clock, log *slog.Logger) *Service {
	return &Service{db: db, clock: c, log: log}
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func dayText(t time.Time) string { return t.Format(time.DateOnly) }

// done turns an error of the database into INTERNAL and keeps a status as it is.
func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "reports", what, err)
}

// caller is the signed-in person when her roles hold the action.
func caller(ctx context.Context, a authz.Action) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, a) {
		return session.Principal{}, status.Error(codes.PermissionDenied, "permission denied")
	}
	return p, nil
}

// readable is the student whose report the caller reads (PROFILES §3, *Epoch and year reports*): her own, for "" or her ID; her child's
// for a guardian with custody or academic view who is not information only; any student's for the school admin; for a teacher every
// student enrolled in the school year that began last (ADR-27, *Every teacher reads every student's school data*). guardian tells that the
// student is an own child of hers (people.OwnChildren), also when she works at the school: she reads no target (wish #472).
func readable(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, requested string) (student string, guardian bool, err error) {
	if requested != "" && !isUUID(requested) {
		return "", false, status.Error(codes.InvalidArgument, "student_id")
	}
	denied := status.Error(codes.PermissionDenied, "student")
	var own string
	err = db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&own)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	if requested == "" || requested == own {
		if own == "" {
			return "", false, denied
		}
		return own, false, nil
	}
	rel, err := people.Relations(ctx, db, catalog.Day(now), p.UserID)
	if err != nil {
		return "", false, err
	}
	if rel.ActsFor(requested) {
		return requested, true, nil
	}
	if p.Roles&(authz.RoleTeacher|authz.RoleSchoolAdmin) == 0 {
		return "", false, denied
	}
	var known, current bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid),
		       EXISTS (SELECT 1 FROM student_enrollments se WHERE se.student_id = $1::uuid AND (se.active_period @> $2::date OR se.active_period &&
		               (SELECT y.period FROM academic_years y WHERE lower(y.period) <= $2::date ORDER BY lower(y.period) DESC LIMIT 1)))`,
		requested, dayText(catalog.Day(now))).Scan(&known, &current); err != nil {
		return "", false, err
	}
	switch {
	case !known:
		return "", false, status.Error(codes.NotFound, "student")
	case !current && !p.Roles.Has(authz.RoleSchoolAdmin):
		return "", false, denied
	}
	children, err := people.OwnChildren(ctx, db, catalog.Day(now), p.UserID)
	return requested, children[requested], err
}

// head is who a report is about: her name, and her class and coach in the time of the report.
type head struct{ id, first, name, class, coach string }

// headsOf reads the heads of students for the days from first to last: the class and the coach of today while they run, else of the
// nearest day; without an enrolment that day the latest one of that time, else none. The coach is the one the enrolment has now: a change of
// the coach has no date in the data, so the report of a past epoch names today's coach.
func headsOf(ctx context.Context, db catalog.DB, now, first, last time.Time, students []string) (map[string]head, error) {
	day := catalog.Day(now)
	if day.Before(first) {
		day = first
	}
	if day.After(last) {
		day = last
	}
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, st.first_name, st.first_name || ' ' || st.last_name, coalesce(se.class, ''), coalesce(u.first_name || ' ' || u.last_name, '')
		FROM students st
		LEFT JOIN LATERAL (SELECT c.name AS class, coalesce(e.coach_user_id, c.class_teacher_user_id) AS coach
		                   FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		                   WHERE e.student_id = st.student_id AND e.active_period && daterange($2::date, $3::date, '[]')
		                   ORDER BY e.active_period @> $4::date DESC, lower(e.active_period) DESC LIMIT 1) se ON true
		LEFT JOIN users u ON u.user_id = se.coach
		WHERE st.student_id = ANY($1::uuid[])`, students, dayText(first), dayText(last), dayText(day))
	if err != nil {
		return nil, err
	}
	out := map[string]head{}
	var h head
	_, err = pgx.ForEachRow(rows, []any{&h.id, &h.first, &h.name, &h.class, &h.coach}, func() error { out[h.id] = h; return nil })
	return out, err
}

// currentYear is the school year of the reports without another one named (catalog.SchoolYearOf): in the summer the one that just ended.
func currentYear(ctx context.Context, db catalog.DB, now time.Time) (catalog.Year, error) {
	y, ok, err := catalog.SchoolYearOf(ctx, db, catalog.Day(now))
	if err == nil && !ok {
		err = status.Error(codes.NotFound, "epoch")
	}
	return y, err
}
