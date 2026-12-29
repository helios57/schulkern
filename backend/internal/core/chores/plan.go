package chores

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A list by the epoch or by the day (REQ-CUST-OPS-041 to -043). Stored is what the team has said: who has what in an epoch or on a day, and what was done
// or skipped. Who is there, what is free, what counts and what the program proposes is worked out whenever somebody reads it.

// row is an assignment for a day.
type row struct {
	id, chore, student, again string
	day                       time.Time
	skipped                   *bool
	extra, waived             bool
	// parts are those that its chore had then, when they were changed since.
	parts *settingsParts
}

// held is what a child has in an epoch; no chore: she has none.
type held struct{ id, chore string }

// plan is a list around a day.
type plan struct {
	group
	day    time.Time
	noon   string
	all    []chore // with those that were removed
	rows   []row
	terms  []halfdays.Epoch
	term   *halfdays.Epoch // the one that is shown or counted
	holds  map[string]map[string]held
	school map[time.Time]bool
	known
	names map[string]string
	first map[string]string
}

// known is who was where: what the school knows of the absences, and what the check-in has said.
type known struct {
	today time.Time
	on    func(student string, day time.Time) presence.Day
	// ticked is what the check-in says now, missed on which half-days it missed somebody.
	ticked map[string]onsite.Ticked
	missed map[string]map[time.Time]presence.Halves
}

// known reads who was where on the days.
func (s *Service) known(ctx context.Context, tx pgx.Tx, now, first, last time.Time, students []string) (k known, err error) {
	k.today = command.Today(now)
	if k.on, err = s.presence.Over(ctx, tx, first, last, students); err != nil {
		return k, err
	}
	if k.missed, err = s.onsite.Missed(ctx, tx, first, last, students); err != nil {
		return k, err
	}
	if !k.today.Before(first) && !k.today.After(last) {
		k.ticked, err = s.onsite.CheckedIn(ctx, tx, now)
	}
	return k, err
}

// day is a day of a child as it was: whoever the check-in missed was not there, also when nobody reported her absent. Of today it says so for the half-day that is
// checked in now and for the one before it.
func (k known) day(student string, day time.Time) presence.Day {
	d, missed := k.on(student, day), k.missed[student][day]
	if day.Equal(k.today) {
		missed.Afternoon = k.ticked[student] == onsite.Lacking
		missed.Morning = missed.Morning || missed.Afternoon
	}
	if missed.Morning && d.Morning.Expected() {
		d.Morning = presence.Half{Why: presence.Absent}
	}
	if missed.Afternoon && d.Afternoon.Expected() {
		d.Afternoon = presence.Half{Why: presence.Absent}
	}
	return d
}

// weekOf are Monday to Friday of the week of a day.
func weekOf(d time.Time) []time.Time {
	out := make([]time.Time, 5)
	for i := range out {
		out[i] = Monday(d).AddDate(0, 0, i)
	}
	return out
}

// epochOn is the epoch in which the day lies.
func epochOn(terms []halfdays.Epoch, day time.Time) *halfdays.Epoch {
	for i, t := range terms {
		if !day.Before(t.First) && !day.After(t.Last) {
			return &terms[i]
		}
	}
	return nil
}

// before is the epoch before one, nil for the first that is known.
func before(terms []halfdays.Epoch, t *halfdays.Epoch) *halfdays.Epoch {
	var out *halfdays.Epoch
	for i, x := range terms {
		if t != nil && x.Last.Before(t.First) && (out == nil || x.Last.After(out.Last)) {
			out = &terms[i]
		}
	}
	return out
}

// epochs are those that matter to a list: of its school year, with the last ones of the year before.
func (s *Service) epochs(ctx context.Context, tx pgx.Tx, g group) ([]halfdays.Epoch, error) {
	return s.terms.Epochs(ctx, tx, g.from.AddDate(-1, 0, 0), g.to.AddDate(0, 0, -1))
}

