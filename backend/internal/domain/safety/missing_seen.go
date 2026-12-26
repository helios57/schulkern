package safety

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// news is that somebody knew where the child was: by a tick at the check-in or at the assembly point, because a parent has her, or because a case was closed.
type news struct {
	at   time.Time
	tick *tick
	// day is what the check-in says of her on the day of its tick; alarm the case of the alarm after whose end a tick of the assembly point arrived.
	day   *moment
	alarm string
	// outcome of a closing, or that a parent has her; none for a tick.
	outcome, parent, note string
}

// miss is that somebody said that she is missing; alarm is the case that the end of an alarm has opened.
type miss struct {
	at        time.Time
	by, alarm string
}

// saw is a sighting of the check-in; back is that its author has taken it back, and not that somebody contradicts it.
type saw struct {
	at   time.Time
	by   string
	back bool
}

// whereabouts is all that was said of a child who has an open case, by when it was seen and not by when it arrives: known holds the last one first.
type whereabouts struct {
	known  []news
	misses []miss
	ticked []saw
}

// overtaken: somebody has missed her after it. The end of an alarm is no such word against a tick of its own assembly point, which was tapped before it.
func (w whereabouts) overtaken(n news) bool {
	return slices.ContainsFunc(w.misses, func(m miss) bool { return m.at.After(n.at) && (m.alarm == "" || m.alarm != n.alarm) })
}

// takenBack: the sighting that the case told does not hold any more, and nobody contradicts it. by becomes its author when it is one of the check-in, where only she
// takes it back.
func (w whereabouts) takenBack(at time.Time, by *string) bool {
	if slices.ContainsFunc(w.known, func(n news) bool { return n.tick != nil && n.at.Equal(at) }) {
		return false // somebody has missed her since
	}
	i := slices.IndexFunc(w.ticked, func(s saw) bool { return s.at.Equal(at) })
	if i >= 0 && w.ticked[i].back {
		*by = w.ticked[i].by
	}
	return i < 0 || w.ticked[i].back
}

// whereaboutsOf reads what was said of a child since the first of her open cases began.
func whereaboutsOf(ctx context.Context, tx pgx.Tx, now time.Time, open []*missingCase) (whereabouts, error) {
	var w whereabouts
	student, first := open[0].student, command.Today(open[0].opened)
	list, err := readCases(ctx, tx, `WHERE m.student_id = $1::uuid AND (m.closed_at IS NULL OR (m.opened_at AT TIME ZONE 'Europe/Zurich')::date >= $2::date) ORDER BY m.opened_at`, student, first)
	if err != nil {
		return w, err
	}
	// What a parent has said last counts, on whatever case.
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (a.user_id) a.user_id::text, a.with_me, a.answered_at FROM missing_child_answers a JOIN missing_child_cases m USING (case_id)
		WHERE m.student_id = $1::uuid AND NOT a.hint AND a.answered_at >= $2 ORDER BY a.user_id, a.answered_at DESC`, student, open[0].opened)
	if err != nil {
		return w, err
	}
	var parent string
	var withMe bool
	var at time.Time
	not := map[string]time.Time{}
	if _, err := pgx.ForEachRow(rows, []any{&parent, &withMe, &at}, func() error {
		if withMe {
			w.known = append(w.known, news{at: at, outcome: outcomeWithParent, parent: parent})
		} else {
			not[parent] = at
		}
		return nil
	}); err != nil {
		return w, err
	}
	for _, k := range list {
		// One that a tick has closed is told by the tick; one that another case replaces, or an absence closes, says nothing of where she is.
		if k.closed != nil && k.found == nil && k.outcome != outcomeReplaced && k.outcome != outcomeReported && k.outcome != outcomeLeft && (k.outcomeUser == "" || !not[k.outcomeUser].After(*k.closed)) {
			w.known = append(w.known, news{at: *k.closed, outcome: k.outcome, parent: k.outcomeUser, note: k.outcomeNote})
		}
		if k.source != sourceEvacuation {
			continue // what missed her there stands among the words of its day
		}
		w.misses = append(w.misses, miss{at: k.opened, alarm: k.id})
		if k.event == "" {
			continue
		}
		a, err := byID(ctx, tx, k.event, false)
		if err != nil {
			return w, err
		}
		ticks, err := ticksOf(ctx, tx, k.event, student)
		if err != nil {
			return w, err
		}
		for _, said := range ticks {
			if t := sight(said, a.from()); t != nil {
				w.known = append(w.known, news{at: t.tapped, tick: t, alarm: k.id})
			}
		}
	}
	if rows, err = tx.Query(ctx, `SELECT DISTINCT day FROM roll_call_marks WHERE student_id = $1::uuid AND day >= $2::date
		UNION SELECT day FROM roll_call_results WHERE student_id = $1::uuid AND day >= $2::date UNION SELECT $3::date ORDER BY 1`, student, first, command.Today(now)); err != nil {
		return w, err
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return w, err
	}
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return w, err
	}
	for _, d := range days {
		heard, err := wordsOf(ctx, tx, d, times, []string{student})
		if err != nil {
			return w, err
		}
		h := heard[student]
		for _, t := range h.words {
			if t.is(statePresent) {
				w.ticked = append(w.ticked, saw{at: t.tapped, by: t.userID, back: slices.ContainsFunc(h.words, func(o word) bool {
					return o.is(stateOpen) && o.by(t) && o.half == t.half && o.tapped.After(t.tapped)
				})})
			}
		}
		rest := heldHere
		if _, done := h.results[settings.Morning]; done { // as checkDay.morning
			rest = heldOpen
		}
		early, day := replay(facts{words: h.words, doubt: h.doubt, rest: rest})
		if t := day.found; t != nil {
			w.known = append(w.known, news{at: t.tapped, tick: &t.tick, day: &day})
		}
		if x := day.case_; x != nil {
			w.misses = append(w.misses, miss{at: x.first.tapped, by: x.first.userID, alarm: alarmAt(list, x.first.tapped)})
		}
		for _, t := range []*word{early.last, day.last} { // the afternoon keeps no word of the morning that has opened no case
			if t != nil && t.is(stateMissing) {
				w.misses = append(w.misses, miss{at: t.tapped, by: t.userID})
			}
		}
	}
	slices.SortStableFunc(w.known, func(a, b news) int { return b.at.Compare(a.at) })
	return w, nil
}

// alarmAt is the case of an alarm that ended at the instant; "" for none.
func alarmAt(list []*missingCase, at time.Time) string {
	for _, k := range list {
		if k.source == sourceEvacuation && k.opened.Equal(at) {
			return k.id
		}
	}
	return ""
}

// followOpen lets every open case of a child say who saw her last, as long as nobody has missed her since, and lets everybody who reads one hear it when that is not
// what they have heard last (REQ-CUST-SAFE-002). It runs after everything that is said of her, also what arrives late, and does nothing when nothing has changed. by
// is whoever has just said something, or finished a list.
func followOpen(ctx context.Context, tx pgx.Tx, now time.Time, student, by string) error {
	open, err := readCases(ctx, tx, openOfChild, student)
	if err != nil || len(open) == 0 {
		return err
	}
	w, err := whereaboutsOf(ctx, tx, now, open)
	if err != nil {
		return err
	}
	var seen *news
	lost := true
	for _, n := range w.known {
		if w.overtaken(n) {
			continue
		}
		if lost = false; n.tick != nil {
			seen = &n
			break
		}
	}
	// Guardians of an earlier case do not hear that she is missing again while somebody has yet to decide whether they are told of a later one.
	undecided := slices.ContainsFunc(open, (*missingCase).undecided)
	if lost {
		if err := rejoin(ctx, tx, now, student, undecided); err != nil {
			return err
		}
	}
	for _, c := range open {
		if err := follow(ctx, tx, now, c, w, seen, lost, undecided, by); err != nil {
			return err
		}
	}
	return nil
}

// rejoin puts whoever has read today how a case of the child ended on the open ones, because she is missing again: there they read it, and can open what they read.
// It lets nobody in whom a pickup restriction names, and no guardian while somebody has yet to decide.
func rejoin(ctx context.Context, tx pgx.Tx, now time.Time, student string, undecided bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO missing_child_told (case_id, user_id, parent)
		SELECT m.case_id, w.user_id, x.parent FROM missing_child_cases m JOIN missing_child_words w USING (student_id)
		CROSS JOIN LATERAL (SELECT EXISTS (SELECT 1 FROM missing_child_told t JOIN missing_child_cases o USING (case_id) WHERE o.student_id = $1::uuid AND t.user_id = w.user_id AND t.parent) AS parent) x
		WHERE m.student_id = $1::uuid AND m.closed_at IS NULL AND w.word = 'ENDED' AND (w.told_at AT TIME ZONE 'Europe/Zurich')::date = $2::date
		  AND NOT (x.parent AND $3) AND NOT pickup_restricted(m.student_id, w.user_id, daterange($2::date, NULL))
		ON CONFLICT (case_id, user_id) DO NOTHING`, student, command.Today(now), undecided)
	return err
}

