package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Who enrols the students of each level (issue #423; REQ-CUST-ACAD-085; UJ-02.S101, S102, E101). Nora has a login, Leo has
// none; Mirjam is their mother, Lukas Meier coaches both.

type ruleSite struct {
	*coachSite
	rules               *plans.EnrolmentRuleService
	leo                 string
	noraLevel, leoLevel string
}

func newRuleSite(t *testing.T) *ruleSite {
	t.Helper()
	return newRuleSiteOn(t, newSite(t))
}

func newRuleSiteOn(t *testing.T, s *site) *ruleSite {
	t.Helper()
	c := newCoachSiteOn(t, s)
	r := &ruleSite{coachSite: c, rules: plans.NewEnrolmentRuleService(c.site.svc)}
	r.leo = c.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	level := func(student string) string {
		return c.id(`SELECT student_level_id($1::uuid, $2::date, $2::date)::text`, student, c.clock.Now().Format("2006-01-02"))
	}
	r.noraLevel, r.leoLevel = level(c.nora), level(r.leo)
	return r
}

func (r *ruleSite) set(level string, student, guardians bool) {
	r.t.Helper()
	if _, err := r.rules.SaveEnrolmentRule(r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: level, Student: &student, Guardians: &guardians}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *ruleSite) enrolFor(ctx context.Context, student, offering string) error {
	return second(r.site.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: offering}))
}

