package safety

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Who is missing at the check-in is decided here alone (REQ-CUST-SAFE-001, -002, which has the same rules): replay goes once through everything that was said of a
// child on a day, in the order in which it was seen. The list, its end, the case and the reminders only follow what it says.
//
//	R1  Statements are ticks and reports, decisions, the end of a list (*Fertig*) and the closing of a case. They are ordered by when somebody saw it, not by when
//	    it arrived; at the same time by their ID. Of one person only the last one counts. What a tick replaces decides nothing: once, when it is stored, its time is
//	    set after the ticks that it replaces. A statement on a list is about the half-day of the list, so one of the morning is before every one of the afternoon.
//	R2  The last statement about a child holds. *Fertig* is no sighting: it says that nobody has said anything about her, so a sighting from before it that arrives
//	    later makes that untrue, and an answer of the same half-day stands. Whoever is announced as absent is made missing neither by a mark from before *Fertig*
//	    nor by *Fertig*; a report after it is one.
//	R3  Two people contradict each other when one says *fehlt* and another one's last word is *da*, at most 15 minutes before it. *Fertig* is refused until somebody
//	    decides. When it comes to light after *Fertig* or on an open case, the child stays missing and the case open, both stand on the list and on the case, and the
//	    team reads the case and is reminded at once. A decision ends the contradictions before it, not one with a statement after it.
//	R4  A case closes by itself only by a sighting later than the statement on which it stands. One that its author takes back within 15 minutes, or that is
//	    contradicted, closes nothing, unless a later sighting confirms it; when its author gives up a contradicted one later, nobody differs any more, and it still
//	    closes nothing. A sighting ends no case that began after it; while such a case is open, the older one
//	    ends without a notice, and nobody reads that she is found.
//	R5  A report that is not later than the closing of the case of the same half-day opens nothing.
//	R6  A child is GONE when somebody had seen her before the report in the same half-day, or in the morning when she stays at the school over noon; else she did
//	    not arrive (ROLL_CALL). A contradicted sighting is none, nor one that its author corrects before *Fertig* within 15 minutes. Whoever was late stays late.
//	R7  Who is alarmed follows from that source and from when the news arrives, once per case (rollcall_case.go).
//	R8  A list with a deadline reminds until *Fertig* or the end of its half-day, whatever stands on it: at the deadline the team and the secretary, after the
//	    take-over time every school admin, then all of them after every three take-over times. While a child is marked missing, contradicted or in doubt, or is
//	    expected and not ticked on a finished list, it reminds after each take-over time until the end of the school day, also at a level without a deadline. It is
//	    one reminder for a list; the afternoon takes over what the morning left, and a list that nobody used in the morning puts nobody in doubt (rollcall_due.go).

// sightCounts is how long a sighting contradicts a report of somebody else, and how long its author can take it back.
const sightCounts = 15 * time.Minute

type wordKind int

// At the same instant they count in this order.
const (
	wordAlarm  wordKind = iota // a case after an evacuation alarm
	wordTick                   // a tick or a report
	wordDone                   // the end of the list
	wordClosed                 // somebody closed the case
)

// What the end of a list held of a child of whom nobody had said anything.
const (
	heldHere    = "HERE"
	heldBeen    = "BEEN" // she was there by default, and nobody waits for her any more
	heldOpen    = "OPEN"
	heldExcused = "EXCUSED"
	heldNone    = "" // nobody waits for her
)

// word is a statement about a child; of one that is no tick only the time counts of the tick.
type word struct {
	tick
	kind    wordKind
	half    settings.Part
	arrived string // when she came, for one who was late
	decides bool   // it answers a contradiction
	held    string // by the end of the list
	outcome string // of the closing
}

func (w word) is(s state) bool { return w.kind == wordTick && w.state == s }

func (w word) by(o word) bool { return w.userID != "" && w.userID == o.userID }

// facts are everything that is known of a child on a day.
type facts struct {
	words []word
	// doubt: a case of a day before is open. noon: she is at the school over noon.
	doubt, noon bool
	// rest is what the morning says of her when nobody has said anything: heldHere, heldOpen, or heldNone when nobody expected her.
	rest string
}

type said int

const (
	saidNothing said = iota
	saidHere
	saidMissing
	saidOpen
	saidAnswered // her case was closed with where she is
)

// spell is a time in which she is missing: from the statement first on, until ended.
type spell struct {
	first, ended *word
	half         settings.Part
	source       string
}

