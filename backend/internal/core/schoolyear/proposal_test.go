package schoolyear_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// next creates 2027/28 the way the school admin does, on 10.05.2027.
func (s *suite) next() schoolyear.Year {
	s.t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return settings.SaveCalendar(ctx, tx, date(2027, 5, 10), settings.Calendar{First: date(2027, 8, 16), Last: date(2028, 7, 7)})
	})
	if err != nil {
		s.t.Fatal(err)
	}
	y, ok, err := schoolyear.InPreparation(ctx, s.pool)
	if err != nil || !ok || y.Name != "2027/28" || !y.First.Equal(date(2027, 8, 16)) || !y.Last.Equal(date(2028, 7, 7)) {
		s.t.Fatalf("the year in preparation: %+v %t %v", y, ok, err)
	}
	return y
}

// children are the children of the year by first and last name, each as "state grade class level coach lost", with "!" for a new group.
func (s *suite) children(yearID string) map[string]string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `
		SELECT s.first_name || ' ' || s.last_name, concat_ws(' ', y.state, y.grade, coalesce(c.name, '-'), coalesce(l.name, '-') || CASE WHEN y.level_by_hand THEN '*' ELSE '' END,
		       coalesce(u.last_name, '-'), y.coach_lost, CASE WHEN y.new_group THEN '!' END)
		FROM year_enrolments($1::uuid, '2027-08-16') y JOIN students s USING (student_id) LEFT JOIN classes c ON c.class_id = y.class_id
		LEFT JOIN school_levels l ON l.level_id = y.level_id LEFT JOIN users u ON u.user_id = y.coach`, yearID)
	if err != nil {
		s.t.Fatal(err)
	}
	out := map[string]string{}
	var name, text string
	if _, err := pgx.ForEachRow(rows, []any{&name, &text}, func() error { out[name] = text; return nil }); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *suite) want(yearID string, want map[string]string) {
	s.t.Helper()
	got := s.children(yearID)
	for name, text := range want {
		if got[name] != text {
			s.t.Errorf("%s: %q, want %q", name, got[name], text)
		}
	}
}

