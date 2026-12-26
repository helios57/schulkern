package weekplans_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// A plan from the draft to the next one: the ticks and the tasks of the child survive a change by the coach, and what is open is proposed until somebody
// decided about it.
func TestPlan_fromOneWeekToTheNext(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	first, err := s.write(lukas, s.norah, "2027-01-05", "2027-01-12", true, area("Lesen", "Buch weiterlesen"),
		&weekplansv1.NewWeekPlanArea{Name: "Rechnen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Einmaleins", Important: true, Goal: "Ich kann die 6er-Reihe.", Material: "Karten",
			Link: "HTTPS://lernen.example.ch/6", Steps: []*weekplansv1.NewWeekPlanStep{{Text: "üben"}, {Text: "abfragen"}}}, {Text: "Brüche"}}})
	s.ok(err)
	view := s.read(norah, "", "")
	same(t, "her page", view.Name+" "+view.Plan.ClassName+" "+view.Plan.CoachName, "Norah K. OS 7/8 Lukas Meier")
	sums := view.Plan.Areas[1].Tasks[0]
	same(t, "the address", sums.Link, "https://lernen.example.ch/6")
	tick := func(task, step string, done bool) error {
		_, err := s.svc.TickWeekPlanTask(norah, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: task, StepId: step, Done: done})
		return err
	}
	s.ok(tick(view.Plan.Areas[0].Tasks[0].Id, "", true))
	s.ok(tick(sums.Id, sums.Steps[0].Id, true))
	own, err := s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: first.PlanId, AreaId: view.Plan.Areas[1].Id, Text: "Referat"})
	s.ok(err)
	_, err = s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: first.PlanId, TaskId: own.TaskId, Before: "Referat", Text: "Referat über Pandas"})
	s.ok(err)
	_, err = s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: first.PlanId, TaskId: own.TaskId, Before: "Referat", Text: "Referat über Bären"})
	s.want("from another device, over a text she did not see", err, codes.Aborted, "stale")

	// Lukas's form was opened before she ticked: he renames, removes and adds, and nothing of hers is lost.
	edit := form(s.norah, view.Plan)
	edit.Areas[1].Name, edit.Areas[1].Tasks = "Mathematik", edit.Areas[1].Tasks[:1]
	edit.Areas = append(edit.Areas, area("Programmieren", "Spiel bauen"))
	_, err = s.svc.SaveWeekPlan(lukas, edit)
	s.ok(err)
	same(t, "after the change", show(s.read(norah, "", "").Plan), "Lesen: Buch weiterlesen[x]; Mathematik: Einmaleins (üben[x], abfragen), Referat über Pandas*; Programmieren: Spiel bauen")
	edit.IdempotencyKey = key()
	_, err = s.svc.SaveWeekPlan(lukas, edit)
	s.want("a form that is older than the last save", err, codes.Aborted, "stale")

	// The next plan: from the same weekday on, with what is open.
	start, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.norah})
	s.ok(err)
	var open []string
	for _, o := range start.Open {
		open = append(open, o.Area+": "+o.Task.Text)
	}
	same(t, "the open tasks", strings.Join(open, "; "), "Mathematik: Einmaleins; Mathematik: Referat über Pandas; Programmieren: Spiel bauen")
	same(t, "what a new plan begins with", strings.Join(start.Areas, ", ")+" "+iso(start.FirstDay)+" "+iso(start.LastDay)+" "+show(start.Previous),
		"Lesen, Rechnen 2027-01-12 2027-01-19 "+show(s.read(lukas, s.norah, "").Plan))
	next, err := s.write(lukas, s.norah, "2027-01-12", "2027-01-19", false, &weekplansv1.NewWeekPlanArea{Name: "Mathematik", Tasks: []*weekplansv1.NewWeekPlanTask{
		{Text: start.Open[0].Task.Text, TakenFrom: start.Open[0].Task.Id, Steps: []*weekplansv1.NewWeekPlanStep{{Text: "üben", Done: true}, {Text: "abfragen"}}},
		{Text: start.Open[1].Task.Text, TakenFrom: start.Open[1].Task.Id}}})
	s.ok(err)
	draft := s.read(lukas, s.norah, next.PlanId)
	same(t, "the taken tasks", show(draft.Plan), "Mathematik: Einmaleins (üben[x], abfragen), Referat über Pandas*")
	undecided := func() string {
		out, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.norah, PlanId: next.PlanId})
		s.ok(err)
		var texts []string
		for _, o := range out.Open {
			texts = append(texts, o.Task.Text)
		}
		return strings.Join(texts, ", ") + "/" + strings.Join(out.LeftOut, ",")
	}
	same(t, "what nobody decided about", undecided(), "Spiel bauen/")
	edit = form(s.norah, draft.Plan)
	edit.LeftOut = []string{start.Open[2].Task.Id}
	_, err = s.svc.SaveWeekPlan(lukas, edit)
	s.ok(err)
	same(t, "after leaving it out", undecided(), "/"+start.Open[2].Task.Id)

	// An area that goes leaves the task of the child.
	plan := s.read(lukas, s.norah, first.PlanId).Plan
	edit = form(s.norah, plan)
	edit.Areas = edit.Areas[:1]
	_, err = s.svc.SaveWeekPlan(lukas, edit)
	s.ok(err)
	same(t, "without her area", show(s.read(norah, "", first.PlanId).Plan), "Lesen: Buch weiterlesen[x]; -: Referat über Pandas*")
	_, err = s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: first.PlanId, AreaId: plan.Areas[1].Id, Text: "x"})
	s.want("an area that is gone", err, codes.Aborted, "stale")
	_, err = s.svc.RemoveOwnWeekPlanTask(norah, &weekplansv1.RemoveOwnWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: own.TaskId})
	s.ok(err)
	s.want("a task that is gone", tick(own.TaskId, "", true), codes.NotFound, "task")
	s.want("a step that is not there", tick(plan.Areas[0].Tasks[0].Id, key(), true), codes.NotFound, "task")
	s.ok(tick(plan.Areas[0].Tasks[0].Id, "", false))
	same(t, "the tick taken back", show(s.read(norah, "", first.PlanId).Plan), "Lesen: Buch weiterlesen")
}

