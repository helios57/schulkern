package people_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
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

// asAdmin is the context of a call by a second school admin.
func (s *site) asAdmin(userID string) context.Context {
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s-" + userID, Roles: authz.RoleSchoolAdmin})
}

func (s *site) setLevel(ctx context.Context, n int, student, level string) (*corev1.SetStudentLevelResponse, error) {
	return s.setLevelFrom(ctx, n, student, level, nil)
}

// byHandOrGrade: student_level_id looks for a level by hand only where the child has a row of one (0647), and says what it said before: the level by hand of the day,
// else that of the grade. It returns in how many weeks of a child a level by hand holds.
func (s *site) byHandOrGrade() (byHand int) {
	s.t.Helper()
	var rows, differ int
	if err := s.pool.QueryRow(context.Background(), `
		SELECT count(*), count(h.level_id), count(*) FILTER (WHERE student_level_id(se.student_id, d.day::date, since.day) IS DISTINCT FROM coalesce(h.level_id,
		      (SELECT l.level_id FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to)))
		FROM student_enrollments se
		CROSS JOIN LATERAL generate_series(lower(se.active_period), least(coalesce(upper(se.active_period) - 1, 'infinity'), lower(se.active_period) + 400), interval '1 week') AS d(day)
		CROSS JOIN LATERAL (VALUES (d.day::date), (d.day::date - 60)) AS since(day)
		CROSS JOIN LATERAL (SELECT student_hand_level_id(se.student_id, d.day::date, since.day) AS level_id) h`).Scan(&rows, &byHand, &differ); err != nil {
		s.t.Fatal(err)
	}
	s.t.Logf("compared %d levels, %d by hand", rows, byHand)
	if rows == 0 || differ != 0 {
		s.t.Errorf("%d of %d levels are another one", differ, rows)
	}
	return byHand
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
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'STUDENT_LEVEL_SET' AND field = 'level' AND before_value = 'Orientierungsschule' AND after_value = 'Kindergarten (' || to_char($2::date, 'DD.MM.YYYY') || ')'
		AND subject_id = $1::uuid`, tim, s.clock.Now()); n != 1 {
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
		WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-01', '2028-08-01'), '2026-08-17') RETURNING academic_year_id),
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
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(10), StudentId: tim, GuardianId: ursula,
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

// setLevelFrom sets a level by hand from a day on ("" resets, no day: today).
func (s *site) setLevelFrom(ctx context.Context, n int, student, level string, from *commonv1.LocalDate) (*corev1.SetStudentLevelResponse, error) {
	s.t.Helper()
	out, err := s.svc.SetStudentLevel(ctx, &corev1.SetStudentLevelRequest{IdempotencyKey: key(n), StudentId: student, LevelId: level, FromDay: from})
	if byHand := s.byHandOrGrade(); out.GetLevel().GetByHand() && byHand == 0 {
		s.t.Error("a level was set by hand, and none was compared")
	}
	return out, err
}

// levelOn is the name of the student's level on a day, for the span that began on since (student_level_id).
func (s *site) levelOn(student, day, since string) string {
	return s.id(`SELECT coalesce((SELECT name FROM school_levels WHERE level_id = student_level_id($1::uuid, $2::date, $3::date)), '')`, student, day, since)
}

// UJ-17.S101, E102 (Go): a level by hand holds from a day on: the days before keep the level they had, a span that had begun
// keeps it too, a later change ends it, and a change for an earlier day takes the place of everything after it.
func TestSetStudentLevel_fromADay(t *testing.T) {
	s := newSite(t)
	ctx, tim := s.as("UP-09"), s.student("Tim", "Aebi")
	primar, kinder := s.levelID("Primarschule"), s.levelID("Kindergarten")
	grade := "Orientierungsschule"
	set := func(n int, level string, y, m, d int) *commonv1.StudentLevel {
		t.Helper()
		got, err := s.setLevelFrom(ctx, n, tim, level, day(y, m, d))
		if err != nil {
			t.Fatalf("%s from %d-%d-%d: %v", level, y, m, d, err)
		}
		return got.GetLevel()
	}
	want := func(when, since, level string) {
		t.Helper()
		if got := s.levelOn(tim, when, since); got != level {
			t.Fatalf("on %s (since %s): %q, want %q", when, since, got, level)
		}
	}
	// Today is Monday 2027-01-11. From 1 March on: today nothing changes, the change is named.
	lv := set(1, primar, 2027, 3, 1)
	if lv.GetName() != grade || lv.GetByHand() || lv.GetNextName() != "Primarschule" || !lv.GetNextByHand() || lv.GetNextDay().GetMonth() != 3 {
		t.Fatalf("a later change: %v", lv)
	}
	want("2027-02-28", "2027-02-28", grade)
	want("2027-03-01", "2027-03-01", "Primarschule")
	// An epoch that began on 22 February keeps the level it began with, also on a day after the change.
	want("2027-03-10", "2027-02-22", grade)
	want("2027-04-12", "2027-04-12", "Primarschule")
	// Reset from 1 May on: the days in between stay as they were.
	set(2, "", 2027, 5, 1)
	want("2027-04-30", "2027-04-30", "Primarschule")
	want("2027-05-01", "2027-05-01", grade)
	want("2027-05-20", "2027-04-20", "Primarschule")
	if s.count(`SELECT count(*) FROM student_levels`) != 0 || s.count(`SELECT count(*) FROM student_level_history`) != 1 {
		t.Fatal("the ended level stands in the history alone")
	}
	// A second level within the first: it ends the first, and what came after gives way.
	set(3, kinder, 2027, 4, 1)
	want("2027-03-31", "2027-03-31", "Primarschule")
	want("2027-05-20", "2027-05-20", "Kindergarten")
	// Today's page names the first change only.
	if p := s.person(tim).GetLevel(); p.GetNextName() != "Primarschule" || p.GetByHand() {
		t.Fatalf("the page: %v", p)
	}
	// From an earlier day on, also one in the past, everything after it goes.
	lv = set(4, kinder, 2026, 11, 2)
	if !lv.GetByHand() || lv.GetName() != "Kindergarten" || lv.GetFromDay().GetMonth() != 11 || lv.GetNextDay() != nil {
		t.Fatalf("from November on: %v", lv)
	}
	want("2026-11-01", "2026-11-01", grade)
	want("2027-03-15", "2027-03-15", "Kindergarten")
	if s.count(`SELECT count(*) FROM student_level_history`) != 0 {
		t.Fatal("a history row is left")
	}
	// The end of a level that holds today, for a later day.
	if lv = set(5, "", 2027, 2, 1); !lv.GetByHand() || lv.GetNextName() != grade || lv.GetNextByHand() {
		t.Fatalf("an end in February: %v", lv)
	}
	// Nothing would change, a day outside the school year, no day at all.
	if _, err := s.setLevelFrom(ctx, 6, tim, "", day(2027, 3, 1)); code(err) != codes.FailedPrecondition {
		t.Fatalf("the same again: %v", err)
	}
	for n, d := range []*commonv1.LocalDate{day(2026, 6, 30), day(2027, 9, 1), day(2027, 2, 30)} {
		if _, err := s.setLevelFrom(ctx, 7+n, tim, kinder, d); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "from_day") {
			t.Fatalf("%v: %v", d, err)
		}
	}
	// A level held at any time cannot be removed from the levels (the history counts as well).
	if s.count(`SELECT count(*) FROM student_level_history WHERE level_id = $1::uuid`, kinder) != 1 {
		t.Fatal("the ended level is kept")
	}
	// The notices name the day.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND position(convert_to('01.02.2027', 'UTF8') IN payload) > 0`, notify.KindStudentLevel); n != 4 {
		t.Fatalf("%d notices name 1 February", n)
	}
}

