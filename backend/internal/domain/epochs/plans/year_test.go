package plans_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// offerIn is offer for the epoch with the number (the window of Epoch 3 and later has not opened on the day of the site).
func (s *site) offerInEpoch(epochNumber int, module string, weekday, first, last, max int) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, epochNumber),
			Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last), MaxParticipants: int32(max)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id
}

// yearPlanning sets (nil: clears) the date of the year planning as the school admin.
func (s *site) yearPlanning(date *commonv1.LocalDate) {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	if _, err := catalog.NewServiceOn(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil))).SetYearPlanningDate(admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), Date: date}); err != nil {
		s.t.Fatal(err)
	}
}

// UJ-15.S40 UJ-15.E29 UJ-17.E63 (Go side): from the date of the year planning every epoch whose window has not closed takes
// enrolments before its window opens, as inside it: no window_not_open, a pick without a maximum is CONFIRMED at once, one
// with a maximum REQUESTED until the draw of its own epoch at its own window close; a closed window keeps WINDOW_CLOSED;
// each epoch has its own plan, a confirmed plan stops only its own epoch; clearing the date keeps every enrolment.
func TestEnrol_yearPlanning(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	free := s.offerInEpoch(4, "Zeichnen", 2, 3, 3, 0)
	limited := s.offerInEpoch(3, "Töpfern", 2, 4, 4, 1)
	plain := s.offerInEpoch(3, "Mathematik: Prozentrechnen", 1, 4, 4, 0)
	closed := s.offerInEpoch(1, "Geschichte: Entdeckungen", 1, 2, 2, 0)

	// Without a date a window that has not opened takes nothing.
	if _, err := s.enrol(nora, plain, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("before the date: %v", err)
	}
	e3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{EpochId: e3})
	if err != nil || grid.Epoch.YearPlanningOpen || grid.Epoch.EnrolmentFrom == nil || len(grid.Epochs) != 5 {
		t.Fatalf("the grid of epoch 3 before the date: %v %v", grid.GetEpoch(), err)
	}

	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 10, Day: 6})
	grid, err = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{EpochId: e3})
	if err != nil || !grid.Epoch.YearPlanningOpen {
		t.Fatalf("the grid of epoch 3 from the date: %v %v", grid.GetEpoch(), err)
	}
	if got, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: e3}); err != nil || got.YearPlanningFrom.GetDay() != 6 {
		t.Fatalf("GetPlan: %v %v", got.GetYearPlanningFrom(), err)
	}
	if found, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{EpochId: e3}); err != nil || len(found.Epochs) != 5 || !found.Epoch.YearPlanningOpen {
		t.Fatalf("the search of epoch 3: %v", err)
	}

	// Epoch 3: a pick without a maximum is confirmed at once, one with a maximum waits for the draw of epoch 3.
	got, err := s.enrol(nora, plain, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(got.Enrolment.Warnings) != 0 {
		t.Fatalf("epoch 3, no maximum: %v %v", got, err)
	}
	asked, err := s.enrol(nora, limited, "")
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED || len(asked.Enrolment.Warnings) != 0 {
		t.Fatalf("epoch 3, a maximum: %v %v", asked, err)
	}
	// Epoch 4 is a plan of its own.
	later, err := s.enrol(nora, free, "")
	if err != nil || later.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("epoch 4: %v %v", later, err)
	}
	if n := s.id(`SELECT count(DISTINCT epoch_id)::text FROM epoch_plans WHERE student_id = $1::uuid`, noraID); n != "2" {
		t.Fatalf("a plan per epoch: %s", n)
	}
	// Epoch 1: its window has closed, the year planning changes nothing there.
	late, err := s.enrol(nora, closed, "")
	if err != nil || late.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(late.Enrolment.Warnings, plans.WarnWindowClosed) {
		t.Fatalf("epoch 1: %v %v", late, err)
	}

	// A removal and the same pick again work at once, as inside a window, with no warning.
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: got.Enrolment.Id}); err != nil {
		t.Fatalf("a removal before the window: %v", err)
	}
	again, err := s.enrol(nora, plain, "")
	if err != nil || again.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the same pick again: %v %v", again, err)
	}

	// The draw of epoch 3 runs at the close of epoch 3's own window, not before.
	_, closes := mustGet(t, s, e3).Window()
	s.clock.Set(closes)
	if err := s.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(t, s, e3, closes)}); err != nil {
		t.Fatal(err)
	}
	if st := s.id(`SELECT status FROM enrolments WHERE enrolment_id = $1::uuid`, asked.Enrolment.Id); st != "CONFIRMED" {
		t.Fatalf("the only request of epoch 3 after its draw: %s", st)
	}
	s.clock.Set(time.Date(2026, 10, 6, 10, 0, 0, 0, closes.Location()))

	// Epoch 4's plan, confirmed by the coach, stops the student there and only there.
	s.confirmEpochPlan(nora, noraID, 4)
	refused(t, "a removal in epoch 4", s.withdrawErr(nora, later.Enrolment.Id))
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: again.Enrolment.Id}); err != nil {
		t.Fatalf("epoch 3 is still a draft: %v", err)
	}
	if _, err := s.enrol(nora, plain, ""); err != nil {
		t.Fatalf("epoch 3 again: %v", err)
	}

	// Cleared: every enrolment stays, the epoch takes enrolments only from its window again.
	s.yearPlanning(nil)
	if n := s.id(`SELECT count(*)::text FROM enrolments WHERE status IN ('CONFIRMED', 'REQUESTED')`); n == "0" {
		t.Fatal("the enrolments are gone")
	}
	if _, err := s.enrol(nora, s.offerInEpoch(3, "Theater", 3, 1, 1, 0), ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("after clearing: %v", err)
	}
}

