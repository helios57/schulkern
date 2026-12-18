package completions_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The individual learning goals of one participant (slice 2F.5; REQ-CUST-ACAD-031; UJ-16.S28, E15 to E19) against a clone of the fixtures.
// Lukas Meier teaches Holzwerkstatt III and coaches Tim Aebi (a login, two guardians, the second one information only); Ben Kaufmann has
// no login and another coach.

func (s *site) setIndividual(ctx context.Context, enrolment string, goals ...string) (*epochsv1.CompletionRow, error) {
	r, err := s.svc.SetIndividualGoals(ctx, &epochsv1.SetIndividualGoalsRequest{IdempotencyKey: key(), EnrolmentId: enrolment, Goals: goals})
	return r.GetRow(), err
}

func (s *site) toModule(ctx context.Context, enrolment string) (*epochsv1.CompletionRow, error) {
	r, err := s.svc.SetIndividualGoals(ctx, &epochsv1.SetIndividualGoalsRequest{IdempotencyKey: key(), EnrolmentId: enrolment, ToModule: true})
	return r.GetRow(), err
}

// total is the number of all notices; a test compares it with the number before the call, whatever kind they are.
func (s *site) total() int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications`).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func texts(goals []*epochsv1.GoalRating) []string {
	var out []string
	for _, g := range goals {
		out = append(out, g.Text)
	}
	return out
}

func reflectionTexts(goals []*epochsv1.ReflectionGoal) []string {
	var out []string
	for _, g := range goals {
		out = append(out, g.Text)
	}
	return out
}

// told is who got a notice of a kind about a student: one count per account.
func (s *site) told(kind, student string, users ...string) []string {
	s.t.Helper()
	var out []string
	for _, u := range users {
		out = append(out, s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid`, kind, u, student))
	}
	return out
}

