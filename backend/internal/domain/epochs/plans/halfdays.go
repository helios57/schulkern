package plans

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The half-days a student attends beside her epoch plan (milestone 5B; REQ-CUST-ACAD-008, ADR-24, ADR-27): core's Presence tells
// them, and a block of the plan outside them is a hint, never a stop. The other way round, a change of the half-days names the modules
// that lie outside the new ones, and the epochs tell on which day one starts. Without a feature that keeps half-days there is no hint.

// block is something of a plan with a fixed time.
type block struct {
	title, starts, ends string
	weekday             int
	// from and to are the epoch it belongs to, to exclusive.
	from, to time.Time
}

// text is "Sport: Ballspiele (Mo 13:30–15:45)".
func (b block) text(l i18n.Locale) string {
	return b.title + " (" + i18n.T(l, exportDays[b.weekday-1], nil) + " " + b.starts + "–" + b.ends + ")"
}

var exportDays = [...]i18n.Key{i18n.ExportDay1, i18n.ExportDay2, i18n.ExportDay3, i18n.ExportDay4, i18n.ExportDay5}

// blocksOf reads the active enrolments and the approved self modules with a time of a student's plans in the epochs that overlap
// [from, to).
func blocksOf(ctx context.Context, db halfdays.Querier, student string, from, to time.Time) ([]block, error) {
	rows, err := db.Query(ctx, `
		WITH e AS (SELECT epoch_id, lower(active_period) AS f, upper(active_period) AS t FROM epochs WHERE active_period && daterange($2::date, $3::date))
		SELECT m.title, o.weekday, to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), e.f, e.t
		FROM e JOIN epoch_plans pl ON pl.epoch_id = e.epoch_id AND pl.student_id = $1::uuid
		JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE o.weekday IS NOT NULL AND coalesce(o.starts_at, fw.starts_at) IS NOT NULL
		UNION ALL
		SELECT sm.title, sm.weekday, to_char(tw.starts_at, 'HH24:MI'), to_char(tw.ends_at, 'HH24:MI'), e.f, e.t
		FROM e JOIN self_modules sm ON sm.epoch_id = e.epoch_id AND sm.student_id = $1::uuid AND sm.state = 'APPROVED'
		JOIN time_windows tw ON tw.weekday = sm.weekday AND tw.grid_id = sm.grid_id AND tw.position = sm.window_position
		ORDER BY 5, 2, 3, 1`, student, from.Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (b block, err error) {
		err = r.Scan(&b.title, &b.weekday, &b.starts, &b.ends, &b.from, &b.to)
		return b, err
	})
}

// missed are the half-days of a weekday's block that the periods leave out on some day of [from, to) that is such a weekday and no school
// holiday (off): nobody misses a module on a day without school.
func missed(b block, parts settings.Parts, from, to time.Time, periods []halfdays.Period, off []span) halfdays.Mask {
	var out halfdays.Mask
	for _, p := range periods {
		first, end := p.From, p.To
		if first.Before(from) {
			first = from
		}
		if end.After(to) {
			end = to
		}
		for day := first.AddDate(0, 0, (b.weekday-int(first.Weekday())+7)%7); day.Before(end); day = day.AddDate(0, 0, 7) {
			if !slices.ContainsFunc(off, func(s span) bool { return !day.Before(s.first) && !day.After(s.last) }) {
				out |= p.Misses(b.weekday, b.starts, b.ends, parts.Noon, parts.From, parts.Until)
				break
			}
		}
	}
	return out
}

// weeksAt tells the half-days each student attends in the week of a day; every half-day where none are entered or no feature keeps them.
func (s *Service) weeksAt(ctx context.Context, day time.Time, students []string) (func(student string) halfdays.Period, error) {
	known, err := s.halfDays.Attended(ctx, s.pool, students, day, day.AddDate(0, 0, 1))
	return func(student string) halfdays.Period {
		if periods := known[student]; len(periods) > 0 {
			return periods[0]
		}
		return halfdays.EveryHalfDay()
	}, err
}