func mustGet(t *testing.T, s *site, id string) catalog.Epoch {
	t.Helper()
	e, err := catalog.Get(context.Background(), s.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (s *site) withdrawErr(ctx context.Context, id string) error {
	_, err := s.svc.Withdraw(ctx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: id})
	return err
}

// confirmEpochPlan submits and lets the coach confirm the student's plan of the epoch with the number.
func (s *site) confirmEpochPlan(student context.Context, studentID string, epochNumber int) {
	s.t.Helper()
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, epochNumber)
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, studentID)
	if _, err := s.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: epoch}); err != nil {
		s.t.Fatal(err)
	}
	if _, err := plans.NewCoachService(s.svc).ConfirmPlan(s.as(coach), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: studentID, EpochId: epoch, OverrideReason: "Jahresplanung, Rest folgt"}); err != nil {
		s.t.Fatal(err)
	}
}

// UJ-15.S40 (Go side): the draw at the close of the window of Epoch 3 settles the requests of Epoch 3 only; the requests of the
// students in Epoch 4, entered through the year planning too, wait for the draw of Epoch 4 with their plan unchanged (ADR-27).
func TestDraw_yearPlanningSettlesOneEpoch(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 10, Day: 6})
	users := s.users(2)
	three := s.offerInEpoch(3, "Töpfern", 2, 4, 4, 1)
	four := s.offerInEpoch(4, "Zeichnen", 2, 3, 3, 1)
	for _, u := range users {
		for _, o := range []string{three, four} {
			got, err := s.enrol(s.as(u), o, "")
			if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
				t.Fatalf("a request in %s: %v %v", o, got, err)
			}
		}
	}
	snapshot := func(offering string) string {
		return s.id(`SELECT coalesce(string_agg(status, ',' ORDER BY status), '') FROM enrolments WHERE offering_id = $1::uuid`, offering)
	}
	if snapshot(three) != "REQUESTED,REQUESTED" || snapshot(four) != "REQUESTED,REQUESTED" {
		t.Fatalf("before the draw: %s | %s", snapshot(three), snapshot(four))
	}
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	dates3 := mustDates(t, s, epoch3)
	// The draw job of the epoch, queued when its window was saved (SaveEpoch).
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch3, dates3); err != nil {
		t.Fatal(err)
	}
	_, closes := dates3.Window()
	s.clock.Set(closes)
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobDraw, s.svc.DrawJob)
	if _, err := r.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(three); got != "CONFIRMED,WAITLISTED" {
		t.Fatalf("Epoch 3 after its draw: %s", got)
	}
	if got := snapshot(four); got != "REQUESTED,REQUESTED" {
		t.Fatalf("Epoch 4 before its draw: %s", got)
	}
	if n := s.id(`SELECT count(*)::text FROM draw_runs`); n != "1" {
		t.Fatalf("%s draw runs", n)
	}
}

// users are the first n accounts of students.
func (s *site) users(n int) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT $1`, n)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, u)
	}
	return out
}

// The reminder of the admin stays tied to the window of its epoch: under the year planning a later epoch whose window has not
// opened is still refused (window_not_open), and the epoch with the open window is still reminded (REQ-CUST-ACAD-045).
func TestSendPlanReminder_yearPlanning(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	office := s.staff(authz.RoleSchoolAdmin)
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 10, Day: 6})
	remind := func(number int) error {
		_, err := admin.SendPlanReminder(office, &epochsv1.SendPlanReminderRequest{IdempotencyKey: key(), EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, number)})
		return err
	}
	if err := remind(3); code(err) != codes.FailedPrecondition {
		t.Fatalf("Epoch 3 before its window: %v", err)
	}
	if err := remind(2); err != nil {
		t.Fatalf("Epoch 2 inside its window: %v", err)
	}
}
