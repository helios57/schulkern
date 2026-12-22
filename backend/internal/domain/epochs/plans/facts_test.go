package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// What the feature tells the people pages of core (slice 2C.5): the enrolment card, a student's plan and
// the follow-up of a coach move.

// UJ-17.S26 UJ-17.S52
func TestFacts(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	facts := plans.Facts{}
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	mirjam := s.as(s.user("mirjam@example.ch"))
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	enrolled := s.count(`SELECT count(DISTINCT student_id)::integer FROM student_enrollments WHERE active_period @> $1::date`, s.clock.Now().Format(time.DateOnly))

	// The window is open and nobody holds a plan.
	card, err := facts.Enrolment(ctx, s.pool, s.clock.Now())
	if err != nil || card == nil || card.EpochNumber != 2 || card.Phase != 1 || int(card.Students) != enrolled || int(card.WithoutPlan) != enrolled ||
		card.Confirmed != 0 || card.Submitted != 0 || card.Draft != 0 || card.EnrolmentClosesAt == "" || card.FirstDay == nil || card.ClosingLastDay == nil {
		t.Fatalf("the card: %v %v", card, err)
	}
	standing, err := facts.Plan(ctx, s.pool, s.clock.Now(), nora)
	if err != nil || standing == nil || standing.State != corev1.PlanStandingState_PLAN_STANDING_STATE_UNSPECIFIED || standing.TargetMinTenths == 0 || standing.EpochNumber != 2 {
		t.Fatalf("no plan yet: %v %v", standing, err)
	}

	// A pick is a draft, a submitted plan is submitted, a confirmed one confirmed.
	if _, err := s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: math}); err != nil {
		t.Fatal(err)
	}
	next := func(want corev1.PlanStandingState, draft, submitted, confirmed int32) {
		t.Helper()
		card, err := facts.Enrolment(ctx, s.pool, s.clock.Now())
		if err != nil || card.Draft != draft || card.Submitted != submitted || card.Confirmed != confirmed || int(card.WithoutPlan) != enrolled-1 {
			t.Fatalf("the card: %v %v", card, err)
		}
		if got, err := facts.Plan(ctx, s.pool, s.clock.Now(), leo); err != nil || got.State != want || got.TargetMaxTenths < got.TargetMinTenths {
			t.Fatalf("the plan: %v %v", got, err)
		}
	}
	next(corev1.PlanStandingState_PLAN_STANDING_STATE_DRAFT, 1, 0, 0)
	if _, err := s.svc.SubmitPlan(mirjam, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: leo}); err != nil {
		t.Fatal(err)
	}
	next(corev1.PlanStandingState_PLAN_STANDING_STATE_SUBMITTED, 0, 1, 0)
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, leo)
	next(corev1.PlanStandingState_PLAN_STANDING_STATE_CONFIRMED, 0, 0, 1)

	// The window closed, the epoch runs, its closing week: the other phases of the card.
	e, err := catalog.Get(ctx, s.pool, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`))
	if err != nil {
		t.Fatal(err)
	}
	e4, err := catalog.Get(ctx, s.pool, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 5`))
	if err != nil {
		t.Fatal(err)
	}
	_, closes := e.Window()
	for name, c := range map[string]struct {
		at      time.Time
		epoch   int32
		phase   int32
		running int32 // the epoch that runs beside the one being planned, 0 for none
		closing bool  // whether it is in its closing week
	}{
		"closed":                   {closes.Add(time.Hour), 2, 2, 1, true},
		"running":                  {e.First.AddDate(0, 0, 1).Add(12 * time.Hour), 3, 0, 2, false},
		"window of the next epoch": {e.ClosingFirst.Add(12 * time.Hour), 3, 1, 2, true},
		"closing week":             {e4.ClosingFirst.Add(12 * time.Hour), 5, 4, 0, false},
	} {
		at := time.Date(c.at.Year(), c.at.Month(), c.at.Day(), c.at.Hour(), 0, 0, 0, clock.Zurich)
		card, err := facts.Enrolment(ctx, s.pool, at)
		if err != nil || card == nil || card.EpochNumber != c.epoch || card.Phase != c.phase {
			t.Errorf("%s: %v, %v", name, card, err)
			continue
		}
		if r := card.Running; c.running == 0 && r != nil || c.running != 0 && (r == nil || r.EpochNumber != c.running || r.ClosingWeek != c.closing || r.FirstDay == nil || r.LastDay == nil) {
			t.Errorf("%s: the running epoch: %v, want %d (closing week %v)", name, r, c.running, c.closing)
		}
	}
	s.exec(`DELETE FROM module_offerings`)
	s.exec(`DELETE FROM epochs`)
	if card, err := facts.Enrolment(ctx, s.pool, s.clock.Now()); err != nil || card != nil {
		t.Fatalf("without epochs: %v %v", card, err)
	}
	if got, err := facts.Plan(ctx, s.pool, s.clock.Now(), leo); err != nil || got != nil {
		t.Fatalf("without epochs: %v %v", got, err)
	}
}