// UJ-16.S28, UJ-16.E17, UJ-16.E18, UJ-16.E19: the goals of one participant, the ratings of unchanged goals kept and the reworded one
// asked for again, the other participant and later module edits, the reset by the school admin, and who is told exactly once.
func TestIndividualGoals(t *testing.T) {
	s := newSite(t)
	tim, ben := s.student("Tim", "Aebi"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim, ben)
	s.setGoals("Sägen", "Schleifen", "Planen")
	s.at(2026, 12, 7)
	lukas, admin := s.user("Lukas", "Meier"), s.staff(authz.RoleSchoolAdmin)
	enTim, enBen := s.enrolment(tim, off), s.enrolment(ben, off)
	me := s.studentCtx(tim)
	timUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, tim)
	timG, benG := s.guardians(tim, true), s.guardians(ben, true)
	lukasID := s.userID("Lukas", "Meier")
	benCoach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, ben)
	if benCoach == lukasID {
		t.Fatalf("Ben's coach must not be Lukas: %s", benCoach)
	}
	if _, err := s.save(me, enTim, []epochsv1.GoalLevel{good, veryGood, practising}, []string{"Das Anreissen."}, nil); err != nil {
		t.Fatal(err)
	}
	events := func() string {
		return s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.ReflectionEventType)
	}
	eventsBefore, base := events(), s.total()

	// S28: the first goal stays, the second is reworded, the third is removed.
	row, err := s.setIndividual(lukas, enTim, " Sägen ", "", "Anreissen mit der Schablone")
	if err != nil || !row.Individual || !row.GoalsOpen || row.EnrolmentId != enTim || !slices.Equal(texts(row.Goals), []string{"Sägen", "Anreissen mit der Schablone"}) {
		t.Fatalf("set: %v %v", row, err)
	}
	got, err := s.reflection(me, enTim)
	if err != nil || !got.Individual || !slices.Equal(reflectionTexts(got.Goals), []string{"Sägen", "Anreissen mit der Schablone"}) {
		t.Fatalf("her self-reflection: %v %v", got, err)
	}
	if got.Goals[0].SelfLevel != good || got.Goals[0].Rerate || got.Goals[1].SelfLevel != unrated || !got.Goals[1].Rerate {
		t.Fatalf("a kept rating, the reworded goal asked for again: %v", got.Goals)
	}
	// Ben and the module keep the module's goals (S28).
	if r := s.row(lukas, off, ben).Row; r.Individual || !slices.Equal(texts(r.Goals), []string{"Sägen", "Schleifen", "Planen"}) {
		t.Fatalf("Ben's sheet: %v", r)
	}
	// Told exactly once: Tim, his guardian with custody; not the info-only guardian, not Lukas (the caller and Tim's coach), not Ben's people.
	if got := s.told(completions.KindGoalsSet, tim, timUser, timG[0], timG[1], lukasID); !slices.Equal(got, []string{"1", "1", "0", "0"}) {
		t.Fatalf("notices of Tim's circle: %v", got)
	}
	if n := s.total() - base; n != 2 {
		t.Fatalf("all notices: %d, want 2 (Tim and his guardian with custody)", n)
	}
	if n, want := events(), eventsBefore; n == want {
		t.Fatalf("live event of the self-reflection: %s", n)
	}

	// The same goals again change nothing and tell nobody.
	notices, ev := s.total(), events()
	if _, err := s.setIndividual(lukas, enTim, "Sägen", "Anreissen mit der Schablone"); err != nil {
		t.Fatal(err)
	}
	if s.total() != notices || events() != ev {
		t.Fatal("the same goals told someone")
	}
	// The module's own goals set for someone who has none of her own change nothing either.
	if _, err := s.setIndividual(lukas, enBen, "Sägen", "Schleifen", "Planen"); err != nil || s.total() != notices {
		t.Fatalf("the module's goals as individual ones: %v", err)
	}
	if r := s.row(lukas, off, ben).Row; r.Individual {
		t.Fatal("Ben's sheet is marked individual without a change")
	}

	// E17: a module goal is reworded: Tim keeps his two goals, Ben's open sheet shows the new one.
	s.setGoals("Sägen und Feilen", "Schleifen", "Planen")
	if r := s.row(lukas, off, tim).Row; !slices.Equal(texts(r.Goals), []string{"Sägen", "Anreissen mit der Schablone"}) {
		t.Fatalf("Tim's goals after the module edit: %v", texts(r.Goals))
	}
	if r := s.row(lukas, off, ben).Row; !slices.Equal(texts(r.Goals), []string{"Sägen und Feilen", "Schleifen", "Planen"}) {
		t.Fatalf("Ben's goals after the module edit: %v", texts(r.Goals))
	}

	// E18: the school admin resets them: the module's goals, unmarked; the rating of a goal worded the same is kept; Tim, his guardian and
	// his coach are told, not the school admin.
	s.setGoals("Sägen", "Schleifen", "Planen")
	row, err = s.toModule(admin, enTim)
	if err != nil || row.Individual || !slices.Equal(texts(row.Goals), []string{"Sägen", "Schleifen", "Planen"}) {
		t.Fatalf("reset: %v %v", row, err)
	}
	if got, err = s.reflection(me, enTim); err != nil || got.Individual || got.Goals[0].SelfLevel != good || got.Goals[1].SelfLevel != unrated || got.Goals[2].SelfLevel != unrated {
		t.Fatalf("her self-reflection after the reset: %v %v", got, err)
	}
	if got := s.told(completions.KindGoalsReset, tim, timUser, timG[0], timG[1], lukasID); !slices.Equal(got, []string{"1", "1", "0", "1"}) {
		t.Fatalf("notices of the reset: %v", got)
	}
	if n := s.total() - base; n != 5 {
		t.Fatalf("all notices: %d, want 5 (two before, three for the reset)", n)
	}
	// A reset of goals that are not individual changes nothing.
	notices = s.total()
	if _, err := s.toModule(admin, enTim); err != nil || s.total() != notices {
		t.Fatalf("a second reset: %v", err)
	}

	// E19: Lukas sets goals for Ben, whose coach is another teacher: Ben's guardian and his coach are told, Lukas is not.
	if _, err := s.setIndividual(lukas, enBen, "Sägen"); err != nil {
		t.Fatal(err)
	}
	if got := s.told(completions.KindGoalsSet, ben, benG[0], benG[1], benCoach, lukasID); !slices.Equal(got, []string{"1", "0", "1", "0"}) {
		t.Fatalf("notices about Ben: %v", got)
	}
	if n := s.total() - base; n != 7 {
		t.Fatalf("all notices: %d, want 7", n)
	}
	// His coach, who does not teach the offering, may not set them (E19); nothing changes.
	coach := s.as(benCoach)
	if _, err := s.setIndividual(coach, enBen, "Etwas anderes"); code(err) != codes.PermissionDenied {
		t.Fatalf("a coach who does not teach it: %v", err)
	}
	if r := s.row(lukas, off, ben).Row; !slices.Equal(texts(r.Goals), []string{"Sägen"}) || s.total()-base != 7 {
		t.Fatalf("after the denied call: %v", r)
	}
	// A teacher of the offering who is also the coach (Tim's) is not told of her own change; an empty list means no goals.
	if row, err = s.setIndividual(lukas, enTim); err != nil || !row.Individual || len(row.Goals) != 0 {
		t.Fatalf("no goals: %v %v", row, err)
	}
}

