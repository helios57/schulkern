package plans_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// UJ-10.E50, REQ-CUST-SAFE-012: the office's commands do their work for the other students, and what they answer to a school admin whom a pickup
// restriction names leaves the child out; to everybody else it holds the child.
func TestAnswers_leaveOutTheKeptChild(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, users, _ := s.drawn(2, 3)
	second := s.offer("Töpfern", 2, 3, 3, 9, true)
	var in, waiting []string
	for _, u := range users[:3] {
		if st, _ := s.status(u, offering); st == "CONFIRMED" {
			in = append(in, s.studentOf(u))
		} else {
			waiting = append(waiting, s.studentOf(u))
		}
	}
	if len(in) != 2 || len(waiting) != 1 {
		t.Fatalf("the draw: %v in, %v waiting", in, waiting)
	}
	kept, other := in[0], in[1]
	ctx := s.staff(authz.RoleSchoolAdmin)
	// She does not see her own name where the child stood; the names of the fixtures are unique by first and last name.
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, kept)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, kept)
	site := *s
	site.svc = plans.NewService(pool, s.clock, slog.New(slog.DiscardHandler))
	admin := plans.NewAdminService(site.svc)

	// The plan says where the child is: it is refused also where no guard stands in front.
	if _, err := s.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: kept}); code(err) != codes.PermissionDenied {
		t.Errorf("the plan of the child: %v", err)
	}

	const service = "/schulkern.epochs.v1.EnrolmentAdminService/"
	over := &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: waiting[0], Reason: "Absprache"}
	wait := &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: s.studentOf(users[3])}
	several := &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: offering, StudentIds: []string{s.studentOf(users[4])}, OverrideReason: "Absprache"}
	move := &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: other, TargetOfferingId: second, Reason: "Absprache"}
	for _, c := range []struct {
		method string
		req    proto.Message
		call   func(ctx context.Context) (proto.Message, error)
	}{
		{service + "EnrolOverMaximum", over, func(ctx context.Context) (proto.Message, error) { return admin.EnrolOverMaximum(ctx, over) }},
		{service + "AddToWaitlist", wait, func(ctx context.Context) (proto.Message, error) { return admin.AddToWaitlist(ctx, wait) }},
		{service + "EnrolStudents", several, func(ctx context.Context) (proto.Message, error) { return admin.EnrolStudents(ctx, several) }},
		{service + "MoveEnrolment", move, func(ctx context.Context) (proto.Message, error) { return admin.MoveEnrolment(ctx, move) }},
	} {
		leavesOut(t, ctx, guard, c.method, c.req, c.call, kept, name)
	}
}

// The names under a rule, which the school admin reads after she saved it.
func TestSaveGridGradeRules_leaveOutTheKeptChild(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	ctx := s.as(w.admin)
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, w.student)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, w.student)
	rules := plans.NewRuleService(plans.NewService(pool, s.clock, slog.New(slog.DiscardHandler)))
	req := &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: key(), GridId: w.allSites, Rules: []*epochsv1.GridGradeRule{
		{Grade: int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))}}}
	leavesOut(t, ctx, guard, "/schulkern.epochs.v1.CatalogService/SaveGridGradeRules", req,
		func(ctx context.Context) (proto.Message, error) { return rules.SaveGridGradeRules(ctx, req) }, w.student, name)
}

// leavesOut runs a command as somebody the restriction names and then its repeat as everybody else is answered: only that one has the child.
func leavesOut(t *testing.T, ctx context.Context, guard func(context.Context, string, any) context.Context, method string, req proto.Message,
	call func(context.Context) (proto.Message, error), kept, name string) {
	t.Helper()
	says := func(ctx context.Context) string {
		t.Helper()
		out, err := call(ctx)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		b, err := protojson.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := says(guard(ctx, method, req)); strings.Contains(got, kept) || strings.Contains(got, name) || len(got) < 50 {
		t.Errorf("%s tells of the child: %s", method, got)
	}
	if got := says(ctx); !strings.Contains(got, kept) && !strings.Contains(got, name) {
		t.Errorf("%s: the answer to others lacks the child: %s", method, got)
	}
}
