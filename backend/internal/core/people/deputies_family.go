package people

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// What the families hear of the deputies of a coach (REQ-CUST-GOV-030; UJ-16.S96). familyNews alone decides it, day by day, from what a family knows and who
// really stands in; every way to change a deputy or the coach goes through it.

// stint is somebody who stands in for the coach of a child from a first to a last day.
type stint struct {
	UserID, Name string
	First, Last  time.Time
}

func (s stint) has(day time.Time) bool { return !day.Before(s.First) && !day.After(s.Last) }

func (s stint) meets(o stint) bool { return !s.Last.Before(o.First) && !o.Last.Before(s.First) }

func (s stint) period() string { return periodText(s.First, s.Last) }

// clip is the part of s within the days first to last; false when there is none.
func (s stint) clip(first, last time.Time) (stint, bool) {
	if s.First.Before(first) {
		s.First = first
	}
	if s.Last.After(last) {
		s.Last = last
	}
	return s, !s.Last.Before(s.First)
}

// cut are the parts of s outside the days of the others.
func (s stint) cut(others []stint) []stint {
	parts := []stint{s}
	for _, o := range others {
		var next []stint
		for _, p := range parts {
			if !p.meets(o) {
				next = append(next, p)
				continue
			}
			if before, ok := p.clip(p.First, o.First.AddDate(0, 0, -1)); ok {
				next = append(next, before)
			}
			if after, ok := p.clip(o.Last.AddDate(0, 0, 1), p.Last); ok {
				next = append(next, after)
			}
		}
		parts = next
	}
	return parts
}

// stay is a stretch of days on which a child is at the school: an enrolment, hers when the coach is the coach of the child then, or a gap between two school
// years, in which nobody is a coachee.
type stay struct {
	First, Last time.Time
	Hers, Gap   bool
}

// coacheeDays are the stretches of a child in their order, seen from one coach. A gap belongs to the coach before it: what a family was told of its days stays
// told, and a child who comes to the coach after it is hers from the first day of school on.
type coacheeDays []stay

