package meals

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// followYear lets the lunch follow the first and the last day of a school year (REQ-CUST-OPS-003): a subscription that began with the year begins with it,
// one for the whole year ends with it. A day of a child's own stays where it is, also outside of the new days, where there is no meal: so a day that was
// mistyped and corrected leaves nothing behind. What is billed follows for every child with a lunch on the days that came or went, and the guardians who
// keep it are told its new first or last day. While the feature is off only the subscriptions follow, and the night after it is on again bills the rest.
func followYear(ctx context.Context, tx pgx.Tx, m people.YearMove, on bool) error {
	if err := moveLunch(ctx, tx, m, on); err != nil {
		return fmt.Errorf("meals: following the school year: %w", err)
	}
	return nil
}

// holdLunches locks the lunches of several children, in the order of their IDs, and then the lines of all of them at once, in the order in which an
// export holds them.
func holdLunches(ctx context.Context, tx pgx.Tx, students []string) error {
	for _, id := range students {
		if err := lockStudent(ctx, tx, id); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM billable_lines WHERE student_id = ANY($1::uuid[]) AND kind LIKE 'meals.%' ORDER BY line_id FOR UPDATE`, students)
	return err
}

func moveLunch(ctx context.Context, tx pgx.Tx, m people.YearMove, on bool) error {
	y := yearMove{Was: Span{m.Was.From, m.Was.To.AddDate(0, 0, -1)}, Is: Span{m.Is.From, m.Is.To.AddDate(0, 0, -1)}}
	// Every command on a lunch holds the settings, so none runs until this one is done, and those that ran before are seen.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM meal_settings FOR UPDATE`); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce(min(lower(period)), '9999-12-31'::date) FROM academic_years WHERE lower(period) > $1`, y.Is.From).Scan(&y.Next); err != nil {
		return err
	}
	first, last := y.changed()
	students, err := texts(ctx, tx, `
		SELECT student_id::text FROM meal_subscriptions
		WHERE daterange(first_day, last_day, '[]') && daterange($1, $2, '[]') OR daterange(first_day, last_day, '[]') && daterange($3, $4, '[]')
		UNION SELECT student_id::text FROM meal_day_overrides WHERE extra AND (meal_date BETWEEN $1 AND $2 OR meal_date BETWEEN $3 AND $4) ORDER BY 1`,
		first.From, first.To, last.From, last.To)
	if err != nil || len(students) == 0 {
		return err
	}
	if err := holdLunches(ctx, tx, students); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT `+subscriptionColumns+` FROM meal_subscriptions WHERE student_id = ANY($1::uuid[]) ORDER BY student_id, first_day`, students)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[subscription])
	if err != nil {
		return err
	}
	lunches := map[string][]subscription{}
	for _, s := range all {
		lunches[s.StudentID] = append(lunches[s.StudentID], s)
	}
	moved := map[string][]subscription{}
	var held []string
	for _, id := range students {
		moved[id] = y.follow(lunches[id])
		if y.stands(lunches[id]) {
			held = append(held, id)
		}
	}
	if on && len(held) > 0 {
		names, err := texts(ctx, tx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY last_name, first_name LIMIT $2`, held, people.MaxYearNames)
		if err != nil {
			return err
		}
		return &people.YearHeldError{Names: names}
	}
	for _, id := range students {
		for i, s := range moved[id] {
			if old := lunches[id][i]; s.First.Equal(old.First) && (s.Last == nil || s.Last.Equal(*old.Last)) {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET first_day = $2, last_day = $3 WHERE subscription_id = $1::uuid`, s.ID, s.First, s.Last); err != nil {
				return err
			}
		}
	}
	if !on {
		return nil
	}
	r, err := readRules(ctx, tx, true)
	if err != nil {
		return err
	}
	here, err := texts(ctx, tx, `SELECT DISTINCT student_id::text FROM student_enrollments WHERE student_id = ANY($1::uuid[]) AND (upper_inf(active_period) OR upper(active_period) > $2::date)`,
		students, iso(dayOf(m.At)))
	if err != nil {
		return err
	}
	// Who is absent on a day that came or went follows with the fact of the absences (settings.CalendarEffects).
	for _, id := range students {
		if err := new(Service).settleStudent(ctx, tx, m.At, id, r, m.ActorID); err != nil {
			return err
		}
		// The page and the kitchen draw the days that came or went again, also when nothing was billed for them.
		for _, days := range []Span{first, last} {
			if !days.From.Equal(days.To) {
				if err := announce(ctx, tx, m.At, id, days.From, days.To); err != nil {
					return err
				}
			}
		}
		if !slices.Contains(here, id) {
			// The family of a child who left has nothing to plan any more.
			continue
		}
		single, err := y.singles(ctx, tx, id, r, dayOf(m.At), append(slices.Clone(lunches[id]), moved[id]...))
		if err != nil {
			return err
		}
		for _, n := range append(y.tells(lunches[id], moved[id]), single...) {
			if err := tell(ctx, tx, m.At, m.ActorID, id, n.kind, notify.Params{After: iso(n.day)}, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// yearMove is a school year whose days changed; Next is the first day of the school year after it, the end of time without one.
type yearMove struct {
	Was, Is Span
	Next    time.Time
}

// changed are the days between the two first days and between the two last ones, a single day where nothing changed.
func (y yearMove) changed() (first, last Span) {
	return Span{earlier(y.Was.From, y.Is.From), later(y.Was.From, y.Is.From)}, Span{earlier(y.Was.To, y.Is.To), later(y.Was.To, y.Is.To)}
}

// follow are the subscriptions of a child, by their first day, with the new days of the year. The end that somebody set and the subscription after it
// bound the last day. One that a shorter year left wholly outside keeps its days, and is right again as soon as the year is.
func (y yearMove) follow(list []subscription) []subscription {
	out := slices.Clone(list)
	for i, s := range list {
		first, last := s.First, s.Last
		if first.Equal(y.Was.From) {
			first = y.Is.From
			if i > 0 && list[i-1].Last != nil {
				first = later(first, list[i-1].Last.AddDate(0, 0, 1))
			}
		}
		if s.Kind == PeriodYear && !last.Before(y.Was.To) && s.First.Before(y.Next) && (s.End == nil || !s.End.Before(y.Was.To)) {
			to := y.Is.To
			if s.End != nil {
				to = earlier(to, *s.End)
			}
			if i+1 < len(list) {
				to = earlier(to, list[i+1].First.AddDate(0, 0, -1))
			}
			last = &to
		}
		if last == nil || !last.Before(first) {
			out[i].First, out[i].Last = first, last
		}
	}
	return out
}

// stands reports whether a child's lunch stands against the new days: one that is booked begins only after the new last day, or the year would begin in
// another calendar year, which is the name its lines are billed under.
func (y yearMove) stands(list []subscription) bool {
	return slices.ContainsFunc(list, func(s subscription) bool {
		if Rolling(s.Kind) || s.First.After(y.Was.To) || s.Last.Before(y.Was.From) {
			return false
		}
		return s.First.After(y.Is.To) || y.Was.From.Year() != y.Is.From.Year()
	})
}

// news is a day of which a family is told.
type news struct {
	kind string
	day  time.Time
}

// tells is what changed for a family: the first and the last day of the child's lunch in the year, or that nothing is left of it.
func (y yearMove) tells(old, now []subscription) (out []news) {
	was, had := y.within(old, old, y.Was)
	is, has := y.within(old, now, y.Is)
	if had && !has {
		return []news{{KindWithdrawn, was.From}}
	}
	if has && (!had || !is.From.Equal(was.From)) {
		out = append(out, news{KindYearFirst, is.From})
	}
	if has && !is.To.IsZero() && (!had || !is.To.Equal(was.To)) {
		out = append(out, news{KindYear, is.To})
	}
	return out
}

// singles are the coming single meals of a child that a new day of the year takes away, and those it gives back. list are her subscriptions, before and
// after: a day one of them holds is told with it.
func (y yearMove) singles(ctx context.Context, db querier, studentID string, r rules, today time.Time, list []subscription) (out []news, err error) {
	st, err := readState(ctx, db, studentID, r, today)
	if err != nil {
		return nil, err
	}
	for _, o := range st.overrides {
		_, off := st.calendar.holiday(o.Day)
		switch {
		case !o.Extra || o.off() || o.Day.Before(today) || off || !r.served(o.Site, o.Day).Has(o.Day),
			slices.ContainsFunc(list, func(s subscription) bool { return s.span(o.Day).Holds(o.Day) && s.Weekdays.Has(o.Day) }):
		case y.Was.Holds(o.Day) && !y.Is.Holds(o.Day):
			out = append(out, news{KindCancelled, o.Day})
		case !y.Was.Holds(o.Day) && st.lunch(o.Site, o.Day):
			out = append(out, news{KindAdded, o.Day})
		}
	}
	slices.SortFunc(out, func(a, b news) int { return a.day.Compare(b.day) })
	return out, nil
}

// within are the first and the last day of the lunch now within the days of the year; ok is false when there is none. A monthly or quarterly one goes on
// whatever the year does: it has no last day here (zero), and a first one only when it did not run before the year (old).
func (y yearMove) within(old, now []subscription, days Span) (out Span, ok bool) {
	for i, s := range now {
		if s.First.After(days.To) || s.Last != nil && s.Last.Before(days.From) || Rolling(s.Kind) && old[i].First.Before(y.Was.From) {
			continue
		}
		if !ok {
			out.From, ok = later(s.First, days.From), true
		}
		out.To = time.Time{}
		if !Rolling(s.Kind) {
			out.To = earlier(*s.Last, days.To)
		}
	}
	return out, ok
}

func texts(ctx context.Context, db querier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
