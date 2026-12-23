package settings_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S76, UJ-17.E54, REQ-CUST-GOV-028, REQ-CUST-ACAD-038: a level set by hand decides the grid of the student (the
// SQL function and the classes of a grid), counts into the levels of her class next to the others, keeps its level in
// use in any school year, and the grid of a day follows the row of the school year of that day.
func TestHandLevel_gridClassesAndLevelInUse(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	run := func(f func(pgx.Tx) error) error { return in(t, pool, f) }
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), []settings.Level{{Name: "Unterstufe", From: 1, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	a := read(t, pool)
	var low, mid string
	for _, l := range a.Levels {
		if l.Name == "Mittelstufe" {
			mid = l.ID
		} else {
			low = l.ID
		}
	}
	var grid string
	if err := run(func(tx pgx.Tx) (err error) {
		grid, _, err = settings.SaveGrid(ctx, tx, settings.Grid{Name: "Mittelstufe", LevelID: mid})
		return
	}); err != nil {
		t.Fatal(err)
	}
	// Tim (grade 9, class OS 7/8): no level holds it, so the default grid, until he holds the Mittelstufe by hand.
	var student, class string
	if err := pool.QueryRow(ctx, `
		SELECT st.student_id::text, se.class_id::text FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		WHERE st.first_name = 'Tim' AND st.last_name = 'Aebi'`, day).Scan(&student, &class); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE student_enrollments SET grade = 2 WHERE student_id = $1::uuid`, student); err != nil {
		t.Fatal(err)
	}
	gridOf := func() string {
		var g string
		if err := pool.QueryRow(ctx, `SELECT student_grid_id($1::uuid, $2::date)::text`, student, day).Scan(&g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	if gridOf() == grid {
		t.Fatal("the grid of the Mittelstufe before the level by hand")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, c.academic_year_id, $2::uuid, $3 FROM classes c WHERE c.class_id = $4::uuid`, student, mid, day, class); err != nil {
		t.Fatal(err)
	}
	if gridOf() != grid {
		t.Fatalf("the grid after the level by hand: %s, want %s", gridOf(), grid)
	}
	// A day outside the school year of the row: the level of the grade applies again (the row is of that year only).
	var other string
	if err := pool.QueryRow(ctx, `SELECT student_grid_id($1::uuid, '2025-01-01')::text`, student).Scan(&other); err != nil || other == grid {
		t.Fatalf("a day without an enrolment: %s %v", other, err)
	}
	// The classes of a grid: the class of Tim reaches the Mittelstufe grid next to the grids of its other students.
	a = read(t, pool)
	reached := map[string][]string{}
	for _, g := range a.Grids {
		reached[g.ID] = g.Classes
	}
	if !slices.Contains(reached[grid], "OS 7/8") {
		t.Fatalf("classes of the Mittelstufe grid: %v", reached[grid])
	}
	// The levels of the class: his Mittelstufe and the grades without a level of the others, in the order of their grades.
	levels := a.Levels
	hand, err := settings.HandOfClasses(ctx, pool, day)
	if err != nil || len(hand[class].Levels) != 1 || hand[class].Levels[0] != mid {
		t.Fatalf("hand of classes: %v %v", hand, err)
	}
	if got := settings.LevelNamesWith(levels, hand[class].Grades, hand[class].Levels); !slices.Equal(got, []string{"Mittelstufe", ""}) {
		t.Fatalf("levels of the class: %v", got)
	}
	if got := settings.LevelNamesWith(levels, []int32{0, 2}, []string{mid, "x"}); !slices.Equal(got, []string{"", "Unterstufe", "Mittelstufe"}) {
		t.Fatalf("a grade without a level: %v", got)
	}
	// The level is in use while a row names it, also one of a past school year.
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), []settings.Level{{ID: low, Name: "Unterstufe", From: 1, To: 4}})
		return err
	}); !invalidAs(err, "level_in_use:Mittelstufe:1:1") {
		t.Errorf("a level a grid and a student name: %v", err)
	}
	if err := run(func(tx pgx.Tx) error { _, err := settings.DeleteGrid(ctx, tx, grid, settings.Uses{}); return err }); err != nil {
		t.Fatal(err)
	}
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), []settings.Level{{ID: low, Name: "Unterstufe", From: 1, To: 4}})
		return err
	}); !invalidAs(err, "level_in_use:Mittelstufe:0:1") {
		t.Errorf("a level a student holds by hand: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM student_levels`); err != nil {
		t.Fatal(err)
	}
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), []settings.Level{{ID: low, Name: "Unterstufe", From: 1, To: 4}})
		return err
	}); err != nil {
		t.Errorf("the level is free after the reset: %v", err)
	}
}
