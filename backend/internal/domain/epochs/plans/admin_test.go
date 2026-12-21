package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	corepeople "github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The office's enrolments of slice 2B.6 against a clone of the fixtures.

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

// drawn makes a limited offering with n requests and draws it at the close of the window; it returns the
// offering, the students and the admin and the service.
func (s *site) drawn(max, requests int) (string, []string, *plans.AdminService) {
	s.t.Helper()
	people := s.students(requests + 3)
	offering := s.offer("Töpfern", 2, 4, 4, max, true)
	for _, p := range people[:requests] {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering}); err != nil {
			s.t.Fatal(err)
		}
	}
	epoch, _ := s.closes()
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, mustDates(s.t, s, epoch)); err != nil {
		s.t.Fatal(err)
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		s.t.Fatal(err)
	}
	return offering, people, plans.NewAdminService(s.svc)
}

// UJ-17.S38 UJ-17.S39 UJ-02.S9 UJ-17.S68
func TestAdminEnrolments(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(2, 3)
	adminCtx, secretary := s.staff(authz.RoleSchoolAdmin), s.staff(authz.RoleSecretary)

	// The overview lists the limited offering with its counts, the draw ran.
	ov, err := admin.GetEnrolmentOverview(secretary, &epochsv1.GetEnrolmentOverviewRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
	if err != nil || len(ov.Offerings) != 1 || ov.Offerings[0].Enrolled != 2 || ov.Offerings[0].Waitlisted != 1 || !ov.Offerings[0].Drawn || ov.StudentCount == 0 {
		t.Fatalf("overview: %v %v", ov, err)
	}
	if def, err := admin.GetEnrolmentOverview(adminCtx, &epochsv1.GetEnrolmentOverviewRequest{}); err != nil || def.Epoch == nil {
		t.Fatalf("the default epoch: %v %v", def, err)
	}
	if _, err := admin.GetEnrolmentOverview(adminCtx, &epochsv1.GetEnrolmentOverviewRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Fatalf("an unknown epoch: %v", err)
	}
	if _, err := admin.GetEnrolmentOverview(adminCtx, &epochsv1.GetEnrolmentOverviewRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad epoch")
	}
	if _, err := admin.GetEnrolmentOverview(s.as(people[0]), &epochsv1.GetEnrolmentOverviewRequest{}); code(err) != codes.PermissionDenied {
		t.Fatal("a student")
	}
	// Every teacher reads the overview, read-only; the school admin acts (slice 2D.12; UJ-16.S32).
	if tov, err := admin.GetEnrolmentOverview(s.staff(authz.RoleTeacher), &epochsv1.GetEnrolmentOverviewRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)}); err != nil ||
		!tov.ReadOnly || len(tov.Offerings) != 1 || tov.Offerings[0].Enrolled != 2 || tov.StudentCount != ov.StudentCount {
		t.Fatalf("a teacher reads the overview: %v %v", tov, err)
	}
	if !ov.ReadOnly {
		t.Fatal("the secretary reads only")
	}
	if aov, _ := admin.GetEnrolmentOverview(adminCtx, &epochsv1.GetEnrolmentOverviewRequest{}); aov.ReadOnly {
		t.Fatal("the school admin acts")
	}
	if _, err := admin.GetEnrolmentOverview(context.Background(), &epochsv1.GetEnrolmentOverviewRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}

	// The page: two participants, one on the waitlist, the time of the draw; the secretary has no picker.
	page, err := admin.GetOfferingEnrolments(secretary, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
	if err != nil || len(page.Participants) != 2 || len(page.Waitlist) != 1 || page.Waitlist[0].WaitlistPosition != 1 ||
		page.DrawnOn == nil || page.DrawnAt == "" || page.CanAct || len(page.Candidates) != 0 {
		t.Fatalf("page: %v %v", page, err)
	}
	page, err = admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
	if err != nil || !page.CanAct || len(page.Candidates) == 0 {
		t.Fatalf("admin page: %v %v", page, err)
	}
	waiting := page.Waitlist[0].StudentId
	if _, err := admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad offering")
	}
	if _, err := admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: key()}); code(err) != codes.NotFound {
		t.Fatal("an unknown offering")
	}
	if _, err := admin.GetOfferingEnrolments(s.as(people[0]), &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering}); code(err) != codes.PermissionDenied {
		t.Fatal("a student")
	}

	// Enrol over the maximum: a reason is required; nothing is saved without one.
	over := func(ctx context.Context, student, reason string) (*epochsv1.EnrolOverMaximumResponse, error) {
		return admin.EnrolOverMaximum(ctx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Reason: reason})
	}
	if _, err := over(adminCtx, waiting, "  "); code(err) != codes.InvalidArgument {
		t.Fatalf("no reason: %v", err)
	}
	if _, err := over(adminCtx, waiting, strings.Repeat("x", 501)); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	if _, err := over(secretary, waiting, "r"); code(err) != codes.PermissionDenied {
		t.Fatal("the secretary")
	}
	if _, err := admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: "x", StudentId: waiting, Reason: "r"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad offering")
	}
	got, err := over(adminCtx, waiting, "Absprache mit der Lehrperson")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Offering.Participants) != 3 || len(got.Offering.Waitlist) != 0 || got.Offering.Offering.Enrolled != 3 {
		t.Fatalf("over the maximum: %v", got.Offering)
	}
	overs := 0
	for _, x := range got.Offering.Participants {
		if x.OverMaximum && x.StudentId == waiting {
			overs++
		}
	}
	if overs != 1 {
		t.Fatal("the override mark")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_OVER_MAXIMUM' AND override AND reason = 'Absprache mit der Lehrperson'`) != 1 ||
		s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'DRAW_RUN'`) != 1 {
		t.Fatal("the audit rows")
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.staff_enrolment'`) == 0 {
		t.Fatal("nobody was told")
	}
	// The office's people pages follow the entry live.
	if s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2`, corepeople.EventType, waiting) == 0 {
		t.Fatal("no PeopleChanged for the entry over the maximum")
	}
	if _, err := over(adminCtx, waiting, "again"); code(err) != codes.AlreadyExists {
		t.Fatalf("twice: %v", err)
	}

	// The waitlist: a student with no enrolment goes to the end, marked by the staff member.
	var fresh string
	for _, c := range got.Offering.Candidates {
		if c.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_UNSPECIFIED {
			fresh = c.StudentId
			break
		}
	}
	add := func(ctx context.Context, student string) (*epochsv1.AddToWaitlistResponse, error) {
		return admin.AddToWaitlist(ctx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student})
	}
	if _, err := add(secretary, fresh); code(err) != codes.PermissionDenied {
		t.Fatal("the secretary")
	}
	listed, err := add(adminCtx, fresh)
	if err != nil || len(listed.Offering.Waitlist) != 1 || !listed.Offering.Waitlist[0].AfterDraw || listed.Offering.Waitlist[0].EnteredByName == "" || listed.Offering.Waitlist[0].WaitlistPosition != 1 {
		t.Fatalf("waitlist: %v %v", listed, err)
	}
	if s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2`, corepeople.EventType, fresh) == 0 {
		t.Fatal("no PeopleChanged for the waitlist entry")
	}
	if _, err := add(adminCtx, fresh); code(err) != codes.AlreadyExists {
		t.Fatalf("twice: %v", err)
	}
	if _, err := add(adminCtx, key()); code(err) != codes.NotFound {
		t.Fatal("an unknown student")
	}
	if _, err := admin.AddToWaitlist(adminCtx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: "x", StudentId: fresh}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad offering")
	}

	// A freed place goes to the first on the waitlist (promotion), once the offering is below its maximum.
	// (The window is extended: the clock goes back to before its close, the draw has run.)
	epoch, closes := s.closes()
	s.clock.Set(closes.Add(-time.Minute))
	withdraw := func(student string) {
		var user string
		if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM students WHERE student_id = $1::uuid`, student).Scan(&user); err != nil {
			t.Fatal(err)
		}
		plan, err := s.svc.GetPlan(s.as(user), &epochsv1.GetPlanRequest{EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		for _, en := range plan.Plan.Enrolments {
			if en.OfferingId == offering {
				if _, err := s.svc.Withdraw(s.as(user), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: en.Id}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	var first []string
	for _, x := range got.Offering.Participants {
		if !x.OverMaximum {
			first = append(first, x.StudentId)
		}
	}
	withdraw(first[0])
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, offering) != 1 {
		t.Fatal("promoted although the offering is still at its maximum")
	}
	withdraw(first[1])
	if w, c := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, offering),
		s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, offering); w != 0 || c != 2 {
		t.Fatalf("the first on the waitlist did not move up: %d waiting, %d confirmed", w, c)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.promoted'`) == 0 {
		t.Fatal("nobody was told of the promotion")
	}
}