// Issue #361 (Go): the rows of the previous binary. A row without a first day holds for the whole school year, and its write
// and its reset work beside a history; the history keeps the days before.
func TestStudentLevel_previousBinary(t *testing.T) {
	s := newSite(t)
	ctx, tim := context.Background(), s.student("Tim", "Aebi")
	kinder := s.levelID("Kindergarten")
	old := `INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, academic_year_id, $2::uuid, $3 FROM academic_years WHERE period @> $3::timestamptz::date
		ON CONFLICT (student_id, academic_year_id) DO UPDATE SET level_id = EXCLUDED.level_id, set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at`
	if _, err := s.pool.Exec(ctx, old, tim, kinder, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if lv := s.person(tim).GetLevel(); lv.GetName() != "Kindergarten" || !lv.GetByHand() || lv.GetFromDay().GetMonth() != 8 {
		t.Fatalf("a row for the whole year: %v", lv)
	}
	if got := s.levelOn(tim, "2026-09-01", "2026-09-01"); got != "Kindergarten" {
		t.Fatalf("in September: %q", got)
	}
	// The new binary changes it from March on; then the previous one resets and sets again.
	if _, err := s.setLevelFrom(s.as("UP-09"), 1, tim, s.levelID("Primarschule"), day(2027, 3, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM student_levels WHERE student_id = $1::uuid`, tim); err != nil {
		t.Fatal(err)
	}
	if a, b := s.levelOn(tim, "2027-02-01", "2027-02-01"), s.levelOn(tim, "2027-03-01", "2027-03-01"); a != "Kindergarten" || b != "Orientierungsschule" {
		t.Fatalf("after its reset: %q, then %q", a, b)
	}
	if _, err := s.pool.Exec(ctx, old, tim, s.levelID("Spielgruppe"), s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if a, b := s.levelOn(tim, "2027-02-01", "2027-02-01"), s.levelOn(tim, "2027-03-01", "2027-03-01"); a != "Kindergarten" || b != "Spielgruppe" {
		t.Fatalf("after its save: %q, then %q", a, b)
	}
}

// Issue #361 (Go): a student who joined within a running epoch takes a level set from her first day on at once.
func TestStudentLevel_joinsWithinTheSpan(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET active_period = daterange('2027-01-11', upper(active_period)) WHERE student_id = $1::uuid`, tim); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setLevel(s.as("UP-09"), 1, tim, s.levelID("Kindergarten")); err != nil {
		t.Fatal(err)
	}
	if got := s.levelOn(tim, "2027-01-11", "2026-12-07"); got != "Kindergarten" {
		t.Fatalf("in the epoch she joined: %q", got)
	}
}

// Issue #361 (Go): the school admin and the coach change one student's level at the same moment, for different days. The
// enrolment is locked first, so one runs after the other: the days never overlap and one level at most is open.
func TestSetStudentLevel_atOnce(t *testing.T) {
	s := newSite(t)
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	s.svc.WithHooks(hooks)
	tim, admin, coach := s.student("Tim", "Aebi"), s.as("UP-09"), s.asTeacher(s.user("Lukas", "Meier"))
	levels := []string{s.levelID("Primarschule"), s.levelID("Kindergarten"), ""}
	var wg sync.WaitGroup
	for i := range 12 {
		ctx := admin
		if i%2 == 1 {
			ctx = coach
		}
		wg.Go(func() {
			_, err := s.setLevelFrom(ctx, 100+i, tim, levels[i%3], day(2027, 2, 1+i))
			if err != nil && code(err) != codes.FailedPrecondition { // nothing would change
				t.Errorf("call %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	if n := s.count(`SELECT count(*) FROM student_levels l JOIN student_level_history h USING (student_id, academic_year_id) WHERE upper(h.period) > l.from_day`); n != 0 {
		t.Fatalf("%d levels overlap", n)
	}
}

// A broken connection is an error, never a student without a level.
func TestReadStudentLevel_error(t *testing.T) {
	s := newSite(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if l, err := people.ReadStudentLevel(gone, s.pool, s.clock.Now(), s.student("Tim", "Aebi")); err == nil || l != nil {
		t.Fatalf("a cancelled read: %v %v", l, err)
	}
	if ok, err := people.LockCoachOf(gone, s.pool, s.clock.Now(), s.student("Tim", "Aebi"), s.user("Lukas", "Meier")); err == nil || ok {
		t.Fatalf("a cancelled check of the coach: %v %v", ok, err)
	}
}

// Issue #361 (Go): the preview counts the enrolments that stay in the old grid; it writes nothing and tells nobody. Everyone who
// may not set the level may not ask either.
func TestSetStudentLevel_preview(t *testing.T) {
	s := newSite(t)
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	s.svc.WithHooks(hooks)
	tim := s.student("Tim", "Aebi")
	ask := func(ctx context.Context, n int, level string, preview bool) (*corev1.SetStudentLevelResponse, error) {
		return s.svc.SetStudentLevel(ctx, &corev1.SetStudentLevelRequest{IdempotencyKey: key(n), StudentId: tim, LevelId: level, Preview: preview})
	}
	kinder := s.levelID("Kindergarten")
	got, err := ask(s.as("UP-09"), 1, kinder, true)
	if err != nil || got.GetOldGridEnrolments() != 1 {
		t.Fatalf("the preview: %v %v", got, err)
	}
	if s.count(`SELECT count(*) FROM student_levels`) != 0 || len(s.notices(notify.KindStudentLevel)) != 0 ||
		s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'STUDENT_LEVEL_SET'`) != 0 {
		t.Fatal("a preview wrote something")
	}
	if _, err := ask(s.asTeacher(s.user("Petra", "Lang")), 2, kinder, true); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	if got, err = ask(s.as("UP-09"), 1, kinder, false); err != nil || got.GetOldGridEnrolments() != 1 || !got.GetLevel().GetByHand() {
		t.Fatalf("the save with the key of the preview: %v %v", got, err)
	}
	// Back to the level of her grade: the enrolment lies in her grid again, none is left behind.
	if got, err = ask(s.as("UP-09"), 3, "", true); err != nil || got.GetOldGridEnrolments() != 0 {
		t.Fatalf("the reset: %v %v", got, err)
	}
}
