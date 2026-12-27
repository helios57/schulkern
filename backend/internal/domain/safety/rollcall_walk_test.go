package safety_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
)

// The steps of a walk (TestRollCall_everyWalk).
const (
	fertig      = 'F' // the list of the morning is finished without her
	sees        = 'P' // Petra ticks her now
	sawLate     = 'L' // a tick of Petra from before the last steps arrives
	takesBack   = 'O' // Petra takes her last tick back
	misses      = 'M' // Daniel reports her
	drill       = 'E' // a drill begins and ends without her
	sawOutside  = 'A' // a tick at the assembly point, from before the end of that drill, arrives
	missOutside = 'm' // somebody else's «fehlt» of that assembly point arrives
	backOutside = 'o' // an «offen» of there arrives, which takes the tick back
	police      = 'B' // the police is informed about the oldest case
	policeOff   = 'b' // and called off
	withParent  = 'W' // one of her parents has her
	without     = 'V' // and says then that she has not
	byHand      = 'C' // the school admin closes a case
	tells       = 'T' // the school admin tells the parents, where they wait
	nextDay     = 'N' // the afternoon ends, and the next morning begins; only in the courses
	allSteps    = "FPLOMEABbWCT"
	lateSteps   = "moV" // in the courses and in the sample
)

// fact is something that was said of her, by when it was seen.
type fact struct {
	what rune
	at   time.Time
	id   string
	half corev1.DayPart
	step int
	// seen is when the tap was, for one at the assembly point, which counts from the end of the alarm; parent who has her.
	seen   time.Time
	parent string
	// named: the end of the list names her, although somebody has seen her before.
	named bool
	// confirms: she showed as missing already when the list was finished.
	confirms bool
}

// walker plays a sequence of steps on the real services for Julia, and asks after each one what has to hold whatever came before.
type walker struct {
	*checkIn
	ticking bool
	wait    bool // the parents wait until somebody decides that they are told
	any     bool // a step is about any of her cases, not always about the same one
	path    string
	r       *rand.Rand
	facts   []fact
	// missed is the step in which somebody missed her last, or a sighting was taken back; found the step in which each person read last that she is found.
	missed int
	found  map[string]int
	cases  string
	step   int
	red    bool
	mother bool
	// news is what each person read last: true that she is missing. knows are the cases about which she read that; ended: she has read the end, when, and nothing since.
	news  map[string]bool
	ended map[string]time.Time
	// outside is when somebody could see her at the assembly point of the last drill, ticked the ticks that say so, taken the times of those taken back.
	outside time.Time
	ticked  []string
	taken   []string
	knows   map[string][]string
	// entered is what the list says of her after the step, for everything that holds asks.
	entered *safetyv1.RollCallEntry
}

func (w *walker) fails(format string, args ...any) {
	w.t.Helper()
	if !w.red {
		w.red = true
		w.t.Errorf("%s, ticking %t, waiting %t, step %d (%s): %s", w.path, w.ticking, w.wait, w.step, w.clock.Now().Format("2 15:04"), fmt.Sprintf(format, args...))
	}
}

// clean takes away what the walk before has left, in one round trip. It deletes the few rows: a TRUNCATE costs more than they do, and every connection
// plans its statements anew after it.
func (w *walker) clean() {
	w.exec(fmt.Sprintf(`DELETE FROM missing_child_cases; DELETE FROM missing_child_words; DELETE FROM roll_call_marks; DELETE FROM roll_call_results; DELETE FROM roll_calls;
		DELETE FROM evacuation_events; DELETE FROM notifications; DELETE FROM background_jobs; DELETE FROM domain_events;
		UPDATE roll_call_rules SET ticking = %t, parents_wait = %t; UPDATE safety_settings SET evacuation_parents_wait = %[2]t`, w.ticking, w.wait), pgx.QueryExecModeSimpleProtocol)
	w.half = morning
	w.at(12, "08:10")
}

