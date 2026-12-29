package plans_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The copy of an epoch with its enrolments (issue #559; REQ-CUST-ACAD-104, -105) against a clone of the fixtures. *Theater* and *Töpfern* of
// Epoch 2 have Nora (a login of her own; Mirjam is her mother), Leo (no login, Mirjam again) and Mael; Lukas Meier coaches the three. Petra Lang
// prepares epochs, and the levels of the three copy enrolments.

type copySite struct {
	*ruleSite
	copies           *plans.EpochCopyService
	coach            *plans.CoachService
	petraID          string
	theater, pottery string
	epoch2, epoch3   string
	three            []string
}

func newCopySite(t *testing.T) *copySite {
	t.Helper()
	c := &copySite{ruleSite: newRuleSiteOn(t, newSiteWith(t, true))}
	c.copies, c.coach = plans.NewEpochCopyService(c.site.svc, c.off), plans.NewCoachService(c.site.svc)
	c.petraID = c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang'`)
	c.epoch2, c.epoch3 = c.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), c.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	c.theater, c.pottery = c.offer("Theater", 1, 4, 4, 0, true), c.offer("Töpfern", 2, 1, 1, 0, true)
	c.three = []string{c.nora, c.leo, c.mael}
	for _, o := range []string{c.theater, c.pottery} {
		if _, err := c.run(c.admin, o, c.three, "", false); err != nil {
			t.Fatal(err)
		}
	}
	for _, level := range []string{c.noraLevel, c.leoLevel} {
		c.copyRule(level, true)
	}
	if _, err := c.copies.SaveEpochPreparers(c.admin, c.preparers(c.petraID)); err != nil {
		t.Fatal(err)
	}
	return c
}

// preparers names persons on the list as it stands.
func (c *copySite) preparers(ids ...string) *epochsv1.SaveEpochPreparersRequest {
	c.t.Helper()
	list, err := c.copies.ListEpochCopies(c.admin, &epochsv1.ListEpochCopiesRequest{})
	if err != nil {
		c.t.Fatal(err)
	}
	return &epochsv1.SaveEpochPreparersRequest{IdempotencyKey: key(), UserIds: ids, RowVersion: list.PreparersVersion}
}

// seen is the undo of the copy of an epoch as the school admin sees it now.
func (c *copySite) seen(epoch string) *epochsv1.UndoEpochCopyRequest {
	c.t.Helper()
	list, err := c.copies.ListEpochCopies(c.admin, &epochsv1.ListEpochCopiesRequest{})
	if err != nil {
		c.t.Fatal(err)
	}
	req := &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: epoch}
	for _, x := range list.Copies {
		if x.EpochId == epoch {
			req.CopyId, req.Edited = x.CopyId, x.Edited
		}
	}
	return req
}

func (c *copySite) copyRule(level string, on bool) {
	c.t.Helper()
	got, err := c.rules.SaveEnrolmentRule(c.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: level, CopyEnrolments: &on})
	if err != nil || !slices.ContainsFunc(got.Rules, func(r *epochsv1.EnrolmentRule) bool { return r.LevelId == level && r.CopyEnrolments == on }) {
		c.t.Fatalf("the rule: %v %v", got, err)
	}
}

func (c *copySite) copyEpoch(ctx context.Context, with bool) (*epochsv1.CopyEpochOfferingsResponse, error) {
	return c.off.CopyEpochOfferings(ctx, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: c.epoch2, TargetEpochId: c.epoch3, WithEnrolments: with})
}

// draft is the draft of a module in Epoch 3.
func (c *copySite) draft(module string) string {
	c.t.Helper()
	return c.id(`SELECT o.offering_id::text FROM module_offerings o JOIN modules m USING (module_id) WHERE m.title = $1 AND o.epoch_id = $2::uuid`, module, c.epoch3)
}

// row is the row of a child in the list of a draft: "LISTED", "DROPPED HALF_DAY 1pm"; "-" for none.
func (c *copySite) row(offering, student string) string {
	c.t.Helper()
	return c.id(`SELECT coalesce((SELECT concat_ws(' ', state, reason, weekday || CASE WHEN afternoon THEN 'pm' ELSE 'am' END) FROM taken_along
		WHERE offering_id = $1::uuid AND student_id = $2::uuid), '-')`, offering, student)
}

