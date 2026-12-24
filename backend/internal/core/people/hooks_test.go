package people_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The hooks of the enabled features (slice 2C.5; ADR-24): the dashboard card, the person page's plan and
// the follow-up of a coach move come from a PlanFacts a feature registers; without one nothing shows.

// call is one follow-up of a coach change.
type call struct{ students, coaches []string }

type facts struct {
	card     *corev1.EnrolmentStanding
	plan     *corev1.PlanStanding
	err      error
	moved    []string
	coach    []string
	called   int
	calls    []call
	actor    string
	levelFor string
	circle   []string
}

func (f *facts) Enrolment(context.Context, people.Querier, time.Time) (*corev1.EnrolmentStanding, error) {
	return f.card, f.err
}

func (f *facts) Plan(context.Context, people.Querier, time.Time, string) (*corev1.PlanStanding, error) {
	return f.plan, f.err
}

func (f *facts) CoachChanged(_ context.Context, _ people.Querier, _ time.Time, actor people.Actor, students, coaches []string) error {
	f.called++
	f.moved, f.coach = students, coaches
	f.actor = actor.UserID
	f.calls = append(f.calls, call{students, coaches})
	return f.err
}

func (f *facts) LevelChanged(_ context.Context, _ people.Querier, _ time.Time, student string, circle []string) error {
	f.levelFor, f.circle = student, circle
	return f.err
}

func (f *facts) CoachShown(context.Context, people.Querier, time.Time, []string, []string) error {
	return f.err
}

// OwnGridEnrolments: two enrolments, of which one lies in the grid of the level of her grade only.
func (f *facts) OwnGridEnrolments(ctx context.Context, tx people.Querier, _ time.Time, student string) ([]string, error) {
	var byHand bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_levels WHERE student_id = $1::uuid)`, student).Scan(&byHand); err != nil || byHand {
		return []string{"both"}, err
	}
	return []string{"both", "grade"}, f.err
}

// UJ-17.S26 UJ-17.S52 UJ-17.S53
func TestHooks(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	lara := s.student("Lara", "Wenger")
	petra := s.user("Petra", "Lang")

	// Without a feature the dashboard and the person page show nothing of it.
	if d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); err != nil || d.Enrolment != nil {
		t.Fatalf("no feature: %v %v", d, err)
	}
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); err != nil || got.Plan != nil {
		t.Fatalf("no feature: %v %v", got, err)
	}

	f := &facts{card: &corev1.EnrolmentStanding{EpochNumber: 2, Students: 55}, plan: &corev1.PlanStanding{EpochNumber: 2, TargetMinTenths: 220, TargetMaxTenths: 240}}
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	if d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); err != nil || d.Enrolment.GetEpochNumber() != 2 || d.Enrolment.GetStudents() != 55 {
		t.Fatalf("the card: %v %v", d, err)
	}
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); err != nil || got.Plan.GetTargetMaxTenths() != 240 {
		t.Fatalf("the plan: %v %v", got, err)
	}
	// A guardian's or staff person page has no plan.
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: s.user("Lukas", "Meier")}); err != nil || got.Plan != nil {
		t.Fatalf("a teacher: %v %v", got, err)
	}

	// A coach move tells the features inside its transaction; a feature's error rolls it back.
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(60), StudentIds: []string{lara}, CoachUserId: petra}); err != nil {
		t.Fatal(err)
	}
	if f.called != 1 || len(f.moved) != 1 || f.moved[0] != lara || len(f.coach) != 2 {
		t.Fatalf("the follow-up: %+v", f)
	}
	f.err = errors.New("boom")
	if _, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); code(err) != 13 {
		t.Fatalf("a failing feature: %v", err)
	}
	if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); code(err) != 13 {
		t.Fatalf("a failing feature: %v", err)
	}
	lukas := s.user("Lukas", "Meier")
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(61), StudentIds: []string{lara}, CoachUserId: lukas}); err == nil {
		t.Fatal("a failing feature rolls the move back")
	}
	if got := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, lara); got != petra {
		t.Fatalf("the coach is unchanged: %v", got)
	}
}

// A move of students with different old coaches tells the features the old coach of each: nobody is taken from a coach another moved
// student had.
func TestHooks_aMoveNamesTheOldCoachOfEach(t *testing.T) {
	s := newSite(t)
	f := &facts{}
	hooks := &people.Hooks{}
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	lara, sofia := s.student("Lara", "Wenger"), s.student("Sofia", "Berisha")
	lukas, simon, petra := s.user("Lukas", "Meier"), s.user("Simon", "Hunziker"), s.user("Petra", "Lang")
	if _, err := s.svc.MoveCoachees(s.as("UP-09"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(62), StudentIds: []string{lara, sofia}, CoachUserId: petra}); err != nil {
		t.Fatal(err)
	}
	if karin, _ := session.PrincipalFrom(s.as("UP-09")); f.actor != karin.UserID {
		t.Errorf("the actor of the move: %q", f.actor)
	}
	want := map[string][]string{lara: {lukas, petra}, sofia: {simon, petra}}
	if len(f.calls) != 2 {
		t.Fatalf("%d calls: %v", len(f.calls), f.calls)
	}
	for _, c := range f.calls {
		if len(c.students) != 1 || !reflect.DeepEqual(c.coaches, want[c.students[0]]) {
			t.Errorf("the call %v", c)
		}
	}
}

// The roster sync compares the coaches before and after its writes: a student with another coach is told to the features once, one
// who keeps hers and a new one are not; without a feature nothing is read. Every failed statement reaches the caller.
func TestHooks_coachesChanged(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	now := s.clock.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	lara, sofia := s.student("Lara", "Wenger"), s.student("Sofia", "Berisha")
	lukas, simon, petra := s.user("Lukas", "Meier"), s.user("Simon", "Hunziker"), s.user("Petra", "Lang")
	before, err := people.CoachesOf(bg, s.pool, today)
	if err != nil || before[lara] != lukas || before[sofia] != simon {
		t.Fatalf("before: Lara %q, Sofia %q, %v", before[lara], before[sofia], err)
	}
	f := &facts{}
	hooks := &people.Hooks{}
	hooks.AddPlans(f)
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || len(f.calls) != 0 {
		t.Fatalf("nothing changed: %v %v", f.calls, err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, petra); err != nil {
		t.Fatal(err)
	}
	// Sofia is new since the first read.
	delete(before, sofia)
	if err := (&people.Hooks{}).CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil {
		t.Fatalf("no feature: %v", err)
	}
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || !reflect.DeepEqual(f.calls, []call{{[]string{lara}, []string{lukas, petra}}}) {
		t.Fatalf("Lara's change: %v %v", f.calls, err)
	}
	// Another class teacher, or none, changes the coach of who has no own one.
	class := s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, sofia)
	if _, err := s.pool.Exec(bg, `UPDATE student_enrollments SET coach_user_id = CASE WHEN student_id = $1::uuid THEN NULL ELSE $2::uuid END WHERE class_id = $3::uuid`, sofia, petra, class); err != nil {
		t.Fatal(err)
	}
	if before, err = people.CoachesOf(bg, s.pool, today); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = $1::uuid`, class); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || !reflect.DeepEqual(f.calls, []call{{[]string{sofia}, []string{before[sofia]}}}) {
		t.Fatalf("no class teacher: %v %v", f.calls, err)
	}
	f.err = errors.New("boom")
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err == nil {
		t.Error("a failing feature is swallowed")
	}
	f.err = nil
	everyContactStatementFails(t, "CoachesChanged", s.pool, func(tx *contactFailing) error {
		old, err := people.CoachesOf(bg, tx, today)
		if err != nil {
			return err
		}
		if err := people.LockStudents(bg, tx, []string{lara, sofia}); err != nil {
			return err
		}
		return hooks.CoachesChanged(bg, tx, now, today, people.Actor{UserID: petra}, old)
	})
}