// readPlan reads the list around the day; without one around today or the next school day. termID chooses the epoch that is shown.
func (s *Service) readPlan(ctx context.Context, tx pgx.Tx, now time.Time, g group, day time.Time, termID string) (*plan, error) {
	p := &plan{group: g, known: known{today: command.Today(now)}, day: day, holds: map[string]map[string]held{}, school: map[time.Time]bool{}, first: map[string]string{}}
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return nil, err
	}
	p.noon = times.Noon
	if day.IsZero() {
		p.day = p.today
		days, err := presence.SchoolDays(ctx, tx, p.today, p.today.AddDate(0, 3, 0))
		if err != nil {
			return nil, err
		}
		if len(days) > 0 {
			p.day = days[0]
		}
	}
	if p.all, err = readChores(ctx, tx, g); err != nil {
		return nil, err
	}
	if p.terms, err = s.epochs(ctx, tx, g); err != nil {
		return nil, err
	}
	if p.term, err = p.chosen(termID); err != nil {
		return nil, err
	}
	week := weekOf(p.day)
	from, until := g.from, week[4]
	if from.After(week[0]) {
		from = week[0]
	}
	if t := p.term; t != nil && t.First.Before(from) {
		from = t.First
	}
	if p.today.After(until) {
		until = p.today
	}
	if err := p.readRows(ctx, tx, from, until); err != nil {
		return nil, err
	}
	days, err := presence.SchoolDays(ctx, tx, from, until)
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		p.school[d] = true
	}
	ids := make([]string, 0, len(p.first))
	for id := range p.first {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	p.known, err = s.known(ctx, tx, now, from, until, ids)
	return p, err
}

// chosen is the epoch that is asked for, else the one of the day, else the next one, else the last.
func (p *plan) chosen(id string) (*halfdays.Epoch, error) {
	if id != "" {
		for i, t := range p.terms {
			if t.ID == command.Canonical(id) {
				return &p.terms[i], nil
			}
		}
		return nil, command.Invalid("term_id")
	}
	if t := epochOn(p.terms, p.day); t != nil || len(p.terms) == 0 {
		return t, nil
	}
	if p.rules.Period == oneDay {
		return nil, nil
	}
	for i, t := range p.terms {
		if t.First.After(p.day) {
			return &p.terms[i], nil
		}
	}
	return &p.terms[len(p.terms)-1], nil
}

// readRows reads the assignments of the days and, of the children of the list, those of the epochs.
func (p *plan) readRows(ctx context.Context, tx pgx.Tx, from, until time.Time) error {
	list := slices.Clone(p.members)
	rows, err := tx.Query(ctx, `
		SELECT a.assignment_id::text, a.chore_id::text, a.student_id::text, coalesce(a.again_of::text, ''), a.day, a.skipped, a.extra, a.waived, a.parts, s.first_name, s.last_name
		FROM chore_assignments a JOIN chores ch USING (chore_id) JOIN students s USING (student_id)
		WHERE a.day BETWEEN $5::date AND $6::date AND `+where+` ORDER BY a.day, s.first_name, s.last_name, a.assignment_id`, p.args(from, until)...)
	if err != nil {
		return err
	}
	var r row
	var x people.Pupil
	if _, err := pgx.ForEachRow(rows, []any{&r.id, &r.chore, &r.student, &r.again, &r.day, &r.skipped, &r.extra, &r.waived, &r.parts, &x.FirstName, &x.LastName}, func() error {
		c := r
		if r.skipped != nil {
			c.skipped = new(*r.skipped)
		}
		if r.parts != nil {
			c.parts = new(*r.parts)
		}
		p.rows = append(p.rows, c)
		if x.ID = r.student; !slices.ContainsFunc(list, func(y people.Pupil) bool { return y.ID == x.ID }) {
			list = append(list, x)
		}
		return nil
	}); err != nil {
		return err
	}
	p.names = shortNames(list)
	for _, x := range list {
		p.first[x.ID] = x.FirstName
	}
	if len(p.terms) == 0 {
		return nil
	}
	members, terms := make([]string, len(p.members)), make([]string, len(p.terms))
	for i, x := range p.members {
		members[i] = x.ID
	}
	for i, t := range p.terms {
		terms[i] = t.ID
	}
	if rows, err = tx.Query(ctx, `
		SELECT assignment_id::text, coalesce(chore_id::text, ''), student_id::text, term_id::text FROM chore_assignments
		WHERE student_id = ANY($1::uuid[]) AND term_id = ANY($2::uuid[])`, members, terms); err != nil {
		return err
	}
	var h held
	var student, term string
	_, err = pgx.ForEachRow(rows, []any{&h.id, &h.chore, &student, &term}, func() error {
		// What she had in another list, before she came to this one, is no part of it.
		if h.chore != "" && p.chore(h.chore) == nil {
			return nil
		}
		if p.holds[term] == nil {
			p.holds[term] = map[string]held{}
		}
		p.holds[term][student] = h
		return nil
	})
	return err
}