func (c *copySite) change(ctx context.Context, offering, student string, taken bool) (*epochsv1.ChangeTakenAlongResponse, error) {
	return c.copies.ChangeTakenAlong(ctx, &epochsv1.ChangeTakenAlongRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Taken: taken})
}

func (c *copySite) release(ctx context.Context, offering, reason string) *epochsv1.ReleaseOfferingResponse {
	c.t.Helper()
	got, err := c.off.ReleaseOffering(ctx, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: reason})
	if err != nil {
		c.t.Fatal(err)
	}
	return got
}

// inPlan is how many enrolments of a student's plan of Epoch 3 a reader gets, and whether one is marked as unseen by the family.
func (c *copySite) inPlan(ctx context.Context, student string) (n int, quiet bool) {
	c.t.Helper()
	got, err := c.site.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: student, EpochId: c.epoch3})
	if err != nil {
		c.t.Fatal(err)
	}
	for _, en := range got.Plan.Enrolments {
		quiet = quiet || en.Quiet
	}
	return len(got.Plan.Enrolments), quiet
}

// weeks answers the half-days of the children it knows.
type weeks map[string][]halfdays.Period

func (w weeks) Attended(context.Context, halfdays.Querier, []string, time.Time, time.Time) (map[string][]halfdays.Period, error) {
	return w, nil
}

func refusal(err error) string { return status.Convert(err).Message() }