func (w *walker) open(where string) string {
	return w.text(`SELECT coalesce((SELECT case_id::text FROM missing_child_cases WHERE closed_at IS NULL ` + where + ` LIMIT 1), '')`)
}

// one is the order in which a step finds its case.
func (w *walker) one(newest bool) string {
	if w.any {
		newest = w.r.IntN(2) == 0
	}
	return map[bool]string{true: ` ORDER BY opened_at DESC, case_id DESC`, false: ` ORDER BY opened_at, case_id`}[newest]
}

const wanted = `police_at IS NOT NULL AND police_off_at IS NULL`

func (w *walker) says(what rune, at time.Time, id string) {
	w.facts = append(w.facts, fact{what: what, at: at, id: id, half: w.half, step: w.step})
	if what == misses || what == drill || what == takesBack {
		w.missed = w.step
	}
	switch what { // whoever says it knows it without a notice
	case misses, fertig, takesBack: // a case that opens again is his
		delete(w.ended, "Daniel")
		delete(w.news, "Daniel")
	case drill:
		delete(w.ended, "Claudia")
		delete(w.news, "Claudia")
	}
}

// finishes ends a list; whoever shows as open is named, which says that she is missing, and one who shows as missing already is only confirmed.
func (w *walker) finishes(l *safetyv1.RollCallList) {
	e := w.entry(l)
	if w.ticking {
		w.ticksOpen(daniel, l, w.julia)
	} else if !slices.ContainsFunc(w.facts, w.today) { // by default she would be there
		w.must(w.mark(daniel, said(w.julia, isMissing, 0)))
		w.says(misses, w.clock.Now(), "")
		e = w.row(karin, w.julia)
	}
	had := w.open(``) != ""
	if e.SeenBy != "" && e.MissedBy != "" {
		w.must(w.mark(karin, decide(w.julia, isMissing)))
		w.says(misses, w.clock.Now(), "")
		delete(w.news, "Karin")
		delete(w.ended, "Karin")
		e = w.row(karin, w.julia)
	}
	var names []string
	if e.State == isMissing || e.State == isOpen && !e.Accounted {
		names = append(names, w.julia)
	}
	w.must(w.finish(daniel, names...))
	if e.State != isHere || slices.ContainsFunc(w.facts, func(f fact) bool { return f.half == w.half && w.today(f) }) {
		w.says(fertig, w.clock.Now(), "")
		w.facts[len(w.facts)-1].named = len(names) > 0
		w.facts[len(w.facts)-1].confirms = e.State == isMissing && had
	}
	if e.State == isOpen || e.State == isMissing && w.cases == "" {
		w.missed = w.step
	}
}

func (w *walker) today(f fact) bool { return f.at.YearDay() == w.clock.Now().YearDay() }