func (p *plan) chore(id string) *chore {
	for i, c := range p.all {
		if c.id == id {
			return &p.all[i]
		}
	}
	return nil
}

// active are the chores that are in use.
func (p *plan) active() []chore {
	return slices.DeleteFunc(slices.Clone(p.all), func(c chore) bool { return c.archived })
}

// here reports whether somebody is there on a day in one of the parts of a chore; a chore without parts asks for any time of the day. Whoever is there
// for one half-day is there at midday: the school does not know better (presence.Hooks.On).
func here(d presence.Day, parts settingsParts) bool {
	am, pm := d.Morning.Expected(), d.Afternoon.Expected()
	switch {
	case parts == 0 || parts.has(settings.Midday):
		return am || pm
	}
	return am && parts.has(settings.Morning) || pm && parts.has(settings.Afternoon)
}

// there reports whether the child is there for the chore on the day: by her week, what the school knows of her absences and the check-in.
func (p *plan) there(student string, day time.Time, c *chore) bool {
	return c != nil && here(p.known.day(student, day), c.parts)
}

// was reports whether she was there for what she had.
func (p *plan) was(r row) bool {
	if r.parts != nil {
		return here(p.known.day(r.student, r.day), *r.parts)
	}
	return p.there(r.student, r.day, p.chore(r.chore))
}

// usually reports whether her week holds the chore on the day, also while she is absent.
func (p *plan) usually(student string, day time.Time, c *chore) bool {
	d := p.on(student, day)
	for _, h := range []*presence.Half{&d.Morning, &d.Afternoon} {
		if h.Why == presence.Absent || h.Why == presence.OutWithSchool {
			h.Why = presence.Expected
		}
	}
	return here(d, c.parts)
}

// counted reports whether a chore of a day counts for whoever had it: said to be done, or, without a word, over; never what was skipped, came on top of that
// or was on a day on which she was not there.
func (p *plan) counted(r row) bool {
	if r.extra || !p.was(r) {
		return false
	}
	return r.skipped != nil && !*r.skipped || r.skipped == nil && r.day.Before(p.today)
}

// span are the days over which is counted: the epoch that is shown, or between two epochs the days from the one to the other; without epochs the school year.
func (p *plan) span() (first, last time.Time) {
	if p.term != nil {
		return p.term.First, p.term.Last
	}
	first, last = p.from, p.to.AddDate(0, 0, -1)
	for _, t := range p.terms {
		if t.Last.Before(p.day) && !t.Last.Before(first) {
			first = t.Last.AddDate(0, 0, 1)
		}
		if t.First.After(p.day) && !t.First.After(last) {
			last = t.First.AddDate(0, 0, -1)
		}
	}
	return first, last
}

// counts are how often each child had which chore.
func (p *plan) counts() map[string]map[string]int32 {
	out := map[string]map[string]int32{}
	if p.rules.Checking != daily {
		return out
	}
	first, last := p.span()
	for _, r := range p.rows {
		if r.day.Before(first) || r.day.After(last) || !p.counted(r) {
			continue
		}
		if out[r.student] == nil {
			out[r.student] = map[string]int32{}
		}
		out[r.student][p.chore(r.chore).name]++
	}
	return out
}