// @UJ-17.E218
// The table of the states of a child taken along (DATA-MODEL §4): copied, taken out, added again, released, the plan confirmed;
// and in each what her family reads and hears.
func TestTakenAlong_everyState(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	told := func() int {
		return c.count(`SELECT count(*)::integer FROM notifications WHERE user_id = ANY($1::uuid[])`, []string{c.noraUser, c.user("mirjam@example.ch")})
	}
	c.exec(`DELETE FROM notifications`)
	family := func(state string, nora, leo int) {
		t.Helper()
		gotN, quiet := c.inPlan(c.noraCtx, c.nora)
		gotL, quietL := c.inPlan(c.mirjam, c.leo)
		if gotN != nora || gotL != leo || quiet || quietL {
			t.Errorf("%s: Nora reads %d of hers, Mirjam %d of Leo's, marked %v %v; want %d and %d", state, gotN, gotL, quiet, quietL, nora, leo)
		}
	}
	made, err := c.copyEpoch(c.petra, true)
	if err != nil || made.Copied != 2 || made.Taken != 6 || made.NotTaken != 0 {
		t.Fatalf("the copy: %v %v", made, err)
	}
	theater := c.draft("Theater")
	// Preparation, not a fact: no plan, no enrolment, no place taken.
	if n := c.count(`SELECT count(*)::integer FROM epoch_plans WHERE epoch_id = $1::uuid`, c.epoch3) + c.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid`, theater); n != 0 {
		t.Errorf("%d plans and enrolments before the release", n)
	}
	family("copied", 0, 0)
	if n := c.notices(c.lukasID, plans.KindTakenAlong); n != 1 {
		t.Errorf("the coach got %d notices of the copy", n)
	}
	// Taken out and added again, by the teacher of the offering, the named person and the coach.
	for _, x := range []struct {
		who   string
		ctx   context.Context
		taken bool
		want  string
	}{{"the coach", c.lukas, false, "REMOVED"}, {"the named person", c.petra, true, "LISTED"}, {"the school admin", c.admin, false, "REMOVED"}} {
		if got, err := c.change(x.ctx, theater, c.mael, x.taken); err != nil || c.row(theater, c.mael) != x.want {
			t.Errorf("%s: %v %v, the row %s", x.who, got, err, c.row(theater, c.mael))
		}
	}
	// A second copy of the epoch is refused, whoever asks, and one more list beside the draft is not made.
	if _, err := c.copyEpoch(c.admin, true); code(err) != codes.FailedPrecondition || refusal(err) != "copied" {
		t.Errorf("a second copy: %v", err)
	}
	// Leo leaves the school before the release: checked again, dropped, and his coach hears it once.
	c.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-28') WHERE student_id = $1::uuid`, c.leo)
	done := c.release(c.admin, theater, "")
	if len(done.Warnings) != 0 || done.Enrolled != 1 || done.NotTaken != 1 || done.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("the release: %v", done)
	}
	if got := []string{c.row(theater, c.nora), c.row(theater, c.leo), c.row(theater, c.mael)}; !slices.Equal(got, []string{"ENROLLED", "DROPPED LEFT", "REMOVED"}) {
		t.Errorf("after the release: %q", got)
	}
	if n := c.notices(c.lukasID, plans.KindTakenDropped); n != 1 {
		t.Errorf("the coach got %d notices of the dropped child", n)
	}
	if got := c.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, c.nora, c.epoch3); got != "DRAFT" {
		t.Errorf("her plan is %s", got)
	}
	// The coach reads the enrolment with its mark, the family nothing, in no way.
	if n, quiet := c.inPlan(c.lukas, c.nora); n != 1 || !quiet {
		t.Errorf("the coach reads %d, marked %v", n, quiet)
	}
	family("released", 0, 0)
	if n := told(); n != 0 {
		t.Errorf("the family got %d notices before the plan was confirmed", n)
	}
	if _, err := c.change(c.admin, theater, c.mael, true); code(err) != codes.FailedPrecondition || refusal(err) != "released" {
		t.Errorf("a change after the release: %v", err)
	}
	// Nora sees nothing to submit; her coach submits it on her behalf and confirms it: now it is hers.
	if _, err := c.site.svc.SubmitPlan(c.noraCtx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: c.epoch3}); refusal(err) != "empty_plan" {
		t.Errorf("she submits what she does not see: %v", err)
	}
	if _, err := c.site.svc.SubmitPlan(c.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3}); err != nil {
		t.Fatal(err)
	}
	family("submitted", 0, 0)
	if n := told(); n != 0 {
		t.Errorf("the family got %d notices of the submitted plan", n)
	}
	if _, err := c.coach.ConfirmPlan(c.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	family("confirmed", 1, 0)
	if told() == 0 {
		t.Error("the family hears nothing of the confirmed plan")
	}
	// The second draft comes after it: her plan stays as confirmed, and the coach hears it.
	pottery := c.draft("Töpfern")
	if done = c.release(c.admin, pottery, ""); done.Enrolled != 1 || done.NotTaken != 2 || c.row(pottery, c.nora) != "DROPPED PLAN_CONFIRMED" {
		t.Errorf("a release after the plan was confirmed: %v, %s", done, c.row(pottery, c.nora))
	}
	if n, _ := c.inPlan(c.lukas, c.nora); n != 1 {
		t.Errorf("the confirmed plan holds %d", n)
	}
	// A released offering keeps the copy.
	if _, err := c.copies.UndoEpochCopy(c.admin, c.seen(c.epoch3)); code(err) != codes.FailedPrecondition || refusal(err) != "released" {
		t.Errorf("the undo after a release: %v", err)
	}
	list, err := c.copies.ListEpochCopies(c.petra, &epochsv1.ListEpochCopiesRequest{})
	if err != nil || len(list.Copies) != 1 || !list.Copies[0].Released || list.Copies[0].CanUndo || list.Copies[0].CopiedByName != "Petra Lang" || list.Copies[0].CopiedAt != "10:00" ||
		list.Admin || len(list.Candidates) != 0 || !list.EnrolmentsPossible {
		t.Errorf("the copies: %v %v", list, err)
	}
}

