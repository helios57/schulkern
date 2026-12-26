package safety

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The deadlines of the check-in (REQ-CUST-SAFE-002; UJ-09.E1, E7): a list that is not finished in time is a reminder to the team of its level and the
// secretary, and after the take-over time to every school admin; then it goes on after every three take-over times until the list is finished or its half-day ends,
// whatever stands on it. While a child is marked missing, contradicted or in doubt on any list, it goes on after each take-over time until the end of the school day
// (R8 of rollcall_verdict.go): one reminder for a list. No guardian hears of it.

const (
	// JobRollDay plans the deadlines of a day and itself for the next one.
	JobRollDay = Name + ".roll_call_day"
	// JobRollDue is a deadline.
	JobRollDue = Name + ".roll_call_due"
)

// KindRollCall is a notice about a check-in list, about the reader's own account. Params.Subject is dueFirst, dueAgain, dueLater, dueMarked, dueDoubt or dueDiffer,
// Before "2027-01-11|1|08:30", After the level, Message the site.
const KindRollCall = Name + ".roll_call"

// What a reminder is about.
const (
	dueFirst = "due"
	dueAgain = "again"
	// dueLater: somebody who should be there now has not been ticked on a finished list: she was to come later, or is expected anew.
	dueLater = "later"
	// dueMarked: somebody marked a child missing, and nobody finishes the list. dueDoubt: nobody knows of a child of the afternoon since the morning.
	dueMarked = "marked"
	dueDoubt  = "doubt"
	// dueDiffer: two people say different things about a child on a finished list.
	dueDiffer = "differ"
)

// rollDue is the payload of a deadline.
type rollDue struct {
	Day  string        `json:"day"`
	Half settings.Part `json:"half"`
	Due  string        `json:"due"`
	What string        `json:"what"`
	// Roll is the one list that dueLater looks at, At when: a look that another one has replaced since does nothing. Without At it is looked at in any case.
	Roll string     `json:"roll,omitempty"`
	At   *time.Time `json:"at,omitempty"`
	// Now is when somebody asked for a look at once.
	Now *time.Time `json:"now,omitempty"`
}

// grace is how many minutes a child has who was to come at a time, before somebody is reminded; lookEvery is how often a finished list is looked at.
const (
	grace     = 15
	lookEvery = grace * time.Minute
)

func atClock(day time.Time, hhmm string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02 15:04", command.ISO(day)+" "+hhmm, clock.Zurich)
}

func (x rollDue) queue(ctx context.Context, db jobs.DB, now, at time.Time) error {
	payload, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: Name, Kind: JobRollDue, Payload: payload, RunAt: at, IdempotencyKey: JobRollDue + ":" + string(payload)})
}

// planDues queues the deadlines of today that are not over long ago: each time of day once, whichever levels have it.
func planDues(ctx context.Context, tx pgx.Tx, now time.Time, r rollRules) error {
	today := command.Today(now)
	open, err := presence.SchoolDays(ctx, tx, today, today)
	if err != nil || len(open) == 0 {
		return err
	}
	// The afternoon takes over what the morning left, on every list.
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return err
	}
	begins, _ := times.Window(settings.Afternoon)
	noon, err := atClock(today, shift(begins, grace))
	if err != nil {
		return err
	}
	if now.Sub(noon) <= time.Hour {
		if err := (rollDue{Day: command.ISO(today), Half: settings.Afternoon, What: dueDoubt}).queue(ctx, tx, now, noon); err != nil {
			return err
		}
	}
	rules := []rollRule{r.school}
	for _, x := range r.own {
		rules = append(rules, x)
	}
	for _, x := range rules {
		for _, half := range []settings.Part{settings.Morning, settings.Afternoon} {
			if x.due(half) == "" {
				continue
			}
			at, err := atClock(today, x.due(half))
			if err != nil {
				return err
			}
			// After a stop of the server a deadline of the last hour still counts.
			if now.Sub(at) > time.Hour {
				continue
			}
			if err := (rollDue{Day: command.ISO(today), Half: half, Due: x.due(half), What: dueFirst}).queue(ctx, tx, now, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func rollDay(ctx context.Context, db jobs.DB, now, day time.Time) error {
	at := time.Date(day.Year(), day.Month(), day.Day(), 0, 5, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: Name, Kind: JobRollDay, RunAt: at, IdempotencyKey: JobRollDay + ":" + command.ISO(day)})
}

// PlanDay is the job of a new day.
func (s *RollCalls) PlanDay(ctx context.Context, _ jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		if err := rollDay(ctx, tx, now, command.Today(now).AddDate(0, 0, 1)); err != nil {
			return err
		}
		if err := closeLeft(ctx, tx, now); err != nil {
			return err
		}
		r, err := readRollRules(ctx, tx, "")
		if err != nil {
			return err
		}
		return planDues(ctx, tx, now, r)
	}))
}

