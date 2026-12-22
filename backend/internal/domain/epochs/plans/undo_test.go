package plans_test

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// inPlan is the state of a plan and what it holds, a line per enrolment: everything that *Rückgängig* must bring back.
func (s *site) inPlan(student string) string {
	s.t.Helper()
	return s.id(`
		SELECT coalesce(max(pl.state), '') || E'\n' || coalesce(string_agg(concat_ws(' ', en.offering_id, en.status, en.trial, en.warnings, 'note=' || en.student_note, 'alt=' || en.alternative_offering_id,
		       'pos=' || en.draw_position, 'by=' || en.entered_by, 'dec=' || en.decided_by, en.decided_at, en.decision_comment, 'over=' || en.override_reason, en.override_by, en.override_at, 'run=' || en.draw_run_id,
		       'goals=' || en.individual_goals::text), E'\n' ORDER BY en.offering_id) FILTER (WHERE en.offering_id IS NOT NULL), '')
		FROM epoch_plans pl LEFT JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status <> 'CANCELLED' WHERE pl.student_id = $1::uuid`, student)
}

// enrolmentsOf are the enrolment IDs of the offerings in her plan, in the order given.
func (s *site) enrolmentsOf(student string, offerings ...string) []string {
	s.t.Helper()
	var out []string
	for _, o := range offerings {
		out = append(out, s.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, student, o))
	}
	return out
}

func (s *site) coachOf(student string) string {
	s.t.Helper()
	return s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
}

func (s *site) removeSet(ctx context.Context, on string, ids ...string) (*epochsv1.RemoveEnrolmentsResponse, error) {
	return s.svc.RemoveEnrolments(ctx, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, EnrolmentIds: ids})
}

func (s *site) undo(ctx context.Context, on, removal string) (*epochsv1.RestoreEnrolmentsResponse, error) {
	return s.svc.RestoreEnrolments(ctx, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, RemovalId: removal})
}

