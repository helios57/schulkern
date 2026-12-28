package safety

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// The list of a level at a site for a half-day, and what holds of each child on it. Who has to be on it says core/onsite.

// The results of a finished list.
const (
	resultPresent    = "PRESENT"
	resultLate       = "LATE"
	resultUnreported = "UNREPORTED"
	resultReported   = "REPORTED"
)

type rollState = safetyv1.RollCallState

const (
	rollOpen    = safetyv1.RollCallState_ROLL_CALL_STATE_OPEN
	rollHere    = safetyv1.RollCallState_ROLL_CALL_STATE_HERE
	rollMissing = safetyv1.RollCallState_ROLL_CALL_STATE_MISSING
	rollExcused = safetyv1.RollCallState_ROLL_CALL_STATE_EXCUSED
	rollAway    = safetyv1.RollCallState_ROLL_CALL_STATE_AWAY
)

// rollChild is a child of a list with everything that was said of her on the day.
type rollChild struct {
	onsite.Called
	facts
	view
	from string // since when, or from when, she should be there
	// ended: the end of the list said something of her; result is what it counts.
	ended  bool
	result string
	// open is her case that nobody has closed. later: a list of the afternoon asks for her too.
	open  *missingCase
	later bool
}

// now is what holds of her on the list.
func (l *rollList) now(c *rollChild) moment { return onList(c.facts, l.half) }

// onList is what the list of a half-day says. Nobody decides any more in the morning about what the afternoon has settled.
func onList(f facts, half settings.Part) moment {
	am, pm := replay(f)
	if half == settings.Afternoon {
		return pm
	}
	if pm.since > am.since || slices.ContainsFunc(f.words, func(w word) bool { return w.half == settings.Afternoon && w.settles() }) {
		am.had, am.lacks = nil, nil
	}
	return am
}

func (l *rollList) state(c *rollChild) rollState { return l.now(c).state(c.view) }

type rollList struct {
	id          string // "" while nobody has ticked
	day         time.Time
	half        settings.Part
	site, level place
	done        *time.Time
	doneBy      string
	look        *time.Time // when it is looked at next
	since, told *time.Time // since when somebody is reminded of a child, and the last reminder
	rule        rollRule
	children    []*rollChild
}

// missing are the children whom the end of the list makes missing at the instant for which it was read.
func (l *rollList) missing() (out []*rollChild) {
	for _, c := range l.children {
		if l.now(c).lacking(c.view) {
			out = append(out, c)
		}
	}
	return out
}

// announced is until when it was said that she would not be here: "" for a child of whom nothing was said.
func (c *rollChild) announced() string {
	switch c.Why {
	case onsite.Partly:
		return c.From
	case onsite.Between, onsite.OtherSite, onsite.OnTrip:
		return c.Until
	}
	return ""
}

// halfNow is the half-day that is checked in at a time of the day: the afternoon from the beginning of its *Übergang* on.
func halfNow(t settings.SchoolDay, at string) settings.Part {
	if from, _ := t.Window(settings.Afternoon); at >= shift(from, -t.Overlap) {
		return settings.Afternoon
	}
	return settings.Morning
}

// shift moves "HH:MM" by minutes, inside the day.
func shift(clock string, minutes int) string {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return clock
	}
	m := min(max(t.Hour()*60+t.Minute()+minutes, 0), 24*60-1)
	return time.Date(0, 1, 1, 0, m, 0, 0, time.UTC).Format("15:04")
}

// checkDay is a day with what the lists of the check-in need of it.
type checkDay struct {
	onsite.Day
	rules  rollRules
	levels []place
	// noon are the children who stay at the school over noon, later those for whom a list of the afternoon asks.
	noon, later map[string]bool
}

func (s *RollCalls) day(ctx context.Context, tx pgx.Tx, now, day time.Time) (d checkDay, err error) {
	if d.Day, err = s.onsite.On(ctx, tx, now, day); err != nil {
		return d, err
	}
	if d.rules, err = readRollRules(ctx, tx, ""); err != nil {
		return d, err
	}
	if d.levels, err = places(ctx, tx, levelList); err != nil {
		return d, err
	}
	d.later = map[string]bool{}
	for _, site := range d.sites() {
		for _, c := range d.Called(site, settings.Afternoon) {
			d.later[c.ID] = true
		}
	}
	d.noon, err = s.onsite.OverNoon(ctx, tx, d.Day)
	return d, err
}