// debt is what a skipped chore still brings: the same chore again, or the extra one on top of it.
type debt struct {
	of      row
	student string
	chore   string
	extra   bool
	day     time.Time // zero while none is known in the week that is shown
}

// debts are what the skipped chores still bring (REQ-CUST-OPS-043). A skipped chore comes again on the next day the child is there, which counts, and with it the
// extra chore of the list, which does not. When the skipped one is the extra chore itself, it comes on two days: the first counts, the second does not. What
// was confirmed for a day on which she then was not there is still open. A skipped extra comes again as an extra. No two of them fall on the same chore of the
// same day, nor on one that she has then anyway. What was skipped before the school asked for it, or before there was an extra chore, does not bring it.
func (p *plan) debts() []debt {
	if p.rules.Checking != daily {
		return nil
	}
	var extra *chore
	for i, c := range p.all {
		if c.extra && !c.archived {
			extra = &p.all[i]
		}
	}
	type place struct {
		student, chore string
		day            time.Time
	}
	taken := map[place]bool{}
	for _, r := range p.rows {
		taken[place{r.student, r.chore, r.day}] = true
	}
	// next takes the first day from today on, after another one and until the end of the week that is shown, on which there is school, the chore is held, the child is
	// there and does not have it yet.
	next := func(after time.Time, student string, c *chore) time.Time {
		d := after.AddDate(0, 0, 1)
		if d.Before(p.today) {
			d = p.today
		}
		for last := weekOf(p.day)[4]; !d.After(last); d = d.AddDate(0, 0, 1) {
			if at := (place{student, c.id, d}); p.school[d] && c.on(d) && !taken[at] && p.there(student, d, c) {
				taken[at] = true
				return d
			}
		}
		return time.Time{}
	}
	var out []debt
	for _, s := range p.rows {
		c := p.chore(s.chore)
		if s.skipped == nil || !*s.skipped || s.waived || !p.member(s.student) || !p.makesUp(s.student, s.day) || !p.was(s) {
			continue
		}
		var again, more *row
		for i, r := range p.rows {
			switch {
			case r.again != s.id || !p.was(r):
			case r.extra:
				more = &p.rows[i]
			default:
				again = &p.rows[i]
			}
		}
		if s.extra {
			if more == nil && !c.archived {
				out = append(out, debt{s, s.student, c.id, true, next(s.day, s.student, c)})
			}
			continue
		}
		day := time.Time{}
		switch {
		case again != nil:
			day = again.day
		case !c.archived:
			day = next(s.day, s.student, c)
			out = append(out, debt{s, s.student, c.id, false, day})
		default:
			day = s.day.AddDate(0, 0, 1)
		}
		if extra == nil || more != nil || extra.since != nil && s.day.Before(*extra.since) {
			continue
		}
		d := debt{s, s.student, extra.id, true, time.Time{}}
		if !day.IsZero() {
			after := day
			if extra.id != c.id {
				after = day.AddDate(0, 0, -1)
			}
			d.day = next(after, s.student, extra)
		}
		out = append(out, d)
	}
	return out
}

// doer is a child at a chore; what an own child of the reader did is left out.
func (p *plan) doer(student string, r *row, away bool) *corev1.ChoreDoer {
	d := &corev1.ChoreDoer{StudentId: student, Name: p.names[student], Away: away}
	if r != nil {
		d.AssignmentId = r.id
		if !p.own[student] {
			d.Extra, d.AgainOf = r.extra, r.again
			if r.skipped != nil && p.rules.Checking == daily && !away {
				d.State = isDone
				if *r.skipped {
					d.State = isSkippd
				}
			}
		}
	}
	return d
}

