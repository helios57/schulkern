package plans_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
)

// UJ-16.S34, UJ-17.S80: an unlock for several students that fails in the middle (the unlock row, the audit row, the notice,
// the live event) answers INTERNAL and leaves no unlock behind; once the database works the same run goes through.
func TestUnlockSeveral_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	coach := s.as(w.coach)
	own := s.coacheesOf(w.coach)
	if len(own) == 0 {
		t.Fatal("the coach has no coachees")
	}
	for _, c := range []struct{ table, op string }{
		{"student_grid_unlocks", "INSERT"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if _, err := s.unlockMany(coach, w, w.upper, false, own...); code(err) != codes.Internal {
			t.Errorf("unlock with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*) FROM student_grid_unlocks`) != 0 {
		t.Fatal("a failed run left an unlock")
	}
	if _, err := s.unlockMany(coach, w, w.upper, false, own...); err != nil {
		t.Fatalf("the run once the database works: %v", err)
	}
}

// REQ-CUST-ACAD-040: a run for an epoch of an earlier school year is refused (year_over), a preview too, and a list of
// students that is empty or holds something that is no ID is INVALID_ARGUMENT.
func TestUnlockSeveral_yearOverAndBadInput(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	coach := s.as(w.coach)
	own := s.coacheesOf(w.coach)
	s.mustExec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2025/26', daterange('2025-08-17', '2026-07-12'), '2026-08-17')`)
	old := s.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, 1, daterange('2025-08-17', '2025-10-04'), tstzrange('2025-08-01', '2025-08-10'), daterange('2025-09-29', '2025-10-04'), 1
		FROM academic_years WHERE name = '2025/26' RETURNING epoch_id::text`)
	earlier := w
	earlier.epoch = old
	earlier.year = s.id(`SELECT academic_year_id::text FROM academic_years WHERE name = '2025/26'`)
	for _, preview := range []bool{false, true} {
		if _, err := s.unlockMany(coach, earlier, w.upper, preview, own...); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "year_over") {
			t.Errorf("an earlier year (preview %v): %v", preview, err)
		}
	}
	if _, err := s.unlockMany(coach, w, w.upper, false); code(err) != codes.InvalidArgument {
		t.Errorf("no students: %v", err)
	}
	if _, err := s.unlockMany(coach, w, w.upper, false, "not-an-id"); code(err) != codes.InvalidArgument {
		t.Errorf("a student that is no ID: %v", err)
	}
	if _, err := s.unlockMany(coach, w, "not-an-id", false, own...); code(err) != codes.InvalidArgument {
		t.Errorf("a grid that is no ID: %v", err)
	}
	if _, err := s.unlockMany(coach, w, "", false, own...); code(err) != codes.InvalidArgument {
		t.Errorf("no grid and no preview: %v", err)
	}
}
