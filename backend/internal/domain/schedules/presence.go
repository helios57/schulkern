package schedules

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
)

// presence is the feature's answer to halfdays.Presence: the approved timetables. A day without a row is not in the answer, so
// the student attends every half-day then.
type presence struct{}

// Attended returns the timetables of the students that overlap [from, to), cut to it.
func (presence) Attended(ctx context.Context, db halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	rows, err := db.Query(ctx, `
		SELECT student_id::text, lower(valid_period * daterange($2::date, $3::date)), upper(valid_period * daterange($2::date, $3::date)), halfdays_mask::text, middays::text
		FROM student_weekly_schedules WHERE student_id = ANY($1::uuid[]) AND valid_period && daterange($2::date, $3::date)
		ORDER BY student_id, valid_period`, students, iso(from), iso(to))
	if err != nil {
		return nil, err
	}
	out := map[string][]halfdays.Period{}
	var id, mask, added string
	var p halfdays.Period
	_, err = pgx.ForEachRow(rows, []any{&id, &p.From, &p.To, &mask, &added}, func() error {
		w, err := parseWeek(mask, added)
		out[id] = append(out[id], halfdays.Period{From: p.From, To: p.To, Attends: w.mask, Added: w.added})
		return err
	})
	return out, err
}
