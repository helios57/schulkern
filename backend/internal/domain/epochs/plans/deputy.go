package plans

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// A coach's deputy (slice 2D.19; REQ-CUST-GOV-030; UJ-16.S35, E29): from the first to the last day of her period the
// deputy holds every right of the coach on the coach's coachees of the day (PROFILES §3, the cells *own coachees*). The
// core keeps the appointments (coach_deputies) and reads the fact into authz (people.CoachRelations, the SQL rule
// acts_as_coach); every check here asks authz.Relations.CoachOf with the day of the injected clock, so the period starts
// and ends without a job.

// asCoach tells whether the user acts as the student's coach on the day of now: her coach or that coach's deputy of the
// day (authz.Relations.CoachOf).
func asCoach(ctx context.Context, db people.Querier, now time.Time, student, user string) (bool, error) {
	return asCoachAt(ctx, db, catalog.Day(now), now, student, user)
}

// asCoachAt is asCoach for the enrolment of another day (the end of the school year in the summer, catalog.SchoolDay); a deputy acts only
// during her own period, so she is asked for now.
func asCoachAt(ctx context.Context, db people.Querier, day, now time.Time, student, user string) (bool, error) {
	if !isUUID(student) || !isUUID(user) {
		return false, nil
	}
	r, err := people.CoachRelationsAt(ctx, db, day, catalog.Day(now), user, student)
	return err == nil && r.CoachOf(student), err
}

// coacheeIDs lists the students the user acts as coach for on the day of now (authz.Relations.CoachOf), for the lists that
// show a coach her to-dos.
func coacheeIDs(ctx context.Context, db people.Querier, now time.Time, user string) ([]string, error) {
	return coacheeIDsAt(ctx, db, catalog.Day(now), now, user)
}

// coacheeIDsAt is coacheeIDs for the enrolments of another day (asCoachAt).
func coacheeIDsAt(ctx context.Context, db people.Querier, day, now time.Time, user string) ([]string, error) {
	r, err := people.CoachRelationsAt(ctx, db, day, catalog.Day(now), user)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(r.Coachees))
	for id := range r.Coachees {
		if r.CoachOf(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// deputyOf is the deputy of the coach on the day of now, "" for none.
func deputyOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, now time.Time, coach string) (string, error) {
	if coach == "" {
		return "", nil
	}
	rows, err := db.Query(ctx, `SELECT deputy_user_id::text FROM coach_deputies WHERE coach_user_id = $1::uuid AND period @> $2::date`,
		coach, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// actsAsCoachSQL is the condition that the user acted as the coach on a past day, for the label of who decided an
// enrolment (not a right; rights ask asCoach or coacheeIDs): coach, user and day are SQL expressions (a uuid, a uuid, a date).
func actsAsCoachSQL(coach, user, day string) string {
	return `coalesce(acts_as_coach(` + coach + `, ` + user + `, ` + day + `), false)`
}

// deputyForSQL is the name of the coach the user stands in for on the day when she is not the coach herself, else ”.
func deputyForSQL(coach, user, day string) string {
	return `coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u JOIN coach_deputies d ON d.coach_user_id = u.user_id
	        WHERE u.user_id = ` + coach + ` AND d.deputy_user_id = ` + user + ` AND d.period @> ` + day + `), '')`
}
