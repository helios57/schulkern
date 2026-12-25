package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// setClass gives the student a grade and a class.
func (s *site) setClass(ctx context.Context, n int, student string, grade int32, class, reason string) (*corev1.SetStudentClassResponse, error) {
	return s.svc.SetStudentClass(ctx, &corev1.SetStudentClassRequest{IdempotencyKey: key(n), StudentId: student, Grade: grade, ClassId: class, Reason: reason})
}

// REQ-CUST-GOV-069: another grade and class from today on. The history keeps the old one, the level and the coach who is the class teacher follow, both are
// corrections of the import, everyone concerned is told, and her streams follow.
func TestSetStudentClass(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	var told []string
	s.svc.OnFactsChanged(func(ids []string) { told = append(told, ids...) })
	hooks, f := &people.Hooks{}, &facts{}
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	leo, daniel, lukas := s.student("Leo", "Keller"), s.id(`SELECT user_id::text FROM users WHERE last_name = 'Ryser'`), s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, leo) // the class teacher is his coach
	old, class := s.class("3./4. Klasse"), s.class("5./6. Klasse")
	if _, err := s.setClass(ctx, 1, leo, 7, class, "Überspringt ein Jahr"); err != nil {
		t.Fatal(err)
	}
	p := s.person(leo)
	if p.GetGrade() != 7 || p.GetClassName() != "5./6. Klasse" || p.GetCoachName() != "Daniel Ryser" {
		t.Fatalf("Leo: %v", p)
	}
	if n := s.count(`SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid AND class_id = $2::uuid AND grade = 5 AND upper(active_period) = '2027-01-11'`, leo, old); n != 1 {
		t.Error("the history lost the class he had")
	}
	c := p.GetCorrections()
	if len(c) != 2 || c[0].GetField() != "grade" || c[0].GetSourceValue() != "5" || c[0].GetValue() != "7" || c[1].GetField() != "class" || c[1].GetSourceValue() != "3./4. Klasse" || c[1].GetReason() != "Überspringt ein Jahr" {
		t.Errorf("the corrections: %v", c)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'FIELD_CORRECTED' AND subject_id = $1::uuid AND (field = 'grade' AND before_value = '5' AND after_value = '7'
		OR field = 'class' AND before_value = '3./4. Klasse' AND after_value = '5./6. Klasse')`, leo); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED' AND subject_id = $1::uuid AND after_value = 'Daniel Ryser'`, leo); n != 1 {
		t.Errorf("%d audit rows of the coach", n)
	}
	want := []string{"Daniel Ryser: core.student_class", "Lukas Meier: core.student_class", "Mirjam Keller: core.student_class"}
	if got := s.notices(notify.KindStudentClass); !slices.Equal(got, want) {
		t.Errorf("told: %v", got)
	}
	_, mirjam := s.guardian("mirjam@example.ch")
	for user, text := range map[string]string{mirjam: "Neue Klasse von Leo: 5. Klasse · 5./6. Klasse (bisher 3. Klasse · 3./4. Klasse)", daniel: "Neue Klasse von Leo Keller: 5. Klasse · 5./6. Klasse (bisher 3. Klasse · 3./4. Klasse)"} {
		roles := authz.RoleGuardian
		if user == daniel {
			roles = authz.RoleTeacher
		}
		list, _, err := notify.NewReader(notify.NewRegistry()).List(context.Background(), s.pool, authz.Subject{UserID: user, Roles: roles}, s.clock.Now(), "de-CH", 5)
		if err != nil || len(list) == 0 || list[0].What != text {
			t.Errorf("the notice: %+v %v", list, err)
		}
	}
	if !slices.Contains(told, lukas) || !slices.Contains(told, daniel) || !slices.Contains(told, mirjam) || f.levelFor != leo || f.called != 1 {
		t.Errorf("the streams: %v, the features: %+v", told, f)
	}

	// The class alone, the same day, and without a reason back at the values of the import: the corrections go. The button does it one field at a time.
	if _, err := s.setClass(ctx, 2, leo, 7, old, "Doch noch in der alten Klasse"); err != nil {
		t.Fatal(err)
	}
	if p := s.person(leo); p.GetGrade() != 7 || p.GetClassName() != "3./4. Klasse" || len(p.GetCorrections()) != 1 {
		t.Fatalf("the class alone: %v", p)
	}
	if _, err := s.svc.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(3), Id: leo, Field: "grade"}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(leo); p.GetGrade() != 5 || len(p.GetCorrections()) != 0 {
		t.Fatalf("without the correction: %v", p)
	}
	if _, err := s.setClass(ctx, 4, leo, 5, class, "Probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(5), Id: leo, Field: "class"}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(leo); p.GetClassName() != "3./4. Klasse" || len(p.GetCorrections()) != 0 {
		t.Fatalf("back in his class: %v", p)
	}
	if _, err := s.svc.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(6), Id: leo, Field: "class"}); code(err) != codes.NotFound {
		t.Errorf("without a correction: %v", err)
	}
}

// byGrade has two enrolments in the grid of the grade 9 and one in every other one.
type byGrade struct{ *facts }

func (byGrade) OwnGridEnrolments(ctx context.Context, tx people.Querier, now time.Time, student string) ([]string, error) {
	var grade int
	if err := tx.QueryRow(ctx, `SELECT grade FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date`, student, now.Format(time.DateOnly)).Scan(&grade); err != nil {
		return nil, err
	}
	return []string{"a", "b"}[:map[bool]int{true: 2, false: 1}[grade == 9]], nil
}