// The proposed days follow the plan before, and never lie all in the past.
func TestStart_theNextDays(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	next := func() string {
		out, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo})
		s.ok(err)
		return iso(out.FirstDay) + " " + iso(out.LastDay) + " " + out.Goal
	}
	same(t, "without a plan before", next(), "2027-01-11 2027-01-15 Ich lese jeden Tag.")
	_, err := s.write(lukas, s.leo, "2026-12-07", "2026-12-11", true, area("Lesen"))
	s.ok(err)
	same(t, "after the holidays", next(), "2027-01-11 2027-01-15 Ich lese jeden Tag.")
	_, err = s.write(lukas, s.leo, "2027-01-13", "2027-01-20", true, area("Lesen"))
	s.ok(err)
	same(t, "from coaching to coaching", next(), "2027-01-20 2027-01-27 Ich lese jeden Tag.")
	s.clock.Set(time.Date(2027, 1, 16, 8, 0, 0, 0, clock.Zurich))
	out, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.mael})
	s.ok(err)
	same(t, "on a weekend", iso(out.FirstDay)+out.Goal, "2027-01-18")
}

func TestOverview_theWeekAndTheChoice(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	for _, x := range []struct {
		student, first, last string
		release              bool
	}{{s.leo, "2027-01-05", "2027-01-12", true}, {s.mael, "2027-01-11", "2027-01-15", false}, {s.norah, "2027-01-04", "2027-01-15", true}} {
		_, err := s.write(lukas, x.student, x.first, x.last, x.release, area("Lesen", "Buch"))
		s.ok(err)
	}
	out := s.list(lukas, "", nil)
	same(t, "the first view", out.Choice.CoachUserId+" "+iso(out.FirstDay)+" "+iso(out.LastDay), s.person("Lukas Meier")+" 2027-01-11 2027-01-17")
	text := rows(out)
	for _, want := range []string{"Leo K. missing until 2027-01-12", "Mael W. draft", "Norah K. released", "Jonas F. missing"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %s", want, text)
		}
	}
	if s := rows(s.list(lukas, "2027-01-06", nil)); !strings.Contains(s, "Leo K. released") {
		t.Errorf("the week before: %s", s)
	}
	if out := s.list(lukas, "2026-12-23", nil); !out.NoSchool || strings.Contains(rows(out), "missing") {
		t.Errorf("a week of holidays: %s", rows(out))
	}
	// Another choice stays; a part that is gone is all.
	_, err := s.svc.SaveWeekPlanChoice(lukas, &weekplansv1.SaveWeekPlanChoiceRequest{IdempotencyKey: key(), Choice: &weekplansv1.WeekPlanChoice{LevelId: s.level("Primarschule")}})
	s.ok(err)
	out = s.list(lukas, "", nil)
	if out.Choice.CoachUserId != "" || out.Choice.LevelId != s.level("Primarschule") || strings.Contains(rows(out), "Norah") || !strings.Contains(rows(out), "Nina S. none") {
		t.Errorf("the kept choice: %v %s", out.Choice, rows(out))
	}
	if out := s.list(lukas, "", &weekplansv1.WeekPlanChoice{LevelId: key(), CoachUserId: s.person("Lukas Meier")}); len(out.Rows) != 10 {
		t.Errorf("a level that is gone: %s", rows(out))
	}
	_, err = s.svc.SaveWeekPlanChoice(lukas, &weekplansv1.SaveWeekPlanChoiceRequest{IdempotencyKey: key(), Choice: &weekplansv1.WeekPlanChoice{SiteId: key()}})
	s.want("a site that is not there", err, codes.NotFound, "choice")
}

