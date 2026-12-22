package plans_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The rule of REQ-CUST-ACAD-008, written down a second time from its text and not from the code:
//
//	What stands against a module are the rules it does not meet, the choices it overlaps (one that holds its time more firmly than before is a
//	new one: waiting < trial < asked for < confirmed) and the places over the maximum. When today, in the plan as it will be after the undo, it
//	is the same or less than when it was removed, and the place is free, the module is as it was. Otherwise it is a new pick: it waits for a
//	decision unless everything against it was allowed or accepted before; else it is confirmed, asked for before the draw, and after it
//	confirmed on a free place or last on the waitlist. What a waiting module had against it was never allowed. Over the maximum it comes back
//	only with an exception of its own for the maximum. On a waitlist before the draw it is asked for again. A free place goes to
//	the waitlist in its order. An alternative stays while it could be chosen, or while the draw gave it for this very module.

// against is what stands against a module, by cause.
type against map[string]int

func (a against) coveredBy(then against) bool {
	for cause, n := range a {
		if n > then[cause] {
			return false
		}
	}
	return true
}

// undoWorld is one student, her coach, the offerings of the rounds and what the rounds remember.
type undoWorld struct {
	*site
	user, student, coach string
	people               []string
	titles               map[string]string
	epoch                string
	opens, closes        time.Time
	ran                  bool   // the job of the draw ran in this round
	before               string // the offering of Epoch 1 that a prerequisite asks for
	attended             bool
}

// planned is a module in her plan, or one that will be.
type planned struct {
	enrolment, offering, state string
	trial                      bool
}

func (w *undoWorld) plan() (out []planned) {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT en.enrolment_id::text, en.offering_id::text, en.status, en.trial FROM enrolments en JOIN epoch_plans pl USING (plan_id)
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid AND en.status <> 'CANCELLED'`, w.student, w.epoch)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p planned
		if err := rows.Scan(&p.enrolment, &p.offering, &p.state, &p.trial); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// near are the offerings that overlap one in time, by their own times or those of their windows.
func (w *undoWorld) near(offering string) map[string]bool {
	return w.set(`
		WITH t AS (SELECT o.offering_id, o.weekday, coalesce(o.starts_at, f.starts_at) starts_at, coalesce(o.ends_at, l.ends_at) ends_at FROM module_offerings o
		           LEFT JOIN time_windows f ON f.grid_id = o.grid_id AND f.weekday = o.weekday AND f.position = o.first_window
		           LEFT JOIN time_windows l ON l.grid_id = o.grid_id AND l.weekday = o.weekday AND l.position = o.last_window)
		SELECT b.offering_id::text FROM t a JOIN t b ON a.weekday = b.weekday AND a.starts_at < b.ends_at AND b.starts_at < a.ends_at
		WHERE a.offering_id = $1::uuid AND b.offering_id <> $1::uuid`, offering)
}

func (w *undoWorld) set(sql string, args ...any) map[string]bool {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), sql, args...)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			w.t.Fatal(err)
		}
		out[v] = true
	}
	return out
}

// stands is what stands against an offering beside the given modules, without the places; times and rules are read from the database.
func (w *undoWorld) stands(offering string, beside []planned) against {
	w.t.Helper()
	out, near := against{}, w.near(offering)
	for kind := range w.set(`SELECT r.kind FROM module_rules r JOIN module_offerings o ON o.module_id = r.module_id WHERE o.offering_id = $1::uuid`, offering) {
		// Every grade range of the rounds is one she does not meet; the one prerequisite is met while she attended it.
		if kind != "PREREQUISITE" || !w.attended {
			out["rule "+kind] = 1
		}
	}
	firm := map[string]int{"PENDING": 1, "REQUESTED": 3, "CONFIRMED": 4}
	for _, p := range beside {
		n := firm[p.state]
		if p.trial {
			n = 2
		}
		if n > 0 && near[p.offering] {
			out["beside "+p.enrolment] = n
		}
	}
	return out
}

// rank is her place on the waitlist, counted from 1; 0 when she waits for none.
func (w *undoWorld) rank(offering string) int {
	return w.count(`SELECT count(*)::integer FROM enrolments me JOIN epoch_plans pl USING (plan_id) JOIN enrolments x ON x.offering_id = me.offering_id AND x.status = 'WAITLISTED' AND x.draw_position <= me.draw_position
		WHERE pl.student_id = $1::uuid AND me.offering_id = $2::uuid AND me.status = 'WAITLISTED'`, w.student, offering)
}

// alternative is the offering her enrolment names as its alternative; "" for none.
func (w *undoWorld) alternative(offering string) string {
	return w.id(`SELECT coalesce((SELECT en.alternative_offering_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid), '')`, w.student, offering)
}

// through tells whether she holds the alternative because the draw of the offering gave it to her.
func (w *undoWorld) through(offering, alternative string) bool {
	return alternative != "" && w.count(`SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl USING (plan_id) JOIN draw_runs d ON d.draw_run_id = en.draw_run_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.status = 'CONFIRMED' AND d.offering_id = $3::uuid`, w.student, alternative, offering) > 0
}

// attend writes or takes back that she attended the module that a prerequisite of the rounds asks for, in Epoch 1.
func (w *undoWorld) attend(yes bool) {
	w.attended = yes
	w.mustExec(`DELETE FROM enrolments WHERE offering_id = $1::uuid`, w.before)
	if yes {
		w.mustExec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) SELECT pl.plan_id, $2::uuid, 'CONFIRMED', '{}', $3, $3 FROM epoch_plans pl JOIN epochs e USING (epoch_id)
			WHERE pl.student_id = $1::uuid AND e.number = 1`, w.student, w.before, w.clock.Now())
	}
}

