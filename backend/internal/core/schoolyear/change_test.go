package schoolyear_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
)

func of[T any](v T) *T { return &v }

func (s *suite) tx(do func(ctx context.Context, tx pgx.Tx) error) error {
	ctx := context.Background()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return do(ctx, tx) })
}

// set saves the choice for the children with these first names, each with the version it has now.
func (s *suite) set(y schoolyear.Year, c schoolyear.Choice, firstNames ...string) error {
	s.t.Helper()
	var saves []schoolyear.Save
	for _, name := range firstNames {
		st := s.student(y, name)
		saves = append(saves, schoolyear.Save{StudentID: st.StudentID, Version: st.Version, Choice: c})
	}
	return s.tx(func(ctx context.Context, tx pgx.Tx) error {
		_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, saves)
		return err
	})
}

func (s *suite) save(y schoolyear.Year, x schoolyear.Save) error {
	return s.tx(func(ctx context.Context, tx pgx.Tx) error {
		_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, []schoolyear.Save{x})
		return err
	})
}

func (s *suite) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *suite) student(y schoolyear.Year, first string) schoolyear.Student {
	s.t.Helper()
	list, err := schoolyear.Students(context.Background(), s.pool, y.ID, s.text(`SELECT student_id::text FROM students WHERE first_name = $1`, first))
	if err != nil || len(list) != 1 {
		s.t.Fatalf("%s: %d children, %v", first, len(list), err)
	}
	return list[0]
}

func (s *suite) teacher(last string) string {
	return s.text(`SELECT user_id::text FROM users WHERE last_name = $1 AND roles & 4 <> 0`, last)
}

func (s *suite) class(y schoolyear.Year, name string) string {
	return s.text(`SELECT class_id::text FROM classes WHERE academic_year_id = $1::uuid AND name = $2`, y.ID, name)
}

func (s *suite) size(y schoolyear.Year, class string) string {
	return s.text(`SELECT count(*)::text FROM year_enrolments($1::uuid, '2027-08-16') e JOIN classes c USING (class_id) WHERE c.name = $2`, y.ID, class)
}

const yearTrail = `SELECT coalesce(string_agg(a.action || ' ' || coalesce(s.first_name || ' ', '') || coalesce(before_value, '') || ' → ' || coalesce(after_value, ''), E'\n' ORDER BY a.at, s.first_name, a.after_value), '')
	FROM admin_audit_log a LEFT JOIN students s ON s.student_id::text = a.subject_id::text WHERE a.action LIKE 'YEAR%'`