// does plays a step, or answers false when it says nothing here.
func (w *walker) does(what rune) bool {
	now := w.clock.Now()
	switch what {
	case fertig:
		l := w.mine(karin)
		if l.Done != "" {
			return false
		}
		w.finishes(l)
	case sees, sawLate:
		ago := time.Duration(0)
		if what == sawLate {
			ago = time.Duration(w.r.IntN(12)+4)*time.Minute + 30*time.Second
		}
		m := said(w.julia, isHere, ago)
		w.must(w.mark(petra, m))
		w.says(sees, now.Add(-ago), m.Id)
	case takesBack:
		i := len(w.facts) - 1
		for ; i >= 0 && w.facts[i].what != sees; i-- {
		}
		if i < 0 {
			return false
		}
		w.must(w.mark(petra, said(w.julia, isOpen, 0, w.facts[i].id)))
		w.says(takesBack, now, "")
		delete(w.news, "Petra")
	case misses:
		w.must(w.mark(daniel, said(w.julia, isMissing, 0)))
		w.says(misses, now, "")
	case drill:
		w.alarm = w.starts(petra, w.svc, aDrill).EvacuationId
		w.outside, w.ticked = now.Add(time.Minute), nil
		now = now.Add(2 * time.Minute)
		w.clock.Set(now)
		w.all(petra, w.svc, w.alarm, "Julia Widmer")
		w.must(w.end(claudia, w.svc, w.alarm, "Karin Tobler"))
		w.says(drill, now, "")
	case sawOutside, missOutside, backOutside:
		if w.outside.YearDay() != now.YearDay() || w.open(`AND event_id = '`+w.alarm+`'`) == "" {
			return false
		}
		switch what {
		case missOutside: // the other tick had not reached her device, so it stays
			w.ticks(lukas, w.svc, w.alarm, tick(w.julia, missing, now.Sub(w.outside.Add(20*time.Second))))
		case backOutside:
			w.ticks(petra, w.svc, w.alarm, tick(w.julia, open, now.Sub(w.outside.Add(40*time.Second)), w.ticked...))
			if len(w.ticked) > 0 {
				w.missed, w.taken = w.step, append(w.taken, w.outside.Format("15:04"))
			}
			w.ticked = nil
			w.facts = slices.DeleteFunc(w.facts, func(f fact) bool { return f.what == sawOutside && f.seen.Equal(w.outside) })
		default:
			t := tick(w.julia, there, now.Sub(w.outside))
			w.ticks(petra, w.svc, w.alarm, t)
			w.ticked = append(w.ticked, t.Id)
			w.says(sawOutside, w.outside.Add(time.Minute+time.Second), "")
			w.facts[len(w.facts)-1].seen = w.outside
			if w.truth() != misses {
				w.news["Petra"] = false
			}
		}
	case police, byHand:
		id := w.open(`AND NOT coalesce(` + wanted + `, false)` + w.one(what == byHand))
		if id == "" {
			return false
		}
		if what == police {
			w.must(w.police(karin, id, true))
			break
		}
		w.must(w.close(karin, id))
		w.says(byHand, now, "")
	case policeOff:
		id := w.open(`AND ` + wanted + w.one(false))
		if id == "" {
			return false
		}
		w.must(w.police(karin, id, false))
	case tells:
		id := w.open(`AND parents_told_at IS NULL AND parents_wait_since IS NOT NULL` + w.one(true))
		if id == "" {
			return false
		}
		w.must(w.tell(karin, id))
	case withParent:
		id := w.open(`AND parents_told_at IS NOT NULL` + w.one(false))
		if id == "" {
			return false
		}
		w.mother = !w.mother // then her father
		w.news[w.parent()] = false
		w.must(w.lost.says(w.parents()[w.parent()], id, true))
		w.says(byHand, now, "")
		w.facts[len(w.facts)-1].parent = w.parent()
	case without:
		id := w.text(`SELECT coalesce((SELECT m.case_id::text FROM missing_child_cases m JOIN missing_child_answers a USING (case_id) JOIN users u USING (user_id) WHERE m.closed_at IS NULL AND a.with_me AND u.first_name = $1 LIMIT 1), '')`, w.parent())
		if id == "" {
			return false
		}
		w.must(w.lost.says(w.parents()[w.parent()], id, false))
		w.facts = slices.DeleteFunc(w.facts, func(f fact) bool { return f.parent == w.parent() })
		w.missed, w.news[w.parent()] = w.step, w.truth() == misses
		delete(w.ended, w.parent())
	}
	return true
}

// parent is the one who has said last that she has her.
func (w *walker) parent() string { return map[bool]string{true: "Katrin", false: "Urs"}[w.mother] }

func (w *walker) parents() map[string]string { return map[string]string{"Katrin": katrin, "Urs": urs} }