// trialsBack counts the notices that tell a person her trial is back.
func (s *site) trialsBack(user string) int {
	s.t.Helper()
	return s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND position('trial_back'::bytea IN payload) > 0`, user, plans.KindStaffEnrolment)
}

// told is how the modules came back, by title: "PENDING", "PENDING changed" or "gone".
func told(got *epochsv1.RestoreEnrolmentsResponse) map[string]string {
	out := map[string]string{}
	for _, m := range got.GetModules() {
		how := "gone"
		if m.Back {
			how = m.Status.String()[len("ENROLMENT_STATUS_"):]
			if m.Changed {
				how += " changed"
			}
		}
		out[m.Title] = how
	}
	return out
}

// UJ-15.S25 UJ-15.S36 UJ-15.S63 UJ-15.E63 UJ-15.E64 (Go side; REQ-CUST-ACAD-008): whatever a window holds, *Frei lassen* or a swap followed by
// *Rückgängig* leaves the plan exactly as it was while nothing else changed: for the student, and for her coach in a plan she confirmed.
func TestUndo_bringsThePlanBackAsItWas(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	user := s.students(1)[0]
	student := s.studentOf(user)
	coach := s.coachOf(student)
	// Mon W4, W5 and W4–W5, and an extra window with two that follow each other and one over both.
	w4, w4b, w4c := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Zeichnen", 1, 4, 4, 0, true), s.offer("Töpfern", 1, 4, 4, 0, true)
	limited := s.offer("Töpfern", 1, 4, 4, 6, true)
	w5, long := s.offer("Geschichte: Entdeckungen", 1, 5, 5, 0, true), s.offer("Theater", 1, 4, 5, 0, true)
	early, late, evening := s.offerOwn("Zeichnen", 1, "17:00", "17:45"), s.offerOwn("Theater", 1, "17:45", "18:30"), s.offerOwn("Töpfern", 1, "17:00", "18:30")

	// put brings a picked enrolment into the state of a case; $2 is the coach, $3 the time.
	put := map[string]string{
		"pending":    `SET status = 'PENDING', warnings = '{RULE_AGREEMENT}', student_note = 'Ich habe gefragt.'`,
		"accepted":   `SET status = 'CONFIRMED', warnings = '{RULE_AGREEMENT}', decided_by = $2::uuid, decided_at = $3, decision_comment = 'In Ordnung'`,
		"waitlisted": `SET status = 'WAITLISTED', draw_position = 3`,
		"over":       `SET status = 'CONFIRMED', override_reason = 'Ausnahme', override_by = $2::uuid, override_at = $3`,
	}
	type hold struct{ offering, as string }
	for _, c := range []struct {
		name string
		held []hold
		pick string // the offering that replaces; empty: Frei lassen
		goes []string
	}{
		{"one", []hold{{w4, ""}}, "", []string{w4}},
		{"one over two windows", []hold{{long, ""}}, "", []string{long}},
		{"one that waits, with a note", []hold{{w4, "pending"}}, "", []string{w4}},
		{"one accepted with a comment", []hold{{w4, "accepted"}}, "", []string{w4}},
		{"a trial", []hold{{w4, "trial"}}, "", []string{w4}},
		{"one on the waitlist", []hold{{limited, "waitlisted"}}, "", []string{limited}},
		{"one asked for", []hold{{limited, ""}}, "", []string{limited}},
		{"one asked for with an alternative", []hold{{limited, "alternative"}}, "", []string{limited}},
		{"one over the maximum", []hold{{limited, "over"}}, "", []string{limited}},
		{"one that staff entered", []hold{{w4, "staff"}}, "", []string{w4}},
		{"two, the second waits", []hold{{w4, ""}, {w4b, ""}}, "", []string{w4, w4b}},
		{"two, the second accepted", []hold{{w4, ""}, {w4b, "accepted"}}, "", []string{w4, w4b}},
		{"two, one a trial", []hold{{w4, ""}, {w4b, "trial"}}, "", []string{w4, w4b}},
		{"two that follow each other", []hold{{early, ""}, {late, ""}}, "", []string{early, late}},
		{"three", []hold{{w4, ""}, {w4b, ""}, {w4c, "accepted"}}, "", []string{w4, w4b, w4c}},
		{"three over two windows", []hold{{w4, ""}, {w5, ""}, {long, "asked"}}, "", []string{w4, w5, long}},
		{"one of two", []hold{{w4, ""}, {w4b, ""}}, "", []string{w4}},
		{"the waiting one of two", []hold{{w4, ""}, {w4b, ""}}, "", []string{w4b}},
		{"a swap", []hold{{w4, ""}}, w4b, []string{w4}},
		{"a swap of one that waits", []hold{{w4, "pending"}}, w4b, []string{w4}},
		{"a swap of a trial", []hold{{w4, "trial"}}, w4b, []string{w4}},
		{"a swap of one on the waitlist", []hold{{limited, "waitlisted"}}, w4b, []string{limited}},
		{"a swap of one over two windows", []hold{{long, ""}}, w4, []string{long}},
		{"a swap over two windows", []hold{{w4, ""}, {w5, ""}}, long, []string{w4, w5}},
		{"a swap over two windows, the second accepted", []hold{{w4, "trial"}, {w5, "accepted"}}, long, []string{w4, w5}},
		{"a swap in an extra window", []hold{{evening, ""}}, early, []string{evening}},
	} {
		for who, by := range map[string]string{"student": user, "coach": coach} {
			for _, backwards := range []bool{false, true} {
				s.mustExec(`DELETE FROM enrolments`)
				s.mustExec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, student)
				for _, h := range c.held {
					var err error
					switch h.as {
					case "trial":
						_, err = s.trial(s.as(user), h.offering, "")
					case "asked":
						// Over both of its windows: a pick would take W5 out, so it is put there as a decision left it.
						s.mustExec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) SELECT plan_id, $1::uuid, 'PENDING', '{CLASH}', $2, $2 FROM epoch_plans WHERE student_id = $3::uuid`,
							h.offering, s.clock.Now(), student)
					case "alternative":
						_, err = s.svc.Enrol(s.as(user), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: h.offering, AlternativeOfferingId: w4b})
					case "staff":
						_, err = s.svc.Enrol(s.as(coach), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: h.offering})
					default:
						_, err = s.enrol(s.as(user), h.offering, "")
					}
					if err != nil {
						t.Fatalf("%s, %s: %v", c.name, h.as, err)
					}
					if sql := put[h.as]; sql != "" {
						s.mustExec(`UPDATE enrolments `+sql+` WHERE offering_id = $1::uuid AND $2::uuid IS NOT NULL AND $3::timestamptz IS NOT NULL`, h.offering, coach, s.clock.Now())
					}
				}
				ctx, on := s.as(by), ""
				if who == "coach" {
					on = student
					s.mustExec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
				}
				before, ids, removal := s.inPlan(student), s.enrolmentsOf(student, c.goes...), ""
				if c.pick == "" {
					if backwards {
						slices.Reverse(ids)
					}
					got, err := s.removeSet(ctx, on, ids...)
					// The coach removes from a confirmed plan at once; the workload is a hint in the answer.
					if err != nil || !slices.Equal(got.RemovedEnrolmentIds, ids) || got.Plan == nil || (who == "student" && len(got.Warnings) != 0) {
						t.Fatalf("%s by the %s: %v %v", c.name, who, got, err)
					}
					removal = got.RemovalId
				} else {
					got, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: on, OfferingId: c.pick, ReplaceEnrolmentId: ids[0]})
					if err != nil {
						t.Fatalf("%s by the %s: %v", c.name, who, err)
					}
					gone := slices.Sorted(slices.Values(got.RemovedEnrolmentIds))
					if !slices.Equal(gone, slices.Sorted(slices.Values(ids))) || len(got.Enrolment.Warnings) != 0 {
						t.Fatalf("%s by the %s: removed %v, want %v (%v)", c.name, who, gone, ids, got.Enrolment.Warnings)
					}
					removal = got.RemovalId
				}
				if s.inPlan(student) == before {
					t.Fatalf("%s: nothing changed", c.name)
				}
				back, err := s.undo(ctx, on, removal)
				if err != nil || len(back.Modules) != len(ids) || back.Plan == nil || slices.ContainsFunc(back.Modules, func(m *epochsv1.RestoredModule) bool { return !m.Back || m.Changed }) {
					t.Fatalf("%s by the %s, back: %v %v", c.name, who, back, err)
				}
				if after := s.inPlan(student); after != before {
					t.Errorf("%s by the %s (backwards %v)\nbefore:\n%s\nafter:\n%s", c.name, who, backwards, before, after)
				}
			}
		}
	}
}

