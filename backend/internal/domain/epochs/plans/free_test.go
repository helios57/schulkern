package plans_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// freeAt tells whether a student is free in a window and what stands beside her name, "-" when she is not.
func freeAt(v *epochsv1.ListFreeStudentsResponse, name string, weekday, position int32) string {
	for _, w := range v.Windows {
		if w.Weekday != weekday || w.Position != position {
			continue
		}
		for _, f := range w.Free {
			if v.Students[f.Student].Name != name {
				continue
			}
			var hints []string
			for _, h := range f.Hints {
				if h.Rejected {
					hints = append(hints, "rejected: "+h.Title)
				} else {
					hints = append(hints, "waitlist: "+h.Title)
				}
			}
			return strings.Join(hints, ", ")
		}
		return "-"
	}
	return "no window"
}

// UJ-02.S114, S115, REQ-CUST-ACAD-089: free is who holds nothing at the time of a window; a place on the waitlist and a rejected enrolment
// leave her free and are named, a personal offering is not.
func TestFreeStudents(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	svc := plans.NewTimetableService(s.svc)
	user := s.students(1)[0]
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, user)
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, nora)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	teacher := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	read := func() *epochsv1.ListFreeStudentsResponse {
		t.Helper()
		v, err := svc.ListFreeStudents(teacher, &epochsv1.ListFreeStudentsRequest{GridId: def})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	all := len(read().Students)
	if all < 2 {
		t.Fatalf("%d students of the grid", all)
	}
	put := func(offering, state string, trial bool) {
		t.Helper()
		s.exec2(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			SELECT $1::uuid, epoch_id, 16, 18, $2, $2 FROM epochs WHERE number = 2 ON CONFLICT DO NOTHING`, nora, s.clock.Now())
		s.exec2(`DELETE FROM enrolments WHERE plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid)`, nora)
		s.exec2(`INSERT INTO enrolments (plan_id, offering_id, status, trial, warnings, decision_comment, decided_at, cancelled_at, cancel_reason, created_at, updated_at)
			SELECT plan_id, $2::uuid, $3, $4, CASE WHEN $3 = 'PENDING' THEN '{CLASH}'::text[] ELSE '{}' END, CASE WHEN $3 = 'REJECTED' THEN 'Voll' END, CASE WHEN $3 = 'REJECTED' THEN $5::timestamptz END, CASE WHEN $3 = 'CANCELLED' THEN $5::timestamptz END, CASE WHEN $3 = 'CANCELLED' THEN 'REMOVED' END, $5, $5 FROM epoch_plans
			WHERE student_id = $1::uuid AND epoch_id = (SELECT epoch_id FROM epochs WHERE number = 2)`, nora, offering, state, trial, s.clock.Now())
	}
	clay := s.offer("Töpfern", 2, 4, 4, 8, true)
	study := s.offer("Zeichnen", 2, 4, 4, 0, true)
	s.exec2(`UPDATE module_offerings SET kind = 'STUDY_TIME', kind_chosen = true, workload_ws = NULL WHERE offering_id = $1::uuid`, study)
	s.offerOwn("Holzwerkstatt III", 2, "14:00", "15:00")
	own := s.id(`SELECT offering_id::text FROM module_offerings WHERE starts_at = '14:00'`)
	personal := s.offer("Theater", 2, 4, 4, 0, true)
	s.exec2(`UPDATE module_offerings SET personal_for_student_id = (SELECT student_id FROM students WHERE student_id <> $2::uuid LIMIT 1) WHERE offering_id = $1::uuid`, personal, nora)
	for _, c := range []struct {
		name, offering, state string
		trial                 bool
		want                  string
	}{
		{"confirmed", clay, "CONFIRMED", false, "-"},
		{"waits for a decision", clay, "PENDING", false, "-"},
		{"waits for the draw", clay, "REQUESTED", false, "-"},
		{"a trial", clay, "CONFIRMED", true, "-"},
		{"study time", study, "CONFIRMED", false, "-"},
		{"an own time that overlaps the window", own, "CONFIRMED", false, "-"},
		{"on the waitlist", clay, "WAITLISTED", false, "waitlist: Töpfern"},
		{"rejected", clay, "REJECTED", false, "rejected: Töpfern"},
		{"removed", clay, "CANCELLED", false, ""},
		{"rejected in a personal offering", personal, "REJECTED", false, ""},
	} {
		put(c.offering, c.state, c.trial)
		v := read()
		if got := freeAt(v, name, 2, 4); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := freeAt(v, name, 1, 4); got != "" {
			t.Errorf("%s: another day %q", c.name, got)
		}
	}
	// A self module, also a proposed one, holds its window.
	put(clay, "CANCELLED", false)
	s.exec2(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, grid_id, submitted_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'Herbarium', 1, 2, 4, $2::uuid, $3, $3, $3 FROM epochs WHERE number = 2`, nora, def, s.clock.Now())
	if got := freeAt(read(), name, 2, 4); got != "-" {
		t.Errorf("a proposed self module: %q", got)
	}
	// A coaching appointment that repeats does too, a single one does not.
	s.exec2(`DELETE FROM self_modules WHERE student_id = $1::uuid`, nora)
	s.exec2(`INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) VALUES ($1::uuid, true, $2) ON CONFLICT (grid_id) DO UPDATE SET enabled = true`, def, s.clock.Now())
	appointment := s.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, window_id, repeat, first_day, last_day, updated_at, row_version)
		SELECT u.user_id, w.grid_id, 2, w.time_window_id, 'ONCE', '2026-10-27', '2026-10-27', $2, 1 FROM time_windows w, users u
		WHERE w.grid_id = $1::uuid AND w.weekday = 2 AND w.position = 4 AND u.roles & 4 <> 0 ORDER BY u.user_id LIMIT 1 RETURNING appointment_id::text`, def, s.clock.Now())
	s.exec2(`INSERT INTO coaching_appointment_students (appointment_id, student_id) VALUES ($1::uuid, $2::uuid)`, appointment, nora)
	if got := freeAt(read(), name, 2, 4); got != "" {
		t.Errorf("a single appointment: %q", got)
	}
	s.exec2(`UPDATE coaching_appointments SET repeat = 'WEEKLY', last_day = NULL WHERE appointment_id = $1::uuid`, appointment)
	if got := freeAt(read(), name, 2, 4); got != "-" {
		t.Errorf("a weekly appointment: %q", got)
	}
	s.exec2(`DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid`, appointment)
	// What was rejected in an offering that is cancelled now is no hint any more.
	put(clay, "REJECTED", false)
	s.exec2(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, clay)
	if got := freeAt(read(), name, 2, 4); got != "" {
		t.Errorf("rejected in a cancelled offering: %q", got)
	}
	// The windows are those of the grid that take offerings: no fixed block, no extra window.
	want := s.count(`SELECT count(*) FROM time_windows WHERE grid_id = $1::uuid AND kind = 'MODULE'`, def)
	if v := read(); len(v.Windows) != want || v.Students[0].ClassName == "" {
		t.Errorf("%d windows, want %d", len(v.Windows), want)
	}
}

// UJ-02.E107: nobody of a family reads who is free, a teacher nothing of a child a restriction keeps from her.
func TestFreeStudents_denied(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	svc := plans.NewTimetableService(s.svc)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	ask := func(ctx context.Context, epoch, grid string) (*epochsv1.ListFreeStudentsResponse, error) {
		return svc.ListFreeStudents(ctx, &epochsv1.ListFreeStudentsRequest{EpochId: epoch, GridId: grid})
	}
	guardian := s.as(s.id(`SELECT g.user_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.roles = $1 ORDER BY 1 LIMIT 1`, int32(authz.RoleGuardian)))
	for who, ctx := range map[string]context.Context{"a student": s.as(s.students(1)[0]), "a guardian": guardian} {
		if _, err := ask(ctx, "", def); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	if _, err := ask(context.Background(), "", def); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	teacher := s.as(teacherID)
	for _, c := range []struct {
		epoch, grid string
		want        codes.Code
	}{{"", "", codes.InvalidArgument}, {"x", def, codes.InvalidArgument}, {"", key(), codes.NotFound}, {key(), def, codes.NotFound}} {
		if _, err := ask(teacher, c.epoch, c.grid); code(err) != c.want {
			t.Errorf("epoch %q, grid %q: %v", c.epoch, c.grid, err)
		}
	}
	before, err := ask(teacher, "", def)
	if err != nil {
		t.Fatal(err)
	}
	child := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, s.students(1)[0])
	s.exec2(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, first_name || ' ' || last_name, user_id, 'KESB 2026-1', '[2026-09-01,)', '2026-09-01' FROM users WHERE user_id = $2::uuid`, child, teacherID)
	after, err := ask(teacher, "", def)
	if err != nil || len(after.Students) != len(before.Students)-1 {
		t.Errorf("a restricted child: %d of %d students, %v", len(after.Students), len(before.Students), err)
	}
}

// UJ-02.S119, wish #514: who is not at the school in a half-day by her usual half-days is not free in its windows; a student without any is there.
func TestFreeStudents_halfDays(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE user_id = $1::uuid`, s.students(1)[0])
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, s.students(1)[0])
	hooks := &halfdays.Hooks{}
	hooks.SetPresence(presentIn{nora, halfdays.All &^ halfdays.HalfDay{Weekday: 2, Afternoon: true}.Mask(), false})
	s.svc.UseHalfDays(hooks)
	v, err := plans.NewTimetableService(s.svc).ListFreeStudents(s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)),
		&epochsv1.ListFreeStudentsRequest{GridId: s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)})
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[[2]int32]string{{2, 3}: "", {2, 4}: "-", {2, 5}: "-", {1, 4}: ""} {
		if got := freeAt(v, name, at[0], at[1]); got != want {
			t.Errorf("day %d window %d: %q, want %q", at[0], at[1], got, want)
		}
	}
	for _, w := range v.Windows {
		want := len(v.Students)
		if w.Weekday == 2 && w.Position > 3 {
			want--
		}
		if len(w.Free) != want {
			t.Errorf("day %d window %d: %d free, want %d", w.Weekday, w.Position, len(w.Free), want)
		}
	}
}