// duties are the chores of a day.
func (p *plan) duties(day time.Time, debts []debt) *corev1.ChoreDay {
	out := &corev1.ChoreDay{Day: date(day), School: p.school[day]}
	if !out.School {
		return out
	}
	byEpoch := p.rules.Period == epoch
	term := epochOn(p.terms, day)
	free := map[string]int{}
	helping := map[string]bool{}
	for i := range p.all {
		c := &p.all[i]
		d := &corev1.ChoreDuty{ChoreId: c.id}
		present, missing := 0, 0
		add := func(x *corev1.ChoreDoer) {
			if !p.hidden(x.StudentId) {
				d.Doers = append(d.Doers, x)
			}
		}
		if byEpoch && term != nil && !c.archived && c.on(day) {
			for _, x := range p.byFirst() {
				if p.holds[term.ID][x.ID].chore != c.id || !p.usually(x.ID, day, c) {
					continue
				}
				away := !p.there(x.ID, day, c)
				if away {
					missing++
				} else {
					present++
				}
				add(p.doer(x.ID, nil, away))
			}
		}
		assigned := p.holders(term, c.id)
		for j, r := range p.rows {
			// Whoever has left the school since is no part of a day after that.
			if r.chore != c.id || !r.day.Equal(day) || p.on(r.student, day).Morning.Why == presence.NotEnrolled {
				continue
			}
			away := !p.was(r)
			x := p.doer(r.student, &p.rows[j], away)
			x.StandsIn = byEpoch
			x.Owes = !p.own[r.student] && slices.ContainsFunc(debts, func(d debt) bool { return d.of.id == r.id })
			add(x)
			helping[r.student] = true
			switch {
			case away || r.extra:
			case byEpoch:
				missing--
				present++
			default:
				present++
			}
		}
		if c.archived && len(d.Doers) == 0 || !c.on(day) && len(d.Doers) == 0 {
			continue
		}
		open := 0
		switch {
		case !byEpoch:
			if open = int(c.seats) - present; c.seats == 0 && present == 0 {
				open = 1
			}
		case c.standsIn || assigned == 0:
		default:
			open = missing
			if c.seats > 0 {
				open = min(open, int(c.seats)-present)
			}
			if present == 0 {
				open = max(open, 1)
			}
		}
		d.Free = int32(max(open, 0))
		free[c.id] = int(d.Free)
		for _, x := range debts {
			if x.chore == c.id && x.day.Equal(day) && !p.own[x.student] {
				add(&corev1.ChoreDoer{StudentId: x.student, Name: p.names[x.student], AgainOf: x.of.id, Extra: x.extra, Proposed: true})
			}
		}
		out.Duties = append(out.Duties, d)
	}
	if byEpoch && term != nil && !day.Before(p.today) {
		p.proposeHelp(out, day, term, free, helping)
	}
	return out
}

// holders is how many children have the chore in the epoch.
func (p *plan) holders(t *halfdays.Epoch, chore string) int {
	n := 0
	if t != nil {
		for _, h := range p.holds[t.ID] {
			if h.chore == chore {
				n++
			}
		}
	}
	return n
}

// proposeHelp proposes who stands in: of the children whose chore it is, those who are there on a day on
// which it is held and do not help yet, first whoever helped least in the epoch.
func (p *plan) proposeHelp(out *corev1.ChoreDay, day time.Time, term *halfdays.Epoch, free map[string]int, helping map[string]bool) {
	helped := map[string]int{}
	for _, r := range p.rows {
		if !r.day.Before(term.First) && !r.day.After(term.Last) {
			helped[r.student]++
		}
	}
	var ready []string
	for _, x := range p.byFirst() {
		if c := p.chore(p.holds[term.ID][x.ID].chore); c != nil && c.standsIn && !c.archived && c.on(day) && !helping[x.ID] && !p.hidden(x.ID) {
			ready = append(ready, x.ID)
		}
	}
	slices.SortStableFunc(ready, func(a, b string) int { return cmp.Compare(helped[a], helped[b]) })
	for _, d := range out.Duties {
		c := p.chore(d.ChoreId)
		for range free[d.ChoreId] {
			i := slices.IndexFunc(ready, func(id string) bool { return p.there(id, day, c) })
			if i < 0 {
				break
			}
			d.Doers = append(d.Doers, &corev1.ChoreDoer{StudentId: ready[i], Name: p.names[ready[i]], StandsIn: true, Proposed: true})
			ready = slices.Delete(ready, i, i+1)
		}
	}
}