// CheckedIn implements onsite.CheckIn: what the lists of the half-day of the instant say of each child.
func (s *RollCalls) CheckedIn(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]onsite.Ticked, error) {
	d, err := s.day(ctx, tx, now, command.Today(now))
	if err != nil {
		return nil, err
	}
	lists, err := s.everywhere(ctx, tx, now, d, halfNow(d.Times, clockOf(now)))
	if err != nil {
		return nil, err
	}
	says := map[rollState]onsite.Ticked{rollOpen: onsite.Awaited, rollHere: onsite.Arrived, rollMissing: onsite.Lacking}
	out := map[string]onsite.Ticked{}
	for _, l := range lists {
		for _, c := range l.children {
			if t := says[l.state(c)]; t > out[c.ID] {
				out[c.ID] = t
			}
		}
	}
	return out, nil
}

// Missed implements onsite.CheckIn. A finished list has counted who had not come by its end; of one that nobody finished the last word holds (replay). Who was
// missing in the morning, and of whom the afternoon says nothing, was not there then either.
func (s *RollCalls) Missed(ctx context.Context, tx pgx.Tx, first, last time.Time, students []string) (map[string]map[time.Time]presence.Halves, error) {
	type key struct {
		id  string
		day time.Time
	}
	rows, err := tx.Query(ctx, `
		SELECT student_id::text, day, half::int, result, '', NULL::timestamptz, '' FROM roll_call_results
		WHERE day BETWEEN $1::date AND $2::date AND student_id = ANY($3::uuid[]) AND result <> ''
		UNION ALL
		SELECT m.student_id::text, m.day, m.half::int, '', m.state, m.tapped_at, coalesce(m.user_id::text, '') || ' ' || m.mark_id::text FROM roll_call_marks m
		WHERE m.day BETWEEN $1::date AND $2::date AND m.student_id = ANY($3::uuid[])`, first, last, students)
	if err != nil {
		return nil, err
	}
	results, words := map[key]map[settings.Part]string{}, map[key][]word{}
	var k key
	var half settings.Part
	var result, state, by string
	var tapped *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&k.id, &k.day, &half, &result, &state, &tapped, &by}, func() error {
		if results[k] == nil {
			results[k] = map[settings.Part]string{}
		}
		if result != "" {
			results[k][half] = result
			return nil
		}
		user, mark, _ := strings.Cut(by, " ")
		words[k] = append(words[k], word{kind: wordTick, half: half, tick: tick{id: mark, userID: user, state: states[state], tapped: *tapped}})
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[string]map[time.Time]presence.Halves{}
	for k, counted := range results {
		am, pm := replay(facts{words: words[k]})
		x := presence.Halves{Morning: am.said == saidMissing, Afternoon: pm.said == saidMissing}
		if r := counted[settings.Morning]; r != "" {
			x.Morning = r == resultUnreported
		}
		if r := counted[settings.Afternoon]; r != "" {
			x.Afternoon = r == resultUnreported
		} else if pm.said == saidNothing {
			x.Afternoon = x.Morning
		}
		if x != presence.None {
			if out[k.id] == nil {
				out[k.id] = map[time.Time]presence.Halves{}
			}
			out[k.id][k.day] = x
		}
	}
	return out, nil
}