// of are the parts of s on which the child is with the coach.
func (c coacheeDays) of(s stint) (out []stint) {
	hers := false
	for _, x := range c {
		if !x.Gap {
			hers = x.Hers
		}
		p, ok := s.clip(x.First, x.Last)
		if !hers || !ok {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Last.AddDate(0, 0, 1).Equal(p.First) {
			out[n-1].Last = p.Last
		} else {
			out = append(out, p)
		}
	}
	return out
}

func (c coacheeDays) all(list []stint) (out []stint) {
	for _, s := range list {
		out = append(out, c.of(s)...)
	}
	return out
}

// coached reports whether the child is a coachee on one of the days, not only in a gap.
func (c coacheeDays) coached(s stint) bool {
	return slices.ContainsFunc(c, func(x stay) bool { return x.Hers && s.meets(stint{First: x.First, Last: x.Last}) })
}

// childNews is familyNews for one child on the days on which it is with the coach: of the other days the family hears nothing, because it reads who the coach
// is, and what it knows of them is kept as it is. appointments are those that cover the child, said those of them the family is to hear of. unread says that
// nobody tells the family of the other coach: then it reads what became of those days too.
func childNews(today time.Time, coachName string, coachGone, unread bool, days coacheeDays, known, appointments, said []stint) (say []notify.Params, keep []stint) {
	mine := known
	if !unread {
		mine = days.all(known)
	}
	// In the gap alone nobody is a coachee, so only a family that was told of these days hears of them.
	tell := slices.DeleteFunc(days.all(said), func(s stint) bool {
		return s.Last.Before(today) || !days.coached(s) && !slices.ContainsFunc(mine, s.meets)
	})
	say, keep = familyNews(today, coachName, coachGone, mine, days.all(appointments), tell)
	for _, k := range known {
		keep = append(keep, k.cut(append(slices.Clone(mine), keep...))...)
	}
	slices.SortFunc(keep, func(a, b stint) int { return a.First.Compare(b.First) })
	// What was one period for the family stays one.
	var out []stint
	for _, k := range keep {
		if n := len(out); n > 0 && out[n-1].UserID == k.UserID && out[n-1].Last.AddDate(0, 0, 1).Equal(k.First) &&
			slices.ContainsFunc(known, func(w stint) bool { return w.UserID == k.UserID && w.has(out[n-1].Last) && w.has(k.First) }) {
			out[n-1].Last = k.Last
		} else if !k.Last.Before(today) {
			out = append(out, k)
		}
	}
	return say, out
}

// familyNews compares what the family of a child knows about the deputies of its coach with who really stands in for this child (real, also on the days that
// have passed) and returns the notices and what the family knows afterwards. said are the periods the coach wants told now; coachGone says that the
// coach is not there any more, so nobody reads that she is the coach again. The family reads said, unless she knows it. What she knew of the other days stays
// without a word while somebody stands in on all of them; else she reads once what became of it: the days that are left, that it is over, or that nothing comes
// of it. known are periods without a common day that are not over.
func familyNews(today time.Time, coachName string, coachGone bool, known, real, said []stint) (say []notify.Params, keep []stint) {
	who := func(day time.Time) string {
		if i := slices.IndexFunc(real, func(r stint) bool { return r.has(day) }); i >= 0 {
			return real[i].UserID
		}
		return ""
	}
	// some reports whether ok holds on a day of s from today on.
	some := func(s stint, ok func(time.Time) bool) bool {
		day := s.First
		if day.Before(today) {
			day = today
		}
		for ; !day.After(s.Last); day = day.AddDate(0, 0, 1) {
			if ok(day) {
				return true
			}
		}
		return false
	}
	alone := func(day time.Time) bool { return who(day) == "" }
	hers := func(s stint) func(time.Time) bool { return func(day time.Time) bool { return who(day) == s.UserID } }

	rest := slices.Clone(known)
	var told []stint
	for _, now := range said {
		same := func(k stint) bool { return k.UserID == now.UserID && k.meets(now) }
		// Her period was moved to other days before it began: that is a change of it as well.
		moved := func(k stint) bool {
			return k.UserID == now.UserID && !k.First.Before(today) && some(k, alone) && !some(k, hers(k))
		}
		i := slices.IndexFunc(rest, same)
		if i < 0 {
			i = slices.IndexFunc(rest, moved)
		}
		if i < 0 {
			say = append(say, notify.Params{Subject: now.Name, Message: coachName, After: now.period()})
		} else {
			was := rest[i]
			rest = slices.Delete(rest, i, i+1)
			// What she still does of the days the family knows belongs to it.
			for d := now.First.AddDate(0, 0, -1); was.has(d) && who(d) == now.UserID; d = d.AddDate(0, 0, -1) {
				now.First = d
			}
			for d := now.Last.AddDate(0, 0, 1); was.has(d) && who(d) == now.UserID; d = d.AddDate(0, 0, 1) {
				now.Last = d
			}
			if now.period() != was.period() {
				say = append(say, notify.Params{Subject: now.Name, Message: coachName, Before: was.period(), After: now.period()})
			}
		}
		rest = slices.DeleteFunc(rest, func(k stint) bool { return k.UserID == now.UserID && k.meets(now) })
		told, keep = append(told, now), append(keep, now)
	}
	// Of somebody who comes back later the family reads the days that are over, not that all is over.
	comesBack := func(k stint) bool {
		later := func(o stint) bool { return o.UserID == k.UserID && o.First.After(k.Last) }
		return slices.ContainsFunc(rest, later) || slices.ContainsFunc(told, later)
	}
	// Somebody else stood in on the days before today, and she on none.
	replaced := func(k stint) bool {
		other := false
		for day := k.First; day.Before(today); day = day.AddDate(0, 0, 1) {
			switch who(day) {
			case k.UserID:
				return false
			case "":
			default:
				other = true
			}
		}
		return other
	}
	for _, k := range rest {
		if !some(k, alone) {
			// Somebody stands in on every day; only said takes the place of what she knew.
			for _, p := range k.cut(told) {
				if !p.Last.Before(today) {
					keep = append(keep, p)
				}
			}
			continue
		}
		p := notify.Params{Subject: k.Name, Message: coachName, Before: k.period()}
		left := k.left(today, hers(k))
		switch {
		case !left.Last.Before(today):
			p.After = left.period()
			keep = append(keep, left)
		case !k.First.Before(today): // nothing comes of it
		case !coachGone && alone(today) && !comesBack(k):
			p.Before = ""
		case replaced(k): // somebody else did all of it, and nothing came of hers
		default:
			p.After = left.period()
		}
		say = append(say, p)
	}
	return say, keep
}

// left are the days of k on which she really stands in: those that go on or come next, else the last ones before today, else all before today.
func (k stint) left(today time.Time, hers func(time.Time) bool) stint {
	out := k
	out.Last = today.AddDate(0, 0, -1)
	open := false
	for day := k.First; !day.After(k.Last); day = day.AddDate(0, 0, 1) {
		switch {
		case !hers(day):
			if open && !out.Last.Before(today) {
				return out
			}
			open = false
		case open:
			out.Last = day
		default:
			out.First, out.Last, open = day, day, true
		}
	}
	return out
}

// deputyNews is what changed among the deputies of a coach: known is knownOf from before, said are the appointments the families are to hear of.
type deputyNews struct {
	coach, coachName  string
	coachGone, unread bool
	known             map[string][]stint
	said              []Deputy
}

// tell writes the notices to the families (each child with a login herself and her guardians with custody or academic view), and what they know now. It compares
// every child whose family knows something and every one that is a coachee on a day of said; with only, these children alone.
func (n deputyNews) tell(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, only ...string) error {
	if len(n.said) == 0 && len(n.known) == 0 {
		return nil
	}
	days, err := daysOf(ctx, db, today, n.coach, slices.Collect(maps.Keys(n.known)))
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, deputySQL+` WHERE d.coach_user_id = $1::uuid ORDER BY d.period`, n.coach)
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	covering := func(list []Deputy, id string) (out []stint) {
		for _, d := range list {
			if d.covers(id) {
				out = append(out, d.stint())
			}
		}
		return out
	}
	for _, id := range slices.Sorted(maps.Keys(days)) {
		if len(only) > 0 && !slices.Contains(only, id) {
			continue
		}
		known, had := n.known[id]
		say, keep := childNews(today, n.coachName, n.coachGone, n.unread, days[id], known, covering(all, id), covering(n.said, id))
		if had || len(keep) > 0 {
			if err := keepKnown(ctx, db, today, all, n.coach, id, keep); err != nil {
				return err
			}
		}
		if len(say) == 0 {
			continue
		}
		// The guardians are those of the first day it is about, or of today when that is over.
		day := today
		if about := append(slices.Clone(keep), known...); len(about) > 0 {
			day = coacheesDay(today, slices.MinFunc(about, func(a, b stint) int { return a.First.Compare(b.First) }).First)
		}
		family, _, err := familyOf(ctx, db, day, id)
		if err != nil {
			return err
		}
		var user string
		if err := db.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, id).Scan(&user); err != nil {
			return fmt.Errorf("people: reading the student: %w", err)
		}
		recipients := nonEmpty(append([]string{user}, family...)...)
		for _, p := range say {
			if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindCoachDeputyFamily, SubjectKind: notify.SubjectStudent, SubjectID: id, Params: p}, recipients...); err != nil {
				return err
			}
		}
	}
	return nil
}