// @UJ-17.E219
// Why a child does not come along, one reason after the other.
func TestTakenAlong_reasons(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	// Leo has every morning and no Monday afternoon from the first day of Epoch 3 on.
	known := weeks{c.leo: {{From: day(2027, time.January, 4), To: day(2027, time.July, 3), Attends: half(t, "1111101111")}}}
	hooks := &halfdays.Hooks{}
	hooks.SetPresence(known)
	c.site.svc.UseHalfDays(hooks)
	// Mael has another module at the time of Töpfern in Epoch 3, given by the office.
	other := c.offerInEpoch(3, "Zeichnen", 2, 1, 1, 0)
	if _, err := c.run(c.admin, other, []string{c.mael}, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.copyEpoch(c.admin, true); err != nil {
		t.Fatal(err)
	}
	theater, pottery := c.draft("Theater"), c.draft("Töpfern")
	want := func(name, offering, student, row string) {
		t.Helper()
		if got := c.row(offering, student); got != row {
			t.Errorf("%s: %s, want %s", name, got, row)
		}
	}
	want("not there on Monday afternoon", theater, c.leo, "DROPPED HALF_DAY 1pm")
	want("there on Tuesday morning", pottery, c.leo, "LISTED")
	want("another module then", pottery, c.mael, "DROPPED CLASH")
	want("free then", theater, c.mael, "LISTED")
	again := func(name, student, reason string) {
		t.Helper()
		if _, err := c.change(c.admin, theater, student, false); err != nil {
			t.Fatal(name, err)
		}
		got, err := c.change(c.admin, theater, student, true)
		if err != nil || got.Child.Reason.String() != "NOT_TAKEN_REASON_"+reason {
			t.Errorf("%s: %v %v, want %s", name, got, err, reason)
		}
		// Who cannot come along is not added.
		want(name, theater, student, "REMOVED")
	}
	c.exec(`INSERT INTO module_rules (module_id, kind, grade_from, grade_to) SELECT module_id, 'GRADE_RANGE', 1, 1 FROM modules WHERE title = 'Theater'`)
	again("another grade", c.nora, "GRADE")
	c.exec(`DELETE FROM module_rules WHERE kind = 'GRADE_RANGE' AND grade_from = 1 AND grade_to = 1`)
	c.copyRule(c.noraLevel, false)
	again("her level copies none", c.nora, "LEVEL")
	c.copyRule(c.noraLevel, true)
	c.exec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', 22, 24, $3, $3)`, c.nora, c.epoch3, c.clock.Now())
	again("a confirmed plan", c.nora, "PLAN_CONFIRMED")
	c.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, c.nora, c.epoch3)
	c.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-20') WHERE student_id = $1::uuid`, c.nora)
	again("gone by then", c.nora, "LEFT")
	// Of another school year nobody comes along, and the whole copy says so.
	next := c.id(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`)
	c.exec(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed) VALUES ($1::uuid, 1, '[2027-08-16,2027-10-09)',
		tstzrange('2027-07-20T00:00+02', '2027-07-31T18:00+02'), '[2027-10-04,2027-10-09)', 1)`, next)
	far := c.id(`SELECT epoch_id::text FROM epochs WHERE academic_year_id = $1::uuid`, next)
	if _, err := c.off.CopyEpochOfferings(c.admin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: c.epoch2, TargetEpochId: far, WithEnrolments: true}); refusal(err) != "other_year" {
		t.Errorf("into another school year: %v", err)
	}
}