func TestEnrolmentRules_whoEnrols(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	first := r.offer("Töpfern", 1, 1, 1, 0, true)
	plan := func(ctx context.Context, student string) *epochsv1.GetPlanResponse {
		t.Helper()
		got, err := r.site.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: student})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const student, guardian, coach = epochsv1.EnrolledBy_ENROLLED_BY_STUDENT, epochsv1.EnrolledBy_ENROLLED_BY_GUARDIAN, epochsv1.EnrolledBy_ENROLLED_BY_COACH
	check := func(name string, wantNora, wantLeo epochsv1.EnrolledBy) {
		t.Helper()
		for _, c := range []struct {
			who     string
			ctx     context.Context
			student string
			by      epochsv1.EnrolledBy
			acts    bool
		}{
			{"Nora", r.noraCtx, r.nora, wantNora, wantNora == student},
			{"Mirjam for Nora", r.mirjam, r.nora, wantNora, wantNora == guardian},
			{"Mirjam for Leo", r.mirjam, r.leo, wantLeo, wantLeo == guardian},
			{"the coach for Nora", r.lukas, r.nora, wantNora, true},
			{"the coach for Leo", r.lukas, r.leo, wantLeo, true},
			{"the school admin for Leo", r.admin, r.leo, wantLeo, true},
		} {
			got := plan(c.ctx, c.student)
			if got.CanAct != c.acts || got.EnrolledBy != c.by || got.CoachUserId != r.lukasID {
				t.Errorf("%s, %s: may change %v, enrolled by %s, coach %q", name, c.who, got.CanAct, got.EnrolledBy, got.CoachUserId)
			}
			found, err := r.site.svc.SearchOfferings(c.ctx, &epochsv1.SearchOfferingsRequest{StudentId: c.student})
			if err != nil || found.CanAct != c.acts || found.EnrolledBy != c.by || found.CoachUserId != r.lukasID {
				t.Errorf("%s, %s, the search: %v %s %v", name, c.who, found.GetCanAct(), found.GetEnrolledBy(), err)
			}
			info, err := r.site.svc.GetOfferingInfo(c.ctx, &epochsv1.GetOfferingInfoRequest{StudentId: c.student, OfferingId: first})
			if err != nil || info.CanAct != c.acts || info.EnrolledBy != c.by || info.CoachUserId != r.lukasID {
				t.Errorf("%s, %s, the offering: %v %s %v", name, c.who, info.GetCanAct(), info.GetEnrolledBy(), err)
			}
		}
	}
	// Without a rule it is as it was: Nora herself, Mirjam for the child without a login.
	check("no rule", student, guardian)
	if err := r.enrolFor(r.mirjam, r.leo, first); err != nil {
		t.Fatal(err)
	}
	// She took one back herself, to undo it later.
	if err := r.enrolFor(r.mirjam, r.leo, r.offer("Theater", 5, 1, 1, 0, true)); err != nil {
		t.Fatal(err)
	}
	taken := ""
	for _, en := range plan(r.mirjam, r.leo).Plan.Enrolments {
		if en.OfferingId != first {
			taken = en.Id
		}
	}
	gone, err := r.site.svc.RemoveEnrolments(r.mirjam, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, EnrolmentIds: []string{taken}})
	if err != nil {
		t.Fatal(err)
	}
	// The partner school's setting: the Oberstufe herself, else the coach, the guardians nowhere.
	r.set(r.noraLevel, true, false)
	r.set(r.leoLevel, false, false)
	check("the partner school", student, coach)
	// What was enrolled stays; every change of the family is refused on the server.
	leos := plan(r.mirjam, r.leo).Plan
	if len(leos.Enrolments) != 1 || leos.Enrolments[0].OfferingId != first {
		t.Fatalf("what Mirjam enrolled before: %v", leos.Enrolments)
	}
	second1 := r.offer("Zeichnen", 3, 2, 2, 0, true)
	refused := func(name string, err error) {
		t.Helper()
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v, want PERMISSION_DENIED", name, err)
		}
	}
	enrolment := leos.Enrolments[0].Id
	self := plans.NewSelfModuleService(r.site.svc)
	fields := &epochsv1.SelfModuleFields{Title: "Vogelhaus", Goals: "Ein Haus bauen", Commitments: "Jeden Tag", WorkloadTenths: 10}
	refused("enrol", r.enrolFor(r.mirjam, r.leo, second1))
	refused("replace", second(r.site.svc.Enrol(r.mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: second1, ReplaceEnrolmentId: enrolment})))
	refused("a trial", second(r.site.svc.Enrol(r.mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: second1, Trial: true})))
	refused("a series", second(r.site.svc.EnrolSeries(r.mirjam, &epochsv1.EnrolSeriesRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: second1, FromEpochNumber: 2})))
	refused("the alternative", second(r.site.svc.SetAlternative(r.mirjam, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), StudentId: r.leo, EnrolmentId: enrolment})))
	refused("the end of a trial", second(r.site.svc.ConvertTrial(r.mirjam, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), StudentId: r.leo, EnrolmentId: enrolment})))
	refused("undo", second(r.site.svc.RestoreEnrolments(r.mirjam, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, RemovalId: gone.RemovalId})))
	refused("withdraw", second(r.site.svc.Withdraw(r.mirjam, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: r.leo, EnrolmentId: enrolment})))
	refused("remove", second(r.site.svc.RemoveEnrolments(r.mirjam, &epochsv1.RemoveEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, EnrolmentIds: []string{enrolment}})))
	refused("submit", second(r.site.svc.SubmitPlan(r.mirjam, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: r.leo})))
	refused("propose", second(self.ProposeSelfModule(r.mirjam, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: r.leo, Fields: fields})))
	// A child with a login on such a level reads only, too.
	r.set(r.noraLevel, false, false)
	check("only the coach", coach, coach)
	refused("Nora enrols", r.enrolFor(r.noraCtx, "", second1))
	refused("Nora proposes", second(self.ProposeSelfModule(r.noraCtx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), Fields: fields})))
	// The guardians enrol a child who does not herself, also one with a login.
	r.set(r.noraLevel, false, true)
	check("the guardians", guardian, coach)
	if err := r.enrolFor(r.mirjam, r.nora, second1); err != nil {
		t.Errorf("Mirjam enrols Nora: %v", err)
	}
	// Nor do the guardians of an information-only link, whatever the rule.
	r.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, r.nora)
	refused("for information only", r.enrolFor(r.mirjam, r.nora, r.offer("Geografie: Alpen", 4, 2, 2, 0, true)))
}

