package plans_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func (s *site) noticesAbout(user, kind, student string) int {
	return s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND subject_id = $3::uuid`, user, kind, student)
}

func (s *site) saveRules(ctx context.Context, grid string, rules ...*epochsv1.GridGradeRule) (*epochsv1.SaveGridGradeRulesResponse, error) {
	return plans.NewRuleService(s.svc).SaveGridGradeRules(ctx, &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: key(), GridId: grid, Rules: rules})
}

// UJ-17.S79, E57, E58, UJ-16.E27, REQ-CUST-ACAD-043: a rule shows the grid to a grade at its site without an unlock, the
// default grid and a foreign site are refused, the family is told once, an unlock is refused for such a grid, and the
// removal of the rule hides the offerings again but keeps the enrolments.
func TestGridRules_showAGridToAGrade(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		facts = append(facts, ids...)
	})
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	admin, coach := s.as(w.admin), s.as(w.coach)
	rule := &epochsv1.GridGradeRule{Grade: grade}

	// The refusals change nothing.
	if _, err := s.saveRules(admin, w.def, rule); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "grid_not_unlockable") {
		t.Errorf("the default grid: %v", err)
	}
	if _, err := s.saveRules(admin, w.def); code(err) != codes.FailedPrecondition {
		t.Errorf("the default grid with an empty list: %v", err)
	}
	if _, err := s.saveRules(admin, w.upper, &epochsv1.GridGradeRule{Grade: grade, SiteId: w.first}); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "rule_site") {
		t.Errorf("a foreign site: %v", err)
	}
	if _, err := s.saveRules(admin, w.allSites, &epochsv1.GridGradeRule{Grade: grade, SiteId: "00000000-0000-4000-8000-000000000009"}); code(err) != codes.InvalidArgument {
		t.Errorf("an unknown site: %v", err)
	}
	if _, err := s.saveRules(admin, w.upper, rule, rule); code(err) != codes.InvalidArgument {
		t.Errorf("a grade twice: %v", err)
	}
	if _, err := s.saveRules(admin, w.upper, &epochsv1.GridGradeRule{Grade: 13}); code(err) != codes.InvalidArgument {
		t.Errorf("a grade out of range: %v", err)
	}
	if _, err := s.saveRules(admin, "x", rule); code(err) != codes.InvalidArgument {
		t.Errorf("a bad grid: %v", err)
	}
	if _, err := s.saveRules(admin, "00000000-0000-4000-8000-000000000009", rule); code(err) != codes.NotFound {
		t.Errorf("an unknown grid: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM grid_grade_rules`) != 0 || len(facts) != 0 || s.seesOffering(w.user, w.offering) {
		t.Fatal("a refusal changes nothing")
	}

	// Saved: the grid of her site shows to her, the choice of the coach no longer offers it, and nothing is unlocked.
	got, err := s.saveRules(admin, w.upper, rule)
	if err != nil || len(got.Rules) != 1 || got.Rules[0].SiteId != w.site || got.Rules[0].SiteName != "Spielhausen" || got.Rules[0].StudentCount < 1 {
		t.Fatalf("save: %v %v", got, err)
	}
	if !s.seesOffering(w.user, w.offering) {
		t.Fatal("the rule shows the offering")
	}
	plan, err := s.svc.GetPlan(coach, &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch})
	if err != nil || !slices.Equal(names(plan.GridUnlocks.ByRule), []string{"Oberstufe Spielhausen"}) || len(plan.GridUnlocks.Unlocked) != 0 ||
		slices.Contains(names(plan.GridUnlocks.Unlockable), "Oberstufe Spielhausen") {
		t.Fatalf("the plan of the coach: %v %v", plan.GetGridUnlocks(), err)
	}
	if _, err := s.unlock(coach, w, w.upper, true); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "grid_not_unlockable") {
		t.Errorf("unlock of a grid by rule: %v", err)
	}
	family := s.concerned(w.coach, []string{w.user}, nil)
	family = slices.DeleteFunc(family, func(u string) bool { return u == w.coach })
	for _, u := range family {
		if s.noticesAbout(u, plans.KindGridRule, w.student) != 1 {
			t.Errorf("one notice for %s", u)
		}
	}
	if s.noticesAbout(w.coach, plans.KindGridRule, w.student) != 0 {
		t.Error("the coach is not told")
	}
	if s.auditRows("SETTINGS_CHANGED") < 1 {
		t.Error("an audit row")
	}
	// Exactly the families of the students the rule reaches: her grade at the Spielhausen, not on the grid as their own; no coach.
	rows, err := s.pool.Query(context.Background(), `
		SELECT DISTINCT u FROM (
		    SELECT st.user_id::text AS u FROM students st
		    UNION SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id)
		          WHERE sg.valid_period @> $1::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only) x
		WHERE u IS NOT NULL AND u IN (
		    SELECT st.user_id::text FROM students st JOIN student_enrollments se USING (student_id)
		    WHERE se.active_period @> $1::date AND se.grade = $2::int AND student_site_id(se.student_id, $1::date) = $3::uuid AND student_grid_id(se.student_id, $1::date) <> $4::uuid
		    UNION SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id) JOIN student_enrollments se USING (student_id)
		    WHERE sg.valid_period @> $1::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		      AND se.active_period @> $1::date AND se.grade = $2::int AND student_site_id(se.student_id, $1::date) = $3::uuid AND student_grid_id(se.student_id, $1::date) <> $4::uuid)
		ORDER BY u`, "2026-10-06", grade, w.site, w.upper)
	if err != nil {
		t.Fatal(err)
	}
	reached, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(facts)
	if !slices.Equal(slices.Compact(facts), reached) || slices.Contains(facts, w.coach) || !slices.Contains(reached, w.user) {
		t.Errorf("the streams of the families follow, not the coach's: %v, want %v", facts, reached)
	}

	// The same list again changes nothing; she enrols; the rule is removed: hidden for others, her enrolment keeps it visible.
	notices := s.count(`SELECT count(*)::integer FROM notifications`)
	if _, err := s.saveRules(admin, w.upper, rule); err != nil || s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Errorf("the same list: %v", err)
	}
	if _, err := s.enrol(s.as(w.user), w.offering, ""); err != nil {
		t.Fatalf("enrol: %v", err)
	}
	if _, err := s.saveRules(admin, w.upper); err != nil {
		t.Fatal(err)
	}
	if !s.seesOffering(w.user, w.offering) {
		t.Error("her enrolment keeps the offering")
	}
	for _, u := range family {
		if s.noticesAbout(u, plans.KindGridRule, w.student) != 2 {
			t.Errorf("two notices for %s", u)
		}
	}
	if s.count(`SELECT count(*)::integer FROM enrolments WHERE status = 'CONFIRMED' AND offering_id = $1::uuid`, w.offering) != 1 {
		t.Error("the enrolment stays")
	}
}

