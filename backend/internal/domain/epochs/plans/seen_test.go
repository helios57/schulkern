package plans_test

import "testing"

// UJ-17.S75, S79, REQ-CUST-ACAD-042, -043: the question for all offerings of an epoch (student_seen_offerings) and the one for a single
// offering (student_sees_offering) say the same for every student, with a grid that is unlocked, one that a rule of the school shows, a
// personal offering, an enrolment in each state on a grid she does not see, and a school year in preparation.
func TestSeenOfferings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	compare := func(when string) int {
		t.Helper()
		for _, day := range []string{"2026-09-01", "2027-01-11", "2027-08-30"} {
			if n := s.count(`
				SELECT count(*)::integer FROM students st CROSS JOIN epochs e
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
	compare("every offering on a grid she does not see")
	for _, state := range []string{"PENDING", "REQUESTED", "CONFIRMED", "WAITLISTED", "REJECTED", "CANCELLED"} {
		s.mustExec(`UPDATE enrolments SET status = $1, warnings = '{CLASH}', trial = false, decision_comment = 'nein',
			cancel_reason = CASE WHEN $1 = 'CANCELLED' THEN 'REMOVED' END, cancelled_at = CASE WHEN $1 = 'CANCELLED' THEN '2027-01-11'::timestamptz END`, state)
		compare("every enrolment " + state)
	}
	s.mustExec(`INSERT INTO academic_years (name, period) VALUES ('2019/20', '[2019-08-01,2020-08-01)')`) // the first year counts as released
	s.mustExec(`UPDATE academic_years SET released_at = NULL`)
	if n := compare("a school year in preparation"); n != 0 {
		t.Errorf("a school year in preparation: she sees %d offerings", n)
	}
}
