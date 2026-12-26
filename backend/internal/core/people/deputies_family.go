package people

import (
	"context"
	"errors"
	"fmt"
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

// familyNews compares what the family of a child knows about the deputies of its coach with who really stands in for this child (real, also on the days that
// have passed) and returns the notices and what the family knows afterwards. said is the period the coach wants told now, nil for none; coachGone says that the
// coach is not there any more, so nobody reads that she is the coach again. The family reads said, unless she knows it. What she knew of the other days stays
// without a word while somebody stands in on all of them; else she reads once what became of it: the days that are left, that it is over, or that nothing comes
// of it. known are periods without a common day that are not over.
func familyNews(today time.Time, coachName string, coachGone bool, known, real []stint, said *stint) (say []notify.Params, keep []stint) {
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
	if said != nil {
		now := *said
		same := func(k stint) bool { return k.UserID == said.UserID && k.meets(*said) }
		// Her period was moved to other days before it began: that is a change of it as well.
		moved := func(k stint) bool {
			return k.UserID == said.UserID && !k.First.Before(today) && some(k, alone) && !some(k, hers(k))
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
		said = &now
		keep = append(keep, now)
	}
	// Of somebody who comes back later the family reads the days that are over, not that all is over.
	comesBack := func(k stint) bool {
		later := func(o stint) bool { return o.UserID == k.UserID && o.First.After(k.Last) }
		return slices.ContainsFunc(rest, later) || said != nil && later(*said)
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
			parts := []stint{k}
			if said != nil && k.meets(*said) {
				before, after := k, k
				before.Last, after.First = said.First.AddDate(0, 0, -1), said.Last.AddDate(0, 0, 1)
				parts = []stint{before, after}
			}
			for _, p := range parts {
				if !p.Last.Before(p.First) && !p.Last.Before(today) {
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

// deputyNews is what changed among the deputies of a coach: known is knownOf from before, said the appointment the families are to hear of, nil for none.
type deputyNews struct {
	coach, coachName string
	coachGone        bool
	known            map[string][]stint
	said             *Deputy
}

// tell writes the notices to the families of the coachees (each with a login herself and her guardians with custody or academic view), and what they know now.
func (n deputyNews) tell(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch) error {
	if n.said == nil && len(n.known) == 0 {
		return nil
	}
	mine, err := OwnCoachees(ctx, db, today, n.coach)
	if err != nil {
		return err
	}
	mine = slices.DeleteFunc(mine, func(id string) bool { return len(n.known[id]) == 0 })
	hears := []string{}
	if n.said != nil {
		if hears, err = OwnCoachees(ctx, db, coacheesDay(today, n.said.First), n.coach); err != nil {
			return err
		}
		hears = slices.DeleteFunc(hears, func(id string) bool { return !n.said.covers(id) })
	}
	mine = append(mine, hears...)
	slices.Sort(mine)
	return n.tellFamilies(ctx, db, today, batch, slices.Compact(mine), hears)
}

// tellFamilies is tell for these children; hears are the ones who are to hear of said.
func (n deputyNews) tellFamilies(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, children, hears []string) error {
	rows, err := db.Query(ctx, deputySQL+` WHERE d.coach_user_id = $1::uuid ORDER BY d.period`, n.coach)
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	for _, id := range children {
		var real []stint
		for _, d := range all {
			if d.covers(id) {
				real = append(real, d.stint())
			}
		}
		var said *stint
		day := today
		if slices.Contains(hears, id) {
			s := n.said.stint()
			said, day = &s, coacheesDay(today, s.First)
		}
		say, keep := familyNews(today, n.coachName, n.coachGone, n.known[id], real, said)
		if err := keepKnown(ctx, db, today, all, n.coach, id, keep); err != nil {
			return err
		}
		if len(say) == 0 {
			continue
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

func (d *Deputy) stint() stint {
	return stint{UserID: d.UserID, Name: d.Name, First: d.First, Last: d.Last}
}

// tellNewCoachDeputies follows a change of the coach, which the family reads by itself: what it knew of the deputies of the coach before is over with it, and it
// hears who stands in for the new one where the families of her coachees are told, but not of somebody of leaves, who goes herself.
func tellNewCoachDeputies(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, student, before string, after coachRef, leaves ...string) error {
	if before != "" {
		if err := keepKnown(ctx, db, today, nil, before, student, nil); err != nil {
			return err
		}
	}
	if after.id == "" {
		return nil
	}
	rows, err := db.Query(ctx, deputySQL+` WHERE d.coach_user_id = $1::uuid AND upper(d.period) > $2::date AND d.tell_families ORDER BY d.period`, after.id, today.Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	for _, d := range list {
		if !d.covers(student) || slices.Contains(leaves, d.UserID) {
			continue
		}
		known, err := knownOf(ctx, db, today, after.id)
		if err != nil {
			return err
		}
		news := deputyNews{coach: after.id, coachName: after.name, known: known, said: &d}
		if err := news.tellFamilies(ctx, db, today, batch, []string{student}, []string{student}); err != nil {
			return err
		}
	}
	return nil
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

// keepKnown writes down what the family of a coachee of the coach knows from now on, each period at one of the appointments of its days.
func keepKnown(ctx context.Context, db TxDB, today time.Time, all []Deputy, coach, student string, keep []stint) error {
	if _, err := db.Exec(ctx, `DELETE FROM coach_deputy_told t USING coach_deputies d WHERE d.deputy_id = t.deputy_id AND d.coach_user_id = $1::uuid AND t.student_id = $2::uuid AND t.last_day >= $3::date`,
		coach, student, today.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("people: writing who knows of the deputy: %w", err)
	}
	for _, k := range keep {
		i := slices.IndexFunc(all, func(d Deputy) bool { return d.stint().meets(k) && !d.Last.Before(today) })
		if i < 0 {
			return errors.New("people: a family is to know of a deputy on days on which nobody stands in")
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