// sites are those at which a child is on the day.
func (d checkDay) sites() []string {
	var out []string
	for _, s := range d.People {
		if s.Kind == onsite.Child {
			out = append(out, s.SiteID)
			for _, x := range s.Stays {
				if x.State == onsite.Here {
					out = append(out, x.SiteID)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// listed is the level on whose list a child stands: "" for one that the school does not have.
func (d checkDay) listed(level string) string {
	if slices.ContainsFunc(d.levels, func(x place) bool { return x.ID == level }) {
		return level
	}
	return ""
}

// rolls reads the lists of a site for a half-day, by level, as they are at the instant now; level narrows it to one, nil is all.
func rolls(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, half settings.Part, site place, level *string) ([]*rollList, error) {
	if !d.School {
		return nil, nil
	}
	var out []*rollList
	of, ids := map[string]*rollChild{}, []string{}
	called := d.Called(site.ID, half)
	at := clockOf(now)
	if d.Date.Before(command.Today(now)) {
		at = "24:00"
	}
	begins, _ := d.Times.Window(half)
	for _, lv := range append(slices.Clone(d.levels), place{}) {
		if level != nil && *level != lv.ID {
			continue
		}
		l := &rollList{day: d.Date, half: half, site: site, level: lv, rule: d.rules.of(site.ID, lv.ID)}
		for _, c := range called {
			if d.listed(c.Level) == lv.ID {
				x := &rollChild{Called: c, facts: facts{noon: d.noon[c.ID]}, later: d.later[c.ID], view: view{ticking: l.rule.Ticking, excused: c.Excused, trip: c.Trip}}
				x.await, x.from, x.been = d.Awaits(c.Somebody, site.ID, half, at)
				x.back = x.await == onsite.Now && x.from > begins
				l.children, of[c.ID], ids = append(l.children, x), x, append(ids, c.ID)
			}
		}
		if len(l.children) > 0 {
			out = append(out, l)
		}
	}
	finished, err := doneOf(ctx, tx, d.Date, half, site.ID, out)
	if err != nil {
		return nil, err
	}
	for _, l := range out {
		for _, c := range l.children {
			c.done = l.done != nil
		}
	}
	heard, err := wordsOf(ctx, tx, d.Date, d.Times, ids)
	if err != nil {
		return nil, err
	}
	for id, h := range heard {
		c := of[id]
		c.words, c.doubt, c.open = h.words, h.doubt, h.open
		if x, ok := h.results[half]; ok {
			c.ended, c.result = true, x
		}
	}
	for _, id := range d.sites() {
		for _, c := range d.Called(id, settings.Morning) {
			if x := of[c.ID]; x != nil {
				x.rest = d.morning(c, id, finished, heard[c.ID], x.rest)
			}
		}
	}
	return out, nil
}

// morning is what the morning says of a child of whom nobody has said anything, on the list of a site; before is what another site says.
func (d checkDay) morning(c onsite.Called, site string, finished map[place]bool, h heard, before string) string {
	begins, _ := d.Times.Window(settings.Morning)
	level := d.listed(c.Level)
	_, ended := h.results[settings.Morning]
	switch {
	case c.Excused || c.Trip || before == heldOpen:
		return before
	case ended || finished[place{ID: site, Name: level}] || d.rules.of(site, level).Ticking || c.Why == onsite.Partly && c.From > begins:
		return heldOpen
	}
	return heldHere
}

// heard is what was said of a child on a day.
type heard struct {
	words []word
	// results are what the finished lists of the day count for her.
	results map[settings.Part]string
	// open is the case that nobody has closed, of this day before one of a day before, which is a doubt.
	open  *missingCase
	doubt bool
}

// wordsOf reads the ticks about children, the ends of their lists and what became of their cases.
func wordsOf(ctx context.Context, tx pgx.Tx, day time.Time, times settings.SchoolDay, ids []string) (map[string]heard, error) {
	out := map[string]heard{}
	for _, id := range ids {
		out[id] = heard{results: map[settings.Part]string{}}
	}
	add := func(id string, w word) {
		h := out[id]
		h.words = append(h.words, w)
		out[id] = h
	}
	rows, err := tx.Query(ctx, `
		SELECT m.student_id::text, m.half::int, m.mark_id::text, m.state, m.arrived, m.decides, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(m.user_id::text, ''), m.tapped_at, m.received_at
		FROM roll_call_marks m LEFT JOIN users u USING (user_id) WHERE m.day = $1::date AND m.student_id = ANY($2::uuid[]) ORDER BY m.tapped_at, m.mark_id`, day, ids)
	if err != nil {
		return nil, err
	}
	var student, state string
	var w word
	if _, err := pgx.ForEachRow(rows, []any{&student, &w.half, &w.id, &state, &w.arrived, &w.decides, &w.tick.by, &w.userID, &w.tapped, &w.received}, func() error {
		w.kind, w.state = wordTick, states[state]
		add(student, w)
		return nil
	}); err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `SELECT student_id::text, half::int, done_at, held, result FROM roll_call_results WHERE day = $1::date AND student_id = ANY($2::uuid[])`, day, ids); err != nil {
		return nil, err
	}
	var half settings.Part
	var done *time.Time
	var held, result string
	if _, err := pgx.ForEachRow(rows, []any{&student, &half, &done, &held, &result}, func() error {
		if done != nil {
			out[student].results[half] = result
			add(student, word{kind: wordDone, half: half, held: held, tick: tick{tapped: *done}})
		}
		done = nil
		return nil
	}); err != nil {
		return nil, err
	}
	list, err := readCases(ctx, tx, `WHERE m.student_id = ANY($1::uuid[]) AND (m.opened_at AT TIME ZONE 'Europe/Zurich')::date <= $2::date
		AND (m.closed_at IS NULL OR (m.opened_at AT TIME ZONE 'Europe/Zurich')::date = $2::date) ORDER BY m.opened_at, m.case_id`, ids, day)
	if err != nil {
		return nil, err
	}
	for _, k := range list {
		today, at := command.Today(k.opened).Equal(day), func(t time.Time) settings.Part { return halfNow(times, clockOf(t)) }
		if today && k.source == sourceEvacuation {
			add(k.student, word{kind: wordAlarm, half: at(k.opened), tick: tick{id: k.id, tapped: k.opened}})
		}
		// One that a tick has closed is told by the tick; one that is closed on a later day says nothing about this one, nor does one that another case replaces.
		if k.closed != nil && k.found == nil && k.outcome != outcomeReplaced && command.Today(*k.closed).Equal(day) {
			add(k.student, word{kind: wordClosed, half: at(*k.closed), outcome: k.outcome, tick: tick{id: k.id, tapped: *k.closed}})
		}
		if h := out[k.student]; k.closed == nil {
			h.open, h.doubt = k, h.doubt || !today
			out[k.student] = h
		}
	}
	return out, nil
}

// doneOf puts on the lists what is stored of them, and answers which lists of the morning are finished, by site and level.
func doneOf(ctx context.Context, tx pgx.Tx, day time.Time, half settings.Part, site string, lists []*rollList) (map[place]bool, error) {
	rows, err := tx.Query(ctx, `SELECT c.roll_call_id::text, c.half::int, coalesce(c.site_id::text, ''), coalesce(c.level_id::text, ''), c.done_at, c.look_at, c.open_since, c.told_at, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM roll_calls c LEFT JOIN users u ON u.user_id = c.done_by WHERE c.day = $1::date`, day)
	if err != nil {
		return nil, err
	}
	finished := map[place]bool{}
	var id, where, level, by string
	var part settings.Part
	var at, look, since, told *time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &part, &where, &level, &at, &look, &since, &told, &by}, func() error {
		if part == settings.Morning && at != nil {
			finished[place{ID: where, Name: level}] = true
		}
		if i := slices.IndexFunc(lists, func(l *rollList) bool { return l.level.ID == level && part == half && where == site }); i >= 0 {
			lists[i].id, lists[i].done, lists[i].look, lists[i].since, lists[i].told, lists[i].doneBy = id, at, look, since, told, by
		}
		at, look, since, told = nil, nil, nil, nil
		return nil
	})
	return finished, err
}

// hold makes the row of the list on its first change.
func (l *rollList) hold(ctx context.Context, tx pgx.Tx) error {
	return tx.QueryRow(ctx, `
		INSERT INTO roll_calls (day, half, site_id, level_id) VALUES ($1::date, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid)
		ON CONFLICT (day, half, site_id, level_id) DO UPDATE SET row_version = roll_calls.row_version + 1 RETURNING roll_call_id::text`,
		l.day, int(l.half), l.site.ID, l.level.ID).Scan(&l.id)
}

// wire is a list as the page shows it.
func (l *rollList) wire() *safetyv1.RollCallList {
	out := &safetyv1.RollCallList{LevelId: l.level.ID, LevelName: l.level.Name, Ticking: l.rule.Ticking, ParentsWait: l.rule.Wait, Due: l.rule.due(l.half), Done: clockAt(l.done), DoneBy: l.doneBy}
	var v onsite.View
	for _, c := range l.children {
		v.Here = append(v.Here, c.Entry)
	}
	names := v.Names()
	for _, c := range l.children {
		m := l.now(c)
		st := m.state(c.view)
		e := &safetyv1.RollCallEntry{StudentId: c.ID, Name: names[c.ID], State: st, WasHere: l.done != nil && (c.result == resultPresent || c.result == resultLate)}
		if c.Why == onsite.Partly {
			e.Until = c.Until
		}
		if c.await == onsite.Coming {
			e.From = c.from
		}
		for _, w := range lastWords(c.words, l.half) {
			e.Marks = append(e.Marks, w.id)
		}
		switch {
		case m.had != nil:
			e.SeenBy, e.Seen, e.MissedBy, e.Missed = m.had.tick.by, clockOf(m.had.tapped), m.lacks.tick.by, clockOf(m.lacks.tapped)
		case st == rollExcused && m.said == saidMissing:
			e.MissedBy, e.Missed = m.last.tick.by, clockOf(m.last.tapped)
		}
		e.StartsOpen, e.AwayNow, e.Accounted = c.held() != heldHere && c.held() != heldBeen || m.doubt, c.away(), m.said == saidAnswered
		if k := m.answered(); k != nil && st != rollHere && st != rollMissing {
			switch k.outcome {
			case outcomeExcused:
				e.Answer, e.Answered = safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, clockOf(k.tapped)
			case outcomeWithParent:
				e.Answer, e.Answered = safetyv1.MissingOutcome_MISSING_OUTCOME_WITH_PARENT, clockOf(k.tapped)
			}
		}
		if m.last != nil && m.said != saidOpen && e.MissedBy == "" {
			e.By, e.Clock, e.Arrived = m.last.tick.by, clockOf(m.last.tapped), m.last.arrived
		}
		out.Entries = append(out.Entries, e)
	}
	return out
}

// changedRoll tells the open lists to read again; id is the list, or the school for all.
func changedRoll(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers, events.ScopeCare}, Type: EventRollCall, EntityID: id, RowVersion: now.UnixMicro()})
}

