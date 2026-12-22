package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// inPlan is what a plan holds, a line per enrolment: everything that *Rückgängig* must bring back.
func (s *site) inPlan(student string) string {
	s.t.Helper()
	return s.id(`
		SELECT coalesce(string_agg(concat_ws(' ', en.offering_id, en.status, en.trial, en.warnings, 'note=' || en.student_note, 'alt=' || en.alternative_offering_id,
		       'pos=' || en.draw_position, 'by=' || en.entered_by, 'dec=' || en.decided_by, en.decided_at, en.decision_comment, 'over=' || en.override_reason,
		       'goals=' || en.individual_goals::text), E'\n' ORDER BY en.offering_id), 'empty')
		FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.status <> 'CANCELLED'`, student)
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

// UJ-15.S25 UJ-15.S63 UJ-15.E63 UJ-15.E64 (Go side; REQ-CUST-ACAD-008): whatever a window holds, *Frei lassen* or a swap followed by
// *Rückgängig* leaves the plan exactly as it was, for the student and for her coach, whatever order the enrolments are named in.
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
				for _, h := range c.held {
					var err error
					if h.as == "trial" {
						_, err = s.trial(s.as(user), h.offering, "")
					} else if h.as == "asked" {
						// Over both of its windows: a pick would take W5 out, so it is put there as a decision left it.
						s.mustExec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) SELECT plan_id, $1::uuid, 'PENDING', '{CLASH}', $2, $2 FROM epoch_plans WHERE student_id = $3::uuid`,
							h.offering, s.clock.Now(), student)
					} else {
						_, err = s.enrol(s.as(user), h.offering, "")
					}
					if err != nil {
						t.Fatalf("%s: %v", c.name, err)
					}
					switch h.as {
					case "pending":
						s.mustExec(`UPDATE enrolments SET status = 'PENDING', warnings = '{RULE_AGREEMENT}', student_note = 'Ich habe gefragt.' WHERE offering_id = $1::uuid`, h.offering)
					case "accepted":
						s.mustExec(`UPDATE enrolments SET status = 'CONFIRMED', warnings = '{RULE_AGREEMENT}', decided_by = $2::uuid, decided_at = $3, decision_comment = 'In Ordnung' WHERE offering_id = $1::uuid`,
							h.offering, coach, s.clock.Now())
					case "waitlisted":
						s.mustExec(`UPDATE enrolments SET status = 'WAITLISTED', draw_position = 3 WHERE offering_id = $1::uuid`, h.offering)
					}
				}
				before, ids := s.inPlan(student), s.enrolmentsOf(student, c.goes...)
				ctx, on, instead := s.as(by), "", ""
				if who == "coach" {
					on = student
				}
				if c.pick == "" {
					got, err := s.svc.RemoveEnrolments(ctx, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, EnrolmentIds: ids})
					if err != nil || len(got.Warnings) != 0 || !slices.Equal(got.RemovedEnrolmentIds, ids) || got.Plan == nil {
						t.Fatalf("%s by the %s: %v %v", c.name, who, got, err)
					}
				} else {
					got, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: on, OfferingId: c.pick, ReplaceEnrolmentId: ids[0]})
					if err != nil {
						t.Fatalf("%s by the %s: %v", c.name, who, err)
					}
					gone := slices.Sorted(slices.Values(got.RemovedEnrolmentIds))
					if !slices.Equal(gone, slices.Sorted(slices.Values(ids))) || len(got.Enrolment.Warnings) != 0 {
						t.Fatalf("%s by the %s: removed %v, want %v (%v)", c.name, who, gone, ids, got.Enrolment.Warnings)
					}
					instead = got.Enrolment.Id
				}
				if s.inPlan(student) == before {
					t.Fatalf("%s: nothing changed", c.name)
				}
				order := slices.Clone(ids)
				if backwards {
					slices.Reverse(order)
				}
				back, err := s.svc.RestoreEnrolments(ctx, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, EnrolmentIds: order, InsteadEnrolmentId: instead})
				if err != nil || len(back.NotRestoredTitles) != 0 || !slices.Equal(back.RestoredEnrolmentIds, order) || back.Plan == nil {
					t.Fatalf("%s by the %s, back: %v %v", c.name, who, back, err)
				}
				if after := s.inPlan(student); after != before {
					t.Errorf("%s by the %s (backwards %v)\nbefore:\n%s\nafter:\n%s", c.name, who, backwards, before, after)
				}
			}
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

// UJ-15.E64 (Go side): what cannot come back stays out and is named, the others come back; when none can, nothing changes. A place that
// went to somebody else becomes the waitlist, and an undo is refused where a pick is.
func TestUndo_whatCannotComeBack(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	user := people[0]
	nora, student := s.as(user), s.studentOf(user)
	w4, w5, long := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Geschichte: Entdeckungen", 1, 5, 5, 0, true), s.offer("Theater", 1, 4, 5, 0, true)
	w4b, limited := s.offer("Zeichnen", 1, 4, 4, 0, true), s.offer("Töpfern", 2, 4, 4, 1, true)
	remove := func(ctx context.Context, on string, ids ...string) (*epochsv1.RemoveEnrolmentsResponse, error) {
		return s.svc.RemoveEnrolments(ctx, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, EnrolmentIds: ids})
	}
	restore := func(ctx context.Context, on, instead string, ids ...string) (*epochsv1.RestoreEnrolmentsResponse, error) {
		return s.svc.RestoreEnrolments(ctx, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: on, EnrolmentIds: ids, InsteadEnrolmentId: instead})
	}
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
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// One offering is cancelled meanwhile: the other comes back, the lost one is named.
	ids := hold(w4, w5)
	must(remove(nora, "", ids...))
	s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, w4)
	got, err := restore(nora, "", "", ids...)
	if err != nil || !slices.Equal(got.RestoredEnrolmentIds, ids[1:]) || !slices.Equal(got.NotRestoredTitles, []string{"Mathematik: Prozentrechnen"}) || got.Plan == nil {
		t.Errorf("one lost: %v %v", got, err)
	}
	s.mustExec(`UPDATE module_offerings SET status = 'RELEASED' WHERE offering_id = $1::uuid`, w4)

	// A choice made since then holds the window: it stays, and the old one is not put beside it without a warning.
	ids = hold(w4)
	must(remove(nora, "", ids...))
	must(s.enrol(nora, w4b, ""))
	before := s.inPlan(student)
	if got, err := restore(nora, "", "", ids...); err != nil || got.Plan != nil || len(got.RestoredEnrolmentIds) != 0 || !slices.Equal(got.NotRestoredTitles, []string{"Mathematik: Prozentrechnen"}) {
		t.Errorf("a new choice: %v %v", got, err)
	}
	// A swap none of whose old choices can come back keeps the new one.
	ids = hold(w4)
	swapped, err := s.enrol(nora, w4b, ids[0])
	must(swapped, err)
	s.mustExec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, w4)
	if got, err := restore(nora, "", swapped.Enrolment.Id, ids...); err != nil || len(got.RestoredEnrolmentIds) != 0 || len(got.NotRestoredTitles) != 1 || !strings.Contains(s.inPlan(student), w4b) {
		t.Errorf("a swap that stays: %v %v", got, err)
	}
	_ = before
	s.mustExec(`UPDATE module_offerings SET status = 'RELEASED' WHERE offering_id = $1::uuid`, w4)

	// Only what the caller removed herself, and only for a day.
	ids = hold(w4)
	must(remove(s.as(s.coachOf(student)), student, ids...))
	if got, err := restore(nora, "", "", ids...); err != nil || len(got.RestoredEnrolmentIds) != 0 {
		t.Errorf("removed by the coach: %v %v", got, err)
	}
	ids = hold(w4)
	must(remove(nora, "", ids...))
	start := s.clock.Now()
	s.clock.Set(start.Add(25 * time.Hour))
	if got, err := restore(nora, "", "", ids...); err != nil || len(got.RestoredEnrolmentIds) != 0 {
		t.Errorf("a day later: %v %v", got, err)
	}
	s.clock.Set(start)
	// Twice is once.
	must(restore(nora, "", "", ids...))
	if got, err := restore(nora, "", "", ids...); err != nil || !slices.Equal(got.RestoredEnrolmentIds, ids) {
		t.Errorf("twice: %v %v", got, err)
	}

	// Wrong input and foreign plans.
	other := s.as(people[1])
	many := make([]string, 21)
	for i := range many {
		many[i] = key()
	}
	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"nothing to remove":  {second(remove(nora, "")), codes.InvalidArgument},
		"a malformed ID":     {second(remove(nora, "", "x")), codes.InvalidArgument},
		"too many":           {second(remove(nora, "", many...)), codes.InvalidArgument},
		"another's plan":     {second(remove(other, "", ids...)), codes.NotFound},
		"an unknown one":     {second(remove(nora, "", ids[0], key())), codes.NotFound},
		"another's student":  {second(remove(other, student, ids...)), codes.PermissionDenied},
		"nothing to restore": {second(restore(nora, "", "")), codes.InvalidArgument},
		"a malformed new ID": {second(restore(nora, "", "x", ids...)), codes.InvalidArgument},
		"back in another's":  {second(restore(other, "", "", ids...)), codes.NotFound},
		"back for another's": {second(restore(other, student, "", ids...)), codes.PermissionDenied},
		"an unknown new one": {second(restore(nora, "", key(), ids...)), codes.NotFound},
		"nobody signed in":   {second(remove(t.Context(), "", ids...)), codes.Unauthenticated},
		"nobody restores":    {second(restore(t.Context(), "", "", ids...)), codes.Unauthenticated},
	} {
		if code(c.err) != c.want {
			t.Errorf("%s: %v", name, c.err)
		}
	}

	// The only place of a drawn offering went to the next one: she is on the waitlist, behind nobody.
	s.mustExec(`DELETE FROM enrolments`)
	for _, p := range people[:2] {
		must(s.enrol(s.as(p), limited, ""))
	}
	epoch, closes := s.closes()
	must(nil, s.draw(closes))
	s.mustExec(`UPDATE epochs SET enrolment_window = tstzrange(lower(enrolment_window), upper(enrolment_window) + interval '3 days') WHERE epoch_id = $1::uuid`, epoch)
	winner, second := people[0], people[1]
	if st, _ := s.status(winner, limited); st != "CONFIRMED" {
		winner, second = second, winner
	}
	lost := s.enrolmentsOf(s.studentOf(winner), limited)
	must(remove(s.as(winner), "", lost...))
	if st, _ := s.status(second, limited); st != "CONFIRMED" {
		t.Fatalf("the next one: %s", st)
	}
	must(restore(s.as(winner), "", "", lost...))
	if st, pos := s.status(winner, limited); st != "WAITLISTED" || pos == 0 {
		t.Errorf("the lost place: %s %d", st, pos)
	}

	// A confirmed plan is binding, and after the window a set with a confirmed enrolment is held back as a whole.
	s.mustExec(`DELETE FROM enrolments`)
	ids = hold(w4, long)
	s.mustExec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
	if _, err := remove(nora, "", ids...); msg(err) != plans.ReasonPlanConfirmed {
		t.Errorf("a confirmed plan: %v", err)
	}
	s.mustExec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, student)
	must(remove(nora, "", ids[1]))
	s.mustExec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
	if _, err := restore(nora, "", "", ids[1]); msg(err) != plans.ReasonPlanConfirmed {
		t.Errorf("back into a confirmed plan: %v", err)
	}
	s.mustExec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, student)
	_, closes = s.closes()
	s.clock.Set(closes.Add(time.Minute))
	before = s.inPlan(student)
	if got, err := remove(nora, "", ids[0]); err != nil || got.Plan != nil || len(got.RemovedEnrolmentIds) != 0 || !slices.Equal(got.Warnings, []string{plans.WarnWindowClosed}) || s.inPlan(student) != before {
		t.Errorf("after the window: %v %v", got, err)
	}
	if _, err := restore(nora, "", "", ids[1]); code(err) != codes.FailedPrecondition || msg(err) != "window_closed" {
		t.Errorf("back after the window: %v", err)
	}
}
