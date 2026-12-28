package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// inPlan is the state of a plan and what it holds, a line per enrolment.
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

// UJ-15.S63 UJ-15.E63 (Go side; REQ-CUST-ACAD-008): *Frei lassen* takes a set out as a whole or not at all, whoever asks.
func TestRemoveEnrolments_allOrNone(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	nora, student := s.as(people[0]), s.studentOf(people[0])
	coach := s.as(s.coachOf(student))
	w4, w4b, evening := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Zeichnen", 1, 4, 4, 0, true), s.offerOwn("Töpfern", 1, "17:00", "18:30")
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

	// Two at once, one of them named twice; the one that is not named stays.
	ids := hold(w4, w4b, evening)
	if got, err := s.removeSet(nora, "", ids[0], ids[1], ids[0]); err != nil || !slices.Equal(got.RemovedEnrolmentIds, ids[:2]) || len(got.Plan.GetEnrolments()) != 1 || got.Plan.Enrolments[0].Id != ids[2] {
		t.Errorf("two of three: %v %v", got, err)
	}

	// Nothing goes when one of the set is unknown, somebody else's or gone already.
	ids = hold(w4, evening)
	if _, err := s.enrol(s.as(people[1]), w4b, ""); err != nil {
		t.Fatal(err)
	}
	foreign := s.enrolmentsOf(s.studentOf(people[1]), w4b)[0]
	before := s.inPlan(student)
	for name, c := range map[string]struct {
		ids    []string
		reason string
		code   codes.Code
	}{
		"none":              {nil, "enrolment_ids", codes.InvalidArgument},
		"no ID":             {[]string{ids[0], "eins"}, "enrolment_ids", codes.InvalidArgument},
		"another student's": {[]string{ids[0], foreign}, "enrolment", codes.NotFound},
		"an unknown one":    {[]string{ids[0], key()}, "enrolment", codes.NotFound},
	} {
		if _, err := s.removeSet(nora, "", c.ids...); code(err) != c.code || msg(err) != c.reason || s.inPlan(student) != before {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A confirmed plan is binding. The coach removes at once and is told of the workload; the school admin is held back until she gives a reason.
	s.mustExec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, student)
	if _, err := s.removeSet(nora, "", ids[0]); msg(err) != plans.ReasonPlanConfirmed {
		t.Errorf("a confirmed plan: %v", err)
	}
	if got, err := s.removeSet(s.schoolAdmin(), student, ids[0]); err != nil || got.Plan != nil || !slices.Equal(got.Warnings, []string{plans.WarnWorkloadLow}) || got.MinTenths == 0 {
		t.Errorf("the school admin below the minimum: %v %v", got, err)
	}
	if got, err := s.removeSet(coach, student, ids[0]); err != nil || got.Plan == nil || !slices.Equal(got.Warnings, []string{plans.WarnWorkloadLow}) || got.MinTenths == 0 {
		t.Errorf("the coach below the minimum: %v %v", got, err)
	}

	// After the window a set with a confirmed enrolment is held back as a whole.
	s.mustExec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, student)
	ids = hold(w4, evening)
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	before = s.inPlan(student)
	if got, err := s.removeSet(nora, "", ids...); err != nil || got.Plan != nil || len(got.RemovedEnrolmentIds) != 0 || !slices.Equal(got.Warnings, []string{plans.WarnWindowClosed}) || s.inPlan(student) != before {
		t.Errorf("after the window: %v %v", got, err)
	}
}

// UJ-15.S25 (Go side; REQ-CUST-ACAD-008): the coach accepted the clash with one module; the clash with another one is a new cause and waits again.
func TestEnrol_anAcceptedClashCoversNoOther(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	user := s.students(1)[0]
	nora, student := s.as(user), s.studentOf(user)
	coach := s.as(s.coachOf(student))
	math, draw, pots := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Zeichnen", 1, 4, 4, 0, true), s.offer("Töpfern", 1, 4, 4, 0, true)
	pick := func(offering, want string) {
		t.Helper()
		got, err := s.enrol(nora, offering, "")
		if err != nil || got.Enrolment.Status.String() != "ENROLMENT_STATUS_"+want {
			t.Fatalf("%v %v, want %s", got, err, want)
		}
	}
	remove := func(offerings ...string) {
		t.Helper()
		if _, err := s.removeSet(nora, "", s.enrolmentsOf(student, offerings...)...); err != nil {
			t.Fatal(err)
		}
	}
	pick(draw, "CONFIRMED")
	pick(math, "PENDING")
	if _, err := s.svc.DecideEnrolment(coach, &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: s.enrolmentsOf(student, math)[0], Accept: true}); err != nil {
		t.Fatal(err)
	}
	remove(math)
	pick(math, "CONFIRMED")
	remove(math, draw)
	pick(pots, "CONFIRMED")
	pick(math, "PENDING")
}
