package plans

// The warnings of a coaching appointment (REQ-CUST-ACAD-054, ADR-23): outside the windows *Coaching wählbar*, over the grid's
// maximum per week and overlapping an enrolment, an offering of the coach or another appointment. Never a refusal: the coach
// (her deputy) or the school admin saves over them with a reason.

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The codes of the warnings.
const (
	WarnCoachingWindow  = "COACHING_WINDOW_NOT_ALLOWED"
	WarnCoachingMax     = "COACHING_MAX_REACHED"
	WarnCoachingOverlap = "COACHING_OVERLAP"
	// WarnCoachingNoDay is an appointment none of whose days lies outside the school holidays.
	WarnCoachingNoDay = "COACHING_NO_DAY"
)

// gridCoaching are the coaching settings of one grid.
type gridCoaching struct {
	enabled, notify bool
	max             int
	// marked are the windows *Coaching wählbar* of the grid.
	marked []string
}

// coachingOf reads the settings of a grid: a grid without a row has appointments off.
func coachingOf(ctx context.Context, db querier, grid string) (gridCoaching, error) {
	g := gridCoaching{notify: true}
	err := db.QueryRow(ctx, `
		SELECT coalesce(s.enabled, false), coalesce(s.notify_guardians, true), coalesce(s.max_per_week, 0)
		FROM time_grids t LEFT JOIN coaching_grid_settings s ON s.grid_id = t.time_grid_id WHERE t.time_grid_id = $1::uuid`, grid).
		Scan(&g.enabled, &g.notify, &g.max)
	if err != nil {
		return g, err
	}
	rows, err := db.Query(ctx, `
		SELECT c.window_id::text FROM coaching_windows c JOIN time_windows w ON w.time_window_id = c.window_id
		WHERE w.grid_id = $1::uuid AND w.kind = 'MODULE'`, grid)
	if err != nil {
		return g, err
	}
	g.marked, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return g, err
}

// slot is something an appointment overlaps: an enrolment (offering set), an offering the coach teaches (student empty) or another
// appointment (offering empty, title *Coaching*).
type slot struct {
	student, name, title, offering string
	weekday                        int
	starts, ends                   string
}

// overlapsOf lists what the appointment overlaps for the given students (their enrolments that are CONFIRMED, PENDING or
// REQUESTED, and their other appointments), with coachToo also the offerings its coach teaches. Overlap
// is in real intervals on a day both take place on; touching times do not overlap. Only the days from the given one on count: the
// offerings are read with the times of today's grid, which say nothing about a day that is over.
func (c *CoachingService) overlapsOf(ctx context.Context, db querier, a *appt, students []string, coachToo bool, off []span, from time.Time) ([]slot, error) {
	mine := slices.DeleteFunc(a.days(off), func(d time.Time) bool { return d.Before(from) })
	var out []slot
	if len(mine) == 0 {
		return nil, nil
	}
	times := `coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), '')`
	joins := `
		JOIN modules m ON m.module_id = o.module_id JOIN epochs e ON e.epoch_id = o.epoch_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window`
	type row struct {
		student, name, offering, title, starts, ends string
		epoch                                        span
	}
	collect := func(rows pgx.Rows, err error) ([]row, error) {
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) {
			err = r.Scan(&x.student, &x.name, &x.offering, &x.title, &x.epoch.first, &x.epoch.last, &x.starts, &x.ends)
			return
		})
	}
	items, err := collect(db.Query(ctx, `
		SELECT pl.student_id::text, st.first_name || ' ' || st.last_name, o.offering_id::text, m.title, lower(e.active_period), upper(e.active_period) - 1, `+times+`
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id`+joins+`
		WHERE pl.student_id = ANY($1::uuid[]) AND en.status IN ('CONFIRMED', 'PENDING', 'REQUESTED') AND o.status = 'RELEASED' AND o.weekday = $2`,
		students, a.weekday))
	if err != nil {
		return nil, err
	}
	for _, x := range items {
		if timesOverlap(a.starts, a.ends, x.starts, x.ends) && slices.ContainsFunc(mine, func(d time.Time) bool { return !d.Before(x.epoch.first) && !d.After(x.epoch.last) }) {
			out = append(out, slot{student: x.student, name: x.name, title: x.title, offering: x.offering, weekday: a.weekday, starts: x.starts, ends: x.ends})
		}
	}
	if coachToo {
		items, err = collect(db.Query(ctx, `
			SELECT '', '', o.offering_id::text, m.title, lower(e.active_period), upper(e.active_period) - 1, `+times+`
			FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id`+joins+`
			WHERE t.user_id = $1::uuid AND o.status = 'RELEASED' AND o.weekday = $2`, a.coach, a.weekday))
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			if timesOverlap(a.starts, a.ends, x.starts, x.ends) && slices.ContainsFunc(mine, func(d time.Time) bool { return !d.Before(x.epoch.first) && !d.After(x.epoch.last) }) {
				out = append(out, slot{title: x.title, weekday: a.weekday, starts: x.starts, ends: x.ends})
			}
		}
	}
	others, err := loadAppts(ctx, db, `a.weekday = $1 AND a.appointment_id::text <> $2
		AND EXISTS (SELECT 1 FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id AND s.student_id = ANY($3::uuid[]))`,
		false, a.weekday, a.id, students)
	if err != nil {
		return nil, err
	}
	for _, o := range others {
		if !timesOverlap(a.starts, a.ends, o.starts, o.ends) || !share(mine, o.days(off)) {
			continue
		}
		for i, s := range o.students {
			if slices.Contains(students, s) {
				out = append(out, slot{student: s, name: o.names[i], title: "Coaching", weekday: a.weekday, starts: o.starts, ends: o.ends})
			}
		}
	}
	return out, nil
}