// hintHalfDays adds to the plan the half-days it uses that the student does not attend, each with what lies there. Days before today
// count only in an epoch that is over.
func (s *Service) hintHalfDays(ctx context.Context, db halfdays.Querier, now time.Time, userID string, plan *epochsv1.Plan, e catalog.Epoch) error {
	from, to := e.First, e.Last.AddDate(0, 0, 1)
	if today := catalog.Day(now); today.After(from) && today.Before(to) {
		from = today
	}
	known, err := s.halfDays.Attended(ctx, db, []string{plan.StudentId}, from, to)
	if err != nil || len(known[plan.StudentId]) == 0 {
		return err
	}
	blocks, err := blocksOf(ctx, db, plan.StudentId, e.First, to)
	if err != nil {
		return err
	}
	off, err := holidays(ctx, db)
	if err != nil {
		return err
	}
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return err
	}
	var tag string
	if err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, userID).Scan(&tag); err != nil {
		return err
	}
	l := i18n.Parse(tag)
	at := map[halfdays.HalfDay][]string{}
	var all halfdays.Mask
	for _, b := range blocks {
		gone := missed(b, parts, from, to, known[plan.StudentId], off)
		all |= gone
		for _, d := range gone.Days() {
			at[d] = append(at[d], b.text(l))
		}
	}
	for _, d := range all.Days() {
		plan.OutsideHalfDays = append(plan.OutsideHalfDays, &epochsv1.OutsideHalfDay{Weekday: int32(d.Weekday), Afternoon: d.Afternoon, Blocks: at[d]})
	}
	return nil
}

// answer is the plan as an RPC that changed it answers: the page shows this plan at once, so it has the same hint as a plan that is read.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, now time.Time, userID, student, epochID string) (*epochsv1.Plan, error) {
	plan, err := planOf(ctx, tx, now, student, epochID)
	if err != nil {
		return nil, err
	}
	e, err := catalog.Find(ctx, tx, epochID)
	if err != nil {
		return nil, err
	}
	return plan, s.hintHalfDays(ctx, tx, now, userID, plan, e)
}

// HalfDays is what the feature tells about a change of the half-days (halfdays.Effects) and about the epochs (halfdays.Terms).
type HalfDays struct{}

// HalfDayEffects names the modules that lie outside the new half-days from the first day of the change on; one line for a student
// who has modules with a time, none for anyone else.
func (HalfDays) HalfDayEffects(ctx context.Context, db halfdays.Querier, _ time.Time, c halfdays.Change) ([]halfdays.Effect, error) {
	blocks, err := blocksOf(ctx, db, c.StudentID, c.From(), c.To())
	if err != nil || len(blocks) == 0 {
		return nil, err
	}
	off, err := holidays(ctx, db)
	if err != nil {
		return nil, err
	}
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return nil, err
	}
	var outside []string
	after := make([]halfdays.Period, len(c.Weeks))
	for i, w := range c.Weeks {
		after[i] = halfdays.Period{From: w.From, To: w.To, Attends: w.After, Added: w.AfterMiddays}
	}
	for _, b := range blocks {
		from := b.from
		if from.Before(c.From()) {
			from = c.From()
		}
		if name := b.text(c.Locale); missed(b, parts, from, b.to, after, off) != 0 && !slices.Contains(outside, name) {
			outside = append(outside, name)
		}
	}
	line := i18n.HalfDaysModulesInside
	switch len(outside) {
	case 0:
	case 1:
		line = i18n.HalfDaysModuleOutside
	default:
		line = i18n.HalfDaysModulesOutside
	}
	return []halfdays.Effect{{Kind: halfdays.EffectModules, Title: i18n.T(c.Locale, i18n.HalfDaysModules, nil),
		Text: i18n.T(c.Locale, line, map[string]string{"modules": strings.Join(outside, ", ")})}}, nil
}

// Epochs are those of the released school years that touch the days from first to last.
func (HalfDays) Epochs(ctx context.Context, db halfdays.Querier, first, last time.Time) ([]halfdays.Epoch, error) {
	rows, err := db.Query(ctx, `SELECT epoch_id::text, number::int, lower(active_period), upper(active_period) - 1 FROM epochs
		WHERE active_period && daterange($1::date, $2::date, '[]') AND year_released(academic_year_id) ORDER BY lower(active_period), epoch_id`, first.Format(time.DateOnly), last.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[halfdays.Epoch])
}

// NextEpochStart is the first day on or after day on which an epoch of a released year starts, for the staff also of the one in
// preparation: families are told of the day.
func (HalfDays) NextEpochStart(ctx context.Context, db halfdays.Querier, day time.Time) (time.Time, bool, error) {
	var start time.Time
	err := db.QueryRow(ctx, `SELECT lower(active_period) FROM epochs WHERE lower(active_period) >= $1::date AND ($2 OR year_released(academic_year_id)) ORDER BY 1 LIMIT 1`, day.Format(time.DateOnly), catalog.StaffReads(ctx)).Scan(&start)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return start, err == nil, err
}
