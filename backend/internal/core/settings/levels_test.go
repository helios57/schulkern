package settings_test

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// UJ-17.E46: ranges never overlap, a name is needed and unique ignoring case.
func TestCleanLevels_refusals(t *testing.T) {
	good := []settings.Level{{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}}
	if got, err := settings.CleanLevels(good); err != nil || len(got) != 2 {
		t.Fatalf("a good list: %v %v", got, err)
	}
	for want, list := range map[string][]settings.Level{
		"level_overlap:1:0:4": {{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 4, To: 8}},
		"level_overlap:0:1:4": {{Name: "Mittelstufe", From: 4, To: 8}, {Name: "Unterstufe", From: 3, To: 4}}, // the later in grade order is named first
		"level_name:1":        {{Name: "Unterstufe", From: 3, To: 4}, {Name: "  ", From: 5, To: 8}},
		"level_name:0":        {{Name: strings.Repeat("x", 41), From: 3, To: 4}},
		"level_duplicate:1":   {{Name: "Stufe", From: 3, To: 4}, {Name: " stufe ", From: 5, To: 8}},
		"level_range:0":       {{Name: "A", From: 5, To: 4}},
		"level_range:1":       {{Name: "A", From: 0, To: 4}, {Name: "B", From: 5, To: 13}},
	} {
		if _, err := settings.CleanLevels(list); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// UJ-17.E52, REQ-CUST-GOV-028: the effective label of every grade is unique across the whole list.
func TestCleanGradeLabels_uniqueness(t *testing.T) {
	label := func(g int, l string) settings.GradeLabel { return settings.GradeLabel{Grade: g, Label: l} }
	ok := [][]settings.GradeLabel{
		nil,
		{label(9, "7. Klasse"), label(10, "8. Klasse"), label(11, "9. Klasse")}, // shifted over the built-in ones
		{label(7, "6. Klasse"), label(8, "5. Klasse")},                          // a swap in one save
		{label(9, "OS 9"), label(11, "9. Klasse")},                              // OS 9 is free once 11 shows another label
		{label(1, "Kindergarten")},                                              // its own label equal to the built-in one of 2
	}
	// The last entry of ok is a clash: an own Kindergarten on 1 meets the built-in one of 2.
	for i, list := range ok[:4] {
		if _, err := settings.CleanGradeLabels(list); err != nil {
			t.Errorf("good list %d: %v", i, err)
		}
	}
	for want, list := range map[string][]settings.GradeLabel{
		"grade_label_empty:11":   {label(11, "  ")},
		"grade_label_long:3":     {label(3, strings.Repeat("x", 31))},
		"grade_label_taken:11:7": {label(11, "5. Klasse")},
		"grade_label_taken:11:9": {label(9, "os 9")}, // grade 11 still built-in OS 9, ignoring case
		"grade_label_taken:2:1":  ok[4],              // not exempt: grade 1 is no longer built-in
		"grade_label_grade":      {label(13, "x")},
	} {
		if _, err := settings.CleanGradeLabels(list); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := settings.CleanGradeLabels([]settings.GradeLabel{label(3, "a"), label(3, "b")}); err == nil {
		t.Error("a grade named twice is refused")
	}
}

func TestBuiltinNamesAndLevelNames(t *testing.T) {
	want := map[int]string{0: "Spielgruppe", 1: "Kindergarten", 2: "Kindergarten", 3: "1. Klasse", 8: "6. Klasse", 9: "OS 7", 11: "OS 9", 12: "10. Schuljahr"}
	for g, name := range want {
		if got := settings.BuiltinName(g); got != name {
			t.Errorf("grade %d: %q, want %q", g, got, name)
		}
	}
	levels := []settings.Level{{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}}
	if got := strings.Join(settings.LevelNames(levels, []int32{2, 3, 4}), "|"); got != "|Unterstufe" {
		t.Errorf("a class without a level for grade 2: %q", got)
	}
	if got := strings.Join(settings.LevelNames(levels, []int32{4, 5, 6}), "|"); got != "Unterstufe|Mittelstufe" {
		t.Errorf("a mixed class counts into several levels: %q", got)
	}
}

// UJ-17.S72, REQ-CUST-GOV-028: levels and own grade labels are saved, read back and audited; an
// unchanged save reports nothing; an unknown or repeated ID is refused by position.
func TestSaveLevels_andGradeLabels(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	run := func(f func(pgx.Tx) error) error { return in(t, pool, f) }

	var changes []settings.Change
	two := []settings.Level{{Name: "Unterstufe", From: 1, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}}
	if err := run(func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveLevels(ctx, tx, testfx.FixtureStart(), two)
		return
	}); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Field != "levels" {
		t.Fatalf("the change: %v", changes)
	}
	saved, err := settings.ReadLevels(ctx, pool)
	if err != nil || len(saved) != 2 || saved[0].Name != "Unterstufe" || saved[1].To != 8 {
		t.Fatalf("read back: %v %v", saved, err)
	}
	// Rename and resize one, drop the other, add a new one.
	next := []settings.Level{{ID: saved[1].ID, Name: "Mittelstufe 2", From: 5, To: 9}, {Name: "Oberstufe", From: 10, To: 12}}
	if err := run(func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveLevels(ctx, tx, testfx.FixtureStart(), next)
		return
	}); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || !strings.Contains(changes[0].After, "Oberstufe") || strings.Contains(changes[0].After, "Unterstufe") {
		t.Errorf("the change: %v", changes)
	}
	now, _ := settings.ReadLevels(ctx, pool)
	if len(now) != 2 || now[0].ID != saved[1].ID || now[0].Name != "Mittelstufe 2" {
		t.Errorf("after: %v", now)
	}
	// The same list again changes nothing.
	if err := run(func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveLevels(ctx, tx, testfx.FixtureStart(), now)
		return
	}); err != nil || changes != nil {
		t.Errorf("unchanged: %v %v", changes, err)
	}
	for want, list := range map[string][]settings.Level{
		"level_unknown:0": {{ID: "00000000-0000-0000-0000-000000000000", Name: "X", From: 1, To: 2}},
		"level_unknown:1": {{ID: now[0].ID, Name: "A", From: 1, To: 2}, {ID: now[0].ID, Name: "B", From: 3, To: 4}},
	} {
		if err := run(func(tx pgx.Tx) error { _, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), list); return err }); !invalidAs(err, want) {
			t.Errorf("%s: %v", want, err)
		}
	}

	// Own grade labels.
	labels := []settings.GradeLabel{{Grade: 9, Label: "7. Klasse"}, {Grade: 10, Label: "8. Klasse"}}
	if err := run(func(tx pgx.Tx) (err error) { changes, err = settings.SaveGradeLabels(ctx, tx, labels); return }); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Field != "grade_labels" {
		t.Fatalf("label change: %v", changes)
	}
	if got, err := settings.ReadGradeLabels(ctx, pool); err != nil || len(got) != 2 || got[1].Label != "8. Klasse" {
		t.Errorf("labels: %v %v", got, err)
	}
	if err := run(func(tx pgx.Tx) (err error) { changes, err = settings.SaveGradeLabels(ctx, tx, labels); return }); err != nil || changes != nil {
		t.Errorf("unchanged labels: %v %v", changes, err)
	}
	if got := settings.GradeLabelsJSON(labels); got != `[{"grade":9,"label":"7. Klasse"},{"grade":10,"label":"8. Klasse"}]` {
		t.Errorf("audit form: %s", got)
	}
	if got := settings.LevelsJSON(two); got != `[{"name":"Unterstufe","from":1,"to":4},{"name":"Mittelstufe","from":5,"to":8}]` {
		t.Errorf("audit form: %s", got)
	}

	// Grades without a level: none open when the levels cover 0-12, else the query runs.
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	if got, err := settings.GradesWithoutLevel(ctx, pool, day, []settings.Level{{Name: "Alle", From: 0, To: 12}}); err != nil || got != nil {
		t.Errorf("all covered: %v %v", got, err)
	}
	open, err := settings.GradesWithoutLevel(ctx, pool, day, two)
	if err != nil || len(open) == 0 {
		t.Fatalf("open grades: %v %v", open, err)
	}
	// A student whose level was set by hand for the year has a level: she is not counted.
	var student string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM student_enrollments WHERE active_period @> $1::date AND grade::int = $2 LIMIT 1`, day.Format(time.DateOnly), open[0].Grade).Scan(&student); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, y.academic_year_id, (SELECT level_id FROM school_levels LIMIT 1), $3 FROM academic_years y WHERE y.period @> $2::date`, student, day.Format(time.DateOnly), day); err != nil {
		t.Fatal(err)
	}
	total := func(l []settings.GradeCount) (n int) {
		for _, c := range l {
			n += c.Students
		}
		return n
	}
	if after, err := settings.GradesWithoutLevel(ctx, pool, day, two); err != nil || total(after) != total(open)-1 {
		t.Errorf("a student with a level by hand is counted: %v then %v (%v)", open, after, err)
	}
}
