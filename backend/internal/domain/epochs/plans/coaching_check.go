package plans

// The warnings of a coaching appointment (REQ-CUST-ACAD-054, ADR-23): outside the windows *Coaching wählbar*, over the grid's
// maximum per week and overlapping an enrolment, an offering of the coach or another appointment. Never a refusal: the coach
// (her deputy) or the school admin saves over them with a reason.

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/settings"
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
	// WarnCoachingNotPresent is a hint: the student attends no half-day around the time.
	WarnCoachingNotPresent = "COACHING_NOT_PRESENT"
)

// gridCoaching are the coaching settings of one grid.
type gridCoaching struct {
	enabled, notify bool
	max             int
	// marked are the windows *Coaching wählbar* of the grid.
	marked []string
	// own are the coaching windows beside the grid's (an appointment in one has its own time).
	own    []*epochsv1.OwnCoachingWindow
	colour int32
}

// takes tells whether the appointment lies in a coaching window: a marked one of the grid, or within one beside it. A grid without any takes it
// everywhere.
func (g gridCoaching) takes(a *appt) bool {
	if len(g.marked)+len(g.own) == 0 {
		return true
	}
	if a.window != "" {
		return slices.Contains(g.marked, a.window)
	}
	return slices.ContainsFunc(g.own, func(w *epochsv1.OwnCoachingWindow) bool {
		return int(w.Weekday) == a.weekday && w.StartsAt <= a.starts && a.ends <= w.EndsAt
	})
}

// coachingOf reads the settings of a grid: a grid without a row has appointments off.
func coachingOf(ctx context.Context, db querier, grid string) (gridCoaching, error) {
	list, err := catalog.CoachingOf(ctx, db, grid)
	if err != nil {
		return gridCoaching{}, err
	}
	if len(list) == 0 {
		return gridCoaching{}, pgx.ErrNoRows
	}
	s := list[0]
	return gridCoaching{enabled: s.Enabled, notify: s.NotifyGuardians, max: int(s.MaxPerWeek), marked: s.WindowIds, own: s.OwnWindows, colour: s.Colour}, nil
}

// slot is something an appointment overlaps: an enrolment (offering set), an offering the coach teaches (student empty) or another
// appointment (offering empty, title *Coaching*).
type slot struct {
	student, name, title, offering string
	weekday                        int
	starts, ends                   string
	// epoch is the number of the offering's epoch, and days are those both take place on.
	epoch int
	days  []time.Time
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
		number                                       int
		epoch                                        span
	}
	collect := func(rows pgx.Rows, err error) ([]row, error) {
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) {
			err = r.Scan(&x.student, &x.name, &x.offering, &x.title, &x.number, &x.epoch.first, &x.epoch.last, &x.starts, &x.ends)
			return
		})
	}
	items, err := collect(db.Query(ctx, `
		SELECT pl.student_id::text, st.first_name || ' ' || st.last_name, o.offering_id::text, m.title, e.number, lower(e.active_period), upper(e.active_period) - 1, `+times+`
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id`+joins+`
		WHERE pl.student_id = ANY($1::uuid[]) AND en.status IN ('CONFIRMED', 'PENDING', 'REQUESTED') AND o.status = 'RELEASED' AND o.weekday = $2`,
		students, a.weekday))
	if err != nil {
		return nil, err
	}
	for _, x := range items {
		if both := within(mine, x.epoch); len(both) > 0 && timesOverlap(a.starts, a.ends, x.starts, x.ends) {
			out = append(out, slot{student: x.student, name: x.name, title: x.title, offering: x.offering, weekday: a.weekday, starts: x.starts, ends: x.ends,
				epoch: x.number, days: both})
		}
	}
	if coachToo {
		items, err = collect(db.Query(ctx, `
			SELECT '', '', o.offering_id::text, m.title, e.number, lower(e.active_period), upper(e.active_period) - 1, `+times+`
			FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id`+joins+`
			WHERE t.user_id = $1::uuid AND o.status = 'RELEASED' AND o.weekday = $2`, a.coach, a.weekday))
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			if both := within(mine, x.epoch); len(both) > 0 && timesOverlap(a.starts, a.ends, x.starts, x.ends) {
				out = append(out, slot{title: x.title, weekday: a.weekday, starts: x.starts, ends: x.ends, epoch: x.number, days: both})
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
		theirs := o.days(off)
		both := slices.DeleteFunc(slices.Clone(mine), func(d time.Time) bool { return !slices.ContainsFunc(theirs, d.Equal) })
		if !timesOverlap(a.starts, a.ends, o.starts, o.ends) || len(both) == 0 {
			continue
		}
		for i, s := range o.students {
			if slices.Contains(students, s) {
				out = append(out, slot{student: s, name: o.names[i], title: "Coaching", weekday: a.weekday, starts: o.starts, ends: o.ends, days: both})
			}
		}
	}
	return out, nil
}