// @UJ-17.E220
// Two copies at the same moment make one, and the other is refused; the undo gives the epoch back.
func TestCopyEpoch_once(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() {
			who := c.petra
			if i%2 == 0 {
				who = c.admin
			}
			_, errs[i] = c.copyEpoch(who, true)
		})
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if code(err) != codes.FailedPrecondition || refusal(err) != "copied" {
			t.Errorf("the refusal: %v", err)
		}
	}
	drafts := func() int {
		return c.count(`SELECT count(*)::integer FROM module_offerings WHERE epoch_id = $1::uuid`, c.epoch3)
	}
	if ok != 1 || drafts() != 2 {
		t.Fatalf("%d copies went through, %d drafts", ok, drafts())
	}
	// Somebody edits a draft, and somebody makes one of her own.
	c.exec(`UPDATE epoch_copies SET copied_by = $1::uuid`, c.petraID)
	theater := c.draft("Theater")
	if _, err := c.off.UpdateOffering(c.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: theater,
		Fields: &epochsv1.OfferingFields{EpochId: c.epoch3, Weekday: 3, FirstWindow: 1, LastWindow: 1}}); err != nil {
		t.Fatal(err)
	}
	made, err := c.off.CreateOffering(c.admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: c.lukasID,
		ModuleId: c.id(`SELECT module_id::text FROM modules WHERE owner_user_id = $1::uuid AND kind = 'GUIDED' LIMIT 1`, c.lukasID),
		Fields:   &epochsv1.OfferingFields{EpochId: c.epoch3, Weekday: 5, FirstWindow: 1, LastWindow: 1}})
	if err != nil {
		t.Fatal(err)
	}
	undo := func(ctx context.Context, epoch string) (*epochsv1.UndoEpochCopyResponse, error) {
		return c.copies.UndoEpochCopy(ctx, c.seen(epoch))
	}
	if _, err := undo(c.lukas, c.epoch3); code(err) != codes.PermissionDenied || refusal(err) != "preparer" {
		t.Errorf("a teacher takes it back: %v", err)
	}
	if _, err := undo(c.petra, c.epoch2); code(err) != codes.NotFound {
		t.Errorf("an epoch without a copy: %v", err)
	}
	if _, err := undo(c.petra, "drei"); code(err) != codes.InvalidArgument {
		t.Errorf("no epoch: %v", err)
	}
	list, err := c.copies.ListEpochCopies(c.petra, &epochsv1.ListEpochCopiesRequest{})
	if err != nil || len(list.Copies) != 1 || list.Copies[0].Offerings != 2 || list.Copies[0].Edited != 1 || !list.Copies[0].CanUndo {
		t.Errorf("before the undo: %v %v", list, err)
	}
	// What she clicks is the copy she sees, with as many edited drafts: a draft edited since, or another copy, and nothing goes.
	old := c.seen(c.epoch3)
	stale := func(name string, req *epochsv1.UndoEpochCopyRequest) {
		t.Helper()
		before := drafts()
		if _, err := c.copies.UndoEpochCopy(c.admin, req); code(err) != codes.Aborted || refusal(err) != "stale" || drafts() != before {
			t.Errorf("%s: %v, %d drafts, before %d", name, err, drafts(), before)
		}
	}
	stale("one draft edited fewer", &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: c.epoch3, CopyId: old.CopyId})
	stale("no copy named", &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: c.epoch3, Edited: 1})
	c.exec(`DELETE FROM notifications`)
	gone, err := undo(c.petra, c.epoch3)
	if err != nil || gone.Removed != 2 || gone.Edited != 1 || drafts() != 1 || c.count(`SELECT count(*)::integer FROM taken_along`) != 0 {
		t.Fatalf("the undo: %v %v, %d drafts left", gone, err, drafts())
	}
	if got := c.id(`SELECT offering_id::text FROM module_offerings WHERE epoch_id = $1::uuid`, c.epoch3); got != made.Offering.Id {
		t.Errorf("what somebody made herself is gone")
	}
	if n := c.notices(c.lukasID, plans.KindEpochCopyUndone); n != 1 {
		t.Errorf("the coach got %d notices of the undo", n)
	}
	// The copy of somebody else is not hers to take back; and copying is possible again.
	if _, err := c.copyEpoch(c.admin, false); err != nil {
		t.Fatalf("a copy after the undo: %v", err)
	}
	stale("the copy from before the undo", &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: c.epoch3, CopyId: old.CopyId})
	if _, err := c.copies.UndoEpochCopy(c.petra, &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: c.epoch3, CopyId: old.CopyId}); refusal(err) != "stale" {
		t.Errorf("her own copy from before, while another stands there: %v", err)
	}
	if n := c.count(`SELECT count(*)::integer FROM taken_along`); n != 0 {
		t.Errorf("a copy of the offerings alone takes %d children along", n)
	}
	if _, err := undo(c.petra, c.epoch3); code(err) != codes.PermissionDenied {
		t.Errorf("the named person takes the copy of the school admin back: %v", err)
	}
}