// UJ-15.E64 (Go side; REQ-CUST-ACAD-008): the rule of an undo on random plans, removals and other people's doings in between. A module that
// nothing touched is exactly as it was; a new choice at its time makes it wait for a decision; a place that went to somebody else is asked for
// again; an offering that is gone stays out. No offering ends with more places than it had or its maximum, and nothing else in the plan moves.
func TestUndo_ruleOnRandomPlans(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	user := people[0]
	nora, student := s.as(user), s.studentOf(user)
	type module struct {
		id, title  string
		day        int
		start, end string
		max        int
	}
	titles := map[string]string{}
	add := func(day, first, last, max int, title string) module {
		m := module{id: s.offer(title, day, first, last, max, true), title: title, day: day, max: max}
		if err := s.pool.QueryRow(t.Context(), `
			SELECT to_char(f.starts_at, 'HH24:MI'), to_char(l.ends_at, 'HH24:MI') FROM module_offerings o
			JOIN time_windows f ON f.grid_id = o.grid_id AND f.weekday = o.weekday AND f.position = o.first_window
			JOIN time_windows l ON l.grid_id = o.grid_id AND l.weekday = o.weekday AND l.position = o.last_window
			WHERE o.offering_id = $1::uuid`, m.id).Scan(&m.start, &m.end); err != nil {
			t.Fatal(err)
		}
		s.mustExec(`UPDATE module_offerings SET group_label = $2 WHERE offering_id = $1::uuid`, m.id, fmt.Sprint("G", len(titles)))
		m.title = fmt.Sprint(title, " · G", len(titles))
		titles[m.id] = m.title
		return m
	}
	mine := []module{add(1, 4, 4, 0, "Mathematik: Prozentrechnen"), add(1, 4, 4, 0, "Zeichnen"), add(1, 5, 5, 0, "Geschichte: Entdeckungen"),
		add(2, 4, 4, 1, "Töpfern"), add(2, 5, 5, 2, "Töpfern"), add(4, 4, 5, 0, "Theater"), add(4, 1, 1, 1, "Zeichnen")}
	later := []module{add(1, 4, 4, 0, "Töpfern"), add(1, 5, 5, 0, "Töpfern"), add(2, 4, 4, 0, "Zeichnen"), add(4, 5, 5, 0, "Zeichnen")}
	line := func(offering string) string {
		return s.id(`SELECT coalesce((SELECT concat_ws(' ', en.status, en.trial, en.warnings, en.student_note, en.draw_position, en.decided_by) FROM enrolments en JOIN epoch_plans pl USING (plan_id)
			WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.status <> 'CANCELLED'), 'none')`, student, offering)
	}
	places := func(offering string) int {
		return s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, offering)
	}
	seen := map[string]int{}
	for round := range 120 {
		r := rand.New(rand.NewPCG(uint64(round), 7))
		s.mustExec(`DELETE FROM enrolments`)
		s.mustExec(`UPDATE module_offerings SET status = 'RELEASED' WHERE status = 'CANCELLED'`)
		give := func(who, offering string) {
			if _, err := s.enrol(s.as(who), offering, ""); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
			s.mustExec(`UPDATE enrolments en SET status = 'CONFIRMED' FROM epoch_plans pl WHERE pl.plan_id = en.plan_id AND pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, s.studentOf(who), offering)
		}
		var held []module
		for _, m := range mine {
			if r.IntN(3) == 0 {
				continue
			}
			held = append(held, m)
			if m.max > 1 && r.IntN(2) == 0 {
				give(people[1], m.id)
			}
			if m.max > 0 && r.IntN(2) == 0 {
				give(user, m.id)
			} else if _, err := s.enrol(nora, m.id, ""); err != nil {
				t.Fatal(err)
			}
		}
		if len(held) == 0 {
			continue
		}
		r.Shuffle(len(held), func(i, j int) { held[i], held[j] = held[j], held[i] })
		goes := held[:1+r.IntN(len(held))]
		var ids []string
		before, had, others := map[string]string{}, map[string]int{}, map[string]int{}
		for _, m := range held {
			before[m.id], had[m.id] = line(m.id), places(m.id)
		}
		for _, m := range goes {
			ids = append(ids, s.enrolmentsOf(student, m.id)[0])
		}
		removed, err := s.removeSet(nora, "", ids...)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		for _, m := range goes {
			others[m.id] = places(m.id)
		}
		// The world goes on: a place is taken, an offering is cancelled, she picks something else, or nothing happens.
		gone, picked := map[string]bool{}, []module{}
		for range r.IntN(4) {
			m := goes[r.IntN(len(goes))]
			switch r.IntN(3) {
			case 0:
				if m.max > 0 && places(m.id) < m.max && !gone[m.id] {
					who := people[2]
					if s.count(`SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, s.studentOf(who), m.id) == 0 {
						give(who, m.id)
					}
				}
			case 1:
				gone[m.id] = true
				s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, m.id)
			case 2:
				x := later[r.IntN(len(later))]
				if _, err := s.enrol(nora, x.id, ""); err != nil {
					t.Fatalf("round %d: %v", round, err)
				}
				picked = append(picked, x)
			}
		}
		rest := map[string]string{}
		for _, m := range slices.Concat(held[len(goes):], later) {
			rest[m.id] = line(m.id)
		}
		lost := map[string]bool{}
		for _, m := range goes {
			lost[m.id] = places(m.id) > others[m.id]
		}
		got, err := s.undo(nora, "", removed.RemovalId)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		how := told(got)
		for _, m := range goes {
			after, want := line(m.id), ""
			clash := slices.ContainsFunc(picked, func(x module) bool { return x.day == m.day && x.start < m.end && m.start < x.end })
			held := strings.HasPrefix(before[m.id], "CONFIRMED") && m.max > 0
			switch {
			case gone[m.id]:
				want = "gone"
				if after != "none" {
					t.Errorf("round %d: %s is back although it is cancelled", round, m.title)
				}
			case clash:
				want = "PENDING changed"
				if !strings.HasPrefix(after, "PENDING") {
					t.Errorf("round %d: %s beside a new choice: %s", round, m.title, after)
				}
			case held && lost[m.id]:
				want = "REQUESTED changed"
				if !strings.HasPrefix(after, "REQUESTED") {
					t.Errorf("round %d: the lost place of %s: %s", round, m.title, after)
				}
			default:
				if after != before[m.id] {
					t.Errorf("round %d: %s was %q and is %q", round, m.title, before[m.id], after)
				}
				want = s.id(`SELECT status FROM enrolments WHERE enrolment_id = $1::uuid`, s.enrolmentsOf(student, m.id)[0])
			}
			if how[m.title] != want {
				t.Errorf("round %d: the answer says %q of %s, want %q", round, how[m.title], m.title, want)
			}
			if n := places(m.id); m.max > 0 && n > max(m.max, had[m.id]) {
				t.Errorf("round %d: %d places of %d in %s", round, n, m.max, m.title)
			}
			seen[want]++
		}
		for id, was := range rest {
			if now := line(id); now != was {
				t.Errorf("round %d: %s was not removed and changed from %q to %q", round, titles[id], was, now)
			}
		}
	}
	// The rounds reach every branch of the rule.
	for _, want := range []string{"gone", "PENDING changed", "REQUESTED changed", "CONFIRMED", "REQUESTED", "PENDING"} {
		if seen[want] == 0 {
			t.Errorf("no round ended with %q: %v", want, slices.Sorted(maps.Keys(seen)))
		}
	}
}

