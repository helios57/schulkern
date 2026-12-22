package completions_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The self-reflection of slice 2F.3 (REQ-CUST-ACAD-020; UJ-15.S27, E12, E15, E16) and the completions of a student per epoch (UJ-15.S20,
// UJ-02.S7) against a clone of the fixtures. Tim Aebi has a login and two guardians (the second one information only), Ben Kaufmann
// has none.

const (
	practising = epochsv1.GoalLevel_GOAL_LEVEL_PRACTISING
	yes        = epochsv1.YesNo_YES_NO_YES
	no         = epochsv1.YesNo_YES_NO_NO
)

func (s *site) setGoals(goals ...string) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET learning_goals = $1 WHERE title = 'Holzwerkstatt III'`, goals); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) enrolment(student, offering string) string {
	s.t.Helper()
	return s.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, student, offering)
}

func (s *site) save(ctx context.Context, enrolment string, levels []epochsv1.GoalLevel, answers []string, review *epochsv1.ReflectionReview) (*epochsv1.SelfReflection, error) {
	r, err := s.svc.SaveSelfReflection(ctx, &epochsv1.SaveSelfReflectionRequest{IdempotencyKey: key(), EnrolmentId: enrolment, GoalLevels: levels, Answers: answers, Review: review})
	return r.GetReflection(), err
}

func (s *site) reflection(ctx context.Context, enrolment string) (*epochsv1.SelfReflection, error) {
	r, err := s.svc.GetSelfReflection(ctx, &epochsv1.GetSelfReflectionRequest{EnrolmentId: enrolment})
	return r.GetReflection(), err
}

func (s *site) studentCtx(student string) context.Context {
	return s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, student))
}

// guardians are the accounts of the guardians of a student, the second one information only.
func (s *site) guardians(student string, infoOnly bool) []string {
	s.t.Helper()
	found, err := s.pool.Query(context.Background(), `SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		WHERE sg.student_id = $1::uuid ORDER BY g.user_id`, student)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for found.Next() {
		var id string
		if err := found.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, id)
	}
	found.Close()
	if infoOnly && len(out) == 2 {
		if _, err := s.pool.Exec(context.Background(), `UPDATE student_guardians SET custody = false, academic_view = false, info_only = true
			WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, student, out[1]); err != nil {
			s.t.Fatal(err)
		}
	}
	return out
}