// UJ-16.E16: more than 15 goals and a goal of more than 200 characters are refused; nothing is saved, nobody is told.
func TestIndividualGoalsLimits(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.setGoals("Sägen")
	s.at(2026, 12, 7)
	lukas, en, base := s.user("Lukas", "Meier"), s.enrolment(tim, off), s.total()
	fifteen := make([]string, 15)
	for i := range fifteen {
		fifteen[i] = "Ziel " + string(rune('A'+i))
	}
	if _, err := s.setIndividual(lukas, en, append(slices.Clone(fifteen), "Ziel P")...); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "goals_count") {
		t.Errorf("16 goals: %v", err)
	}
	if _, err := s.setIndividual(lukas, en, append(slices.Clone(fifteen[:14]), strings.Repeat("ä", 201))...); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "goals_length") {
		t.Errorf("201 characters: %v", err)
	}
	if r := s.row(lukas, off, tim).Row; r.Individual || s.total() != base {
		t.Fatalf("a refused call saved or told: %v", r)
	}
	// 15 goals, one of 200 characters, and blank lines (which are dropped) are fine.
	if row, err := s.setIndividual(lukas, en, append(append(slices.Clone(fifteen[:14]), "", "  "), strings.Repeat("ä", 200))...); err != nil || len(row.Goals) != 15 {
		t.Fatalf("15 goals: %v %v", row, err)
	}
	if _, err := s.svc.SetIndividualGoals(lukas, &epochsv1.SetIndividualGoalsRequest{IdempotencyKey: "nope", EnrolmentId: en}); code(err) != codes.InvalidArgument {
		t.Errorf("a key that is no UUID: %v", err)
	}
	if _, err := s.svc.SetIndividualGoals(lukas, &epochsv1.SetIndividualGoalsRequest{IdempotencyKey: key(), EnrolmentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("an enrolment that is no UUID: %v", err)
	}
}