// drawn tells whether the places of a limited offering were drawn: an offering whose requests fitted its places has no draw, and when its window
// opens again a pick is a request again (ADR-27).
func (w *undoWorld) drawn(offering string) bool {
	return w.count(`SELECT count(*)::integer FROM draw_runs WHERE offering_id = $1::uuid`, offering) > 0
}

// room is how many places the offering has left for one more; free for one without a maximum.
func (w *undoWorld) room(offering string) (left int, limited bool) {
	limit := w.count(`SELECT coalesce(max_participants, 0)::integer FROM module_offerings WHERE offering_id = $1::uuid`, offering)
	return limit - w.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, offering), limit > 0
}

// picked are the states a new pick may get: with a warning that nobody allowed or accepted it waits. siblings are other new picks, which may come
// first, in whatever state.
func (w *undoWorld) picked(offering string, beside, siblings []planned, allowed ...against) []string {
	state := "CONFIRMED"
	if left, limited := w.room(offering); limited && !w.drawn(offering) {
		state = "REQUESTED"
	} else if limited && left <= 0 {
		state = "WAITLISTED"
	}
	for i := range siblings {
		siblings[i].state = "CONFIRMED"
	}
	covered := func(a against) bool { return slices.ContainsFunc(allowed, a.coveredBy) || len(a) == 0 }
	alone, all := w.stands(offering, beside), w.stands(offering, slices.Concat(beside, siblings))
	switch {
	case !covered(alone):
		return []string{"PENDING"}
	case !covered(all):
		return []string{"PENDING", state}
	}
	return []string{state}
}

func (w *undoWorld) line(offering string) string {
	return w.id(`SELECT coalesce((SELECT concat_ws(' ', en.status, en.trial, en.warnings, 'note=' || en.student_note, 'pos=' || en.draw_position, 'dec=' || en.decided_by, 'over=' || en.override_reason)
		FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.status <> 'CANCELLED'), 'none')`, w.student, offering)
}

func (w *undoWorld) pick(who, offering string, alternative ...string) *epochsv1.Enrolment {
	w.t.Helper()
	req := &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering}
	if len(alternative) > 0 {
		req.AlternativeOfferingId = alternative[0]
	}
	got, err := w.svc.Enrol(w.as(who), req)
	if err != nil {
		w.t.Fatal(err)
	}
	return got.Enrolment
}

