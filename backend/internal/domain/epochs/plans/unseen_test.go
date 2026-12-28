package plans_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// An enrolment that came with a copy does not exist for the family until the coach confirms the plan (REQ-CUST-ACAD-104): the same choices in the same
// school, once with it and once without, get the same answers. The walk over every RPC is in cmd/schulkern-e2e (quiet_leak_test.go).

// unseenSite is a school in the enrolment window of Epoch 3 whose Theater (Monday) and Töpfern (Tuesday) came from Epoch 2, with Nora or without her.
type unseenSite struct {
	*copySite
	self                   *plans.SelfModuleService
	theater3, pottery3     string
	drawing, garden, small string
}

func newUnseenSite(t *testing.T, along bool) *unseenSite {
	t.Helper()
	c := newCopySite(t)
	u := &unseenSite{copySite: c, self: plans.NewSelfModuleService(c.site.svc)}
	if _, err := c.copyEpoch(c.admin, true); err != nil {
		t.Fatal(err)
	}
	u.theater3, u.pottery3 = c.draft("Theater"), c.draft("Töpfern")
	for _, o := range []string{u.theater3, u.pottery3} {
		if !along {
			if _, err := c.change(c.admin, o, c.nora, false); err != nil {
				t.Fatal(err)
			}
		}
		c.release(c.admin, o, "")
	}
	// At the time of Theater, at that of Töpfern, and at neither, with a limit.
	u.drawing, u.garden, u.small = c.offerInEpoch(3, "Zeichnen", 1, 4, 4, 0), c.offerInEpoch(3, "Mathematik: Prozentrechnen", 2, 1, 1, 0), c.offerInEpoch(3, "Geschichte: Entdeckungen", 3, 1, 1, 6)
	c.clock.Set(time.Date(2026, 12, 8, 10, 0, 0, 0, clock.Zurich))
	return u
}

var anyUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// script does the same as a family and returns the answers, with the IDs numbered in the order in which they come.
func (u *unseenSite) script() []string {
	c, svc := u.copySite, u.site.svc
	names := map[string]string{}
	var out []string
	say := func(name string, m proto.Message, err error) {
		text := ""
		if err != nil {
			text = err.Error()
		} else {
			text = strings.Join(strings.Fields(strings.ReplaceAll(protojson.Format(m), `":  `, `": `)), " ")
		}
		out = append(out, name+": "+anyUUID.ReplaceAllStringFunc(text, func(id string) string {
			if names[id] == "" {
				names[id] = fmt.Sprintf("#%d", len(names))
			}
			return names[id]
		}))
	}
	for _, id := range []string{u.theater3, u.pottery3, u.drawing, u.garden, u.small} {
		names[id] = "offering " + fmt.Sprint(len(names))
	}
	look := func(step string) {
		for _, x := range []struct {
			who string
			ctx context.Context
		}{{"Nora", c.noraCtx}, {"Mirjam", c.mirjam}} {
			ctx := x.ctx
			plan, err := svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: c.nora, EpochId: c.epoch3})
			say(step+", the plan for "+x.who, plan, err)
			grid, err := svc.GetWeekGrid(ctx, &epochsv1.GetWeekGridRequest{StudentId: c.nora, EpochId: c.epoch3})
			say(step+", the week for "+x.who, grid, err)
			for _, free := range []bool{false, true} {
				found, err := svc.SearchOfferings(ctx, &epochsv1.SearchOfferingsRequest{StudentId: c.nora, EpochId: c.epoch3, OnlyFreeWindows: free})
				say(step+", the search for "+x.who, found, err)
			}
			info, err := svc.GetOfferingInfo(ctx, &epochsv1.GetOfferingInfoRequest{StudentId: c.nora, OfferingId: u.theater3})
			say(step+", the offering for "+x.who, info, err)
		}
	}
	pick := func(name, offering, replace, alternative string) *epochsv1.EnrolResponse {
		got, err := svc.Enrol(c.noraCtx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering, ReplaceEnrolmentId: replace, AlternativeOfferingId: alternative})
		say(name, got, err)
		return got
	}
	look("before")
	submitted, err := svc.SubmitPlan(c.noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3})
	say("she submits nothing", submitted, err)
	// At the time of what came with the copy: no clash, nothing goes, nothing is named.
	drawing := pick("at the time of Theater", u.drawing, "", "")
	look("one picked")
	proposed, err := u.self.ProposeSelfModule(c.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: c.epoch3, Fields: fields("Podcast", 10, 2, 1)})
	say("a self module at the time of Töpfern", proposed, err)
	if err == nil {
		read, err := u.self.GetSelfModule(c.noraCtx, &epochsv1.GetSelfModuleRequest{Id: proposed.SelfModule.Id})
		say("she reads it", read, err)
	}
	small := pick("one with a limit and an alternative at the time of Töpfern", u.small, "", u.pottery3)
	if small != nil {
		alt, err := svc.SetAlternative(c.noraCtx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: small.Enrolment.Id, AlternativeOfferingId: u.garden})
		say("another alternative", alt, err)
	}
	if drawing != nil {
		gone, err := svc.RemoveEnrolments(c.noraCtx, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), EnrolmentIds: []string{drawing.Enrolment.Id}})
		say("she removes it", gone, err)
		look("one removed")
		if err == nil {
			back, err := svc.RestoreEnrolments(c.noraCtx, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), RemovalId: gone.RemovalId})
			say("and takes it back", back, err)
		}
		garden := pick("swapped for one at the time of Töpfern", u.garden, drawing.Enrolment.Id, "")
		if garden != nil {
			gone, err := svc.Withdraw(c.noraCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: garden.Enrolment.Id})
			say("withdrawn", gone, err)
		}
	}
	submitted, err = svc.SubmitPlan(c.noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3})
	say("she submits", submitted, err)
	// Her own pick of the very offering is a pick like any other, and hers from then on.
	pick("Theater itself", u.theater3, "", "")
	pick("Theater once more", u.theater3, "", "")
	look("Theater picked")
	return out
}

