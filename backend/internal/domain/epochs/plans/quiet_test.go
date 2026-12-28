package plans_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Who reads an enrolment that came with a copy, and when it is one no more (REQ-CUST-ACAD-104).

// copied releases Theater of Epoch 3 with its three children, unseen by their families, and returns it; then the window of the epoch is open.
func (c *copySite) copied() string {
	c.t.Helper()
	if _, err := c.copyEpoch(c.admin, true); err != nil {
		c.t.Fatal(err)
	}
	theater := c.draft("Theater")
	c.release(c.admin, theater, "besprochen")
	if n := c.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND quiet AND status = 'CONFIRMED'`, theater); n != 3 {
		c.t.Fatalf("%d children came along, want 3", n)
	}
	c.clock.Set(time.Date(2026, 12, 8, 10, 0, 0, 0, clock.Zurich))
	return theater
}

// takeOut removes the children from the offering as the school admin does.
func (c *copySite) takeOut(offering string, students ...string) {
	c.t.Helper()
	for _, st := range students {
		id := c.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, st, offering)
		if _, err := c.site.svc.Withdraw(c.admin, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: id, StudentId: st, OverrideReason: "besprochen"}); err != nil {
			c.t.Fatal(err)
		}
	}
	if n := c.count(`SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = ANY($2::uuid[]) AND en.quiet AND en.status = 'CANCELLED'`,
		offering, students); n != len(students) {
		c.t.Fatalf("%d taken out and unseen, want %d", n, len(students))
	}
}

// state is the enrolment of a child in an offering: "CONFIRMED", "CONFIRMED quiet".
func (c *copySite) state(offering, student string) string {
	c.t.Helper()
	return c.id(`SELECT en.status || CASE WHEN en.quiet THEN ' quiet' ELSE '' END FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, student, offering)
}

// The teacher of a child who came with the copy is her teacher from the release on, whether or not the coach has confirmed the plan: the group, and
// what the team reads because it teaches her.
func TestQuiet_theTeacherTeachesHer(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	theater := c.copied()
	teacher := c.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, theater)
	running := c.id(`SELECT (lower(active_period) + 7)::text FROM epochs WHERE epoch_id = $1::uuid`, c.epoch3)
	day, err := time.Parse(time.DateOnly, running)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := plans.Facts{}.TaughtGroups(t.Context(), c.pool, day, teacher)
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(slices.Values(c.three))
	inTheater := func(g people.TaughtGroup) bool { return g.ID == theater }
	if i := slices.IndexFunc(groups, inTheater); i < 0 || !slices.Equal(groups[i].Students, want) || !slices.Equal(groups[i].Unseen, want) {
		t.Errorf("the groups of the teacher: %v, want %v in Theater, all unseen by their families", groups, want)
	}
	// Once the coach has confirmed the plan, what the program sends by itself reaches her family too.
	c.confirm(c.nora)
	if groups, err = (plans.Facts{}).TaughtGroups(t.Context(), c.pool, day, teacher); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(groups, inTheater); i < 0 || !slices.Equal(groups[i].Students, want) || len(groups[i].Unseen) != 2 || slices.Contains(groups[i].Unseen, c.nora) {
		t.Errorf("the groups after the plan was confirmed: %v", groups)
	}
	// Epoch 2 has them too: without it only the copied enrolments say so.
	c.exec(`DELETE FROM enrolments en USING module_offerings o WHERE o.offering_id = en.offering_id AND o.epoch_id = $1::uuid`, c.epoch2)
	for _, st := range c.three {
		got, err := plans.Facts{}.Teaching(t.Context(), c.pool, day, teacher, st)
		if err != nil || !slices.Equal(got, []people.Teaches{{Teacher: teacher, Student: st}}) {
			t.Errorf("who teaches %s: %v %v", st, got, err)
		}
	}
}

// confirm submits the plan of a child for Epoch 3 on her behalf and confirms it, as her coach.
func (c *copySite) confirm(student string) {
	c.t.Helper()
	if _, err := c.site.svc.SubmitPlan(c.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: student, EpochId: c.epoch3}); err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.coach.ConfirmPlan(c.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: student, EpochId: c.epoch3, OverrideReason: "besprochen"}); err != nil {
		c.t.Fatal(err)
	}
}