// observer hears of the numbers of a guardian and of the people.
type observer struct {
	heard []string
	of    [][]string
	err   error
}

func (o *observer) PhonesChanged(_ context.Context, _ pgx.Tx, _ time.Time, guardian string) error {
	o.heard = append(o.heard, guardian)
	return o.err
}

func (o *observer) PeopleChanged(_ context.Context, _ pgx.Tx, _ time.Time, ids ...string) error {
	o.of = append(o.of, ids)
	return o.err
}

type taught struct{ err error }

func (x taught) TaughtGroups(context.Context, people.Querier, time.Time, string) ([]people.TaughtGroup, error) {
	return []people.TaughtGroup{{ID: "a", Name: "Chor"}}, x.err
}

func (x taught) Teaching(context.Context, people.Querier, time.Time, string, string) ([]people.Teaches, error) {
	return []people.Teaches{{Teacher: "t", Student: "s"}}, x.err
}

func (x taught) Duties(context.Context, people.Querier, time.Time, string) ([]people.Duty, error) {
	return []people.Duty{{Key: "hort", Name: "Hort"}}, x.err
}

// Who teaches whom and who is on duty, of all features together; nobody without one, and the error of one is told.
func TestHooks_teachingAndDuties(t *testing.T) {
	ctx := context.Background()
	var none *people.Hooks
	pairs, err := none.Teaching(ctx, nil, time.Time{}, "", "")
	duties, err2 := none.Duties(ctx, nil, time.Time{}, "")
	if err != nil || err2 != nil || pairs != nil || duties != nil {
		t.Errorf("without hooks: %v %v %v %v", pairs, duties, err, err2)
	}
	h := &people.Hooks{}
	for range 2 {
		h.AddTaught(taught{})
		h.AddDuties(taught{})
	}
	pairs, err = h.Teaching(ctx, nil, time.Time{}, "", "")
	duties, err2 = h.Duties(ctx, nil, time.Time{}, "")
	if err != nil || err2 != nil || len(pairs) != 2 || len(duties) != 2 || pairs[0].Teacher != "t" || duties[1].Name != "Hort" {
		t.Errorf("two features: %v %v %v %v", pairs, duties, err, err2)
	}
	broken := errors.New("broken")
	h.AddTaught(taught{err: broken})
	h.AddDuties(taught{err: broken})
	_, err = h.Teaching(ctx, nil, time.Time{}, "", "")
	if _, err2 = h.Duties(ctx, nil, time.Time{}, ""); !errors.Is(err, broken) || !errors.Is(err2, broken) {
		t.Errorf("one fails: %v %v", err, err2)
	}
}

