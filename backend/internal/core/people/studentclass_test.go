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
func (s *site) setClass(ctx context.Context, n int, student string, grade int32, class string) (*corev1.SetStudentClassResponse, error) {
	return s.svc.SetStudentClass(ctx, &corev1.SetStudentClassRequest{IdempotencyKey: key(n), StudentId: student, Grade: grade, ClassId: class})
}

// REQ-CUST-GOV-069: another grade and class from today on. The history keeps the old one, the level and the coach who is the class teacher follow, everyone concerned is told, and her streams follow.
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
	if _, err := s.setClass(ctx, 1, leo, 7, class); err != nil {
		t.Fatal(err)
	}
	p := s.person(leo)
	if p.GetGrade() != 7 || p.GetClassName() != "5./6. Klasse" || p.GetCoachName() != "Daniel Ryser" {
		t.Fatalf("Leo: %v", p)
	}
	if n := s.count(`SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid AND class_id = $2::uuid AND grade = 5 AND upper(active_period) = '2027-01-11'`, leo, old); n != 1 {
		t.Error("the history lost the class he had")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PERSON_UPDATED' AND subject_id = $1::uuid AND (field = 'grade' AND before_value = '5' AND after_value = '7'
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

	// The class alone, the same day.
	if _, err := s.setClass(ctx, 2, leo, 7, old); err != nil {
		t.Fatal(err)
	}
	if p := s.person(leo); p.GetGrade() != 7 || p.GetClassName() != "3./4. Klasse" {
		t.Fatalf("the class alone: %v", p)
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

// A level set by hand stays, and the hint counts what no longer lies in her grid.
func TestSetStudentClass_staysAndHint(t *testing.T) {
	s := newSite(t)
	hooks := &people.Hooks{}
	hooks.AddPlans(byGrade{&facts{}})
	s.svc.WithHooks(hooks)
	tim := s.student("Tim", "Aebi")
	if _, err := s.setLevel(s.as("UP-09"), 1, tim, s.levelID("Kindergarten")); err != nil {
		t.Fatal(err)
	}
	out, err := s.setClass(s.as("UP-09"), 2, tim, 4, s.class("3./4. Klasse"))
	if err != nil {
		t.Fatal(err)
	}
	if p := s.person(tim); p.GetLevel().GetName() != "Kindergarten" || !p.GetLevel().GetByHand() || p.GetGrade() != 4 || out.GetOldGridEnrolments() != 1 {
		t.Errorf("%v, %d", p, out.GetOldGridEnrolments())
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PERSON_UPDATED' AND subject_id = $1::uuid AND field IN ('grade', 'class')`, tim); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if got := s.notices(notify.KindStudentClass); !slices.Contains(got, "Tim Aebi: core.student_class") {
		t.Errorf("Tim himself is not told: %v", got)
	}
}

// What it refuses, and nothing of it is written.
func TestSetStudentClass_refusals(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	leo, own := s.student("Leo", "Keller"), s.class("3./4. Klasse")
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Nächstes Jahr' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO classes (academic_year_id, name, archived_at) SELECT academic_year_id, 'Aufgelöst', $1 FROM academic_years WHERE name <> '2027/28'`, s.clock.Now())
	for i, c := range []struct {
		student string
		grade   int32
		class   string
		code    codes.Code
		why     string
	}{
		{"x", 5, own, codes.NotFound, "not found"}, {key(99), 5, own, codes.NotFound, "not found"},
		{leo, 13, own, codes.InvalidArgument, "grade"}, {leo, -1, own, codes.InvalidArgument, "grade"},
		{leo, 5, "x", codes.InvalidArgument, "class_id"}, {leo, 5, key(99), codes.InvalidArgument, "class_id"},
		{leo, 5, s.class("Nächstes Jahr"), codes.InvalidArgument, "class_id"}, {leo, 5, s.class("Aufgelöst"), codes.FailedPrecondition, "class_archived"},
		{leo, 5, own, codes.FailedPrecondition, "same_class"},
	} {
		if _, err := s.setClass(ctx, 10+i, c.student, c.grade, c.class); code(err) != c.code || !strings.HasSuffix(err.Error(), c.why) {
			t.Errorf("%d %s: %v", i, c.why, err)
		}
	}
	if _, err := s.setClass(context.Background(), 40, leo, 6, own); code(err) != codes.Unauthenticated {
		t.Error("without a session")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`) + len(s.notices(notify.KindStudentClass)); n != 0 {
		t.Errorf("a refusal wrote %d rows", n)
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
		(SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM notifications), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM processed_commands))`
	cut.EveryStatement(t, s.pool, "the class by hand", state, func() error {
		_, err := svc.SetStudentClass(ctx, &corev1.SetStudentClassRequest{IdempotencyKey: key(1), StudentId: leo, Grade: 7, ClassId: class})
		return err
	})
}