// give makes the enrolment of a person a confirmed one, as the office does.
func (w *undoWorld) give(who, offering string) {
	w.pick(who, offering)
	w.mustExec(`UPDATE enrolments en SET status = 'CONFIRMED', draw_position = NULL FROM epoch_plans pl WHERE pl.plan_id = en.plan_id AND pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, w.studentOf(who), offering)
}

// accept lets her coach accept a waiting module, when it waits; the answer is what she accepted.
func (w *undoWorld) accept(offering string) against {
	w.t.Helper()
	if !strings.HasPrefix(w.line(offering), "PENDING") {
		return nil
	}
	stood := w.stands(offering, w.plan())
	if _, err := w.svc.DecideEnrolment(w.as(w.coach), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: w.enrolmentsOf(w.student, offering)[0], Accept: true, Comment: "In Ordnung"}); err != nil {
		w.t.Fatal(err)
	}
	return stood
}

func (w *undoWorld) rule(offering, kind string) {
	if kind == "PREREQUISITE" && strings.HasPrefix(w.titles[offering], "Geschichte") {
		kind = "AGREEMENT" // no module asks for itself
	}
	values := map[string]string{"AGREEMENT": "NULL, NULL, NULL", "GRADE_RANGE": "0, 0, NULL",
		"PREREQUISITE": "NULL, NULL, (SELECT module_id FROM module_offerings WHERE offering_id = '" + w.before + "'::uuid)"}[kind]
	w.mustExec(`INSERT INTO module_rules (module_id, kind, grade_from, grade_to, requires_module_id) SELECT module_id, $2, `+values+` FROM module_offerings WHERE offering_id = $1::uuid ON CONFLICT DO NOTHING`, offering, kind)
}

func (w *undoWorld) runDraw() {
	w.t.Helper()
	if err := w.draw(w.closes); err != nil {
		w.t.Fatal(err)
	}
	w.mustExec(`UPDATE epochs SET enrolment_window = tstzrange($2, $3) WHERE epoch_id = $1::uuid`, w.epoch, w.opens, w.closes.Add(48*time.Hour))
	w.clock.Set(w.closes.Add(time.Minute))
	w.ran = true
}

// UJ-15.E64 (Go side; REQ-CUST-ACAD-008): the rule of an undo on random plans, with rules, acceptances, trials and places over the maximum, and
// with the world going on between the removal and its undo: others take or leave places, she picks something else or one of the removed modules
// again, waiting choices are accepted, rules and maxima change, offerings move or are cancelled, the draw runs.
func TestUndo_ruleOnRandomPlans(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	w := &undoWorld{site: s, user: people[0], student: s.studentOf(people[0]), people: people, titles: map[string]string{}}
	w.coach = s.coachOf(w.student)
	w.epoch, w.closes = s.closes()
	w.opens = w.closes.Add(-14 * 24 * time.Hour)
	add := func(title string, day, first, last, most int) string {
		id := s.offer(title, day, first, last, most, true)
		w.titles[id] = fmt.Sprint(title, " · G", len(w.titles))
		s.mustExec(`UPDATE module_offerings SET group_label = $2 WHERE offering_id = $1::uuid`, id, fmt.Sprint("G", len(w.titles)-1))
		return id
	}
	own := func(title string, day int, start, end string) string {
		id := s.offerOwn(title, day, start, end)
		w.titles[id] = fmt.Sprint(title, " · G", len(w.titles))
		s.mustExec(`UPDATE module_offerings SET group_label = $2 WHERE offering_id = $1::uuid`, id, fmt.Sprint("G", len(w.titles)-1))
		return id
	}
	mine := []string{add("Mathematik: Prozentrechnen", 1, 4, 4, 0), add("Zeichnen", 1, 4, 4, 0), add("Geschichte: Entdeckungen", 1, 5, 5, 0),
		add("Töpfern", 2, 4, 4, 1), add("Töpfern", 2, 5, 5, 2), add("Theater", 4, 4, 5, 0), add("Zeichnen", 4, 1, 1, 1), own("Zeichnen", 1, "14:00", "15:00")}
	later := []string{add("Töpfern", 1, 4, 4, 0), add("Theater", 1, 5, 5, 0), add("Zeichnen", 2, 4, 4, 0), add("Geschichte: Entdeckungen", 4, 5, 5, 0), own("Theater", 2, "14:50", "15:30"), add("Theater", 4, 1, 1, 0)}
	// The alternative of each limited module lies at its time.
	alternatives := map[string]string{mine[3]: later[2], mine[4]: later[4], mine[6]: later[5]}
	w.before = s.offerInEpoch(1, "Geschichte: Entdeckungen", 5, 1, 1, 0)
	s.mustExec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) SELECT $1::uuid, epoch_id, 'DRAFT', 16, 18, $2, $2 FROM epochs WHERE number = 1 ON CONFLICT DO NOTHING`, w.student, s.clock.Now())
	s.mustExec(`CREATE TABLE undo_test_offerings AS SELECT offering_id, weekday, first_window, last_window, starts_at, ends_at, max_participants, room_id FROM module_offerings`)

	seen := map[string]int{}
	for round := range 100 {
		r := rand.New(rand.NewPCG(uint64(round), 11))
		s.mustExec(`DELETE FROM enrolments`)
		s.mustExec(`DELETE FROM module_rules`)
		s.mustExec(`DELETE FROM draw_runs`)
		s.mustExec(`UPDATE module_offerings o SET status = 'RELEASED', weekday = u.weekday, first_window = u.first_window, last_window = u.last_window, starts_at = u.starts_at, ends_at = u.ends_at, max_participants = u.max_participants,
			room_id = u.room_id FROM undo_test_offerings u WHERE u.offering_id = o.offering_id`)
		s.mustExec(`UPDATE epochs SET enrolment_window = tstzrange($2, $3) WHERE epoch_id = $1::uuid`, w.epoch, w.opens, w.closes)
		s.clock.Set(w.closes.Add(-2 * time.Hour))
		w.ran = false
		w.attend(r.IntN(2) == 0)

		// Her plan: some of the modules, waiting, accepted, on trial, given by the office or over the maximum.
		accepted := map[string]against{}
		var held []string
		for _, m := range mine {
			if r.IntN(3) == 0 {
				continue
			}
			held = append(held, m)
			if r.IntN(6) == 0 {
				w.rule(m, []string{"AGREEMENT", "PREREQUISITE"}[r.IntN(2)])
			}
			_, limited := w.room(m)
			if limited && r.IntN(4) == 0 {
				w.give(people[1], m)
			} else if limited && r.IntN(4) > 0 {
				w.pick(people[1], m)
				w.pick(people[2], m)
			}
			switch {
			case limited && r.IntN(4) == 0:
				w.give(w.user, m)
				if left, _ := w.room(m); left < 0 || r.IntN(4) == 0 {
					// The office gave its reason, for the maximum or for something else.
					kind := []string{"CAPACITY", "CAPACITY", "CLASH", "WINDOW_CLOSED"}[r.IntN(4)]
					s.mustExec(`UPDATE enrolments SET override_reason = 'Ausnahme', warnings = ARRAY[$2::text] WHERE enrolment_id = $1::uuid`, s.enrolmentsOf(w.student, m)[0], kind)
				}
			case r.IntN(8) == 0:
				if _, err := s.trial(s.as(w.user), m, ""); err != nil {
					t.Fatal(err)
				}
			case limited && r.IntN(3) > 0:
				w.pick(w.user, m, alternatives[m])
			default:
				w.pick(w.user, m)
				if r.IntN(2) == 0 {
					accepted[m] = w.accept(m)
				}
			}
		}
		if len(held) == 0 {
			continue
		}
		if r.IntN(2) == 0 {
			w.runDraw()
		}
		r.Shuffle(len(held), func(i, j int) { held[i], held[j] = held[j], held[i] })
		goes, stay := held[:1+r.IntN(len(held))], held[1:]
		stay = held[len(goes):]

		// What the rule remembers of each module.
		type memory struct {
			planned
			line, slot string
			stood      against
			over       int // with an exception of her own
			position   int
			rank       int
			alt        string
		}
		slot := func(m string) string {
			return s.id(`SELECT concat_ws(' ', weekday, coalesce(starts_at::text, first_window::text), coalesce(ends_at::text, last_window::text), room_id) FROM module_offerings WHERE offering_id = $1::uuid`, m)
		}
		then := map[string]memory{}
		var ids []string
		all := w.plan()
		for _, m := range goes {
			i := slices.IndexFunc(all, func(p planned) bool { return p.offering == m })
			left, _ := w.room(m)
			_, position := s.status(w.user, m)
			was := memory{planned: all[i], line: w.line(m), slot: slot(m), stood: w.stands(m, all), position: position, rank: w.rank(m), alt: w.alternative(m)}
			if strings.Contains(was.line, "over=") && strings.Contains(was.line, "CAPACITY") {
				was.over = max(0, -left)
			}
			then[m] = was
			ids = append(ids, all[i].enrolment)
		}
		removed, err := s.removeSet(s.as(w.user), "", ids...)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}

		// The world goes on.
		gone, again := map[string]bool{}, map[string]bool{}
		var story []string
		for range 1 + r.IntN(3) {
			m := goes[r.IntN(len(goes))]
			if gone[m] {
				continue
			}
			what := r.IntN(13)
			left, limited := w.room(m)
			if limited && r.IntN(3) > 0 {
				what = []int{0, 0, 6, 9, 10, 10, 12}[r.IntN(7)] // what matters to a place
				if then[m].state == "WAITLISTED" && r.IntN(2) == 0 {
					what = 10
				}
			}
			switch what {
			case 0:
				if limited && left > 0 {
					w.give(people[2], m)
				}
			case 1:
				if s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status <> 'CANCELLED'`, m) == 0 {
					gone[m] = true
					s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, m)
				}
			case 2, 3:
				x := later[r.IntN(len(later))]
				if s.count(`SELECT count(*)::integer FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, x) == 0 {
					continue
				}
				w.pick(w.user, x)
				if r.IntN(2) == 0 {
					w.accept(x)
				}
			case 4:
				// One of the removed modules by hand: an ordinary pick, and an old acceptance covers only what it covered.
				if again[m] {
					continue
				}
				want := w.picked(m, w.plan(), nil, accepted[m])
				again[m] = true
				if got := w.pick(w.user, m).Status.String()[len("ENROLMENT_STATUS_"):]; !slices.Contains(want, got) {
					t.Errorf("round %d %v: %s picked by hand is %s, want %v", round, story, w.titles[m], got, want)
				}
				if r.IntN(2) == 0 {
					w.accept(m)
				}
			case 5:
				w.rule(m, []string{"AGREEMENT", "GRADE_RANGE", "PREREQUISITE"}[r.IntN(3)])
			case 6:
				if limited {
					s.mustExec(`UPDATE module_offerings SET max_participants = greatest(1, max_participants + $2) WHERE offering_id = $1::uuid`, m, 1-2*r.IntN(2))
				}
			case 7:
				s.mustExec(`UPDATE module_offerings SET first_window = CASE WHEN first_window IS NOT NULL THEN 5 END, last_window = CASE WHEN last_window IS NOT NULL THEN 5 END,
					starts_at = CASE WHEN starts_at IS NOT NULL THEN time '14:45' END, ends_at = CASE WHEN ends_at IS NOT NULL THEN time '15:45' END WHERE offering_id = $1::uuid`, m)
			case 8:
				if len(stay) > 0 && m != mine[7] && stay[0] != mine[7] {
					s.mustExec(`UPDATE module_offerings o SET weekday = m.weekday, first_window = m.first_window, last_window = m.first_window FROM module_offerings m WHERE o.offering_id = $1::uuid AND m.offering_id = $2::uuid`, stay[0], m)
				}
			case 9:
				if !w.ran {
					w.runDraw()
				}
			case 10:
				// Everybody else leaves it.
				s.mustExec(`DELETE FROM enrolments en USING epoch_plans pl WHERE pl.plan_id = en.plan_id AND pl.student_id <> $1::uuid AND en.offering_id = $2::uuid`, w.student, m)
			}
			switch x := alternatives[m]; {
			case what == 11:
				w.attend(!w.attended)
			case what == 12 && x != "" && s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status <> 'CANCELLED'`, x) == 0:
				s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, x)
			}
			story = append(story, fmt.Sprint(what, ":", w.titles[m]))
		}

		// What the rule says now.
		now := w.plan()
		var back []planned
		for _, m := range goes {
			if !gone[m] && !again[m] {
				back = append(back, then[m].planned)
			}
		}
		want, exactly := map[string][]string{}, map[string]bool{}
		fresh := map[string][]string{}
		var asWere, anew []planned
		for _, p := range back {
			m := p.offering
			today, was := w.stands(m, slices.Concat(now, back)), then[m]
			for cause, n := range today {
				if n > was.stood[cause] {
					kind := map[string]string{"beside": "CLASH", "rule AGREEMENT": "RULE_AGREEMENT", "rule GRADE_RANGE": "RULE_GRADE", "rule PREREQUISITE": "RULE_PREREQUISITE"}
					name := kind[cause]
					if strings.HasPrefix(cause, "beside") {
						name = kind["beside"]
					}
					if !slices.Contains(fresh[m], name) {
						fresh[m] = append(fresh[m], name)
					}
				}
			}
			slices.Sort(fresh[m])
			left, limited := w.room(m)
			free := true
			switch {
			case p.trial || p.state == "PENDING":
			case p.state == "CONFIRMED":
				free = !limited || left > 0 || 1-left <= was.over
			case p.state == "REQUESTED":
				free = !w.drawn(m) && limited
			case p.state == "WAITLISTED":
				free = w.drawn(m) && s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED' AND draw_position = $2`, m, was.position) == 0
			}
			if p.trial || (free && today.coveredBy(was.stood)) {
				exactly[m] = true
				asWere = append(asWere, p)
			} else {
				anew = append(anew, p)
			}
		}
		for _, p := range anew {
			siblings := slices.DeleteFunc(slices.Clone(anew), func(x planned) bool { return x == p })
			allowed := []against{accepted[p.offering]}
			if p.state != "PENDING" {
				allowed = append(allowed, then[p.offering].stood)
			}
			want[p.offering] = w.picked(p.offering, slices.Concat(now, asWere), siblings, allowed...)
		}
		// A module back on the waitlist takes a place that is free by now, when nobody waits before her; the alternative of the draw goes back.
		promoted, returned := map[string]bool{}, map[string]bool{}
		linked := map[string]bool{}
		for _, p := range back {
			m, was := p.offering, then[p.offering]
			x := was.alt
			through := w.through(m, x)
			_, limited := w.room(m)
			linked[m] = through || (x != "" && limited && w.near(m)[x] && s.count(`SELECT count(*)::integer FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, x) == 1 && w.line(x) == "none")
			if left, _ := w.room(m); exactly[m] && p.state == "WAITLISTED" && w.drawn(m) &&
				left > s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED' AND draw_position < $2`, m, was.position) {
				promoted[m] = true
				if through {
					returned[x] = true
				}
			}
		}
		others := map[string]string{}
		for _, p := range now {
			others[p.offering] = w.line(p.offering)
		}
		confirmed := map[string]int{}
		for _, m := range goes {
			confirmed[m], _ = w.room(m)
		}

		got, err := s.undo(s.as(w.user), "", removed.RemovalId)
		if len(back) == 0 && len(gone) == 0 {
			continue // every one is back by hand: there is no removal any more
		}
		if err != nil {
			t.Fatalf("round %d %v: %v", round, story, err)
		}
		answer := map[string]*epochsv1.RestoredModule{}
		for _, m := range got.Modules {
			answer[m.Title] = m
		}
		for _, m := range goes {
			title, line, a := w.titles[m], w.line(m), answer[w.titles[m]]
			switch {
			case again[m]:
				if a != nil && !gone[m] {
					t.Errorf("round %d %v: %s was picked by hand and is in the answer", round, story, title)
				}
				continue
			case gone[m]:
				if line != "none" || a.GetBack() || a.GetMissing() != epochsv1.RestoreObstacle_RESTORE_OBSTACLE_OFFERING_GONE {
					t.Errorf("round %d %v: the cancelled %s: %s, %v", round, story, title, line, a)
				}
				seen["gone"]++
				continue
			case !a.GetBack():
				t.Errorf("round %d %v: %s is not back: %v", round, story, title, a)
				continue
			}
			was := then[m]
			state, _ := s.status(w.user, m)
			if exactly[m] {
				if was.trial {
					// A trial keeps its state and gains the new warnings.
					if !strings.HasPrefix(line, "CONFIRMED t") {
						t.Errorf("round %d %v: the trial %s is %q", round, story, title, line)
					}
				} else if promoted[m] {
					if state != "CONFIRMED" {
						t.Errorf("round %d %v: a place is free for %s, which is %q", round, story, title, line)
					}
					seen["promoted"]++
				} else if line != was.line {
					t.Errorf("round %d %v: %s was %q and is %q", round, story, title, was.line, line)
				}
				seen["as it was"]++
			} else {
				if !slices.Contains(want[m], state) {
					t.Errorf("round %d %v: %s was %q and is %q, want %v", round, story, title, was.line, line, want[m])
				}
				if strings.Contains(line, "over=") || strings.Contains(line, "CAPACITY") {
					t.Errorf("round %d %v: %s keeps an old exception: %q", round, story, title, line)
				}
				seen["new "+state]++
			}
			// The answer names what is different, and only that.
			alt := w.alternative(m)
			if want := map[bool]string{true: was.alt}[linked[m]]; (state == "WAITLISTED" || state == "REQUESTED") && alt != want {
				t.Errorf("round %d %v: the alternative of %s is %q, want %q (it was %q)", round, story, title, w.titles[alt], w.titles[want], w.titles[was.alt])
			}
			lostAlt := was.alt != "" && (!linked[m] || state == "PENDING")
			if lostAlt {
				seen["alternative gone"]++
			}
			if linked[m] && w.through(m, was.alt) {
				seen["alternative of the draw"]++
			}
			reasons := fresh[m]
			if state == "PENDING" && was.state != "PENDING" && len(reasons) == 0 {
				reasons = a.NewWarnings // it waits because of a module that came back with it
				if len(reasons) == 0 {
					t.Errorf("round %d %v: nobody says why %s waits", round, story, title)
				}
			}
			// "Bleibt angenommen" only where somebody accepted what is new, and the alternative that went back is named.
			covers := !was.trial && len(reasons) > 0 && strings.Contains(line, "dec=")
			if a.Accepted != covers || (covers && !w.stands(m, w.plan()).coveredBy(accepted[m])) || (a.AlternativeReturned != "") != (promoted[m] && returned[was.alt]) {
				t.Errorf("round %d %v: the answer about %s is %v; it is %q, accepted was %v", round, story, title, a, line, accepted[m])
			}
			moved := strings.Join(strings.Fields(slot(m))[:3], " ") != strings.Join(strings.Fields(was.slot)[:3], " ")
			if a.Status.String() != "ENROLMENT_STATUS_"+state || a.OldStatus.String() != "ENROLMENT_STATUS_"+was.state || int(a.Position) != w.rank(m) || int(a.OldPosition) != was.rank ||
				a.TimeChanged != moved || a.RoomChanged || a.Trial != was.trial || a.AlternativeGone != lostAlt || !slices.Equal(a.NewWarnings, reasons) {
				t.Errorf("round %d %v: the answer about %s is %v; it is %q at %d, was %q at %d, moved %v, alternative lost %v, new %v", round, story, title, a, line, w.rank(m), was.line, was.rank, moved, lostAlt, reasons)
			}
			// No place beyond the maximum that was not there before.
			if left, limited := w.room(m); limited && left < 0 && left < confirmed[m] && -left > was.over {
				t.Errorf("round %d %v: %s is %d over its maximum", round, story, title, -left)
			}
		}
		for m, line := range others {
			if returned[m] {
				line = "none"
			}
			if is := w.line(m); is != line {
				t.Errorf("round %d %v: %s was not removed and changed from %q to %q", round, story, w.titles[m], line, is)
			}
		}
		if state := s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, w.student, w.epoch); state != "DRAFT" {
			t.Errorf("round %d: the plan is %s", round, state)
		}
	}
	// The rounds reach every branch of the rule.
	for _, branch := range []string{"as it was", "gone", "new PENDING", "new REQUESTED", "new CONFIRMED", "new WAITLISTED", "promoted", "alternative gone", "alternative of the draw"} {
		if seen[branch] == 0 {
			t.Errorf("no round ended with %q: %v", branch, seen)
		}
	}
	t.Log(seen)
}