// groups are the groups of the year as "class → grade: class", with "!" for a new one and "≠ class" where the rule would differ now.
func (s *suite) groups(yearID string) string {
	s.t.Helper()
	ctx := context.Background()
	children, err := schoolyear.Children(ctx, s.pool, yearID, date(2027, 8, 16))
	if err != nil {
		s.t.Fatal(err)
	}
	list, err := schoolyear.Groups(ctx, s.pool, yearID, children)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, g := range list {
		text := fmt.Sprintf("%s → %d: %s", g.FromClassName, g.Grade, g.ToClassName)
		if g.New {
			text += "!"
		}
		if g.RuleDiffers {
			text += " ≠ " + g.RuleClassName
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

const firstGroups = `3./4. Klasse → 6: 3./4. Klasse
3./4. Klasse → 7: 5./6. Klasse
5./6. Klasse → 8: 5./6. Klasse
5./6. Klasse → 9: OS 7/8
Basisstufe → 3: Basisstufe
Basisstufe → 4: Basisstufe
Basisstufe → 5: 3./4. Klasse
OS 7/8 → 10: OS 7/8
OS 7/8 → 11: OS 8/9
OS 8/9 → 11: OS 8/9`

// UJ-07.S3 (Go side): the proposal of the fixture school, child by child where a rule shows.
func TestProposal(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	if got := s.groups(y.ID); got != firstGroups {
		t.Errorf("the groups:\n%s", got)
	}
	s.want(y.ID, map[string]string{
		"Mara Egli":     "STAYS 3 Basisstufe Primarschule Hofer",     // Kindergarten → Primarschule
		"Zoe Hug":       "STAYS 5 3./4. Klasse Primarschule Meier",   // outgrows her class, and has the class teacher of the new one
		"Mael Wyss":     "STAYS 7 5./6. Klasse Primarschule Ryser",   // his coach was the class teacher, not one of his own
		"Rafael Oberli": "STAYS 7 5./6. Klasse Primarschule Ammann",  // a coach of his own stays
		"Emma Vogel":    "STAYS 9 OS 7/8 Orientierungsschule Lang",   //
		"Norah Keller":  "STAYS 11 OS 8/9 Orientierungsschule Meier", //
		"Yara Sommer":   "STAYS 11 OS 8/9 Orientierungsschule Lang",  //
		"Jonas Flury":   "FINISHES 11 - Orientierungsschule -",       // the last grade
	})
	got := map[string]int{}
	for _, text := range s.children(y.ID) {
		f := strings.Fields(text)
		got[f[0]]++
	}
	if got["STAYS"] != 46 || got["FINISHES"] != 9 || len(got) != 2 {
		t.Errorf("%v, want 46 and 9", got)
	}
	if n := s.text(`SELECT string_agg(name || ':' || coalesce(u.last_name, '-'), ', ' ORDER BY name) FROM classes c LEFT JOIN users u ON u.user_id = c.class_teacher_user_id
		WHERE academic_year_id = $1::uuid`, y.ID); n != "3./4. Klasse:Meier, 5./6. Klasse:Ryser, Basisstufe:Hofer, OS 7/8:Lang, OS 8/9:Hunziker" {
		t.Errorf("the classes: %s", n)
	}
	// The current year is untouched, and nothing of the next one is a fact.
	if n := s.text(`SELECT count(*)::text FROM student_enrollments WHERE upper(active_period) > '2027-07-03'`); n != "0" {
		t.Errorf("%s enrolments in the year in preparation", n)
	}
}

// The current year goes on, tells its people and says nothing of the next one; the proposal follows, but no group moves silently, and what stands by
// hand stays.
//
// @UJ-07.E22
func TestProposal_followsTheCurrentYear(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	id := func(first string) string {
		return s.text(`SELECT student_id::text FROM students WHERE first_name = $1`, first)
	}
	const day = "2027-06-07"
	now := time.Date(2027, 6, 7, 6, 0, 0, 0, time.UTC)
	ofToday := s.text(`SELECT class_id::text FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = '3./4. Klasse' AND a.name = '2026/27'`)
	basis := s.class(y, "Basisstufe")
	s.must(s.set(y, schoolyear.Choice{ClassID: &basis}, "Mara"))
	s.exec(`DELETE FROM notifications`)
	office := people.Actor{UserID: s.actor.UserID, Roles: s.actor.Roles}
	s.must(s.tx(func(ctx context.Context, tx pgx.Tx) error {
		batch := notify.NewBatch(office.UserID, now)
		for _, name := range []string{"Lia", "Mara"} {
			var grade int
			if err := tx.QueryRow(ctx, `SELECT grade FROM student_enrollments WHERE student_id = $1::uuid`, id(name)).Scan(&grade); err != nil {
				return err
			}
			if _, err := people.ChangeClass(ctx, tx, now, date(2027, 6, 7), office, id(name), people.ClassChange{Grade: grade, ClassID: ofToday, Reason: "Umzug"}, batch); err != nil {
				return err
			}
		}
		if _, err := people.MoveCoachees(ctx, tx, now, date(2027, 6, 7), office, []string{id("Samuel")}, s.teacher("Lang"), "", batch); err != nil {
			return err
		}
		return batch.Close(ctx, tx)
	}))
	if told, next := s.text(`SELECT count(*)::text FROM notifications`), s.text(`
		SELECT count(*)::text FROM notifications WHERE position('2027/28'::bytea IN payload) > 0 OR related_id = $1::uuid OR subject_id = $1::uuid`, y.ID); told == "0" || next != "0" {
		t.Errorf("%s notices, %s of them name the next year", told, next)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, id("Nils"), day)
	alma := s.child("Alma")
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, daterange($2::date, '2027-07-03'), 7, class_id
		FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = '5./6. Klasse' AND a.name = '2026/27'`, alma, day)
	s.want(y.ID, map[string]string{
		"Lia Bachmann":  "STAYS 4 3./4. Klasse Primarschule Meier !",
		"Samuel Rüegg":  "STAYS 7 5./6. Klasse Primarschule Lang",
		"Nils Jost":     "",
		"Alma Zimmerli": "STAYS 8 5./6. Klasse Primarschule Ryser",
	})
	// Lia's group arose just now. It stays where the rule sent it, also when the rule would say something else a moment later.
	s.exec(`INSERT INTO classes (academic_year_id, name, copied_from) SELECT $1::uuid, 'Zweite', class_id FROM classes WHERE name = 'OS 8/9' AND academic_year_id <> $1::uuid`, y.ID)
	s.exec(`UPDATE classes SET copied_from = NULL WHERE academic_year_id = $1::uuid AND name = '3./4. Klasse'`, y.ID)
	s.want(y.ID, map[string]string{"Lia Bachmann": "STAYS 4 3./4. Klasse Primarschule Meier !"})
	s.exec(`UPDATE classes SET copied_from = (SELECT class_id FROM classes WHERE name = '3./4. Klasse' AND academic_year_id <> $1::uuid) WHERE academic_year_id = $1::uuid AND name = '3./4. Klasse'`, y.ID)
	s.exec(`DELETE FROM classes WHERE academic_year_id = $1::uuid AND name = 'Zweite'`, y.ID)
	if got := s.student(y, "Mara"); !got.Changed || got.ClassName != "Basisstufe" || got.RuleClassName != "3./4. Klasse" {
		t.Errorf("Mara, whose class stands by hand: %+v", got)
	}
	// The children of the 6. Klasse leave the 5./6. Klasse: the rule would now send the others elsewhere. The group stays, and says so.
	s.exec(`UPDATE student_enrollments e SET active_period = daterange(lower(e.active_period), $1::date) FROM classes c
		WHERE c.class_id = e.class_id AND c.name = '5./6. Klasse' AND e.grade = 8`, day)
	want := strings.Replace(firstGroups, "3./4. Klasse → 6", "3./4. Klasse → 3: 3./4. Klasse!\n3./4. Klasse → 4: 3./4. Klasse!\n3./4. Klasse → 6", 1)
	want = strings.Replace(want, "5./6. Klasse → 8: 5./6. Klasse\n5./6. Klasse → 9: OS 7/8", "5./6. Klasse → 8: 5./6. Klasse ≠ ", 1)
	if got := s.groups(y.ID); got != want {
		t.Errorf("the groups:\n%s\nwant\n%s", got, want)
	}
}

// Exits, roles, levels and grades are the school's own data; no name stands in the rules.
//
// @UJ-07.E23
func TestProposal_rules(t *testing.T) {
	exit := func(s *suite, last string) {
		s.exec(`INSERT INTO staff_exits (user_id, last_day, planned_at, row_version) SELECT user_id, '2027-07-31', $2, 1 FROM users WHERE last_name = $1`, last, s.now)
	}
	for _, c := range []struct {
		name  string
		setup func(s *suite)
		want  map[string]string
	}{
		{"a class teacher goes", func(s *suite) { exit(s, "Hunziker") }, map[string]string{
			"Norah Keller": "STAYS 11 OS 8/9 Orientierungsschule Meier", "Olivia Nyffeler": "STAYS 11 OS 8/9 Orientierungsschule -"}},
		{"a coach goes", func(s *suite) { exit(s, "Ammann") }, map[string]string{
			"Rafael Oberli": "STAYS 7 5./6. Klasse Primarschule Ryser EXIT", "Anna Nussbaum": "STAYS 6 3./4. Klasse Primarschule Meier EXIT"}},
		{"a coach is no teacher any more", func(s *suite) { s.exec(`UPDATE users SET roles = 8 WHERE last_name = 'Ammann'`) }, map[string]string{
			"Rafael Oberli": "STAYS 7 5./6. Klasse Primarschule Ryser ROLE"}},
		{"coaches anew at a change of the level", func(s *suite) { s.exec(`UPDATE school_settings SET coach_on_level_change = 'OPEN'`) }, map[string]string{
			"Emma Vogel": "STAYS 9 OS 7/8 Orientierungsschule Lang LEVEL", "Rafael Oberli": "STAYS 7 5./6. Klasse Primarschule Ammann"}},
		{"another last grade", func(s *suite) { s.exec(`UPDATE school_settings SET last_grade = 8`) }, map[string]string{
			"Emma Vogel": "FINISHES 8 - Primarschule -", "Norah Keller": "FINISHES 10 - Orientierungsschule -", "Dario Zaugg": "STAYS 8 5./6. Klasse Primarschule Ryser"}},
		{"a level by hand above the new grade goes on", func(s *suite) {
			s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at) SELECT s.student_id, y.academic_year_id, l.level_id, $1
				FROM students s, academic_years y, school_levels l WHERE s.first_name IN ('Dario', 'Emma') AND l.name = 'Orientierungsschule'`, s.now)
		}, map[string]string{
			"Dario Zaugg": "STAYS 8 5./6. Klasse Orientierungsschule* Ryser", // his grade alone would send him back
			"Emma Vogel":  "STAYS 9 OS 7/8 Orientierungsschule Lang"}},       // the level of her new grade says the same
		{"a grade that no level holds", func(s *suite) { s.exec(`UPDATE school_levels SET grade_to = 6 WHERE name = 'Primarschule'`) }, map[string]string{
			"Dario Zaugg": "STAYS 8 5./6. Klasse - Ryser"}},
		{"two classes for a grade", func(s *suite) {
			s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'OS 7' FROM academic_years`)
			s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM classes WHERE name = 'OS 7') WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Elin')`)
		}, map[string]string{
			"Emma Vogel": "STAYS 9 - Orientierungsschule Lang", "Elin Bucher": "STAYS 10 - Orientierungsschule Meier"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSuite(t)
			c.setup(s)
			s.want(s.next().ID, c.want)
		})
	}
}