// What came with the copy and was removed before the coach confirms the plan never shows to the family, not even as withdrawn.
func TestQuiet_removedBeforeThePlanIsConfirmed(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	theater := c.copied()
	pottery := c.draft("Töpfern")
	c.release(c.admin, pottery, "besprochen")
	running, err := time.Parse(time.DateOnly, c.id(`SELECT (lower(active_period) + 7)::text FROM epochs WHERE epoch_id = $1::uuid`, c.epoch3))
	if err != nil {
		t.Fatal(err)
	}
	c.clock.Set(running.Add(9 * time.Hour))
	c.takeOut(theater, c.nora)
	if got := c.id(`SELECT cancel_reason FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, c.nora, theater); got != "WITHDRAWN" {
		t.Fatalf("removed in the running epoch: %s", got)
	}
	c.confirm(c.nora)
	// rows are those of hers that the connection of her family has.
	rows := func() (list string) {
		t.Helper()
		if err := c.pool.QueryRow(c.noraCtx, `SELECT coalesce(string_agg(en.status, ', ' ORDER BY en.status), '') FROM enrolments en JOIN epoch_plans pl USING (plan_id)
			WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid`, c.nora, c.epoch3).Scan(&list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	if got := rows(); got != "CONFIRMED" {
		t.Errorf("the family finds %q, want the one module that is left", got)
	}
	// The family knows a confirmed plan, also when all that is left in it is a copied module that was rejected.
	c.exec(`UPDATE enrolments SET quiet = true, status = 'REJECTED', decision_comment = 'Zu viel' WHERE offering_id = $1::uuid`, pottery)
	c.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE offering_id = $1::uuid`, theater, running)
	plan, err := c.site.svc.GetPlan(c.noraCtx, &epochsv1.GetPlanRequest{StudentId: c.nora, EpochId: c.epoch3})
	if err != nil || plan.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || len(plan.Plan.Enrolments) != 0 {
		t.Errorf("the plan of the family: %v %v", plan, err)
	}
}

// When the coach undoes such a removal after she confirmed the plan, the family sees the module: a confirmed plan hides none that the child takes part in.
func TestQuiet_undoAfterThePlanWasConfirmed(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	theater := c.copied()
	c.release(c.admin, c.draft("Töpfern"), "besprochen")
	gone, err := c.site.svc.Withdraw(c.lukas, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: c.nora, OverrideReason: "besprochen",
		EnrolmentId: c.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, c.nora, theater)})
	if err != nil {
		t.Fatal(err)
	}
	c.confirm(c.nora)
	if n, _ := c.inPlan(c.noraCtx, c.nora); n != 1 {
		t.Errorf("the family reads %d modules, want 1", n)
	}
	back, err := c.site.svc.RestoreEnrolments(c.lukas, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: c.nora, RemovalId: gone.RemovalId})
	if err != nil || !back.Modules[0].Back {
		t.Fatalf("the undo: %v %v", back, err)
	}
	if n, _ := c.inPlan(c.noraCtx, c.nora); n != 2 {
		t.Errorf("after the undo the family reads %d modules, want 2", n)
	}
}

// The team's timetable of the child marks it too; her family's does not.
func TestQuiet_theTimetable(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	theater := c.copied()
	for who, x := range map[string]struct {
		ctx  context.Context
		want bool
	}{"the coach": {c.lukas, true}, "the mother": {c.mirjam, false}, "Nora": {c.noraCtx, false}} {
		got, err := plans.NewTimetableService(c.site.svc).GetTimetable(x.ctx, &epochsv1.GetTimetableRequest{EpochId: c.epoch3, StudentId: c.nora})
		if err != nil {
			t.Fatal(err)
		}
		marked := slices.ContainsFunc(got.Enrolments, func(en *epochsv1.TimetableEnrolment) bool { return en.OfferingId == theater })
		if shown := slices.ContainsFunc(got.Offerings, func(o *epochsv1.Offering) bool { return o.Id == theater }); !shown || marked != x.want {
			t.Errorf("%s: the offering is shown %v, marked as hers %v, want %v", who, shown, marked, x.want)
		}
	}
}