// UJ-16.E15: a teacher of another offering, a coach who does not teach, the student, her guardian and the other roles are
// PERMISSION_DENIED and change nothing; after the completion is recorded the call is refused with FAILED_PRECONDITION.
func TestIndividualGoalsDenied(t *testing.T) {
	s := newSite(t)
	tim, ben := s.student("Tim", "Aebi"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim, ben)
	s.setGoals("Sägen", "Schleifen")
	s.at(2026, 12, 15)
	lukas, en, base := s.user("Lukas", "Meier"), s.enrolment(tim, off), s.total()
	g := s.guardians(tim, false)
	for name, ctx := range map[string]context.Context{
		"a teacher of another offering": s.user("Simon", "Hunziker"),
		"the student":                   s.studentCtx(tim),
		"her guardian":                  s.as(g[0]),
		"the secretary":                 s.staff(authz.RoleSecretary),
	} {
		if _, err := s.setIndividual(ctx, en, "Fremd"); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := s.toModule(ctx, en); code(err) != codes.PermissionDenied {
			t.Errorf("%s, to the module's: %v", name, err)
		}
	}
	// An enrolment that does not exist: NOT_FOUND for a teacher, PERMISSION_DENIED for the rest, so the answer tells nothing.
	missing := key()
	if _, err := s.setIndividual(lukas, missing, "x"); code(err) != codes.NotFound {
		t.Errorf("a teacher, no such enrolment: %v", err)
	}
	if _, err := s.setIndividual(s.studentCtx(tim), missing, "x"); code(err) != codes.PermissionDenied {
		t.Errorf("a student, no such enrolment: %v", err)
	}
	if r := s.row(lukas, off, tim).Row; r.Individual || s.total() != base {
		t.Fatalf("a denied call changed something: %v", r)
	}

	// The completion is recorded: the sheet keeps the goals as rated.
	if _, err := s.setIndividual(lukas, en, "Sägen"); err != nil {
		t.Fatal(err)
	}
	rated := sheet(tim, done)
	rated.GoalLevels = []epochsv1.GoalLevel{veryGood}
	if out, err := s.record(lukas, off, "", rated); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	notices := s.total()
	for name, call := range map[string]func() error{
		"set":   func() error { _, err := s.setIndividual(lukas, en, "Anders"); return err },
		"reset": func() error { _, err := s.toModule(s.staff(authz.RoleSchoolAdmin), en); return err },
	} {
		if err := call(); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "completion_recorded") {
			t.Errorf("%s after the completion: %v", name, err)
		}
	}
	if r := s.row(lukas, off, tim).Row; !slices.Equal(texts(r.Goals), []string{"Sägen"}) || r.Goals[0].Level != veryGood || r.GoalsOpen || s.total() != notices {
		t.Fatalf("the recorded sheet changed: %v", r)
	}
}

// A completion recorded for a participant with individual goals copies her goals, not the module's.
func TestIndividualGoalsOnTheSheet(t *testing.T) {
	s := newSite(t)
	tim, ben := s.student("Tim", "Aebi"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim, ben)
	s.setGoals("Sägen", "Schleifen", "Planen")
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	if _, err := s.setIndividual(lukas, s.enrolment(tim, off), "Eigenes Ziel", "Sägen"); err != nil {
		t.Fatal(err)
	}
	a, b := sheet(tim, done), sheet(ben, done)
	a.GoalLevels = []epochsv1.GoalLevel{good, veryGood}
	b.GoalLevels = []epochsv1.GoalLevel{practise, good, veryGood}
	if out, err := s.record(lukas, off, "", a, b); err != nil || out.Saved != 2 {
		t.Fatalf("record: %v %v", out, err)
	}
	rt, rb := s.row(lukas, off, tim).Row, s.row(lukas, off, ben).Row
	if !rt.Individual || !slices.Equal(texts(rt.Goals), []string{"Eigenes Ziel", "Sägen"}) || rt.Goals[1].Level != veryGood {
		t.Errorf("Tim's sheet: %v", rt)
	}
	if rb.Individual || !slices.Equal(texts(rb.Goals), []string{"Sägen", "Schleifen", "Planen"}) || rb.Goals[2].Level != veryGood {
		t.Errorf("Ben's sheet: %v", rb)
	}
	// More ratings than her goals are a field error.
	c := sheet(tim, done)
	c.GoalLevels = []epochsv1.GoalLevel{good, good, good}
	if out, err := s.record(lukas, off, "", c); err != nil || len(out.Errors) != 1 || out.Errors[0].Field != "goal_levels" {
		t.Errorf("three ratings for two goals: %v %v", out, err)
	}
}