// UJ-15.S27, UJ-15.E12, UJ-15.E15: the ratings and answers are saved as a whole and change until the completion is recorded; afterwards
// the first part is read-only, the review is open, and the teacher's rating shows next to the student's.
func TestSelfReflection(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.setGoals("Sägen", "Schleifen", "Planen")
	s.at(2026, 12, 14)
	en, me, lukas := s.enrolment(tim, off), s.studentCtx(tim), s.user("Lukas", "Meier")

	// Nothing saved: the module's goals, unrated, three empty answers, editable by her.
	got, err := s.reflection(me, en)
	if err != nil || len(got.Goals) != 3 || got.Goals[0].Text != "Sägen" || got.Goals[0].SelfLevel != unrated || len(got.Answers) != 3 || got.Recorded || !got.CanEdit ||
		got.Title != "Holzwerkstatt III" || got.FirstName != "Tim" || got.EpochNumber != 2 || got.Teachers == "" {
		t.Fatalf("empty: %v %v", got, err)
	}
	// An empty self-reflection is saved without an error (E12).
	if got, err = s.save(me, en, nil, nil, nil); err != nil || got.Goals[0].SelfLevel != unrated {
		t.Fatalf("empty save: %v %v", got, err)
	}
	// Two goals rated, one answer; the third goal stays unrated.
	if got, err = s.save(me, en, []epochsv1.GoalLevel{good, veryGood}, []string{" Das Anreissen. "}, nil); err != nil || got.Goals[1].SelfLevel != veryGood ||
		got.Goals[2].SelfLevel != unrated || got.Answers[0] != "Das Anreissen." || got.Answers[1] != "" {
		t.Fatalf("save: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id::text = $2`, completions.ReflectionEventType, en); n != "2" {
		t.Fatalf("live events: %s, want 2 (the empty save and the change)", n)
	}
	// The same save again writes nothing and sends nothing.
	if _, err = s.save(me, en, []epochsv1.GoalLevel{good, veryGood}, []string{"Das Anreissen."}, nil); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.ReflectionEventType); n != "2" {
		t.Fatalf("live events after the same save: %s", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind LIKE '%reflection%'`); n != "0" {
		t.Fatalf("saving tells nobody: %s", n)
	}
	// Changed while the completion is open.
	if got, err = s.save(me, en, []epochsv1.GoalLevel{practising, veryGood, good}, []string{"Das Anreissen.", "Sägen.", "Schleifen."}, nil); err != nil || got.Goals[0].SelfLevel != practising {
		t.Fatalf("change: %v %v", got, err)
	}

	// The teacher's sheet shows her rating next to his own (UJ-15.S27).
	rated := sheet(tim, done)
	rated.GoalLevels = []epochsv1.GoalLevel{veryGood, good, practising}
	if out, err := s.record(lukas, off, rated); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	row := s.row(lukas, off, tim).Row
	if len(row.Goals) != 3 || row.Goals[0].Level != veryGood || row.Goals[0].SelfLevel != practising || row.Goals[2].SelfLevel != good {
		t.Fatalf("the sheet: %v", row.Goals)
	}

	// E15: the first part is read-only, the review is open.
	if got, err = s.reflection(me, en); err != nil || !got.Recorded || got.Goals[0].TeacherLevel != veryGood || got.Goals[0].SelfLevel != practising {
		t.Fatalf("recorded: %v %v", got, err)
	}
	for name, change := range map[string]struct {
		levels  []epochsv1.GoalLevel
		answers []string
	}{
		"a rating":  {[]epochsv1.GoalLevel{good, veryGood, good}, []string{"Das Anreissen.", "Sägen.", "Schleifen."}},
		"an answer": {[]epochsv1.GoalLevel{practising, veryGood, good}, []string{"Etwas anderes.", "Sägen.", "Schleifen."}},
	} {
		if _, err := s.save(me, en, change.levels, change.answers, nil); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "reflection_locked") {
			t.Errorf("%s after the completion: %v", name, err)
		}
	}
	if got, err = s.save(me, en, []epochsv1.GoalLevel{practising, veryGood, good}, []string{"Das Anreissen.", "Sägen.", "Schleifen."},
		&epochsv1.ReflectionReview{EstimateRight: yes, PreparationGood: no, Next: " Früher anfangen. "}); err != nil ||
		got.Review.EstimateRight != yes || got.Review.PreparationGood != no || got.Review.Next != "Früher anfangen." {
		t.Fatalf("review: %v %v", got, err)
	}
}

// A goal the module lost after the student rated it: the sheet copies fewer goals, and the review is still saved (the page sends the
// ratings of the goals it shows).
func TestSelfReflectionReviewAfterAGoalWasRemoved(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.setGoals("Sägen", "Schleifen", "Planen")
	s.at(2026, 12, 14)
	en, me := s.enrolment(tim, off), s.studentCtx(tim)
	if _, err := s.save(me, en, []epochsv1.GoalLevel{good, veryGood, practising}, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	s.setGoals("Sägen", "Schleifen")
	if out, err := s.record(s.user("Lukas", "Meier"), off, sheet(tim, done)); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	got, err := s.save(me, en, []epochsv1.GoalLevel{good, veryGood}, []string{"a"}, &epochsv1.ReflectionReview{EstimateRight: yes, Next: "Mehr üben."})
	if err != nil || len(got.Goals) != 2 || got.Review.EstimateRight != yes || got.Review.Next != "Mehr üben." {
		t.Fatalf("review after the goal was removed: %v %v", got, err)
	}
	// The first part stays locked for the goals that are left.
	if _, err := s.save(me, en, []epochsv1.GoalLevel{practising, veryGood}, []string{"a"}, nil); code(err) != codes.FailedPrecondition {
		t.Errorf("changing a rating: %v", err)
	}
}

// UJ-15.E12: a module without learning goals has only the questions.
func TestSelfReflectionWithoutGoals(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.at(2026, 12, 14)
	en, me := s.enrolment(tim, off), s.studentCtx(tim)
	if got, err := s.save(me, en, nil, []string{"a", "b", "c"}, nil); err != nil || len(got.Goals) != 0 || got.Answers[2] != "c" {
		t.Fatalf("no goals: %v %v", got, err)
	}
	if _, err := s.save(me, en, []epochsv1.GoalLevel{good}, nil, nil); code(err) != codes.InvalidArgument {
		t.Errorf("a rating without a goal: %v", err)
	}
}

// The input: too many answers, an answer or review text that is too long, a value outside the levels, a malformed ID, no key.
func TestSelfReflectionInput(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.setGoals("Sägen")
	s.at(2026, 12, 14)
	en, me := s.enrolment(tim, off), s.studentCtx(tim)
	long := strings.Repeat("x", 501)
	for name, c := range map[string]struct {
		levels  []epochsv1.GoalLevel
		answers []string
		review  *epochsv1.ReflectionReview
	}{
		"four answers":  {nil, []string{"a", "b", "c", "d"}, nil},
		"long answer":   {nil, []string{long}, nil},
		"long next":     {nil, nil, &epochsv1.ReflectionReview{Next: long}},
		"bad level":     {[]epochsv1.GoalLevel{9}, nil, nil},
		"bad estimate":  {nil, nil, &epochsv1.ReflectionReview{EstimateRight: 7}},
		"bad prepared":  {nil, nil, &epochsv1.ReflectionReview{PreparationGood: 7}},
		"two ratings":   {[]epochsv1.GoalLevel{good, good}, nil, nil},
		"max answer ok": {nil, []string{strings.Repeat("y", 500)}, nil},
	} {
		_, err := s.save(me, en, c.levels, c.answers, c.review)
		if (name == "max answer ok") != (err == nil) || err != nil && code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.SaveSelfReflection(me, &epochsv1.SaveSelfReflectionRequest{EnrolmentId: en}); code(err) != codes.InvalidArgument {
		t.Errorf("no key: %v", err)
	}
	if _, err := s.svc.SaveSelfReflection(me, &epochsv1.SaveSelfReflectionRequest{IdempotencyKey: key(), EnrolmentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad enrolment: %v", err)
	}
	if _, err := s.svc.GetSelfReflection(me, &epochsv1.GetSelfReflectionRequest{EnrolmentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad enrolment read: %v", err)
	}
	if _, err := s.svc.GetSelfReflection(context.Background(), &epochsv1.GetSelfReflectionRequest{EnrolmentId: en}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SaveSelfReflection(context.Background(), &epochsv1.SaveSelfReflectionRequest{EnrolmentId: en}); code(err) != codes.Unauthenticated {
		t.Errorf("no session save: %v", err)
	}
}

// UJ-15.E16 and PROFILES §3: the student, a guardian with custody or academic view, every teacher and the school admin read; only the
// student and a guardian of a child without a login fill it in; another student, an information-only guardian and the secretary are
// denied, as is an enrolment that does not exist.
func TestSelfReflectionRights(t *testing.T) {
	s := newSite(t)
	tim, ben, lara := s.student("Tim", "Aebi"), s.student("Ben", "Kaufmann"), s.student("Lara", "Wenger")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim, ben, lara)
	s.at(2026, 12, 14)
	timEn, benEn := s.enrolment(tim, off), s.enrolment(ben, off)
	timG, benG := s.guardians(tim, true), s.guardians(ben, true)
	if len(timG) != 2 || len(benG) != 2 {
		t.Fatalf("guardians: %v %v", timG, benG)
	}
	if _, err := s.save(s.studentCtx(tim), timEn, []epochsv1.GoalLevel{}, []string{"Meins."}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(s.as(benG[0]), benEn, nil, []string{"Von der Mutter."}, nil); err != nil {
		t.Fatalf("a guardian of a child without a login fills it in: %v", err)
	}
	coach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, tim))
	reads := map[string]context.Context{
		"Tim": s.studentCtx(tim), "her guardian": s.as(timG[0]), "a teacher": s.user("Simon", "Hunziker"), "her coach": coach, "the school admin": s.staff(authz.RoleSchoolAdmin),
	}
	for name, ctx := range reads {
		got, err := s.reflection(ctx, timEn)
		if err != nil || got.Answers[0] != "Meins." {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
		if edit := name == "Tim"; got != nil && got.CanEdit != edit {
			t.Errorf("%s: can_edit %v", name, got.CanEdit)
		}
	}
	// Writing: only Tim, and nobody for Tim, who has a login.
	for name, ctx := range map[string]context.Context{"her guardian": s.as(timG[0]), "a teacher": s.user("Simon", "Hunziker"), "her coach": coach, "the school admin": s.staff(authz.RoleSchoolAdmin)} {
		if _, err := s.save(ctx, timEn, nil, []string{"Fremd."}, nil); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	denies := map[string]context.Context{
		"another student": s.studentCtx(lara), "the information-only guardian": s.as(timG[1]), "a guardian of another child": s.as(benG[0]), "the secretary": s.staff(authz.RoleSecretary),
	}
	for name, ctx := range denies {
		if _, err := s.reflection(ctx, timEn); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
		if _, err := s.save(ctx, timEn, nil, []string{"Fremd."}, nil); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	if _, err := s.reflection(s.as(benG[1]), benEn); code(err) != codes.PermissionDenied {
		t.Errorf("Ben's information-only guardian reads: %v", err)
	}
	// An enrolment that does not exist: NOT_FOUND for a teacher, PERMISSION_DENIED for a student (the answer does not tell).
	gone := key()
	if _, err := s.reflection(reads["a teacher"], gone); code(err) != codes.NotFound {
		t.Errorf("a teacher, unknown: %v", err)
	}
	if _, err := s.reflection(reads["Tim"], gone); code(err) != codes.PermissionDenied {
		t.Errorf("a student, unknown: %v", err)
	}
	if _, err := s.save(reads["Tim"], gone, nil, nil, nil); code(err) != codes.PermissionDenied {
		t.Errorf("a student saves, unknown: %v", err)
	}
	if got := s.count(`SELECT count(*) FROM self_reflections`); got != "2" {
		t.Errorf("rows: %s, want 2", got)
	}
}

// UJ-15.S20, UJ-02.S7: the tiles of an epoch and of the school year, a module that is not completed counts as enrolled only, an approved
// self module counts, a module without WS is listed and not counted, and only the student and her guardians read.
func TestGetMyCompletions(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	holz := s.offering("Holzwerkstatt III", 4, 1, 2, tim, lara)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	me := s.studentCtx(tim)
	mine := func(ctx context.Context, student string) (*epochsv1.GetMyCompletionsResponse, error) {
		return s.svc.GetMyCompletions(ctx, &epochsv1.GetMyCompletionsRequest{StudentId: student})
	}
	got, err := mine(me, "")
	if err != nil || got.FirstName != "Tim" || len(got.Epochs) != 2 || got.Epochs[1].Epoch.Number != 2 {
		t.Fatalf("open: %v %v", got, err)
	}
	e2 := got.Epochs[1]
	if len(e2.Rows) != 1 || e2.Rows[0].Status != 0 || e2.Rows[0].EnrolmentId == "" || e2.Totals.CompletedTenths != 0 || e2.Totals.EnrolledTenths != e2.Rows[0].WorkloadTenths ||
		len(got.Epochs[0].Rows) != 0 || got.Year.EnrolledTenths != e2.Totals.EnrolledTenths {
		t.Fatalf("open tiles: %v", got)
	}
	ws := e2.Rows[0].WorkloadTenths
	if ws == 0 || e2.Totals.Modules != 1 {
		t.Fatalf("workload: %v", e2.Totals)
	}
	// A module that does not count stays in the list with its sheet and is in no tile (slice 2G.6, UJ-14.E15).
	mark := func(excluded bool) {
		t.Helper()
		if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET excluded_from_evaluation = $1 WHERE title = 'Holzwerkstatt III'`, excluded); err != nil {
			t.Fatal(err)
		}
	}
	mark(true)
	if marked, err := mine(me, ""); err != nil || len(marked.Epochs[1].Rows) != 1 || !marked.Epochs[1].Rows[0].Excluded || marked.Epochs[1].Totals.Modules != 0 ||
		marked.Epochs[1].Totals.EnrolledTenths != 0 || marked.Epochs[1].WithSheet != 1 || marked.Epochs[1].Open != 1 {
		t.Fatalf("a module that does not count: %v %v", marked, err)
	}
	mark(false)
	self := s.selfModule(tim, "APPROVED")
	if _, err := s.svc.RecordSelfModuleCompletion(s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, tim)),
		&epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: self, Status: done, Comment: "Läuft."}); err != nil {
		t.Fatal(err)
	}
	s.selfModule(tim, "PROPOSED")
	// Nicht abgeschlossen with percents and a comment: listed with them, enrolled and not completed.
	nope := entry(tim, not, "Drei Aufträge fehlen.", pct(45), pct(60))
	if _, err := s.record(lukas, holz, nope, entry(lara, done, "", nil, nil)); err != nil {
		t.Fatal(err)
	}
	got, err = mine(me, tim)
	if err != nil {
		t.Fatal(err)
	}
	e2 = got.Epochs[1]
	if len(e2.Rows) != 2 || e2.Rows[0].Status != not || *e2.Rows[0].TestsPercent != 45 || *e2.Rows[0].AssignmentsPercent != 60 || e2.Rows[0].Comment != "Drei Aufträge fehlen." ||
		e2.Rows[1].SelfModuleId != self || e2.Rows[1].Status != done || e2.Rows[1].WorkloadTenths != 15 {
		t.Fatalf("rows: %v", e2.Rows)
	}
	if e2.Totals.Modules != 2 || e2.Totals.CompletedModules != 1 || e2.Totals.EnrolledTenths != ws+15 || e2.Totals.CompletedTenths != 15 {
		t.Fatalf("tiles: %v", e2.Totals)
	}
	if y := got.Year; y.Modules != 2 || y.CompletedTenths != 15 || y.EnrolledTenths != ws+15 {
		t.Fatalf("year: %v", y)
	}
	// An upgrade that completes the module shows its date; the module counts as completed.
	retake := entry(tim, upgrade, "", pct(40), nil)
	retake.AssessedOn, retake.Upgrades = day(2026, 12, 14), []*epochsv1.Upgrade{{On: day(2026, 12, 17), Percent: pct(70)}}
	if out, err := s.record(lukas, holz, retake); err != nil || out.Saved != 1 {
		t.Fatalf("retake: %v %v", out, err)
	}
	if got, err = mine(me, ""); err != nil || got.Epochs[1].Rows[0].Upgrades[0].On.Day != 17 || got.Epochs[1].Rows[0].Status != upgrade || got.Epochs[1].Totals.CompletedTenths != ws+15 {
		t.Fatalf("retake rows: %v %v", got, err)
	}
	// *Besucht* counts as completed, *LK oder Produkt fehlt* and *Bitte abmelden* do not (the latter is not shown to the family).
	for st, completed := range map[epochsv1.CompletionStatus]bool{visited: true, missing: false, removal: false} {
		if _, err := s.record(lukas, holz, entry(tim, st, "Nicht für die Familie", nil, nil)); err != nil {
			t.Fatal(err)
		}
		got, err := mine(me, "")
		if err != nil {
			t.Fatal(err)
		}
		row := got.Epochs[1].Rows[0]
		shown := st
		if st == removal {
			shown = epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED
		}
		if row.Status != shown || (got.Epochs[1].Totals.CompletedTenths == ws+15) != completed || (st == removal && row.Comment != "") {
			t.Errorf("%v: %v %v", st, row, got.Epochs[1].Totals)
		}
	}
	if _, err := s.record(lukas, holz, retake); err != nil {
		t.Fatal(err)
	}
	got, _ = mine(me, "")
	if got.Epochs[1].Rows[0].Teachers != "Lukas Meier" {
		t.Errorf("teachers: %q", got.Epochs[1].Rows[0].Teachers)
	}

	// Rights: his guardian with custody reads, the information-only one, another student, a teacher and the secretary do not.
	g := s.guardians(tim, true)
	if got, err := mine(s.as(g[0]), tim); err != nil || got.StudentId != tim {
		t.Errorf("his guardian: %v %v", got, err)
	}
	for name, ctx := range map[string]context.Context{
		"the information-only guardian": s.as(g[1]), "another student": s.studentCtx(lara), "a teacher": lukas, "the secretary": s.staff(authz.RoleSecretary),
	} {
		if _, err := mine(ctx, tim); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := mine(lukas, ""); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher without a student record: %v", err)
	}
	if _, err := mine(me, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("bad student: %v", err)
	}
	if _, err := mine(context.Background(), ""); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// Before the epoch started, only the earlier epoch shows.
	s.at(2026, 10, 6)
	if got, err = mine(me, ""); err != nil || len(got.Epochs) != 1 {
		t.Errorf("before epoch 2: %v %v", got, err)
	}
}

