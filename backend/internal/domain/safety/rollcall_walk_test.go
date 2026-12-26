package safety_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
)

// The steps of a walk (TestRollCall_everyWalk).
const (
	fertig     = 'F' // the list of the morning is finished without her
	sees       = 'P' // Petra ticks her now
	sawLate    = 'L' // a tick of Petra from before the last steps arrives
	takesBack  = 'O' // Petra takes her last tick back
	misses     = 'M' // Daniel reports her
	drill      = 'E' // a drill begins and ends without her
	police     = 'B' // the police is informed about the oldest case
	policeOff  = 'b' // and called off
	withParent = 'W' // one of her parents has her
	byHand     = 'C' // the school admin closes a case
	allSteps   = "FPLOMEBbWC"
)

// fact is something that was said of her, by when it was seen.
type fact struct {
	what rune
	at   time.Time
	id   string
	half corev1.DayPart
	step int
	// named: the end of the list names her, although somebody has seen her before.
	named bool
}

// walker plays a sequence of steps on the real services for Julia, and asks after each one what has to hold whatever came before.
type walker struct {
	*checkIn
	ticking bool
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
	// news is what each person read last: true that she is missing. knows are the cases about which she read that.
	news  map[string]bool
	knows map[string][]string
}

func (w *walker) fails(format string, args ...any) {
	w.t.Helper()
	if !w.red {
		w.red = true
		w.t.Errorf("%s, ticking %t, step %d (%s): %s", w.path, w.ticking, w.step, w.clock.Now().Format("15:04"), fmt.Sprintf(format, args...))
	}
}

// clean takes away what the walk before has left.
func (w *walker) clean() {
	w.exec(`TRUNCATE missing_child_cases, roll_calls, roll_call_marks, roll_call_results, evacuation_events, notifications, background_jobs, domain_events CASCADE`)
	w.exec(`UPDATE roll_call_rules SET ticking = $1`, w.ticking)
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
}

// finishes ends a list; whoever shows as open is named, which says that she is missing, and one who shows as missing already is only confirmed.
func (w *walker) finishes() {
	if w.ticking {
		w.everybody(daniel, w.julia)
	} else if len(w.facts) == 0 { // by default she would be there
		w.must(w.mark(daniel, said(w.julia, isMissing, 0)))
		w.says(misses, w.clock.Now(), "")
	}
	e := w.row(karin, w.julia)
	if e.SeenBy != "" && e.MissedBy != "" {
		w.must(w.mark(karin, decide(w.julia, isMissing)))
		w.says(misses, w.clock.Now(), "")
		e = w.row(karin, w.julia)
	}
	var names []string
	if e.State == isMissing || e.State == isOpen && !e.Accounted {
		names = append(names, w.julia)
	}
	w.must(w.finish(daniel, names...))
	if e.State != isHere || slices.ContainsFunc(w.facts, func(f fact) bool { return f.half == w.half }) {
		w.says(fertig, w.clock.Now(), "")
		w.facts[len(w.facts)-1].named = len(names) > 0
	}
	if e.State == isOpen || e.State == isMissing && w.cases == "" {
		w.missed = w.step
	}
}

// does plays a step, or answers false when it says nothing here.
func (w *walker) does(what rune) bool {
	now := w.clock.Now()
	switch what {
	case fertig:
		if w.mine(karin).Done != "" {
			return false
		}
		w.finishes()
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
	case misses:
		w.must(w.mark(daniel, said(w.julia, isMissing, 0)))
		w.says(misses, now, "")
	case drill:
		w.alarm = w.starts(petra, w.svc, aDrill).EvacuationId
		w.all(petra, w.svc, w.alarm, "Julia Widmer")
		w.must(w.end(claudia, w.svc, w.alarm, "Karin Tobler"))
		w.says(drill, now, "")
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
	case withParent:
		id := w.open(`AND parents_told_at IS NOT NULL` + w.one(false))
		if id == "" {
			return false
		}
		w.mother = !w.mother // then her father
		w.must(w.lost.says(map[bool]string{true: katrin, false: urs}[w.mother], id, true))
		w.says(byHand, now, "")
	}
	return true
}

// holds asks what has to hold after every step.
func (w *walker) holds() {
	w.t.Helper()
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
	} else if slices.Contains(w.heard("parents"), "Katrin") {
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
	w.hears()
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
	l := w.mine(karin)
	e := l.Entries[slices.IndexFunc(l.Entries, func(e *safetyv1.RollCallEntry) bool { return e.StudentId == w.julia })]
	if any := w.open(``); l.Done != "" && e.State == isMissing && any == "" {
		w.fails("she is missing on the list, and has no case")
	} else if looked != "0" && e.State != isMissing {
		w.fails("she has a case, and is %v on the list", e.State)
	}

	// f. The same by what the walk itself has noted: whoever was missed last has a case.
	if l.Done != "" && w.last(misses, sees, byHand).what == misses && w.open(``) == "" {
		w.fails("somebody has missed her last, and she has no case")
	}
}