// The family of a student whom only the coach enrols: one notice at the confirmation, then one per change (PROFILES §3).
func TestEnrolmentRules_theFamilyHearsOnce(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	mirjam := r.user("mirjam@example.ch")
	clay, draw, music := r.offer("Töpfern", 1, 1, 1, 0, true), r.offer("Zeichnen", 1, 1, 1, 0, true), r.offer("Geografie: Alpen", 3, 2, 2, 0, true)
	total := func() int {
		return r.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid`, mirjam)
	}
	// With the family enrolling, each entry of the coach is told, as before.
	if err := r.enrolFor(r.lukas, r.leo, music); err != nil || total() != 1 {
		t.Fatalf("the rule of today: %v, %d notices", err, total())
	}
	r.set(r.leoLevel, false, false)
	if total() != 1 {
		t.Error("the setting told somebody")
	}
	coach := plans.NewCoachService(r.site.svc)
	self := plans.NewSelfModuleService(r.site.svc)
	if err := r.enrolFor(r.lukas, r.leo, clay); err != nil {
		t.Fatal(err)
	}
	// The coach records a self module, which counts at once.
	made, err := self.ProposeSelfModule(r.lukas, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: r.leo,
		Fields: &epochsv1.SelfModuleFields{Title: "Vogelhaus", Goals: "Ein Haus bauen", Commitments: "Jeden Tag", WorkloadTenths: 10}})
	if err != nil || made.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED {
		t.Fatalf("the coach's self module: %v %v", made.GetSelfModule(), err)
	}
	if read, err := self.GetSelfModule(r.lukas, &epochsv1.GetSelfModuleRequest{Id: made.SelfModule.Id}); err != nil || !read.CanAct {
		t.Errorf("the coach reads it: %v %v", read.GetCanAct(), err)
	}
	if err := second(self.ProposeSelfModule(r.petra, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: r.leo,
		Fields: &epochsv1.SelfModuleFields{Title: "x", WorkloadTenths: 10}})); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher who is not her coach: %v", err)
	}
	// A trial, which else only the family enters.
	if err := second(r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: r.offer("Theater", 5, 1, 1, 0, true), Trial: true})); err != nil {
		t.Errorf("a trial by the coach: %v", err)
	}
	if err := second(r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.nora, OfferingId: clay, Trial: true})); code(err) != codes.PermissionDenied {
		t.Errorf("a trial of a student who enrols herself: %v", err)
	}
	if err := second(r.site.svc.SubmitPlan(r.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: r.leo})); err != nil {
		t.Fatal(err)
	}
	if total() != 1 {
		t.Fatalf("%d notices before the confirmation, want 1", total())
	}
	if err := second(coach.ConfirmPlan(r.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: r.leo, OverrideReason: "so abgemacht"})); err != nil {
		t.Fatal(err)
	}
	if total() != 2 || r.notices(mirjam, plans.KindPlanConfirmed) != 1 {
		t.Fatalf("the confirmation: %d notices", total())
	}
	// A swap in the confirmed plan is one notice, old → new.
	plan, err := r.site.svc.GetPlan(r.lukas, &epochsv1.GetPlanRequest{StudentId: r.leo})
	if err != nil {
		t.Fatal(err)
	}
	old := ""
	for _, en := range plan.Plan.Enrolments {
		if en.OfferingId == clay {
			old = en.Id
		}
	}
	swap, err := r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: draw, ReplaceEnrolmentId: old})
	if err != nil {
		t.Fatal(err)
	}
	if total() != 3 {
		t.Fatalf("the swap: %d notices, want 3", total())
	}
	// The last notice as protobuf text: the outcome, what came, and what went.
	says := func(name string, came, went string) {
		t.Helper()
		var payload []byte
		if err := r.pool.QueryRow(t.Context(), `SELECT payload FROM notifications WHERE user_id = $1::uuid ORDER BY created_at DESC, notification_id DESC LIMIT 1`, mirjam).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		if text := string(payload); !strings.Contains(text, "behalf_swapped") || strings.Index(text, came) < 0 || strings.Index(text, went) < strings.Index(text, came) {
			t.Errorf("%s says %q", name, text)
		}
	}
	says("the swap", "Zeichnen", "Töpfern")
	// An undo that cannot tell the family is undone as a whole.
	undo := r.plant("notifications", "INSERT")
	if err := second(r.site.svc.RestoreEnrolments(r.lukas, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, RemovalId: swap.RemovalId})); code(err) != codes.Internal {
		t.Errorf("the undo with a failing notice: %v", err)
	}
	undo()
	// Its undo is one notice too, the other way round.
	if back, err := r.site.svc.RestoreEnrolments(r.lukas, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, RemovalId: swap.RemovalId}); err != nil || !back.Modules[0].Back {
		t.Fatalf("the undo: %v %v", back, err)
	}
	if total() != 4 {
		t.Fatalf("the undo of the swap: %d notices, want 4", total())
	}
	says("the undo", "Töpfern", "Zeichnen")
	// The module that comes waits for a decision, as when an undo brings back what the secretary had entered: the notice says so (issue 434).
	agreed := r.offer("Theater", 1, 1, 1, 0, true)
	swapFor := func(from, to string) *epochsv1.EnrolResponse {
		t.Helper()
		got, err := r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: to,
			ReplaceEnrolmentId: r.id(`SELECT enrolment_id::text FROM enrolments WHERE offering_id = $1::uuid AND status IN ('CONFIRMED', 'PENDING')`, from)})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	swapFor(clay, agreed)
	r.exec(`UPDATE enrolments SET status = 'PENDING', warnings = '{RULE_AGREEMENT}', decided_by = NULL, decided_at = NULL WHERE offering_id = $1::uuid`, agreed)
	swapped := swapFor(agreed, clay)
	if back, err := r.site.svc.RestoreEnrolments(r.lukas, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: r.leo, RemovalId: swapped.RemovalId}); err != nil ||
		back.Modules[0].Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("the undo of a waiting module: %v %v", back, err)
	}
	says("the undo of a waiting module", "behalf_swapped_pending", "Töpfern")
	swapFor(agreed, clay)
	told := total()
	// In the confirmed plan a move to another group is told as well.
	group := r.offer("Töpfern", 2, 1, 1, 0, true)
	if err := r.moveLeo(clay, group); err != nil || total() != told+1 {
		t.Fatalf("the move: %v, %d notices, want one more than %d", err, total(), told)
	}
	view := notify.View{Kind: plans.KindStaffEnrolment, Student: &notify.Student{ID: r.leo, FirstName: "Leo", LastName: "Keller", Sight: authz.StudentSight{Guardian: true}},
		Params: notify.Params{Before: "behalf_swapped", After: "Zeichnen", Subject: "Töpfern", Message: "Lukas Meier"}}
	if got := plans.DrawRenderers()[plans.KindStaffEnrolment].Render(i18n.DeCH, view).What; got != "Lukas Meier hat im bestätigten Plan von Leo «Töpfern» durch «Zeichnen» ersetzt." {
		t.Errorf("the swap reads %q", got)
	}
	view.Params.Before = "behalf_swapped_pending"
	if got := plans.DrawRenderers()[plans.KindStaffEnrolment].Render(i18n.DeCH, view).What; !strings.HasSuffix(got, "ersetzt. «Zeichnen» wartet noch auf Entscheid.") {
		t.Errorf("the waiting swap reads %q", got)
	}
	view.Params = notify.Params{Before: "2"}
	if got := plans.CoachRenderers()[plans.KindPlanConfirmed].Render(i18n.DeCH, view); got.Link != "/?epoch=2&student="+r.leo {
		t.Errorf("the confirmation leads to %q", got.Link)
	}
}

func (r *ruleSite) moveLeo(from, to string) error {
	return second(plans.NewAdminService(r.site.svc).MoveEnrolment(r.admin, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: from, StudentId: r.leo,
		TargetOfferingId: to, Reason: "Gruppen ausgeglichen"}))
}

// Before the coach confirms the plan the family hears nothing of a move either; the coach and the teachers do, also about their own child, and
// what the student wrote into her plan moves along.
func TestEnrolmentRules_aMoveBeforeTheConfirmation(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	r.set(r.leoLevel, false, false)
	mirjam := r.user("mirjam@example.ch")
	from, to := r.offer("Töpfern", 1, 1, 1, 0, true), r.offer("Töpfern", 2, 1, 1, 0, true)
	if err := r.enrolFor(r.lukas, r.leo, from); err != nil {
		t.Fatal(err)
	}
	r.exec(`INSERT INTO plan_texts (enrolment_id, text, updated_by, updated_at) SELECT enrolment_id, 'Schalen', $2::uuid, '2026-10-06T10:00:00Z' FROM enrolments WHERE offering_id = $1::uuid`, from, r.lukasID)
	if err := r.moveLeo(from, to); err != nil {
		t.Fatal(err)
	}
	ruth := r.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	if r.notices(mirjam, plans.KindMoved) != 0 || r.notices(r.lukasID, plans.KindMoved) != 1 || r.notices(ruth, plans.KindMoved) != 1 {
		t.Errorf("told: mother %d, coach %d, teacher %d", r.notices(mirjam, plans.KindMoved), r.notices(r.lukasID, plans.KindMoved), r.notices(ruth, plans.KindMoved))
	}
	if n := r.count(`SELECT count(*)::integer FROM plan_texts t JOIN enrolments en USING (enrolment_id) WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND t.text = 'Schalen'`, to); n != 1 {
		t.Errorf("%d texts moved along", n)
	}
	// Ruth is Leo's guardian too: she hears of it as the teacher.
	r.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
		INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, ruth, r.leo)
	if err := r.moveLeo(to, from); err != nil || r.notices(ruth, plans.KindMoved) != 2 {
		t.Errorf("the teacher who is his mother: %v, %d notices", err, r.notices(ruth, plans.KindMoved))
	}
}

// A child without a coach whom only a coach enrols is the office's: it hears that the window opens, that the plan is missing and what the draw
// gave, and each notice leads where it can act.
func TestEnrolmentRules_withoutACoachTheOfficeHears(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	r.set(r.leoLevel, false, false)
	r.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, r.leo)
	r.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid ORDER BY active_period DESC LIMIT 1)`, r.leo)
	office := r.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	epoch, closes := r.closes()
	e, err := catalog.Get(t.Context(), r.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	opens, _ := e.Window()
	if err := r.site.svc.OpenJob(t.Context(), jobs.Job{Payload: jobPayload(t, r.site, epoch, opens)}); err != nil || r.notices(office, plans.KindEnrolmentOpen) != 1 {
		t.Errorf("the window opens: %v, %d", err, r.notices(office, plans.KindEnrolmentOpen))
	}
	// The reminder before the epoch: Leo's plan is missing, and the office reads his name.
	at := catalog.PlanReminderAt(e.Dates)
	now := r.clock.Now()
	r.clock.Set(at.Add(time.Hour))
	if err := r.site.svc.PlanReminderJob(t.Context(), jobs.Job{Payload: jobPayload(t, r.site, epoch, at)}); err != nil {
		t.Fatal(err)
	}
	if n := r.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND convert_from(payload, 'UTF8') LIKE '%Leo Keller%'`, office, plans.KindPlansUnconfirmed); n != 1 {
		t.Errorf("the missing plan: %d notices to the office", n)
	}
	r.clock.Set(now)
	// Without the notices neither job is done: they run again later.
	undo := r.plant("notifications", "INSERT")
	if err := r.site.svc.OpenJob(t.Context(), jobs.Job{Payload: jobPayload(t, r.site, epoch, opens)}); err == nil {
		t.Error("the opening passed without its notices")
	}
	undo()
	limited := r.offer("Töpfern", 2, 4, 4, 1, true)
	for _, st := range []string{r.leo, r.nora} {
		if err := second(r.site.svc.Enrol(r.admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: st, OfferingId: limited})); err != nil {
			t.Fatal(err)
		}
	}
	r.exec(`UPDATE enrolments SET status = 'REQUESTED' WHERE offering_id = $1::uuid`, limited)
	if err := r.draw(closes); err != nil {
		t.Fatal(err)
	}
	if n := r.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND subject_id = $3::uuid`, office, plans.KindDrawResult, r.leo); n != 1 {
		t.Errorf("the draw: %d notices about Leo", n)
	}
	reader := authz.Subject{UserID: office, Roles: authz.RoleSecretary}
	view := notify.View{Student: &notify.Student{ID: r.leo, FirstName: "Leo", LastName: "Keller", Sight: authz.StudentSight{Enrolled: true}}, Reader: reader,
		RelatedID: r.leo, Params: notify.Params{Before: "2", After: "x", Subject: epoch}}
	coach := view
	coach.Reader.Roles = authz.RoleTeacher
	for name, c := range map[string]struct{ got, want string }{
		"the draw, office":      {plans.DrawRenderers()[plans.KindDrawResult].Render(i18n.DeCH, view).Link, "/plan?student=" + r.leo},
		"the draw, coach":       {plans.DrawRenderers()[plans.KindDrawResult].Render(i18n.DeCH, coach).Link, "/coachees?student=" + r.leo},
		"the opening, office":   {plans.Renderer().Render(i18n.DeCH, view).Link, "/modules/enrolments"},
		"the opening, coach":    {plans.Renderer().Render(i18n.DeCH, coach).Link, "/coachees"},
		"no plan, office":       {plans.CoachReminderRenderers()[plans.KindPlansUnconfirmed].Render(i18n.DeCH, view).Link, "/plan?student=" + r.leo},
		"no plan, coach":        {plans.CoachReminderRenderers()[plans.KindPlansUnconfirmed].Render(i18n.DeCH, coach).Link, "/coachees?epoch=" + epoch + "&student=" + r.leo},
		"the opening, a family": {plans.Renderer().Render(i18n.DeCH, notify.View{Reader: authz.Subject{Roles: authz.RoleGuardian | authz.RoleTeacher}}).Link, "/plan"},
	} {
		if c.got != c.want {
			t.Errorf("%s leads to %q, want %q", name, c.got, c.want)
		}
	}
	view.RelatedID = ""
	if got := plans.CoachReminderRenderers()[plans.KindPlansUnconfirmed].Render(i18n.DeCH, view).Link; got != "/modules/enrolments?epoch="+epoch {
		t.Errorf("several missing plans lead the office to %q", got)
	}
}