// UJ-15.E64 (Go side; REQ-CUST-ACAD-047): a pick over two windows takes along only a normal choice of the second one, says so before, and
// never touches a whole-year series; a pick of a whole-year series replaces nothing; RemoveEnrolments refuses one epoch of a series as a whole.
func TestPick_overAWholeYearSeries(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	user := s.students(1)[0]
	nora, student := s.as(user), s.studentOf(user)
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
	series := func(first int) string {
		here := s.offerInEpoch(2, "Zeichnen", 1, first, first, 0)
		if err := s.wholeSeries(here, s.offerInEpoch(3, "Zeichnen", 1, first, first, 0)); err != nil {
			t.Fatal(err)
		}
		return here
	}
	year4, year5 := series(4), series(5)
	w4, w5, long := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Geschichte: Entdeckungen", 1, 5, 5, 0, true), s.offer("Theater", 1, 4, 5, 0, true)
	pending, confirmed := epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED

	for _, c := range []struct {
		name    string
		held    []string
		pick    string
		replace string
		goes    []string // the clashes the page names as going
		clashes int      // the clashes that stay
		removed []string
		state   epochsv1.EnrolmentStatus
	}{
		{"a series in the first window", []string{year4, w5}, long, "", []string{w5}, 1, []string{w5}, pending},
		{"a series in the second window", []string{w4, year5}, long, w4, nil, 2, []string{w4}, pending},
		{"a normal one in the second window only", []string{w5}, long, "", []string{w5}, 0, []string{w5}, confirmed},
		{"a series over a normal one", []string{w4}, year4, "", nil, 1, nil, pending},
	} {
		s.mustExec(`DELETE FROM enrolments`)
		for _, o := range c.held {
			if _, err := s.enrol(nora, o, ""); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
		}
		info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: c.pick})
		if err != nil {
			t.Fatal(err)
		}
		var goes []string
		for _, w := range info.ClashWith {
			if w.Goes {
				goes = append(goes, w.EnrolmentId)
			}
		}
		if !slices.Equal(goes, s.enrolmentsOf(student, c.goes...)) || len(info.ClashWith)-len(goes) != c.clashes || slices.Contains(info.Warnings, plans.WarnClash) != (c.clashes > 0) {
			t.Errorf("%s: the page says %v %v", c.name, info.ClashWith, info.Warnings)
		}
		replace := ""
		if c.replace != "" {
			replace = s.enrolmentsOf(student, c.replace)[0]
		}
		got, err := s.enrol(nora, c.pick, replace)
		if err != nil || got.Enrolment.Status != c.state || !slices.Equal(got.RemovedEnrolmentIds, s.enrolmentsOf(student, c.removed...)) {
			t.Errorf("%s: %v %v", c.name, got, err)
		}
	}

	s.mustExec(`DELETE FROM enrolments`)
	for _, o := range []string{year4, w5} {
		if _, err := s.enrol(nora, o, ""); err != nil {
			t.Fatal(err)
		}
	}
	before := s.inPlan(student)
	if _, err := s.svc.RemoveEnrolments(nora, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), EnrolmentIds: s.enrolmentsOf(student, w5, year4)}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("a set with one epoch of a series: %v", err)
	}
	if s.inPlan(student) != before {
		t.Error("the refused set removed something")
	}
}