// UJ-07.S20, S6 (Go side): one child goes, one gets a coach, one repeats; today nothing changes, and nobody is told.
func TestSaveStudents(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	facts := `SELECT md5(string_agg(e::text, '|' ORDER BY e::text)) FROM student_enrollments e`
	before := s.text(facts)
	s.must(s.set(y, schoolyear.Choice{Goes: of(true)}, "Ida"))
	s.must(s.set(y, schoolyear.Choice{CoachID: of(s.teacher("Lang"))}, "Mara"))
	s.must(s.set(y, schoolyear.Choice{Grade: of(6)}, "Mael"))
	s.want(y.ID, map[string]string{
		"Ida Kälin": "GOES 3 - Primarschule -",
		"Mara Egli": "STAYS 3 Basisstufe Primarschule Lang",
		"Mael Wyss": "STAYS 6 3./4. Klasse Primarschule Meier", // he repeats: his class, its class teacher
	})
	mara, mael := s.student(y, "Mara"), s.student(y, "Mael")
	if mara.ByHand != schoolyear.HandCoach || mara.RuleCoachName != "Miriam Hofer" || mara.CoachName != "Petra Lang" || mara.FromCoachName != "Miriam Hofer" ||
		mara.FromLevelName != "Kindergarten" || mara.SetByName != "Andrea Brunner" || mara.SetAt == nil || mara.Changed {
		t.Errorf("Mara: %+v", mara)
	}
	if mael.ByHand != schoolyear.HandGrade || mael.RuleGrade != 7 || mael.InGroup() || mael.NewGroup {
		t.Errorf("Mael: %+v", mael)
	}
	if got := s.size(y, "Basisstufe") + " " + s.size(y, "5./6. Klasse"); got != "6 8" {
		t.Errorf("the classes: %s, want 6 and 8", got)
	}
	if got := s.text(yearTrail); got != "YEAR_STUDENT_SET Ida  → goes:true\nYEAR_STUDENT_SET Mael  → grade:6\nYEAR_STUDENT_SET Mara  → coach:Petra Lang" {
		t.Errorf("the audit trail:\n%s", got)
	}
	// Every field by hand, then back to the proposal: as before, with a version of its own each time.
	all := schoolyear.Choice{Goes: of(false), Grade: of(8), ClassID: of(""), LevelID: of(s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)), CoachID: of("")}
	s.must(s.set(y, all, "Mael"))
	s.want(y.ID, map[string]string{"Mael Wyss": "STAYS 8 - Orientierungsschule -"})
	if v := s.student(y, "Mael"); v.ByHand != 31 || v.Version == mael.Version || v.Hand.ClassID == nil || *v.Hand.ClassID != "" {
		t.Errorf("everything by hand: %+v", v)
	}
	s.must(s.set(y, schoolyear.Choice{}, "Mael"))
	s.want(y.ID, map[string]string{"Mael Wyss": "STAYS 7 5./6. Klasse Primarschule Ryser"})
	// Who would finish stays all the same.
	s.must(s.set(y, schoolyear.Choice{Goes: of(false)}, "Jonas"))
	if got := s.student(y, "Jonas"); got.State != schoolyear.Stays || got.Grade != 12 || !got.RuleGoes {
		t.Errorf("Jonas: %+v", got)
	}
	// The same again writes nothing.
	n := s.text(`SELECT count(*)::text FROM admin_audit_log`)
	s.must(s.set(y, schoolyear.Choice{Goes: of(false)}, "Jonas"))
	if got := s.text(`SELECT count(*)::text FROM admin_audit_log`); got != n {
		t.Errorf("%s audit rows, before %s", got, n)
	}
	if got := s.text(facts); got != before {
		t.Error("an enrolment of the current year changed")
	}
	if got := s.text(`SELECT count(*)::text FROM notifications`); got != "0" {
		t.Errorf("%s notices", got)
	}
}