// lookAt queues the next look at a list, instead of the one that was planned; the last one is at the end of the school day.
func (l *rollList) lookAt(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, at time.Time) error {
	end, err := atClock(l.day, d.Times.Ends)
	if err != nil || !now.Before(end) {
		return err
	}
	if at = at.Truncate(time.Microsecond); at.After(end) {
		at = end
	}
	if _, err := tx.Exec(ctx, `UPDATE roll_calls SET look_at = $2 WHERE roll_call_id = $1::uuid`, l.id, at); err != nil {
		return err
	}
	return (rollDue{Day: command.ISO(l.day), Half: l.half, What: dueLater, Roll: l.id, At: &at}).queue(ctx, tx, now, at)
}

// needs says what somebody has to be reminded of at the instant for which the list was read, "" for nothing, and when that can change next: dueFirst when nothing
// is but the deadline. Whoever was to come at a time has a quarter of an hour for it. In the afternoon the list of the morning asks only for whom no other list asks.
func (l *rollList) needs(d checkDay, at string) (what, next string) {
	_, end := d.Times.Window(l.half)
	over := l.half == settings.Morning && halfNow(d.Times, at) == settings.Afternoon
	// A list that nobody used in the morning puts nobody in doubt: a level without a deadline may leave it.
	used := slices.ContainsFunc(l.children, func(c *rollChild) bool {
		return slices.ContainsFunc(c.words, func(w word) bool { return w.half == settings.Morning && w.kind != wordAlarm })
	})
	say := func(x string) { // the first one stands in the reminder
		if what == "" || x == dueDiffer {
			what = x
		}
	}
	for _, c := range l.children {
		if over && c.later {
			continue
		}
		m := l.now(c)
		st := m.state(c.view)
		if m.had != nil {
			say(dueDiffer)
		}
		if l.done == nil && st == rollMissing && m.case_ == nil {
			say(dueMarked)
		}
		if st != rollOpen || m.answered() != nil {
			continue
		}
		if l.done == nil {
			if c.await == onsite.Now && (used && m.doubt || m.said == saidMissing) {
				say(dueDoubt)
			}
			continue
		}
		due := c.from
		if c.await == onsite.Coming || c.from == c.announced() && c.from != "" {
			due = min(shift(c.from, grace), end)
		}
		if due <= at {
			say(dueLater)
		} else if next == "" || due < next {
			next = due
		}
	}
	if due := l.rule.due(l.half); what == "" && l.done == nil && due != "" && due <= at && at < end {
		what = dueFirst
	}
	return what, next
}

// overdueLooks is after how many take-over times somebody is reminded again of a list of which nothing is known but that it is overdue.
const overdueLooks = 3

// nextOverdue is the first of those times after now, counted from when the school admins were called; it is the zero time when the half-day is over then.
func (l *rollList) nextOverdue(d checkDay, now time.Time, takeOver time.Duration) (time.Time, error) {
	at, err := atClock(l.day, l.rule.due(l.half))
	if err != nil {
		return at, err
	}
	at = at.Add(takeOver)
	for first := true; first || !at.After(now); first = false {
		at = at.Add(overdueLooks * takeOver)
	}
	_, ends := d.Times.Window(l.half)
	if end, err := atClock(l.day, ends); err != nil || !at.Before(end) {
		return time.Time{}, err
	}
	return at, nil
}