// hears asks e: whoever has read that she is missing hears the end. Nobody is left with that as the last news, unless a case is open that she knows of, or one
// that took the place of hers.
func (w *walker) hears() {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT u.first_name, n.payload, n.related_id::text FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY n.notification_id`, safety.KindMissing)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, id string
		var payload []byte
		if err := rows.Scan(&name, &payload, &id); err != nil {
			w.t.Fatal(err)
		}
		p, err := notify.ParseParams(payload)
		if err != nil {
			w.t.Fatal(err)
		}
		switch p.Subject {
		case "closed", "seen", "with_parent":
			w.news[name] = false
		case "hint":
		default:
			w.news[name] = true
			w.knows[name] = append(w.knows[name], id)
		}
	}
	// Whoever closes a case, or says where she is, knows it without a notice.
	for _, name := range strings.Fields(w.text(`SELECT coalesce(string_agg(first_name, ' '), '') FROM users WHERE user_id IN (SELECT unnest(ARRAY[closed_by, outcome_user_id]) FROM missing_child_cases WHERE closed_at = $1)`, w.clock.Now())) {
		w.news[name] = false
	}
	// A sighting that holds is heard by everybody but Petra, who says it, also while the police looks for the child.
	seen := len(w.facts) > 0 && w.facts[len(w.facts)-1].what == sees && w.facts[len(w.facts)-1].step == w.step && w.last(misses, sees, byHand).what == sees
	if seen {
		w.news["Petra"] = false
	}
	for name, missing := range w.news {
		if missing && seen {
			w.fails("%s does not read that somebody has seen her", name)
		}
		if missing && w.text(`SELECT EXISTS (SELECT 1 FROM missing_child_cases WHERE closed_at IS NULL
			AND (case_id = ANY($1::uuid[]) OR EXISTS (SELECT 1 FROM missing_child_cases WHERE case_id = ANY($1::uuid[]) AND outcome = 'REPLACED')))::text`, w.knows[name]) == "false" {
			w.fails("the last that %s has read is that she is missing", name)
			w.news[name] = false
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
				if list[j].half == f.half && holds(j) && (!f.named || list[j].step > f.step) {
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

// walk plays the steps, then finishes the morning and the afternoon.
func (s *checkIn) walk(ticking, any bool, path string, r *rand.Rand) {
	w := &walker{checkIn: s, ticking: ticking, any: any, path: path, r: r, found: map[string]int{}, missed: 1, news: map[string]bool{}, knows: map[string][]string{}}
	w.clean()
	minute := 10
	next := func(half corev1.DayPart, at int, what rune) {
		w.step++
		w.half = half
		w.at(12, fmt.Sprintf("%02d:%02d", at/60, at%60))
		if w.does(what) {
			w.holds()
		}
	}
	for _, what := range path {
		next(morning, 8*60+minute, what)
		minute += r.IntN(8) + 3
	}
	next(morning, 8*60+minute, fertig)
	next(afternoon, 13*60+45, fertig)
}

// Whatever is said of a child in whatever order (REQ-CUST-SAFE-001, -002): the courses that reviews have found, every order of two steps after Fertig, and a sample
// of longer ones, which is the same on every run. Each ends with the end of the morning and that of the afternoon.
func TestRollCall_everyWalk(t *testing.T) {
	type sequence struct {
		path         string
		ticking, any bool
	}
	var list []sequence
	both := func(path string) { list = append(list, sequence{path, false, false}, sequence{path, true, false}) }
	for _, path := range []string{"FBWb", "EBWb", "FBWEb", "FBPEb", "FELP", "FBELb", "FBELbP", "FBELPb", "EBPMb", "FBWMb", "FBWMWb", "FBEW", "FBECb", "EBPb", "EPMOb", "EEBWPb", "FPO", "FPM", "FBELP", "FPOP"} {
		both(path)
	}
	for _, a := range allSteps[1:] {
		for _, b := range allSteps[1:] {
			both("F" + string([]rune{a, b}))
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for i := range 240 {
		var p []rune
		for range r.IntN(4) + 5 {
			p = append(p, rune(allSteps[r.IntN(len(allSteps))]))
		}
		list = append(list, sequence{string(p), i%2 == 0, true})
	}
	const lanes = 6
	for lane := range lanes {
		t.Run(fmt.Sprint(lane), func(t *testing.T) {
			t.Parallel()
			s := newCheckIn(t, false, false)
			for i := lane; i < len(list); i += lanes {
				s.walk(list[i].ticking, list[i].any, list[i].path, rand.New(rand.NewPCG(5, uint64(i))))
			}
		})
	}
	t.Logf("%d sequences", len(list))
}