// UJ-07.S21 (Go side): many children in one transaction, all or none, and exactly back.
func TestSaveStudents_manyAndBack(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	s.must(s.set(y, schoolyear.Choice{Goes: of(true)}, "Ida"))
	five := []string{"Ben", "Ella", "Jan", "Lia", "Nils"}
	before := s.children(y.ID)
	s.must(s.set(y, schoolyear.Choice{CoachID: of(s.teacher("Ammann"))}, five...))
	if n := s.text(`SELECT count(*)::text FROM year_enrolments($1::uuid, '2027-08-16') e JOIN users u ON u.user_id = e.coach WHERE u.last_name = 'Ammann' AND e.by_hand = 16`, y.ID); n != "5" {
		t.Fatalf("%s children with the coach", n)
	}
	s.must(s.set(y, schoolyear.Choice{}, five...))
	for name, was := range before {
		if got := s.children(y.ID)[name]; got != was {
			t.Errorf("%s after Rückgängig: %s, before %s", name, got, was)
		}
	}
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'YEAR_STUDENT_SET'`); n != "11" {
		t.Errorf("%s audit rows, want one per child each time", n)
	}
	// One of them was saved by somebody else meanwhile: nothing of the whole step is written.
	ben, ella := s.student(y, "Ben"), s.student(y, "Ella")
	s.must(s.set(y, schoolyear.Choice{Grade: of(3)}, "Ella"))
	err := s.tx(func(ctx context.Context, tx pgx.Tx) error {
		_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, []schoolyear.Save{
			{StudentID: ella.StudentID, Version: ella.Version, Choice: schoolyear.Choice{Goes: of(true)}}, {StudentID: ben.StudentID, Version: ben.Version, Choice: schoolyear.Choice{Goes: of(true)}}})
		return err
	})
	if !errors.Is(err, schoolyear.ErrStale) || s.student(y, "Ben").State != schoolyear.Stays {
		t.Errorf("a stale child among them: %v, Ben is %s", err, s.student(y, "Ben").State)
	}
}

// What stands by hand stays when the current year changes, is marked, and is seen after a confirmation.
func TestSaveStudents_theCurrentYearChanged(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	basis := s.class(y, "Basisstufe")
	s.must(s.set(y, schoolyear.Choice{ClassID: &basis}, "Mara"))
	s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = '3./4. Klasse' AND a.name = '2026/27')
		WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Mara')`)
	got := s.student(y, "Mara")
	if !got.Changed || got.ClassName != "Basisstufe" || got.RuleClassName != "3./4. Klasse" || got.FromClassName != "3./4. Klasse" {
		t.Errorf("after the change of class: %+v", got)
	}
	// Another coach from a list that says nothing of it leaves the change open, also when the coach is set back.
	mara, coach := got, s.text(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND may_coach(user_id)`)
	for _, c := range []*string{&coach, nil, nil} {
		s.must(s.save(y, schoolyear.Save{StudentID: mara.StudentID, Version: mara.Version, Choice: schoolyear.Choice{ClassID: &basis, CoachID: c}, KeepsOpen: true}))
		if mara = s.student(y, "Mara"); !mara.Changed || c != nil && mara.CoachID != coach {
			t.Errorf("after another coach: %+v", mara)
		}
	}
	s.must(s.set(y, schoolyear.Choice{ClassID: &basis}, "Mara"))
	if got := s.student(y, "Mara"); got.Changed || got.ClassName != "Basisstufe" {
		t.Errorf("after keeping it: %+v", got)
	}
}

func TestSaveStudents_refuses(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	mara := s.student(y, "Mara")
	unknown := "00000000-0000-4000-8000-000000000001"
	oldClass := s.text(`SELECT class_id::text FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = 'Basisstufe' AND a.name = '2026/27'`)
	current := s.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`)
	save := func(year string, saves ...schoolyear.Save) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, year, saves)
			return err
		})
	}
	choice := func(c schoolyear.Choice) schoolyear.Save {
		return schoolyear.Save{StudentID: mara.StudentID, Choice: c}
	}
	for name, c := range map[string]struct {
		err  error
		want error
	}{
		"no year":               {save("x", choice(schoolyear.Choice{})), schoolyear.ErrNotFound},
		"an unknown year":       {save(unknown, choice(schoolyear.Choice{})), schoolyear.ErrNotFound},
		"the current year":      {save(current, choice(schoolyear.Choice{})), schoolyear.ErrReleased},
		"no student":            {save(y.ID, schoolyear.Save{StudentID: "x"}), schoolyear.ErrNotFound},
		"a child of no year":    {save(y.ID, schoolyear.Save{StudentID: s.child("Noa")}), schoolyear.ErrNotFound},
		"twice":                 {save(y.ID, choice(schoolyear.Choice{}), choice(schoolyear.Choice{})), schoolyear.ErrInvalid{Field: "student_id"}},
		"a grade":               {save(y.ID, choice(schoolyear.Choice{Grade: of(13)})), schoolyear.ErrInvalid{Field: "grade"}},
		"no class":              {save(y.ID, choice(schoolyear.Choice{ClassID: of("x")})), schoolyear.ErrInvalid{Field: "class_id"}},
		"a class of this year":  {save(y.ID, choice(schoolyear.Choice{ClassID: &oldClass})), schoolyear.ErrInvalid{Field: "class_id"}},
		"no level":              {save(y.ID, choice(schoolyear.Choice{LevelID: of("")})), schoolyear.ErrInvalid{Field: "level_id"}},
		"an unknown level":      {save(y.ID, choice(schoolyear.Choice{LevelID: &unknown})), schoolyear.ErrInvalid{Field: "level_id"}},
		"a coach who is none":   {save(y.ID, choice(schoolyear.Choice{CoachID: &s.actor.UserID})), schoolyear.ErrInvalid{Field: "coach_user_id"}},
		"an old version":        {save(y.ID, schoolyear.Save{StudentID: mara.StudentID, Version: 7, Choice: schoolyear.Choice{Goes: of(true)}}), schoolyear.ErrStale},
		"nothing, never opened": {save(y.ID, choice(schoolyear.Choice{})), nil},
	} {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: %v, want %v", name, c.err, c.want)
		}
	}
	if n := s.text(`SELECT count(*)::text FROM year_student_choices`); n != "0" {
		t.Errorf("%s choices after the refusals", n)
	}
	// The database refuses too, for whoever forgets to ask; a class or an account that goes takes nothing with it.
	s.exec(`UPDATE academic_years SET released_at = $1`, s.now)
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO year_student_choices (academic_year_id, student_id, seen, set_at) VALUES ($1::uuid, $2::uuid, '', $3)`, y.ID, mara.StudentID, s.now); err == nil {
		t.Error("a choice in a released year")
	}
}

// Two people save the same child at once: one of them is stale, and nothing is lost.
func TestSaveStudents_twoAtOnce(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	mara := s.student(y, "Mara")
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = s.tx(func(ctx context.Context, tx pgx.Tx) error {
				_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, []schoolyear.Save{{StudentID: mara.StudentID, Choice: schoolyear.Choice{Grade: of(i)}}})
				return err
			})
		})
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, schoolyear.ErrStale) {
			t.Errorf("%v", err)
		}
	}
	if ok != 1 || s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'YEAR_STUDENT_SET'`) != "1" {
		t.Errorf("%d saves went through", ok)
	}
}