// byFirst are the children of the list by first name.
func (p *plan) byFirst() []people.Pupil {
	out := slices.Clone(p.members)
	slices.SortStableFunc(out, func(a, b people.Pupil) int {
		return strings.Compare(people.Sorted(a.FirstName+" "+a.LastName), people.Sorted(b.FirstName+" "+b.LastName))
	})
	return out
}

// onDay are the names of the chores that a child has on the day that is shown, in the order of the list; what is only proposed is none.
func (p *plan) onDay(student string) (names []string) {
	term := epochOn(p.terms, p.day)
	for _, c := range p.all {
		if slices.ContainsFunc(p.rows, func(r row) bool { return r.student == student && r.chore == c.id && r.day.Equal(p.day) }) ||
			p.rules.Period == epoch && term != nil && !c.archived && !c.standsIn && c.on(p.day) && p.holds[term.ID][student].chore == c.id {
			names = append(names, c.name)
		}
	}
	return names
}

// pupil is a child of the list with what the reader may know.
func (p *plan) pupil(x people.Pupil, counts map[string]int32) *corev1.ChorePupil {
	out := &corev1.ChorePupil{StudentId: x.ID, FirstName: x.FirstName, LastName: x.LastName, OwnChild: p.own[x.ID]}
	d := p.known.day(x.ID, p.day)
	am, pm := d.Morning, d.Afternoon
	switch {
	case am.Expected() || pm.Expected():
		out.Presence = corev1.ChorePresence_CHORE_PRESENCE_HERE
		if out.Comes = cmp.Or(am.From, pm.From); !am.Expected() {
			out.Comes = cmp.Or(pm.From, p.noon)
		}
		if out.Leaves = cmp.Or(pm.Until, am.Until); !pm.Expected() {
			out.Leaves = cmp.Or(am.Until, p.noon)
		}
		if p.day.Equal(p.today) {
			if p.ticked[x.ID] == onsite.Awaited {
				out.Presence = corev1.ChorePresence_CHORE_PRESENCE_OPEN
			}
		}
	case d.AwayOn(presence.Absent) != presence.None || d.AwayOn(presence.OutWithSchool) != presence.None:
		out.Presence = corev1.ChorePresence_CHORE_PRESENCE_AWAY
	default:
		out.Presence = corev1.ChorePresence_CHORE_PRESENCE_NOT_HER_DAY
	}
	if !out.OwnChild {
		for name, n := range counts {
			out.Count += n
			out.Counts = append(out.Counts, &corev1.ChoreCount{Name: name, Count: n})
		}
		slices.SortFunc(out.Counts, func(a, b *corev1.ChoreCount) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Name, b.Name))
		})
	}
	out.Today = p.onDay(x.ID)
	if t := p.term; t != nil && p.rules.Period == epoch {
		h := p.holds[t.ID][x.ID]
		out.AssignmentId, out.ChoreId = h.id, h.chore
		if b := before(p.terms, t); b != nil {
			if c := p.chore(p.holds[b.ID][x.ID].chore); c != nil {
				out.PreviousChore = c.name
			}
		}
	}
	return out
}