func (s *site) mustExec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

// UJ-17.S38 UJ-17.S39
func TestAdminEdges(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	unlimited := s.offer("Zeichnen", 2, 3, 3, 0, true)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	admin := plans.NewAdminService(s.svc)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[0])
	call := func(offering string) error {
		_, err := admin.AddToWaitlist(adminCtx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student})
		return err
	}
	if code(call(unlimited)) != codes.FailedPrecondition || code(call(limited)) != codes.FailedPrecondition {
		t.Fatal("no maximum, or not drawn")
	}
	if _, err := admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: limited, StudentId: student, Reason: "r"}); code(err) != codes.FailedPrecondition {
		t.Fatal("not full")
	}
	if _, err := admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: unlimited, StudentId: student, Reason: "r"}); code(err) != codes.FailedPrecondition {
		t.Fatal("no maximum")
	}
	// A student who is not enrolled today does not exist for the office.
	s.mustExec(`UPDATE student_enrollments SET active_period = daterange('2020-01-01', '2020-02-01') WHERE student_id = $1::uuid`, student)
	if code(call(limited)) != codes.NotFound {
		t.Fatal("a student who left")
	}
}

// UJ-17.S38 UJ-17.S39
func TestAdminFailuresAndTexts(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(1, 2)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	page, err := admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
	if err != nil {
		t.Fatal(err)
	}
	var fresh string
	for _, c := range page.Candidates {
		if c.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_UNSPECIFIED {
			fresh = c.StudentId
			break
		}
	}
	over := func(student string) error {
		_, err := admin.EnrolOverMaximum(adminCtx, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Reason: "r"})
		return err
	}
	add := func(student string) error {
		_, err := admin.AddToWaitlist(adminCtx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student})
		return err
	}
	// Each write that fails rolls the change back and answers INTERNAL.
	for _, c := range []struct {
		table, op string
		both      bool
	}{{"epoch_plans", "INSERT OR UPDATE", true}, {"enrolments", "INSERT", true}, {"admin_audit_log", "INSERT", false}} {
		undo := s.plant(c.table, c.op)
		if code(over(fresh)) != codes.Internal || (c.both && code(add(fresh)) != codes.Internal) {
			t.Errorf("a failing %s %s", c.table, c.op)
		}
		undo()
	}
	undo := s.plant("enrolments", "UPDATE")
	if code(over(page.Waitlist[0].StudentId)) != codes.Internal || code(add(page.Waitlist[0].StudentId)) == codes.OK {
		t.Error("a failing update")
	}
	undo()
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND entered_by IS NOT NULL`, offering) != 0 {
		t.Fatal("a failed change left something behind")
	}
	// A student without an enrolment is enrolled over the maximum with a new row; a rejected one is reused.
	if err := over(fresh); err != nil {
		t.Fatal(err)
	}
	s.mustExec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = '2026-10-01T10:00:00Z', cancel_reason = 'REMOVED' WHERE offering_id = $1::uuid AND entered_by IS NOT NULL`, offering)
	if err := add(fresh); err != nil {
		t.Fatalf("a cancelled enrolment is reused: %v", err)
	}
	// A personal offering of another student does not exist for the office's pick.
	mine := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[0])
	s.mustExec(`UPDATE module_offerings SET personal_for_student_id = $2::uuid WHERE offering_id = $1::uuid`, offering, mine)
	if code(add(fresh)) != codes.NotFound {
		t.Fatal("a personal offering of another student")
	}
	// Every teacher still reads it in the overview, with the counts the office sees (slice 2D.12, question 11).
	epoch2 := &epochsv1.GetEnrolmentOverviewRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)}
	officeView, err := admin.GetEnrolmentOverview(adminCtx, epoch2)
	if err != nil || len(officeView.Offerings) != 1 || officeView.Offerings[0].PersonalStudentId == "" {
		t.Fatalf("the office reads the personal offering: %v %v", officeView, err)
	}
	if tv, err := admin.GetEnrolmentOverview(s.staff(authz.RoleTeacher), epoch2); err != nil || len(tv.Offerings) != 1 || tv.Offerings[0].Id != offering ||
		tv.Offerings[0].Requested != officeView.Offerings[0].Requested || tv.Offerings[0].Enrolled != officeView.Offerings[0].Enrolled {
		t.Fatalf("a teacher reads the personal offering with the same counts: %v %v", tv, err)
	}
	if page, err := admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering}); err != nil || len(page.Candidates) > 1 {
		t.Fatalf("a personal offering lists only its student: %v %v", page, err)
	}

	// The texts of the notices, for the student herself and for the others, in every kind.
	r := plans.DrawRenderers()
	for _, c := range []struct{ kind, before string }{{plans.KindStaffEnrolment, "over"}, {plans.KindStaffEnrolment, "waitlist"}, {plans.KindPromoted, ""}} {
		for _, own := range []bool{true, false} {
			v := notify.View{Kind: c.kind, Params: notify.Params{Before: c.before, After: "Töpfern"},
				Student: &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: !own}}}
			if text := r[c.kind].Render(i18n.DeCH, v); !strings.Contains(text.What, "Töpfern") || text.Topic == "" {
				t.Errorf("%s %s own=%v: %+v", c.kind, c.before, own, text)
			}
		}
	}
}

// A student the draw waitlisted, whose place was cancelled, is re-added by the office: the row is no longer
// the draw's (AfterDraw, not Drawn).
func TestAddToWaitlist_readdedAfterDraw(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, _, admin := s.drawn(1, 2)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	lostID := s.id(`SELECT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.offering_id = $1::uuid AND en.status = 'WAITLISTED' AND en.draw_run_id IS NOT NULL`, offering)
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'REMOVED', draw_position = NULL
		WHERE offering_id = $1::uuid AND draw_run_id IS NOT NULL AND status = 'WAITLISTED'`, offering, s.clock.Now())
	again, err := admin.AddToWaitlist(adminCtx, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: lostID})
	if err != nil {
		t.Fatalf("re-adding: %v", err)
	}
	found := false
	for _, q := range again.Offering.Waitlist {
		if q.StudentId == lostID {
			found = true
			if !q.AfterDraw || q.Drawn || q.MovedTo != "" {
				t.Fatalf("a re-added student reads as drawn: %v", q)
			}
		}
	}
	if !found {
		t.Fatal("the student is not on the waitlist")
	}
}
