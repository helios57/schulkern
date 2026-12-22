package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The admin's reminder of slice 2C.5 against a clone of the fixtures: Leo Keller has no login (his mother
// Mirjam acts for him, his father Reto is information only), Nora Keller has one.

func (s *site) noticesAbout(user, kind, student string) int {
	return s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND subject_id = $3::uuid`, user, kind, student)
}

// UJ-02.S5
func TestSendPlanReminder(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	mirjamID, retoID := s.user("mirjam@example.ch"), s.user("reto@example.ch")
	mirjam := s.as(mirjamID)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, leo)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	office := s.staff(authz.RoleSchoolAdmin)
	send := func(ctx context.Context, k string) (*epochsv1.SendPlanReminderResponse, error) {
		return admin.SendPlanReminder(ctx, &epochsv1.SendPlanReminderRequest{IdempotencyKey: k, EpochId: epoch})
	}
	// Only a student with someone to tell counts as reminded: her own account, or a guardian's with custody or
	// academic view, not information only, whose account was invited.
	students := s.count(`
		SELECT count(*)::integer FROM (SELECT DISTINCT student_id FROM student_enrollments WHERE active_period @> $1::date) e
		WHERE EXISTS (SELECT 1 FROM students st JOIN users u ON u.user_id = st.user_id WHERE st.student_id = e.student_id AND u.status <> 'NOT_INVITED')
		   OR EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id JOIN users u ON u.user_id = g.user_id
		              WHERE sg.student_id = e.student_id AND sg.valid_period @> $1::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only AND u.status <> 'NOT_INVITED')`,
		s.clock.Now().Format(time.DateOnly))

	// Only the school admin sends it.
	for name, ctx := range map[string]context.Context{"secretary": s.staff(authz.RoleSecretary), "student": s.as(noraUser), "guardian": mirjam} {
		if _, err := send(ctx, key()); code(err) != codes.PermissionDenied {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := send(context.Background(), key()); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
	if _, err := send(office, "x"); code(err) != codes.InvalidArgument {
		t.Fatal("a bad key")
	}
	if _, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: key()}); code(err) != codes.NotFound {
		t.Fatal("an unknown epoch")
	}
	if _, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad epoch")
	}

	// Leo holds a draft with one pick, Nora no plan: both families are reminded, nobody else is told, and
	// no coach (nothing is submitted yet).
	if _, err := s.svc.Enrol(mirjam, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: math}); err != nil {
		t.Fatal(err)
	}
	if ov, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch}); err != nil || int(ov.RemindableStudents) != students || ov.RemindableCoaches != 0 {
		t.Fatalf("the overview counts who a reminder reaches: %v %v", ov, err)
	}
	k := key()
	first, err := send(office, k)
	if err != nil || first.Reminder == nil || int(first.Reminder.Students) != students || first.Reminder.Coaches != 0 {
		t.Fatalf("the reminder: %v %v", first, err)
	}
	if first.Reminder.SentAt == "" || first.Reminder.SentOn == nil || first.Reminder.SentByName == "" {
		t.Fatalf("the reminder says when and by whom: %v", first.Reminder)
	}
	if s.noticesAbout(noraUser, plans.KindPlanReminder, nora) != 1 || s.noticesAbout(mirjamID, plans.KindPlanReminder, nora) != 1 ||
		s.noticesAbout(mirjamID, plans.KindPlanReminder, leo) != 1 {
		t.Fatal("Nora, her mother and Leo's mother are reminded")
	}
	if s.noticesAbout(retoID, plans.KindPlanReminder, leo) != 0 {
		t.Fatal("an information-only guardian is not reminded")
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2`, coach, plans.KindPlansWaiting) != 0 {
		t.Fatal("no plan is submitted")
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlansWaiting) != 0 {
		t.Fatal("nobody has a submitted plan")
	}
	// The same click sends once; a plan was not touched.
	before := s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlanReminder)
	again, err := send(office, k)
	if err != nil || again.Reminder.Students != first.Reminder.Students ||
		s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlanReminder) != before ||
		s.count(`SELECT count(*)::integer FROM plan_reminders`) != 1 {
		t.Fatalf("a repeated click: %v %v", again, err)
	}
	if got, _ := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || len(got.Plan.Enrolments) != 1 {
		t.Fatalf("nothing is assigned or changed: %v", got)
	}

	// The overview notes it.
	ov, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch})
	if err != nil || ov.Reminder == nil || ov.Reminder.SentAt != first.Reminder.SentAt {
		t.Fatalf("the overview notes the reminder: %v %v", ov, err)
	}

	// Leo submits: the next reminder leaves his family alone and tells his coach once that a plan waits.
	if _, err := s.svc.SubmitPlan(mirjam, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: leo}); err != nil {
		t.Fatal(err)
	}
	if ov, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch}); err != nil || int(ov.RemindableStudents) != students-1 || ov.RemindableCoaches != 1 {
		t.Fatalf("the overview after the submission: %v %v", ov, err)
	}
	// Within the pause another reminder (a new key) is refused, and nothing is sent or recorded.
	s.clock.Advance(time.Minute)
	if _, err := send(office, key()); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "recently_sent" ||
		s.count(`SELECT count(*)::integer FROM plan_reminders`) != 1 {
		t.Fatalf("a reminder a minute after the last one: %v", err)
	}
	s.clock.Advance(plans.ReminderPause)
	second, err := send(office, key())
	if err != nil || int(second.Reminder.Students) != students-1 || second.Reminder.Coaches != 1 {
		t.Fatalf("the second reminder: %v %v", second, err)
	}
	if s.noticesAbout(mirjamID, plans.KindPlanReminder, leo) != 1 || s.noticesAbout(mirjamID, plans.KindPlanReminder, nora) != 2 {
		t.Fatal("a submitted plan's family gets nothing")
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND payload <> ''`, coach, plans.KindPlansWaiting) != 1 {
		t.Fatal("the coach is told that a plan waits")
	}
	if ov, _ := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch}); ov.Reminder.Students != second.Reminder.Students {
		t.Fatal("the overview names the newest reminder")
	}

	// The texts: a guardian reads about the child, the student about herself, the coach the count.
	renderers := plans.ReminderRenderers()
	asGuardian := notify.View{Params: notify.Params{Before: "2"}, Student: &notify.Student{FirstName: "Leo", LastName: "Keller", Sight: authz.StudentSight{Guardian: true}}}
	asStudent := notify.View{Params: notify.Params{Before: "2"}, Student: &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: true}}}
	if got := renderers[plans.KindPlanReminder].Render(i18n.DeCH, asGuardian); got.Link != "/plan" || got.What != "Der Plan von Leo für Epoche 2 fehlt noch oder ist ein Entwurf. Bitte reicht ihn ein, damit der Coach ihn bestätigen kann." {
		t.Errorf("guardian: %+v", got)
	}
	if got := renderers[plans.KindPlanReminder].Render(i18n.En, asStudent); got.What != "Your plan for epoch 2 is still missing or a draft. Please submit it so that the coach can confirm it." {
		t.Errorf("student: %+v", got)
	}
	if got := renderers[plans.KindPlanReminder].Render(i18n.DeCH, notify.View{}); got.What != "" || got.Topic == "" {
		t.Errorf("no student: %+v", got)
	}
	if got := renderers[plans.KindPlansWaiting].Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "2", After: "1"}}); got.Link != "/coachees" || got.What != "Pläne für Epoche 2 warten auf dich, zum Einschreiben oder Bestätigen: 1." {
		t.Errorf("coach: %+v", got)
	}
}

// A failing write or read rolls the reminder back and answers INTERNAL; the people pages answer an error
// for an unreadable epoch table, never a card.
func TestSendPlanReminder_failures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	office := s.staff(authz.RoleSchoolAdmin)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	send := func() error {
		_, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: epoch})
		return err
	}
	for _, table := range []string{"plan_reminders", "notifications", "domain_events"} {
		undo := s.plant(table, "INSERT")
		if err := send(); code(err) != codes.Internal {
			t.Errorf("%s: %v", table, err)
		}
		undo()
	}
	if s.count(`SELECT count(*)::integer FROM plan_reminders`) != 0 || s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlanReminder) != 0 {
		t.Fatal("a failed reminder leaves nothing")
	}
	for _, table := range []string{"epoch_plans", "student_guardians", "epochs"} {
		if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
			t.Fatal(err)
		}
		if err := send(); code(err) != codes.Internal {
			t.Errorf("without %s: %v", table, err)
		}
		if _, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch}); code(err) != codes.Internal {
			t.Errorf("overview without %s: %v", table, err)
		}
		if _, err := (plans.Facts{}).Enrolment(context.Background(), s.pool, s.clock.Now()); err == nil && table == "epochs" {
			t.Errorf("a card without %s", table)
		}
		if _, err := (plans.Facts{}).Plan(context.Background(), s.pool, s.clock.Now(), key()); err == nil && table == "epochs" {
			t.Errorf("a plan without %s", table)
		}
		if _, err := s.pool.Exec(context.Background(), `ALTER TABLE gone_`+table+` RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
	// An epoch that is over, and one whose window has not opened, is not reminded.
	now := s.clock.Now()
	for name, c := range map[string]struct {
		number int
		at     time.Time
	}{"window not open": {4, now}, "done": {1, time.Date(2026, 10, 12, 10, 0, 0, 0, clock.Zurich)}} {
		s.clock.Set(c.at)
		id := s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, c.number)
		if _, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: id}); code(err) != codes.FailedPrecondition {
			t.Errorf("%s: %v", name, err)
		}
	}
	s.clock.Set(now)
	// Nobody reachable: no account of any family can be told, so nothing is written.
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE user_id IN (SELECT user_id FROM students WHERE user_id IS NOT NULL UNION SELECT user_id FROM guardians WHERE user_id IS NOT NULL)`)
	if err := send(); code(err) != codes.FailedPrecondition {
		t.Fatalf("nobody can be told: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM plan_reminders`) != 0 {
		t.Fatal("a reminder that reached nobody is not recorded")
	}
	// Nobody to remind: every student holds a confirmed plan.
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at)
	        SELECT DISTINCT student_id, $1::uuid, 'CONFIRMED', 22, 24, $3::timestamptz, $3::timestamptz FROM student_enrollments WHERE active_period @> $2::date`, epoch, s.clock.Now().Format(time.DateOnly), s.clock.Now())
	if err := send(); code(err) != codes.FailedPrecondition {
		t.Fatalf("nobody: %v", err)
	}
}

// Two admins sending at once: the sends of an epoch run one after the other, so exactly one goes out and
// the other is refused as recently sent.
func TestSendPlanReminder_parallelSendsOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	office := s.staff(authz.RoleSchoolAdmin)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	send := func() error {
		_, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: epoch})
		return err
	}
	a, b := both(send, send)
	if (a == nil) == (b == nil) {
		t.Fatalf("exactly one send goes out: %v and %v", a, b)
	}
	refused := a
	if a == nil {
		refused = b
	}
	if code(refused) != codes.FailedPrecondition || status.Convert(refused).Message() != "recently_sent" {
		t.Fatalf("the other is refused as recently sent: %v", refused)
	}
	if s.count(`SELECT count(*)::integer FROM plan_reminders`) != 1 {
		t.Fatal("one reminder is recorded")
	}
}