// uncovered are the weekdays of a chore on which, by their weeks, nobody of those who have it is there.
func (s *Service) uncovered(ctx context.Context, tx pgx.Tx, p *plan) (map[string][]int32, error) {
	out := map[string][]int32{}
	if p.term == nil || p.rules.Period != epoch {
		return out, nil
	}
	who := map[string][]string{}
	var ids []string
	for _, x := range p.members {
		if h := p.holds[p.term.ID][x.ID]; h.chore != "" {
			who[h.chore] = append(who[h.chore], x.ID)
			ids = append(ids, x.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return nil, err
	}
	at := p.today
	if at.Before(p.term.First) {
		at = p.term.First
	}
	if at.After(p.term.Last) {
		at = p.term.Last
	}
	for _, day := range weekOf(at) {
		weeks, err := s.presence.Planned(ctx, tx, day, times, ids)
		if err != nil {
			return nil, err
		}
		for i := range p.all {
			c := &p.all[i]
			if c.archived || c.standsIn || !c.on(day) || len(who[c.id]) == 0 {
				continue
			}
			if !slices.ContainsFunc(who[c.id], func(id string) bool {
				return here(presence.Day{Morning: weeks[id].Morning, Afternoon: weeks[id].Afternoon}, c.parts)
			}) {
				out[c.id] = append(out[c.id], int32(day.Weekday()))
			}
		}
	}
	return out, nil
}

func wireTerm(t halfdays.Epoch) *corev1.ChoreTerm {
	return &corev1.ChoreTerm{Id: t.ID, Number: int32(t.Number), FirstDay: date(t.First), LastDay: date(t.Last)}
}

// GetChorePlan returns a list by the epoch or by the day.
func (s *Service) GetChorePlan(ctx context.Context, req *corev1.GetChorePlanRequest) (*corev1.GetChorePlanResponse, error) {
	who, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	day, ok := command.Day(req.GetDay())
	if req.GetDay() != nil && !ok {
		return nil, command.Invalid("day")
	}
	if req.GetTermId() != "" && !command.IsUUID(req.GetTermId()) {
		return nil, command.Invalid("term_id")
	}
	out := &corev1.GetChorePlanResponse{}
	return out, s.run.Read(ctx, "reading a list", func(tx pgx.Tx, now time.Time) error {
		g, err := s.open(ctx, tx, now, who, asked{req.GetClassId(), req.GetSiteId(), req.GetLevelId()}, false)
		if err != nil {
			return err
		}
		if g.rules.Period == weeks {
			return command.Refused("period")
		}
		if req.GetDay() != nil && (day.Before(g.from) || !day.Before(g.to)) {
			return command.Invalid("day")
		}
		p, err := s.readPlan(ctx, tx, now, g, day, req.GetTermId())
		if err != nil {
			return err
		}
		uncovered, err := s.uncovered(ctx, tx, p)
		if err != nil {
			return err
		}
		out.ClassName, out.Rules, out.Editable, out.Day, out.OwnLeftOut = g.className, g.rules, g.edit, date(p.day), g.leftOut()
		for _, c := range p.active() {
			x := c.wire()
			if x.Uncovered = uncovered[c.id]; c.seats > 0 && g.rules.Period == epoch && p.term != nil {
				x.Missing = c.seats - int32(p.holders(p.term, c.id))
			}
			out.Chores = append(out.Chores, x)
		}
		for _, t := range p.terms {
			if !t.Last.Before(g.from) {
				out.Terms = append(out.Terms, wireTerm(t))
			}
		}
		if p.term != nil {
			out.TermId = p.term.ID
		}
		days := []time.Time{p.day}
		if g.rules.Period == oneDay {
			days = weekOf(p.day)
		}
		debts := p.debts()
		for _, d := range days {
			out.Days = append(out.Days, p.duties(d, debts))
		}
		counts := p.counts()
		for _, x := range p.byFirst() {
			if !g.hidden(x.ID) {
				out.Pupils = append(out.Pupils, p.pupil(x, counts[x.ID]))
			}
		}
		if g.rules.Period == oneDay {
			// Where an own child stands would tell how often she had a chore.
			slices.SortStableFunc(out.Pupils, func(a, b *corev1.ChorePupil) int {
				if a.OwnChild != b.OwnChild {
					if a.OwnChild {
						return 1
					}
					return -1
				}
				// Whoever has a chore on the day already stands behind the others with as many.
				return cmp.Or(cmp.Compare(a.Count, b.Count), cmp.Compare(min(len(a.Today), 1), min(len(b.Today), 1)))
			})
		}
		return nil
	})
}