// holds asks what has to hold after every step.
func (w *walker) holds(what rune) {
	w.t.Helper()
	l := w.mine(karin) // read once: nothing below changes it
	w.entered = w.entry(l)
	// a. One case of the check-in and one of each alarm, beside those that the police holds.
	if n := w.text(`SELECT count(*)::text FROM missing_child_cases WHERE closed_at IS NULL AND source <> 'EVACUATION' AND NOT coalesce(` + wanted + `, false)`); n != "0" && n != "1" {
		w.fails("%s cases of the check-in are open", n)
	}

	// b. A new case, and a new alarm to the parents, follows from somebody who has missed her since the last closing, answer or sighting.
	opened := strings.Fields(w.text(`SELECT coalesce(string_agg(case_id::text, ' ' ORDER BY opened_at, case_id), '') FROM missing_child_cases`))
	if len(opened) > len(strings.Fields(w.cases)) {
		if last := w.last(misses, sees, byHand); last.what != misses {
			w.fails("a new case, and the last thing said of her is %c", last.what)
		}
	} else if what != tells && slices.Contains(w.heard("parents"), "Katrin") {
		w.fails("the parents are alarmed once more without a new case")
	}
	w.cases = strings.Join(opened, " ")

	// c. Nobody reads that she is found while she is missing, and nobody twice.
	looked := w.text(`SELECT count(*)::text FROM missing_child_cases WHERE closed_at IS NULL AND NOT coalesce(` + wanted + `, false)`)
	told := map[string]int{}
	for _, name := range w.heard("closed") {
		told[name]++
	}
	for name, n := range told {
		before, ever := w.found[name]
		switch {
		case looked != "0" || w.last(misses, sees, byHand).what == misses:
			w.fails("%s reads that she is found, and she is missing", name)
		case n > 1, ever && before >= w.missed:
			w.fails("%s reads twice that she is found", name)
		}
		w.found[name] = w.step
	}
	w.hears(what)
	w.fits(what)
	w.forget()

	// Nobody but the police looks for a child about whom somebody has said since where she is.
	if last := w.last(sees, byHand); last.what != 0 {
		n := w.text(`SELECT count(*)::text FROM missing_child_cases WHERE closed_at IS NULL AND NOT coalesce(`+wanted+`, false) AND coalesce(since_at, opened_at) < $1`, last.at)
		// Whoever is missing again keeps the one case that she has.
		if again := w.last(misses, sees, byHand).what == misses && n == "1" && looked == "1"; n != "0" && !again {
			w.fails("%s cases are open that are older than when somebody knew where she is (%c %s)", n, last.what, last.at.Format("15:04"))
		}
	}

	// d. Whoever is missing on a finished list has an open case, and whoever has one that nobody but the school looks for is missing.
	e := w.entered
	if e == nil {
		return
	}
	fresh := w.text(`SELECT count(*)::text FROM missing_child_cases WHERE closed_at IS NULL AND NOT coalesce(`+wanted+`, false) AND opened_at >= $1`, w.clock.Now().Truncate(24*time.Hour))
	if any := w.open(``); l.Done != "" && e.State == isMissing && any == "" {
		w.fails("she is missing on the list, and has no case")
	} else if fresh != "0" && e.State != isMissing {
		w.fails("she has a case, and is %v on the list", e.State)
	}

	// f. The same by what the walk itself has noted: whoever was missed last has a case.
	if l.Done != "" && w.last(misses, sees, byHand).what == misses && w.open(``) == "" {
		w.fails("somebody has missed her last, and she has no case")
	}
}

// entry is what a list says of her; nil when she is not on it.
func (w *walker) entry(l *safetyv1.RollCallList) *safetyv1.RollCallEntry {
	for _, e := range l.Entries {
		if e.StudentId == w.julia {
			return e
		}
	}
	return nil
}