// UJ-07.S22 (Go side): a new class, two groups sent there, the empty class removed; the current year stays.
func TestMovesAndClasses(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	now := s.text(`SELECT string_agg(c.name || coalesce(u.last_name, ''), ',' ORDER BY c.name) FROM classes c JOIN academic_years a USING (academic_year_id) LEFT JOIN users u ON u.user_id = c.class_teacher_user_id WHERE a.name = '2026/27'`)
	class := func(id string, f schoolyear.ClassFields, opened *schoolyear.ClassFields) (out string, err error) {
		err = s.tx(func(ctx context.Context, tx pgx.Tx) error {
			out, err = schoolyear.SaveClass(ctx, tx, s.now, s.actor, y.ID, id, f, opened)
			return err
		})
		return out, err
	}
	hunziker := s.teacher("Hunziker")
	os9, err := class("", schoolyear.ClassFields{Name: " OS 9 ", TeacherID: hunziker, Places: 12}, nil)
	s.must(err)
	from := func(name string) string {
		return s.text(`SELECT class_id::text FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = $1 AND a.name = '2026/27'`, name)
	}
	version := func(name string, grade int) int64 {
		children, err := schoolyear.Children(context.Background(), s.pool, y.ID, y.First)
		s.must(err)
		list, err := schoolyear.Groups(context.Background(), s.pool, y.ID, children)
		s.must(err)
		i := slices.IndexFunc(list, func(g schoolyear.Group) bool { return g.FromClassName == name && g.Grade == grade })
		if i < 0 {
			t.Fatalf("no group %s %d", name, grade)
		}
		return list[i].Version
	}
	move := func(m schoolyear.Move) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.SetMove(ctx, tx, s.now, s.actor, y.ID, m)
			return err
		})
	}
	remove := func(id string) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			return schoolyear.RemoveClass(ctx, tx, s.now, s.actor, y.ID, id)
		})
	}
	os89 := s.class(y, "OS 8/9")
	var used schoolyear.UsedError
	if err := remove(os89); !errors.As(err, &used) || used.Children != 9 || used.Error() == "" {
		t.Errorf("removing a class with children: %v", err)
	}
	s.must(move(schoolyear.Move{FromClassID: from("OS 7/8"), Grade: 11, ToClassID: os9, Version: version("OS 7/8", 11)}))
	if err := move(schoolyear.Move{FromClassID: from("OS 7/8"), Grade: 11, ToClassID: os89, Version: 1}); !errors.Is(err, schoolyear.ErrStale) {
		t.Errorf("a group somebody else sent elsewhere: %v", err)
	}
	s.must(move(schoolyear.Move{FromClassID: from("OS 8/9"), Grade: 11, ToClassID: os9, Version: version("OS 8/9", 11)}))
	if got := s.size(y, "OS 9") + " " + s.size(y, "OS 8/9") + " " + s.size(y, "OS 7/8"); got != "9 0 13" {
		t.Errorf("the classes hold %s, want 9, 0 and 13", got)
	}
	s.must(remove(os89))
	if err := remove(os89); !errors.Is(err, schoolyear.ErrNotFound) {
		t.Errorf("removing it again: %v", err)
	}
	// A child who arrives in the current year goes with the group.
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-06-07,2027-07-03)', 10, $2::uuid)`, s.child("Alma"), from("OS 7/8"))
	s.want(y.ID, map[string]string{"Alma Zimmerli": "STAYS 11 OS 9 Orientierungsschule Hunziker"})
	// Open, child by child.
	s.must(move(schoolyear.Move{FromClassID: from("OS 7/8"), Grade: 11, Version: version("OS 7/8", 11)}))
	s.want(y.ID, map[string]string{"Alma Zimmerli": "STAYS 11 - Orientierungsschule -"})

	opened := schoolyear.ClassFields{Name: "OS 7/8", TeacherID: s.teacher("Lang")}
	changed := opened
	changed.Places = 12
	os78 := s.class(y, "OS 7/8")
	_, err = class(os78, changed, &opened)
	s.must(err)
	if _, err := class(os78, schoolyear.ClassFields{Name: "OS 7"}, &opened); !errors.Is(err, schoolyear.ErrStale) {
		t.Errorf("a class somebody else saved: %v", err)
	}
	for field, f := range map[string]schoolyear.ClassFields{"class_name_empty": {Name: " "}, "class_name_long": {Name: strings.Repeat("ü", 41)}, "class_name_taken": {Name: "OS 9"},
		"places": {Name: "OS 7", Places: -1}, "site_id": {Name: "OS 7", SiteID: "x"}, "class_teacher": {Name: "OS 7", TeacherID: s.actor.UserID}} {
		if _, err := class(os78, f, nil); !errors.Is(err, schoolyear.ErrInvalid{Field: field}) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := class("", schoolyear.ClassFields{Name: "x", SiteID: "00000000-0000-4000-8000-000000000001"}, nil); !errors.Is(err, schoolyear.ErrInvalid{Field: "site_id"}) {
		t.Errorf("an unknown site: %v", err)
	}
	if _, err := class("", schoolyear.ClassFields{Name: "x", TeacherID: "x"}, nil); !errors.Is(err, schoolyear.ErrInvalid{Field: "class_teacher"}) {
		t.Errorf("no teacher: %v", err)
	}
	for name, id := range map[string]string{"no ID": "x", "a class of this year": from("OS 7/8")} {
		if _, err := class(id, schoolyear.ClassFields{Name: "x"}, nil); !errors.Is(err, schoolyear.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if err := remove(id); !errors.Is(err, schoolyear.ErrNotFound) {
			t.Errorf("removing %s: %v", name, err)
		}
	}
	for name, c := range map[string]struct {
		m    schoolyear.Move
		want error
	}{
		"no class":             {schoolyear.Move{FromClassID: "x"}, schoolyear.ErrInvalid{Field: "class_id"}},
		"a group that is none": {schoolyear.Move{FromClassID: os9, Grade: 11}, schoolyear.ErrNotFound},
		"to a class of today":  {schoolyear.Move{FromClassID: from("OS 7/8"), Grade: 11, ToClassID: from("OS 8/9")}, schoolyear.ErrInvalid{Field: "class_id"}},
	} {
		if err := move(c.m); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := s.text(`SELECT string_agg(c.name || coalesce(u.last_name, ''), ',' ORDER BY c.name) FROM classes c JOIN academic_years a USING (academic_year_id) LEFT JOIN users u ON u.user_id = c.class_teacher_user_id WHERE a.name = '2026/27'`); got != now {
		t.Errorf("the classes of the current year: %s, before %s", got, now)
	}
	if got := s.text(yearTrail); !strings.Contains(got, "YEAR_CLASS_SET  → OS 9||Simon Hunziker|12") || !strings.Contains(got, "YEAR_GROUP_MOVED OS 7/8|11|OS 8/9 → OS 7/8|11|OS 9") ||
		!strings.Contains(got, "YEAR_GROUP_MOVED OS 7/8|11|OS 9 → OS 7/8|11|") || !strings.Contains(got, "YEAR_CLASS_SET OS 8/9||Simon Hunziker| → ") {
		t.Errorf("the audit trail:\n%s", got)
	}
}

// seen is what somebody reads who looks at the year now.
func (s *suite) seen(yearID string) schoolyear.Seen {
	s.t.Helper()
	p, err := schoolyear.Count(context.Background(), s.pool, yearID)
	s.must(err)
	return schoolyear.Seen{State: p.State}
}

// UJ-07.E27 (Go side): what goes and what stays, the first proposal again, and an empty year that can be removed.
func TestResetAndRemove(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	first := s.groups(y.ID)
	classes := `SELECT string_agg(concat_ws('|', c.name, u.last_name, c.places), ',' ORDER BY c.name) FROM classes c LEFT JOIN users u ON u.user_id = c.class_teacher_user_id WHERE academic_year_id = $1::uuid`
	firstClasses := s.text(classes, y.ID)
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Noa"), FirstDay: y.First, Grade: 1, ClassID: s.class(y, "Basisstufe")})
	s.must(s.set(y, schoolyear.Choice{Goes: of(true)}, "Ida", "Noa"))
	s.exec(`UPDATE year_class_moves SET to_class_id = NULL, set_at = $1 WHERE new_grade = 11`, s.now)
	// Two names change places, one class goes, one is new.
	s.exec(`UPDATE classes SET name = 'x' WHERE academic_year_id = $1::uuid AND name = 'OS 7/8'`, y.ID)
	s.exec(`UPDATE classes SET name = 'OS 7/8', places = 3 WHERE academic_year_id = $1::uuid AND name = 'OS 8/9'`, y.ID)
	s.exec(`UPDATE classes SET name = 'OS 8/9', class_teacher_user_id = NULL WHERE academic_year_id = $1::uuid AND name = 'x'`, y.ID)
	s.exec(`DELETE FROM classes WHERE academic_year_id = $1::uuid AND name = '5./6. Klasse'`, y.ID)
	s.exec(`INSERT INTO classes (academic_year_id, name) VALUES ($1::uuid, 'Neu')`, y.ID)
	p, err := schoolyear.Count(context.Background(), s.pool, y.ID)
	if err != nil || p != (schoolyear.Prepared{Choices: 2, Moves: 2, Classes: 4, Entries: 1, Holidays: p.Holidays, State: p.State}) || p.State == "" {
		t.Errorf("before: %+v %v", p, err)
	}
	remove := func(keeps ...schoolyear.Keeps) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			return schoolyear.Remove(ctx, tx, s.now, s.actor, y.ID, s.seen(y.ID), nil, keeps...)
		})
	}
	if err := remove(); !errors.Is(err, schoolyear.ErrNotEmpty) {
		t.Errorf("removing a year with a child who enters: %v", err)
	}
	reset := func(seen schoolyear.Seen) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.Reset(ctx, tx, s.now, s.actor, y.ID, seen)
			return err
		})
	}
	// She read what goes, and then somebody changed a child again: the numbers are the same, and still nothing goes that she has not seen.
	seen := s.seen(y.ID)
	s.must(s.set(y, schoolyear.Choice{Grade: of(5)}, "Ida"))
	if err := reset(seen); !errors.Is(err, schoolyear.ErrStale) {
		t.Errorf("a reset of something she has not seen: %v", err)
	}
	// Whoever a restriction names reads the numbers without the child kept from her, and confirms those.
	ida := s.student(y, "Ida").StudentID
	without, err := schoolyear.Count(context.Background(), s.pool, y.ID, ida)
	if err != nil || without.Choices != 1 || without.State == s.seen(y.ID).State {
		t.Errorf("without Ida: %+v %v", without, err)
	}
	s.must(reset(schoolyear.Seen{State: without.State, Without: []string{ida}}))
	if got := s.groups(y.ID); got != first {
		t.Errorf("the groups after the reset:\n%s\nwant\n%s", got, first)
	}
	if got := s.text(classes, y.ID); got != firstClasses {
		t.Errorf("the classes after the reset: %s, want %s", got, firstClasses)
	}
	s.want(y.ID, map[string]string{"Noa Zimmerli": "ENTERS 1 Basisstufe Kindergarten Hofer", "Ida Kälin": "STAYS 4 Basisstufe Primarschule Hofer"})
	if p, err := schoolyear.Count(context.Background(), s.pool, y.ID); err != nil || p != (schoolyear.Prepared{Entries: 1, Holidays: p.Holidays, State: p.State}) {
		t.Errorf("after: %+v %v", p, err)
	}
	s.exec(`DELETE FROM student_entries`)
	kept := func(v bool, err error) schoolyear.Keeps {
		return func(context.Context, schoolyear.Querier, string) (bool, error) { return v, err }
	}
	if err := remove(kept(false, nil), kept(true, nil)); !errors.Is(err, schoolyear.ErrNotEmpty) {
		t.Errorf("a year with an epoch: %v", err)
	}
	if err := remove(kept(false, errGone)); !errors.Is(err, errGone) {
		t.Errorf("a feature that cannot answer: %v", err)
	}
	s.exec(`INSERT INTO chores (academic_year_id, class_id, name, created_at) SELECT $1::uuid, class_id, 'Tafel', '2027-06-01' FROM classes WHERE academic_year_id = $1::uuid LIMIT 1`, y.ID)
	if err := remove(); !errors.Is(err, schoolyear.ErrNotEmpty) {
		t.Errorf("a year that a chore names: %v", err)
	}
	s.exec(`DELETE FROM chores`)
	s.must(remove(kept(false, nil)))
	if n := s.text(`SELECT count(*)::text FROM academic_years`); n != "1" {
		t.Errorf("%s school years", n)
	}
	if err := remove(); !errors.Is(err, schoolyear.ErrNotFound) {
		t.Errorf("removing it again: %v", err)
	}
}

