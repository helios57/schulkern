package reports

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The statistics of a coach (slice 2G.3; REQ-CUST-ACAD-019; UJ-16.S15, S19, S20, S76, S77; board CoachReports): a coach reads her own coachees
// of today, a deputy during her period also the coach's she stands in for, the school admin any coach's.

// coachChoices are the coaches whose statistics the caller reads, herself first, then by name. day is the day of the enrolments (in the
// summer the last school day); a deputy acts only during her own period, so she is asked for today.
func coachChoices(ctx context.Context, db catalog.DB, day, today time.Time, p session.Principal) ([]*epochsv1.StatisticsCoach, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, count(se.student_id)::integer, max(upper(d.period) - 1)
		FROM users u
		LEFT JOIN (student_enrollments se JOIN classes c ON c.class_id = se.class_id)
		       ON se.active_period @> $2::date AND coalesce(se.coach_user_id, c.class_teacher_user_id) = u.user_id
		LEFT JOIN coach_deputies d ON d.coach_user_id = u.user_id AND d.deputy_user_id = $1::uuid AND d.period @> $4::date
		WHERE u.user_id = $1::uuid OR d.coach_user_id IS NOT NULL OR ($3 AND se.student_id IS NOT NULL)
		GROUP BY u.user_id, u.first_name, u.last_name HAVING count(se.student_id) > 0 OR u.user_id = $1::uuid
		ORDER BY u.user_id <> $1::uuid, u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`,
		p.UserID, dayText(day), p.Roles.Has(authz.RoleSchoolAdmin), dayText(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.StatisticsCoach, error) {
		var c epochsv1.StatisticsCoach
		var until *time.Time
		if err := r.Scan(&c.UserId, &c.Name, &c.Coachees, &until); err != nil {
			return nil, err
		}
		c.Own = c.UserId == p.UserID
		if until != nil {
			c.DeputyUntil = catalog.DateProto(*until)
		}
		return &c, nil
	})
}

// coachGroup resolves the coach of a request ("" for the caller herself, or for a school admin who coaches nobody the first coach) and reads
// her coachees of today by name. PERMISSION_DENIED "coach" for a coach the caller does not act for.
func coachGroup(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, requested string) (coach *epochsv1.StatisticsCoach, choices []*epochsv1.StatisticsCoach, students []string, err error) {
	if requested != "" && !isUUID(requested) {
		return nil, nil, nil, status.Error(codes.InvalidArgument, "coach_user_id")
	}
	// In the summer nobody is enrolled: the coachees are those of the last school day.
	day, err := catalog.SchoolDay(ctx, db, catalog.Day(now))
	if err != nil {
		return nil, nil, nil, err
	}
	if choices, err = coachChoices(ctx, db, day, catalog.Day(now), p); err != nil {
		return nil, nil, nil, err
	}
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		choices = slices.DeleteFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.Own && c.Coachees == 0 })
	}
	at := slices.IndexFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.UserId == requested })
	if requested == "" && len(choices) > 0 {
		at = 0
	}
	if at < 0 {
		if requested == "" {
			return nil, choices, nil, nil // a school without a coach
		}
		return nil, nil, nil, status.Error(codes.PermissionDenied, "coach")
	}
	coach = choices[at]
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
		WHERE se.active_period @> $2::date AND coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid
		ORDER BY st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`, coach.UserId, dayText(day))
	if err != nil {
		return nil, nil, nil, err
	}
	if students, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, nil, nil, err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		// authz decides who acts as the coach of each student (authz.Relations.CoachOf).
		rel, err := people.CoachRelationsAt(ctx, db, day, catalog.Day(now), p.UserID)
		if err != nil {
			return nil, nil, nil, err
		}
		students = slices.DeleteFunc(students, func(id string) bool { return !rel.CoachOf(id) })
	}
	return coach, choices, students, nil
}

// GetCoachStatistics reads the statistics of a coach's coachees. See the contract in reports.proto.
func (s *Service) GetCoachStatistics(ctx context.Context, req *epochsv1.GetCoachStatisticsRequest) (*epochsv1.GetCoachStatisticsResponse, error) {
	p, err := caller(ctx, authz.ActionCoachPlans)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	coach, choices, students, err := coachGroup(ctx, s.db, now, p, req.GetCoachUserId())
	if err != nil {
		return nil, s.done("finding the coachees", err)
	}
	span, err := periodOf(ctx, s.db, now, req.GetEpochId(), req.GetYearId(), req.GetWholeYear())
	if err != nil {
		return nil, s.done("finding the period", err)
	}
	stats, _, err := statistics(ctx, s.db, now, span, students)
	if err != nil {
		return nil, s.done("reading the statistics", err)
	}
	out := &epochsv1.GetCoachStatisticsResponse{Coach: coach, Coaches: choices, Statistics: stats}
	out.Period = span.proto(now)
	return out, nil
}

func (p period) proto(now time.Time) *epochsv1.StatisticsPeriod {
	out := &epochsv1.StatisticsPeriod{YearId: p.year.ID, YearFirst: catalog.DateProto(p.year.First), YearLast: catalog.DateProto(p.year.Last)}
	for _, e := range p.epochs {
		out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
	}
	if p.epoch != nil {
		out.EpochId = p.epoch.ID
	}
	return out
}