// hears asks e: whoever has read that she is missing hears the end. Nobody is left with that as the last news, unless a case is open that she knows of, or one
// that took the place of hers.
func (w *walker) hears(what rune) {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT u.first_name, u.email::text, n.payload, n.related_id::text, m.opened_at FROM notifications n JOIN users u USING (user_id) JOIN missing_child_cases m ON m.case_id = n.related_id WHERE n.kind = $1 ORDER BY n.notification_id`, safety.KindMissing)
	if err != nil {
		w.t.Fatal(err)
	}
	type notice struct {
		Name, Email string
		Payload     []byte
		Case        string
		Opened      time.Time
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[notice])
	if err != nil {
		w.t.Fatal(err)
	}
	alarmed := w.news["Katrin"] || w.news["Urs"]
	opened := map[[2]string]bool{}
	for _, n := range list {
		name, id := n.Name, n.Case
		if x := [2]string{n.Email, id}; !opened[x] {
			opened[x] = true
			if _, err := w.read(n.Email, id); err != nil {
				w.fails("%s cannot open what she reads: %v", name, err)
			}
		}
		p, err := notify.ParseParams(n.Payload)
		if err != nil {
			w.t.Fatal(err)
		}
		switch p.Subject {
		case "closed":
			if alarmed && strings.HasSuffix(p.After, "|untold") {
				w.fails("%s reads that the parents had no alarm, and they had", name)
			}
			// An end from before the case says nothing about it, also when she knows of the case without a notice.
			if at, ok := w.ended[name]; ok && !at.Before(n.Opened) {
				w.fails("%s reads the end twice", name)
			}
			w.news[name], w.ended[name] = false, w.clock.Now()
		case "seen", "with_parent":
			if missing, ever := w.news[name]; p.Subject == "seen" && ever && !missing {
				w.fails("%s reads that somebody has seen her, and she knows it", name)
			}
			w.news[name] = false
		case "hint":
		case "police", "police_wait", "escalated", "undecided", "unreached":
			// It takes back no sighting and no end, but it is the first that somebody hears of a case that began after the end she knows.
			_, ever := w.news[name]
			if at, ok := w.ended[name]; !ever || ok && at.Before(n.Opened) {
				delete(w.ended, name)
				w.news[name] = true
				w.knows[name] = append(w.knows[name], id)
			}
		default:
			at := strings.TrimPrefix(p.After, "|")
			switch {
			case p.Subject == "unseen" && name == "Petra", p.Subject == "again" && what == misses && name == "Daniel":
				w.fails("%s has said it, and reads it", name)
			case p.Subject == "unseen" && !slices.Contains(w.taken, at) && !slices.ContainsFunc(w.facts, func(f fact) bool { return f.what == sees && f.at.Format("15:04") == at && !w.stands(f) }):
				w.fails("%s reads that the sighting of %s was taken back, and nobody has", name, at)
			case p.Subject == "again" && (name == "Katrin" || name == "Urs") && w.open(`AND parents_wait_since IS NOT NULL AND parents_told_at IS NULL`) != "":
				w.fails("%s reads that she is missing again, and somebody has yet to decide whether the parents are told", name)
			case p.Subject == "again" && (w.truth() != misses || w.news[name]):
				w.fails("%s reads that she is missing again, and she is not, or she knows it", name)
			}
			w.news[name] = true
			delete(w.ended, name)
			w.knows[name] = append(w.knows[name], id)
		}
	}
	// When two people contradict each other, the team is on the case, and its reminder, which goes out by itself, says that she is missing.
	if e := w.entered; slices.Contains([]rune{misses, sawLate, fertig}, what) && w.open(``) != "" && w.truth() == misses && e != nil && e.State == isMissing && e.SeenBy != "" && e.MissedBy != "" {
		for _, name := range []string{"Petra", "Claudia"} {
			w.news[name] = true
			w.knows[name] = append(w.knows[name], strings.Fields(w.text(`SELECT string_agg(case_id::text, ' ') FROM missing_child_cases WHERE closed_at IS NULL`))...)
			delete(w.ended, name)
		}
	}
	// Whoever closes a case, or says where she is, knows it without a notice.
	for _, name := range strings.Fields(w.text(`SELECT coalesce(string_agg(first_name, ' '), '') FROM users WHERE user_id IN (SELECT unnest(ARRAY[closed_by, outcome_user_id]) FROM missing_child_cases WHERE closed_at = $1)`, w.clock.Now())) {
		w.news[name], w.ended[name] = false, w.clock.Now()
	}
	// Whoever is on a case that ended hears it, whatever she has read of an earlier one.
	for _, line := range strings.Fields(w.text(`SELECT coalesce(string_agg(u.first_name || '|' || (extract(epoch FROM m.opened_at) * 1000)::bigint, ' '), '') FROM missing_child_cases m JOIN missing_child_told t USING (case_id)
		JOIN users u USING (user_id) WHERE m.closed_at = $1 AND m.outcome <> 'REPLACED'`, w.clock.Now())) {
		name, ms, _ := strings.Cut(line, "|")
		if at, ok := w.ended[name]; !ok || fmt.Sprint(at.UnixMilli()) < ms {
			w.fails("%s is on the case, and does not hear that it ended", name)
		}
	}
	// A sighting that holds is heard by everybody but Petra, who says it, also while the police looks for the child.
	seen := len(w.facts) > 0 && w.facts[len(w.facts)-1].what == sees && w.facts[len(w.facts)-1].step == w.step && w.last(misses, sees, byHand).what == sees
	if seen {
		w.news["Petra"] = false
	}
	// Parents who know of a case of yesterday, and wait today, hear the end.
	waiting := w.open(`AND parents_told_at IS NULL`) != ""
	for name, missing := range w.news {
		if missing && seen && !(waiting && (name == "Katrin" || name == "Urs")) {
			w.fails("%s does not read that somebody has seen her", name)
		}
		if missing && w.text(`SELECT EXISTS (SELECT 1 FROM missing_child_cases WHERE closed_at IS NULL
			AND (case_id = ANY($1::uuid[]) OR EXISTS (SELECT 1 FROM missing_child_cases WHERE case_id = ANY($1::uuid[]) AND outcome = 'REPLACED')))::text`, w.knows[name]) == "false" {
			w.fails("the last that %s has read is that she is missing", name)
			w.news[name] = false
		}
	}
}

// stands: nobody has taken the sighting back; one that somebody contradicts is not taken back.
func (w *walker) stands(f fact) bool {
	return !slices.ContainsFunc(w.facts, func(o fact) bool {
		return o.what == takesBack && !o.at.Before(f.at) && o.at.Sub(f.at) <= 15*time.Minute
	})
}

// truth is what somebody has said of her last. Two things say more here than on the list: a tick at the assembly point leaves her missing there, and still somebody
// has seen her; and the end of a list on which she shows as missing already says nothing new.
func (w *walker) truth() rune { return w.valid().what }

func (w *walker) valid() fact {
	v := *w
	v.facts = nil
	for _, f := range w.facts {
		if f.what == sawOutside { // also where nothing but the end of its alarm was said of her
			f.what = byHand
		}
		if f.what != fertig || !f.confirms {
			v.facts = append(v.facts, f)
		}
	}
	return v.last(misses, sees, byHand)
}

// fits asks that the last word of each person who reads an open case, and what the case says of who saw her, are what holds of the child now.
func (w *walker) fits(what rune) {
	w.t.Helper()
	if w.open(``) == "" {
		return
	}
	holds := w.valid()
	at := holds.at
	if !holds.seen.IsZero() {
		at = holds.seen
	}
	for _, seen := range strings.Fields(w.text(`SELECT coalesce(string_agg(coalesce((extract(epoch FROM seen_at) * 1000)::bigint::text, '-'), ' '), '') FROM missing_child_cases WHERE closed_at IS NULL`)) {
		switch {
		case holds.what == misses && seen != "-":
			w.fails("she is missing since %s, and a case says that somebody has seen her", holds.at.Format("15:04"))
		case (holds.what == sees || !holds.seen.IsZero()) && seen != fmt.Sprint(at.UnixMilli()):
			w.fails("she was seen at %s, and a case says something else", at.Format("15:04"))
		}
	}
	waiting := w.open(`AND parents_told_at IS NULL`) != ""
	names := strings.Fields(w.text(`SELECT coalesce(string_agg(DISTINCT u.first_name, ' '), '') FROM missing_child_cases m JOIN missing_child_told t USING (case_id) JOIN users u USING (user_id) WHERE m.closed_at IS NULL`))
	for name, at := range w.ended { // whoever has read today how a case ended hears it too when she is missing again
		if at.YearDay() == w.clock.Now().YearDay() && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		missing, ever := w.news[name]
		parent := name == "Katrin" || name == "Urs"
		switch {
		case !ever || waiting && parent: // the parents wait until somebody decides
		case name == "Petra" && holds.what != misses: // she has said it
		case holds.what == misses && !missing:
			w.fails("she is missing, and %s has read something else", name)
		case (holds.what == sees || !holds.seen.IsZero()) && missing:
			w.fails("somebody has seen her, and %s has read that she is missing", name)
		}
	}
}

// last is what was said of her last of these kinds, by when it was seen. A sighting that was taken back, or that somebody contradicts within a quarter of an hour,
// says nothing; the end of a list misses her unless somebody had seen her, or knew where she was, in the same half-day, which for a child whom it names comes to light later.
func (w *walker) last(kinds ...rune) fact {
	list := slices.Clone(w.facts)
	slices.SortStableFunc(list, func(a, b fact) int { return a.at.Compare(b.at) })
	holds := func(i int) bool {
		return list[i].what == byHand || list[i].what == sees && !slices.ContainsFunc(list[i+1:], func(o fact) bool {
			return (o.what == takesBack || o.what == misses) && o.at.Sub(list[i].at) <= 15*time.Minute
		})
	}
	for i := len(list) - 1; i >= 0; i-- {
		f := list[i]
		if f.what == drill {
			f.what = misses
		}
		if f.what == fertig && (w.ticking || f.named) { // by default she is there unless the list names her
			f.what = misses
			for j := range i {
				if list[j].half == f.half && list[j].at.YearDay() == f.at.YearDay() && holds(j) && (!f.named || list[j].step > f.step) {
					f.what = fertig
				}
			}
		}
		if slices.Contains(kinds, f.what) && (f.what == misses || holds(i)) {
			return f
		}
	}
	return fact{}
}

// ends asks what has to hold at the end of a walk: the last word of each person is what holds of the child.
func (w *walker) ends() {
	w.t.Helper()
	if w.last(misses, sees, byHand).what != misses && w.open(``) == "" { // else the police still looks for her, and the end is to come
		for name, missing := range w.news {
			if missing {
				w.fails("in the end %s has read that she is missing, and she is not", name)
			}
		}
	} else if waits := w.open(`AND parents_told_at IS NULL`) != ""; !waits && w.truth() == misses && // while somebody has yet to decide of a later alarm, they hear nothing of it
		w.open(`AND parents_told_at IS NOT NULL`) != "" && (!w.news["Katrin"] || !w.news["Urs"]) {
		w.fails("in the end she is missing, and her parents have read something else")
	}
}

// walk plays the steps, then finishes the morning and the afternoon.
func (s *checkIn) walk(q sequence, r *rand.Rand) {
	w := &walker{checkIn: s, ticking: q.ticking, wait: q.wait, any: q.any, path: q.path, r: r, found: map[string]int{}, missed: 1, news: map[string]bool{}, knows: map[string][]string{}, ended: map[string]time.Time{}}
	w.clean()
	day, minute := 12, 10
	next := func(half corev1.DayPart, at int, what rune) {
		w.step++
		w.half = half
		w.at(day, fmt.Sprintf("%02d:%02d", at/60, at%60))
		if w.does(what) {
			w.holds(what)
		}
	}
	for _, what := range q.path {
		if what == nextDay {
			next(afternoon, 13*60+45, fertig)
			day, minute = day+1, 10
			continue
		}
		next(morning, 8*60+minute, what)
		minute += r.IntN(8) + 3
	}
	next(morning, 8*60+minute, fertig)
	if day == 12 { // on Wednesday afternoon nobody is there
		next(afternoon, 13*60+45, fertig)
	}
	w.ends()
}

type sequence struct {
	path               string
	ticking, any, wait bool
}

// Whatever is said of a child in whatever order (REQ-CUST-SAFE-001, -002): the courses that reviews have found, every order of two steps after Fertig, and a sample
// of longer ones, which is the same on every run. Each ends with the end of the morning and that of the afternoon.
func TestRollCall_everyWalk(t *testing.T) {
	t.Parallel()
	var list []sequence
	both := func(path string) {
		for i := range 4 {
			list = append(list, sequence{path: path, ticking: i&1 != 0, wait: i&2 != 0})
		}
	}
	for _, path := range []string{"FBWb", "EBWb", "FBWEb", "FBPEb", "FELP", "FBELb", "FBELbP", "FBELPb", "EBPMb", "FBWMb", "FBWMWb", "FBEW", "FBECb", "EBPb", "EPMOb", "EEBWPb", "FPO", "FPM", "FBELP", "FPOP",
		"FBEPMbP", "FBEPMbC", "FBEPMbW", "FELELP", "FELELC", "FELELW", "FEBLEPb", "FEBLECb", "FEBLEWb",
		"FN", "FNP", "FNC", "FNW", "FTNP", "FTNC", "FTNW", "FTNTP", "FTNTW", "FTBNb", "FTBNP", "FTBNPb", "FTENP", "FTENC", "FETNP", "FTNEP", "FTNMC",
		"FTNFP", "FTNFC", "FTNFTP", "FTNFTW", "FTNFBPb", "FTNFLP", "FTBNFPb", "FTENFP",
		"EA", "EAF", "EAM", "EAP", "EAC", "FEAM", "EBAM", "EBAPO", "EAMA", "FPMC", "FPMW", "FPMTC", "FPEC", "FBWM", "FBWP", "FBWPO", "EBWM", "EBWMb", "FBEPM", "FBEPMW", "EFBLTC", "EPMBFAP", "TEFABLWB",
		"EBPm", "EBPo", "EBPA", "EBPAO", "EBPAoO", "EBAPO", "EBAPOo", "EBAmPo", "EBMA", "EBMAo", "EBAMo", "EAPO", "EAPOo", "EmAo", "EAom", "EoAPm", "EBWV", "EBWVW", "EBAWV", "EBPWV", "EBWMV", "FBWV", "FBWVP",
		"FBEWV", "FBEAWV", "EEBAPm", "EBPFmO", "EBAFo", "FBEPmO", "EBLM", "FBLMP", "FBLBM", "EBLoLMC", "LFBMLC", "EBPFmTmO", "EBPFTmTmO", "FTBWE", "FTBPE"} {
		both(path)
	}
	for _, a := range allSteps[1:] {
		for _, b := range allSteps[1:] {
			// Two of the four schools for each pair, in turn, so that the walk stays within a minute.
			n := len(list)
			both("F" + string([]rune{a, b}))
			list = append(list[:n], list[n+n/2%2], list[n+3-n/2%2])
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for i := range 240 {
		var p []rune
		for range r.IntN(4) + 5 {
			p = append(p, rune((allSteps + lateSteps)[r.IntN(len(allSteps+lateSteps))]))
		}
		list = append(list, sequence{path: string(p), ticking: i%2 == 0, any: true, wait: i%4 > 1})
	}
	// Every sequence begins on a clean school and has a seed of its own, so it is the same in whichever lane it runs: a lane takes the next one when it is ready.
	var next atomic.Int64
	for lane := range 8 {
		t.Run(fmt.Sprint(lane), func(t *testing.T) {
			t.Parallel()
			var s *checkIn
			for i := int(next.Add(1)) - 1; i < len(list); i = int(next.Add(1)) - 1 {
				if s == nil { // the last lanes may find nothing left
					s = newCheckIn(t, false, false)
					s.exec(`TRUNCATE domain_events, background_jobs`) // what the seed left, which clean would pass over every time
					s.known = map[string]context.Context{}
				}
				s.walk(list[i], rand.New(rand.NewPCG(5, uint64(i))))
			}
		})
	}
	t.Cleanup(func() {
		if n := int(next.Load()); n < len(list) {
			t.Errorf("%d of %d sequences", n, len(list))
		}
	})
	t.Logf("%d sequences", len(list))
}