// moment is what holds at the end of a half-day, or now.
type moment struct {
	half  settings.Part
	said  said
	last  *word // the tick that says it; nil for none
	case_ *spell
	// answer closed her case, and nobody has said anything since. arrived is the sighting by which she is counted as there, or the end of a list on which
	// everybody was; found the last sighting of the day.
	answer, arrived, found *word
	done                   *word
	// seen: before a report now somebody had seen her. doubt: nobody knows whether she is there. lacked: she was awaited at the end of the list and not there.
	seen, doubt, lacked bool
	// had seen her, and lacks missed her shortly after it, while nobody has decided. since is the place of the last statement that settled where she is.
	had, lacks *word
	since      int
}

func inOrder(words []word) []word {
	out := slices.Clone(words)
	slices.SortStableFunc(out, func(a, b word) int {
		return cmp.Or(cmp.Compare(a.half, b.half), a.tapped.Compare(b.tapped), cmp.Compare(a.kind, b.kind), strings.Compare(a.id, b.id))
	})
	return out
}

// replay is what holds of her at the end of the morning, and of the afternoon.
func replay(f facts) (morning, afternoon moment) {
	words := inOrder(f.words)
	against := sightings(words)
	m := moment{half: settings.Morning, doubt: f.doubt}
	for i := range words {
		if m.half < words[i].half {
			m.contradiction(words[:i], against)
			morning, m = m, m.overNoon(f)
		}
		m.hear(words, i, against[i] == counts)
	}
	m.contradiction(words, against)
	if m.half == settings.Morning {
		morning, m = m, m.overNoon(f)
	}
	return morning, m
}

// overNoon begins the afternoon: what the morning left open is in doubt.
func (m moment) overNoon(f facts) moment {
	next := moment{half: settings.Afternoon, since: m.since, answer: m.answer, found: m.found, seen: m.seen && f.noon}
	if m.case_ != nil {
		next.said, next.last, next.case_, next.had, next.lacks = saidMissing, m.last, m.case_, m.had, m.lacks
		return next
	}
	next.doubt = m.said != saidHere && (m.doubt || f.rest == heldOpen || f.rest == heldHere && m.said != saidNothing)
	return next
}

// hear takes the next statement; a sighting that does not count changes nothing.
func (m *moment) hear(words []word, i int, counts bool) {
	w := &words[i]
	switch {
	case w.kind == wordAlarm:
		m.missing(w, sourceEvacuation)
	case w.is(statePresent):
		if !counts {
			return
		}
		if m.arrived == nil || m.said == saidHere && m.arrived.kind == wordTick && w.arrived != "" {
			m.arrived = w
		}
		m.end(w)
		m.since = i
		m.said, m.last, m.found, m.answer, m.seen, m.doubt = saidHere, w, w, nil, true, false
	case w.is(stateMissing):
		m.said, m.last, m.answer = saidMissing, w, nil
		if m.done != nil || m.case_ != nil {
			m.missing(w, m.source())
		}
	case w.is(stateOpen) && m.case_ == nil:
		m.said, m.last, m.answer = saidOpen, w, nil
	case w.kind == wordDone:
		m.done = w
		awaited := w.held == heldHere || w.held == heldOpen
		if m.said == saidNothing && (w.held == heldHere || w.held == heldBeen) && !m.doubt {
			m.said, m.arrived, m.seen = saidHere, w, true
		} else if m.said == saidHere && m.arrived == nil { // found before the end
			m.arrived = w
		}
		if m.lacked = awaited && m.said != saidHere; m.lacked && m.said != saidAnswered {
			m.missing(w, m.source())
		}
	case w.kind == wordClosed:
		m.end(w)
		m.since = i
		m.said, m.last, m.answer = saidAnswered, nil, w
		switch w.outcome {
		case outcomeFound:
			m.said, m.seen, m.doubt = saidHere, true, false
		case outcomeReported: // the absence speaks for itself, and when it is withdrawn nobody knows of her
			m.said, m.answer, m.doubt = saidNothing, nil, true
		}
	}
}

// contradiction names the two who differ about a child who is missing, while nobody has decided.
func (m *moment) contradiction(words []word, against []int) {
	m.had, m.lacks = nil, nil
	for i := range words {
		by := against[i]
		if m.said != saidMissing || by < m.since || by >= len(words) || words[by].half < m.half && (m.case_ == nil || m.case_.half == m.half) {
			continue
		}
		if m.had, m.lacks = &words[i], &words[by]; slices.ContainsFunc(words[by:], word.settles) {
			m.had, m.lacks = nil, nil
		}
	}
}

func (m *moment) source() string {
	if m.seen {
		return sourceGone
	}
	return sourceRollCall
}

// missing opens a case, or leaves the one that is open.
func (m *moment) missing(w *word, source string) {
	m.said = saidMissing
	if m.case_ == nil {
		m.case_, m.lacked = &spell{first: w, half: m.half, source: source}, true
	}
}

func (m *moment) end(w *word) {
	if m.case_ != nil {
		m.case_.ended, m.case_ = w, nil
	}
}

