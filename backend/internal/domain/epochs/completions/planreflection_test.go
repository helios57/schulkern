package completions_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The weekly reflection with the modules of the plan and the questions of the school (slice 2F.11; REQ-CUST-ACAD-024, -057; UJ-15.S32,
// S47, E24, E33, E34, UJ-17.S94, E94) against a clone of the fixtures.

const (
	very     = epochsv1.Satisfaction_SATISFACTION_VERY
	little   = epochsv1.Satisfaction_SATISFACTION_LITTLE
	noAnswer = epochsv1.Satisfaction_SATISFACTION_UNSPECIFIED
)

func own(text string) *epochsv1.ReflectionItem    { return &epochsv1.ReflectionItem{Text: text} }
func builtIn(key string) *epochsv1.ReflectionItem { return &epochsv1.ReflectionItem{Key: key} }

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) rate(ctx context.Context, student string, week *commonv1.LocalDate, module string, level epochsv1.Satisfaction) (*epochsv1.PlanReflections, error) {
	r, err := s.svc.SavePlanReflection(ctx, &epochsv1.SavePlanReflectionRequest{IdempotencyKey: key(), StudentId: student, EpochId: s.epoch2(), WeekStart: week,
		ModuleLevels: []*epochsv1.ModuleSatisfaction{{ModuleId: module, Level: level}}})
	return r.GetReflections(), err
}

