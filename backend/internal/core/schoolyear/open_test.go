package schoolyear_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
)

// open are the open points of the year as "KIND[:class|person] n names…".
func (s *suite) open(y schoolyear.Year) (out []string) {
	s.t.Helper()
	ctx := context.Background()
	list, err := s.points(ctx, s.pool, y)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, p := range list {
		text := p.Kind
		if of := p.Person + strings.Join(p.Classes, ","); of != "" {
			text += ":" + of
		}
		if p.RuleClass != "" {
			text += "≠" + p.RuleClass
		}
		if len(p.Names) < 4 {
			text += " " + strings.Join(p.Names, ", ")
		}
		if (p.Of == "") != (p.ID() == p.Kind) {
			s.t.Errorf("the ID %s", p.ID())
		}
		out = append(out, text)
	}
	return out
}

func (s *suite) points(ctx context.Context, db schoolyear.Querier, y schoolyear.Year) ([]schoolyear.Point, error) {
	students, err := schoolyear.Students(ctx, db, y.ID, "")
	if err != nil {
		return nil, err
	}
	children, err := schoolyear.Children(ctx, db, y.ID, y.First)
	if err != nil {
		return nil, err
	}
	groups, err := schoolyear.Groups(ctx, db, y.ID, children)
	if err != nil {
		return nil, err
	}
	classes, err := schoolyear.Classes(ctx, db, y.ID)
	if err != nil {
		return nil, err
	}
	return schoolyear.Open(ctx, db, y, students, groups, classes)
}

// UJ-07.S24 (Go): each point comes with what it is about and goes with it; without any the list is empty.
func TestOpen(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	if got := s.open(y); len(got) != 0 {
		t.Fatalf("a fresh year has open points: %q", got)
	}
	mael := s.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael'`)
	class := s.class(y, "OS 7/8")
	for _, c := range []struct{ name, do, undo, want string }{
		{"no class", `INSERT INTO year_student_choices (academic_year_id, student_id, class_set, coach_set, coach_user_id, seen, set_at) SELECT $1::uuid, '` + mael + `', true, true, user_id, '', '2027-05-10' FROM users WHERE last_name = 'Ryser'`,
			`DELETE FROM year_student_choices WHERE academic_year_id = $1::uuid`, "NO_CLASS Mael Wyss"},
		{"no coach", `UPDATE classes SET class_teacher_user_id = NULL WHERE academic_year_id = $1::uuid AND name = '5./6. Klasse'`,
			`UPDATE classes SET class_teacher_user_id = (SELECT user_id FROM users WHERE last_name = 'Ryser') WHERE academic_year_id = $1::uuid AND name = '5./6. Klasse'`, "NO_COACH"},
		{"a full class", `UPDATE classes SET places = 2 WHERE academic_year_id = $1::uuid AND class_id = '` + class + `'`,
			// As many places as children is not too full.
			`UPDATE classes SET places = (SELECT count(*) FROM year_enrolments($1::uuid, '2027-08-16') WHERE class_id = classes.class_id AND state IN ('STAYS', 'ENTERS')) WHERE academic_year_id = $1::uuid AND class_id = '` + class + `'`, "CLASS_FULL:OS 7/8"},
		{"no level", `WITH y AS (SELECT $1::uuid) UPDATE school_levels SET grade_to = 10 FROM y WHERE name = 'Orientierungsschule'`,
			`WITH y AS (SELECT $1::uuid) UPDATE school_levels SET grade_to = 11 FROM y WHERE name = 'Orientierungsschule'`, "NO_LEVEL"},
		{"who leaves", `WITH y AS (SELECT $1::uuid) INSERT INTO staff_exits (user_id, last_day, planned_at, row_version) SELECT user_id, '2027-07-31', '2027-05-10', 1 FROM users, y WHERE last_name = 'Hunziker'`,
			`DELETE FROM staff_exits WHERE $1::uuid IS NOT NULL`, "LEAVES:Simon HunzikerOS 8/9"},
		{"a new group", `UPDATE year_class_moves SET arose = true WHERE academic_year_id = $1::uuid AND new_grade = 3`, `UPDATE year_class_moves SET arose = false WHERE academic_year_id = $1::uuid`, "NEW_GROUP:Basisstufe"},
	} {
		if _, err := s.pool.Exec(context.Background(), c.do, y.ID); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := s.open(y); !slices.ContainsFunc(got, func(p string) bool { return strings.HasPrefix(p, c.want) }) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		s.exec(c.undo, y.ID)
		if got := s.open(y); len(got) != 0 {
			t.Errorf("%s is settled: %q", c.name, got)
		}
	}
}