// answered is the closing that said where she is; nil for none, or when somebody has said something since.
func (m moment) answered() *word {
	if m.case_ != nil && m.case_.ended != nil && m.case_.ended.outcome != outcomeReported {
		return m.case_.ended
	}
	return m.answer
}

func (w word) settles() bool { return w.kind == wordClosed || w.kind == wordTick && w.decides }

// What becomes of a sighting: it counts, its author took it back, or the place of the report that contradicts it.
const (
	counts = -1
	slip   = -2 // also one that was contradicted, and then given up
)

// sightings says of every sighting whether it counts, from the last one to the first: a later one that counts confirms those before it.
func sightings(words []word) []int {
	out := make([]int, len(words))
	for i := len(words) - 1; i >= 0; i-- {
		out[i] = counts
		if words[i].is(statePresent) {
			out[i] = sighting(words, i, out)
		}
	}
	return out
}

func sighting(words []word, i int, later []int) int {
	w, by, soon, settled := words[i], counts, true, false // settled: no later report contradicts it any more
	done := slices.ContainsFunc(words[:i], func(x word) bool { return x.kind == wordDone && x.half == w.half })
	for j := i + 1; j < len(words) && words[j].half == w.half; j++ {
		x := words[j]
		soon = soon && x.tapped.Sub(w.tapped) <= sightCounts
		done = done || x.kind == wordDone
		switch {
		case x.kind == wordTick && x.by(w) && x.state != statePresent: // her own later word
			if soon && (x.state == stateOpen || !done) || by != counts { // one that was contradicted counts no more because its author gives it up
				return slip
			}
			return counts
		case x.is(statePresent) && (later[j] == counts || x.decides) && by != counts:
			by, settled = counts, true
		case !settled && by == counts && soon && x.is(stateMissing) && !takenBack(words, j):
			by = j
		case by == counts && x.settles():
			settled = true
		}
	}
	return by
}

// takenBack reports whether the author of a report has taken it back.
func takenBack(words []word, i int) bool {
	return slices.ContainsFunc(words[i+1:], func(w word) bool { return w.is(stateOpen) && w.by(words[i]) && w.half == words[i].half })
}

// view is how a list looks at a child at an instant, apart from what was said of her.
type view struct {
	// done: the list is finished. ticking: everybody is open until she is ticked.
	done, ticking bool
	// excused and trip hold for the whole half-day; await is what holds at the instant, been that she should have been here before it.
	excused, trip bool
	await         onsite.Await
	been          bool
	// back: she was to come, or to come back, at a time that is over now, so nothing but a tick says that she did.
	back bool
}

// away: nobody expects her at the instant.
func (v view) away() bool { return v.excused || v.trip || v.await != onsite.Now }

// held is what the end of the list at the instant holds of her when nobody has said anything.
func (v view) held() string {
	switch {
	case v.trip || v.await == onsite.Away:
		return heldNone
	case v.excused || v.await == onsite.Excused:
		return heldExcused
	case !v.ticking && !v.back && v.await == onsite.Now:
		return heldHere
	case !v.ticking && !v.back && v.been:
		return heldBeen
	case v.await == onsite.Now:
		return heldOpen
	}
	return heldNone
}

// state is what the list shows.
func (m moment) state(v view) rollState {
	if c := m.case_; c != nil && c.ended == nil {
		return rollMissing
	} else if c != nil && (c.ended.kind == wordTick || c.ended.outcome == outcomeFound) || c == nil && m.said == saidHere {
		return rollHere
	}
	held := v.held()
	switch {
	case held == heldExcused:
		return rollExcused
	case v.trip || v.await == onsite.Away:
		return rollAway
	case m.said == saidMissing && !v.done && v.await == onsite.Now:
		return rollMissing
	case (held == heldHere || held == heldBeen) && m.said == saidNothing && !m.doubt && !v.done:
		return rollHere
	}
	return rollOpen
}

// lacking reports whether the end of the list at the instant makes her missing.
func (m moment) lacking(v view) bool {
	st := m.state(v)
	return st == rollMissing || st == rollOpen && v.await == onsite.Now && m.said != saidAnswered
}

// result is what the finished list counts for her; announced is when she was to come. Whoever is ticked after the end without a time came when she was ticked, and
// whoever was announced for later has a quarter of an hour for it.
func (m moment) result(announced string) string {
	switch a := m.arrived; {
	case a == nil && m.lacked:
		return resultUnreported
	case a == nil && m.done.held == heldExcused:
		return resultReported
	case a == nil:
		return ""
	case a.kind == wordTick && a.arrived > announced,
		a.kind == wordTick && a.arrived == "" && a.tapped.After(m.done.tapped) && (announced == "" || clockOf(a.tapped) > shift(announced, grace)):
		return resultLate
	}
	return resultPresent
}