// warningsOf lists the warnings of the appointment a for its students (names by ID): the window, the maximum and the overlaps, and the hints:
// what the coach teaches at that time, which is hers to settle, and who is not at the school then.
func (c *CoachingService) warningsOf(ctx context.Context, db querier, a *appt, g gridCoaching, names map[string]string, off []span) ([]*epochsv1.CoachingWarning, error) {
	var out []*epochsv1.CoachingWarning
	if len(a.days(off)) == 0 {
		out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingNoDay, Weekday: int32(a.weekday), StartsAt: a.starts, EndsAt: a.ends})
	}
	if !g.takes(a) {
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
	// The epoch the appointment begins in needs no name; one of the others does.
	begins := 0
	if len(found) > 0 {
		if err := db.QueryRow(ctx, `SELECT coalesce((SELECT number FROM epochs WHERE upper(active_period) > $1::date ORDER BY lower(active_period) LIMIT 1), 0)`,
			a.first.Format(time.DateOnly)).Scan(&begins); err != nil {
			return nil, err
		}
	}
	for _, f := range found {
		w := &epochsv1.CoachingWarning{Code: WarnCoachingOverlap, StudentId: f.student, StudentName: f.name, Title: f.title,
			Weekday: int32(f.weekday), StartsAt: f.starts, EndsAt: f.ends, Hint: f.student == ""}
		if f.epoch != begins {
			w.EpochNumber = int32(f.epoch)
		}
		out = append(out, w)
	}
	absent, err := c.absent(ctx, db, a, off)
	if err != nil {
		return nil, err
	}
	for _, s := range absent {
		out = append(out, &epochsv1.CoachingWarning{Code: WarnCoachingNotPresent, StudentId: s, StudentName: names[s], Weekday: int32(a.weekday),
			StartsAt: a.starts, EndsAt: a.ends, Hint: true})
	}
	return out, nil
}

// absent are the students who, by the half-days core knows, are not at the school at the time of the appointment on some day of it. The school's
// *Mittag* is the border: over it a student is there who attends both, or the midday of the day. Without a feature that keeps half-days nobody is absent.
func (c *CoachingService) absent(ctx context.Context, db querier, a *appt, off []span) ([]string, error) {
	days := a.days(off)
	if len(days) == 0 {
		return nil, nil
	}
	known, err := c.s.halfDays.Attended(ctx, db, a.students, days[0], days[len(days)-1].AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range a.students {
		if slices.ContainsFunc(days, func(d time.Time) bool {
			return slices.ContainsFunc(known[s], func(p halfdays.Period) bool {
				return !d.Before(p.From) && d.Before(p.To) && p.Misses(a.weekday, a.starts, a.ends, parts.Noon, parts.From, parts.Until) != 0
			})
		}) {
			out = append(out, s)
		}
	}
	return out, nil
}

// exceptionsOf are the students a list of warnings makes an exception, each with the codes about her and the reason: a warning about the
// appointment itself concerns everybody, a hint nobody.
func exceptionsOf(list []*epochsv1.CoachingWarning, students []string, reason string) map[string]exception {
	out := map[string]exception{}
	for _, w := range list {
		for _, s := range students {
			if !w.Hint && (w.StudentId == "" || w.StudentId == s) && !slices.Contains(out[s].codes, w.Code) {
				out[s] = exception{codes: append(out[s].codes, w.Code), reason: reason}
			}
		}
	}
	return out
}

// weekCounts counts days by the Monday of their week.
func weekCounts(days []time.Time) map[time.Time]int {
	out := map[time.Time]int{}
	for _, d := range days {
		out[d.AddDate(0, 0, -((int(d.Weekday())+6)%7))]++
	}
	return out
}