func follow(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, w whereabouts, seen *news, lost, undecided bool, by string) error {
	state, before := c.seenState, c.seenAt
	changed := seen == nil && before != nil || seen != nil && (before == nil || !before.Equal(seen.at) || state != storedState[seen.tick.state])
	if changed {
		var t tick
		if seen != nil {
			t = *seen.tick
		}
		if _, err := tx.Exec(ctx, `UPDATE missing_child_cases SET seen_state = NULLIF($2, ''), seen_at = CASE WHEN $2 <> '' THEN $3::timestamptz END, seen_by = NULLIF($4, '')::uuid,
			seen_received_at = CASE WHEN $2 <> '' THEN $5::timestamptz END, seen_here = $6, row_version = row_version + 1 WHERE case_id = $1::uuid`,
			c.id, storedState[t.state], t.tapped, t.userID, t.received, seen != nil && seen.alarm == ""); err != nil {
			return err
		}
		fresh, err := caseByID(ctx, tx, c.id)
		if err != nil {
			return err
		}
		c = fresh
	}
	what, who, actor := caseAgain, heardOtherwise(c), by
	switch {
	case seen != nil:
		what, who, actor = caseSeen, unseenBy(c), seen.tick.userID
		if state != "" && state != c.seenState { // she had left, and somebody saw her
			who = readersOf(c)
		}
	case !lost:
		who = ""
	case before != nil && w.takenBack(*before, &actor):
		what, c.unseen = caseUnseen, clockAt(before)
	default:
		if undecided {
			who = `SELECT user_id FROM (` + who + `) o WHERE user_id IN (` + staffOf + `)`
		}
		if actor == "" && len(w.misses) > 0 { // a tick: whoever has missed her last
			actor = slices.MaxFunc(w.misses, func(a, b miss) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.by, b.by)) }).by
		}
	}
	var users []string
	if who != "" {
		var err error
		if users, err = audience(ctx, tx, now, c.id, who); err != nil {
			return err
		}
	}
	if len(users) > 0 {
		if _, err := tellThem(ctx, tx, now, actor, c, what, users); err != nil {
			return err
		}
	}
	if !changed && len(users) == 0 {
		return nil
	}
	return changedCase(ctx, tx, now, c)
}
