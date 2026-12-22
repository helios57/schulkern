package evaluation_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"uuid"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

const (
	sheets     = epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_COMPLETION_SHEET
	feedback   = epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_FEEDBACK
	yearReport = epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT
)

// levelOf is the level that holds the student's grade.
func (s *site) levelOf(student string) string {
	s.t.Helper()
	return s.id(`SELECT l.level_id::text FROM school_levels l JOIN student_enrollments se ON se.grade BETWEEN l.grade_from AND l.grade_to
		WHERE se.student_id = $1::uuid AND se.active_period @> '2026-10-06'::date`, student)
}

func (s *site) saveLevels(ctx context.Context, levels ...*epochsv1.LevelEvaluation) error {
	_, err := s.svc.SaveLevelEvaluation(ctx, &epochsv1.SaveLevelEvaluationRequest{IdempotencyKey: key(), Levels: levels})
	return err
}

// evaluate sets the evaluation of the student's level as the school admin.
func (s *site) evaluate(student string, mode epochsv1.LevelEvaluationMode) {
	s.t.Helper()
	if err := s.saveLevels(s.staff(authz.RoleSchoolAdmin), &epochsv1.LevelEvaluation{LevelId: s.levelOf(student), Mode: mode}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) feedbackOf(ctx context.Context, offering string) (*epochsv1.OfferingFeedback, error) {
	r, err := s.svc.GetOfferingFeedback(ctx, &epochsv1.GetOfferingFeedbackRequest{OfferingId: offering})
	return r.GetFeedback(), err
}

func (s *site) write(ctx context.Context, offering string, general *string, entries ...*epochsv1.FeedbackEntry) (*epochsv1.OfferingFeedback, error) {
	// As the screen sends it: with the versions that hold now.
	var version int64
	if isID(offering) {
		version = int64(s.n(`SELECT coalesce((SELECT row_version FROM offering_feedback WHERE offering_id = $1::uuid), 0)`, offering))
	}
	for _, e := range entries {
		if isID(e.StudentId) && isID(offering) {
			e.RowVersion = int64(s.n(`SELECT coalesce((SELECT fe.row_version FROM offering_feedback_entries fe JOIN enrolments en USING (enrolment_id)
				JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid), 0)`, offering, e.StudentId))
		}
	}
	return s.writeAt(ctx, offering, general, version, entries...)
}

func isID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// writeAt is write with the versions as given.
func (s *site) writeAt(ctx context.Context, offering string, general *string, version int64, entries ...*epochsv1.FeedbackEntry) (*epochsv1.OfferingFeedback, error) {
	r, err := s.svc.SaveOfferingFeedback(ctx, &epochsv1.SaveOfferingFeedbackRequest{IdempotencyKey: key(), OfferingId: offering, GeneralText: general,
		GeneralVersion: version, Entries: entries})
	return r.GetFeedback(), err
}

// UJ-16.E60: two people write the same text at once. The second save is based on an older text: it is refused, nothing of it is saved, also not
// the part that would fit, and with the version that holds now it goes through. A save of what holds already is never refused.
func TestOfferingFeedbackStale(t *testing.T) {
	w := newTheatre(t)
	w.evaluate(w.ben, feedback)
	w.at(2026, 12, 15, 9)
	row := func(f *epochsv1.OfferingFeedback, student string) *epochsv1.FeedbackRow {
		for _, r := range f.GetRows() {
			if r.StudentId == student {
				return r
			}
		}
		return nil
	}
	one, two := "Von Daniel.", "Von der Schulleitung."
	first, err := w.writeAt(w.teacher, w.offering, &one, 0, says1(w.ben, "Ben war mutig."))
	if err != nil || first.GeneralVersion != 1 || row(first, w.ben).RowVersion != 1 || row(first, w.levin).RowVersion != 0 {
		t.Fatalf("the first texts: %v %v", first, err)
	}
	if _, err := w.writeAt(w.admin, w.offering, &two, 0, says1(w.levin, "Levin war still.")); code(err) != codes.Aborted || says(err) != "stale" {
		t.Errorf("an older general part: %v", err)
	}
	if _, err := w.writeAt(w.admin, w.offering, nil, 0, says1(w.levin, "Levin war still."), says1(w.ben, "Ben war laut.")); code(err) != codes.Aborted || says(err) != "stale" {
		t.Errorf("older sentences: %v", err)
	}
	if got, err := w.feedbackOf(w.teacher, w.offering); err != nil || got.GeneralText != one || got.Written != 1 || row(got, w.ben).Text != "Ben war mutig." {
		t.Errorf("something of a refused save stays: %v %v", got, err)
	}
	if _, err := w.writeAt(w.admin, w.offering, &one, 0, says1(w.ben, "Ben war mutig.")); err != nil {
		t.Errorf("what holds already: %v", err)
	}
	if got, err := w.writeAt(w.admin, w.offering, &two, 1, &epochsv1.FeedbackEntry{StudentId: w.ben, Text: "Ben war laut.", RowVersion: 1}); err != nil ||
		got.GeneralText != two || got.GeneralVersion != 2 || row(got, w.ben).RowVersion != 2 {
		t.Errorf("with the version that holds: %v %v", got, err)
	}
	// At the same moment exactly one wins, and the other one hears it.
	for round := range 6 {
		held, err := w.feedbackOf(w.teacher, w.offering)
		if err != nil {
			t.Fatal(err)
		}
		texts, errs := []string{fmt.Sprintf("Daniel %d", round), fmt.Sprintf("Karin %d", round)}, make([]error, 2)
		var wg sync.WaitGroup
		for i, ctx := range []context.Context{w.teacher, w.admin} {
			wg.Go(func() { _, errs[i] = w.writeAt(ctx, w.offering, &texts[i], held.GeneralVersion) })
		}
		wg.Wait()
		won := slices.Index(errs, nil)
		if won < 0 || code(errs[1-won]) != codes.Aborted {
			t.Fatalf("round %d: %v", round, errs)
		}
		if got, err := w.feedbackOf(w.teacher, w.offering); err != nil || got.GeneralText != texts[won] {
			t.Fatalf("round %d: %q stays, %v", round, got.GetGeneralText(), err)
		}
	}
}

func says1(student, text string) *epochsv1.FeedbackEntry {
	return &epochsv1.FeedbackEntry{StudentId: student, Text: text}
}

// theatre is an offering of Daniel Ryser with Ben and Levin (one level) and Olivia (another).
type theatre struct {
	*site
	offering, ben, levin, olivia string
	teacher, outsider, admin     context.Context
}

func newTheatre(t *testing.T) theatre {
	t.Helper()
	s := newSite(t)
	w := theatre{site: s, ben: s.student("Ben", "Kaufmann"), levin: s.student("Levin", "Kaufmann"), olivia: s.student("Olivia", "Nyffeler")}
	w.offering = s.offering("Theater", 4, 4, 5, w.ben, w.levin, w.olivia)
	w.teacher, w.admin = s.as(s.teacherOf(w.offering)), s.staff(authz.RoleSchoolAdmin)
	w.outsider = s.as(s.userID("Petra", "Lang"))
	if s.levelOf(w.ben) != s.levelOf(w.levin) || s.levelOf(w.ben) == s.levelOf(w.olivia) {
		t.Fatal("the fixtures: Ben and Levin on one level, Olivia on another")
	}
	return w
}

// UJ-17.S89, E73: every level has completion sheets until the school admin sets another evaluation; levels saved together are one audit row
// and one live event, nobody is told, and nobody else saves or lists them.
func TestLevelEvaluation(t *testing.T) {
	w := newTheatre(t)
	list := func() map[string]epochsv1.LevelEvaluationMode {
		t.Helper()
		r, err := w.svc.ListLevelEvaluations(w.admin, &epochsv1.ListLevelEvaluationsRequest{})
		if err != nil || len(r.Levels) < 3 {
			t.Fatalf("list: %v %v", r, err)
		}
		out := map[string]epochsv1.LevelEvaluationMode{}
		for _, l := range r.Levels {
			out[l.LevelId] = l.Mode
		}
		return out
	}
	for id, mode := range list() {
		if mode != sheets {
			t.Errorf("%s starts with %v", id, mode)
		}
	}
	young, old := w.levelOf(w.ben), w.levelOf(w.olivia)
	quiet := w.n(`SELECT count(*) FROM notifications`)
	k := key()
	for range 2 {
		r, err := w.svc.SaveLevelEvaluation(w.admin, &epochsv1.SaveLevelEvaluationRequest{IdempotencyKey: k, Levels: []*epochsv1.LevelEvaluation{
			{LevelId: young, Mode: yearReport}, {LevelId: old, Mode: feedback}}})
		if err != nil || r.SavedAt == nil {
			t.Fatal(r, err)
		}
	}
	if got := list(); got[young] != yearReport || got[old] != feedback {
		t.Errorf("saved: %v", got)
	}
	if err := w.saveLevels(w.admin, &epochsv1.LevelEvaluation{LevelId: old, Mode: feedback}); err != nil {
		t.Fatal(err)
	}
	if n := w.n(`SELECT count(*) FROM admin_audit_log WHERE field = $1`, evaluation.LevelsAuditField); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	if w.n(`SELECT count(*) FROM domain_events WHERE type = $1`, evaluation.LevelsEventType) != 1 || w.n(`SELECT count(*) FROM notifications`) != quiet {
		t.Error("one live event and no notice")
	}
	one := &epochsv1.LevelEvaluation{LevelId: old, Mode: sheets}
	for name, ctx := range map[string]context.Context{"a teacher": w.teacher, "the secretary": w.staff(authz.RoleSecretary), "a guardian": w.as(w.parents(w.ben)[0])} {
		if err := w.saveLevels(ctx, one); code(err) != codes.PermissionDenied {
			t.Errorf("%s saves: %v", name, err)
		}
		if _, err := w.svc.ListLevelEvaluations(ctx, nil); code(err) != codes.PermissionDenied {
			t.Errorf("%s lists: %v", name, err)
		}
	}
	for _, c := range []struct {
		levels []*epochsv1.LevelEvaluation
		code   codes.Code
		says   string
	}{{nil, codes.InvalidArgument, "level_id"}, {[]*epochsv1.LevelEvaluation{{LevelId: "x", Mode: sheets}}, codes.InvalidArgument, "level_id"},
		{[]*epochsv1.LevelEvaluation{one, one}, codes.InvalidArgument, "level_id"}, {[]*epochsv1.LevelEvaluation{{LevelId: old}}, codes.InvalidArgument, "mode"},
		{[]*epochsv1.LevelEvaluation{one, {LevelId: key(), Mode: sheets}}, codes.NotFound, "level"}} {
		if err := w.saveLevels(w.admin, c.levels...); code(err) != c.code || says(err) != c.says {
			t.Errorf("%v: %v", c.levels, err)
		}
	}
	if got := list(); got[old] != feedback {
		t.Error("a refused save changed a level")
	}
	// Two admins on one card (issue 364): what the second chose on another state than the stored one is refused, with every level of
	// her save; a level somebody else changed to the same is none, and neither is a change of another level.
	opened := func(levels []*epochsv1.LevelEvaluation, seen ...*epochsv1.LevelEvaluation) error {
		_, err := w.svc.SaveLevelEvaluation(w.admin, &epochsv1.SaveLevelEvaluationRequest{IdempotencyKey: key(), Levels: levels, Opened: seen})
		return err
	}
	both := []*epochsv1.LevelEvaluation{{LevelId: young, Mode: feedback}, {LevelId: old, Mode: yearReport}}
	if err := opened(both, &epochsv1.LevelEvaluation{LevelId: young, Mode: yearReport}, one); code(err) != codes.Aborted || says(err) != "stale" {
		t.Errorf("a stale save: %v", err)
	}
	if got := list(); got[young] != yearReport || got[old] != feedback {
		t.Errorf("a stale save changed a level: %v", got)
	}
	if err := opened([]*epochsv1.LevelEvaluation{{LevelId: old, Mode: feedback}}, one); err != nil {
		t.Errorf("what she wants is stored already: %v", err)
	}
	if err := opened(both[:1], &epochsv1.LevelEvaluation{LevelId: young, Mode: yearReport}); err != nil || list()[young] != feedback {
		t.Errorf("a save on the stored state: %v", err)
	}
	if _, err := w.svc.SaveLevelEvaluation(context.Background(), nil); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := w.svc.ListLevelEvaluations(context.Background(), nil); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	for _, table := range []string{"admin_audit_log", "domain_events", "level_evaluations"} {
		unplant := w.plant(table, "INSERT")
		if err := w.saveLevels(w.admin, one); code(err) != codes.Internal {
			t.Errorf("%s failing: %v", table, err)
		}
		unplant()
	}
}

// UJ-16.S53, E42, E43: the offering's teacher writes a general part and sentences per child on a feedback level; every teacher reads them,
// the family and another teacher's writing are refused, nobody is told, and a text that is too long leaves the earlier one.
func TestOfferingFeedback(t *testing.T) {
	w := newTheatre(t)
	if f, err := w.feedbackOf(w.teacher, w.offering); err != nil || len(f.Rows) != 0 || f.WithSheet != 3 {
		t.Fatalf("without a setting everyone has a sheet: %v %v", f, err)
	}
	general := " Wir haben ein kurzes Stück geprobt. "
	if _, err := w.write(w.teacher, w.offering, &general); says(err) != "sheet_level" {
		t.Errorf("a general part for sheets only: %v", err)
	}
	w.evaluate(w.ben, feedback)
	w.at(2026, 12, 15, 9)
	quiet := w.n(`SELECT count(*) FROM notifications`)
	f, err := w.write(w.teacher, w.offering, &general)
	if err != nil || f.GeneralText != "Wir haben ein kurzes Stück geprobt." || len(f.Rows) != 2 || f.WithSheet != 1 || f.Written != 0 || !f.CanWrite {
		t.Fatalf("the general part: %v %v", f, err)
	}
	f, err = w.write(w.teacher, w.offering, nil, says1(w.ben, "Ben hat sich getraut."))
	if err != nil || f.Written != 1 || f.GeneralText == "" || f.Rows[0].Text != "Ben hat sich getraut." || f.Rows[0].Mode != feedback || f.Rows[0].WrittenByName == "" {
		t.Fatalf("the sentences: %v %v", f, err)
	}
	events := func() int {
		return w.n(`SELECT count(*) FROM domain_events WHERE type = $1`, evaluation.FeedbackEventType)
	}
	before := events()
	if _, err := w.write(w.teacher, w.offering, &general, says1(w.ben, "Ben hat sich getraut. ")); err != nil || events() != before || before != 2 {
		t.Errorf("the same text again: %v, %d events, before %d", err, events(), before)
	}
	if n := w.n(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes && (SELECT array_agg('user:' || user_id) FROM users)`, evaluation.FeedbackEventType); n != 0 {
		t.Error("the family's stream carries the event")
	}
	if n := w.n(`SELECT count(*) FROM notifications`); n != quiet {
		t.Error("a feedback told somebody")
	}
	read, err := w.feedbackOf(w.outsider, w.offering)
	if err != nil || read.CanWrite || read.Written != 1 {
		t.Errorf("another teacher reads: %v %v", read, err)
	}
	mother := w.as(w.parents(w.ben)[0])
	for name, ctx := range map[string]context.Context{"a guardian": mother, "a student": w.as(w.accountOf(w.olivia)), "the secretary": w.staff(authz.RoleSecretary)} {
		if _, err := w.feedbackOf(ctx, w.offering); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := w.svc.GetStudentFeedback(ctx, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads the student's: %v", name, err)
		}
		if _, err := w.write(ctx, w.offering, &general); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	long := strings.Repeat("ä", evaluation.MaxGeneral+1)
	for _, c := range []struct {
		ctx     context.Context
		general *string
		entries []*epochsv1.FeedbackEntry
		code    codes.Code
		says    string
	}{
		{w.outsider, &general, nil, codes.PermissionDenied, "offering"},
		{w.teacher, &long, nil, codes.InvalidArgument, "general_text"},
		{w.teacher, nil, []*epochsv1.FeedbackEntry{says1(w.ben, strings.Repeat("ä", evaluation.MaxPersonal+1))}, codes.InvalidArgument, "text"},
		{w.teacher, nil, nil, codes.InvalidArgument, "entries"},
		{w.teacher, nil, []*epochsv1.FeedbackEntry{says1("x", "a")}, codes.InvalidArgument, "student"},
		{w.teacher, nil, []*epochsv1.FeedbackEntry{says1(w.ben, "a"), says1(w.ben, "b")}, codes.InvalidArgument, "student"},
		{w.teacher, nil, []*epochsv1.FeedbackEntry{says1(w.student("Tim", "Aebi"), "a")}, codes.InvalidArgument, "student"},
		{w.teacher, nil, []*epochsv1.FeedbackEntry{says1(w.olivia, "a")}, codes.FailedPrecondition, "sheet_level"},
	} {
		if _, err := w.write(c.ctx, w.offering, c.general, c.entries...); code(err) != c.code || says(err) != c.says {
			t.Errorf("%s: %v", c.says, err)
		}
	}
	exact := strings.Repeat("ä", evaluation.MaxPersonal)
	if f, err := w.write(w.admin, w.offering, nil, says1(w.levin, exact)); err != nil || f.Written != 2 {
		t.Errorf("the school admin writes 400 characters: %v", err)
	}
	if f, _ := w.feedbackOf(w.teacher, w.offering); f.Rows[0].Text != "Ben hat sich getraut." || f.GeneralText != "Wir haben ein kurzes Stück geprobt." {
		t.Errorf("a refused text changed the saved one: %v", f)
	}
	for _, id := range []string{"x", key()} {
		if _, err := w.feedbackOf(w.teacher, id); says(err) != "offering_id" && says(err) != "offering" {
			t.Errorf("offering %q: %v", id, err)
		}
		if _, err := w.write(w.teacher, id, &general); says(err) != "offering_id" && says(err) != "offering" {
			t.Errorf("offering %q: %v", id, err)
		}
	}
	// The coach and every teacher read it in the child's plan; a child with sheets has none.
	got, err := w.svc.GetStudentFeedback(w.outsider, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)})
	if err != nil || len(got.Offerings) != 1 || got.Offerings[0].Text != "Ben hat sich getraut." || got.Offerings[0].GeneralText == "" || got.Offerings[0].Teachers == "" {
		t.Errorf("in the plan: %v %v", got, err)
	}
	if got, err := w.svc.GetStudentFeedback(w.outsider, &epochsv1.GetStudentFeedbackRequest{StudentId: w.olivia, EpochId: w.epoch(2)}); err != nil || len(got.Offerings) != 0 || got.Mode != sheets {
		t.Errorf("a child with sheets: %v %v", got, err)
	}
	if _, err := w.svc.GetStudentFeedback(w.outsider, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: key()}); says(err) != "epoch" {
		t.Errorf("an unknown epoch: %v", err)
	}
	if _, err := w.svc.GetStudentFeedback(w.outsider, &epochsv1.GetStudentFeedbackRequest{StudentId: "x", EpochId: key()}); says(err) != "student_id" {
		t.Errorf("a malformed student: %v", err)
	}
	// The setting is read when it is used: back on sheets the feedback is kept but not shown.
	w.evaluate(w.ben, sheets)
	if f, _ := w.feedbackOf(w.teacher, w.offering); len(f.Rows) != 0 || w.n(`SELECT count(*) FROM offering_feedback_entries`) != 2 {
		t.Error("the feedback after the level went back to sheets")
	}
}

// A child on a feedback level has no completion sheet, no completions of her own, no notice of the epoch and no *Eltern benachrichtigen*;
// without personal sentences she counts for the teacher's reminder, which names feedback and completions apart.
func TestAFeedbackLevelHasNoCompletions(t *testing.T) {
	w := newTheatre(t)
	self := w.selfModule(w.ben)
	w.evaluate(w.ben, feedback)
	w.saveEpoch(2, 0)
	w.at(2026, 12, 15, 9)
	teacher := w.teacherOf(w.offering)
	if err := w.recordErr(teacher, w.offering, done, w.ben); code(err) != codes.FailedPrecondition || says(err) != "feedback_level" {
		t.Errorf("a completion: %v", err)
	}
	if w.n(`SELECT count(*) FROM module_completions`) != 0 {
		t.Error("a completion is saved")
	}
	if _, err := w.sheets.RecordSelfModuleCompletion(w.as(w.coachOf(w.ben)), &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: self, Status: done}); says(err) != "feedback_level" {
		t.Errorf("a completion of a self module: %v", err)
	}
	if r, err := w.sheets.GetSelfModuleCompletion(w.as(w.coachOf(w.ben)), &epochsv1.GetSelfModuleCompletionRequest{SelfModuleId: self}); err != nil || r.Completion.CanRecord || !r.Completion.FeedbackLevel {
		t.Errorf("the self module: %v %v", r, err)
	}
	list, err := w.sheets.GetCompletions(w.teacher, &epochsv1.GetCompletionsRequest{OfferingId: w.offering})
	if err != nil || len(list.Rows) != 1 || list.Rows[0].StudentId != w.olivia {
		t.Errorf("the sheets: %v %v", list, err)
	}
	if _, err := w.sheets.GetCompletionSheet(w.teacher, &epochsv1.GetCompletionSheetRequest{OfferingId: w.offering, StudentId: w.ben}); says(err) != "feedback_level" {
		t.Errorf("the sheet of a child on a feedback level: %v", err)
	}
	mother := w.as(w.parents(w.ben)[0])
	mine, err := w.sheets.GetMyCompletions(mother, &epochsv1.GetMyCompletionsRequest{StudentId: w.ben})
	if err != nil || len(mine.Epochs) != 0 || mine.Year.Modules != 0 {
		t.Errorf("Meine Abschlüsse: %v %v", mine, err)
	}
	has := func(ctx context.Context, student string) (bool, error) {
		r, err := w.svc.GetMyEvaluation(ctx, &epochsv1.GetMyEvaluationRequest{StudentId: student})
		return r.GetCompletions(), err
	}
	if ok, err := has(mother, w.ben); err != nil || ok {
		t.Errorf("the mother's menu: %v %v", ok, err)
	}
	if ok, err := has(w.as(w.accountOf(w.olivia)), ""); err != nil || !ok {
		t.Errorf("Olivia's menu: %v %v", ok, err)
	}
	for _, c := range []struct {
		ctx     context.Context
		student string
		says    string
	}{{mother, w.olivia, "student"}, {w.as(w.parents(w.ben)[0]), "", "student"}, {mother, "x", "student_id"}, {context.Background(), "", "no session"}} {
		if _, err := has(c.ctx, c.student); says(err) != c.says {
			t.Errorf("GetMyEvaluation %q: %v", c.student, err)
		}
	}
	if p, err := w.progress(w.as(w.coachOf(w.ben)), w.ben); err != nil || p.Modules != 0 || p.Due {
		t.Errorf("the progress: %v %v", p, err)
	}
	if _, err := w.notifyParents(w.as(w.coachOf(w.ben)), w.ben); code(err) != codes.FailedPrecondition || says(err) != "feedback_level" {
		t.Errorf("the parents: %v", err)
	}

	// The teacher's week counts Olivia's sheet, not the two children on the feedback level.
	week, err := plansTeacher(w.site).GetTeacherWeek(w.teacher, &epochsv1.GetTeacherWeekRequest{})
	if err != nil || len(week.CompletionsToRecord) != 1 || week.CompletionsToRecord[0].Open != 1 {
		t.Errorf("the to-do: %v %v", week.GetCompletionsToRecord(), err)
	}
	if _, err := w.write(w.teacher, w.offering, nil, says1(w.ben, "Ben hat sich getraut.")); err != nil {
		t.Fatal(err)
	}
	w.at(2026, 12, 25, 6)
	w.run()
	if w.told(evaluation.KindFeedbackOpen, teacher, w.offering) != 1 || w.told(evaluation.KindCompletionsOpen, teacher, w.offering) != 1 ||
		w.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND payload = $2`, evaluation.KindFeedbackOpen, reminder("Theater", "1")) != 1 {
		t.Errorf("the reminders: %d of feedback, %d of completions", w.told(evaluation.KindFeedbackOpen, teacher), w.told(evaluation.KindCompletionsOpen, teacher))
	}
	if n := w.all(evaluation.KindFeedbackOpen); n != 1 {
		t.Errorf("UJ-16.S53: only the offering's teacher is reminded of a missing feedback, %d notices", n)
	}
	if w.all(evaluation.KindSelfCompletionOpen) != 0 {
		t.Error("the coach is reminded of a self module without a completion")
	}
	w.at(2027, 1, 4, 6)
	w.run()
	if n := w.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id IN ($2::uuid, $3::uuid)`, evaluation.KindCompletionsDone, w.ben, w.levin); n != 0 {
		t.Errorf("%d notices of completions about children on a feedback level", n)
	}
	if n := w.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, evaluation.KindCompletionsDone, w.olivia); n == 0 {
		t.Error("Olivia's circle is not told")
	}
}

// The level a student has in the epoch decides: set by hand it wins over her grade's, and a student who is not enrolled that day has the
// one of today.
func TestTheLevelInTheEpochDecides(t *testing.T) {
	w := newTheatre(t)
	ctx := context.Background()
	w.evaluate(w.ben, feedback)
	e, err := catalog.Find(ctx, w.pool, w.epoch(2))
	if err != nil {
		t.Fatal(err)
	}
	mode := func(student string) string {
		t.Helper()
		m, err := evaluation.ModesIn(ctx, w.pool, w.clock.Now(), e, student, student)
		if err != nil {
			t.Fatal(err)
		}
		return m.Of(student)
	}
	if mode(w.ben) != evaluation.ModeFeedback || mode(w.olivia) != evaluation.ModeSheet {
		t.Fatalf("by grade: %s, %s", mode(w.ben), mode(w.olivia))
	}
	w.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_by, set_at)
		SELECT $1::uuid, e.academic_year_id, $2::uuid, NULL, $3 FROM epochs e WHERE e.epoch_id = $4::uuid`, w.olivia, w.levelOf(w.ben), w.clock.Now(), e.ID)
	if mode(w.olivia) != evaluation.ModeFeedback {
		t.Error("a level set by hand is not read")
	}
	if mode(key()) != evaluation.ModeSheet {
		t.Error("a student who is not enrolled")
	}
	w.at(2027, 3, 1, 9)
	if mode(w.ben) != evaluation.ModeFeedback {
		t.Error("after the epoch")
	}
}