// UJ-14.S22, UJ-15.S32: a module that does not count in the evaluation stays in the list, without hours, and the total leaves it out as the
// plan does.
func TestReflectionModules_doesNotCount(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	s.exec(`INSERT INTO modules (code, title, kind, workload_ws, owner_user_id, description, created_at, updated_at)
		SELECT 'KLA-900', 'Klassenrat', kind, 1, owner_user_id, description, created_at, updated_at FROM modules WHERE title = 'Holzwerkstatt III'`)
	s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.offering("Klassenrat", 5, 1, 1, tim)
	s.at(2026, 11, 13)
	me := s.studentCtx(tim)
	before, err := s.reflections(me, "")
	if err != nil || len(before.Modules) != 2 || before.Modules[1].WorkloadTenths == nil {
		t.Fatalf("while it counts: %v %v", before.GetModules(), err)
	}
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE title = 'Klassenrat'`)
	got, err := s.reflections(me, "")
	if err != nil || len(got.Modules) != 2 || got.Modules[1].Title != "Klassenrat" || got.Modules[1].WorkloadTenths != nil {
		t.Errorf("the module: %v %v", got.GetModules(), err)
	}
	if got.TotalTenths != before.Modules[0].GetWorkloadTenths() || before.TotalTenths != got.TotalTenths+before.Modules[1].GetWorkloadTenths() {
		t.Errorf("total %d, before %d", got.TotalTenths, before.TotalTenths)
	}
}

// UJ-15.S32, UJ-15.E33: part 1 lists the confirmed enrolments, one the student withdrew from with its mark, and the approved self
// module, with the total of the plan; no trial and no removed one.
func TestReflectionModules(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	for _, title := range []string{"Chor", "Kochen", "Theater"} {
		s.exec(`INSERT INTO modules (code, title, kind, workload_ws, owner_user_id, description, created_at, updated_at)
			SELECT upper(left($1, 3)) || '-900', $1, kind, 1, owner_user_id, description, created_at, updated_at FROM modules WHERE title = 'Holzwerkstatt III'`, title)
	}
	s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	gone := s.offering("Chor", 1, 3, 3, tim)
	removed := s.offering("Kochen", 2, 3, 3, tim)
	trial := s.offering("Theater", 3, 1, 1, tim)
	s.selfModule(tim, "APPROVED")
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'WITHDRAWN', cancelled_at = $2 WHERE offering_id = $1::uuid`, gone, s.clock.Now())
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE offering_id = $1::uuid`, removed, s.clock.Now())
	s.exec(`UPDATE enrolments SET trial = true WHERE offering_id = $1::uuid`, trial)
	s.at(2026, 11, 13)
	me, week := s.studentCtx(tim), ld(2026, 11, 9)

	got, err := s.reflections(me, "")
	if err != nil || len(got.Modules) != 3 {
		t.Fatalf("modules: %v %v", got.GetModules(), err)
	}
	chor, holz, self := got.Modules[0], got.Modules[1], got.Modules[2]
	if chor.Title != "Chor" || !chor.Withdrawn || chor.WorkloadTenths == nil {
		t.Errorf("the withdrawn module: %v", chor)
	}
	if holz.Title != "Holzwerkstatt III" || holz.Subject != "Werken" || holz.Withdrawn || holz.SelfModule {
		t.Errorf("the module: %v", holz)
	}
	if self.Title != "Solar-Wetterstation" || !self.SelfModule || self.GetWorkloadTenths() != 15 || self.Subject != "" {
		t.Errorf("the self module: %v", self)
	}
	if want := holz.GetWorkloadTenths() + 15; got.TotalTenths != want {
		t.Errorf("total %d, want %d", got.TotalTenths, want)
	}

	if got, err = s.rate(me, "", week, holz.Id, very); err != nil || got.Weeks[2].ModuleLevels[1] != very || got.Weeks[2].ModuleLevels[0] != noAnswer || !got.Weeks[2].Filled || got.Weeks[1].Filled {
		t.Fatalf("a level: %v %v", got, err)
	}
	// A level alone binds the week to no version of the questions.
	if n := s.count(`SELECT count(*) FROM plan_reflections WHERE catalog_id IS NOT NULL`); n != "0" {
		t.Errorf("rows with a version: %s", n)
	}
	if got, err = s.rate(me, "", week, self.Id, little); err != nil || got.Weeks[2].ModuleLevels[1] != very || got.Weeks[2].ModuleLevels[2] != little {
		t.Fatalf("the other level stays: %v %v", got, err)
	}
	if _, err = s.rate(me, "", week, s.id(`SELECT enrolment_id::text FROM enrolments WHERE offering_id = $1::uuid`, trial), very); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "module_gone") {
		t.Errorf("a trial: %v", err)
	}
	if _, err = s.rate(me, "", week, holz.Id, noAnswer); err != nil {
		t.Fatal(err)
	}
	if got, err = s.rate(me, "", week, self.Id, noAnswer); err != nil || got.Weeks[2].Filled {
		t.Fatalf("taken back: %v %v", got.GetWeeks()[2], err)
	}
}

// UJ-15.E34: entries saved by the previous binary keep their three answers next to the new ones.
func TestReflectionsOfBefore(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	me := s.studentCtx(tim)
	raw, err := proto.Marshal(&epochsv1.StoredPlanReflection{Answers: []string{"Gebaut.", "", "Löten."}})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO plan_reflections (student_id, epoch_id, week_start, payload, updated_at) VALUES ($1::uuid, $2::uuid, '2026-11-02', $3, $4), ($1::uuid, $2::uuid, NULL, $3, $4)`,
		tim, s.epoch2(), raw, s.clock.Now())
	got, err := s.reflections(me, "")
	if err != nil || got.Weeks[1].Answers[2] != "Löten." || !got.Weeks[1].Filled || got.EpochAnswers[0] != "Gebaut." || got.EpochTexts[0] != "" {
		t.Fatalf("read: %v %v", got, err)
	}
	if got, err = s.saveWeek(me, "", ld(2026, 11, 2), "", 1, 1); err != nil || got.Weeks[1].Statements[0] != 1 || got.Weeks[1].Answers[0] != "Gebaut." {
		t.Fatalf("a new answer: %v %v", got, err)
	}
	if got, err = s.saveEpoch(me, "", got.EpochCatalogId, 1, "Sägen."); err != nil || got.EpochTexts[0] != "Sägen." || got.EpochAnswers[2] != "Löten." {
		t.Fatalf("a new text: %v %v", got, err)
	}
	// The new answer taken back: the three earlier ones stay, and the week follows the school's questions again.
	if got, err = s.saveWeek(me, "", ld(2026, 11, 2), got.Weeks[1].CatalogId, 1, 0); err != nil || got.Weeks[1].Answers[0] != "Gebaut." || !got.Weeks[1].Filled {
		t.Fatalf("taken back: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM plan_reflections WHERE catalog_id IS NULL`); n != "1" {
		t.Errorf("rows without a version: %s", n)
	}
}

// Both guardians of a child without a login answer at the same moment: every answer is kept (UJ-15.E24).
func TestTwoGuardiansAnswerAtOnce(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	writer := s.people(ben, tim, false).writer
	var wg sync.WaitGroup
	for i := range int32(16) {
		wg.Go(func() {
			if _, err := s.saveWeek(writer, ben, ld(2026, 11, 9), "", i+1, i%4+1); err != nil {
				t.Errorf("statement %d: %v", i+1, err)
			}
		})
	}
	wg.Wait()
	got, err := s.reflections(writer, ben)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range got.Weeks[2].Statements {
		if a != int32(i)%4+1 {
			t.Errorf("statement %d: %d", i+1, a)
		}
	}
	// The built-in set became version 1 once.
	if n := s.count(`SELECT count(*) FROM reflection_catalogs`); n != "1" {
		t.Errorf("versions: %s, want 1", n)
	}
}