// REQ-CUST-ACAD-043: a rule for the grid that is her own, or a class that moved to another site, tells nobody; a rule of every
// site on a grid of all sites with a level shows it everywhere.
func TestGridRules_ownGridAndSiteMove(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	admin := s.as(w.admin)
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	before := s.count(`SELECT count(*)::integer FROM notifications`)
	if _, err := s.saveRules(admin, w.own, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*)::integer FROM notifications`) != before {
		t.Error("her own grid tells nobody")
	}
	if _, err := s.saveRules(admin, w.upper, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	n := s.count(`SELECT count(*)::integer FROM notifications`)
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.first)
	if s.seesOffering(w.user, w.offering) || s.count(`SELECT count(*)::integer FROM notifications`) != n {
		t.Error("a move of the class hides the grid without a notice")
	}
	if _, err := s.saveRules(admin, w.allSites, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	// A rule for every site shows the grid wherever her class is.
	if s.count(`SELECT CASE WHEN student_grid_by_rule($1::uuid, $2::uuid, '2026-12-01') THEN 1 ELSE 0 END`, w.student, w.allSites) != 1 {
		t.Error("the rule of every site shows the grid at the Lernwil too")
	}
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.site)
	if s.count(`SELECT CASE WHEN student_grid_by_rule($1::uuid, $2::uuid, '2026-12-01') THEN 1 ELSE 0 END`, w.student, w.allSites) != 1 {
		t.Error("and at the Spielhausen")
	}
	list, err := plans.NewRuleService(s.svc).ListGridGradeRules(admin, &epochsv1.ListGridGradeRulesRequest{GridId: w.allSites})
	if err != nil || len(list.Rules) != 1 || list.Rules[0].SiteId != "" {
		t.Errorf("list: %v %v", list, err)
	}
	if _, err := plans.NewRuleService(s.svc).ListGridGradeRules(admin, &epochsv1.ListGridGradeRulesRequest{GridId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad grid: %v", err)
	}
	if _, err := plans.NewRuleService(s.svc).ListGridGradeRules(admin, &epochsv1.ListGridGradeRulesRequest{GridId: "00000000-0000-4000-8000-000000000009"}); code(err) != codes.NotFound {
		t.Errorf("an unknown grid: %v", err)
	}
}

// REALTIME §2: the streams of the student and her guardians carry the scope of a grid the rule shows to her grade, and lose
// it with the rule or with a move of her class.
func TestGridRules_streamsFollow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	svc := events.NewService(s.pool, events.NewHub()).WithClock(clocktest.NewFakeClock(s.clock.Now()))
	svc.AddGridSource(plans.UnlockedGrids)
	scope := events.GridScope(w.upper, w.year)
	has := func(user string) bool {
		return slices.Contains(svc.ScopesOf(context.Background(), session.Principal{UserID: user, SessionID: "s", Roles: authz.RoleGuardian}), scope)
	}
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	if has(w.user) {
		t.Fatal("no scope before")
	}
	if _, err := s.saveRules(s.as(w.admin), w.upper, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	if !has(w.user) || has(w.coach) {
		t.Errorf("after the rule: student %t, coach %t", has(w.user), has(w.coach))
	}
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.first)
	if has(w.user) {
		t.Error("a move of her class ends it")
	}
}

func TestGridRules_noticeTexts(t *testing.T) {
	t.Parallel()
	render := plans.GridRuleRenderers()[plans.KindGridRule]
	if !render.AboutStudent {
		t.Fatal("the notice is about a student")
	}
	leo := func(own bool) *notify.Student {
		return &notify.Student{FirstName: "Mael", LastName: "Wyss", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	shown := func(subject string) notify.Params {
		return notify.Params{Before: "rule_shown", After: "Oberstufe Spielhausen", Subject: subject}
	}
	hidden := notify.Params{Before: "rule_hidden", After: "Oberstufe Spielhausen", Subject: "6"}
	for _, c := range []struct {
		l      i18n.Locale
		own    bool
		params notify.Params
		want   string
	}{
		{i18n.DeCH, false, shown("6"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für die 4. Klasse)."},
		{i18n.DeCH, true, shown("6"), "Für dich sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für die 4. Klasse)."},
		{i18n.DeCH, false, shown("6:Eigene Stufe"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für die Klassenstufe «Eigene Stufe»)."},
		{i18n.DeCH, false, hidden, "Für Mael sind die Angebote von «Oberstufe Spielhausen» nicht mehr sichtbar. Die Einschreibungen bleiben."},
		{i18n.DeCH, true, hidden, "Für dich sind die Angebote von «Oberstufe Spielhausen» nicht mehr sichtbar. Deine Einschreibungen bleiben."},
		{i18n.DeCH, false, shown("0"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für die Spielgruppe)."},
		{i18n.DeCH, false, shown("2"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für den Kindergarten)."},
		{i18n.DeCH, false, shown("9"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für die OS 7)."},
		{i18n.DeCH, false, shown("12"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar (Regel der Schule für das 10. Schuljahr)."},
		{i18n.En, false, shown("6"), "The offerings of «Oberstufe Spielhausen» are now also visible for Mael (the school's rule for grade 4)."},
	} {
		got := render.Render(c.l, notify.View{Params: c.params, Student: leo(c.own)})
		if got.What != c.want || got.Topic == "" || got.Link != "/plan" {
			t.Errorf("%s: %+v, want %q", c.l, got, c.want)
		}
	}
	// The topic is the subject of the neutral email and the push: it names neither a child nor a grid.
	if got := render.Render(i18n.DeCH, notify.View{Params: shown("6"), Student: leo(false)}); strings.Contains(got.Topic, "Mael") || strings.Contains(got.Topic, "Oberstufe") {
		t.Errorf("the topic names a child or a grid: %q", got.Topic)
	}
	if got := render.Render(i18n.DeCH, notify.View{Params: shown("6")}); got.What != "" || got.Topic == "" {
		t.Errorf("a notice without a student: %+v", got)
	}
}

// REQ-CUST-ACAD-043: a rule saved in the summer break, while the window of the next school year's first epoch is open, reaches
// the students of that year: their families are told and their streams follow, although nobody is enrolled today.
func TestGridRules_reachTheNextYearInTheBreak(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		facts = append(facts, ids...)
	})
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	year := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`)
	s.mustExec(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-07-26T00:00+02', '2027-08-13T12:00+02'), '[2027-09-27,2027-10-02)', 1)`, year)
	class := s.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id)
		SELECT $2::uuid, c.name || ' 27', c.class_teacher_user_id, c.site_id FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE se.student_id = $1::uuid LIMIT 1 RETURNING class_id::text`, w.student, year)
	s.mustExec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT student_id, '[2027-08-16,)', grade, $2::uuid, coach_user_id FROM student_enrollments WHERE student_id = $1::uuid ORDER BY lower(active_period) LIMIT 1`, w.student, class)
	s.mustExec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-01') WHERE student_id = $1::uuid AND class_id <> $2::uuid`, w.student, class)
	s.clock.Set(time.Date(2027, 8, 2, 10, 0, 0, 0, clock.Zurich))
	if got := s.count(`SELECT count(*)::integer FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> '2027-08-02'::date`, w.student); got != 0 {
		t.Fatalf("%d enrolments today: not a break", got)
	}

	saved, err := s.saveRules(s.as(w.admin), w.upper, &epochsv1.GridGradeRule{Grade: grade})
	if err != nil {
		t.Fatal(err)
	}
	// The count and the names of the settings read the students of the next year in the break, not 0 of today.
	if r := saved.GetRules()[0]; r.GetStudentCount() == 0 || len(r.GetStudents()) != int(r.GetStudentCount()) {
		t.Errorf("the rule reaches %d students in the break: %v", r.GetStudentCount(), r.GetStudents())
	}
	family := slices.DeleteFunc(s.concerned(w.coach, []string{w.user}, nil), func(u string) bool { return u == w.coach })
	for _, u := range family {
		if s.noticesAbout(u, plans.KindGridRule, w.student) != 1 {
			t.Errorf("one notice for %s", u)
		}
	}
	slices.Sort(facts)
	slices.Sort(family)
	if len(family) == 0 || !slices.Equal(slices.Compact(facts), family) {
		t.Errorf("the streams follow: %v, want %v", facts, family)
	}
}

