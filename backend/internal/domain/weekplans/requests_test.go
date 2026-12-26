package weekplans_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// Every field of a request is checked before anything is read or written.
func TestSave_whatARequestMayNotHold(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	good := func() *weekplansv1.SaveWeekPlanRequest {
		return &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: s.leo, FirstDay: day("2027-01-11"), LastDay: day("2027-01-15"),
			Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Buch", Steps: []*weekplansv1.NewWeekPlanStep{{Text: "a"}}}}}}}
	}
	long := strings.Repeat("ä", 501)
	task := func(r *weekplansv1.SaveWeekPlanRequest) *weekplansv1.NewWeekPlanTask { return r.Areas[0].Tasks[0] }
	for field, change := range map[string]func(*weekplansv1.SaveWeekPlanRequest){
		"idempotency_key": func(r *weekplansv1.SaveWeekPlanRequest) { r.IdempotencyKey = "x" },
		"student_id":      func(r *weekplansv1.SaveWeekPlanRequest) { r.StudentId = "x" },
		"plan_id":         func(r *weekplansv1.SaveWeekPlanRequest) { r.PlanId = "x" },
		"days":            func(r *weekplansv1.SaveWeekPlanRequest) { r.LastDay = day("2027-03-11") },
		"left_out":        func(r *weekplansv1.SaveWeekPlanRequest) { r.LeftOut = []string{"x"} },
		"areas":           func(r *weekplansv1.SaveWeekPlanRequest) { r.Areas = append(r.Areas, area("lesen")) },
		"name":            func(r *weekplansv1.SaveWeekPlanRequest) { r.Areas[0].Name = " " },
		"tasks":           func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Id = "x" },
		"text":            func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Text = "" },
		"goal":            func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Goal = long },
		"material":        func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Material = long },
		"link":            func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Link = "javascript:alert(1)" },
		"steps":           func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Steps[0].Text = "" },
		"taken_from":      func(r *weekplansv1.SaveWeekPlanRequest) { task(r).TakenFrom = "x" },
	} {
		req := good()
		change(req)
		_, err := s.svc.SaveWeekPlan(lukas, req)
		s.want(field, err, codes.InvalidArgument, field)
	}
	for what, x := range map[string]struct {
		field  string
		change func(*weekplansv1.SaveWeekPlanRequest)
	}{
		"no area": {"areas", func(r *weekplansv1.SaveWeekPlanRequest) { r.Areas = nil }},
		"41 tasks": {"tasks", func(r *weekplansv1.SaveWeekPlanRequest) {
			r.Areas[0] = area("Lesen", strings.Split(strings.Repeat("x", 41), "")...)
		}},
		"21 steps":         {"steps", func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Steps = make([]*weekplansv1.NewWeekPlanStep, 21) }},
		"a long address":   {"link", func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Link = "https://example.ch/" + long }},
		"a password in it": {"link", func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Link = "https://a:b@example.ch" }},
	} {
		req := good()
		x.change(req)
		_, err := s.svc.SaveWeekPlan(lukas, req)
		s.want(what, err, codes.InvalidArgument, x.field)
	}
	// Ids of other plans change nothing: no task of another child is taken over, and a plan is of its child.
	mael, err := s.write(lukas, s.mael, "2027-01-04", "2027-01-08", true, area("Lesen", "Heft"))
	s.ok(err)
	foreign := s.read(lukas, s.mael, "").Plan.Areas[0]
	for what, change := range map[string]func(*weekplansv1.SaveWeekPlanRequest){
		"an area of another plan": func(r *weekplansv1.SaveWeekPlanRequest) { r.Areas[0].Id = foreign.Id },
		"a step of nobody":        func(r *weekplansv1.SaveWeekPlanRequest) { task(r).Steps[0].Id = key() },
	} {
		req := good()
		change(req)
		_, err := s.svc.SaveWeekPlan(lukas, req)
		s.want(what, err, codes.Aborted, "stale")
	}
	req := good()
	req.PlanId, req.RowVersion = mael.PlanId, mael.RowVersion
	_, err = s.svc.SaveWeekPlan(lukas, req)
	s.want("the plan of another child", err, codes.NotFound, "plan")
	_, err = s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo, PlanId: key()})
	s.want("the form of no plan", err, codes.NotFound, "plan")
	_, err = s.svc.GetWeekPlans(lukas, &weekplansv1.GetWeekPlansRequest{StudentId: s.leo, PlanId: mael.PlanId})
	s.want("reading a plan of another child", err, codes.NotFound, "plan")
	// The same request twice is one plan.
	req = good()
	one, err := s.svc.SaveWeekPlan(lukas, proto.CloneOf(req))
	s.ok(err)
	two, err := s.svc.SaveWeekPlan(lukas, req)
	s.ok(err)
	same(t, "the repeated request", two.PlanId, one.PlanId)
}

