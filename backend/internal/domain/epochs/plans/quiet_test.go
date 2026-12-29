package plans_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Who hears of an enrolment that came with a copy, and when (REQ-CUST-ACAD-104).

// copied releases Theater of Epoch 3 with its three children, whose families hear nothing of it, and returns it; then the window of the epoch is open.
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
		c.t.Fatalf("%d taken out and quiet, want %d", n, len(students))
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
	if i := slices.IndexFunc(groups, inTheater); i < 0 || !slices.Equal(groups[i].Students, want) || !slices.Equal(groups[i].Quiet, want) {
		t.Errorf("the groups of the teacher: %v, want %v in Theater, all quiet", groups, want)
	}
	// Once the coach has confirmed the plan, what the program sends by itself reaches her family too.
	c.confirm(c.nora)
	if groups, err = (plans.Facts{}).TaughtGroups(t.Context(), c.pool, day, teacher); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(groups, inTheater); i < 0 || !slices.Equal(groups[i].Students, want) || len(groups[i].Quiet) != 2 || slices.Contains(groups[i].Quiet, c.nora) {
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

// No list leaves a copied enrolment out: only who hears of it differs. The one filter in a query asks whom to invite to a survey, which is a notice.
func TestQuiet_noQueryHidesIt(t *testing.T) {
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

// A child whose copied enrolment was taken out and who is enrolled anew is enrolled like any other, and her family is told. Each way of the
// staff to enrol her takes up the old row; one that is still running stays what it is.
func TestQuiet_enrolledAnew(t *testing.T) {
	t.Parallel()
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
		if got := c.state(theater, c.nora); got != "CONFIRMED" || c.notices(c.noraUser, plans.KindStaffEnrolment) != 1 {
			t.Errorf("%s, %d notices", got, c.notices(c.noraUser, plans.KindStaffEnrolment))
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
		if _, err := c.site.svc.Enrol(c.admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.nora}); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "WAITLISTED" || c.notices(c.noraUser, plans.KindStaffEnrolment) != 1 {
			t.Errorf("%s, %d notices", got, c.notices(c.noraUser, plans.KindStaffEnrolment))
		}
	})
	t.Run("a place over the maximum for one who waits", func(t *testing.T) {
		t.Parallel()
		c := newCopySite(t)
		theater := c.copied()
		c.exec(`UPDATE module_offerings SET max_participants = 2 WHERE offering_id = $1::uuid`, theater)
		c.exec(`UPDATE enrolments SET status = 'WAITLISTED', draw_position = 1 WHERE offering_id = $1::uuid AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, theater, c.nora)
		if _, err := plans.NewAdminService(c.site.svc).EnrolOverMaximum(c.admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.nora, Reason: "besprochen"}); err != nil {
			t.Fatal(err)
		}
		if got := c.state(theater, c.nora); got != "CONFIRMED quiet" {
			t.Errorf("the enrolment is %s", got)
		}
	})
}

// windowSite is a school in the enrolment window of Epoch 3 whose Theater (Monday) and Töpfern (Tuesday) came from Epoch 2 with the three children;
// drawing is at the time of neither.
type windowSite struct {
	*copySite
	self                       *plans.SelfModuleService
	theater3, pottery, drawing string
}

func newWindowSite(t *testing.T) *windowSite {
	t.Helper()
	c := newCopySite(t)
	w := &windowSite{copySite: c, self: plans.NewSelfModuleService(c.site.svc)}
	if _, err := c.copyEpoch(c.admin, true); err != nil {
		t.Fatal(err)
	}
	w.theater3, w.pottery = c.draft("Theater"), c.draft("Töpfern")
	c.release(c.admin, w.theater3, "")
	c.release(c.admin, w.pottery, "")
	w.drawing = c.offerInEpoch(3, "Zeichnen", 4, 1, 1, 0)
	c.clock.Set(time.Date(2026, 12, 8, 10, 0, 0, 0, clock.Zurich))
	return w
}

// The family hears that a plan was submitted for it and that it came back once it did something with it: a choice, a self module, or the submission
// itself. Of a plan with nothing but what came with the copy it hears neither.
func TestQuiet_theFamilyHearsOfAPlanOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name, own       string
		submitted, back int
	}{{"nothing of hers", "", 0, 0}, {"an offering she chose", "offering", 1, 1}, {"a self module", "self", 1, 1}, {"she submits it herself", "submits", 0, 1}} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			c := newWindowSite(t)
			by := c.lukas
			var err error
			switch x.own {
			case "offering":
				_, err = c.enrol(c.noraCtx, c.drawing, "")
			case "self":
				_, err = c.self.ProposeSelfModule(c.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), EpochId: c.epoch3, Fields: fields("Podcast", 10, 3, 1)})
			case "submits":
				by = c.noraCtx
			}
			if err != nil {
				t.Fatal(err)
			}
			c.exec(`DELETE FROM notifications`)
			req := &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3}
			if x.own != "submits" {
				req.StudentId = c.nora
			}
			if _, err := c.site.svc.SubmitPlan(by, req); err != nil {
				t.Fatal(err)
			}
			if n := c.notices(c.noraUser, plans.KindStaffEnrolment); n != x.submitted {
				t.Errorf("%d notices that it was submitted for her, want %d", n, x.submitted)
			}
			if _, err := c.coach.ReturnPlan(c.lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3, Note: "Bitte noch einmal ansehen."}); err != nil {
				t.Fatal(err)
			}
			if n := c.notices(c.noraUser, plans.KindPlanReturned); n != x.back {
				t.Errorf("%d notices that it came back, want %d", n, x.back)
			}
		})
	}
}

// @UJ-17.E222
// Every way a change reaches an enrolment that came with a copy, one after the other: on a level where she enrols herself and on one where only the coach
// does, her family hears of none before the coach confirms the plan, and of each after it. Nora and her brother Leo came with the copy; their mother is one.
func TestQuiet_everyNoticeWithAndWithoutTheConfirmation(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name            string
		coach, confirms bool
	}{{"she enrols herself", false, false}, {"only the coach enrols", true, false}, {"the plan is confirmed", false, true}, {"only the coach enrols, the plan is confirmed", true, true}} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			c := newWindowSite(t)
			ctx := t.Context()
			family := []string{c.noraUser, c.user("mirjam@example.ch")}
			heard := func() []string {
				t.Helper()
				rows, err := c.pool.Query(ctx, `SELECT DISTINCT kind FROM notifications WHERE user_id = ANY($1::uuid[]) ORDER BY 1`, family)
				if err != nil {
					t.Fatal(err)
				}
				list, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					t.Fatal(err)
				}
				return list
			}
			if n := c.count(`SELECT count(*)::integer FROM notifications WHERE user_id = ANY($1::uuid[]) AND related_id = ANY($2::uuid[])`, family, []string{c.theater3, c.pottery}); n != 0 {
				t.Errorf("the family heard of the release %d times", n)
			}
			if x.coach {
				c.set(c.noraLevel, false, false)
				c.set(c.leoLevel, false, false)
			}
			if x.confirms {
				c.confirm(c.nora)
				c.confirm(c.leo)
			}
			// The same children take part in Epoch 2, which says nothing here.
			c.exec(`DELETE FROM enrolments en USING module_offerings o WHERE o.offering_id = en.offering_id AND o.epoch_id = $1::uuid`, c.epoch2)
			// is puts the enrolment of a child into a state the way needs, as the coach left it.
			is := func(offering, student, state string) {
				t.Helper()
				c.exec(`UPDATE enrolments SET status = $3, warnings = CASE WHEN $3 = 'PENDING' THEN '{RULE_AGREEMENT}'::text[] ELSE '{}' END,
					draw_position = CASE WHEN $3 = 'WAITLISTED' THEN 1 END, cancelled_at = CASE WHEN $3 = 'CANCELLED' THEN $4::timestamptz END, cancel_reason = CASE WHEN $3 = 'CANCELLED' THEN 'REMOVED' END
					WHERE offering_id = $1::uuid AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, offering, student, state, c.clock.Now())
			}
			enrolment := func(offering, student string) string {
				return c.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`, offering, student)
			}
			for _, way := range []struct {
				name string
				do   func() error
			}{
				{"another time of the offering", func() error {
					f := c.fieldsOf(c.admin, c.theater3)
					f.Weekday, f.FirstWindow, f.LastWindow = 5, 1, 1
					return second(c.off.UpdateOffering(c.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: c.theater3, Fields: f, OverrideReason: "besprochen"}))
				}},
				{"another time of the block", func() error {
					return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
						return offerings.Effects{}.Changed(ctx, tx, []settings.WindowChange{{GridID: c.grid, Weekday: 2, Position: 1, OldStart: "08:15", OldEnd: "09:45", Start: "08:30", End: "10:00"}}, "", "", c.clock.Now())
					})
				}},
				{"an agreement", func() error {
					is(c.pottery, c.nora, "PENDING")
					return second(c.site.svc.DecideEnrolment(c.lukas, &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: enrolment(c.pottery, c.nora), Accept: true}))
				}},
				{"the draw", func() error {
					c.exec(`UPDATE module_offerings SET max_participants = 1 WHERE offering_id = $1::uuid`, c.pottery)
					for _, st := range c.three {
						is(c.pottery, st, "REQUESTED")
					}
					c.drawn3()
					return nil
				}},
				{"a place that became free", func() error {
					is(c.pottery, c.mael, "CONFIRMED")
					is(c.pottery, c.leo, "CANCELLED")
					is(c.pottery, c.nora, "WAITLISTED")
					return second(c.site.svc.Withdraw(c.admin, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment(c.pottery, c.mael), StudentId: c.mael, OverrideReason: "besprochen"}))
				}},
				{"a place over the maximum", func() error {
					is(c.pottery, c.mael, "CONFIRMED")
					is(c.pottery, c.nora, "WAITLISTED")
					return second(plans.NewAdminService(c.site.svc).EnrolOverMaximum(c.admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: c.pottery, StudentId: c.nora, Reason: "besprochen"}))
				}},
				{"a removal by the coach", func() error {
					return second(c.site.svc.Withdraw(c.lukas, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment(c.theater3, c.nora), StudentId: c.nora, OverrideReason: "besprochen"}))
				}},
				{"the offering is cancelled", func() error {
					return second(c.off.CancelOffering(c.admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: c.pottery, OverrideReason: "besprochen"}))
				}},
			} {
				c.exec(`DELETE FROM notifications`)
				if err := way.do(); err != nil {
					t.Fatalf("%s: %v", way.name, err)
				}
				if got := heard(); (len(got) > 0) != x.confirms {
					t.Errorf("%s: the family heard %q", way.name, got)
				}
			}
		})
	}
}

// Whoever tells the circle or the family of a child something asks whether the enrolment is quiet: a notice about an enrolment goes through
// catalog.EnrolledCircle, quietFamily or hearing. What else asks for a circle is listed here with its reason, so a new way to tell cannot forget it.
func TestQuiet_whoeverTellsTheFamilyAsks(t *testing.T) {
	t.Parallel()
	asks := regexp.MustCompile(`\b(?:CircleOf\(ctx|(?:s|a\.s|c\.s)\.family\(ctx)`)
	want := map[string]string{
		"../catalog/scopes.go":         "4 the rule itself, a personal offering, and live events",
		"../completions/notes.go":      "1 a live event",
		"../completions/selfmodule.go": "1 a live event of a self module, which no copy brings",
		"../daysheet/team.go":          "1 a right, nobody is told",
		"../evaluation/levels.go":      "1 a right, nobody is told",
		"../modules/hours.go":          "1 a loss in confirmed plans",
		"../offerings/windows.go":      "1 those with an enrolment that is not quiet, or a self module",
		"../plans/admin.go":            "1 without quietFamily",
		"../plans/behalf.go":           "3 a swap in a confirmed plan, a plan that is quiet (PlanQuiet), and tellCircle without quietFamily",
		"../plans/coach.go":            "2 a plan that is quiet (PlanQuiet), and the plan itself",
		"../plans/coaching_move.go":    "1 a live event",
		"../plans/coaching_save.go":    "1 a live event",
		"../plans/decide.go":           "1 through hearing",
		"../plans/draw.go":             "1 hearsResult, not while it is quiet",
		"../plans/enrolrules.go":       "1 quietFamily itself",
		"../plans/plantexts.go":        "1 a live event",
		"../plans/promote.go":          "1 through hearing",
		"../plans/remark.go":           "1 the remark of the report",
		"../plans/rules.go":            "2 which grids a grade sees",
		"../plans/selfmodule.go":       "1 a self module, through hearing",
		"../plans/several.go":          "1 through hearing, and a copy tells nobody",
		"../plans/submit.go":           "1 a live event",
		"../plans/unlock.go":           "1 which grid she sees",
		"../plans/unlock_many.go":      "1 which grid she sees",
	}
	if err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(path)
		if n := len(asks.FindAll(src, -1)); n > 0 || want[name] != "" {
			if said, _, _ := strings.Cut(want[name], " "); said != strconv.Itoa(n) {
				t.Errorf("%s asks %d times for the circle of a child, listed are %q: does the family hear of a quiet enrolment there?", name, n, said)
			}
			delete(want, name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name := range want {
		t.Errorf("%s is listed and not there", name)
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

// Every statement that takes up a cancelled enrolment again says what becomes of quiet: a new way to enrol cannot forget it.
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
		if strings.HasSuffix(f, "_test.go") {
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
	if found < 3 {
		t.Errorf("%d statements found, want at least 3", found)
	}
}