// UJ-15.E64 (Go side): the single cases around the rule: who may undo what and how long, a lost place after the draw, a replacement that was
// rejected, a trial beside a new choice, and the refusals of a confirmed plan and a closed window.
func TestUndo_limits(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	user := people[0]
	nora, student := s.as(user), s.studentOf(user)
	coach := s.as(s.coachOf(student))
	w4, long := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Theater", 1, 4, 5, 0, true)
	w4b, limited := s.offer("Zeichnen", 1, 4, 4, 0, true), s.offer("Töpfern", 2, 4, 4, 1, true)
	const math = "Mathematik: Prozentrechnen"
	hold := func(offerings ...string) []string {
		t.Helper()
		s.mustExec(`DELETE FROM enrolments`)
		for _, o := range offerings {
			if _, err := s.enrol(nora, o, ""); err != nil {
				t.Fatal(err)
			}
		}
		return s.enrolmentsOf(student, offerings...)
	}
	remove := func(ctx context.Context, on string, ids ...string) string {
		t.Helper()
		got, err := s.removeSet(ctx, on, ids...)
		if err != nil || got.RemovalId == "" {
			t.Fatalf("removing: %v %v", got, err)
		}
		return got.RemovalId
	}
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// None can come back: a swap keeps the new choice, and nothing changes.
	ids := hold(w4)
	swapped, err := s.enrol(nora, w4b, ids[0])
	must(swapped, err)
	s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, w4)
	before := s.inPlan(student)
	if got, err := s.undo(nora, "", swapped.RemovalId); err != nil || got.Plan != nil || told(got)[math] != "gone" || s.inPlan(student) != before {
		t.Errorf("a swap that stays: %v %v", got, err)
	}
	s.mustExec(`UPDATE module_offerings SET status = 'RELEASED' WHERE offering_id = $1::uuid`, w4)

	// The replacement was rejected meanwhile: its rejection stands, and the old choice comes back.
	ids = hold(w4)
	before = s.inPlan(student)
	swapped, err = s.enrol(nora, w4b, ids[0])
	must(swapped, err)
	s.mustExec(`UPDATE enrolments SET status = 'REJECTED', decision_comment = 'Nein' WHERE offering_id = $1::uuid`, w4b)
	if got, err := s.undo(nora, "", swapped.RemovalId); err != nil || told(got)[math] != "CONFIRMED" {
		t.Errorf("a rejected replacement: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*)::integer FROM enrolments WHERE status = 'REJECTED'`); n != 1 {
		t.Errorf("the rejection is gone")
	}
	s.mustExec(`DELETE FROM enrolments WHERE status = 'REJECTED'`)
	if after := s.inPlan(student); after != before {
		t.Errorf("a rejected replacement\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// Withdraw names its removal too, and a trial comes back as a trial, also beside a new choice; the family reads it as a trial.
	hold()
	must(s.trial(nora, w4, ""))
	out, err := s.svc.Withdraw(coach, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: student, EnrolmentId: s.enrolmentsOf(student, w4)[0]})
	must(out, err)
	must(s.enrol(nora, w4b, ""))
	if got, err := s.undo(coach, student, out.RemovalId); err != nil || told(got)[math] != "CONFIRMED changed" {
		t.Errorf("a trial beside a new choice: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND trial AND status = 'CONFIRMED' AND warnings @> '{CLASH}'`, w4); n != 1 {
		t.Error("the trial is not a trial any more")
	}
	if n := s.trialsBack(user); n != 1 {
		t.Errorf("%d notices of the trial", n)
	}

	// Only the person who removed it, once, and only for a day.
	ids = hold(w4)
	removal := remove(coach, student, ids...)
	if _, err := s.undo(nora, "", removal); code(err) != codes.NotFound || msg(err) != "removal" {
		t.Errorf("removed by the coach: %v", err)
	}
	must(s.undo(coach, student, removal))
	if _, err := s.undo(coach, student, removal); code(err) != codes.NotFound {
		t.Errorf("twice: %v", err)
	}
	removal = remove(nora, "", s.enrolmentsOf(student, w4)...)
	start := s.clock.Now()
	s.clock.Set(start.Add(25 * time.Hour))
	if got, err := s.undo(nora, "", removal); err != nil || got.Plan != nil || told(got)[math] != "gone" {
		t.Errorf("a day later: %v %v", got, err)
	}
	s.clock.Set(start)
	// One of the two was picked again by hand: only the other comes back.
	ids = hold(w4, long)
	removal = remove(nora, "", ids...)
	must(s.enrol(nora, w4, ""))
	if got, err := s.undo(nora, "", removal); err != nil || len(got.Modules) != 1 || told(got)["Theater"] != "PENDING" {
		t.Errorf("one picked again: %v %v", got, err)
	}

	// Wrong input and foreign plans.
	other := s.as(people[1])
	many := make([]string, 21)
	for i := range many {
		many[i] = key()
	}
	removal = remove(nora, "", ids[0])
	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"nothing to remove":  {second(s.removeSet(nora, "")), codes.InvalidArgument},
		"a malformed ID":     {second(s.removeSet(nora, "", "x")), codes.InvalidArgument},
		"too many":           {second(s.removeSet(nora, "", many...)), codes.InvalidArgument},
		"another's plan":     {second(s.removeSet(other, "", ids[1])), codes.NotFound},
		"an unknown one":     {second(s.removeSet(nora, "", ids[1], key())), codes.NotFound},
		"another's student":  {second(s.removeSet(other, student, ids[1])), codes.PermissionDenied},
		"nobody signed in":   {second(s.removeSet(t.Context(), "", ids[1])), codes.Unauthenticated},
		"a malformed undo":   {second(s.undo(nora, "", "x")), codes.InvalidArgument},
		"an unknown removal": {second(s.undo(nora, "", key())), codes.NotFound},
		"another's removal":  {second(s.undo(other, "", removal)), codes.NotFound},
		"for another":        {second(s.undo(other, student, removal)), codes.PermissionDenied},
		"nobody undoes":      {second(s.undo(t.Context(), "", removal)), codes.Unauthenticated},
	} {
		if code(c.err) != c.want {
			t.Errorf("%s: %v", name, c.err)
		}
	}

	// The only place of a drawn offering went to the next one: she is on the waitlist, and the answer says it. Her position there is
	// hers again while nobody took it.
	s.mustExec(`DELETE FROM enrolments`)
	for _, p := range people {
		must(s.enrol(s.as(p), limited, ""))
	}
	epoch, closes := s.closes()
	must(nil, s.draw(closes))
	s.mustExec(`UPDATE epochs SET enrolment_window = tstzrange(lower(enrolment_window), upper(enrolment_window) + interval '3 days') WHERE epoch_id = $1::uuid`, epoch)
	by := map[int]string{}
	for _, p := range people {
		_, pos := s.status(p, limited)
		by[pos] = p
	}
	last := slices.Max(slices.Collect(maps.Keys(by)))
	waits := s.studentOf(by[last])
	before = s.inPlan(waits)
	removal = remove(s.as(by[last]), "", s.enrolmentsOf(waits, limited)...)
	if got, err := s.undo(s.as(by[last]), "", removal); err != nil || told(got)["Töpfern"] != "WAITLISTED" || s.inPlan(waits) != before {
		t.Errorf("the position on the waitlist: %v %v\n%s\n%s", got, err, before, s.inPlan(waits))
	}
	winner := by[slices.Min(slices.Collect(maps.Keys(by)))]
	if st, _ := s.status(winner, limited); st != "CONFIRMED" {
		t.Fatalf("the first of the draw: %s", st)
	}
	removal = remove(s.as(winner), "", s.enrolmentsOf(s.studentOf(winner), limited)...)
	if got, err := s.undo(s.as(winner), "", removal); err != nil || told(got)["Töpfern"] != "WAITLISTED changed" {
		t.Errorf("the lost place: %v %v", got, err)
	}
	if st, pos := s.status(winner, limited); st != "WAITLISTED" || pos <= last || s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, limited) != 1 {
		t.Errorf("the lost place: %s %d", st, pos)
	}

	// A confirmed plan is binding, and after the window a set with a confirmed enrolment is held back as a whole.
	ids = hold(w4, long)
	removal = remove(nora, "", ids[1])
	s.mustExec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
	if _, err := s.removeSet(nora, "", ids[0]); msg(err) != plans.ReasonPlanConfirmed {
		t.Errorf("a confirmed plan: %v", err)
	}
	if _, err := s.undo(nora, "", removal); msg(err) != plans.ReasonPlanConfirmed {
		t.Errorf("back into a confirmed plan: %v", err)
	}
	// The coach removes at once and is told of the workload; the school admin is held back until she gives a reason.
	if got, err := s.removeSet(s.schoolAdmin(), student, ids[0]); err != nil || got.RemovalId != "" || !slices.Equal(got.Warnings, []string{plans.WarnWorkloadLow}) || got.MinTenths == 0 {
		t.Errorf("the school admin below the minimum: %v %v", got, err)
	}
	if got, err := s.removeSet(coach, student, ids[0]); err != nil || got.RemovalId == "" || !slices.Equal(got.Warnings, []string{plans.WarnWorkloadLow}) || got.MinTenths == 0 {
		t.Errorf("the coach below the minimum: %v %v", got, err)
	}
	s.mustExec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, student)
	ids = hold(w4, long)
	removal = remove(nora, "", ids[1])
	_, closes = s.closes()
	s.clock.Set(closes.Add(time.Minute))
	before = s.inPlan(student)
	if got, err := s.removeSet(nora, "", ids[0]); err != nil || got.Plan != nil || len(got.RemovedEnrolmentIds) != 0 || !slices.Equal(got.Warnings, []string{plans.WarnWindowClosed}) || s.inPlan(student) != before {
		t.Errorf("after the window: %v %v", got, err)
	}
	if _, err := s.undo(nora, "", removal); code(err) != codes.FailedPrecondition || msg(err) != "window_closed" {
		t.Errorf("back after the window: %v", err)
	}
}