// @UJ-17.E221
// What a named person may, and nobody else beside the school admin; and an epoch is never made twice.
func TestEpochPreparers(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	svc := catalog.NewServiceOn(c.pool, c.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d := func(y, m, d int) *commonv1.LocalDate {
		return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
	}
	// The holidays between two epochs of the seed are free.
	dates := func(first, last *commonv1.LocalDate) *epochsv1.EpochDates {
		return &epochsv1.EpochDates{FirstDay: first, LastDay: last, EnrolmentFirstDay: d(2027, 2, 1), EnrolmentLastDay: d(2027, 2, 5), EnrolmentClosesAt: "18:00", ClosingFirstDay: last, ClosingLastDay: last}
	}
	save := func(ctx context.Context, id string, dates *epochsv1.EpochDates, reason string) (*epochsv1.SaveEpochResponse, error) {
		return svc.SaveEpoch(ctx, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: dates, OverrideReason: reason})
	}
	short := dates(d(2027, 4, 26), d(2027, 4, 30))
	if _, err := save(c.simon, "", short, ""); code(err) != codes.PermissionDenied || refusal(err) != "preparer" {
		t.Errorf("a teacher makes an epoch: %v", err)
	}
	made, err := save(c.petra, "", short, "")
	if err != nil || made.Epoch.GetNumber() != 6 {
		t.Fatalf("the named person makes an epoch: %v %v", made, err)
	}
	if _, err := save(c.petra, "", short, ""); code(err) != codes.AlreadyExists || refusal(err) != "epoch" {
		t.Errorf("the same epoch twice: %v", err)
	}
	if _, err := save(c.admin, "", short, "Absicht"); code(err) != codes.AlreadyExists {
		t.Errorf("the same epoch twice, with a reason: %v", err)
	}
	if _, err := save(c.petra, made.Epoch.Id, dates(d(2027, 4, 26), d(2027, 4, 29)), ""); err != nil {
		t.Errorf("she moves its days: %v", err)
	}
	if _, err := save(c.petra, made.Epoch.Id, dates(d(2027, 4, 19), d(2027, 4, 29)), "Absicht"); code(err) != codes.FailedPrecondition || refusal(err) != "overlap" {
		t.Errorf("she saves an overlap: %v", err)
	}
	// Epoch 2 has released offerings: its days are the school admin's.
	list, err := svc.ListEpochs(c.petra, &epochsv1.ListEpochsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := save(c.petra, c.epoch2, list.Epochs[1].Dates, ""); code(err) != codes.FailedPrecondition || refusal(err) != "released" {
		t.Errorf("she moves an epoch with a released offering: %v", err)
	}
	// Two epochs of the same days at the same moment: one is made.
	other := dates(d(2027, 2, 22), d(2027, 2, 26))
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = save(c.petra, "", other, "") })
	}
	wg.Wait()
	if n := c.count(`SELECT count(*)::integer FROM epochs WHERE lower(active_period) = '2027-02-22'`); n != 1 {
		t.Errorf("%d epochs of the same days: %v", n, errs)
	}
	// Naming: the school's team alone; whoever is added or removed hears it once.
	name := func(ids ...string) error {
		return second(c.copies.SaveEpochPreparers(c.admin, c.preparers(ids...)))
	}
	for _, bad := range []string{"petra", c.noraUser, key()} {
		if err := name(c.petraID, bad); code(err) != codes.InvalidArgument || refusal(err) != "user_ids" {
			t.Errorf("%s is named: %v", bad, err)
		}
	}
	// Two school admins: who saves an older list changes nothing.
	late := c.preparers(c.petraID, c.lukasID)
	if err := name(c.lukasID); err != nil {
		t.Fatal(err)
	}
	if a, b, n := c.notices(c.petraID, plans.KindPreparerRemoved), c.notices(c.lukasID, plans.KindPreparerNamed), c.notices(c.petraID, plans.KindPreparerNamed); a != 1 || b != 1 || n != 1 {
		t.Errorf("told: %d %d %d", a, b, n)
	}
	if _, err := c.copies.ListEpochCopies(c.petra, &epochsv1.ListEpochCopiesRequest{}); code(err) != codes.PermissionDenied {
		t.Errorf("she prepares no more: %v", err)
	}
	if got, err := c.copies.ListEpochCopies(c.admin, &epochsv1.ListEpochCopiesRequest{}); err != nil || !got.Admin || len(got.Candidates) < 3 || len(got.Preparers) != 1 {
		t.Errorf("the school admin: %v %v", got, err)
	}
	if _, err := c.copies.SaveEpochPreparers(c.admin, late); code(err) != codes.Aborted || refusal(err) != "stale" {
		t.Errorf("an older list is saved: %v", err)
	}
	if n := c.count(`SELECT count(*)::integer FROM epoch_preparers`); n != 1 {
		t.Errorf("%d persons are named", n)
	}
	// With her last role of the team the right ends, and it does not come back with a new role; another role beside it changes nothing.
	open := c.preparers(c.petraID)
	c.exec(`UPDATE users SET roles = roles | 32 WHERE user_id = $1::uuid`, c.lukasID)
	if n := c.count(`SELECT count(*)::integer FROM epoch_preparers`); n != 1 {
		t.Error("another role takes the right away")
	}
	roles := c.count(`SELECT roles FROM users WHERE user_id = $1::uuid`, c.lukasID)
	c.exec(`UPDATE users SET roles = 32 WHERE user_id = $1::uuid`, c.lukasID)
	c.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, c.lukasID, roles)
	if n := c.count(`SELECT count(*)::integer FROM epoch_preparers`); n != 0 {
		t.Error("the right came back with the role")
	}
	if _, err := c.copies.SaveEpochPreparers(c.admin, open); refusal(err) != "stale" {
		t.Errorf("the list from before she left: %v", err)
	}
}