// A person page shows the plan only of a student enrolled today.
func TestFacts_notEnrolled(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	if got, err := (plans.Facts{}).Plan(context.Background(), s.pool, s.clock.Now(), leo); err != nil || got == nil {
		t.Fatalf("enrolled: %v %v", got, err)
	}
	if got, err := (plans.Facts{}).Plan(context.Background(), s.pool, s.clock.Now(), key()); err != nil || got != nil {
		t.Fatalf("not enrolled: %v %v", got, err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, leo, s.clock.Now().AddDate(0, 0, -1).Format(time.DateOnly))
	if got, err := (plans.Facts{}).Plan(context.Background(), s.pool, s.clock.Now(), leo); err != nil || got != nil {
		t.Fatalf("left the school: %v %v", got, err)
	}
}

// UJ-17.S53
func TestFacts_coachChanged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	old := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, leo)
	other := s.id(`SELECT user_id::text FROM users WHERE roles & 1 <> 0 AND user_id <> $1::uuid ORDER BY user_id LIMIT 1`, old)
	events := func() int {
		return s.count(`SELECT count(*)::integer FROM domain_events WHERE type = $1 AND entity_id = $2`, plans.PlanEventType, leo)
	}
	before := events()
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return plans.Facts{}.CoachChanged(ctx, tx, s.clock.Now(), people.Actor{}, []string{leo}, []string{old, other})
	}); err != nil || events() != before+1 {
		t.Fatalf("the lists reload: %v", err)
	}
	if err := (plans.Facts{}).CoachChanged(ctx, noExec{}, s.clock.Now(), people.Actor{}, []string{leo}, nil); err == nil {
		t.Fatal("outside a transaction")
	}
}

// noExec is a reader that cannot write an event.
type noExec struct{}

func (noExec) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }
func (noExec) QueryRow(context.Context, string, ...any) pgx.Row        { return nil }