// warningsOf lists the warnings of the appointment a for its students (names by ID): the window, the maximum and the overlaps.
func (c *CoachingService) warningsOf(ctx context.Context, db querier, a *appt, g gridCoaching, names map[string]string, off []span) ([]*epochsv1.CoachingWarning, error) {
	var out []*epochsv1.CoachingWarning
	if len(a.days(off)) == 0 {
		out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingNoDay, Weekday: int32(a.weekday), StartsAt: a.starts, EndsAt: a.ends})
	}
	if len(g.marked) > 0 && (a.window == "" || !slices.Contains(g.marked, a.window)) {
		out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingWindow, Weekday: int32(a.weekday), StartsAt: a.starts, EndsAt: a.ends})
	}
	if g.max > 0 {
		mine := weekCounts(a.days(off))
		for _, s := range a.students {
			others, err := loadAppts(ctx, db, `a.appointment_id::text <> $1 AND EXISTS (SELECT 1 FROM coaching_appointment_students x
				WHERE x.appointment_id = a.appointment_id AND x.student_id = $2::uuid)`, false, a.id, s)
			if err != nil {
				return nil, err
			}
			total := map[time.Time]int{}
			for _, o := range others {
				for w, n := range weekCounts(o.days(off)) {
					total[w] += n
				}
			}
			weeks := make([]time.Time, 0, len(mine))
			for w := range mine {
				weeks = append(weeks, w)
			}
			slices.SortFunc(weeks, time.Time.Compare)
			for _, w := range weeks {
				if total[w]+mine[w] > g.max {
					out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingMax, StudentId: s, StudentName: names[s], Week: catalog.DateProto(w),
						Count: int32(total[w] + mine[w]), Max: int32(g.max)})
					break
				}
			}
		}
	}
	found, err := c.overlapsOf(ctx, db, a, a.students, true, off, time.Time{})
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingOverlap, StudentId: f.student, StudentName: f.name, Title: f.title,
			Weekday: int32(f.weekday), StartsAt: f.starts, EndsAt: f.ends})
	}
	return out, nil
}

// weekCounts counts days by the Monday of their week.
func weekCounts(days []time.Time) map[time.Time]int {
	out := map[time.Time]int{}
	for _, d := range days {
		out[d.AddDate(0, 0, -((int(d.Weekday())+6)%7))]++
	}
	return out
}
