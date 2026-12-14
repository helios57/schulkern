package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A student's level by hand (slice 2D.15; REQ-CUST-GOV-028; UJ-17.S76, E54).

func (s *site) levelID(name string) string {
	return s.id(`SELECT level_id::text FROM school_levels WHERE name = $1`, name)
}

// asTeacher is the context of a call by a teacher account.
func (s *site) asTeacher(userID string) context.Context {
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s-" + userID, Roles: authz.RoleTeacher})
}

func (s *site) setLevel(ctx context.Context, n int, student, level string) (*corev1.SetStudentLevelResponse, error) {
	return s.svc.SetStudentLevel(ctx, &corev1.SetStudentLevelRequest{IdempotencyKey: key(n), StudentId: student, LevelId: level})
}

// UJ-17.S76 (Go): the school admin sets Tim to another level for the school year and resets it; the person page and
// the class list show it, the family and the coach are told, one audit row each, the streams of the family follow.
func TestSetStudentLevel_setAndReset(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	var gotFacts []string
	s.svc.OnFactsChanged(func(ids []string) { gotFacts = append(gotFacts, ids...) })
	hooks := &people.Hooks{}
	f := &facts{}
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	tim := s.student("Tim", "Aebi")
	if lv := s.person(tim).GetLevel(); lv.GetName() != "Orientierungsschule" || lv.GetByHand() || lv.GetYearName() != "" || lv.GetGradeLevelName() != "Orientierungsschule" {
		t.Fatalf("before: %v", lv)
	}
	before := s.person(tim).GetGrade()
	got, err := s.setLevel(ctx, 1, tim, s.levelID("Kindergarten"))
	if err != nil || got.GetLevel().GetName() != "Kindergarten" || !got.GetLevel().GetByHand() || got.GetLevel().GetYearName() == "" ||
		got.GetLevel().GetGradeLevelName() != "Orientierungsschule" {
		t.Fatalf("set: %v %v", got, err)
	}
	if p := s.person(tim); p.GetLevel().GetName() != "Kindergarten" || p.GetGrade() != before {
		t.Fatalf("the page: %v", p)
	}
	// Family: the student, Ursula and Bernhard (custody); the coach Lukas Meier, since the school admin acted.
	want := []string{"Bernhard Aebi: core.student_level", "Lukas Meier: core.student_level", "Tim Aebi: core.student_level", "Ursula Aebi: core.student_level"}
	if got := s.notices(notify.KindStudentLevel); !slices.Equal(got, want) {
		t.Fatalf("notices %v", got)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'STUDENT_LEVEL_SET' AND field = 'level' AND before_value = 'Orientierungsschule' AND after_value = 'Kindergarten'
		AND subject_id = $1::uuid`, tim); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	if len(gotFacts) != 3 || f.levelFor != tim || len(f.circle) != 3 {
		t.Fatalf("facts %v, hook %+v", gotFacts, f)
	}
	// The class list shows both levels.
	list, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range list.GetClasses() {
		if c.GetName() == "OS 7/8" {
			found = true
			if !slices.Contains(c.GetLevels(), "Kindergarten") || !slices.Contains(c.GetLevels(), "Orientierungsschule") {
				t.Fatalf("OS 7/8 levels: %v", c.GetLevels())
			}
		}
	}
	if !found {
		t.Fatal("no OS 7/8")
	}
	// The same level again: nothing changes; an unknown or malformed level.
	if _, err := s.setLevel(ctx, 2, tim, s.levelID("Kindergarten")); code(err) != codes.FailedPrecondition {
		t.Fatalf("same level: %v", err)
	}
	if _, err := s.setLevel(ctx, 3, tim, "00000000-0000-4000-8000-000000000000"); code(err) != codes.InvalidArgument {
		t.Fatalf("unknown level: %v", err)
	}
	if _, err := s.setLevel(ctx, 4, tim, "x"); code(err) != codes.InvalidArgument {
		t.Fatalf("malformed level: %v", err)
	}
	if _, err := s.setLevel(ctx, 5, "00000000-0000-4000-8000-000000000000", ""); code(err) != codes.NotFound {
		t.Fatalf("unknown student: %v", err)
	}
	// A class and a grade change within the year leave the level alone.
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET grade = 4, class_id = (SELECT class_id FROM classes WHERE name = '3./4. Klasse') WHERE student_id = $1::uuid`, tim); err != nil {
		t.Fatal(err)
	}
	if lv := s.person(tim).GetLevel(); lv.GetName() != "Kindergarten" || !lv.GetByHand() {
		t.Fatalf("after a move: %v", lv)
	}
	// Picking the level of her grade is the reset.
	reset, err := s.setLevel(ctx, 6, tim, s.levelID("Primarschule"))
	if err != nil || reset.GetLevel().GetByHand() || reset.GetLevel().GetName() != "Primarschule" || reset.GetLevel().GetYearName() != "" {
		t.Fatalf("reset: %v %v", reset, err)
	}
	if n := s.count(`SELECT count(*) FROM student_levels`); n != 0 {
		t.Fatalf("%d rows after the reset", n)
	}
	if _, err := s.setLevel(ctx, 7, tim, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("reset twice: %v", err)
	}
}