// daysOf reads the days of every coachee of the coach and of the children of known, by child (attending_stays: who is at the school between two school years).
// While no later school year is released, a last enrolment that ends with its own goes on without an end: nothing else is known of the days after it.
// While a change of the coach can still be undone, the family knows of the coach before it alone, and so does this.
func daysOf(ctx context.Context, db Querier, today time.Time, coach string, known []string) (map[string]coacheeDays, error) {
	rows, err := db.Query(ctx, `
		WITH last AS (
			SELECT DISTINCT ON (e.student_id) e.student_id, upper(e.active_period) AS until,
			       upper(e.active_period) >= y.until AND NOT EXISTS (SELECT 1 FROM released_years n WHERE n.period >> r.period) AS open
			FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
			JOIN released_years r ON r.academic_year_id = c.academic_year_id JOIN attending_years() y ON y.year = c.academic_year_id
			ORDER BY e.student_id, lower(e.active_period) DESC),
		days AS (
			SELECT a.student_id, CASE WHEN l.open AND upper(a.period) = l.until THEN daterange(lower(a.period), NULL) ELSE a.period END AS period, e.student_id IS NULL AS gap,
			       CASE WHEN m.student_id IS NOT NULL AND a.period @> $2::date THEN m.before_id ELSE coalesce(e.coach_user_id, c.class_teacher_user_id) END AS coach
			FROM attending_stays($2::date) a LEFT JOIN student_enrollments e ON e.student_id = a.student_id AND e.active_period = a.period
			LEFT JOIN classes c ON c.class_id = e.class_id LEFT JOIN coach_moves m ON m.student_id = a.student_id
			LEFT JOIN last l ON l.student_id = a.student_id
			WHERE NOT (coalesce(l.open, false) AND lower(a.period) >= l.until))
		SELECT student_id::text, lower(period), least(coalesce(upper(period), 'infinity'), '2200-01-01'::date) - 1, NOT gap AND coalesce(coach = $1::uuid, false), gap
		FROM days WHERE student_id = ANY($3::uuid[]) OR student_id IN (SELECT student_id FROM days WHERE NOT gap AND coach = $1::uuid)
		ORDER BY student_id, lower(period)`, coach, today.Format(time.DateOnly), append([]string{}, known...))
	if err != nil {
		return nil, fmt.Errorf("people: reading the days of the coachees: %w", err)
	}
	out := map[string]coacheeDays{}
	var id string
	var s stay
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.First, &s.Last, &s.Hers, &s.Gap}, func() error {
		out[id] = append(out[id], s)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the days of the coachees: %w", err)
	}
	return out, nil
}