func TestAddTask_toSeveralChildrenOrNone(t *testing.T) {
	s := newSite(t)
	lukas, karin := s.as("Lukas Meier"), s.as("Karin Tobler")
	leo, err := s.write(lukas, s.leo, "2027-01-11", "2027-01-15", false, area("Lesen", "Buch"))
	s.ok(err)
	mael, err := s.write(lukas, s.mael, "2027-01-11", "2027-01-15", true, area("Schreiben"))
	s.ok(err)
	nina, err := s.write(karin, s.student("Nina Schär"), "2027-01-11", "2027-01-15", true, area("Lesen"))
	s.ok(err)
	add := func(plans ...string) error {
		_, err := s.svc.AddTaskToWeekPlans(lukas, &weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: key(), PlanIds: plans, Area: "lesen",
			Task: &weekplansv1.NewWeekPlanTask{Text: "Gedicht", Steps: []*weekplansv1.NewWeekPlanStep{{Text: "lernen"}}}})
		return err
	}
	s.want("with a child of another coach", add(leo.PlanId, mael.PlanId, nina.PlanId), codes.PermissionDenied, "student")
	same(t, "nobody has it then", show(s.read(lukas, s.leo, "").Plan), "Lesen: Buch")
	s.ok(add(leo.PlanId, mael.PlanId))
	same(t, "Leo", show(s.read(lukas, s.leo, "").Plan), "Lesen: Buch, Gedicht (lernen)")
	same(t, "Mael", show(s.read(lukas, s.mael, "").Plan), "Schreiben: ; lesen: Gedicht (lernen)")
	// A form that was open does not take the task away again.
	_, err = s.svc.SaveWeekPlan(lukas, &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: s.leo, PlanId: leo.PlanId, RowVersion: leo.RowVersion, FirstDay: day("2027-01-11"),
		LastDay: day("2027-01-15"), Areas: []*weekplansv1.NewWeekPlanArea{area("Lesen")}})
	s.want("the older form", err, codes.Aborted, "stale")
	s.exec(`INSERT INTO week_plan_tasks (plan_id, area_id, place, text) SELECT plan_id, area_id, n, 'x' FROM week_plan_areas, generate_series(3, 40) n WHERE plan_id = $1::uuid`, leo.PlanId)
	s.want("an area that is full", add(leo.PlanId), codes.FailedPrecondition, "full")
	s.exec(`INSERT INTO week_plan_areas (plan_id, name, place) SELECT $1::uuid, 'Bereich ' || n, n FROM generate_series(1, 12) n`, nina.PlanId)
	_, err = s.svc.AddTaskToWeekPlans(karin, &weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: key(), PlanIds: []string{nina.PlanId}, Area: "Neu", Task: &weekplansv1.NewWeekPlanTask{Text: "x"}})
	s.want("a plan that is full", err, codes.FailedPrecondition, "full")
}