// @UJ-14.E39
// A teacher takes over one offering with its children, sees her list and nobody else's, and a release that needs a reason names whom.
func TestTakenAlong_singleOffering(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	owner := c.as(c.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Theater'`))
	copyOne := func(with bool) *epochsv1.CopyOfferingResponse {
		t.Helper()
		got, err := c.off.CopyOffering(owner, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: c.theater, EpochId: c.epoch3, WithEnrolments: with})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := copyOne(true)
	if got.Taken != 3 || got.Offering.TakenAlong != 3 || !got.Offering.CopiesEnrolments {
		t.Fatalf("the copy: %v", got)
	}
	id := got.Offering.Id
	taken := func(ctx context.Context) string {
		t.Helper()
		list, err := c.copies.GetTakenAlong(ctx, &epochsv1.GetTakenAlongRequest{EpochId: c.epoch3})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, o := range list.Offerings {
			for _, x := range o.Children {
				out = append(out, strings.Fields(x.Name)[0])
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	names := strings.Fields(c.id(`SELECT string_agg(first_name, ' ' ORDER BY first_name) FROM students WHERE student_id = ANY($1::uuid[])`, c.three))
	slices.Sort(names)
	for who, ctx := range map[string]context.Context{"her teacher": owner, "the coach": c.lukas, "the named person": c.petra, "the school admin": c.admin} {
		if got := taken(ctx); got != strings.Join(names, " ") {
			t.Errorf("%s sees %q, want %q", who, got, names)
		}
	}
	stranger := c.simon
	if got := taken(stranger); got != "" {
		t.Errorf("another teacher sees %q", got)
	}
	for name, err := range map[string]error{
		"another teacher":         second(c.change(stranger, id, c.mael, false)),
		"no such offering":        second(c.change(c.admin, key(), c.mael, false)),
		"no such child":           second(c.change(c.admin, id, key(), true)),
		"no offering":             second(c.change(c.admin, "x", c.mael, true)),
		"no child":                second(c.change(c.admin, id, "x", true)),
		"no epoch":                second(c.copies.GetTakenAlong(c.admin, &epochsv1.GetTakenAlongRequest{EpochId: "x"})),
		"an epoch there is not":   second(c.copies.GetTakenAlong(c.admin, &epochsv1.GetTakenAlongRequest{EpochId: key()})),
		"an offering without one": second(c.change(owner, c.pottery, c.mael, false)),
	} {
		if code(err) != codes.NotFound && code(err) != codes.InvalidArgument && code(err) != codes.FailedPrecondition {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An agreement is needed: the release waits for a reason and names the children.
	c.exec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Theater'`)
	held := c.release(owner, id, "")
	if !slices.Contains(held.Warnings, "TAKEN_ALONG") || len(held.TakenAlong) != 3 || held.TakenAlong[0].Name == "" || !slices.Contains(held.TakenAlong[0].Warnings, "RULE_AGREEMENT") || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("the held release: %v", held)
	}
	if n := c.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid`, id); n != 0 {
		t.Errorf("a held release enrolled %d", n)
	}
	if done := c.release(owner, id, "besprochen"); done.Enrolled != 3 {
		t.Errorf("the release with a reason: %v", done)
	}
	// A family that picks the offering herself sees it from then on: hers, as it would have been without the copy (an agreement is still to be made).
	c.clock.Set(time.Date(2026, 12, 8, 10, 0, 0, 0, clock.Zurich))
	picked, err := c.enrol(c.noraCtx, id, "")
	if err != nil || picked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(picked.Enrolment.Warnings, "RULE_AGREEMENT") {
		t.Fatalf("her own pick: %v %v", picked, err)
	}
	if n, quiet := c.inPlan(c.noraCtx, c.nora); n != 1 || quiet {
		t.Errorf("she sees %d after her own pick, marked %v", n, quiet)
	}
	if n := c.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND quiet`, id); n != 2 {
		t.Errorf("%d of the others are unseen, want 2", n)
	}
	// Without the setting of the level nobody comes along, also when a call asks for it.
	c.copyRule(c.noraLevel, false)
	c.copyRule(c.leoLevel, false)
	if got := copyOne(true); got.Taken != 0 || got.NotTaken != 0 || got.Offering.CopiesEnrolments {
		t.Errorf("a level that copies none: %v", got)
	}
}

// A plan with nothing but what came with the copy is empty for the family: that the coach sends it back is nothing it hears of. With an entry of her own it is.
func TestTakenAlong_returnedPlan(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	if _, err := c.copyEpoch(c.petra, true); err != nil {
		t.Fatal(err)
	}
	c.release(c.admin, c.draft("Töpfern"), "besprochen")
	mirjam := c.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id WHERE sg.student_id = $1::uuid AND u.first_name = 'Mirjam'`, c.nora)
	nora := c.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, c.nora)
	told := func() int { return c.notices(mirjam, plans.KindPlanReturned) + c.notices(nora, plans.KindPlanReturned) }
	back := func() {
		t.Helper()
		c.exec(`UPDATE epoch_plans SET state = 'SUBMITTED', submitted_at = '2026-10-06' WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, c.nora, c.epoch3)
		if _, err := c.coach.ReturnPlan(c.lukas, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: c.nora, EpochId: c.epoch3, Note: "Bitte noch einmal ansehen."}); err != nil {
			t.Fatal(err)
		}
	}
	back()
	if n := told(); n != 0 {
		t.Errorf("the family has %d notices about a plan that is empty for it", n)
	}
	c.exec(`UPDATE enrolments SET quiet = false WHERE offering_id = $1::uuid`, c.draft("Töpfern"))
	back()
	if n := told(); n != 2 {
		t.Errorf("the family has %d notices about its plan, want one each", n)
	}
}

// Whoever copies hears the number of the children the list shows her: her own child, and one a pickup restriction keeps from her, are in neither.
func TestTakenAlong_countsWhatIsListed(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	c.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
		INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, c.petraID, c.leo)
	c.exec(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		VALUES ($1::uuid, 'Petra Lang', $2::uuid, 'KESB', '[2026-08-01,)', '2026-08-01')`, c.mael, c.petraID)
	got, err := c.copyEpoch(c.petra, true)
	if err != nil || got.Copied != 2 {
		t.Fatalf("the copy: %v %v", got, err)
	}
	listed := 0
	list, err := c.copies.GetTakenAlong(c.petra, &epochsv1.GetTakenAlongRequest{EpochId: c.epoch3})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range list.Offerings {
		listed += len(o.Children)
	}
	if int(got.Taken+got.NotTaken) != listed || listed != 2 {
		t.Errorf("%d taken and %d not, %d listed; want 2", got.Taken, got.NotTaken, listed)
	}
	if n := c.count(`SELECT count(*)::integer FROM taken_along`); n != 6 {
		t.Errorf("%d children stand beside the drafts, want all 6", n)
	}
}

// The notices of the copy name no child, in any language.
func TestEpochCopyRenderers(t *testing.T) {
	t.Parallel()
	r := plans.EpochCopyRenderers()
	for _, kind := range []string{plans.KindTakenAlong, plans.KindTakenDropped, plans.KindEpochCopyUndone, plans.KindPreparerNamed, plans.KindPreparerRemoved} {
		for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			v := notify.View{Kind: kind, RelatedID: "e", By: "Karin Tobler (Schulleitung)", Params: notify.Params{Before: "Theater", After: "4", Subject: "2"}}
			got := r[kind].Render(l, v)
			if got.What == "" || strings.Contains(got.What, "{") {
				t.Errorf("%s in %s: %+v", kind, l, got)
			}
		}
	}
}
