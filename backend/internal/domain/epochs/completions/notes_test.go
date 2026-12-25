package completions_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The weekly and epoch reflection, the goal of an epoch and the time log of a self module (slice 2F.4; REQ-CUST-ACAD-024, -025, -037;
// UJ-15.S32, S33, S35, E17, E18, E19) against a clone of the fixtures. Epoch 2 runs 2026-10-26 to 2026-12-18; Tim Aebi has a login and
// two guardians (the second one information only), Ben Kaufmann has none.

func ld(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

func (s *site) reflections(ctx context.Context, student string) (*epochsv1.PlanReflections, error) {
	r, err := s.svc.GetPlanReflections(ctx, &epochsv1.GetPlanReflectionsRequest{StudentId: student})
	return r.GetReflections(), err
}

// saveWeek answers statements of a week with the version of the questions the caller read: pairs of a statement and its answer.
func (s *site) saveWeek(ctx context.Context, student string, week *commonv1.LocalDate, catalog string, pairs ...int32) (*epochsv1.PlanReflections, error) {
	req := &epochsv1.SavePlanReflectionRequest{IdempotencyKey: key(), StudentId: student, EpochId: s.epoch2(), WeekStart: week, CatalogId: catalog}
	for i := 0; i < len(pairs); i += 2 {
		req.Statements = append(req.Statements, &epochsv1.StatementAnswer{Statement: pairs[i], Answer: pairs[i+1]})
	}
	r, err := s.svc.SavePlanReflection(ctx, req)
	return r.GetReflections(), err
}

// saveEpoch answers one question of the epoch reflection.
func (s *site) saveEpoch(ctx context.Context, student, catalog string, question int32, text string) (*epochsv1.PlanReflections, error) {
	r, err := s.svc.SavePlanReflection(ctx, &epochsv1.SavePlanReflectionRequest{IdempotencyKey: key(), StudentId: student, EpochId: s.epoch2(), CatalogId: catalog,
		Texts: []*epochsv1.QuestionAnswer{{Question: question, Text: text}}})
	return r.GetReflections(), err
}

func (s *site) epoch2() string { return s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`) }

// notesPeople are the callers of a student's notes: who reads, who writes and who is denied.
type notesPeople struct {
	reads, denies map[string]context.Context
	writer        context.Context
}

func (s *site) people(student, other string, hasLogin bool) notesPeople {
	s.t.Helper()
	g := s.guardians(student, true)
	coach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, student))
	p := notesPeople{
		reads:  map[string]context.Context{"her guardian": s.as(g[0]), "a teacher": s.user("Simon", "Hunziker"), "her coach": coach, "the school admin": s.staff(authz.RoleSchoolAdmin)},
		denies: map[string]context.Context{"another student": s.studentCtx(other), "the information-only guardian": s.as(g[1]), "the secretary": s.staff(authz.RoleSecretary)},
		writer: s.as(g[0]),
	}
	if hasLogin {
		p.writer = s.studentCtx(student)
		p.reads["the student"] = p.writer
	}
	return p
}

// UJ-15.S32, UJ-15.E17: the eight weeks, an entry per week and one for the epoch, an earlier empty week filled in later, read-only after
// the epoch; every teacher and the family read, another student and an information-only guardian are denied; nobody is notified.
func TestPlanReflections(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	s.at(2026, 11, 13)
	me := s.studentCtx(tim)
	notices := s.count(`SELECT count(*) FROM notifications`)
	got, err := s.reflections(me, "")
	if err != nil || len(got.Weeks) != 8 || got.EpochNumber != 2 || !got.CanEdit || got.Over || got.FirstName != "Tim" || len(got.EpochTexts) != 6 || len(got.Epochs) != 2 ||
		got.Weeks[2].WeekStart.Day != 9 || got.Weeks[2].WeekEnd.Day != 13 || got.Weeks[2].Filled || len(got.Weeks[2].Statements) != 16 ||
		len(got.Catalogs) != 1 || len(got.Catalogs[0].Scale) != 4 || len(got.Catalogs[0].Statements) != 16 || len(got.Catalogs[0].Questions) != 6 {
		t.Fatalf("empty: %v %v", got, err)
	}
	if got, err = s.saveWeek(me, "", ld(2026, 11, 9), "", 1, 1, 9, 2); err != nil || !got.Weeks[2].Filled || got.Weeks[2].Statements[0] != 1 || got.Weeks[2].Statements[8] != 2 || got.Weeks[2].Statements[1] != 0 || got.Weeks[3].Filled {
		t.Fatalf("a week: %v %v", got, err)
	}
	// The same save again writes and sends nothing; an earlier empty week can be filled in later.
	if _, err = s.saveWeek(me, "", ld(2026, 11, 9), "", 1, 1); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.NotesEventType); n != "1" {
		t.Fatalf("live events: %s, want 1", n)
	}
	if got, err = s.saveWeek(me, "", ld(2026, 10, 26), "", 3, 4); err != nil || !got.Weeks[0].Filled || !got.Weeks[2].Filled {
		t.Fatalf("an earlier week: %v %v", got, err)
	}
	s.at(2026, 12, 18)
	if got, err = s.saveEpoch(me, "", "", 1, " Sägen. "); err != nil || got.EpochTexts[0] != "Sägen." || got.EpochTexts[1] != "" || !got.CanEdit {
		t.Fatalf("the epoch: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("saving tells nobody: %s", n)
	}

	// UJ-15.E17: every teacher and the family read, nobody but the student writes (Tim has a login), others are denied.
	p := s.people(tim, lara, true)
	for name, ctx := range p.reads {
		got, err := s.reflections(ctx, tim)
		if err != nil || got.EpochTexts[0] != "Sägen." || !got.Weeks[0].Filled || got.CanEdit != (name == "the student") {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
		if name != "the student" {
			if _, err := s.saveEpoch(ctx, tim, "", 1, "Fremd."); code(err) != codes.PermissionDenied {
				t.Errorf("%s writes: %v", name, err)
			}
		}
	}
	for name, ctx := range p.denies {
		if _, err := s.reflections(ctx, tim); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := s.saveEpoch(ctx, tim, "", 1, "Fremd."); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	// A student who does not exist: NOT_FOUND for a teacher, PERMISSION_DENIED for a student.
	if _, err := s.reflections(p.reads["a teacher"], key()); code(err) != codes.NotFound {
		t.Errorf("unknown, a teacher: %v", err)
	}
	if _, err := s.reflections(me, key()); code(err) != codes.PermissionDenied {
		t.Errorf("unknown, a student: %v", err)
	}
	// A guardian reads the epoch of her child without naming the student only for her own record: she has none.
	if _, err := s.reflections(p.reads["her guardian"], ""); code(err) != codes.PermissionDenied {
		t.Errorf("a guardian's own record: %v", err)
	}

	// After the epoch both entries are read-only: the epoch is still readable.
	s.at(2027, 1, 4)
	// Without a choice the epoch that runs today is shown (Epoch 3 starts on 2027-01-04): a fresh one, open.
	if got, err = s.reflections(me, ""); err != nil || got.Over || !got.CanEdit || got.EpochNumber != 3 {
		t.Fatalf("the running epoch: %v %v", got, err)
	}
	r, err := s.svc.GetPlanReflections(me, &epochsv1.GetPlanReflectionsRequest{EpochId: s.epoch2()})
	if got = r.GetReflections(); err != nil || !got.Over || got.CanEdit || got.EpochNumber != 2 || got.Weeks[2].Statements[8] != 2 {
		t.Fatalf("over: %v %v", got, err)
	}
	if _, err := s.saveWeek(me, "", ld(2026, 11, 16), "", 1, 1); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "epoch_over") {
		t.Errorf("after the epoch: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM plan_reflections`); n != "3" {
		t.Errorf("rows: %s, want 3", n)
	}
}

// A guardian of a child without a login writes for her; a week that is no Monday of the epoch, a text that is too long and a malformed
// ID are refused.
func TestPlanReflectionsInput(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	p := s.people(ben, tim, false)
	if got, err := s.saveWeek(p.writer, ben, ld(2026, 11, 2), "", 2, 2); err != nil || !got.CanEdit || !got.Weeks[1].Filled {
		t.Fatalf("a guardian writes: %v %v", got, err)
	}
	if got, err := s.reflections(p.reads["a teacher"], ben); err != nil || got.CanEdit || !got.Weeks[1].Filled {
		t.Fatalf("a teacher reads: %v %v", got, err)
	}
	if got, err := s.saveEpoch(p.writer, ben, "", 6, strings.Repeat("ü", 2000)); err != nil || len(got.EpochTexts[5]) != 4000 {
		t.Fatalf("2000 characters: %v", err)
	}
	stated := func(statement, answer int32) []*epochsv1.StatementAnswer {
		return []*epochsv1.StatementAnswer{{Statement: statement, Answer: answer}}
	}
	text := func(question int32, text string) []*epochsv1.QuestionAnswer {
		return []*epochsv1.QuestionAnswer{{Question: question, Text: text}}
	}
	level := func(module string, l epochsv1.Satisfaction) []*epochsv1.ModuleSatisfaction {
		return []*epochsv1.ModuleSatisfaction{{ModuleId: module, Level: l}}
	}
	week := ld(2026, 11, 9)
	for name, r := range map[string]*epochsv1.SavePlanReflectionRequest{
		"a Tuesday":              {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: ld(2026, 11, 10)},
		"a week outside":         {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: ld(2026, 10, 19)},
		"no such day":            {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: ld(2026, 2, 31)},
		"the form of before":     {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), Answers: []string{"a"}},
		"2001 characters":        {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), Texts: text(1, strings.Repeat("x", 2001))},
		"question 0":             {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), Texts: text(0, "x")},
		"question 7":             {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), Texts: text(7, "x")},
		"a text for a week":      {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, Texts: text(1, "x")},
		"statement 0":            {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, Statements: stated(0, 1)},
		"statement 17":           {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, Statements: stated(17, 1)},
		"answer 5 of 4":          {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, Statements: stated(1, 5)},
		"answer -1":              {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, Statements: stated(1, -1)},
		"a statement, the epoch": {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), Statements: stated(1, 1)},
		"level 5":                {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, ModuleLevels: level(key(), 5)},
		"a level, the epoch":     {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), ModuleLevels: level(key(), 1)},
		"no such version":        {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, CatalogId: key(), Statements: stated(1, 1)},
		"a bad version":          {IdempotencyKey: key(), StudentId: ben, EpochId: s.epoch2(), WeekStart: week, CatalogId: "x", Statements: stated(1, 1)},
		"no epoch":               {IdempotencyKey: key(), StudentId: ben},
		"a bad epoch":            {IdempotencyKey: key(), StudentId: ben, EpochId: "x"},
		"a bad student":          {IdempotencyKey: key(), StudentId: "x", EpochId: s.epoch2()},
		"no key":                 {StudentId: ben, EpochId: s.epoch2()},
	} {
		if _, err := s.svc.SavePlanReflection(p.writer, r); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.SavePlanReflection(p.writer, &epochsv1.SavePlanReflectionRequest{IdempotencyKey: key(), StudentId: ben, EpochId: key()}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	if _, err := s.svc.GetPlanReflections(p.writer, &epochsv1.GetPlanReflectionsRequest{StudentId: ben, EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad epoch read: %v", err)
	}
	if _, err := s.svc.GetPlanReflections(p.writer, &epochsv1.GetPlanReflectionsRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad student read: %v", err)
	}
	if _, err := s.svc.GetPlanReflections(context.Background(), &epochsv1.GetPlanReflectionsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SavePlanReflection(context.Background(), &epochsv1.SavePlanReflectionRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session save: %v", err)
	}
	// Before the first epoch starts there is none to show.
	s.at(2025, 1, 6)
	if _, err := s.reflections(p.reads["a teacher"], ben); code(err) != codes.NotFound {
		t.Errorf("no epoch yet: %v", err)
	}
}

// UJ-15.S35, UJ-15.E19: the goal is saved, a draft plan is made when there is none and a plan's state stays; 201 characters are refused
// and the earlier goal stays; every teacher reads it, another student and an information-only guardian are denied; read-only after the
// epoch; nobody is notified.
func TestMyGoal(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	s.at(2026, 11, 2)
	me, epoch := s.studentCtx(tim), s.epoch2()
	notices := s.count(`SELECT count(*) FROM notifications`)
	save := func(ctx context.Context, student, goal string) (*epochsv1.MyGoal, error) {
		r, err := s.svc.SaveMyGoal(ctx, &epochsv1.SaveMyGoalRequest{IdempotencyKey: key(), StudentId: student, EpochId: epoch, Goal: goal})
		return r.GetGoal(), err
	}
	read := func(ctx context.Context, student string) (*epochsv1.MyGoal, error) {
		r, err := s.svc.GetMyGoal(ctx, &epochsv1.GetMyGoalRequest{StudentId: student, EpochId: epoch})
		return r.GetGoal(), err
	}
	if got, err := read(me, ""); err != nil || got.Goal != "" || !got.CanEdit || got.Over {
		t.Fatalf("empty: %v %v", got, err)
	}
	if got, err := save(me, "", ""); err != nil || got.Goal != "" || s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid`, tim) != "0" {
		t.Fatalf("an empty goal makes no plan: %v %v", got, err)
	}
	if got, err := save(me, "", " Mein Werkstück fertig bauen. "); err != nil || got.Goal != "Mein Werkstück fertig bauen." {
		t.Fatalf("save: %v %v", got, err)
	}
	if st := s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, tim, epoch); st != "DRAFT" {
		t.Fatalf("a draft plan was made: %s", st)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, tim); err != nil {
		t.Fatal(err)
	}
	// The week plan asks for it through core (issue #518): the goal of the epoch that runs, else none.
	if goal, err := (completions.Goals{}).GoalOf(context.Background(), s.pool, s.clock.Now(), tim); err != nil || goal != "Mein Werkstück fertig bauen." {
		t.Fatalf("the goal for the other features: %q %v", goal, err)
	}
	if goal, err := (completions.Goals{}).GoalOf(context.Background(), s.pool, s.clock.Now(), lara); err != nil || goal != "" {
		t.Fatalf("a child without a goal: %q %v", goal, err)
	}
	if got, err := save(me, "", "Ein neues Ziel."); err != nil || got.Goal != "Ein neues Ziel." {
		t.Fatalf("a confirmed plan: %v %v", got, err)
	}
	if st := s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, tim); st != "CONFIRMED" {
		t.Fatalf("a goal never changes the state: %s", st)
	}
	// The same goal again sends nothing.
	if _, err := save(me, "", "Ein neues Ziel."); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.NotesEventType); n != "2" {
		t.Fatalf("live events: %s, want 2", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("saving tells nobody: %s", n)
	}
	// E19: 200 characters pass, 201 do not, and the earlier goal stays.
	if got, err := save(me, "", strings.Repeat("ä", 200)); err != nil || len([]rune(got.Goal)) != 200 {
		t.Fatalf("200 characters: %v", err)
	}
	if _, err := save(me, "", strings.Repeat("ä", 201)); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "goal") {
		t.Fatalf("201 characters: %v", err)
	}
	if got, _ := read(me, ""); len([]rune(got.Goal)) != 200 {
		t.Fatalf("the earlier goal stays: %q", got.Goal)
	}
	if _, err := save(me, "", "Das bleibt."); err != nil {
		t.Fatal(err)
	}
	p := s.people(tim, lara, true)
	for name, ctx := range p.reads {
		if got, err := read(ctx, tim); err != nil || got.Goal != "Das bleibt." || got.CanEdit != (name == "the student") {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
		if name != "the student" {
			if _, err := save(ctx, tim, "Fremd."); code(err) != codes.PermissionDenied {
				t.Errorf("%s writes: %v", name, err)
			}
		}
	}
	for name, ctx := range p.denies {
		if _, err := read(ctx, tim); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := save(ctx, tim, "Fremd."); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	if _, err := s.svc.GetMyGoal(me, &epochsv1.GetMyGoalRequest{}); code(err) != codes.InvalidArgument {
		t.Errorf("no epoch: %v", err)
	}
	if _, err := s.svc.SaveMyGoal(me, &epochsv1.SaveMyGoalRequest{IdempotencyKey: key()}); code(err) != codes.InvalidArgument {
		t.Errorf("no epoch to save: %v", err)
	}
	if _, err := s.svc.GetMyGoal(context.Background(), &epochsv1.GetMyGoalRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SaveMyGoal(context.Background(), &epochsv1.SaveMyGoalRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session save: %v", err)
	}
	// After the epoch the goal is read-only.
	s.at(2027, 1, 4)
	if got, err := read(me, ""); err != nil || !got.Over || got.CanEdit || got.Goal != "Das bleibt." {
		t.Fatalf("over: %v %v", got, err)
	}
	if _, err := save(me, "", "Zu spät."); code(err) != codes.FailedPrecondition {
		t.Errorf("after the epoch: %v", err)
	}
}

func (s *site) timeLog(ctx context.Context, sm string) (*epochsv1.TimeLog, error) {
	r, err := s.svc.GetTimeLog(ctx, &epochsv1.GetTimeLogRequest{SelfModuleId: sm})
	return r.GetLog(), err
}

func (s *site) entry(ctx context.Context, sm, id string, d *commonv1.LocalDate, minutes int32, note string) (*epochsv1.TimeLog, error) {
	r, err := s.svc.SaveTimeEntry(ctx, &epochsv1.SaveTimeEntryRequest{IdempotencyKey: key(), SelfModuleId: sm, EntryId: id, WorkedOn: d, Minutes: minutes, Note: note})
	return r.GetLog(), err
}

// UJ-15.S33, UJ-15.E18: entries are added, changed and deleted, newest first with the totals; the field errors save nothing; every
// teacher and the family read; read-only once the completion is recorded; nobody is notified and no minimum is checked.
func TestTimeLog(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	s.at(2026, 11, 13)
	sm, me := s.selfModule(tim, "APPROVED"), s.studentCtx(tim)
	notices := s.count(`SELECT count(*) FROM notifications`)
	got, err := s.timeLog(me, sm)
	if err != nil || len(got.Entries) != 0 || !got.CanEdit || got.PlannedTenths != 15 || got.Title != "Solar-Wetterstation" || got.FirstDay.Day != 26 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, e := range []struct {
		d       *commonv1.LocalDate
		minutes int32
		note    string
	}{{ld(2026, 11, 10), 45, "Sensor gelötet"}, {ld(2026, 11, 11), 60, "Gehäuse gebaut"}, {ld(2026, 11, 13), 30, "Messwerte notiert"}} {
		if _, err := s.entry(me, sm, "", e.d, e.minutes, e.note); err != nil {
			t.Fatal(err)
		}
	}
	// Change the second to 50 minutes, add a fourth entry and delete it again.
	second := got
	if second, err = s.timeLog(me, sm); err != nil || len(second.Entries) != 3 || second.Entries[0].Minutes != 30 || second.Entries[1].Note != "Gehäuse gebaut" {
		t.Fatalf("newest first: %v %v", second, err)
	}
	if got, err = s.entry(me, sm, second.Entries[1].Id, ld(2026, 11, 11), 50, "Gehäuse gebaut"); err != nil || got.Entries[1].Minutes != 50 {
		t.Fatalf("change: %v %v", got, err)
	}
	if got, err = s.entry(me, sm, "", ld(2026, 11, 12), 20, " Test "); err != nil || len(got.Entries) != 4 || got.Entries[1].Note != "Test" {
		t.Fatalf("add: %v %v", got, err)
	}
	del := func(ctx context.Context, id string) (*epochsv1.TimeLog, error) {
		r, err := s.svc.DeleteTimeEntry(ctx, &epochsv1.DeleteTimeEntryRequest{IdempotencyKey: key(), SelfModuleId: sm, EntryId: id})
		return r.GetLog(), err
	}
	if got, err = del(me, got.Entries[1].Id); err != nil || len(got.Entries) != 3 || got.WeekMinutes != 125 || got.TotalMinutes != 125 {
		t.Fatalf("delete: %v %v", got, err)
	}
	// Deleting what is gone is no error and sends nothing.
	events := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.TimeLogEventType)
	if _, err = del(me, key()); err != nil {
		t.Fatalf("delete again: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.TimeLogEventType); n != events || events != "6" {
		t.Fatalf("live events: %s then %s, want 6", events, n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("saving tells nobody: %s", n)
	}
	// An entry of an earlier week counts in total only.
	if got, err = s.entry(me, sm, "", ld(2026, 11, 3), 5, ""); err != nil || got.WeekMinutes != 125 || got.TotalMinutes != 130 {
		t.Fatalf("an earlier week: %v %v", got, err)
	}

	// E18: the field errors save nothing.
	rows := s.count(`SELECT count(*) FROM self_module_time_entries`)
	for name, c := range map[string]struct {
		d       *commonv1.LocalDate
		minutes int32
		note    string
	}{
		"0 minutes": {ld(2026, 11, 13), 0, ""}, "700 minutes": {ld(2026, 11, 13), 700, ""}, "4 minutes": {ld(2026, 11, 13), 4, ""}, "601 minutes": {ld(2026, 11, 13), 601, ""},
		"the future": {ld(2026, 11, 20), 30, ""}, "before the epoch": {ld(2026, 10, 20), 30, ""}, "a long note": {ld(2026, 11, 13), 30, strings.Repeat("n", 201)},
	} {
		if _, err := s.entry(me, sm, "", c.d, c.minutes, c.note); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	want := map[string]string{"0 minutes": "minutes", "the future": "date_future", "before the epoch": "date_outside_epoch", "a long note": "note"}
	for name, msg := range want {
		c := map[string]struct {
			d       *commonv1.LocalDate
			minutes int32
			note    string
		}{"0 minutes": {ld(2026, 11, 13), 0, ""}, "the future": {ld(2026, 11, 20), 30, ""}, "before the epoch": {ld(2026, 10, 20), 30, ""}, "a long note": {ld(2026, 11, 13), 30, strings.Repeat("n", 201)}}[name]
		if _, err := s.entry(me, sm, "", c.d, c.minutes, c.note); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %s", name, err, msg)
		}
	}
	if n := s.count(`SELECT count(*) FROM self_module_time_entries`); n != rows {
		t.Errorf("an error saves nothing: %s then %s", rows, n)
	}
	for name, c := range map[string]*epochsv1.SaveTimeEntryRequest{
		"no key": {SelfModuleId: sm, WorkedOn: ld(2026, 11, 13), Minutes: 30}, "no date": {IdempotencyKey: key(), SelfModuleId: sm, Minutes: 30},
		"no such day": {IdempotencyKey: key(), SelfModuleId: sm, WorkedOn: ld(2026, 2, 31), Minutes: 30}, "bad entry": {IdempotencyKey: key(), SelfModuleId: sm, EntryId: "x", WorkedOn: ld(2026, 11, 13), Minutes: 30},
		"bad module": {IdempotencyKey: key(), SelfModuleId: "x", WorkedOn: ld(2026, 11, 13), Minutes: 30},
	} {
		if _, err := s.svc.SaveTimeEntry(me, c); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.entry(me, sm, key(), ld(2026, 11, 13), 30, ""); code(err) != codes.NotFound {
		t.Errorf("an unknown entry: %v", err)
	}
	if _, err := s.svc.DeleteTimeEntry(me, &epochsv1.DeleteTimeEntryRequest{IdempotencyKey: key(), SelfModuleId: sm, EntryId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad entry to delete: %v", err)
	}

	// Rights: every teacher and the family read, only the student writes (she has a login).
	p := s.people(tim, lara, true)
	for name, ctx := range p.reads {
		if got, err := s.timeLog(ctx, sm); err != nil || len(got.Entries) != 4 || got.CanEdit != (name == "the student") {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
		if name != "the student" {
			if _, err := s.entry(ctx, sm, "", ld(2026, 11, 13), 30, ""); code(err) != codes.PermissionDenied {
				t.Errorf("%s writes: %v", name, err)
			}
			if _, err := del(ctx, second.Entries[0].Id); code(err) != codes.PermissionDenied {
				t.Errorf("%s deletes: %v", name, err)
			}
		}
	}
	for name, ctx := range p.denies {
		if _, err := s.timeLog(ctx, sm); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := s.entry(ctx, sm, "", ld(2026, 11, 13), 30, ""); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	// A self module that is not approved or does not exist.
	proposed := s.selfModule(tim, "PROPOSED")
	if _, err := s.timeLog(me, proposed); code(err) != codes.PermissionDenied {
		t.Errorf("a proposed one, a student: %v", err)
	}
	if _, err := s.timeLog(p.reads["a teacher"], key()); code(err) != codes.NotFound {
		t.Errorf("unknown, a teacher: %v", err)
	}
	if _, err := s.timeLog(me, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("a bad ID: %v", err)
	}
	if _, err := s.svc.GetTimeLog(context.Background(), &epochsv1.GetTimeLogRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SaveTimeEntry(context.Background(), &epochsv1.SaveTimeEntryRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session save: %v", err)
	}
	if _, err := s.svc.DeleteTimeEntry(context.Background(), &epochsv1.DeleteTimeEntryRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session delete: %v", err)
	}

	// Once the coach records the completion the log is read-only.
	if _, err := s.svc.RecordSelfModuleCompletion(p.reads["her coach"], &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: sm, Status: done}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.timeLog(me, sm); err != nil || !got.Recorded || got.CanEdit {
		t.Fatalf("recorded: %v %v", got, err)
	}
	if _, err := s.entry(me, sm, "", ld(2026, 11, 13), 30, ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "time_log_locked") {
		t.Errorf("a change after the completion: %v", err)
	}
	if _, err := del(me, second.Entries[0].Id); code(err) != codes.FailedPrecondition {
		t.Errorf("a deletion after the completion: %v", err)
	}
}

// A guardian of a child without a login writes the time log for her.
func TestTimeLogForAChildWithoutALogin(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	sm := s.selfModule(ben, "APPROVED")
	p := s.people(ben, tim, false)
	if got, err := s.entry(p.writer, sm, "", ld(2026, 11, 12), 40, "Gemeinsam."); err != nil || !got.CanEdit || got.TotalMinutes != 40 {
		t.Fatalf("a guardian writes: %v %v", got, err)
	}
	if got, err := s.timeLog(p.reads["a teacher"], sm); err != nil || got.CanEdit || len(got.Entries) != 1 {
		t.Fatalf("a teacher reads: %v %v", got, err)
	}
}

// A database that fails on any call answers INTERNAL and never a half answer; the call passes once the failing call is past it.
func TestNotesFailingReads(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	s.at(2026, 11, 13)
	me, sm, epoch := s.studentCtx(tim), s.selfModule(tim, "APPROVED"), s.epoch2()
	_ = lara
	if _, err := s.saveWeek(me, "", ld(2026, 11, 9), "", 1, 1); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"reflections": func() error { _, err := s.reflections(me, ""); return err },
		"goal":        func() error { _, err := s.svc.GetMyGoal(me, &epochsv1.GetMyGoalRequest{EpochId: epoch}); return err },
		"time log":    func() error { _, err := s.timeLog(me, sm); return err },
	} {
		passed := false
		for n := 1; n < 40 && !passed; n++ {
			restore := s.svc.FailAt(n)
			err := call()
			restore()
			switch {
			case err == nil:
				passed = true
			case code(err) != codes.Internal:
				t.Fatalf("%s, call %d: %v", name, n, err)
			}
		}
		if !passed {
			t.Errorf("%s never passed", name)
		}
	}
}

// An entry never commits after the completion of its self module: the completion's transaction holds the lock of
// RecordSelfModuleCompletion while an entry waits for it, and the entry is then refused (the shared lock key of timelog.go).
func TestTimeEntryWaitsForTheCompletion(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	s.at(2026, 11, 13)
	sm, me := s.selfModule(tim, "APPROVED"), s.studentCtx(tim)
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, sm); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.entry(me, sm, "", ld(2026, 11, 13), 30, "Zu spät")
		done <- err
	}()
	testfx.Eventually(t, "the entry waits for the lock of the completion", func() bool {
		var waiting int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		return waiting > 0
	})
	if _, err := tx.Exec(ctx, `INSERT INTO self_module_completions (self_module_id, status, comment, recorded_by, recorded_at)
		SELECT $1::uuid, 'COMPLETED', '', user_id, $2 FROM users LIMIT 1`, sm, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "time_log_locked") {
		t.Fatalf("an entry after the completion: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM self_module_time_entries`); n != "0" {
		t.Fatalf("no entry committed after the completion: %s", n)
	}
}

// UJ-15.E21: a guardian writes the goal of a child without a login who has no plan; saving makes one draft plan that holds only the goal
// (no enrolment, no notice); the child's coach, a teacher and the school admin read it, another student, an information-only guardian
// and the secretary are denied; a teacher and the coach cannot write it.
func TestMyGoalForAChildWithoutAPlan(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	s.at(2026, 11, 2)
	epoch := s.epoch2()
	p := s.people(ben, tim, false)
	notices := s.count(`SELECT count(*) FROM notifications`)
	if n := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid`, ben); n != "0" {
		t.Fatalf("the child starts without a plan: %s", n)
	}
	read := func(ctx context.Context) (*epochsv1.MyGoal, error) {
		r, err := s.svc.GetMyGoal(ctx, &epochsv1.GetMyGoalRequest{StudentId: ben, EpochId: epoch})
		return r.GetGoal(), err
	}
	if got, err := read(p.writer); err != nil || got.Goal != "" || !got.CanEdit {
		t.Fatalf("a guardian reads the empty goal: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid`, ben); n != "0" {
		t.Fatalf("reading makes no plan: %s", n)
	}
	save := func(ctx context.Context, goal string) error {
		_, err := s.svc.SaveMyGoal(ctx, &epochsv1.SaveMyGoalRequest{IdempotencyKey: key(), StudentId: ben, EpochId: epoch, Goal: goal})
		return err
	}
	if err := save(p.writer, "Jeden Tag ein Buch anschauen."); err != nil {
		t.Fatal(err)
	}
	if got := s.count(`SELECT count(*) || ':' || min(state) || ':' || min(my_goal) FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, ben, epoch); got != "1:DRAFT:Jeden Tag ein Buch anschauen." {
		t.Fatalf("one draft plan with the goal: %s", got)
	}
	if n := s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p ON p.plan_id = e.plan_id WHERE p.student_id = $1::uuid`, ben); n != "0" {
		t.Fatalf("the plan holds only the goal: %s enrolments", n)
	}
	// A second save changes the goal and makes no second plan.
	if err := save(p.writer, "Jeden Tag zwei Bücher anschauen."); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid`, ben); n != "1" {
		t.Fatalf("still one plan: %s", n)
	}
	for name, ctx := range p.reads {
		got, err := read(ctx)
		if err != nil || got.Goal != "Jeden Tag zwei Bücher anschauen." || got.CanEdit != (name == "her guardian") {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
		if name != "her guardian" {
			if err := save(ctx, "Fremd."); code(err) != codes.PermissionDenied {
				t.Errorf("%s writes: %v", name, err)
			}
		}
	}
	for name, ctx := range p.denies {
		if _, err := read(ctx); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if err := save(ctx, "Fremd."); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	if n := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid`, ben); n != "1" {
		t.Fatalf("a denied call made no plan: %s", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("saving tells nobody: %s", n)
	}
}

// The draft plan of a goal is made once however many calls make it at the same time: two guardians save the goal while the school admin
// enrols the child, who has no plan yet; the calls all succeed, there is one plan with one enrolment and one of the goals.
func TestMyGoalMakesTheDraftPlanOnce(t *testing.T) {
	s := newSite(t)
	ben := s.student("Ben", "Kaufmann")
	s.at(2026, 11, 2)
	epoch := s.epoch2()
	g := s.guardians(ben, false)
	if len(g) < 2 {
		t.Fatalf("Ben has two guardians: %d", len(g))
	}
	off := s.offering("Holzwerkstatt III", 4, 1, 2)
	admin := s.staff(authz.RoleSchoolAdmin)
	start := make(chan struct{})
	calls := []func() error{}
	for i, who := range []string{g[0], g[1], g[0], g[1]} {
		ctx, goal := s.as(who), "Ziel "+string(rune('A'+i))
		calls = append(calls, func() error {
			_, err := s.svc.SaveMyGoal(ctx, &epochsv1.SaveMyGoalRequest{IdempotencyKey: key(), StudentId: ben, EpochId: epoch, Goal: goal})
			return err
		})
	}
	calls = append(calls, func() error {
		_, err := s.plans.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: ben, OfferingId: off})
		return err
	})
	errs := make(chan error, len(calls))
	for _, call := range calls {
		go func() {
			<-start
			errs <- call()
		}()
	}
	close(start)
	for range calls {
		if err := <-errs; err != nil {
			t.Errorf("a call of the race: %v", err)
		}
	}
	if got := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, ben, epoch); got != "1" {
		t.Fatalf("one plan: %s", got)
	}
	if got := s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p ON p.plan_id = e.plan_id WHERE p.student_id = $1::uuid`, ben); got != "1" {
		t.Fatalf("the enrolment is in it: %s", got)
	}
	if got := s.count(`SELECT my_goal FROM epoch_plans WHERE student_id = $1::uuid`, ben); !strings.HasPrefix(got, "Ziel ") {
		t.Fatalf("one of the goals: %q", got)
	}
}