// UJ-17.S76 (Go): the level by hand ends with the school year without a notice; a later school year has no row.
func TestStudentLevel_endsWithTheSchoolYear(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	if _, err := s.setLevel(s.as("UP-09"), 1, tim, s.levelID("Primarschule")); err != nil {
		t.Fatal(err)
	}
	n := len(s.notices(""))
	// The next school year: the enrolment of the day belongs to a class of another year.
	if _, err := s.pool.Exec(context.Background(), `
		WITH y AS (INSERT INTO academic_years (name, period) VALUES ('2027/28', daterange('2027-08-01', '2028-08-01')) RETURNING academic_year_id),
		     c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Basisstufe 27' FROM y RETURNING class_id)
		UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-01') WHERE student_id = $1::uuid`, tim); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id)
		VALUES ($1::uuid, daterange('2027-08-01', NULL), 2, (SELECT class_id FROM classes WHERE name = 'Basisstufe 27'))`, tim); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(s.clock.Now().AddDate(0, 8, 0))
	lv := s.person(tim).GetLevel()
	if lv.GetByHand() || lv.GetName() != "Kindergarten" || len(s.notices("")) != n {
		t.Fatalf("next year: %v, %d notices", lv, len(s.notices("")))
	}
	if s.count(`SELECT count(*) FROM student_levels`) != 1 {
		t.Fatal("the row of the old year is kept")
	}
}

// UJ-17.E54 (Go): who may set it. The secretary and a teacher who is not her coach never; the coach only while a
// feature with plans is on, and then nobody is told on her side; a guardian and the student never.
func TestSetStudentLevel_whoMay(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	lukas, petra := s.user("Lukas", "Meier"), s.user("Petra", "Lang")
	primar := s.levelID("Kindergarten")
	for who, ctx := range map[string]context.Context{
		"secretary": s.as("UP-12"), "other teacher": s.asTeacher(petra), "guardian": s.as("UP-01"), "student": s.as("UP-03"),
	} {
		if _, err := s.setLevel(ctx, 1, tim, primar); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	// The coach without a feature that plans: no plan of her coachee, no level.
	if _, err := s.setLevel(s.asTeacher(lukas), 2, tim, primar); code(err) != codes.PermissionDenied {
		t.Fatalf("the coach without epochs: %v", err)
	}
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	s.svc.WithHooks(hooks)
	if _, err := s.setLevel(s.asTeacher(petra), 3, tim, primar); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	if s.count(`SELECT count(*) FROM student_levels`) != 0 || s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'STUDENT_LEVEL_SET'`) != 0 {
		t.Fatal("a refusal changed something")
	}
	if _, err := s.setLevel(s.asTeacher(lukas), 4, tim, primar); err != nil {
		t.Fatalf("the coach: %v", err)
	}
	// The coach did it: she is not told, the family is.
	if got, want := s.notices(notify.KindStudentLevel), []string{"Bernhard Aebi: core.student_level", "Tim Aebi: core.student_level", "Ursula Aebi: core.student_level"}; !slices.Equal(got, want) {
		t.Fatalf("notices %v", got)
	}
	// The coach resets; the family is told once more, the school admin is no recipient.
	if _, err := s.setLevel(s.asTeacher(lukas), 5, tim, ""); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindStudentLevel, lukas); n != 0 {
		t.Fatalf("the coach told herself %d times", n)
	}
}

// UJ-17.S76 (Go): an info-only guardian is not told (PROFILES §3, Family); the notice reads the reset text.
func TestSetStudentLevel_noticeTexts(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	ctx := s.as("UP-09")
	ursula, _ := s.guardian(s.id(`SELECT email::text FROM users WHERE first_name = 'Ursula' AND last_name = 'Aebi'`))
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(10), StudentId: tim, GuardianId: ursula,
		Flags: &corev1.GuardianFlags{InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setLevel(ctx, 1, tim, s.levelID("Kindergarten")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setLevel(ctx, 2, tim, ""); err != nil {
		t.Fatal(err)
	}
	var withYear, reset int
	rows, err := s.pool.Query(context.Background(), `SELECT payload FROM notifications WHERE kind = $1`, notify.KindStudentLevel)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		p, err := notify.ParseParams(b)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case p.After == "Kindergarten" && p.Subject != "" && p.Before == "Orientierungsschule":
			withYear++
		case p.After == "Orientierungsschule" && p.Subject == "" && p.Before == "Kindergarten":
			reset++
		}
	}
	if withYear != 3 || reset != 3 {
		t.Fatalf("%d notices of the change, %d of the reset", withYear, reset)
	}
	for _, n := range s.notices(notify.KindStudentLevel) {
		if strings.HasPrefix(n, "Ursula Aebi") {
			t.Fatalf("the info-only guardian was told: %s", n)
		}
	}
}