// UJ-02.S5: the epoch being planned (catalog.Planning) is the default of the plan, the dashboard card and the
// reminder alike: between the close of the window and the first day it is the epoch being enrolled in, so the
// coaches see who has none; on its first day it runs; in the closing weeks of a running epoch the next epoch
// is the one whose window is open.
func TestEpochOfPlanAfterClose(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	e2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	e3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	epoch, closes := s.closes()
	e, err := catalog.Get(context.Background(), s.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		at   time.Time
		want string
	}{"closed": {closes.Add(time.Hour), e2}, "its first day": {e.First.Add(8 * time.Hour), e3}, "running": {e.First.AddDate(0, 0, 1).Add(8 * time.Hour), e3},
		"window of the next epoch": {e.ClosingFirst.Add(8 * time.Hour), e3}, "between the epochs": {e.Last.AddDate(0, 0, 1).Add(8 * time.Hour), e3}} {
		s.clock.Set(c.at)
		// The dashboard card and the person page look at the same epoch.
		if card, err := (plans.Facts{}).Enrolment(context.Background(), s.pool, c.at); err != nil || card == nil || card.EpochNumber != epochNumber(t, s, got(t, nora, s, c.at)) {
			t.Errorf("%s: the card names another epoch: %v %v", name, card, err)
		}
		if got, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); err != nil || got.Plan.EpochId != c.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// got is the epoch the plan of the context opens on at an instant.
func got(t *testing.T, ctx context.Context, s *site, at time.Time) string {
	t.Helper()
	s.clock.Set(at)
	r, err := s.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Plan.EpochId
}

// epochNumber is the number of an epoch.
func epochNumber(t *testing.T, s *site, id string) int32 {
	t.Helper()
	return int32(s.count(`SELECT number::integer FROM epochs WHERE epoch_id = $1::uuid`, id))
}

// When every epoch of the year is over, the last one is no epoch to plan: no card, no plan on the person page.
func TestFacts_allEpochsOver(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	nora := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	last := s.id(`SELECT epoch_id::text FROM epochs ORDER BY number DESC LIMIT 1`)
	e, err := catalog.Get(ctx, s.pool, last)
	if err != nil {
		t.Fatal(err)
	}
	at := e.Last.AddDate(0, 0, 1).Add(8 * time.Hour)
	s.clock.Set(e.Last.Add(-24 * time.Hour).Add(8 * time.Hour))
	if card, err := (plans.Facts{}).Enrolment(ctx, s.pool, s.clock.Now()); err != nil || card == nil {
		t.Fatalf("the last epoch is still running: %v %v", card, err)
	}
	s.clock.Set(at)
	if card, err := (plans.Facts{}).Enrolment(ctx, s.pool, at); err != nil || card != nil {
		t.Errorf("a finished year has no card: %v %v", card, err)
	}
	if plan, err := (plans.Facts{}).Plan(ctx, s.pool, at, nora); err != nil || plan != nil {
		t.Errorf("a finished year has no plan on the person page: %v %v", plan, err)
	}
}

// A failing read or write is an error, never a card or a silent skip.
func TestFacts_failures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	// Which table a card or a plan cannot do without.
	for table, fails := range map[string]struct{ card, plan bool }{
		"epoch_plans": {true, true}, "enrolments": {true, false}, "student_enrollments": {true, true}, "level_workload_bands": {false, true},
	} {
		if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
			t.Fatal(err)
		}
		_, errCard := plans.Facts{}.Enrolment(ctx, s.pool, s.clock.Now())
		_, errPlan := plans.Facts{}.Plan(ctx, s.pool, s.clock.Now(), leo)
		if (errCard != nil) != fails.card || (errPlan != nil) != fails.plan {
			t.Errorf("without %s: card %v, plan %v", table, errCard, errPlan)
		}
		if _, err := s.pool.Exec(ctx, `ALTER TABLE gone_`+table+` RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
	undo := s.plant("domain_events", "INSERT")
	defer undo()
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return plans.Facts{}.CoachChanged(ctx, tx, s.clock.Now(), people.Actor{}, []string{leo}, nil)
	}); err == nil {
		t.Fatal("a failing event")
	}
}

// UJ-17.S76: a level set by hand reaches the plan views of the student and her family (a plan event for her circle,
// the office and every teacher), and the coach's view of the plan names the level and how it is held.
func TestFacts_levelChanged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	coach := plans.NewCoachService(s.svc)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	events := func(scope string) int {
		return s.count(`SELECT count(*)::integer FROM domain_events WHERE type = $1 AND entity_id = $2 AND $3 = ANY(scopes)`, plans.PlanEventType, nora, scope)
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return plans.Facts{}.LevelChanged(ctx, tx, s.clock.Now(), nora, []string{noraUser})
	}); err != nil || events("user:"+noraUser) != 1 || events("office") != 1 || events("teachers") != 1 {
		t.Fatalf("the plan views reload: %v", err)
	}
	if err := (plans.Facts{}).LevelChanged(ctx, noExec{}, s.clock.Now(), nora, nil); err == nil {
		t.Fatal("outside a transaction")
	}
	view := func() *epochsv1.GetCoacheePlanResponse {
		t.Helper()
		got, err := coach.GetCoacheePlan(s.as(lukas), &epochsv1.GetCoacheePlanRequest{StudentId: nora})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if lv := view().Level; lv.GetName() == "" || lv.GetByHand() || lv.GetGradeLevelId() != lv.GetLevelId() {
		t.Fatalf("by grade: %v", lv)
	}
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, c.academic_year_id, (SELECT level_id FROM school_levels WHERE name = 'Kindergarten'), now()
		FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid AND se.active_period @> $2::date`,
		nora, s.clock.Now().Format(time.DateOnly))
	if got, err := s.svc.GetPlan(s.as(lukas), &epochsv1.GetPlanRequest{StudentId: nora}); err != nil || got.GetLevel().GetName() != "Kindergarten" || !got.GetLevel().GetByHand() {
		t.Fatalf("GetPlan level: %v %v", got.GetLevel(), err)
	}
	if lv := view().Level; lv.GetName() != "Kindergarten" || !lv.GetByHand() || lv.GetYearName() == "" || lv.GetGradeLevelId() == lv.GetLevelId() {
		t.Fatalf("by hand: %v", lv)
	}
}