// The groups of all features together; none without one, and the error of one is told.
func TestHooks_taught(t *testing.T) {
	var none *people.Hooks
	if got, err := none.Taught(context.Background(), nil, time.Time{}, "x"); err != nil || got != nil {
		t.Errorf("without hooks: %v %v", got, err)
	}
	h := &people.Hooks{}
	h.AddTaught(taught{})
	h.AddTaught(taught{})
	if got, err := h.Taught(context.Background(), nil, time.Time{}, "x"); err != nil || len(got) != 2 {
		t.Errorf("two features: %v %v", got, err)
	}
	h.AddTaught(taught{errors.New("down")})
	if _, err := h.Taught(context.Background(), nil, time.Time{}, "x"); err == nil {
		t.Error("an error is swallowed")
	}
}

// A feature that shows a guardian's number hears of every change of her contact, in its transaction: when the feature fails, nothing changes.
func TestHooks_contacts(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	mirjam, _ := s.guardian("mirjam@example.ch")
	o := &observer{}
	hooks := &people.Hooks{}
	hooks.AddContacts(o)
	s.svc.WithHooks(hooks)
	if _, err := s.svc.UpdateGuardianContact(ctx, mirjamContact(1, mirjam)); err != nil {
		t.Fatal(err)
	}
	if len(o.heard) != 1 || o.heard[0] != mirjam {
		t.Errorf("heard of %v", o.heard)
	}
	o.err = errors.New("down")
	other := mirjamContact(2, mirjam)
	other.Phones = nil
	if _, err := s.svc.UpdateGuardianContact(ctx, other); err == nil {
		t.Error("an error is swallowed")
	}
	o.err = nil
	if _, err := s.svc.UpdateGuardianContact(ctx, mirjamContact(3, mirjam)); err != nil || len(o.heard) != 2 {
		t.Errorf("the contact as it was changed something: %v %v", o.heard, err)
	}
}

// It hears of every change that decides who stands on a list as well: rights, links, accounts and the students themselves.
func TestHooks_people(t *testing.T) {
	s := newSite(t)
	mirjam, _ := s.guardian("mirjam@example.ch")
	leo, nora := s.student("Leo", "Keller"), s.student("Norah", "Keller")
	o := &observer{}
	hooks := &people.Hooks{}
	hooks.AddContacts(o)
	s.svc.WithHooks(hooks)
	ctx := s.as("UP-09")
	calls := []func() error{
		func() error {
			_, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(1), StudentId: leo, GuardianId: mirjam, Flags: &corev1.GuardianFlags{InfoOnly: true}})
			return err
		},
		func() error {
			_, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(2), Id: mirjam})
			return err
		},
		func() error {
			_, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(3), Id: mirjam})
			return err
		},
		func() error {
			_, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(4), StudentId: leo, GuardianId: mirjam})
			return err
		},
	}
	calls = append(calls, func() error {
		_, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(102), StudentId: leo, FirstName: "Mirjam", LastName: "Keller", Email: "mirjam@example.ch", Flags: &corev1.GuardianFlags{Custody: true}})
		return err
	}, func() error {
		req := norahUpdate(100, "Nora", map[string]string{"first_name": "Schreibweise"})
		req.Id = nora
		_, err := s.svc.UpdateStudent(ctx, req)
		return err
	}, func() error {
		_, err := s.svc.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(101), Id: nora, Field: "first_name"})
		return err
	})
	want := [][]string{{leo, mirjam}, {mirjam}, {mirjam}, {leo, mirjam}, {leo, mirjam}, {nora}, {nora}}
	for i, do := range calls {
		o.err = errors.New("down")
		if do() == nil {
			t.Errorf("call %d: an error is swallowed", i)
		}
		o.err, o.of = nil, nil
		if err := do(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if len(o.of) != 1 || !slices.Equal(o.of[0], want[i]) {
			t.Errorf("call %d heard of %v", i, o.of)
		}
	}
	var none *people.Hooks
	if err := none.PeopleChanged(context.Background(), nil, time.Time{}, leo); err != nil {
		t.Error(err)
	}
}