// lookOverdue plans the look at one of those times.
func (l *rollList) lookOverdue(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, takeOver time.Duration) error {
	at, err := l.nextOverdue(d, now, takeOver)
	if err != nil || at.IsZero() {
		return err
	}
	return l.lookAt(ctx, tx, now, d, at)
}

// differing are the children about whom two people contradict each other.
func (l *rollList) differing() (out []*rollChild) {
	for _, c := range l.children {
		if l.now(c).had != nil {
			out = append(out, c)
		}
	}
	return out
}

// awaitLook plans the next look after new ticks: at once when two people contradict each other since then on a finished list or about an open case, else after the
// take-over time when a child is marked missing on a list that is not finished, or in doubt.
func (l *rollList) awaitLook(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, anew bool) error {
	if anew && (l.done != nil || slices.ContainsFunc(l.differing(), func(c *rollChild) bool { return l.now(c).case_ != nil })) {
		return l.lookAt(ctx, tx, now, d, now)
	}
	what, _ := l.needs(d, clockOf(now))
	if l.done != nil || what == "" || what == dueFirst { // the reminder of the deadline goes on by itself
		return nil
	}
	rules, err := readRules(ctx, tx, "")
	if err != nil {
		return err
	}
	at := now.Add(rules.takeOver)
	if l.look != nil && l.look.After(now) && l.look.Before(at) {
		return nil
	}
	return l.lookAt(ctx, tx, now, d, at)
}

// aMoment is how near two reminders are to be one: a look because of a child and the deadline come at the same minute.
const aMoment = time.Minute

// justTold: whoever hears of the list has heard of it at this moment.
func (l *rollList) justTold(now time.Time) bool { return l.told != nil && now.Sub(*l.told) < aMoment }

// waited: nobody has done anything for the take-over time, since the first reminder of a child or since the deadline, so the school admins are called.
func (l *rollList) waited(now time.Time, takeOver time.Duration) bool {
	if l.since != nil && !now.Before(l.since.Add(takeOver)) {
		return true
	}
	due, err := atClock(l.day, l.rule.due(l.half))
	return err == nil && l.done == nil && now.Add(aMoment).After(due.Add(takeOver))
}

// remind reminds of what a list needs: the team and the secretary, and when nobody has done anything after the take-over time the school admins too. Then it plans the
// next look. planned is when this look should have been, nil for one that somebody asked for.
func (l *rollList) remind(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, planned *time.Time) error {
	rules, err := readRules(ctx, tx, "")
	if err != nil {
		return err
	}
	what, next := l.needs(d, clockOf(now))
	if what == "" {
		if _, err := tx.Exec(ctx, `UPDATE roll_calls SET open_since = NULL, look_at = NULL WHERE roll_call_id = $1::uuid`, l.id); err != nil || l.done == nil {
			return err // until somebody marks a child
		}
		when := now.Add(lookEvery)
		if next != "" {
			at, err := atClock(l.day, next)
			if err != nil {
				return err
			}
			if at.Before(when) {
				when = at
			}
		}
		return l.lookAt(ctx, tx, now, d, when)
	}
	if what == dueFirst {
		var turn time.Time
		if planned != nil {
			if turn, err = l.nextOverdue(d, planned.Add(-time.Microsecond), rules.takeOver); err != nil {
				return err
			}
		}
		// Whoever was missing is not any more, and the list is overdue all the same: its next time has not come yet.
		if planned == nil || !turn.Equal(*planned) {
			return l.lookOverdue(ctx, tx, now, d, rules.takeOver)
		}
	}
	if l.since == nil {
		if _, err := tx.Exec(ctx, `UPDATE roll_calls SET open_since = $2 WHERE roll_call_id = $1::uuid`, l.id, now); err != nil {
			return err
		}
	}
	x := rollDue{Day: command.ISO(l.day), Half: l.half, Due: l.rule.due(l.half), What: what}
	if err := x.tell(ctx, tx, now, d, l, true, l.waited(now, rules.takeOver)); err != nil {
		return err
	}
	if what == dueFirst {
		err = l.lookOverdue(ctx, tx, now, d, rules.takeOver)
	} else {
		err = l.lookAt(ctx, tx, now, d, now.Add(rules.takeOver))
	}
	if err != nil {
		return err
	}
	return changedRoll(ctx, tx, now, l.id)
}