func TestRequests_theOtherCalls(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	bad := map[string]error{}
	_, bad["plan_id release"] = s.svc.ReleaseWeekPlan(lukas, nil)
	_, bad["plan_id delete"] = s.svc.DeleteWeekPlan(lukas, nil)
	_, bad["plan_id reflection"] = s.svc.SaveWeekPlanReflection(lukas, nil)
	_, bad["plan_id hide"] = s.svc.HideWeekPlanReflection(lukas, nil)
	_, bad["plan_id own"] = s.svc.SaveOwnWeekPlanTask(lukas, nil)
	_, bad["task_id own"] = s.svc.SaveOwnWeekPlanTask(lukas, &weekplansv1.SaveOwnWeekPlanTaskRequest{PlanId: key(), TaskId: "x"})
	_, bad["area_id own"] = s.svc.SaveOwnWeekPlanTask(lukas, &weekplansv1.SaveOwnWeekPlanTaskRequest{PlanId: key()})
	_, bad["text own"] = s.svc.SaveOwnWeekPlanTask(lukas, &weekplansv1.SaveOwnWeekPlanTaskRequest{PlanId: key(), AreaId: key()})
	_, bad["before own"] = s.svc.SaveOwnWeekPlanTask(lukas, &weekplansv1.SaveOwnWeekPlanTaskRequest{PlanId: key(), AreaId: key(), Text: "x", Before: strings.Repeat("x", 301)})
	_, bad["task_id remove"] = s.svc.RemoveOwnWeekPlanTask(lukas, nil)
	_, bad["task_id tick"] = s.svc.TickWeekPlanTask(lukas, nil)
	_, bad["step_id tick"] = s.svc.TickWeekPlanTask(lukas, &weekplansv1.TickWeekPlanTaskRequest{TaskId: key(), StepId: "x"})
	_, bad["text reflection"] = s.svc.SaveWeekPlanReflection(lukas, &weekplansv1.SaveWeekPlanReflectionRequest{PlanId: key(), Progress: strings.Repeat("x", 2001)})
	_, bad["choice save"] = s.svc.SaveWeekPlanChoice(lukas, &weekplansv1.SaveWeekPlanChoiceRequest{Choice: &weekplansv1.WeekPlanChoice{SiteId: "x"}})
	_, bad["choice list"] = s.svc.ListWeekPlans(lukas, &weekplansv1.ListWeekPlansRequest{Choice: &weekplansv1.WeekPlanChoice{LevelId: "x"}})
	_, bad["student_id read"] = s.svc.GetWeekPlans(lukas, &weekplansv1.GetWeekPlansRequest{StudentId: "x"})
	_, bad["plan_id read"] = s.svc.GetWeekPlans(lukas, &weekplansv1.GetWeekPlansRequest{PlanId: "x"})
	_, bad["student_id start"] = s.svc.GetWeekPlanStart(lukas, nil)
	_, bad["plan_id start"] = s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.leo, PlanId: "x"})
	add := func(area string, task *weekplansv1.NewWeekPlanTask, plans ...string) error {
		_, err := s.svc.AddTaskToWeekPlans(lukas, &weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: key(), PlanIds: plans, Area: area, Task: task})
		return err
	}
	x, plan := &weekplansv1.NewWeekPlanTask{Text: "x"}, key()
	bad["plan_ids add"] = add("Lesen", x)
	bad["plan_ids twice"] = add("Lesen", x, plan, plan)
	bad["area add"] = add("", x, plan)
	bad["text add"] = add("Lesen", nil, plan)
	bad["tasks add"] = add("Lesen", &weekplansv1.NewWeekPlanTask{Text: "x", Id: key()}, plan)
	for what, err := range bad {
		field, _, _ := strings.Cut(what, " ")
		s.want(what, err, codes.InvalidArgument, field)
	}
}