// Whatever statement fails, the caller hears of it.
func TestChanges_everyStatementFails(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	ben, os78 := s.student(y, "Ben"), s.class(y, "OS 7/8")
	from := s.text(`SELECT copied_from::text FROM classes WHERE class_id = $1::uuid`, os78)
	for name, do := range map[string]func(ctx context.Context, tx pgx.Tx) error{
		"a child": func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, []schoolyear.Save{{StudentID: ben.StudentID, Choice: schoolyear.Choice{Goes: of(true)}}})
			return err
		},
		"a group": func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.SetMove(ctx, tx, s.now, s.actor, y.ID, schoolyear.Move{FromClassID: from, Grade: 10, ToClassID: os78, Version: 1})
			return err
		},
		"a class": func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.SaveClass(ctx, tx, s.now, s.actor, y.ID, os78, schoolyear.ClassFields{Name: "OS 7"}, nil)
			return err
		},
		"a reset": func(ctx context.Context, tx pgx.Tx) error {
			_, err := schoolyear.Reset(ctx, tx, s.now, s.actor, y.ID, s.seen(y.ID))
			return err
		},
		"a remove": func(ctx context.Context, tx pgx.Tx) error {
			return schoolyear.Remove(ctx, tx, s.now, s.actor, y.ID, s.seen(y.ID), nil)
		},
	} {
		failed := 0
		for i := 1; ; i++ {
			err := s.tx(func(ctx context.Context, tx pgx.Tx) error {
				if err := do(ctx, &failingTx{Tx: tx, failAt: i}); err != nil {
					return err
				}
				return pgx.ErrTxClosed // it went through: roll back
			})
			if errors.Is(err, pgx.ErrTxClosed) {
				break
			}
			if !errors.Is(err, errGone) {
				t.Errorf("%s, statement %d: %v", name, i, err)
			}
			if failed++; failed > 30 {
				t.Fatalf("%s: no end", name)
			}
		}
		if failed < 3 {
			t.Errorf("%s: only %d statements", name, failed)
		}
	}
}