// UJ-16.S33 with UJ-17.S79: taking an unlock back while the school's rule still shows the grid changes nothing she sees, so
// nobody is told that the grid is gone; the audit row of the removal is still written.
func TestGridRules_aRemovedUnlockUnderARuleTellsNobody(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	if _, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveRules(s.as(w.admin), w.upper, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	told := s.count(`SELECT count(*)::integer FROM notifications`)
	if _, err := s.unlock(s.as(w.coach), w, w.upper, false); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*)::integer FROM notifications`) != told || s.noticesAbout(w.user, plans.KindGridUnlock, w.student) != 1 {
		t.Error("nobody is told that the grid is gone")
	}
	if s.auditRows("STUDENT_GRID_UNLOCK_REMOVED") != 1 || !s.seesOffering(w.user, w.offering) {
		t.Error("the removal is audited and the rule still shows the offering")
	}
}

// REQ-CUST-ACAD-043: a rule change that hides the grid in one school year and shows it in another is a change. A student in grade g
// now and g+1 next year, with the rule moving from g to g+1, is told once per year that flipped and her
// streams follow, although she sees the grid before and after in one of the two years.
func TestGridRules_aChangeInOneYearAndTheOtherIsAChange(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		facts = append(facts, ids...)
	})
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	year := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`)
	s.mustExec(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02'), '[2027-09-27,2027-10-02)', 1)`, year)
	class := s.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id)
		SELECT $2::uuid, c.name || ' 27', c.class_teacher_user_id, c.site_id FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE se.student_id = $1::uuid LIMIT 1 RETURNING class_id::text`, w.student, year)
	s.mustExec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-16') WHERE student_id = $1::uuid`, w.student)
	s.mustExec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT student_id, '[2027-08-16,)', grade + 1, $2::uuid, coach_user_id FROM student_enrollments WHERE student_id = $1::uuid ORDER BY lower(active_period) LIMIT 1`, w.student, class)
	admin := s.as(w.admin)

	// Grade g sees the grid this year, not the next: the first save is a change for her.
	if _, err := s.saveRules(admin, w.upper, &epochsv1.GridGradeRule{Grade: grade}); err != nil {
		t.Fatal(err)
	}
	family := slices.DeleteFunc(s.concerned(w.coach, []string{w.user}, nil), func(u string) bool { return u == w.coach })
	for _, u := range family {
		if s.noticesAbout(u, plans.KindGridRule, w.student) != 1 {
			t.Fatalf("one notice for %s after the first save", u)
		}
	}
	facts = nil
	// The rule moves to g+1: hidden this year, shown next year. She sees the grid before and after in one year, and it is a change.
	if _, err := s.saveRules(admin, w.upper, &epochsv1.GridGradeRule{Grade: grade + 1}); err != nil {
		t.Fatal(err)
	}
	for _, u := range family {
		// One notice per changed year, each with the outcome and the grade of that year: hidden for grade g, shown for g+1.
		if n := s.noticesAbout(u, plans.KindGridRule, w.student); n != 3 {
			t.Errorf("%d notices for %s, want the first and one per changed year", n, u)
		}
		rows, err := s.pool.Query(context.Background(), `SELECT payload FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND subject_id = $3::uuid ORDER BY notification_id`, u, plans.KindGridRule, w.student)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				t.Fatal(err)
			}
			p, err := notify.ParseParams(raw)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, p.Before+" "+p.Subject)
		}
		rows.Close()
		g := strconv.Itoa(int(grade))
		g1 := strconv.Itoa(int(grade) + 1)
		slices.Sort(got)
		want := []string{"rule_hidden " + g, "rule_shown " + g, "rule_shown " + g1}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("the notices of %s: %v, want %v", u, got, want)
		}
		if !slices.Contains(facts, u) {
			t.Errorf("the streams of %s follow: %v", u, facts)
		}
	}
}