// questions saves a set that was opened as the one that holds now.
func (s *site) questions(ctx context.Context, scale, statements, questions []*epochsv1.ReflectionItem) (*epochsv1.ReflectionCatalog, error) {
	return s.questionsFrom(ctx, s.id(`SELECT coalesce((SELECT catalog_id::text FROM reflection_catalogs ORDER BY version DESC LIMIT 1), '')`), scale, statements, questions)
}

// questionsFrom saves a set that was opened as the version `opened`.
func (s *site) questionsFrom(ctx context.Context, opened string, scale, statements, questions []*epochsv1.ReflectionItem) (*epochsv1.ReflectionCatalog, error) {
	r, err := completions.NewQuestionService(s.svc).SaveReflectionCatalog(ctx, &epochsv1.SaveReflectionCatalogRequest{IdempotencyKey: key(), CatalogId: opened,
		Scale: scale, Statements: statements, Questions: questions})
	return r.GetCatalog(), err
}

// UJ-17.E95: a save from a version that no longer holds is refused and drops nobody's change; of two admins who save at the same moment
// one is refused. A student's first answer, which only gives the built-in set its ID, makes no save stale.
func TestReflectionCatalogStale(t *testing.T) {
	s := newSite(t)
	s.at(2026, 11, 13)
	admin := s.staff(authz.RoleSchoolAdmin)
	scale := []*epochsv1.ReflectionItem{own("Ja"), own("Nein")}
	stale := func(err error) bool { return code(err) == codes.Aborted && strings.HasSuffix(err.Error(), " stale") }
	if _, err := s.saveWeek(s.studentCtx(s.student("Tim", "Aebi")), "", ld(2026, 11, 9), "", 1, 1); err != nil {
		t.Fatal(err)
	}
	first, err := s.questionsFrom(admin, "", scale, []*epochsv1.ReflectionItem{own("Von Karin.")}, nil)
	if err != nil {
		t.Fatalf("after a student's first answer: %v", err)
	}
	if _, err := s.questionsFrom(admin, "", scale, []*epochsv1.ReflectionItem{own("Von Beat.")}, nil); !stale(err) {
		t.Errorf("opened before Karin's save: %v, want ABORTED stale", err)
	}
	if _, err := s.questionsFrom(admin, key(), scale, nil, nil); code(err) != codes.Aborted {
		t.Errorf("an unknown version: %v", err)
	}
	if _, err := s.questionsFrom(admin, "x", scale, nil, nil); code(err) != codes.InvalidArgument {
		t.Errorf("no UUID: %v", err)
	}
	// Sent again after a lost answer, from the old version: it is what holds, so nothing is lost.
	if same, err := s.questionsFrom(admin, "", scale, []*epochsv1.ReflectionItem{own("Von Karin.")}, nil); err != nil || same.CatalogId != first.CatalogId {
		t.Errorf("the same set again: %v %v", same, err)
	}
	if n := s.count(`SELECT count(*) FROM reflection_catalogs`); n != "2" {
		t.Fatalf("versions: %s, want 2", n)
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, text := range []string{"Zuerst.", "Zugleich."} {
		wg.Go(func() {
			_, errs[i] = s.questionsFrom(admin, first.CatalogId, scale, []*epochsv1.ReflectionItem{own(text)}, nil)
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !stale(errs[0]) && !stale(errs[1]) {
		t.Errorf("two saves at once: %v and %v, want one of them ABORTED stale", errs[0], errs[1])
	}
	if n := s.count(`SELECT count(*) FROM reflection_catalogs`); n != "3" {
		t.Errorf("versions: %s, want 3", n)
	}
}

// UJ-17.S94: a change of the questions is a new version; an answered week and epoch keep theirs, an empty one shows the new one, also
// for a page that was open; one audit row and one live event per change, nobody is notified.
func TestReflectionCatalog(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	me, admin, q := s.studentCtx(tim), s.staff(authz.RoleSchoolAdmin), completions.NewQuestionService(s.svc)
	notices := s.count(`SELECT count(*) FROM notifications`)
	first, err := q.GetReflectionCatalog(admin, &epochsv1.GetReflectionCatalogRequest{})
	if err != nil || first.Catalog.CatalogId != "" || !proto.Equal(first.Catalog, first.Defaults) || first.Catalog.Statements[15].Key != "statement.16" {
		t.Fatalf("the built-in set: %v %v", first, err)
	}
	d := first.Defaults
	// Saving what holds writes nothing.
	if same, err := s.questions(admin, d.Scale, d.Statements, d.Questions); err != nil || same.CatalogId != "" || s.count(`SELECT count(*) FROM reflection_catalogs`) != "0" {
		t.Fatalf("unchanged: %v %v", same, err)
	}
	if _, err := s.saveWeek(me, "", ld(2026, 11, 2), "", 1, 1, 9, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveEpoch(me, "", "", 2, "Alles."); err != nil {
		t.Fatal(err)
	}

	next, err := s.questions(admin, []*epochsv1.ReflectionItem{own("Ja"), own("Nein")},
		[]*epochsv1.ReflectionItem{own("  Ich lerne   jeden Tag etwas Neues. "), builtIn("statement.9")}, []*epochsv1.ReflectionItem{builtIn("question.4")})
	if err != nil || next.CatalogId == "" || next.Statements[0].Text != "Ich lerne jeden Tag etwas Neues." || len(next.Questions) != 1 {
		t.Fatalf("a change: %v %v", next, err)
	}
	if v := s.id(`SELECT version::text FROM reflection_catalogs WHERE catalog_id = $1::uuid`, next.CatalogId); v != "2" {
		t.Errorf("version %s, want 2", v)
	}
	if after := s.id(`SELECT after_value FROM admin_audit_log WHERE field = $1`, completions.QuestionsAuditField); !strings.Contains(after, `"statements":2`) ||
		!strings.Contains(after, "Ich lerne jeden Tag etwas Neues.") {
		t.Errorf("the audit row: %s", after)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.QuestionsEventType); n != "1" {
		t.Errorf("live events: %s, want 1", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Errorf("a change tells nobody: %s", n)
	}

	got, err := s.reflections(me, "")
	if err != nil || len(got.Catalogs) != 2 {
		t.Fatalf("two versions: %v %v", got, err)
	}
	old, now := got.Weeks[1], got.Weeks[2]
	if old.CatalogId == next.CatalogId || len(old.Statements) != 16 || old.Statements[8] != 2 {
		t.Errorf("the answered week keeps its statements: %v", old)
	}
	if now.CatalogId != next.CatalogId || len(now.Statements) != 2 {
		t.Errorf("the empty week shows the new ones: %v", now)
	}
	if got.EpochCatalogId != old.CatalogId || got.EpochTexts[1] != "Alles." || len(got.EpochTexts) != 6 {
		t.Errorf("the answered epoch keeps its questions: %v", got)
	}
	// The answered week goes on with its own statements, also from a page that read the built-in set before it had an ID.
	if got, err = s.saveWeek(me, "", ld(2026, 11, 2), old.CatalogId, 16, 4); err != nil || got.Weeks[1].Statements[15] != 4 || got.Weeks[1].Statements[0] != 1 {
		t.Errorf("go on: %v %v", got, err)
	}
	if got, err = s.saveWeek(me, "", ld(2026, 11, 2), "", 15, 3); err != nil || got.Weeks[1].Statements[14] != 3 {
		t.Errorf("go on without the ID: %v %v", got, err)
	}
	// An answer to the new statements in that week is refused: the page is older than the entry.
	if _, err = s.saveWeek(me, "", ld(2026, 11, 2), next.CatalogId, 1, 1); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "catalog_changed") {
		t.Errorf("another version: %v", err)
	}
	// A page that still showed the earlier statements answers those: the week keeps the wording that was on the screen.
	if got, err = s.saveWeek(me, "", ld(2026, 11, 9), old.CatalogId, 12, 1); err != nil || got.Weeks[2].CatalogId != old.CatalogId || got.Weeks[2].Statements[11] != 1 {
		t.Errorf("an open page: %v %v", got, err)
	}
	// Its only answer taken back: the week shows the school's statements of today.
	if got, err = s.saveWeek(me, "", ld(2026, 11, 9), old.CatalogId, 12, 0); err != nil || got.Weeks[2].CatalogId != next.CatalogId || got.Weeks[2].Filled {
		t.Errorf("empty again: %v %v", got, err)
	}
	// *Vorgabe wiederherstellen* is one more version; no statements and no questions are allowed.
	if back, err := s.questions(admin, d.Scale, d.Statements, d.Questions); err != nil || back.CatalogId == old.CatalogId || len(back.Statements) != 16 {
		t.Errorf("back: %v %v", back, err)
	}
	if none, err := s.questions(admin, d.Scale, nil, nil); err != nil || len(none.Statements)+len(none.Questions) != 0 {
		t.Errorf("none: %v %v", none, err)
	}
	if got, err = s.reflections(me, ""); err != nil || len(got.Weeks[2].Statements) != 0 || got.Weeks[1].Statements[0] != 1 {
		t.Errorf("no statements: %v %v", got, err)
	}
}

// The school changes the questions before anyone has answered: the built-in set is still version 1.
func TestReflectionCatalogFirstChange(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	req := &epochsv1.SaveReflectionCatalogRequest{IdempotencyKey: key(), Scale: []*epochsv1.ReflectionItem{own("Ja"), own("Nein")}}
	q := completions.NewQuestionService(s.svc)
	one, err := q.SaveReflectionCatalog(admin, req)
	if err != nil {
		t.Fatal(err)
	}
	two, err := q.SaveReflectionCatalog(admin, req)
	if err != nil || !proto.Equal(one, two) {
		t.Fatalf("the same key again: %v %v", two, err)
	}
	if n := s.count(`SELECT count(*) FROM reflection_catalogs`); n != "2" {
		t.Errorf("versions: %s, want 2", n)
	}
	read, err := q.GetReflectionCatalog(admin, &epochsv1.GetReflectionCatalogRequest{})
	if err != nil || read.Catalog.CatalogId != one.Catalog.CatalogId || len(read.Defaults.Statements) != 16 {
		t.Errorf("read: %v %v", read, err)
	}
}

// UJ-17.E94: every other role is denied, and a set that does not fit is refused and saves nothing.
func TestReflectionCatalogRefusals(t *testing.T) {
	s := newSite(t)
	admin, q := s.staff(authz.RoleSchoolAdmin), completions.NewQuestionService(s.svc)
	scale := []*epochsv1.ReflectionItem{own("Ja"), own("Nein")}
	for name, ctx := range map[string]context.Context{"the secretary": s.staff(authz.RoleSecretary), "a teacher": s.user("Simon", "Hunziker"), "a student": s.studentCtx(s.student("Tim", "Aebi"))} {
		if _, err := q.GetReflectionCatalog(ctx, &epochsv1.GetReflectionCatalogRequest{}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := s.questions(ctx, scale, nil, nil); code(err) != codes.PermissionDenied {
			t.Errorf("%s saves: %v", name, err)
		}
	}
	if _, err := q.GetReflectionCatalog(context.Background(), &epochsv1.GetReflectionCatalogRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.questions(context.Background(), scale, nil, nil); code(err) != codes.Unauthenticated {
		t.Errorf("no session saves: %v", err)
	}
	many := func(n int) (out []*epochsv1.ReflectionItem) {
		for i := range n {
			out = append(out, own(strings.Repeat("x", i+1)))
		}
		return out
	}
	items := func(i ...*epochsv1.ReflectionItem) []*epochsv1.ReflectionItem { return i }
	for name, c := range map[string]struct {
		scale, statements, questions []*epochsv1.ReflectionItem
		want                         string
	}{
		"one answer":         {items(own("Ja")), nil, nil, "scale"},
		"seven answers":      {many(7), nil, nil, "scale"},
		"31 statements":      {scale, many(31), nil, "statements"},
		"13 questions":       {scale, nil, many(13), "questions"},
		"an empty statement": {scale, items(own("  ")), nil, "item_empty"},
		"an empty answer":    {items(own("Ja"), own("")), nil, nil, "item_empty"},
		"a long answer":      {items(own("Ja"), own(strings.Repeat("ü", 31))), nil, nil, "item_long"},
		"a long statement":   {scale, items(own(strings.Repeat("x", 201))), nil, "item_long"},
		"a long question":    {scale, nil, items(own(strings.Repeat("x", 301))), "item_long"},
		"twice the same":     {scale, items(own("Ich  lerne."), own("Ich lerne.")), nil, "item_double"},
		"a key twice":        {scale, items(builtIn("statement.1"), builtIn("statement.1")), nil, "item_double"},
		"an unknown key":     {scale, items(builtIn("statement.17")), nil, "item_key"},
		"another list's key": {scale, nil, items(builtIn("statement.1")), "item_key"},
		"a key with a text":  {scale, items(&epochsv1.ReflectionItem{Key: "statement.1", Text: "x"}), nil, "item_key"},
	} {
		if _, err := s.questions(admin, c.scale, c.statements, c.questions); code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), " "+c.want) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if n := s.count(`SELECT count(*) FROM reflection_catalogs`); n != "0" {
		t.Errorf("a refused save wrote %s versions", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1`, completions.QuestionsAuditField); n != "0" {
		t.Errorf("a refused save wrote %s audit rows", n)
	}
	restore := s.svc.FailAt(1)
	defer restore()
	if _, err := q.GetReflectionCatalog(admin, &epochsv1.GetReflectionCatalogRequest{}); code(err) != codes.Internal {
		t.Errorf("a failing database: %v", err)
	}
}