// UJ-17.S108 (slice 2G.6): the levels whose reports list the modules that do not count. The mark alone leaves the evaluation as it is, and the
// evaluation alone leaves the mark, so two people who change one of the two never undo each other; one audit row per change.
func TestLevelShowsExcludedModules(t *testing.T) {
	w := newTheatre(t)
	level := w.levelOf(w.olivia)
	read := func() *epochsv1.LevelEvaluation {
		t.Helper()
		r, err := w.svc.ListLevelEvaluations(w.admin, &epochsv1.ListLevelEvaluationsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range r.Levels {
			if l.LevelId == level {
				return l
			}
		}
		return nil
	}
	rows := func() int {
		return w.n(`SELECT count(*) FROM admin_audit_log WHERE field = $1`, evaluation.LevelsAuditField)
	}
	if l := read(); l.GetShowsExcludedModules() || l.Mode != sheets {
		t.Fatalf("the default: %v", l)
	}
	yes, no := true, false
	for range 2 {
		if err := w.saveLevels(w.admin, &epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &yes}); err != nil {
			t.Fatal(err)
		}
	}
	if l := read(); !l.GetShowsExcludedModules() || l.Mode != sheets || rows() != 1 {
		t.Errorf("shown: %v, %d rows", l, rows())
	}
	if v := w.id(`SELECT after_value FROM admin_audit_log WHERE field = $1`, evaluation.LevelsAuditField); !strings.Contains(v, `"shows_excluded_modules":true`) || strings.Contains(v, "mode") {
		t.Errorf("the audit row: %s", v)
	}
	if err := w.saveLevels(w.admin, &epochsv1.LevelEvaluation{LevelId: level, Mode: feedback}); err != nil {
		t.Fatal(err)
	}
	if l := read(); !l.GetShowsExcludedModules() || l.Mode != feedback {
		t.Errorf("the evaluation leaves the mark: %v", l)
	}
	if err := w.saveLevels(w.admin, &epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &no}); err != nil {
		t.Fatal(err)
	}
	if l := read(); l.GetShowsExcludedModules() || l.Mode != feedback || rows() != 3 {
		t.Errorf("hidden again: %v, %d rows", l, rows())
	}
	// Two cards, and two admins on one of them (issue 364): each card compares what it changes, so an own save in the other card is no
	// collision, and neither admin overwrites the same setting unseen.
	saw := func(want *epochsv1.LevelEvaluation, seen *epochsv1.LevelEvaluation) error {
		_, err := w.svc.SaveLevelEvaluation(w.admin, &epochsv1.SaveLevelEvaluationRequest{IdempotencyKey: key(), Levels: []*epochsv1.LevelEvaluation{want}, Opened: []*epochsv1.LevelEvaluation{seen}})
		return err
	}
	now := read() // feedback, not shown
	if err := saw(&epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &yes}, now); err != nil {
		t.Fatal(err)
	}
	if err := saw(&epochsv1.LevelEvaluation{LevelId: level, Mode: sheets}, now); err != nil {
		t.Errorf("the evaluation after the mark was saved in the other card: %v", err)
	}
	if err := saw(&epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &no}, &epochsv1.LevelEvaluation{LevelId: level, Mode: now.Mode, ShowsExcludedModules: &yes}); err != nil {
		t.Errorf("the mark after the evaluation was saved in the other card: %v", err)
	}
	if err := saw(&epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &yes}, &epochsv1.LevelEvaluation{LevelId: level, Mode: sheets, ShowsExcludedModules: &yes}); code(err) != codes.Aborted || says(err) != "stale" {
		t.Errorf("the mark somebody else took away: %v", err)
	}
	if err := saw(&epochsv1.LevelEvaluation{LevelId: level, Mode: feedback}, now); code(err) != codes.Aborted || says(err) != "stale" {
		t.Errorf("the evaluation somebody else changed: %v", err)
	}
	if l := read(); l.GetShowsExcludedModules() || l.Mode != sheets {
		t.Errorf("a stale save changed the level: %v", l)
	}
	for who, ctx := range map[string]context.Context{"a teacher": w.teacher, "the secretary": w.staff(authz.RoleSecretary)} {
		if err := w.saveLevels(ctx, &epochsv1.LevelEvaluation{LevelId: level, ShowsExcludedModules: &yes}); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
}