// lastWords are the last ticks of everybody on the lists of a half-day: a tap is later than what its device has seen.
func lastWords(words []word, half settings.Part) (out []word) {
	for _, w := range inOrder(words) {
		if w.kind == wordTick && w.half == half {
			out = append(slices.DeleteFunc(out, w.by), w)
		}
	}
	return out
}

// count stores what the finished list counts for a child; the first time also how it ended for her.
func (l *rollList) count(ctx context.Context, tx pgx.Tx, c *rollChild) error {
	if !c.ended {
		return nil
	}
	result := l.now(c).result(c.announced())
	if result == c.result {
		return nil
	}
	c.result = result
	_, err := tx.Exec(ctx, `UPDATE roll_call_results SET result = $4 WHERE student_id = $1::uuid AND day = $2::date AND half = $3`, c.ID, command.ISO(l.day), int(l.half), result)
	return err
}

// ends says that the list has ended for a child, and what it held of her: for everybody when it is finished, and for one who came on it afterwards with the first
// tick about her.
func (l *rollList) ends(ctx context.Context, tx pgx.Tx, c *rollChild, held string) error {
	w := word{kind: wordDone, half: l.half, held: held, tick: tick{tapped: *l.done}}
	c.words, c.ended, c.done, c.result = append(c.words, w), true, true, ""
	c.result = l.now(c).result(c.announced())
	_, err := tx.Exec(ctx, `INSERT INTO roll_call_results (student_id, day, half, result, done_at, held) VALUES ($1::uuid, $2::date, $3, $4, $5, $6)
		ON CONFLICT (student_id, day, half) DO UPDATE SET result = EXCLUDED.result, done_at = EXCLUDED.done_at, held = EXCLUDED.held`, c.ID, command.ISO(l.day), int(l.half), c.result, *l.done, held)
	return err
}
