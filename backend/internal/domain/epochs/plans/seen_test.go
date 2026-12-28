package plans_test

import (
	"fmt"
	"testing"
)

// UJ-17.S75, S79, REQ-CUST-ACAD-042, -043: the question for all offerings of an epoch (student_seen_offerings) and the one for a single
// offering (student_sees_offering) say the same for every student, with a grid that is unlocked, one that a rule of the school shows, a
// personal offering, an enrolment in each state on a grid she does not see, and a school year in preparation.
func TestSeenOfferings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	// Every comparison takes each child with each offering; what it says about her is the number of offerings she sees.
	pairs := 0
	days := []string{"2026-09-01", "2027-01-11", "2027-08-30"}
	compare := func(when string) int {
		t.Helper()
		for _, day := range days {
			n := s.count(`SELECT count(*)::integer FROM students CROSS JOIN module_offerings`)
			if n == 0 {
				t.Fatalf("%s: nothing to compare", when)
			}
			pairs += n
			if n := s.count(`
				SELECT count(*)::integer FROM students st CROSS JOIN (SELECT DISTINCT epoch_id FROM module_offerings) e
				CROSS JOIN LATERAL (SELECT coalesce(array_agg(v ORDER BY v), '{}') AS ids FROM student_seen_offerings(st.student_id, ARRAY[e.epoch_id], $1::date) v) many
				CROSS JOIN LATERAL (SELECT coalesce(array_agg(o.offering_id ORDER BY o.offering_id), '{}') AS ids FROM module_offerings o
				                    WHERE o.epoch_id = e.epoch_id AND student_sees_offering(st.student_id, o.offering_id, $1::date)) one
				WHERE many.ids <> one.ids`, day); n != 0 {
				t.Errorf("%s, %s: %d answers differ", when, day, n)
			}
		}
		return s.count(`SELECT count(*)::integer FROM student_seen_offerings($1::uuid, ARRAY[$2::uuid], '2027-01-11')`, w.student, w.epoch)
	}
	before := compare("as it is")
	more := func(when string) {
		t.Helper()
		after := compare(when)
		if after <= before {
			t.Errorf("%s: she sees %d offerings, before %d", when, after, before)
		}
		before = after
	}
	if _, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	more("a grid is unlocked")
	add := func(grid, personal string) {
		s.mustExec(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, personal_for_student_id, status, released_at, created_at, updated_at)
			SELECT module_id, epoch_id, $2::uuid, nullif($3, '')::uuid, status, released_at, created_at, updated_at FROM module_offerings WHERE offering_id = $1::uuid`, w.offering, grid, personal)
	}
	add(w.allSites, "")
	add(w.other, "")
	compare("an offering of two other grids")
	s.mustExec(`INSERT INTO grid_grade_rules (grid_id, grade) SELECT $1::uuid, grade FROM student_enrollments WHERE student_id = $2::uuid LIMIT 1`, w.allSites, w.student)
	more("a rule for her grade")
	add(w.other, w.student)
	more("a personal offering")
	s.mustExec(`UPDATE module_offerings SET grid_id = $1::uuid`, w.other)
	alone := compare("every offering on a grid she does not see")
	days = days[1:2] // an enrolment opens an offering on every day alike
	// One enrolment of hers in the offering that only it opens to her.
	enrol := func(student, status string, quiet, trial bool) {
		t.Helper()
		s.mustExec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 16, 18, $3, $3) ON CONFLICT DO NOTHING`,
			student, w.epoch, s.clock.Now())
		s.mustExec(`DELETE FROM enrolments`)
		s.mustExec(`INSERT INTO enrolments (plan_id, offering_id, status, quiet, trial, warnings, decision_comment, cancelled_at, cancel_reason, created_at, updated_at)
			SELECT plan_id, $3::uuid, $4, $5, $6, CASE WHEN $4 = 'PENDING' THEN '{CLASH}'::text[] ELSE '{}' END, CASE WHEN $4 = 'REJECTED' THEN 'Voll' END,
			       CASE WHEN $4 = 'CANCELLED' THEN $7::timestamptz END, CASE WHEN $4 = 'CANCELLED' THEN 'REMOVED' END, $7, $7
			FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, w.epoch, w.offering, status, quiet, trial, s.clock.Now())
		if n := s.count(`SELECT count(*)::integer FROM enrolments`); n != 1 {
			t.Fatalf("%d enrolments", n)
		}
	}
	for _, c := range []struct {
		status string
		trial  bool
		opens  int
	}{
		{"PENDING", false, 1}, {"REQUESTED", false, 1}, {"CONFIRMED", false, 1}, {"WAITLISTED", false, 1}, {"REJECTED", false, 0}, {"CANCELLED", false, 0},
		{"PENDING", true, 1}, {"CONFIRMED", true, 1}, {"REJECTED", true, 0}, {"CANCELLED", true, 0},
	} {
		for _, quiet := range []bool{false, true} {
			when := fmt.Sprintf("an enrolment %s, quiet %t, trial %t", c.status, quiet, c.trial)
			enrol(w.student, c.status, quiet, c.trial)
			if n := compare(when); n != alone+c.opens {
				t.Errorf("%s: she sees %d offerings, without it %d", when, n, alone)
			}
		}
	}
	enrol(s.id(`SELECT student_id::text FROM students WHERE student_id <> $1::uuid ORDER BY student_id LIMIT 1`, w.student), "CONFIRMED", false, false)
	if n := compare("an enrolment of another child"); n != alone {
		t.Errorf("an enrolment of another child: she sees %d offerings, without it %d", n, alone)
	}
	enrol(w.student, "CONFIRMED", false, false)
	days = []string{"2026-09-01", "2027-01-11", "2027-08-30"}
	s.mustExec(`INSERT INTO academic_years (name, period) VALUES ('2019/20', '[2019-08-01,2020-08-01)')`) // the first year counts as released
	s.mustExec(`UPDATE academic_years SET released_at = NULL`)
	if n := compare("a school year in preparation"); n != 0 {
		t.Errorf("a school year in preparation: she sees %d offerings", n)
	}
	t.Logf("compared %d pairs of a child and an offering", pairs)
}
