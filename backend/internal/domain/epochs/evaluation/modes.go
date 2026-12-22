package evaluation

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// How the modules of a level's students are evaluated (slice 2F.12; REQ-CUST-ACAD-051): a level without a row has completion sheets.
const (
	ModeSheet    = "COMPLETION_SHEET"
	ModeFeedback = "FEEDBACK"
	// ModeYearReport is the feedback plus the year summary that the *Jahresbericht* prints (REQ-CUST-ACAD-052).
	ModeYearReport = "FEEDBACK_YEAR_REPORT"
)

// Modes is the evaluation of students in an epoch by their ID; a student who is missing has completion sheets.
type Modes map[string]string

// Of is the evaluation of a student.
func (m Modes) Of(student string) string {
	if mode, ok := m[student]; ok {
		return mode
	}
	return ModeSheet
}

// Feedback tells whether the student gets an offering feedback instead of a completion sheet.
func (m Modes) Feedback(student string) bool { return m.Of(student) != ModeSheet }

// ModesIn reads the evaluation of students in an epoch: that of the level each has in the epoch (student_level_in_epoch), on today while
// the epoch runs, else on its nearest day. The setting is read when it is used, so a change holds for every epoch at once.
func ModesIn(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, students ...string) (Modes, error) {
	return modesOn(ctx, db, e.First, e.First, DayIn(e, now), catalog.Day(now), students...)
}

// DayIn is the day of an epoch whose classes and levels its lists show: today while it runs, else its nearest day.
func DayIn(e catalog.Epoch, now time.Time) time.Time {
	return within(catalog.Day(now), e.First, e.Last)
}

// within is the day nearest to `day` from first to last.
func within(day, first, last time.Time) time.Time {
	switch {
	case day.Before(first):
		return first
	case day.After(last):
		return last
	}
	return day
}

// levelDays are the students $1 with the day and the since of student_level_id (0162) that give the level of each in the stretch from $2 to
// the day $4, begun on $3, with today $5: as student_level_in_epoch (0163) for one who is enrolled on that day; one who left before it keeps
// the last level she had in the stretch, and one who was never there has that of today.
const levelDays = `
		FROM (SELECT DISTINCT unnest($1::uuid[]) AS id) x
		CROSS JOIN LATERAL (
		    SELECT CASE WHEN r.inside THEN least($4::date, upper(se.active_period) - 1) ELSE $5::date END AS day,
		           CASE WHEN r.inside THEN $3::date ELSE $5::date END AS since
		    FROM student_enrollments se CROSS JOIN LATERAL (SELECT se.active_period && daterange($2::date, $4::date, '[]') AS inside) r
		    WHERE se.student_id = x.id AND (r.inside OR se.active_period @> $5::date)
		    ORDER BY r.inside DESC, lower(se.active_period) DESC LIMIT 1) en`

// LevelsIn reads the level each of the students has in an epoch, by student ("" when no level holds her grade), by the rule of ModesIn: an
// epoch keeps the level it began with, so a level set by hand later never changes an epoch that is over.
func LevelsIn(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, students []string) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT x.id::text, coalesce(student_level_id(x.id, en.day, en.since)::text, '') `+levelDays,
		students, dayText(e.First), dayText(e.First), dayText(DayIn(e, now)), dayText(catalog.Day(now)))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var id, level string
	_, err = pgx.ForEachRow(rows, []any{&id, &level}, func() error { out[id] = level; return nil })
	return out, err
}

// modesOn reads the evaluation of students on a day, in one query. A student who is not enrolled that day has that of her last level in the
// stretch from first to the day (she left before its end), else that of her level of today. Her level is the one the school settings
// and its change by hand give (student_level_id): one by hand counts when it held on the day since, so an epoch keeps the level it began with.
func modesOn(ctx context.Context, db catalog.DB, first, since, day, today time.Time, students ...string) (Modes, error) {
	rows, err := db.Query(ctx, `
		SELECT x.id::text, ev.mode `+levelDays+`
		JOIN level_evaluations ev ON ev.level_id = student_level_id(x.id, en.day, en.since)`,
		students, dayText(first), dayText(since), dayText(day), dayText(today))
	if err != nil {
		return nil, err
	}
	out := Modes{}
	var id, mode string
	_, err = pgx.ForEachRow(rows, []any{&id, &mode}, func() error {
		out[id] = mode
		return nil
	})
	return out, err
}