// Concurrent writes of the same participant share the locks of RecordCompletions and SaveSelfReflection: the call waits for a
// completion that commits first and is then refused, and it carries the rating that a self-reflection save committed before it.
func TestIndividualGoalsWaitForTheirNeighbours(t *testing.T) {
	s := newSite(t)
	tim := s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, tim)
	s.setGoals("Sägen", "Schleifen")
	s.at(2026, 12, 15)
	lukas, me, en := s.user("Lukas", "Meier"), s.studentCtx(tim), s.enrolment(tim, off)
	ctx := context.Background()
	waiting := func() bool {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}

	// A self-reflection save holds its lock, rates the first goal and commits; the call then reads that rating.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reflection:' || $1))`, en); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.setIndividual(lukas, en, "Sägen", "Neu")
		done <- err
	}()
	testfx.Eventually(t, "the call waits for the lock of the self-reflection", waiting)
	if _, err := tx.Exec(ctx, `INSERT INTO self_reflections (enrolment_id, payload, updated_by, updated_at) VALUES ($1::uuid, $2, $3::uuid, $4)`,
		en, []byte{0x0a, 0x01, 0x02}, s.userID("Lukas", "Meier"), s.clock.Now()); err != nil { // StoredSelfReflection{levels: [GOOD]}
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, err := s.reflection(me, en); err != nil || len(got.Goals) != 2 || got.Goals[0].SelfLevel != good {
		t.Fatalf("the rating committed before the call is carried: %v %v", got, err)
	}

	// A completion holds its lock and commits; the call is refused.
	tx2, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx) //nolint:errcheck
	if _, err := tx2.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, off); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := s.setIndividual(lukas, en, "Zu spät")
		done <- err
	}()
	testfx.Eventually(t, "the call waits for the lock of the completions", waiting)
	if _, err := tx2.Exec(ctx, `INSERT INTO module_completions (enrolment_id, status, comment, recorded_by, recorded_at)
		VALUES ($1::uuid, 'COMPLETED', '', $2::uuid, $3)`, en, s.userID("Lukas", "Meier"), s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "completion_recorded") {
		t.Fatalf("a call after the completion committed: %v", err)
	}
	if r := s.row(lukas, off, tim).Row; !slices.Equal(texts(r.Goals), []string{"Sägen", "Neu"}) {
		t.Fatalf("the goals after the refused call: %v", texts(r.Goals))
	}
}

// The renderers of the two notices: the student reads "deine", a guardian and the coach the first name in the possessive.
func TestGoalRenderers(t *testing.T) {
	completions.RegisterTopics()
	r := completions.Renderers()
	view := func(sight authz.StudentSight, name string) notify.View {
		return notify.View{Student: &notify.Student{ID: "s1", FirstName: name, LastName: "Sommer", Sight: sight},
			Params: notify.Params{Before: "Holzwerkstatt II", Subject: "Lukas Meier"}}
	}
	own, guardian, coach := authz.StudentSight{Own: true}, authz.StudentSight{Guardian: true}, authz.StudentSight{}
	for _, c := range []struct {
		kind  string
		v     notify.View
		l     i18n.Locale
		want  string
		route string
	}{
		{completions.KindGoalsSet, view(own, "Yara"), i18n.DeCH, "Lukas Meier hat deine Lernziele in «Holzwerkstatt II» angepasst.", "/plan"},
		{completions.KindGoalsSet, view(guardian, "Yara"), i18n.DeCH, "Lukas Meier hat Yaras Lernziele in «Holzwerkstatt II» angepasst.", "/plan"},
		{completions.KindGoalsSet, view(coach, "Max"), i18n.DeCH, "Lukas Meier hat Max' Lernziele in «Holzwerkstatt II» angepasst.", "/coachees?student=s1"},
		{completions.KindGoalsReset, view(coach, "Yara"), i18n.En, "Lukas Meier reset Yara's learning goals in “Holzwerkstatt II” to the module's goals.", "/coachees?student=s1"},
		{completions.KindGoalsReset, view(own, "Yara"), i18n.DeCH, "Lukas Meier hat deine Lernziele in «Holzwerkstatt II» auf die Modulziele zurückgesetzt.", "/plan"},
		{completions.KindGoalsSet, view(guardian, "Anna"), i18n.FrCH, "Lukas Meier a adapté les objectifs d'apprentissage de l'élève Anna dans « Holzwerkstatt II ».", "/plan"},
	} {
		got := r[c.kind].Render(c.l, c.v)
		if got.What != c.want || got.Link != c.route {
			t.Errorf("%s %s: %+v, want %q", c.kind, c.l, got, c.want)
		}
	}
	if got := r[completions.KindGoalsSet].Render(i18n.DeCH, notify.View{}); got.What != "" {
		t.Errorf("no student: %+v", got)
	}
}