// believed is knownOf on the days on which each child is with the coach: what a change of her deputies is compared with.
func believed(ctx context.Context, db Querier, today time.Time, coach string) (map[string][]stint, error) {
	known, err := knownOf(ctx, db, today, coach)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	days, err := daysOf(ctx, db, today, coach, slices.Collect(maps.Keys(known)))
	if err != nil {
		return nil, err
	}
	for id := range known {
		known[id] = days[id].all(known[id])
	}
	return known, nil
}

func (d *Deputy) stint() stint {
	return stint{UserID: d.UserID, Name: d.Name, First: d.First, Last: d.Last}
}

// tellNewCoachDeputies follows a change of the coach, which the family reads by itself: what it knew of the deputies of the coach before is over with it on the
// days on which the child is not with her any more, and it hears who stands in for the new one on the days on which it is with her, where the families of her
// coachees are told, but not of somebody of leaves, who goes herself. The caller holds the deputies of both (holdDeputies). unread is a change nobody tells the family: then it reads what became of those days.
func tellNewCoachDeputies(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, student string, before, after coachRef, unread bool, leaves ...string) error {
	if before.id != "" {
		known, err := knownOf(ctx, db, today, before.id)
		if err != nil {
			return err
		}
		news := deputyNews{coach: before.id, coachName: before.name, coachGone: true, unread: unread, known: map[string][]stint{student: known[student]}}
		if len(known[student]) > 0 {
			if !unread {
				days, err := daysOf(ctx, db, today, before.id, []string{student})
				if err != nil {
					return err
				}
				news.known[student] = days[student].all(known[student])
			}
			if err := news.tell(ctx, db, today, batch, student); err != nil {
				return err
			}
		}
	}
	if after.id == "" {
		return nil
	}
	rows, err := db.Query(ctx, deputySQL+` WHERE d.coach_user_id = $1::uuid AND upper(d.period) > $2::date AND d.tell_families ORDER BY d.period`, after.id, today.Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	said, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	said = slices.DeleteFunc(said, func(d Deputy) bool { return !d.covers(student) || slices.Contains(leaves, d.UserID) })
	if len(said) == 0 {
		return nil
	}
	for i := range said { // before the change the child was with another coach
		if said[i].First.Before(today) {
			said[i].First = today
		}
	}
	known, err := knownOf(ctx, db, today, after.id)
	if err != nil {
		return err
	}
	return deputyNews{coach: after.id, coachName: after.name, known: map[string][]stint{student: known[student]}, said: said}.tell(ctx, db, today, batch, student)
}

// knownOf reads what the families of the coachees of a coach know about today and the days to come, by child. It is read before an appointment changes.
func knownOf(ctx context.Context, db Querier, today time.Time, coach string) (map[string][]stint, error) {
	rows, err := db.Query(ctx, `
		SELECT t.student_id::text, t.told_user_id::text, u.first_name || ' ' || u.last_name, t.first_day, t.last_day
		FROM coach_deputy_told t JOIN coach_deputies d USING (deputy_id) JOIN users u ON u.user_id = t.told_user_id
		WHERE d.coach_user_id = $1::uuid AND t.last_day >= $2::date ORDER BY t.student_id, t.first_day`, coach, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading who knows of a deputy: %w", err)
	}
	out := map[string][]stint{}
	var id string
	var s stint
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.UserID, &s.Name, &s.First, &s.Last}, func() error {
		out[id] = append(out[id], s)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading who knows of a deputy: %w", err)
	}
	return out, nil
}

// keepKnown writes down what the family of a coachee of the coach knows from now on, each period at one of the appointments of its days. Days with none are days
// on which the child is with another coach: nothing of them is left.
func keepKnown(ctx context.Context, db TxDB, today time.Time, all []Deputy, coach, student string, keep []stint) error {
	if _, err := db.Exec(ctx, `DELETE FROM coach_deputy_told t USING coach_deputies d WHERE d.deputy_id = t.deputy_id AND d.coach_user_id = $1::uuid AND t.student_id = $2::uuid AND t.last_day >= $3::date`,
		coach, student, today.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("people: writing who knows of the deputy: %w", err)
	}
	for _, k := range keep {
		i := slices.IndexFunc(all, func(d Deputy) bool { return d.stint().meets(k) && !d.Last.Before(today) })
		if i < 0 {
			continue
		}
		if _, err := db.Exec(ctx, `
			INSERT INTO coach_deputy_told (deputy_id, student_id, told_user_id, first_day, last_day) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::date, $5::date)
			ON CONFLICT (deputy_id, student_id, first_day) DO UPDATE SET told_user_id = excluded.told_user_id, last_day = excluded.last_day`,
			all[i].ID, student, k.UserID, k.First.Format(time.DateOnly), k.Last.Format(time.DateOnly)); err != nil {
			return fmt.Errorf("people: writing who knows of the deputy: %w", err)
		}
	}
	return nil
}