// A level set by hand stays, the hint counts what no longer lies in her grid, and a child the school entered itself needs no reason.
func TestSetStudentClass_staysAndHint(t *testing.T) {
	s := newSite(t)
	hooks := &people.Hooks{}
	hooks.AddPlans(byGrade{&facts{}})
	s.svc.WithHooks(hooks)
	tim := s.student("Tim", "Aebi")
	if _, err := s.setLevel(s.as("UP-09"), 1, tim, s.levelID("Kindergarten")); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE students SET external_source = NULL, external_id = NULL WHERE student_id = $1::uuid`, tim)
	out, err := s.setClass(s.as("UP-09"), 2, tim, 4, s.class("3./4. Klasse"), "")
	if err != nil {
		t.Fatal(err)
	}
	if p := s.person(tim); p.GetLevel().GetName() != "Kindergarten" || !p.GetLevel().GetByHand() || p.GetGrade() != 4 || len(p.GetCorrections()) != 0 || out.GetOldGridEnrolments() != 1 {
		t.Errorf("%v, %d", p, out.GetOldGridEnrolments())
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PERSON_UPDATED' AND subject_id = $1::uuid AND field IN ('grade', 'class')`, tim); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if got := s.notices(notify.KindStudentClass); !slices.Contains(got, "Tim Aebi: core.student_class") {
		t.Errorf("Tim himself is not told: %v", got)
	}
}

// What it refuses, and what a correction of the last school year still says: nothing.
func TestSetStudentClass_refusals(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	leo, own, other := s.student("Leo", "Keller"), s.class("3./4. Klasse"), s.class("OS 7/8")
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Nächstes Jahr' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO classes (academic_year_id, name, archived_at) SELECT academic_year_id, 'Aufgelöst', $1 FROM academic_years WHERE name <> '2027/28'`, s.clock.Now())
	for i, c := range []struct {
		student string
		grade   int32
		class   string
		reason  string
		code    codes.Code
		why     string
	}{
		{"x", 5, own, "g", codes.NotFound, "not found"}, {key(99), 5, own, "g", codes.NotFound, "not found"},
		{leo, 13, own, "g", codes.InvalidArgument, "grade"}, {leo, -1, own, "g", codes.InvalidArgument, "grade"},
		{leo, 5, "x", "g", codes.InvalidArgument, "class_id"}, {leo, 5, key(99), "g", codes.InvalidArgument, "class_id"},
		{leo, 5, s.class("Nächstes Jahr"), "g", codes.InvalidArgument, "class_id"}, {leo, 5, s.class("Aufgelöst"), "g", codes.FailedPrecondition, "class_archived"},
		{leo, 5, own, "g", codes.FailedPrecondition, "same_class"}, {leo, 6, own, " ", codes.InvalidArgument, "reason"},
		{leo, 6, own, strings.Repeat("x", people.MaxReason+1), codes.InvalidArgument, "reason"},
	} {
		if _, err := s.setClass(ctx, 10+i, c.student, c.grade, c.class, c.reason); code(err) != c.code || !strings.HasSuffix(err.Error(), c.why) {
			t.Errorf("%d %s: %v", i, c.why, err)
		}
	}
	if _, err := s.setClass(context.Background(), 40, leo, 6, own, "g"); code(err) != codes.Unauthenticated {
		t.Error("without a session")
	}
	if n := s.count(`SELECT count(*) FROM field_overrides`) + len(s.notices(notify.KindStudentClass)); n != 0 {
		t.Errorf("a refusal wrote %d rows", n)
	}
	if _, err := s.setClass(ctx, 41, leo, 6, other, "Probe"); err != nil {
		t.Fatal(err)
	}
	// In the next school year he has a class of that year: the corrections of the old one say nothing any more, and a new one has the source of its year.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-16') WHERE student_id = $1::uuid AND active_period @> '2027-07-01'::date`, leo)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Zweite' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 6, $2::uuid)`, leo, s.class("Nächstes Jahr"))
	s.clock.Set(time.Date(2027, 9, 1, 8, 0, 0, 0, time.UTC))
	if c := s.person(leo).GetCorrections(); len(c) != 0 {
		t.Errorf("of the old year: %v", c)
	}
	if _, err := s.setClass(ctx, 42, leo, 6, s.class("Zweite"), "Neue Gruppe"); err != nil {
		t.Fatal(err)
	}
	if c := s.person(leo).GetCorrections(); len(c) != 1 || c[0].GetSourceValue() != "Nächstes Jahr" {
		t.Errorf("of the new year: %v", c)
	}
}

// A failure of any statement stops the change; nothing is half written.
func TestSetStudentClass_everyStatement(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	leo, class := s.student("Leo", "Keller"), s.class("5./6. Klasse")
	pool, cut := testfx.Faulty(t, s.pool)
	svc := people.NewService(pool, s.clock, quietLog(), "")
	state := `SELECT concat((SELECT string_agg(grade || class_id::text || active_period::text, ',' ORDER BY student_id, active_period) FROM student_enrollments),
		(SELECT count(*) FROM field_overrides), (SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM notifications), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM processed_commands))`
	cut.EveryStatement(t, s.pool, "the class by hand", state, func() error {
		_, err := svc.SetStudentClass(ctx, &corev1.SetStudentClassRequest{IdempotencyKey: key(1), StudentId: leo, Grade: 7, ClassId: class, Reason: "Probe"})
		return err
	})
	cut.EveryStatement(t, s.pool, "back to the class of the import", state, func() error {
		_, err := svc.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(2), Id: leo, Field: "class"})
		return err
	})
}
