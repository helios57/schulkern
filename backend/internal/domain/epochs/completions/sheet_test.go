package completions_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The completion sheet of slice 2F.2 (REQ-CUST-ACAD-018; UJ-16.E11) and the completion of a self module the coach records.

func day(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

const (
	veryGood = epochsv1.GoalLevel_GOAL_LEVEL_VERY_GOOD
	good     = epochsv1.GoalLevel_GOAL_LEVEL_GOOD
	practise = epochsv1.GoalLevel_GOAL_LEVEL_PRACTISING
	unrated  = epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED
)

func sheet(student string, st epochsv1.CompletionStatus) *epochsv1.CompletionEntry {
	return &epochsv1.CompletionEntry{StudentId: student, Status: st}
}

// theSheet is the sheet of one participant, with what the list says beside it.
type theSheet struct {
	*epochsv1.GetCompletionsResponse
	Row *epochsv1.CompletionRow
}

func (s *site) row(ctx context.Context, off, student string) theSheet {
	s.t.Helper()
	got, err := s.svc.GetCompletions(ctx, &epochsv1.GetCompletionsRequest{OfferingId: off})
	if err != nil {
		s.t.Fatalf("sheet: %v", err)
	}
	at := slices.IndexFunc(got.Rows, func(r *epochsv1.CompletionRow) bool { return r.StudentId == student })
	if at < 0 {
		s.t.Fatalf("no sheet: %v", got)
	}
	return theSheet{got, got.Rows[at]}
}

// UJ-16.E11: an upgrade before the assessment and one outside 0-100 are field errors with their position, the other values and rows are
// saved; the sheet keeps its fields; the pass mark is shown and never enforced.
func TestCompletionSheetFields(t *testing.T) {
	s := newSite(t)
	lara, ben, tim := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	if _, err := s.pool.Exec(context.Background(), `UPDATE module_offerings SET pass_percent = 60 WHERE offering_id = $1::uuid`, off); err != nil {
		t.Fatal(err)
	}
	if got := s.row(lukas, off, lara); got.PassPercent == nil || *got.PassPercent != 60 || !got.CanRecord || got.Row.Status != 0 || got.Row.RequiredPercent != nil {
		t.Fatalf("empty sheet: %v", got)
	}

	// The full sheet of Lara: against the pass mark, with 45 % below the required 60 %, the status is still the teacher's call.
	full := sheet(lara, not)
	full.AssessedOn, full.RequiredPercent, full.TestsPercent, full.AssignmentsPercent = day(2026, 12, 15), pct(60), pct(45), pct(60)
	full.Upgrades, full.Comment = []*epochsv1.Upgrade{{On: day(2026, 12, 17), Percent: pct(70)}}, "Zweiter Versuch"
	badDate := sheet(ben, done)
	badDate.AssessedOn, badDate.Upgrades = day(2026, 12, 15), []*epochsv1.Upgrade{{On: day(2026, 12, 10)}}
	noDate := sheet(tim, done)
	noDate.Upgrades = []*epochsv1.Upgrade{{Percent: pct(70)}}
	out, err := s.record(lukas, off, full, badDate, noDate)
	if err != nil || out.Saved != 3 || len(out.Errors) != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	if e := out.Errors[0]; e.StudentId != ben || e.Field != "upgrade_on" || e.Code != "before_assessment" || e.Index != 0 {
		t.Errorf("error: %v", e)
	}
	r := s.row(lukas, off, lara).Row
	if r.Status != not || r.AssessedOn.Day != 15 || *r.RequiredPercent != 60 || *r.TestsPercent != 45 || len(r.Upgrades) != 1 || r.Upgrades[0].On.Day != 17 || *r.Upgrades[0].Percent != 70 {
		t.Fatalf("sheet: %v", r)
	}
	// Ben's status is saved, the upgrade before his assessment is not; Tim's upgrade has a percent and no date, which is fine.
	if r := s.row(lukas, off, ben).Row; r.Status != done || len(r.Upgrades) != 0 || r.AssessedOn.Day != 15 {
		t.Fatalf("ben: %v", r)
	}
	if r := s.row(lukas, off, tim).Row; r.Status != done || len(r.Upgrades) != 1 || r.Upgrades[0].On != nil || *r.Upgrades[0].Percent != 70 {
		t.Fatalf("tim: %v", r)
	}
	// A date that does not exist, a percent outside 0-100 in the new fields: the other values of the entry are saved.
	odd := sheet(ben, done)
	odd.AssessedOn, odd.RequiredPercent, odd.Comment, odd.Upgrades = day(2026, 2, 30), pct(101), "Neu", []*epochsv1.Upgrade{{Percent: pct(-1), On: day(2026, 12, 17)}}
	if out, err = s.record(lukas, off, odd); err != nil || out.Saved != 1 || len(out.Errors) != 3 {
		t.Fatalf("odd: %v %v", out, err)
	}
	if r := s.row(lukas, off, ben).Row; r.Comment != "Neu" || r.AssessedOn.Day != 15 || r.RequiredPercent != nil || len(r.Upgrades) != 0 {
		t.Fatalf("ben keeps the valid values only: %v", r)
	}
	// The same sheet again changes nothing; an upgrade on the day of the assessment is fine.
	if same, err := s.record(lukas, off, full); err != nil || same.Saved != 0 {
		t.Fatalf("same: %v %v", same, err)
	}
	day0 := sheet(ben, done)
	day0.AssessedOn, day0.Upgrades = day(2026, 12, 15), []*epochsv1.Upgrade{{On: day(2026, 12, 15)}}
	if out, err = s.record(lukas, off, day0, sheet(tim, done)); err != nil || out.Saved != 2 || len(out.Errors) != 0 {
		t.Fatalf("minimal: %v %v", out, err)
	}
	if r := s.row(lukas, off, tim).Row; len(r.Upgrades) != 0 {
		t.Fatalf("a list without upgrades takes them away: %v", r)
	}
}

// The ratings: the text of the goals is copied when the sheet is saved and a later edit of the module changes no saved sheet; a goal may
// stay unrated; a module without goals has none; more ratings than goals are a field error.
func TestCompletionSheetGoals(t *testing.T) {
	s := newSite(t)
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	setGoals := func(goals ...string) {
		if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET learning_goals = $1 WHERE title = 'Holzwerkstatt III'`, goals); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.row(lukas, off, lara).Row.Goals; len(got) != 0 {
		t.Fatalf("a module without goals: %v", got)
	}
	setGoals("Sägen", "Schleifen", "Planen")
	if got := s.row(lukas, off, lara).Row.Goals; len(got) != 3 || got[0].Text != "Sägen" || got[0].Level != unrated {
		t.Fatalf("not recorded: the module's goals, unrated: %v", got)
	}
	rated := sheet(lara, done)
	rated.GoalLevels = []epochsv1.GoalLevel{veryGood, good}
	if out, err := s.record(lukas, off, rated); err != nil || out.Saved != 1 {
		t.Fatalf("rated: %v %v", out, err)
	}
	// The module is reworded and shortened: Lara's saved sheet keeps its goals and ratings, Ben's open sheet shows the new ones.
	setGoals("Sägen und Feilen", "Planen")
	got := s.row(lukas, off, lara).Row.Goals
	if len(got) != 3 || got[0].Text != "Sägen" || got[0].Level != veryGood || got[1].Level != good || got[2].Text != "Planen" || got[2].Level != unrated {
		t.Fatalf("saved sheet: %v", got)
	}
	if got := s.row(lukas, off, ben).Row.Goals; len(got) != 2 || got[0].Text != "Sägen und Feilen" {
		t.Fatalf("open sheet: %v", got)
	}
	// A save without levels keeps the ratings; new levels replace them but keep the copied text.
	keep := sheet(lara, done)
	keep.Comment = "Gut"
	if _, err := s.record(lukas, off, keep); err != nil {
		t.Fatal(err)
	}
	if got := s.row(lukas, off, lara).Row.Goals; got[0].Level != veryGood {
		t.Fatalf("kept: %v", got)
	}
	keep.GoalLevels = []epochsv1.GoalLevel{practise, unrated, good}
	if _, err := s.record(lukas, off, keep); err != nil {
		t.Fatal(err)
	}
	if got := s.row(lukas, off, lara).Row.Goals; got[0].Text != "Sägen" || got[0].Level != practise || got[1].Level != unrated || got[2].Level != good {
		t.Fatalf("replaced: %v", got)
	}
	// Ben is saved with the new goals; four ratings for two goals are an error.
	over := sheet(ben, done)
	over.GoalLevels = []epochsv1.GoalLevel{good, good, good, good}
	if out, err := s.record(lukas, off, over); err != nil || out.Saved != 1 || len(out.Errors) != 1 || out.Errors[0].Field != "goal_levels" {
		t.Fatalf("over: %v %v", out, err)
	}
	if _, err := s.record(lukas, off, sheet(ben, not)); err != nil {
		t.Fatal(err)
	}
	setGoals("Etwas ganz anderes")
	if got := s.row(lukas, off, ben).Row.Goals; len(got) != 2 || got[0].Text != "Sägen und Feilen" {
		t.Fatalf("copied at the first save: %v", got)
	}
}

// GetCompletions: every teacher reads (read_only), the school admin records; students, guardians and the secretary are denied; a
// student who does not take part is not in it.
func TestGetCompletionsRights(t *testing.T) {
	s := newSite(t)
	lara := s.student("Lara", "Wenger")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara)
	s.at(2026, 12, 15)
	req := &epochsv1.GetCompletionsRequest{OfferingId: off}
	if got := s.row(s.user("Simon", "Hunziker"), off, lara); !got.ReadOnly || got.CanRecord {
		t.Errorf("another teacher: %v", got)
	}
	if got := s.row(s.staff(authz.RoleSchoolAdmin), off, lara); got.ReadOnly || !got.CanRecord {
		t.Errorf("admin: %v", got)
	}
	studentCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, lara))
	guardian := s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, lara))
	for name, ctx := range map[string]context.Context{"student": studentCtx, "guardian": guardian, "secretary": s.staff(authz.RoleSecretary)} {
		if _, err := s.svc.GetCompletions(ctx, req); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.GetCompletions(context.Background(), req); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	lukas := s.user("Lukas", "Meier")
	for _, c := range []struct {
		req  *epochsv1.GetCompletionsRequest
		code codes.Code
		msg  string
	}{
		{&epochsv1.GetCompletionsRequest{OfferingId: "x"}, codes.InvalidArgument, "offering_id"},
		{&epochsv1.GetCompletionsRequest{OfferingId: key()}, codes.NotFound, "offering"},
	} {
		if _, err := s.svc.GetCompletions(lukas, c.req); code(err) != c.code || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v", c.msg, err)
		}
	}
	if got := s.row(lukas, off, lara); len(got.Rows) != 1 {
		t.Errorf("somebody who does not take part: %v", got)
	}
	for n := 1; ; n++ {
		restore := s.svc.FailAt(n)
		_, err := s.svc.GetCompletions(lukas, req)
		restore()
		if err == nil {
			return
		}
		if code(err) != codes.Internal {
			t.Fatalf("call %d: %v", n, err)
		}
	}
}

// selfModule inserts an approved or proposed self module of a student in epoch 2.
func (s *site) selfModule(student, state string) string {
	s.t.Helper()
	return s.id(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, decided_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'Solar-Wetterstation', 1.5, $2, $3, $3, $3, $3 FROM epochs WHERE number = 2 RETURNING self_module_id::text`, student, state, s.clock.Now())
}

// The coach records the completion of an approved self module: it shows as recorded by her, the family and the coach of the student are
// told but not she herself, a change tells again, and everyone else is denied.
func TestSelfModuleCompletion(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	// Another module of his stays open: only the entry that completes the epoch tells anybody (package evaluation).
	s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.at(2026, 12, 15)
	sm := s.selfModule(tim, "APPROVED")
	coachID := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, tim)
	coach := s.as(coachID)
	rec := func(ctx context.Context, st epochsv1.CompletionStatus, comment string) (*epochsv1.SelfModuleCompletion, error) {
		r, err := s.svc.RecordSelfModuleCompletion(ctx, &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: sm, Status: st, Comment: comment})
		return r.GetCompletion(), err
	}
	read := func(ctx context.Context, id string) (*epochsv1.SelfModuleCompletion, error) {
		r, err := s.svc.GetSelfModuleCompletion(ctx, &epochsv1.GetSelfModuleCompletionRequest{SelfModuleId: id})
		return r.GetCompletion(), err
	}
	got, err := read(coach, sm)
	if err != nil || got.Status != 0 || !got.CanRecord || got.RecordedOn != nil {
		t.Fatalf("open: %v %v", got, err)
	}
	quiet := s.count(`SELECT count(*) FROM notifications`)
	if got, err = rec(coach, done, "  Mit Freude gebaut. "); err != nil || got.Status != done || got.Comment != "Mit Freude gebaut." || got.RecordedByName == "" || got.RecordedOn.Day != 15 {
		t.Fatalf("record: %v %v", got, err)
	}
	// Saving tells nobody: the notices of the student, her guardians and her coach stay as they were.
	if n := s.count(`SELECT count(*) FROM notifications`); n != quiet {
		t.Fatalf("notices after the first save: %s, before %s", n, quiet)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id::text = $2`, completions.EventType, sm); n != "1" {
		t.Fatalf("live events: %s", n)
	}
	if got, err = rec(coach, done, "Mit Freude gebaut."); err != nil || got.Status != done {
		t.Fatalf("same: %v %v", got, err)
	}
	if got, err = rec(coach, not, "Doch nicht."); err != nil || got.Status != not {
		t.Fatalf("change: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != quiet {
		t.Fatalf("notices after the change: %s, before %s", n, quiet)
	}
	// The school admin records too; every teacher reads read-only.
	if got, err = rec(s.staff(authz.RoleSchoolAdmin), done, ""); err != nil || got.Status != done {
		t.Fatalf("admin: %v %v", got, err)
	}
	simon := s.user("Simon", "Hunziker")
	if coachID == s.userID("Simon", "Hunziker") {
		simon = s.user("Lukas", "Meier")
	}
	if got, err = read(simon, sm); err != nil || got.CanRecord || got.Status != done {
		t.Fatalf("another teacher reads: %v %v", got, err)
	}
	if _, err = rec(simon, done, ""); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "self_module" {
		t.Errorf("another teacher records: %v", err)
	}
	studentCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, tim))
	for name, ctx := range map[string]context.Context{"student": studentCtx, "secretary": s.staff(authz.RoleSecretary)} {
		if _, err := rec(ctx, done, ""); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "permission denied" {
			t.Errorf("%s records: %v", name, err)
		}
		if _, err := read(ctx, sm); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
	}
	// A proposal that is not approved, an unknown one and bad input.
	proposed := s.selfModule(s.student("Lara", "Wenger"), "PROPOSED")
	if _, err := read(coach, proposed); code(err) != codes.NotFound {
		t.Errorf("proposed: %v", err)
	}
	long := make([]byte, 501)
	for i := range long {
		long[i] = 'x'
	}
	for name, r := range map[string]*epochsv1.RecordSelfModuleCompletionRequest{
		"self_module_id":  {IdempotencyKey: key(), SelfModuleId: "x", Status: done},
		"status":          {IdempotencyKey: key(), SelfModuleId: sm},
		"comment":         {IdempotencyKey: key(), SelfModuleId: sm, Status: done, Comment: string(long)},
		"idempotency_key": {IdempotencyKey: "x", SelfModuleId: sm, Status: done},
	} {
		if _, err := s.svc.RecordSelfModuleCompletion(coach, r); code(err) != codes.InvalidArgument || status.Convert(err).Message() != name {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := read(coach, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("read id: %v", err)
	}
	if _, err := s.svc.RecordSelfModuleCompletion(context.Background(), &epochsv1.RecordSelfModuleCompletionRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	for n := 1; ; n++ {
		restore := s.svc.FailAt(n)
		_, err := read(coach, sm)
		restore()
		if err == nil {
			break
		}
		if code(err) != codes.Internal {
			t.Fatalf("call %d: %v", n, err)
		}
	}
}

// UJ-16.S11: *Abschlüsse eintragen* on the start page lists the offerings of the teacher whose closing week has begun and that still have
// open participants, and counts down with every recording.
func TestCompletionsToRecordOnTheWeek(t *testing.T) {
	s := newSite(t)
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben)
	lukas := s.user("Lukas", "Meier")
	week := func(ctx context.Context) []*epochsv1.CompletionToRecord {
		got, err := plans.NewTeacherService(s.plans).GetTeacherWeek(ctx, &epochsv1.GetTeacherWeekRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.CompletionsToRecord
	}
	s.at(2026, 12, 11)
	if got := week(lukas); len(got) != 0 {
		t.Fatalf("before the closing week: %v", got)
	}
	s.at(2026, 12, 14)
	if got := week(lukas); len(got) != 1 || got[0].OfferingId != off || got[0].Open != 2 {
		t.Fatalf("closing week: %v", got)
	}
	if got := week(s.user("Simon", "Hunziker")); len(got) != 0 {
		t.Fatalf("not hers: %v", got)
	}
	if _, err := s.record(lukas, off, sheet(lara, done)); err != nil {
		t.Fatal(err)
	}
	if got := week(lukas); len(got) != 1 || got[0].Open != 1 {
		t.Fatalf("one recorded: %v", got)
	}
	if _, err := s.record(lukas, off, sheet(ben, not)); err != nil {
		t.Fatal(err)
	}
	if got := week(lukas); len(got) != 0 {
		t.Fatalf("all recorded: %v", got)
	}
}

// UJ-16.S21, S23 (slice 2F.7): what the student reads on the sheet *Ansehen* of GetMyCompletions: the assessment date, the percent
// against the pass mark of the offering (until the teacher sets another), the second attempt, the goals in the module's order with the
// teacher's rating (unrated stays unrated) and her own, the person who recorded it; a module without goals has none; a self module
// carries who recorded it.
func TestGetMyCompletionsSheet(t *testing.T) {
	s := newSite(t)
	tim, lara := s.student("Tim", "Aebi"), s.student("Lara", "Wenger")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim, lara)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	if _, err := s.pool.Exec(context.Background(), `UPDATE module_offerings SET pass_percent = 60 WHERE offering_id = $1::uuid`, off); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET learning_goals = '{Sägen,Schleifen,Planen}' WHERE title = 'Holzwerkstatt III'`); err != nil {
		t.Fatal(err)
	}
	rowOf := func(student string) *epochsv1.MyCompletion {
		s.t.Helper()
		got, err := s.svc.GetMyCompletions(s.studentCtx(student), &epochsv1.GetMyCompletionsRequest{})
		if err != nil || len(got.Epochs) != 2 || len(got.Epochs[1].Rows) == 0 {
			s.t.Fatalf("mine: %v %v", got, err)
		}
		return got.Epochs[1].Rows[0]
	}
	// Nothing recorded: the goals of the module, unrated; the pass mark as required; no assessment, nobody recorded.
	r := rowOf(tim)
	if len(r.Goals) != 3 || r.Goals[0].Text != "Sägen" || r.Goals[0].Level != unrated || r.RequiredPercent == nil || *r.RequiredPercent != 60 ||
		r.AssessedOn != nil || r.RecordedByName != "" || r.RecordedOn != nil {
		t.Fatalf("open: %v", r)
	}
	// Tim rates two goals himself; Lukas fills the sheet with 85 % of the pre-filled 60 % and rates two goals, the third stays open.
	en := s.enrolment(tim, off)
	if _, err := s.save(s.studentCtx(tim), en, []epochsv1.GoalLevel{good, veryGood}, nil, nil); err != nil {
		t.Fatal(err)
	}
	e := sheet(tim, done)
	e.AssessedOn, e.TestsPercent, e.AssignmentsPercent, e.Comment = day(2026, 12, 15), pct(85), pct(90), "Sauber."
	e.GoalLevels = []epochsv1.GoalLevel{veryGood, good}
	if out, err := s.record(lukas, off, e); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	r = rowOf(tim)
	if r.AssessedOn.Day != 15 || *r.TestsPercent != 85 || *r.AssignmentsPercent != 90 || *r.RequiredPercent != 60 || r.Comment != "Sauber." ||
		r.RecordedByName != "Lukas Meier" || r.RecordedOn.Day != 15 || len(r.Upgrades) != 0 {
		t.Fatalf("sheet: %v", r)
	}
	if g := r.Goals; len(g) != 3 || g[0].Level != veryGood || g[0].SelfLevel != good || g[1].Level != good || g[1].SelfLevel != veryGood ||
		g[2].Level != unrated || g[2].SelfLevel != unrated || g[2].Text != "Planen" {
		t.Fatalf("goals: %v", r.Goals)
	}
	// The pass mark is changed for Tim only: Lara keeps the offering's.
	e.RequiredPercent = pct(70)
	if _, err := s.record(lukas, off, e); err != nil {
		t.Fatal(err)
	}
	if got := *rowOf(tim).RequiredPercent; got != 70 {
		t.Errorf("required for Tim: %d", got)
	}
	if got := *rowOf(lara).RequiredPercent; got != 60 {
		t.Errorf("required for Lara: %d", got)
	}
	// A self module: who recorded it, no goals.
	self := s.selfModule(tim, "APPROVED")
	coach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, tim))
	if _, err := s.svc.RecordSelfModuleCompletion(coach, &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: self, Status: done, Comment: "Läuft."}); err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.GetMyCompletions(s.studentCtx(tim), &epochsv1.GetMyCompletionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	sm := got.Epochs[1].Rows[1]
	if sm.SelfModuleId != self || sm.RecordedByName == "" || sm.RecordedOn == nil || len(sm.Goals) != 0 {
		t.Fatalf("self module: %v", sm)
	}
}
