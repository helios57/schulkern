package safety_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/duty"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// instead is who stands in for somebody responsible for a child.
type instead map[string][]string

func (x instead) StandsInFor(_ context.Context, _ duty.Querier, _ time.Time, userID string) ([]string, error) {
	return x[userID], nil
}

// UJ-10.E50: a child whom a pickup restriction keeps from somebody puts her in no team of a list, whether she coaches the child or stands in for her: she neither
// ticks nor finishes there, as the page says.
func TestRollCall_keptChildGivesNoTeam(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	emma, ctx, stood := s.id("Emma Vogel"), s.as(lukas), instead{}
	me := s.text(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	s.hooks.Substitutions = stood
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, emma)
	svc := s.rollCalls(pool, s.keys)
	check := func(why string) {
		t.Helper()
		get := &safetyv1.GetRollCallsRequest{SiteId: s.lernwil}
		out, err := svc.GetRollCalls(guard(ctx, rollOf+"GetRollCalls", get), get)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range out.Lists {
			if l.LevelId == s.level && (l.MayTick || l.Own) {
				t.Errorf("%s: the page says that she ticks", why)
			}
		}
		req := &safetyv1.MarkRollCallRequest{Day: on(1, 12), Part: morning, Marks: []*safetyv1.RollCallMark{said(s.julia, isHere, 0)}}
		want(t, why+": she ticks", second(svc.MarkRollCall(guard(ctx, rollOf+"MarkRollCall", req), req)), codes.PermissionDenied, "roll_call")
		fin := &safetyv1.FinishRollCallRequest{IdempotencyKey: key(), Part: morning, SiteId: s.lernwil, LevelId: s.level}
		want(t, why+": she finishes", second(svc.FinishRollCall(guard(ctx, rollOf+"FinishRollCall", fin), fin)), codes.PermissionDenied, "roll_call")
	}
	stood[me] = []string{emma}
	check("a substitution")
	delete(stood, me)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, me, emma)
	check("a coachee")
	// With another child of the list she belongs to it.
	stood[me] = []string{s.julia}
	s.must(s.mark(lukas, said(s.julia, isHere, 0)))
}