// UJ-15.E64 (Go side; REQ-CUST-ACAD-008): the cases that a comparison of warnings alone gets wrong, one by one.
func TestUndo_oldReasonsCoverNoNewCause(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	user := s.students(1)[0]
	nora, student := s.as(user), s.studentOf(user)
	coach := s.as(s.coachOf(student))
	math, draw, pots := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Zeichnen", 1, 4, 4, 0, true), s.offer("Töpfern", 1, 4, 4, 0, true)
	free := s.offer("Theater", 2, 4, 4, 0, true)
	id := func(offering string) string { return s.enrolmentsOf(student, offering)[0] }
	pick := func(offering string) string {
		t.Helper()
		got, err := s.enrol(nora, offering, "")
		if err != nil {
			t.Fatal(err)
		}
		return got.Enrolment.Status.String()[len("ENROLMENT_STATUS_"):]
	}
	accept := func(offering string) {
		t.Helper()
		if _, err := s.svc.DecideEnrolment(coach, &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: id(offering), Accept: true}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(offerings ...string) string {
		t.Helper()
		got, err := s.removeSet(nora, "", s.enrolmentsOf(student, offerings...)...)
		if err != nil || got.RemovalId == "" {
			t.Fatalf("%v %v", got, err)
		}
		return got.RemovalId
	}
	undo := func(ctx context.Context, on, removal string) *epochsv1.RestoredModule {
		t.Helper()
		got, err := s.undo(ctx, on, removal)
		if err != nil || len(got.Modules) != 1 {
			t.Fatalf("%v %v", got, err)
		}
		return got.Modules[0]
	}
	reset := func() {
		s.mustExec(`DELETE FROM enrolments`)
		s.mustExec(`DELETE FROM module_rules`)
	}
	is := func(name string, m *epochsv1.RestoredModule, offering, state string, warnings ...string) {
		t.Helper()
		if st, _ := s.status(user, offering); st != state || !slices.Equal(m.NewWarnings, warnings) {
			t.Errorf("%s: %s, %v", name, st, m)
		}
	}

	// The neighbour waited when Mathematik was removed; picked again under the same ID it is confirmed now.
	pick(math)
	pick(draw)
	removal := remove(math)
	remove(draw)
	if st := pick(draw); st != "CONFIRMED" {
		t.Fatalf("the neighbour: %s", st)
	}
	is("a neighbour that is confirmed now", undo(nora, "", removal), math, "PENDING", plans.WarnClash)

	// A rule that was added since, and a prerequisite that was lost since.
	reset()
	pick(free)
	removal = remove(free)
	s.mustExec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Theater'`)
	is("a new rule", undo(nora, "", removal), free, "PENDING", plans.WarnAgreement)
	reset()
	s.mustExec(`INSERT INTO module_rules (module_id, kind, requires_module_id) SELECT m.module_id, 'PREREQUISITE', q.module_id FROM modules m, modules q WHERE m.title = 'Theater' AND q.title = 'Zeichnen'`)
	s.mustExec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) SELECT $1::uuid, epoch_id, 'DRAFT', 16, 18, $2, $2 FROM epochs WHERE number = 1 ON CONFLICT DO NOTHING`, student, s.clock.Now())
	s.mustExec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) SELECT plan_id, $2::uuid, 'CONFIRMED', '{}', $3, $3 FROM epoch_plans pl JOIN epochs e USING (epoch_id)
		WHERE student_id = $1::uuid AND e.number = 1`, student, s.offerInEpoch(1, "Zeichnen", 5, 1, 1, 0), s.clock.Now())
	if st := pick(free); st != "CONFIRMED" {
		t.Fatalf("with the prerequisite: %s", st)
	}
	removal = remove(free)
	s.mustExec(`DELETE FROM enrolments WHERE plan_id IN (SELECT plan_id FROM epoch_plans JOIN epochs e USING (epoch_id) WHERE e.number = 1)`)
	is("a lost prerequisite", undo(nora, "", removal), free, "PENDING", plans.WarnPrerequisite)

	// The coach accepted the clash with Zeichnen. Töpfern is another cause, for a pick by hand and for an undo, also when the coach undoes.
	reset()
	pick(draw)
	pick(math)
	accept(math)
	remove(math)
	if st := pick(math); st != "CONFIRMED" {
		t.Errorf("the accepted clash again: %s", st)
	}
	remove(math)
	remove(draw)
	pick(pots)
	if st := pick(math); st != "PENDING" {
		t.Errorf("a clash nobody accepted, picked by hand: %s", st)
	}
	accept(math)
	got, err := s.removeSet(coach, student, id(math))
	if err != nil {
		t.Fatal(err)
	}
	remove(pots)
	pick(draw)
	is("a clash nobody accepted, undone by the coach", undo(coach, student, got.RemovalId), math, "PENDING", plans.WarnClash)
	if n := s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND decided_by IS NULL`, math); n != 1 {
		t.Error("the undo accepted a warning by itself")
	}

	// The night after its 24 hours a removal is forgotten: nothing personal is left, and the undo says that there is no such removal.
	reset()
	pick(free)
	removal = remove(free)
	job := s.id(`SELECT run_at::text FROM background_jobs WHERE kind = $1 ORDER BY run_at LIMIT 1`, plans.JobForgetRemovals)
	start := s.clock.Now()
	forget := func(after time.Duration) int {
		t.Helper()
		s.clock.Set(start.Add(after))
		if err := s.svc.ForgetRemovalsJob(t.Context(), jobs.Job{}); err != nil {
			t.Fatal(err)
		}
		return s.count(`SELECT count(*)::integer FROM enrolments WHERE coalesce(undo_id::text, undo_by::text, undo_status, undo_slot) IS NOT NULL OR undo_causes IS NOT NULL OR undo_version IS NOT NULL`)
	}
	if job == "" || forget(23*time.Hour) != 1 || forget(24*time.Hour) != 0 {
		t.Errorf("the memory of a removal (job %s)", job)
	}
	s.clock.Set(start)
	if _, err := s.undo(nora, "", removal); msg(err) != "removal" {
		t.Errorf("a forgotten removal: %v", err)
	}
}
