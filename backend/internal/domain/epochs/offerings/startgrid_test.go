package offerings_test

import (
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.S40: the form of a new offering learns the grid most of the teacher's students use; one without students gets none.
func TestListMyOfferings_gridOfHerStudents(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	lukas := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	def := s.id(`SELECT default_time_grid_id()::text`)
	ask := func(user string) string {
		t.Helper()
		got, err := s.svc.ListMyOfferings(s.as(user), &epochsv1.ListMyOfferingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.StudentsGridId
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	if got := ask(lukas); got != def {
		t.Fatalf("one grid: %q", got)
	}
	// Two sites with a grid each: no class uses the default grid any more. His class of nine is at the second site, eight more coachees at
	// the first.
	first := s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	second := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	exec(`UPDATE classes SET site_id = $1::uuid`, first)
	exec(`UPDATE classes SET site_id = $1::uuid WHERE name = '3./4. Klasse'`, second)
	lernwil := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Lernwil', $1::uuid) RETURNING time_grid_id::text`, first)
	spielhausen := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, second)
	if got := ask(lukas); got != spielhausen {
		t.Errorf("his class and his coachees: %q, want Spielhausen %q", got, spielhausen)
	}
	// A teacher without a class, a coachee or an enrolled student gets nothing; once a student takes part, her grid.
	loner := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Ruth' AND last_name = 'Ammann'`)
	exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid`, lukas, loner)
	exec(`UPDATE classes SET class_teacher_user_id = $1::uuid WHERE class_teacher_user_id = $2::uuid`, lukas, loner)
	if got := ask(loner); got != "" {
		t.Errorf("no student: %q", got)
	}
	// Without his class the coachees of the first site are the most.
	exec(`UPDATE classes SET class_teacher_user_id = $1::uuid WHERE name = '3./4. Klasse'`, s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`))
	exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE class_id = (SELECT class_id FROM classes WHERE name = '3./4. Klasse')`)
	if got := ask(lukas); got != lernwil {
		t.Errorf("his coachees: %q, want Lernwil %q", got, lernwil)
	}
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	offering := s.id(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, status, workload_ws, released_at, created_at, updated_at)
		SELECT module_id, $1::uuid, $2::uuid, 'RELEASED', 1, $3, $3, $3 FROM modules WHERE title = 'Zeichnen' RETURNING offering_id::text`, epoch, spielhausen, s.clk.Now())
	exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offering, loner)
	plan := s.id(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'DRAFT', 16, 18, $3, $3) RETURNING plan_id::text`, leo, epoch, s.clk.Now())
	exec(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', $3, $3)`, plan, offering, s.clk.Now())
	if got := ask(loner); got != spielhausen {
		t.Errorf("her one participant: %q", got)
	}
	// The school admin offers for others: she reads each teacher's grid and last grid per module, a teacher only her own.
	admin, err := s.svc.ListMyOfferings(s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`,
		int32(authz.RoleSchoolAdmin), int32(authz.RoleTeacher))), &epochsv1.ListMyOfferingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Zeichnen'`)
	seen := 0
	for _, o := range admin.Teachers {
		switch o.UserId {
		case lukas:
			seen++
			if o.StudentsGridId != lernwil || len(o.LastGrids) != 0 {
				t.Errorf("Lukas for the school admin: %v", o)
			}
		case loner:
			seen++
			if o.StudentsGridId != spielhausen || len(o.LastGrids) != 1 || o.LastGrids[0].ModuleId != module || o.LastGrids[0].GridId != spielhausen {
				t.Errorf("Ruth for the school admin: %v", o)
			}
		}
	}
	if seen != 2 || admin.StudentsGridId != "" {
		t.Errorf("%d teachers, her own %q", seen, admin.StudentsGridId)
	}
	own, err := s.svc.ListMyOfferings(s.as(lukas), &epochsv1.ListMyOfferingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range own.Teachers {
		if o.StudentsGridId != "" || len(o.LastGrids) > 0 {
			t.Errorf("a teacher reads the grid of %s", o.Name)
		}
	}
	// The epoch is over: Leo is no student of hers any more.
	s.clk.Set(time.Date(2026, 12, 18, 10, 0, 0, 0, clock.Zurich))
	if got := ask(loner); got != spielhausen {
		t.Errorf("the last day of the epoch: %q", got)
	}
	s.clk.Set(time.Date(2026, 12, 19, 10, 0, 0, 0, clock.Zurich))
	if got := ask(loner); got != "" {
		t.Errorf("after the epoch: %q", got)
	}
}
