package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// A coach's deputy (slice 2D.19; REQ-CUST-GOV-030; UJ-16.S35, E29): from the first to the last day of her period the
// deputy holds every right of the coach on the coach's coachees of the day (PROFILES §3, the cells *own coachees*). The
// core keeps the appointments (coach_deputies) and the rule (the SQL function acts_as_coach); every check here asks it
// with the day of the injected clock, so the period starts and ends without a job.

// asCoach tells whether the user acts as the student's coach on the day of now: her coach (catalog.CoachSQL) or that
// coach's deputy of the day.
func asCoach(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, student, user string) (bool, error) {
	if !isUUID(student) || !isUUID(user) {
		return false, nil
	}
	var ok bool
	err := db.QueryRow(ctx, `SELECT coalesce(acts_as_coach(`+catalog.CoachSQL("$1::uuid", "$2::date")+`, $3::uuid, $2::date), false)`,
		student, catalog.Day(now).Format(time.DateOnly), user).Scan(&ok)
	return ok, err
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

// actsAsCoachSQL is the condition that the user acts as the coach on the day, for the lists: coach, user and day are SQL
// expressions (a uuid, a uuid, a date).
func actsAsCoachSQL(coach, user, day string) string {
	return `coalesce(acts_as_coach(` + coach + `, ` + user + `, ` + day + `), false)`
}

// deputyForSQL is the name of the coach the user stands in for on the day when she is not the coach herself, else ”.
func deputyForSQL(coach, user, day string) string {
	return `coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u JOIN coach_deputies d ON d.coach_user_id = u.user_id
	        WHERE u.user_id = ` + coach + ` AND d.deputy_user_id = ` + user + ` AND d.period @> ` + day + `), '')`
}