// A child who waits joins the year of her day, whenever that is created; one of a later year does not (UJ-07.E29, UJ-08.S4).
func TestProposal_entries(t *testing.T) {
	s := newSuite(t)
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Noa"), FirstDay: date(2027, 8, 16), Grade: 1})
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Ava"), FirstDay: date(2027, 7, 20), Grade: 2})
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Ilan"), FirstDay: date(2028, 8, 14), Grade: 1})
	y := s.next()
	s.want(y.ID, map[string]string{"Noa Zimmerli": "ENTERS 1 - Kindergarten -", "Ava Zimmerli": "ENTERS 2 - Kindergarten -", "Ilan Zimmerli": ""})
	children, err := schoolyear.Children(context.Background(), s.pool, y.ID, y.First)
	if err != nil || len(children) != 57 {
		t.Fatalf("%d children, %v", len(children), err)
	}
	for _, c := range children {
		if c.State == schoolyear.Enters && (!c.FirstDay.Equal(y.First) || c.FromClassID != "" || c.FromGrade != -1) {
			t.Errorf("%+v", c)
		}
	}
}

// A second preparation adds only what is missing, and the first year has none.
func TestPrepareYear(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	s.exec(`UPDATE classes SET name = 'Basisstufe Wald', class_teacher_user_id = NULL WHERE name = 'Basisstufe' AND academic_year_id = $1::uuid`, y.ID)
	s.exec(`SELECT prepare_year($1::uuid)`, y.ID)
	if n := s.text(`SELECT count(*)::text FROM year_class_moves`); n != "10" {
		t.Errorf("%s groups after a second preparation", n)
	}
	s.exec(`SELECT prepare_year(academic_year_id) FROM academic_years WHERE name = '2026/27'`)
	if n := s.text(`SELECT count(*)::text FROM classes WHERE academic_year_id <> $1::uuid`, y.ID); n != "5" {
		t.Errorf("%s classes in the current year", n)
	}
	// Released, the same function reads the enrolments.
	s.exec(`UPDATE academic_years SET released_at = $1`, s.now)
	children, err := schoolyear.Children(context.Background(), s.pool, s.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`), date(2027, 1, 11))
	if err != nil || len(children) != 55 || children[0].State != schoolyear.Stays {
		t.Errorf("%d children of the released year, %v", len(children), err)
	}
	if _, ok, err := schoolyear.InPreparation(context.Background(), s.pool); ok || err != nil {
		t.Errorf("a released year is in preparation: %v", err)
	}
}

// The classes of the year with what the school entered; and every read says when the database is gone.
func TestClasses(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	s.exec(`UPDATE classes SET places = 12, class_teacher_user_id = NULL WHERE academic_year_id = $1::uuid AND name = 'OS 7/8'`, y.ID)
	s.exec(`UPDATE classes SET archived_at = $2 WHERE academic_year_id = $1::uuid AND name = 'OS 8/9'`, y.ID, s.now)
	list, err := schoolyear.Classes(context.Background(), s.pool, y.ID)
	if err != nil || len(list) != 4 || list[3].Name != "OS 7/8" || list[3].Places != 12 || list[3].TeacherName != "" || list[0].TeacherName != "Lukas Meier" || list[0].Places != 0 {
		t.Errorf("%+v %v", list, err)
	}
	// Into an archived class nobody goes: the group keeps its answer, and the rule says something else now.
	if got := s.groups(y.ID); !strings.Contains(got, "OS 8/9 → 11: OS 8/9 ≠ ") {
		t.Errorf("the groups:\n%s", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, read := range map[string]func() error{
		"InPreparation": func() error { _, _, err := schoolyear.InPreparation(ctx, s.pool); return err },
		"Children":      func() error { _, err := schoolyear.Children(ctx, s.pool, y.ID, y.First); return err },
		"Classes":       func() error { _, err := schoolyear.Classes(ctx, s.pool, y.ID); return err },
		"Groups":        func() error { _, err := schoolyear.Groups(ctx, s.pool, y.ID, nil); return err },
	} {
		if read() == nil {
			t.Errorf("%s: no error with a cancelled context", name)
		}
	}
}

// An import writes the children one after the other: where a new group goes is asked when all of them stand where they belong, whatever the order.
func TestProposal_groupsOfAnImport(t *testing.T) {
	for _, order := range [][]string{{"Lia", "Samuel"}, {"Samuel", "Lia"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			s := newSuite(t)
			y := s.next()
			// Both come into OS 8/9, Lia with a grade that nobody of it had: with Samuel, who will have a higher one, her group stays in the class.
			grade := map[string]int{"Lia": 4, "Samuel": 5}
			class := s.text(`SELECT class_id::text FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = 'OS 8/9' AND a.name = '2026/27'`)
			s.exec(`DELETE FROM student_enrollments WHERE class_id = $1::uuid`, class)
			s.must(s.tx(func(ctx context.Context, tx pgx.Tx) error {
				for _, name := range order {
					if err := people.SetEnrolment(ctx, tx, date(2027, 6, 7), s.text(`SELECT student_id::text FROM students WHERE first_name = $1`, name), grade[name], class); err != nil {
						return err
					}
				}
				return nil
			}))
			if got := s.children(y.ID)["Lia Bachmann"]; !strings.HasPrefix(got, "STAYS 5 OS 8/9 ") {
				t.Errorf("Lia: %s", got)
			}
		})
	}
}

// REQ-CUST-COMM-032: the office chooses the year of a letter from all of them, the latest first, and reads which one is not released.
func TestAll_theOfficeKnowsTheYearInPreparation(t *testing.T) {
	s := newSuite(t)
	ctx, y := context.Background(), s.next()
	years, err := schoolyear.All(ctx, s.pool)
	if err != nil || len(years) < 2 || years[0].ID != y.ID || years[0].Released || !years[1].Released || !years[1].First.Before(y.First) {
		t.Fatalf("the years: %+v, %v", years, err)
	}
	if got, released, ok, err := schoolyear.ByID(ctx, s.pool, y.ID); err != nil || !ok || released || got != y {
		t.Errorf("the year in preparation: %+v %t %t %v", got, released, ok, err)
	}
	if _, _, ok, err := schoolyear.ByID(ctx, s.pool, "00000000-0000-7000-8000-000000000001"); ok || err != nil {
		t.Errorf("no year: %t %v", ok, err)
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		held, err := schoolyear.Hold(ctx, tx, y.ID)
		if held != y {
			t.Errorf("held: %+v", held)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}