// some are the lists of a half-day of today that which names. A list that nobody has ticked yet gets its row.
func (s *RollCalls) some(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, half settings.Part, which func(*rollList) bool) ([]*rollList, error) {
	lists, err := s.everywhere(ctx, tx, now, d, half)
	if err != nil {
		return nil, err
	}
	lists = slices.DeleteFunc(lists, func(l *rollList) bool { return !which(l) })
	for _, l := range lists {
		if err := l.hold(ctx, tx); err != nil {
			return nil, err
		}
	}
	return lists, nil
}

// expected has the finished lists of today looked at at once when a child is expected otherwise than before: her absence was withdrawn, or she has got a half-day.
func (s *RollCalls) expected(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	var done bool
	today := command.Today(now)
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM roll_calls WHERE day = $1::date AND done_at IS NOT NULL)`, today).Scan(&done); err != nil || !done {
		return err
	}
	d, err := s.day(ctx, tx, now, today)
	if err != nil {
		return err
	}
	half := halfNow(d.Times, clockOf(now))
	if _, end := d.Times.Window(half); clockOf(now) >= end {
		return nil
	}
	lists, err := s.everywhere(ctx, tx, now, d, half)
	if err != nil {
		return err
	}
	for _, l := range lists {
		hers := slices.ContainsFunc(l.children, func(c *rollChild) bool {
			return c.ID == student && l.state(c) == rollOpen && !c.away() && l.now(c).answered() == nil
		})
		if l.done != nil && hers {
			if err := (rollDue{Day: command.ISO(today), Half: half, What: dueLater, Roll: l.id, Now: &now}).queue(ctx, tx, now, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// everywhere are the lists of a half-day at every site.
func (s *RollCalls) everywhere(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, half settings.Part) ([]*rollList, error) {
	sites, err := places(ctx, tx, siteList)
	if err != nil {
		return nil, err
	}
	if len(sites) == 0 {
		sites = []place{{}}
	}
	var out []*rollList
	for _, site := range sites {
		lists, err := rolls(ctx, tx, now, d, half, site, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, lists...)
	}
	return out, nil
}

// Due is the job of a deadline.
func (s *RollCalls) Due(ctx context.Context, job jobs.Job) error {
	var x rollDue
	if err := json.Unmarshal(job.Payload, &x); err != nil {
		return jobs.Classify("payload", err)
	}
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		day, err := time.Parse(time.DateOnly, x.Day)
		if err != nil || !day.Equal(command.Today(now)) {
			return err // a reminder of yesterday helps nobody
		}
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		d, err := s.day(ctx, tx, now, day)
		if err != nil {
			return err
		}
		if x.What == dueLater || x.What == dueDoubt {
			at := clockOf(now)
			lists, err := s.some(ctx, tx, now, d, x.Half, func(l *rollList) bool {
				if x.What == dueLater {
					return l.id == x.Roll
				}
				// Where the deadline is over, its own reminder goes on.
				due := l.rule.due(l.half)
				what, _ := l.needs(d, at)
				return l.done == nil && what != "" && (due == "" || due > at)
			})
			if err != nil {
				return err
			}
			for _, l := range lists {
				if x.At != nil && (l.look == nil || !l.look.Equal(*x.At)) || x.What == dueDoubt && l.justTold(now) {
					continue
				}
				if err := l.remind(ctx, tx, now, d, x.At); err != nil {
					return err
				}
			}
			return nil
		}
		lists, err := s.some(ctx, tx, now, d, x.Half, func(l *rollList) bool { return l.done == nil && l.rule.due(l.half) == x.Due })
		if err != nil || len(lists) == 0 {
			return err
		}
		rules, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		next := now.Add(rules.takeOver)
		for _, l := range lists {
			// The reminder names what is open. A look because of a child at this moment is one with it.
			again, y := x.What == dueAgain, x
			what, _ := l.needs(d, clockOf(now))
			child := what != "" && what != dueFirst
			if child {
				y.What = what
			}
			look := child && l.look != nil && l.look.Before(now.Add(aMoment))
			if !l.justTold(now) {
				if err := y.tell(ctx, tx, now, d, l, !again || look, again || look && l.waited(now, rules.takeOver)); err != nil {
					return err
				}
				if err := changedRoll(ctx, tx, now, l.id); err != nil {
					return err
				}
			}
			// After the second reminder it goes on.
			switch {
			case child && (again || look):
				err = l.lookAt(ctx, tx, now, d, next)
			case again && what == dueFirst:
				err = l.lookOverdue(ctx, tx, now, d, rules.takeOver)
			}
			if err != nil {
				return err
			}
		}
		if x.What != dueFirst {
			return nil
		}
		again := x
		again.What = dueAgain
		return again.queue(ctx, tx, now, next)
	}))
}

// tell writes the reminder about a list: with team to its team and the secretary, and with admins, or when the staff plan puts nobody of the team there today, to
// whoever is called next. The second reminder about a deadline is theirs alone.
func (x rollDue) tell(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, l *rollList, team, admins bool) error {
	if _, err := tx.Exec(ctx, `UPDATE roll_calls SET told_at = $2 WHERE roll_call_id = $1::uuid`, l.id, now); err != nil {
		return err
	}
	users, roles := []string{}, authz.RoleSecretary
	if !team {
		roles = authz.RoleSchoolAdmin
	} else {
		var err error
		if users, err = onsite.TeamAt(ctx, tx, now, d.Day, l.site.ID, l.level.ID); err != nil {
			return err
		}
		if admins || !d.Staffed(l.site.ID, l.level.ID) {
			roles |= authz.RoleSchoolAdmin
		}
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE status <> 'LOCKED' AND (roles_at(user_id, roles, $1) & $2 <> 0 OR user_id = ANY($3::uuid[])) ORDER BY 1`, now, int32(roles), users)
	if err != nil {
		return err
	}
	if users, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	params := notify.Params{Subject: x.What, Before: x.Day + "|" + strconv.Itoa(int(x.Half)) + "|" + x.Due, After: l.level.Name, Message: l.site.Name}
	for _, id := range users {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindRollCall, SubjectKind: notify.SubjectAccount, SubjectID: id, Params: params}, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// renderRollCall: "Die Check-in-Liste Mittelstufe Lernwil vom Vormittag ist noch nicht fertig (Frist 08:30).".
func renderRollCall(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRollCall, nil), Link: "/attendance"}
	f := strings.SplitN(v.Params.Before, "|", 3)
	if len(f) != 3 {
		return t
	}
	list := v.Params.After
	if v.Params.Message != "" {
		list += " " + v.Params.Message
	}
	args := map[string]string{"list": list, "time": f[2], "half": i18n.T(l, halfKey(f[1] == "1"), nil)}
	key := i18n.NoticeRollCallDue
	switch v.Params.Subject {
	case dueLater:
		key = i18n.NoticeRollCallLater
	case dueMarked:
		key = i18n.NoticeRollCallMarked
	case dueDoubt:
		key = i18n.NoticeRollCallDoubt
	case dueDiffer:
		key = i18n.NoticeRollCallDiffer
	}
	t.What = i18n.T(l, key, args)
	return t
}

func halfKey(morning bool) i18n.Key {
	if morning {
		return i18n.RollCallMorning
	}
	return i18n.RollCallAfternoon
}
