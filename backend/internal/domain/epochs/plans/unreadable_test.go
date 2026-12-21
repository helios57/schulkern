package plans_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-16.S11, UJ-17.S79, UJ-17.S80: a table that cannot be read answers INTERNAL on the teacher's week, the grid rules and
// the unlock of several students, whichever read meets it first; with the table back the same calls work.
func TestTeacherRulesUnlock_unreadableTables(t *testing.T) {
	t.Parallel()
	type call func(s *site, w unlockWorld, teacher string) error
	week := func(s *site, _ unlockWorld, teacher string) error {
		_, err := plans.NewTeacherService(s.svc).GetTeacherWeek(s.as(teacher), &epochsv1.GetTeacherWeekRequest{})
		return err
	}
	list := func(s *site, w unlockWorld, _ string) error {
		_, err := plans.NewRuleService(s.svc).ListGridGradeRules(s.as(w.admin), &epochsv1.ListGridGradeRulesRequest{GridId: w.upper})
		return err
	}
	save := func(s *site, w unlockWorld, _ string) error {
		grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
		_, err := s.saveRules(s.as(w.admin), w.upper, &epochsv1.GridGradeRule{Grade: grade})
		return err
	}
	several := func(s *site, w unlockWorld, _ string) error {
		_, err := s.unlockMany(s.as(w.coach), w, w.upper, false, s.coacheesOf(w.coach)...)
		return err
	}
	for _, c := range []struct {
		name   string
		call   call
		tables []string
	}{
		{"week", week, []string{"epochs", "module_offerings", "time_grids", "time_windows", "student_enrollments", "epoch_plans", "enrolments", "module_completions"}},
		{"list rules", list, []string{"time_grids", "grid_grade_rules"}},
		{"save rules", save, []string{"time_grids", "grid_grade_rules", "grade_labels"}},
		{"unlock several", several, []string{"epochs", "academic_years", "time_grids", "students", "student_grid_unlocks"}},
	} {
		for _, table := range c.tables {
			t.Run(c.name+" without "+table, func(t *testing.T) {
				s := newSite(t)
				w := s.unlockWorld()
				teacher := s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid AND lead`, w.offering)
				s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
				if err := c.call(s, w, teacher); code(err) != codes.Internal {
					t.Errorf("without %s: %v", table, err)
				}
				s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
				if err := c.call(s, w, teacher); err != nil {
					t.Errorf("with %s back: %v", table, err)
				}
			})
		}
	}
}

// UJ-16.S33, UJ-17.S37: a table that cannot be read answers INTERNAL on the unlock of one grid and on the move of an
// enrolment, whichever read meets it first; with the table back the same call works.
func TestUnlockAndMove_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"epochs", "academic_years", "time_grids", "student_grid_unlocks", "student_enrollments", "classes", "students"} {
		t.Run("unlock without "+table, func(t *testing.T) {
			s := newSite(t)
			w := s.unlockWorld()
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if _, err := s.unlock(s.as(w.coach), w, w.upper, true); code(err) != codes.Internal {
				t.Errorf("without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if _, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil {
				t.Errorf("with %s back: %v", table, err)
			}
		})
	}
	for _, table := range []string{"epoch_plans", "module_offering_teachers", "enrolments", "module_offerings", "modules", "epochs", "draw_runs",
		"module_rules", "self_modules", "time_windows", "student_enrollments", "classes", "student_guardians", "users"} {
		t.Run("move without "+table, func(t *testing.T) {
			s := newSite(t)
			admin := plans.NewAdminService(s.svc)
			adminCtx := s.staff(authz.RoleSchoolAdmin)
			user := s.students(1)[0]
			from := s.offer("Geografie: Alpen", 2, 2, 2, 0, true)
			to := s.offer("Geografie: Alpen", 2, 3, 3, 0, true)
			if _, err := s.enrol(s.as(user), from, ""); err != nil {
				t.Fatal(err)
			}
			move := func() error {
				_, err := admin.MoveEnrolment(adminCtx, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: from,
					StudentId: s.studentOf(user), TargetOfferingId: to, Reason: "Gruppe passt besser"})
				return err
			}
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if err := move(); code(err) != codes.Internal {
				t.Errorf("without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if err := move(); err != nil {
				t.Errorf("with %s back: %v", table, err)
			}
		})
	}
}

// UJ-15.S10, UJ-17.S37: a table that cannot be read answers INTERNAL on the plan of a student (read by herself) and on the
// enrolment list of an offering (read by the office), whichever read meets it first.
func TestPlanAndRoster_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"epoch_plans", "enrolments", "module_offerings",
		"time_windows", "self_modules", "epochs", "student_enrollments", "classes"} {
		t.Run("plan without "+table, func(t *testing.T) {
			s := newSite(t)
			user := s.students(1)[0]
			offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
			if _, err := s.enrol(s.as(user), offering, ""); err != nil {
				t.Fatal(err)
			}
			read := func() error {
				_, err := s.svc.GetPlan(s.as(user), &epochsv1.GetPlanRequest{})
				return err
			}
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if err := read(); code(err) != codes.Internal {
				t.Errorf("without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if err := read(); err != nil {
				t.Errorf("with %s back: %v", table, err)
			}
		})
	}
	for _, table := range []string{"enrolments", "epoch_plans", "module_offerings", "modules", "students", "student_enrollments", "classes", "draw_runs",
		"module_offering_teachers"} {
		t.Run("roster without "+table, func(t *testing.T) {
			s := newSite(t)
			user := s.students(1)[0]
			offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
			if _, err := s.enrol(s.as(user), offering, ""); err != nil {
				t.Fatal(err)
			}
			read := func() error {
				_, err := plans.NewAdminService(s.svc).GetOfferingEnrolments(s.staff(authz.RoleSchoolAdmin), &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
				return err
			}
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if err := read(); code(err) != codes.Internal {
				t.Errorf("without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if err := read(); err != nil {
				t.Errorf("with %s back: %v", table, err)
			}
		})
	}
}

// UJ-15.S10, UJ-15.S12: a table that cannot be read answers INTERNAL when a student enrols and when she submits her plan,
// whichever read meets it first; with the table back the same calls work.
func TestEnrolAndSubmit_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"module_offerings", "epochs", "epoch_plans", "enrolments", "self_modules", "time_windows",
		"student_enrollments", "classes", "students"} {
		t.Run("enrol without "+table, func(t *testing.T) {
			s := newSite(t)
			ctx := s.as(s.students(1)[0])
			offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if _, err := s.enrol(ctx, offering, ""); code(err) != codes.Internal {
				t.Errorf("enrol without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if n := s.count(`SELECT count(*)::integer FROM enrolments`); n != 0 {
				t.Fatalf("the failed enrol without %s left %d enrolments", table, n)
			}
			if _, err := s.enrol(ctx, offering, ""); err != nil {
				t.Fatalf("enrol with %s back: %v", table, err)
			}
			s.mustExec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if _, err := s.svc.SubmitPlan(ctx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); code(err) != codes.Internal {
				t.Errorf("submit without %s: %v", table, err)
			}
			s.mustExec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if n := s.count(`SELECT count(*)::integer FROM epoch_plans WHERE state <> 'DRAFT'`); n != 0 {
				t.Fatalf("the failed submit without %s left %d plans submitted", table, n)
			}
		})
	}
}