// Nobody but the connection of a family leaves a copied enrolment out: a query with a filter of its own hides it from the team as well. The one exception
// asks whom to invite to a survey, which is the family, in a job without a reader.
func TestQuiet_noQueryHidesItFromTheTeam(t *testing.T) {
	t.Parallel()
	filter := regexp.MustCompile(`NOT (\w+\.)?quiet\b`)
	var found []string
	if err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err == nil && filter.Match(src) {
			found = append(found, filepath.ToSlash(path))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(found, []string{"../surveys/people.go"}) {
		t.Errorf("queries that leave out what came with a copy: %v", found)
	}
}

// A child whose copied enrolment was taken out and who is enrolled anew is enrolled like any other: her family sees it and is told. Each way of the
// staff to enrol her takes up the old row; one that is still running stays what it is.
func TestQuiet_enrolledAnew(t *testing.T) {
	t.Parallel()
	sees := func(t *testing.T, c *copySite, offering string) bool {
		t.Helper()
		got, err := c.site.svc.GetPlan(c.noraCtx, &epochsv1.GetPlanRequest{StudentId: c.nora, EpochId: c.epoch3})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(got.Plan.Enrolments, func(en *epochsv1.Enrolment) bool { return en.OfferingId == offering })
	}
	t.Run("over the maximum", func(t *testing.T) {
		t.Parallel()
		c := newCopySite(t)
		theater := c.copied()
		c.takeOut(theater, c.nora)
		c.exec(`UPDATE module_offerings SET max_participants = 2 WHERE offering_id = $1::uuid`, theater)
		c.exec(`DELETE FROM notifications`)
		if _, err := plans.NewAdminService(c.site.svc).EnrolOverMaximum(c.admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.nora, Reason: "besprochen"}); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "CONFIRMED" || !sees(t, c, theater) || c.notices(c.noraUser, plans.KindStaffEnrolment) != 1 {
			t.Errorf("%s, she sees it %v, %d notices", got, sees(t, c, theater), c.notices(c.noraUser, plans.KindStaffEnrolment))
		}
	})
	t.Run("on the waitlist", func(t *testing.T) {
		t.Parallel()
		c := newCopySite(t)
		theater := c.copied()
		c.takeOut(theater, c.nora)
		c.exec(`UPDATE module_offerings SET max_participants = 2 WHERE offering_id = $1::uuid`, theater)
		c.drawn3()
		c.exec(`DELETE FROM notifications`)
		if _, err := plans.NewAdminService(c.site.svc).AddToWaitlist(c.admin, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.nora}); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "WAITLISTED" || !sees(t, c, theater) || c.notices(c.noraUser, plans.KindStaffEnrolment) != 1 {
			t.Errorf("%s, she sees it %v, %d notices", got, sees(t, c, theater), c.notices(c.noraUser, plans.KindStaffEnrolment))
		}
	})
	t.Run("the offering joins her series", func(t *testing.T) {
		t.Parallel()
		c := newCopySite(t)
		theater := c.copied()
		c.takeOut(theater, c.three...)
		c.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
		four, five := c.offerInEpoch(4, "Theater", 1, 4, 4, 0), c.offerInEpoch(5, "Theater", 1, 4, 4, 0)
		if err := c.wholeSeries(four, five); err != nil {
			t.Fatal(err)
		}
		if _, err := c.enrolSeries(c.lukas, four, 4, c.nora); err != nil {
			t.Fatal(err)
		}
		c.exec(`DELETE FROM notifications`)
		if err := c.wholeSeries(four, five, theater); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "CONFIRMED" || !sees(t, c, theater) || c.notices(c.noraUser, plans.KindSeriesAdded) != 1 {
			t.Errorf("%s, she sees it %v, %d notices", got, sees(t, c, theater), c.notices(c.noraUser, plans.KindSeriesAdded))
		}
	})
	// The alternative takes the place of the one she lost in the draw: her own choice leads to one she sees, a copied one to one she does not.
	for _, own := range []bool{true, false} {
		name := "the alternative of a copied enrolment"
		if own {
			name = "the alternative of her own choice"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCopySite(t)
			theater := c.copied()
			c.takeOut(theater, c.three...)
			limited := c.offerInEpoch(3, "Geschichte: Entdeckungen", 1, 4, 4, 1)
			for _, x := range []struct {
				ctx     context.Context
				student string
				instead string
			}{{c.noraCtx, "", theater}, {c.mirjam, c.leo, theater}, {c.lukas, c.mael, ""}} {
				if _, err := c.site.svc.Enrol(x.ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: x.student, OfferingId: limited, AlternativeOfferingId: x.instead}); err != nil {
					t.Fatal(err)
				}
			}
			// The coach enrols Mael; the parents name the alternative.
			c.exec(`UPDATE enrolments SET alternative_offering_id = $2::uuid WHERE offering_id = $1::uuid`, limited, theater)
			want := "CONFIRMED"
			if !own {
				c.exec(`UPDATE enrolments SET quiet = true WHERE offering_id = $1::uuid`, limited)
				want = "CONFIRMED quiet"
			}
			c.drawn3()
			moved := 0
			for _, st := range c.three {
				if strings.HasPrefix(c.state(limited, st), "CONFIRMED") {
					continue
				}
				moved++
				if got := c.state(theater, st); got != want {
					t.Errorf("the alternative: %s, want %s", got, want)
				}
			}
			if moved != 2 {
				t.Errorf("%d moved, want 2", moved)
			}
		})
	}
	t.Run("a place over the maximum for one who waits", func(t *testing.T) {
		t.Parallel()
		c := newCopySite(t)
		theater := c.copied()
		c.exec(`UPDATE module_offerings SET max_participants = 2 WHERE offering_id = $1::uuid`, theater)
		c.exec(`UPDATE enrolments SET status = 'WAITLISTED', draw_position = 1 WHERE offering_id = $1::uuid AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, theater, c.nora)
		if _, err := plans.NewAdminService(c.site.svc).EnrolOverMaximum(c.admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.nora, Reason: "besprochen"}); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "CONFIRMED quiet" || sees(t, c, theater) {
			t.Errorf("%s, she sees it %v", got, sees(t, c, theater))
		}
	})
}

// A plan that holds a choice or a self module of the student beside the copied enrolments is hers: the family hears that it was submitted for her and that it
// came back, and her planner says so. With nothing of hers it does neither.
func TestQuiet_theFamilyHearsOfAPlanOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ name, own string }{{"nothing of hers", ""}, {"an offering she chose", "offering"}, {"a self module", "self"}} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			u := newUnseenSite(t, true)
			c := u.copySite
			switch x.own {
			case "offering":
				if _, err := c.enrol(c.noraCtx, u.drawing, ""); err != nil {
					t.Fatal(err)
				}
			case "self":
				if _, err := u.self.ProposeSelfModule(c.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: c.epoch3, Fields: fields("Podcast", 10, 3, 1)}); err != nil {
					t.Fatal(err)
				}
			}
			want := 0
			if x.own != "" {
				want = 1
			}
			c.exec(`DELETE FROM notifications`)
			if _, err := c.site.svc.SubmitPlan(c.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3, StudentId: c.nora}); err != nil {
				t.Fatal(err)
			}
			if n := c.notices(c.noraUser, plans.KindStaffEnrolment); n != want {
				t.Errorf("%d notices that it was submitted for her, want %d", n, want)
			}
			if _, err := c.coach.ReturnPlan(c.lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3, Note: "Bitte noch einmal ansehen."}); err != nil {
				t.Fatal(err)
			}
			got, err := c.site.svc.GetPlan(c.noraCtx, &epochsv1.GetPlanRequest{StudentId: c.nora, EpochId: c.epoch3})
			if err != nil {
				t.Fatal(err)
			}
			if n, note := c.notices(c.noraUser, plans.KindPlanReturned), got.Plan.Returned; n != want || note != (want == 1) {
				t.Errorf("%d notices that it came back, want %d; her planner says so: %v", n, want, note)
			}
		})
	}
}

// The undo of the copy and the release of one of its drafts at the same moment: both take the draft's lock before the offering, so neither waits for the
// other in a circle, and one of them wins whole.
func TestQuiet_undoAndReleaseAtOnce(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	for range 5 {
		if _, err := c.copyEpoch(c.admin, true); err != nil {
			t.Fatal(err)
		}
		theater, seen := c.draft("Theater"), c.seen(c.epoch3)
		var undo, release error
		var wg sync.WaitGroup
		wg.Go(func() { undo = second(c.copies.UndoEpochCopy(c.admin, seen)) })
		wg.Go(func() {
			release = second(c.off.ReleaseOffering(c.admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: theater, OverrideReason: "besprochen"}))
		})
		wg.Wait()
		drafts, enrolled := c.count(`SELECT count(*)::integer FROM module_offerings WHERE epoch_id = $1::uuid`, c.epoch3), c.count(`SELECT count(*)::integer FROM enrolments WHERE quiet`)
		switch {
		case undo == nil && code(release) == codes.NotFound && drafts == 0 && enrolled == 0:
		case release == nil && code(undo) == codes.FailedPrecondition && refusal(undo) == "released" && drafts == 2 && enrolled == 3:
			return // a released copy is not taken back: there is no next round
		default:
			t.Fatalf("the undo %v, the release %v: %d offerings, %d enrolled", undo, release, drafts, enrolled)
		}
	}
}

// drawn3 runs the draw of Epoch 3 at the close of its window.
func (c *copySite) drawn3() {
	c.t.Helper()
	e, err := catalog.Get(context.Background(), c.pool, c.epoch3)
	if err != nil {
		c.t.Fatal(err)
	}
	_, closes := e.Window()
	c.clock.Set(closes)
	if err := c.site.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(c.t, c.site, c.epoch3, closes)}); err != nil {
		c.t.Fatal(err)
	}
}

// Every statement that takes up a cancelled enrolment again says what becomes of quiet: a new way to enrol cannot forget it. The undo is none: it puts
// back what was there.
func TestQuiet_everyWayToEnrolAnewSaysSo(t *testing.T) {
	t.Parallel()
	statement := regexp.MustCompile("(?s)`[^`]*(?:UPDATE|INTO) enrolments[^`]*cancelled_at = NULL[^`]*`")
	constant := regexp.MustCompile("`\\s*\\+\\s*(\\w+)\\s*\\+\\s*`")
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "undo.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, sql := range statement.FindAllString(constant.ReplaceAllString(string(src), "$1"), -1) {
			if found++; !strings.Contains(sql, " quiet = ") {
				t.Errorf("%s: a statement that enrols anew does not set quiet:\n%s", f, sql)
			}
		}
	}
	if found < 7 {
		t.Errorf("%d statements found, want at least 7", found)
	}
}