func TestPlan_releaseAndRemove(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	plan, err := s.write(lukas, s.leo, "2027-01-11", "2027-01-15", false, area("Lesen", "Buch"))
	s.ok(err)
	_, err = s.write(lukas, s.leo, "2027-01-11", "2027-01-18", false, area("Lesen"))
	s.want("two plans from the same day on", err, codes.FailedPrecondition, "days_taken")
	release := func(version int64) error {
		_, err := s.svc.ReleaseWeekPlan(lukas, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: plan.PlanId, RowVersion: version})
		return err
	}
	remove := func(id string, version int64) error {
		_, err := s.svc.DeleteWeekPlan(lukas, &weekplansv1.DeleteWeekPlanRequest{IdempotencyKey: key(), PlanId: id, RowVersion: version})
		return err
	}
	s.want("a plan that changed since", release(plan.RowVersion+1), codes.Aborted, "stale")
	s.want("removing one that changed since", remove(plan.PlanId, 7), codes.Aborted, "stale")
	s.ok(release(plan.RowVersion))
	s.ok(release(99)) // released already
	s.want("removing a released one", remove(plan.PlanId, plan.RowVersion), codes.FailedPrecondition, "released")
	draft, err := s.write(lukas, s.leo, "2027-01-18", "2027-01-22", false, area("Lesen", "Buch"))
	s.ok(err)
	s.ok(remove(draft.PlanId, draft.RowVersion))
	s.want("one that is gone", remove(draft.PlanId, 1), codes.NotFound, "plan")
	same(t, "what is left", s.text(`SELECT (SELECT count(*) FROM week_plans) || ' ' || (SELECT count(*) FROM week_plan_areas) || ' ' || (SELECT count(*) FROM week_plan_tasks)`), "1 1 1")
	same(t, "the notices about week plans", s.text(`SELECT count(*)::text FROM notifications WHERE created_at >= $1`, s.clock.Now()), "0")
}

// The child ticks and adds while the coach saves the whole plan: everything is there afterwards.
func TestPlan_atTheSameMoment(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	_, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", true, area("Lesen", "Buch"))
	s.ok(err)
	for range 5 {
		view := s.read(lukas, s.norah, "").Plan
		edit := form(s.norah, view)
		edit.Areas[0].Tasks = append(edit.Areas[0].Tasks, &weekplansv1.NewWeekPlanTask{Text: "neu"})
		var wg sync.WaitGroup
		errs := make([]error, 3)
		wg.Go(func() { _, errs[0] = s.svc.SaveWeekPlan(lukas, edit) })
		wg.Go(func() {
			_, errs[1] = s.svc.TickWeekPlanTask(norah, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: view.Areas[0].Tasks[0].Id, Done: true})
		})
		wg.Go(func() {
			_, errs[2] = s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: view.Id, AreaId: view.Areas[0].Id, Text: "Panda"})
		})
		wg.Wait()
		for _, err := range errs {
			s.ok(err)
		}
	}
	same(t, "after five rounds", show(s.read(norah, "", "").Plan), "Lesen: Buch[x], neu, neu, neu, neu, neu, Panda*, Panda*, Panda*, Panda*, Panda*")
}