// Every read of the three calls reports a failing database as INTERNAL and swallows nothing.
func TestSelfReflectionFailures(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.at(2026, 12, 14)
	en := s.enrolment(tim, off)
	s.guardians(tim, true)
	me := s.studentCtx(tim)
	g := s.as(s.guardians(tim, false)[0])
	lukas := s.user("Lukas", "Meier")
	if _, err := s.save(me, en, nil, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		call func(ctx context.Context) error
		who  []context.Context
	}{
		"GetSelfReflection": {func(ctx context.Context) error { _, err := s.reflection(ctx, en); return err }, []context.Context{me, g, lukas}},
		"GetMyCompletions": {func(ctx context.Context) error {
			_, err := s.svc.GetMyCompletions(ctx, &epochsv1.GetMyCompletionsRequest{StudentId: tim})
			return err
		}, []context.Context{me, g}},
	} {
		call := c.call
		for _, who := range c.who {
			passed := false
			for n := 1; n < 40 && !passed; n++ {
				restore := s.svc.FailAt(n)
				err := call(who)
				restore()
				switch {
				case err == nil:
					passed = true
				case code(err) != codes.Internal && code(err) != codes.PermissionDenied:
					t.Fatalf("%s, call %d: %v", name, n, err)
				}
			}
			if !passed {
				t.Errorf("%s never passed", name)
			}
		}
	}
}
