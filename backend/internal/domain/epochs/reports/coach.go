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
		       AND (se.student_id IS NULL OR coach_deputy_for(u.user_id, se.student_id, $4::date) = $1::uuid)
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
// her coachees of today by name, both narrowed to the site and the level chosen (want, unset for the choice made last). A coach without a coachee
// there gives way to the first one. PERMISSION_DENIED "coach" for a coach the caller does not act for.
func coachGroup(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, requested string, want *epochsv1.ReportChoice) (coach *epochsv1.StatisticsCoach, choices []*epochsv1.StatisticsCoach, students []string, filter *epochsv1.ReportFilter, err error) {
	refuse := func(err error) (*epochsv1.StatisticsCoach, []*epochsv1.StatisticsCoach, []string, *epochsv1.ReportFilter, error) {
		return nil, nil, nil, nil, err
	}
	if requested != "" && !isUUID(requested) {
		return refuse(status.Error(codes.InvalidArgument, "coach_user_id"))
	}
	// In the summer nobody is enrolled: the coachees are those of the last school day.
	day, err := catalog.SchoolDay(ctx, db, catalog.Day(now))
	if err != nil {
		return refuse(err)
	}
	if choices, err = coachChoices(ctx, db, day, catalog.Day(now), p); err != nil {
		return refuse(err)
	}
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		choices = slices.DeleteFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.Own && c.Coachees == 0 })
	}
	if requested != "" && !slices.ContainsFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.UserId == requested }) {
		return refuse(status.Error(codes.PermissionDenied, "coach"))
	}
	enrolled, err := people.EnrolledStudents(ctx, db, day)
	if err != nil {
		return refuse(err)
	}
	var all []placed
	for _, st := range enrolled {
		if slices.ContainsFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.UserId == st.CoachID }) {
			all = append(all, placed{id: st.ID, site: st.SiteID, level: st.LevelID, coach: st.CoachID, coachName: st.CoachName})
		}
	}
	if want, err = chosen(ctx, db, p.UserID, want); err != nil {
		return refuse(err)
	}
	narrowed, filter, err := narrow(ctx, db, all, &epochsv1.ReportChoice{SiteId: want.GetSiteId(), LevelId: want.GetLevelId()})
	if err != nil {
		return refuse(err)
	}
	filter.Coaches = nil // the coaches to choose are choices
	filter.Asked = want
	for _, c := range choices {
		c.Coachees = 0
		for _, st := range narrowed {
			if st.coach == c.UserId {
				c.Coachees++
			}
		}
	}
	if filter.Choice.SiteId+filter.Choice.LevelId != "" {
		choices = slices.DeleteFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.Coachees == 0 })
	}
	if len(choices) == 0 {
		return nil, nil, nil, filter, nil // a school without a coach
	}
	coach = choices[max(0, slices.IndexFunc(choices, func(c *epochsv1.StatisticsCoach) bool { return c.UserId == requested }))]
	for _, st := range narrowed {
		if st.coach == coach.UserId {
			students = append(students, st.id)
		}
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		// authz decides who acts as the coach of each student (authz.Relations.CoachOf).
		rel, err := people.CoachRelationsAt(ctx, db, day, catalog.Day(now), p.UserID)
		if err != nil {
			return refuse(err)
		}
		students = slices.DeleteFunc(students, func(id string) bool { return !rel.CoachOf(id) })
	}
	return coach, choices, students, filter, nil
}

// GetCoachStatistics reads the statistics of a coach's coachees. See the contract in reports.proto.
func (s *Service) GetCoachStatistics(ctx context.Context, req *epochsv1.GetCoachStatisticsRequest) (*epochsv1.GetCoachStatisticsResponse, error) {
	p, err := caller(ctx, authz.ActionCoachPlans)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	coach, choices, students, filter, err := coachGroup(ctx, s.db, now, p, req.GetCoachUserId(), req.GetChoice())
	if err != nil {
		return nil, s.done("finding the coachees", err)
	}
	span, err := periodOf(ctx, s.db, now, req.GetEpochId(), req.GetYearId(), req.GetWholeYear())
	if err != nil {
		return nil, s.done("finding the period", err)
	}
	stats, _, err := statistics(ctx, s.db, now, p.UserID, span, students)
	if err != nil {
		return nil, s.done("reading the statistics", err)
	}
	out := &epochsv1.GetCoachStatisticsResponse{Coach: coach, Coaches: choices, Statistics: stats, Filter: filter}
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
