package weekplans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// hears reports whether the last live event goes to the person's own scope.
func (s *site) hears(name string) bool {
	return s.text(`SELECT ('user:' || $1::text = ANY(scopes))::text FROM domain_events ORDER BY event_id DESC LIMIT 1`, s.person(name)) == "true"
}

func (s *site) ban(name, student string) {
	s.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at)
		VALUES ($1::uuid, $2::uuid, 'x', 'KESB 2027-1', '[2027-06-01,)', '2027-01-01')`, student, s.person(name))
}

// Coach, deputy and school admin hear of a draft and of a hidden look back only while they may know of the child as staff: not as her parent, and not when a
// restriction names them, also one that begins later. An event in somebody's own scope is never held back on its way (core/events, withheld).
func TestEvents_notToWhoIsAParentOrNamed(t *testing.T) {
	const lukas, karin, petra = "Lukas Meier", "Karin Tobler", "Petra Lang"
	for _, x := range []struct {
		what, who, actor string
		parent           bool
	}{
		{"the coach is her parent", lukas, karin, true}, {"the school admin is her parent", karin, lukas, true}, {"the deputy is her parent", petra, lukas, true},
		{"the coach is named", lukas, karin, false}, {"the school admin is named", karin, lukas, false}, {"the deputy is named", petra, lukas, false},
	} {
		t.Run(x.what, func(t *testing.T) {
			s := newSite(t)
			s.deputy(lukas, petra, "[2027-01-10,2027-01-20)")
			actor := s.as(x.actor)
			_, err := s.write(actor, s.norah, "2027-01-04", "2027-01-08", false, area("Lesen"))
			s.ok(err)
			if !s.hears(x.who) {
				t.Fatalf("%s hears of no draft before it", x.who)
			}
			if x.parent {
				s.link(x.who, s.norah)
			} else {
				s.ban(x.who, s.norah)
			}
			quiet := func(what string, err error) {
				t.Helper()
				s.ok(err)
				if s.hears(x.who) {
					t.Errorf("%s: %s hears of it", what, x.who)
				}
				if !s.hears(x.actor) {
					t.Errorf("%s: %s does not hear of her own change", what, x.actor)
				}
			}
			draft, err := s.write(actor, s.norah, "2027-01-11", "2027-01-15", false, area("Lesen", "Buch"))
			quiet("a draft", err)
			_, err = s.svc.HideWeekPlanReflection(actor, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: draft.PlanId, Hidden: true})
			quiet("hiding in a draft", err)
			_, err = s.svc.ReleaseWeekPlan(actor, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: draft.PlanId, RowVersion: draft.RowVersion})
			s.ok(err)
			if s.hears(x.who) != x.parent {
				t.Errorf("a released plan: %s hears: %v", x.who, !x.parent) // a parent reads it, somebody named does not
			}
			_, err = s.svc.SaveWeekPlanReflection(actor, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: draft.PlanId, Progress: "x"})
			quiet("a hidden look back", err)
		})
	}
}

// open are the open tasks a form proposes, with the plan each comes from.
func (s *site) open(ctx context.Context, student, plan, on string) string {
	s.t.Helper()
	req := &weekplansv1.GetWeekPlanStartRequest{StudentId: student, PlanId: plan}
	if on != "" {
		req.Day = day(on)
	}
	out, err := s.svc.GetWeekPlanStart(ctx, req)
	s.ok(err)
	var list []string
	for _, o := range out.Open {
		text := o.Task.Text
		for _, x := range o.Task.Steps {
			if x.Done {
				text += "+" + x.Text
			}
		}
		list = append(list, iso(o.FirstDay)+" "+o.Area+": "+text)
	}
	return strings.Join(list, "; ")
}

// What nobody decided about stays proposed over the next plans, each task once with its plan; what was done, taken over or left out never comes again.
func TestOpen_staysProposedUntilSomebodyDecides(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	a, err := s.write(lukas, s.leo, "2027-01-04", "2027-01-08", true, &weekplansv1.NewWeekPlanArea{Name: "Rechnen", Tasks: []*weekplansv1.NewWeekPlanTask{
		{Text: "Brüche", Steps: []*weekplansv1.NewWeekPlanStep{{Text: "lesen"}}}, {Text: "Einmaleins"}, {Text: "Uhr"}, {Text: "Geld"}}})
	s.ok(err)
	tasks := s.read(lukas, s.leo, a.PlanId).Plan.Areas[0].Tasks
	for _, tick := range []*weekplansv1.TickWeekPlanTaskRequest{{TaskId: tasks[3].Id}, {TaskId: tasks[0].Id, StepId: tasks[0].Steps[0].Id}} {
		tick.IdempotencyKey, tick.Done = key(), true
		_, err := s.svc.TickWeekPlanTask(lukas, tick)
		s.ok(err)
	}
	// B takes Einmaleins over, leaves Uhr out and says nothing about Brüche.
	b, err := s.svc.SaveWeekPlan(lukas, &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: s.leo, FirstDay: day("2027-01-11"), LastDay: day("2027-01-15"), Release: true,
		LeftOut: []string{tasks[2].Id}, Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Rechnen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Einmaleins", TakenFrom: tasks[1].Id}, {Text: "Waage"}}}}})
	s.ok(err)
	want := "2027-01-11 Rechnen: Einmaleins; 2027-01-11 Rechnen: Waage; 2027-01-04 Rechnen: Brüche+lesen"
	same(t, "the third plan", s.open(lukas, s.leo, "", ""), want)
	c, err := s.write(lukas, s.leo, "2027-01-18", "2027-01-22", true, area("Rechnen"))
	s.ok(err)
	same(t, "the form of the third plan", s.open(lukas, s.leo, c.PlanId, ""), want)
	same(t, "the fourth plan", s.open(lukas, s.leo, "", ""), want)
	same(t, "the form of the second one knows nothing of later plans", s.open(lukas, s.leo, b.PlanId, ""), "2027-01-04 Rechnen: Brüche+lesen")
	// The fourth plan decides about Brüche: the open form of the second one does not propose it any more either.
	_, err = s.write(lukas, s.leo, "2027-01-25", "2027-01-29", false, &weekplansv1.NewWeekPlanArea{Name: "Rechnen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Brüche", TakenFrom: tasks[0].Id}}})
	s.ok(err)
	same(t, "after the decision", s.open(lukas, s.leo, b.PlanId, ""), "")
}

// A plan for an earlier week follows the plan before that week, in its days and its open tasks.
func TestStart_forAnEarlierWeek(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	for _, d := range [][3]string{{"2026-12-01", "2026-12-08", "alt"}, {"2027-01-11", "2027-01-15", "neu"}} {
		_, err := s.write(lukas, s.leo, d[0], d[1], true, area("Lesen", d[2]))
		s.ok(err)
	}
	out, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo, Day: day("2027-01-04")})
	s.ok(err)
	same(t, "the days and the plan before", iso(out.FirstDay)+" "+iso(out.LastDay)+" "+show(out.Previous), "2027-01-05 2027-01-12 Lesen: alt")
	same(t, "the open tasks", s.open(lukas, s.leo, "", "2027-01-04"), "2026-12-01 Lesen: alt")
	out, err = s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.mael, Day: day("2027-01-07")})
	s.ok(err)
	same(t, "without a plan before", iso(out.FirstDay)+" "+iso(out.LastDay), "2027-01-04 2027-01-08")
	_, err = s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo, Day: &commonv1.LocalDate{Year: 2027, Month: 13, Day: 1}})
	s.want("a day that is none", err, codes.InvalidArgument, "day")
}

// After a coaching that did not take place the next plan begins with the coaching of today, not with the one that was missed.
func TestStart_aCoachingThatDidNotTakePlace(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	_, err := s.write(lukas, s.leo, "2027-01-05", "2027-01-12", true, area("Lesen"))
	s.ok(err)
	for today, want := range map[int]string{11: "2027-01-12 2027-01-19", 12: "2027-01-12 2027-01-19", 18: "2027-01-12 2027-01-19", 19: "2027-01-19 2027-01-26", 20: "2027-01-19 2027-01-26", 26: "2027-01-26 2027-02-02"} {
		s.clock.Set(time.Date(2027, 1, today, 8, 0, 0, 0, clock.Zurich))
		out, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo})
		s.ok(err)
		same(t, time.Date(2027, 1, today, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), iso(out.FirstDay)+" "+iso(out.LastDay), want)
	}
}

// The child removes her task while the coach takes it over: the task is saved with everything typed, as one of the coach's own.
func TestSave_aTakenTaskThatIsGone(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	plan, err := s.write(lukas, s.norah, "2027-01-04", "2027-01-08", true, area("Lesen"))
	s.ok(err)
	own, err := s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: plan.PlanId, AreaId: s.read(norah, "", "").Plan.Areas[0].Id, Text: "Referat"})
	s.ok(err)
	_, err = s.svc.RemoveOwnWeekPlanTask(norah, &weekplansv1.RemoveOwnWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: own.TaskId})
	s.ok(err)
	mael, err := s.write(lukas, s.mael, "2027-01-04", "2027-01-08", true, area("Lesen", "Heft"))
	s.ok(err)
	foreign := s.read(lukas, s.mael, mael.PlanId).Plan.Areas[0].Tasks[0].Id
	next, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", true, &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{
		{Text: "Referat über Pandas", Goal: "vortragen", TakenFrom: own.TaskId}, {Text: "Heft", TakenFrom: foreign}}})
	s.want("the save", err, codes.OK, "")
	s.ok(err)
	same(t, "the plan", show(s.read(lukas, s.norah, next.PlanId).Plan), "Lesen: Referat über Pandas, Heft")
	same(t, "where they come from", s.text(`SELECT count(taken_from)::text FROM week_plan_tasks WHERE plan_id = $1::uuid`, next.PlanId), "0")
	same(t, "the learning goal", s.read(lukas, s.norah, next.PlanId).Plan.Areas[0].Tasks[0].Goal, "vortragen")
}

// Two forms were open, or the child was faster: a task that somebody decided about meanwhile is not taken over a second time, and nothing is saved.
func TestSave_aTakenTaskThatWasDecided(t *testing.T) {
	s := newSite(t)
	lukas, karin := s.as("Lukas Meier"), s.as("Karin Tobler")
	plan, err := s.write(lukas, s.leo, "2027-01-04", "2027-01-08", true, area("Rechnen", "Brüche", "Einmaleins", "Uhr"))
	s.ok(err)
	tasks := s.read(lukas, s.leo, plan.PlanId).Plan.Areas[0].Tasks
	take := func(ctx context.Context, first, last string, n int, leftOut ...string) error {
		_, err := s.svc.SaveWeekPlan(ctx, &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: s.leo, FirstDay: day(first), LastDay: day(last), LeftOut: leftOut,
			Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Rechnen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: tasks[n].Text, TakenFrom: tasks[n].Id}}}}})
		return err
	}
	_, err = s.svc.TickWeekPlanTask(lukas, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: tasks[0].Id, Done: true})
	s.ok(err)
	s.want("ticked off meanwhile", take(lukas, "2027-01-11", "2027-01-15", 0), codes.Aborted, "stale")
	s.ok(take(lukas, "2027-01-11", "2027-01-15", 1, tasks[2].Id))
	s.want("taken over by another form", take(karin, "2027-01-18", "2027-01-22", 1), codes.Aborted, "stale")
	s.want("left out by another form", take(karin, "2027-01-18", "2027-01-22", 2), codes.Aborted, "stale")
	same(t, "the plans", s.text(`SELECT count(*)::text FROM week_plans WHERE student_id = $1::uuid`, s.leo), "2")
}