// REQ-CUST-COMM-006: the offerings a teacher teaches with their confirmed participants, for the conferences with the parents.
func TestFacts_taughtGroups(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	// An open page that shows who may write to whom hears of a place that comes and of one that goes.
	told := func(what string, do func() error) {
		t.Helper()
		before := s.id(`SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.core.v1.TeachingChanged'`)
		if err := do(); err != nil {
			t.Fatal(err)
		}
		if n := s.id(`SELECT (count(*) - $1::text::bigint)::text FROM domain_events WHERE type = 'schulkern.core.v1.TeachingChanged' AND 'teachers' = ANY(scopes) AND scopes::text ~ ('user:' || $2::text || '|grid:')`, before, s.user("mirjam@example.ch")); n != "1" {
			t.Errorf("%s: her family and the teachers get %s events", what, n)
		}
	}
	var place *epochsv1.EnrolResponse
	enrol := func() (err error) {
		place, err = s.svc.Enrol(s.as(s.user("mirjam@example.ch")), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: math})
		return err
	}
	told("an enrolment", enrol)
	told("a removal", func() error {
		_, err := s.svc.Withdraw(s.as(s.user("mirjam@example.ch")), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: place.Enrolment.Id})
		return err
	})
	if err := enrol(); err != nil {
		t.Fatal(err)
	}
	teacher := s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid LIMIT 1`, math)
	groups := func(at time.Time, who string) []people.TaughtGroup {
		t.Helper()
		got, err := plans.Facts{}.TaughtGroups(ctx, s.pool, at, who)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	now := s.clock.Now()
	if got := groups(now, teacher); len(got) != 1 || got[0].ID != math || got[0].Name != "Mathematik: Prozentrechnen, E2" || len(got[0].Students) != 1 || got[0].Students[0] != leo {
		t.Errorf("the teacher's groups: %v", got)
	}
	if got := groups(now, ""); len(got) != 1 || got[0].ID != math {
		t.Errorf("the groups of all teachers: %v", got)
	}
	if got := groups(now, leo); len(got) != 0 {
		t.Errorf("somebody who teaches none: %v", got)
	}
	last := s.id(`SELECT (upper(active_period) - 1)::text FROM epochs WHERE number = 2`)
	over, _ := time.Parse(time.DateOnly, last)
	// Who teaches whom holds for the whole school year, narrowed by either side.
	teaches := func(at time.Time, who, whom string) []people.Teaches {
		t.Helper()
		got, err := plans.Facts{}.Teaching(ctx, s.pool, at, who, whom)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	pair := []people.Teaches{{Teacher: teacher, Student: leo}}
	nextYear, _ := time.Parse(time.DateOnly, s.id(`SELECT upper(period)::text FROM academic_years ORDER BY period LIMIT 1`))
	for what, got := range map[string][]people.Teaches{"by teacher": teaches(now, teacher, ""), "by student": teaches(now, "", leo), "after the epoch": teaches(over.AddDate(0, 0, 1), teacher, leo)} {
		if !slices.Equal(got, pair) {
			t.Errorf("who teaches whom, %s: %v", what, got)
		}
	}
	if a, b, c := teaches(now, leo, ""), teaches(now, "", teacher), teaches(nextYear, teacher, ""); len(a)+len(b)+len(c) != 0 {
		t.Errorf("nobody teaches here: %v %v %v", a, b, c)
	}
	if len(groups(over, teacher)) != 1 || len(groups(over.AddDate(0, 0, 1), teacher)) != 0 {
		t.Error("the group ends with the epoch")
	}
	// A child who left the school is taught by nobody any more, although her place in the plan stands.
	kept := s.id(`SELECT active_period::text FROM student_enrollments WHERE student_id = $1::uuid`, leo)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, leo, now.Format(time.DateOnly))
	if got := teaches(now, "", leo); len(got) != 0 || len(groups(now, teacher)) != 0 {
		t.Errorf("after she left: %v %v", got, groups(now, teacher))
	}
	s.exec(`UPDATE student_enrollments SET active_period = $2::daterange WHERE student_id = $1::uuid`, leo, kept)
	s.exec(`UPDATE enrolments SET status = 'WAITLISTED' WHERE offering_id = $1::uuid`, math)
	if got := groups(now, teacher); len(got) != 0 || len(teaches(now, teacher, "")) != 0 {
		t.Errorf("a place on the waitlist is none: %v", got)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := (plans.Facts{}).TaughtGroups(gone, s.pool, now, teacher); err == nil {
		t.Error("without a database")
	}
	if _, err := (plans.Facts{}).Teaching(gone, s.pool, now, teacher, ""); err == nil {
		t.Error("who teaches whom without a database")
	}
}