func TestEnrolmentRules_setting(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	list := func() []*epochsv1.EnrolmentRule {
		got, err := r.rules.ListEnrolmentRules(r.admin, &epochsv1.ListEnrolmentRulesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Rules
	}
	for _, l := range list() {
		if !l.Student || !l.Guardians || l.Name == "" {
			t.Errorf("the default of %s: %v %v", l.Name, l.Student, l.Guardians)
		}
	}
	rows := func() int {
		return r.count(`SELECT count(*)::integer FROM admin_audit_log WHERE field IN ('epoch_enrol_student', 'epoch_enrol_guardians')`)
	}
	save := func(ctx context.Context, req *epochsv1.SaveEnrolmentRuleRequest) error {
		return second(r.rules.SaveEnrolmentRule(ctx, req))
	}
	// Only the field that is sent changes; the same again writes nothing.
	for range 2 {
		if err := save(r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: r.leoLevel, Guardians: proto.Bool(false)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range list() {
		if l.Student != true || l.Guardians != (l.LevelId != r.leoLevel) {
			t.Errorf("%s: %v %v", l.Name, l.Student, l.Guardians)
		}
	}
	if rows() != 1 {
		t.Errorf("%d audit rows, want 1", rows())
	}
	for _, c := range []struct {
		name string
		ctx  context.Context
		req  *epochsv1.SaveEnrolmentRuleRequest
		want codes.Code
	}{
		{"a teacher", r.lukas, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: r.leoLevel, Student: proto.Bool(false)}, codes.PermissionDenied},
		{"no session", context.Background(), &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: r.leoLevel, Student: proto.Bool(false)}, codes.Unauthenticated},
		{"no level", r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: "x", Student: proto.Bool(false)}, codes.InvalidArgument},
		{"an unknown level", r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: key(), Student: proto.Bool(false)}, codes.NotFound},
		{"nothing to change", r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: r.leoLevel}, codes.InvalidArgument},
	} {
		if err := save(c.ctx, c.req); code(err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
	for name, ctx := range map[string]context.Context{"a teacher": r.lukas, "no session": context.Background()} {
		if _, err := r.rules.ListEnrolmentRules(ctx, &epochsv1.ListEnrolmentRulesRequest{}); err == nil {
			t.Errorf("%s lists the rules", name)
		}
	}
	if rows() != 1 {
		t.Errorf("%d audit rows after the refusals", rows())
	}
}

// Where only the coach enrols, she and not the family hears that the window opens, that plans are missing and what the draw gave.
func TestEnrolmentRules_theCoachIsAskedAndTold(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	for _, id := range strings.Split(r.id(`SELECT string_agg(level_id::text, ',') FROM school_levels`), ",") {
		r.set(id, false, false)
	}
	families := func(kind string) int {
		return r.count(`SELECT count(*)::integer FROM notifications n WHERE kind = $1 AND (EXISTS (SELECT 1 FROM students s WHERE s.user_id = n.user_id)
			OR EXISTS (SELECT 1 FROM guardians g WHERE g.user_id = n.user_id))`, kind)
	}
	epoch, closes := r.closes()
	e, err := catalog.Get(t.Context(), r.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	opens, _ := e.Window()
	if err := r.site.svc.OpenJob(t.Context(), jobs.Job{Payload: jobPayload(t, r.site, epoch, opens)}); err != nil {
		t.Fatal(err)
	}
	if families(plans.KindEnrolmentOpen) != 0 || r.notices(r.lukasID, plans.KindEnrolmentOpen) != 1 {
		t.Errorf("the window opens: %d of the families, %d to the coach", families(plans.KindEnrolmentOpen), r.notices(r.lukasID, plans.KindEnrolmentOpen))
	}
	sent, err := plans.NewAdminService(r.site.svc).SendPlanReminder(r.admin, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: epoch})
	if err != nil || sent.Reminder.Students != 0 || sent.Reminder.Coaches == 0 {
		t.Errorf("the reminder: %v %v", sent.GetReminder(), err)
	}
	if families(plans.KindPlanReminder) != 0 || r.notices(r.lukasID, plans.KindPlansWaiting) != 1 {
		t.Error("the reminder reached a family, or not the coach")
	}
	// One place, asked for twice by the coach: the draw gives it to one, and she hears both results, each once.
	limited := r.offer("Töpfern", 2, 4, 4, 1, true)
	for _, st := range []string{r.leo, r.nora} {
		if err := r.enrolFor(r.lukas, st, limited); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.draw(closes); err != nil {
		t.Fatal(err)
	}
	// One place, one on the waitlist: one notice for each of the two, not a third that says the same.
	if families(plans.KindDrawResult) != 0 || r.notices(r.lukasID, plans.KindDrawResult) != 1 || r.notices(r.lukasID, plans.KindDrawUnplaced) != 1 {
		t.Errorf("the draw: %d of the families, the coach hears %d results and %d without a place", families(plans.KindDrawResult),
			r.notices(r.lukasID, plans.KindDrawResult), r.notices(r.lukasID, plans.KindDrawUnplaced))
	}
}

// What a guardian proposed before the setting changed stays, and is the coach's to finish: her revision counts at once.
func TestEnrolmentRules_theCoachRevisesASelfModule(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	self := plans.NewSelfModuleService(r.site.svc)
	fields := &epochsv1.SelfModuleFields{Title: "Vogelhaus", Goals: "Ein Haus bauen", Commitments: "Jeden Tag", WorkloadTenths: 10}
	made, err := self.ProposeSelfModule(r.mirjam, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: r.leo, Fields: fields})
	if err != nil || made.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED {
		t.Fatalf("Mirjam proposes: %v %v", made.GetSelfModule(), err)
	}
	if _, err := self.DecideSelfModule(r.lukas, &epochsv1.DecideSelfModuleRequest{IdempotencyKey: key(), Id: made.SelfModule.Id, Comment: "Bitte kürzer"}); err != nil {
		t.Fatal(err)
	}
	r.set(r.leoLevel, false, false)
	again := func(ctx context.Context) (*epochsv1.ResubmitSelfModuleResponse, error) {
		return self.ResubmitSelfModule(ctx, &epochsv1.ResubmitSelfModuleRequest{IdempotencyKey: key(), Id: made.SelfModule.Id, Fields: fields})
	}
	if _, err := again(r.mirjam); code(err) != codes.PermissionDenied {
		t.Errorf("Mirjam revises it: %v", err)
	}
	got, err := again(r.lukas)
	if err != nil || got.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED {
		t.Errorf("the coach revises it: %v %v", got.GetSelfModule(), err)
	}
}

// A write that fails is INTERNAL and leaves the setting, the plan and the texts as they were.
func TestEnrolmentRules_writesThatFail(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	for _, f := range [][2]string{{"level_enrolment_rules", "INSERT"}, {"admin_audit_log", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := r.plant(f[0], f[1])
		if err := second(r.rules.SaveEnrolmentRule(r.admin, &epochsv1.SaveEnrolmentRuleRequest{IdempotencyKey: key(), LevelId: r.leoLevel, Student: proto.Bool(false), Guardians: proto.Bool(false)})); code(err) != codes.Internal {
			t.Errorf("the setting with %v failing: %v", f, err)
		}
		undo()
	}
	if r.count(`SELECT count(*)::integer FROM level_enrolment_rules`) != 0 {
		t.Error("a failed save left a rule")
	}
	r.set(r.leoLevel, false, false)
	clay, draw := r.offer("Töpfern", 1, 1, 1, 0, true), r.offer("Zeichnen", 1, 1, 1, 0, true)
	if err := r.enrolFor(r.lukas, r.leo, clay); err != nil {
		t.Fatal(err)
	}
	coach := plans.NewCoachService(r.site.svc)
	if err := second(r.site.svc.SubmitPlan(r.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: r.leo})); err != nil {
		t.Fatal(err)
	}
	if err := second(coach.ConfirmPlan(r.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: r.leo, OverrideReason: "so abgemacht"})); err != nil {
		t.Fatal(err)
	}
	old := r.id(`SELECT enrolment_id::text FROM enrolments WHERE offering_id = $1::uuid`, clay)
	mirjam := r.user("mirjam@example.ch")
	// The part that only the family hears: the notice of the swap as a whole; the audit rows of what came and of what went.
	for _, f := range [][3]string{{"notifications", "NEW.user_id = '" + mirjam + "'"}, {"admin_audit_log", "NEW.action = 'ENROLLED_ON_BEHALF'"}, {"admin_audit_log", "NEW.action = 'REMOVED_ON_BEHALF'"}} {
		undo := r.plantWhen(f[0], "INSERT", f[1])
		if err := second(r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: draw, ReplaceEnrolmentId: old})); code(err) != codes.Internal {
			t.Errorf("the swap with %s failing (%s): %v", f[0], f[1], err)
		}
		undo()
	}
	if r.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, clay) != 1 {
		t.Error("a failed swap took Töpfern out of the plan")
	}
}