func TestUnseen_theFamilyGetsTheSameAnswers(t *testing.T) {
	t.Parallel()
	without, with := newUnseenSite(t, false), newUnseenSite(t, true)
	if n := with.count(`SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.quiet AND pl.student_id = ANY($1::uuid[])`, []string{with.nora}); n != 2 {
		t.Fatalf("%d enrolments came with the copy, want 2", n)
	}
	want, got := without.script(), with.script()
	if len(want) < 40 || len(want) != len(got) {
		t.Fatalf("%d answers without, %d with", len(want), len(got))
	}
	for i := range want {
		if want[i] == got[i] {
			continue
		}
		at := 0
		for at < min(len(want[i]), len(got[i])) && want[i][at] == got[i][at] {
			at++
		}
		name, _, _ := strings.Cut(want[i], ":")
		from := max(0, at-150)
		t.Errorf("%s\n without … %.500s\n with    … %.500s", name, want[i][min(from, len(want[i])):], got[i][min(from, len(got[i])):])
	}
	// What she picked herself is hers; what she did not touch is there, unseen, and no choice of hers removed it.
	if got := with.id(`SELECT string_agg(o.weekday || ' ' || en.status || ' ' || en.quiet, ', ' ORDER BY o.weekday) FROM enrolments en JOIN epoch_plans pl USING (plan_id)
		JOIN module_offerings o USING (offering_id) WHERE pl.student_id = $1::uuid AND en.offering_id = ANY($2::uuid[])`, with.nora, []string{with.theater3, with.pottery3}); got != "1 CONFIRMED false, 2 CONFIRMED true" {
		t.Errorf("Theater and Töpfern: %s", got)
	}
}

// @UJ-17.E222
// The clash belongs to the coach: she sees both entries with a hint, at the self module too, and confirming keeps both with the warning of any clash.
func TestUnseen_theClashIsTheCoachs(t *testing.T) {
	t.Parallel()
	u := newUnseenSite(t, true)
	c := u.copySite
	drawing, err := c.enrol(c.noraCtx, u.drawing, "")
	if err != nil || drawing.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(drawing.Enrolment.Warnings) != 0 || len(drawing.RemovedEnrolmentIds) != 0 {
		t.Fatalf("her pick: %v %v", drawing, err)
	}
	proposed, err := u.self.ProposeSelfModule(c.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: c.epoch3, Fields: fields("Podcast", 10, 2, 1)})
	if err != nil {
		t.Fatal(err)
	}
	read, err := u.self.GetSelfModule(c.lukas, &epochsv1.GetSelfModuleRequest{Id: proposed.SelfModule.Id})
	if err != nil || len(read.ClashWith) != 1 || read.ClashWith[0].Title != "Töpfern" {
		t.Errorf("the coach reads the self module: %v %v", read, err)
	}
	title := map[string]string{u.theater3: "Theater", u.pottery3: "Töpfern", u.drawing: "Zeichnen"}
	clashes := func() (out []string) {
		t.Helper()
		plan, err := c.site.svc.GetPlan(c.lukas, &epochsv1.GetPlanRequest{StudentId: c.nora, EpochId: c.epoch3})
		if err != nil {
			t.Fatal(err)
		}
		for _, en := range plan.Plan.Enrolments {
			if en.Quiet {
				out = append(out, title[en.OfferingId]+": "+strings.Join(en.ClashesWith, ", "))
			} else if len(en.ClashesWith) > 0 {
				t.Errorf("%s has a hint", title[en.OfferingId])
			}
		}
		slices.Sort(out)
		return out
	}
	if got := clashes(); !slices.Equal(got, []string{"Theater: Zeichnen", "Töpfern: "}) {
		t.Errorf("the coach sees %q", got)
	}
	if _, err := c.site.svc.SubmitPlan(c.noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.coach.ConfirmPlan(c.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	plan, err := c.site.svc.GetPlan(c.noraCtx, &epochsv1.GetPlanRequest{EpochId: c.epoch3})
	if err != nil || len(plan.Plan.Enrolments) != 3 {
		t.Fatalf("she reads %v %v", plan, err)
	}
	for _, en := range plan.Plan.Enrolments {
		if want := title[en.OfferingId] == "Theater"; slices.Contains(en.Warnings, plans.WarnClash) != want || en.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || en.Quiet {
			t.Errorf("after the confirmation: %v", en)
		}
	}
}
