package plans_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func (s *site) saveRules(ctx context.Context, grid string, rules ...*epochsv1.GridGradeRule) (*epochsv1.SaveGridGradeRulesResponse, error) {
	return plans.NewRuleService(s.svc).SaveGridGradeRules(ctx, &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: key(), GridId: grid, Rules: rules})
}

// UJ-17.S79, E57, E58, UJ-16.E27, REQ-CUST-ACAD-043: a rule shows the grid to a grade at its site without an unlock, the
// default grid and a foreign site are refused, the family is told once, an unlock is refused for such a grid, and the
// removal of the rule hides the offerings again but keeps the enrolments.
func TestGridRules_showAGridToAGrade(t *testing.T) {
	s := newSite(t)
	w := s.unlockWorld()
	var mu sync.Mutex
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		mu.Lock()
		facts = append(facts, ids...)
		mu.Unlock()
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
	if err != nil || len(got.Rules) != 1 || got.Rules[0].SiteId != w.site || got.Rules[0].SiteName != "Pavillon" || got.Rules[0].StudentCount < 1 {
		t.Fatalf("save: %v %v", got, err)
	}
	if !s.seesOffering(w.user, w.offering) {
		t.Fatal("the rule shows the offering")
	}
	plan, err := s.svc.GetPlan(coach, &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch})
	if err != nil || !slices.Equal(names(plan.GridUnlocks.ByRule), []string{"Oberstufe Pavillon"}) || len(plan.GridUnlocks.Unlocked) != 0 ||
		slices.Contains(names(plan.GridUnlocks.Unlockable), "Oberstufe Pavillon") {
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
	slices.Sort(facts)
	if !slices.Equal(slices.Compact(facts), slices.Compact(slices.Sorted(slices.Values(family)))) && !slices.Contains(facts, w.user) {
		t.Errorf("the streams follow: %v", facts)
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
	s := newSite(t)
	w := s.unlockWorld()
	svc := events.NewService(s.pool, events.NewHub()).WithClock(clocktest.NewFakeClock(s.clock.Now()))
	svc.AddGridSource(plans.UnlockedGrids)
	other := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, w.student)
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
	_ = other
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.first)
	if has(w.user) {
		t.Error("a move of her class ends it")
	}
}

func TestGridRules_noticeTexts(t *testing.T) {
	render := plans.GridRuleRenderers()[plans.KindGridRule]
	if !render.AboutStudent {
		t.Fatal("the notice is about a student")
	}
	leo := func(own bool) *notify.Student {
		return &notify.Student{FirstName: "Mael", LastName: "Wyss", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	shown := func(subject string) notify.Params {
		return notify.Params{Before: "rule_shown", After: "Oberstufe Pavillon", Subject: subject}
	}
	hidden := notify.Params{Before: "rule_hidden", After: "Oberstufe Pavillon", Subject: "6"}
	for _, c := range []struct {
		l      i18n.Locale
		own    bool
		params notify.Params
		want   string
	}{
		{i18n.DeCH, false, shown("6"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für die 4. Klasse)."},
		{i18n.DeCH, true, shown("6"), "Für dich sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für die 4. Klasse)."},
		{i18n.DeCH, false, shown("6:Eigene Stufe"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für die Klassenstufe «Eigene Stufe»)."},
		{i18n.DeCH, false, hidden, "Für Mael sind die Angebote von «Oberstufe Pavillon» nicht mehr sichtbar. Die Einschreibungen bleiben."},
		{i18n.DeCH, true, hidden, "Für dich sind die Angebote von «Oberstufe Pavillon» nicht mehr sichtbar. Deine Einschreibungen bleiben."},
		{i18n.DeCH, false, shown("0"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für die Spielgruppe)."},
		{i18n.DeCH, false, shown("2"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für den Kindergarten)."},
		{i18n.DeCH, false, shown("9"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für die OS 7)."},
		{i18n.DeCH, false, shown("12"), "Für Mael sind jetzt auch die Angebote von «Oberstufe Pavillon» sichtbar (Regel der Schule für das 10. Schuljahr)."},
		{i18n.En, false, shown("6"), "The offerings of «Oberstufe Pavillon» are now also visible for Mael (the school's rule for grade 4)."},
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