// A child who enters without a guardian, a level kept by hand and a child whose current year changed after a choice (UJ-07.S24).
func TestOpen_children(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	noa := s.child("Noa")
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: noa, FirstDay: y.First, Grade: 3, Source: schoolyear.Office})
	if got := s.open(y); !slices.Contains(got, "INCOMPLETE Noa Zimmerli") {
		t.Errorf("without a guardian: %q", got)
	}
	s.must(s.set(y, schoolyear.Choice{ClassID: of(s.class(y, "3./4. Klasse"))}, "Mara"))
	s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM classes c JOIN academic_years a USING (academic_year_id) WHERE c.name = '3./4. Klasse' AND a.name = '2026/27')
		WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Mara')`)
	if got := s.open(y); !slices.Contains(got, "CHANGED Mara Egli") {
		t.Errorf("the current year changed: %q", got)
	}
}

// UJ-07.S34 (Go): the settings hold at once for the proposal, each change is one entry of the trail, and nobody saves over what another changed.
func TestSettings(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	ctx := context.Background()
	was, err := schoolyear.ReadSettings(ctx, s.pool)
	if err != nil || was != (schoolyear.Settings{LastGrade: 11, CoachRule: schoolyear.CoachStays, CheckWeeks: true, WaitMinutes: was.WaitMinutes}) {
		t.Fatalf("%+v %v", was, err)
	}
	save := func(now, opened schoolyear.Settings) error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			return schoolyear.SaveSettings(ctx, tx, s.now, s.actor, opened, now)
		})
	}
	trail := func() string {
		return s.text(`SELECT coalesce(string_agg(field || ' ' || before_value || ' ' || after_value, ', ' ORDER BY field), '') FROM admin_audit_log WHERE field LIKE 'year\_%'`)
	}
	next := schoolyear.Settings{LastGrade: 8, CoachRule: schoolyear.CoachOpen, CheckWeeks: false, WaitMinutes: 45}
	s.must(save(next, was))
	if got := trail(); strings.Count(got, ",") != 3 || !strings.Contains(got, "year_last_grade 11 8") || !strings.Contains(got, "year_coach_rule KEEP OPEN") {
		t.Errorf("the trail: %s", got)
	}
	children, err := schoolyear.Children(ctx, s.pool, y.ID, y.First)
	if err != nil {
		t.Fatal(err)
	}
	finish := 0
	for _, c := range children {
		if c.State == schoolyear.Finishes {
			finish++
		}
	}
	if all := schoolyear.FinishingWith(children); finish <= 9 || all[8] != finish || all[11] != 9 || all[0] != 55 {
		t.Errorf("%d finish, the page says %v", finish, all)
	}
	if err := save(was, was); !errors.Is(err, schoolyear.ErrStale) {
		t.Errorf("over another version: %v", err)
	}
	for name, bad := range map[string]schoolyear.Settings{"grade": {LastGrade: 13, CoachRule: "KEEP"}, "rule": {LastGrade: 8, CoachRule: "X"}, "wait": {LastGrade: 8, CoachRule: "KEEP", WaitMinutes: 1441}} {
		if err := save(bad, next); err == nil || errors.Is(err, schoolyear.ErrStale) {
			t.Errorf("%s: %v", name, err)
		}
	}
	before := trail()
	s.must(save(next, next))
	if got := trail(); got != before {
		t.Errorf("a save without a change is in the trail: %s", got)
	}
	for n := 1; n <= 7; n++ {
		if err := s.tx(func(ctx context.Context, tx pgx.Tx) error {
			f := &failingTx{Tx: tx, failAt: n}
			if err := schoolyear.SaveSettings(ctx, f, s.now, s.actor, next, was); (err == nil) != (f.n < n) {
				t.Errorf("statement %d: %v", n, err)
			}
			return errGone // nothing of it stays
		}); !errors.Is(err, errGone) {
			t.Error(err)
		}
	}
}

// Who is named in the preparation reads it on the page of an exit (UJ-07.E36).
func TestPreparedYearOf(t *testing.T) {
	s := newSuite(t)
	ctx := context.Background()
	name := func(who string) string {
		t.Helper()
		got, err := schoolyear.PreparedYearOf(ctx, s.pool, s.text(`SELECT user_id::text FROM users WHERE email = $1`, who+"@example.ch"))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := name("simon.hunziker"); got != "" {
		t.Errorf("without a preparation: %q", got)
	}
	y := s.next()
	if got := name("simon.hunziker"); got != "2027/28" {
		t.Errorf("a class teacher: %q", got)
	}
	if got := name("andrea.brunner"); got != "" {
		t.Errorf("the secretary: %q", got)
	}
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE academic_year_id = $1::uuid`, y.ID)
	s.must(s.set(y, schoolyear.Choice{CoachID: of(s.teacher("Hunziker"))}, "Mael"))
	if got := name("simon.hunziker"); got != "2027/28" {
		t.Errorf("a coach by hand: %q", got)
	}
}
