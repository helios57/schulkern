package schedules_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// UJ-02.S1 (Go): the request, its preview, the approval that splits the timetable, and who is told.
func TestScheduleChange(t *testing.T) {
	s := newSite(t)
	mirjam, karin := s.as("Mirjam Keller"), s.as("Karin Tobler")
	leo, nora := s.student("Leo", "Keller"), s.student("Norah", "Keller")

	before := s.get(mirjam, leo)
	if weeks(before) != "2026-08-17..2027-07-02 "+leoWeek || before.Current.Unset || !before.CanRequest || before.Name != "Leo Keller" ||
		before.ClassName != "3./4. Klasse" || before.YearName != "2026/27" || iso(before.EnrolledThrough) != "2027-07-02" {
		t.Fatalf("Leo's timetable: %+v", before)
	}
	noraBefore := weeks(s.get(mirjam, nora))

	from := date(2026, 10, 19)
	p := s.preview(mirjam, leo, leoPlus, from)
	if p.Before != leoWeek || p.After != leoPlus || len(p.Warnings) != 0 || len(p.Effects) != 0 || p.Problem != 0 {
		t.Fatalf("the preview: %+v", p)
	}
	req := s.mustAsk(mirjam, leo, leoPlus, from)
	if !req.Own || req.State != schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_SUBMITTED || req.RequestedByName != "Mirjam Keller" {
		t.Fatalf("the request: %+v", req)
	}
	if got := s.told(schedules.KindRequested); got != "Karin Tobler" {
		t.Errorf("told of the request: %s", got)
	}
	if got := s.get(mirjam, leo); got.CanRequest || len(got.Requests) != 1 || weeks(got) != weeks(before) {
		t.Errorf("while the request is open: %+v", got)
	}

	open := s.open(req.Id)
	if open.Preview.After != leoPlus || strings.Join(open.FamilyNames, ",") != "Mirjam Keller" || strings.Join(open.StaffNames, ",") != "Lukas Meier" || open.Own {
		t.Errorf("the open request: %+v", open)
	}
	done := s.mustApprove(req.Id, "not needed")
	if done.State != schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_APPROVED || done.DecidedByName != "Karin Tobler" || done.OverrideReason != "" {
		t.Errorf("the approved request: %+v", done)
	}
	if got, want := s.rows(leo), "2026-08-17..2026-10-19 "+leoWeek+"\n2026-10-19..2027-07-03 "+leoPlus; got != want {
		t.Errorf("the rows:\n%s\nwant\n%s", got, want)
	}
	after := s.get(mirjam, leo)
	if weeks(after) != "2026-08-17..2026-10-18 "+leoWeek+"\n2026-10-19..2027-07-02 "+leoPlus || !after.CanRequest {
		t.Errorf("Leo's timetable after the approval: %s", weeks(after))
	}
	if got := weeks(s.get(mirjam, nora)); got != noraBefore {
		t.Errorf("Nora's timetable changed: %s", got)
	}
	if got := s.told(schedules.KindApproved); got != "Lukas Meier, Mirjam Keller" {
		t.Errorf("told of the approval: %s", got)
	}
	if got := s.text(`SELECT before_value || ' > ' || after_value || ' ' || override || ' ' || coalesce(reason, '-') FROM admin_audit_log WHERE action = 'SCHEDULE_CHANGED'`); got != leoWeek+" > "+leoPlus+" 2026-10-19 false -" {
		t.Errorf("the audit row: %s", got)
	}
	list, err := s.svc.ListScheduleRequests(karin, &schedulesv1.ListScheduleRequestsRequest{})
	if err != nil || len(list.Open) != 0 || len(list.Decided) != 1 {
		t.Fatalf("the list: %+v, %v", list, err)
	}
	// On the first day the new week is the current one.
	s.clock.Set(time.Date(2026, 10, 19, 0, 0, 0, 0, clock.Zurich))
	if got := weeks(s.get(mirjam, leo)); got != "2026-10-19..2027-07-02 "+leoPlus {
		t.Errorf("on the first day: %s", got)
	}
}

// UJ-02.E1 (Go): the database rejects a week below its minimum without a reason; the school admin approves with one.
func TestBelowTheMinimum(t *testing.T) {
	s := newSite(t)
	mirjam, karin := s.as("Mirjam Keller"), s.as("Karin Tobler")
	leo, from := s.student("Leo", "Keller"), date(2026, 10, 19)
	p := s.preview(mirjam, leo, leoLow, from)
	if warned(p) != "BELOW_MINIMUM" || p.Warnings[0].HalfDays != 4 || p.Warnings[0].Minimum != 5 {
		t.Fatalf("the warnings: %+v", p.Warnings)
	}
	req := s.mustAsk(mirjam, leo, leoLow, from)
	version := s.open(req.Id).Preview.ScheduleVersion
	_, err := s.approve(karin, req.Id, version, "  ")
	want(t, err, codes.FailedPrecondition, "reason_required")
	_, err = s.approve(karin, req.Id, version, strings.Repeat("x", 501))
	want(t, err, codes.InvalidArgument, "override_reason")
	if s.open(req.Id) == nil || s.rows(leo) != "2026-08-17..2027-07-03 "+leoWeek {
		t.Fatal("a refused approval changed something")
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_weekly_schedules SET halfdays_mask = B'1111000000' WHERE student_id = $1::uuid`, leo); err == nil ||
		!strings.Contains(err.Error(), "schedules_rules") {
		t.Errorf("a week below the minimum without a reason: %v", err)
	}
	if done := s.mustApprove(req.Id, "reduziertes Pensum bis Ostern"); done.OverrideReason != "reduziertes Pensum bis Ostern" {
		t.Errorf("the exception: %+v", done)
	}
	if got := s.text(`SELECT reason FROM admin_audit_log WHERE action = 'SCHEDULE_CHANGED' AND override`); got != "reduziertes Pensum bis Ostern" {
		t.Errorf("the audit row: %s", got)
	}
	// The guardian does not read the reason of the exception.
	if got := s.get(mirjam, leo).Requests[0]; got.OverrideReason != "" || got.After != leoLow {
		t.Errorf("what the guardian reads: %+v", got)
	}
	// The approved timetable keeps the minimum of its day: a higher one later leaves it valid.
	s.save(func(r *schedulesv1.SaveScheduleSettingsRequest) { r.MinHalfDays = 9 })
	if got := s.text(`SELECT string_agg(DISTINCT min_halfdays::text, ',') FROM student_weekly_schedules`); got != "5" {
		t.Errorf("the minimum of the rows: %s", got)
	}
}

// @UJ-02.E2
func TestScheduleOutsideTheEnrolment(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	leo := s.student("Leo", "Keller")
	before := s.rows(leo)
	// The enrolment ends with 2027-07-02: the PERIOD foreign key refuses a row past it when the transaction commits.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE student_weekly_schedules SET valid_period = daterange(lower(valid_period), '2027-06-01') WHERE student_id = $1::uuid`, leo); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO student_weekly_schedules (student_id, valid_period, halfdays_mask, min_halfdays, decided_at)
		VALUES ($1::uuid, '[2027-06-01,2027-08-15)', B'1111001010', 5, $2)`, leo, s.clock.Now()); err != nil {
		t.Fatalf("the check is deferred to the commit: %v", err)
	}
	if err := tx.Commit(ctx); err == nil || !strings.Contains(err.Error(), "schedules_enrollment") {
		t.Fatalf("a timetable past the enrolment: %v", err)
	}
	if got := s.rows(leo); got != before {
		t.Errorf("something was stored: %s", got)
	}
	// Two weeks on one day are refused at once (WITHOUT OVERLAPS).
	if _, err := s.pool.Exec(ctx, `INSERT INTO student_weekly_schedules (student_id, valid_period, halfdays_mask, min_halfdays, decided_at)
		VALUES ($1::uuid, '[2027-07-01,2027-07-03)', B'1111001010', 5, $2)`, leo, s.clock.Now()); err == nil || !strings.Contains(err.Error(), "student_weekly_schedules_pkey") {
		t.Errorf("an overlap: %v", err)
	}
	// The day of the form: the last day is fine, the one after it is not, and the preview names the end.
	mirjam := s.as("Mirjam Keller")
	p := s.preview(mirjam, leo, leoPlus, date(2027, 7, 3))
	if p.Problem != schedulesv1.ScheduleProblem_SCHEDULE_PROBLEM_NOT_ENROLLED || iso(p.EnrolledThrough) != "2027-07-02" {
		t.Errorf("a day after the enrolment: %+v", p)
	}
	if p := s.preview(mirjam, leo, leoPlus, date(2027, 7, 2)); p.Problem != 0 {
		t.Errorf("the last day: %+v", p)
	}
	if p := s.preview(mirjam, leo, leoPlus, date(2026, 10, 4)); p.Problem != schedulesv1.ScheduleProblem_SCHEDULE_PROBLEM_PAST {
		t.Errorf("yesterday: %+v", p)
	}
	for _, d := range []*commonv1.LocalDate{date(2027, 7, 3), date(2026, 10, 4), date(2026, 2, 30), nil} {
		_, err := s.ask(mirjam, leo, leoPlus, d)
		want(t, err, codes.InvalidArgument, "effective_from")
	}
	if _, err := s.ask(mirjam, leo, leoPlus, date(2026, 10, 5)); err != nil {
		t.Errorf("today: %v", err)
	}
}

// A withdrawal ends the timetable first and the enrolment after it, in one transaction (AGENTS §5); the enrolment alone cannot
// end while a timetable runs on. A class change splits the enrolment without a gap, and the timetable runs through.
func TestEnrolmentAndTimetable(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	leo := s.student("Leo", "Keller")
	if _, err := s.pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-01') WHERE student_id = $1::uuid`, leo); err == nil ||
		!strings.Contains(err.Error(), "schedules_enrollment") {
		t.Fatalf("the enrolment alone: %v", err)
	}
	// The import moves him from the 1st of October on: two enrolments, one timetable.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, sql := range []string{
		`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-10-01') WHERE student_id = $1::uuid`,
		`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-10-01,2027-07-03)', 6, class_id FROM student_enrollments WHERE student_id = $1::uuid`,
	} {
		if _, err := tx.Exec(ctx, sql, leo); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("the class change: %v", err)
	}
	mirjam := s.as("Mirjam Keller")
	if got := s.get(mirjam, leo); weeks(got) != "2026-08-17..2027-07-02 "+leoWeek || iso(got.EnrolledThrough) != "2027-07-02" {
		t.Errorf("after the class change: %s", weeks(got))
	}
	req := s.mustAsk(mirjam, leo, leoPlus, date(2026, 10, 19))
	leave, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = leave.Rollback(ctx) }()
	for _, sql := range []string{
		`UPDATE student_weekly_schedules SET valid_period = daterange(lower(valid_period), '2026-10-12') WHERE student_id = $1::uuid`,
		`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-10-12') WHERE student_id = $1::uuid AND active_period @> '2026-10-12'::date`,
	} {
		if _, err := leave.Exec(ctx, sql, leo); err != nil {
			t.Fatal(err)
		}
	}
	if err := leave.Commit(ctx); err != nil {
		t.Fatalf("the timetable first, then the enrolment: %v", err)
	}
	// The open request has no day to hold on any more: the preview says so and an approval is refused.
	open := s.open(req.Id)
	if open.Preview.Problem != schedulesv1.ScheduleProblem_SCHEDULE_PROBLEM_NOT_ENROLLED || iso(open.Preview.EnrolledThrough) != "2026-10-11" {
		t.Errorf("the open request: %+v", open.Preview)
	}
	_, err = s.approve(s.as("Karin Tobler"), req.Id, open.Preview.ScheduleVersion, "")
	want(t, err, codes.FailedPrecondition, "not_enrolled")
	// A deleted student takes her timetable and her requests along.
	s.exec(`DELETE FROM students WHERE student_id = $1::uuid`, leo)
	if got := s.text(`SELECT count(*)::text FROM schedule_change_requests`); got != "0" {
		t.Errorf("the requests stay: %s", got)
	}
}

// A student without a timetable attends every half-day; the first approval writes one from its day on. A change before an approved
// later one keeps both: it is laid over every week from its first day.
func TestSplits(t *testing.T) {
	s := newSite(t)
	daniela := s.as("Daniela Aeschlimann")
	ben := s.student("Ben", "Aeschlimann")
	if got := s.get(daniela, ben); !got.Current.Unset || got.Current.HalfDays != "1111111111" {
		t.Fatalf("Ben has no timetable: %+v", got.Current)
	}
	later := s.mustAsk(daniela, ben, "1111111110", date(2026, 12, 1)) // without Friday afternoon
	s.mustApprove(later.Id, "")
	if got := s.rows(ben); got != "2026-12-01..2027-07-03 1111111110" {
		t.Fatalf("the first timetable: %s", got)
	}
	if got := s.get(daniela, ben); weeks(got) != "2026-08-17..2026-11-30 1111111111\n2026-12-01..2027-07-02 1111111110" || !got.Current.Unset {
		t.Errorf("Ben's weeks: %s", weeks(got))
	}
	earlier := s.mustAsk(daniela, ben, "1101111111", date(2026, 11, 2)) // without Wednesday morning
	s.mustApprove(earlier.Id, "")
	if got, want := s.rows(ben), "2026-11-02..2026-12-01 1101111111\n2026-12-01..2027-07-03 1101111110"; got != want {
		t.Errorf("both changes hold:\n%s\nwant\n%s", got, want)
	}
	// Both guardians ask for the same thing: the second approval has nothing left to change and leaves the rows alone.
	again := s.mustAsk(s.as("Marco Aeschlimann"), ben, "1101111011", date(2026, 11, 2)) // without Wednesday afternoon
	other := s.mustAsk(daniela, ben, "1101111011", date(2026, 11, 2))
	s.mustApprove(again.Id, "")
	rows := s.rows(ben)
	if done := s.mustApprove(other.Id, ""); done.Before != done.After {
		t.Errorf("nothing left to change: %+v", done)
	}
	if got := s.rows(ben); got != rows {
		t.Errorf("the rows changed: %s", got)
	}
}

func TestRequest_refused(t *testing.T) {
	s := newSite(t)
	mirjam := s.as("Mirjam Keller")
	leo, from := s.student("Leo", "Keller"), date(2026, 10, 19)
	for _, week := range []string{"", "111", "0000000000", leoWeek} {
		_, err := s.ask(mirjam, leo, week, from)
		want(t, err, codes.InvalidArgument, "half_days")
	}
	for _, reason := range []string{" ", strings.Repeat("x", 501)} {
		_, err := s.svc.RequestScheduleChange(mirjam, &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: key(), StudentId: leo, HalfDays: leoPlus, EffectiveFrom: from, Reason: reason})
		want(t, err, codes.InvalidArgument, "reason")
	}
	_, err := s.svc.PreviewScheduleChange(mirjam, &schedulesv1.PreviewScheduleChangeRequest{StudentId: leo, HalfDays: "x", EffectiveFrom: from})
	want(t, err, codes.InvalidArgument, "half_days")
	req := &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: "x", StudentId: leo, HalfDays: leoPlus, EffectiveFrom: from, Reason: "r"}
	_, err = s.svc.RequestScheduleChange(mirjam, req)
	want(t, err, codes.InvalidArgument, "idempotency_key")
	// The same key gives the same request; another person's use of it is refused.
	req.IdempotencyKey = key()
	first, err := s.svc.RequestScheduleChange(mirjam, req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.svc.RequestScheduleChange(mirjam, req); err != nil || again.Request.Id != first.Request.Id {
		t.Errorf("the repeated request: %+v, %v", again, err)
	}
	_, err = s.svc.RequestScheduleChange(s.as("Sandra Wyss"), req)
	want(t, err, codes.InvalidArgument, "idempotency_key")
	_, err = s.ask(mirjam, leo, leoLow, from)
	want(t, err, codes.FailedPrecondition, "open_request")
	karin := s.as("Karin Tobler")
	_, err = s.approve(karin, "x", 0, "")
	want(t, err, codes.InvalidArgument, "request_id")
	_, err = s.approve(karin, key(), 0, "")
	want(t, err, codes.NotFound, "request")
}

// Who sees a timetable and who asks for a change (PROFILES §3): the deny rows of the service.
func TestRights(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.mustAsk(s.as("Mirjam Keller"), leo, leoPlus, date(2026, 10, 19))
	for _, who := range []string{"Karin Tobler", "Andrea Brunner", "Lukas Meier"} {
		got := s.get(s.as(who), leo)
		if got.CanRequest || (len(got.Requests) > 0) != (who == "Karin Tobler") || got.SeesRequests != (who == "Karin Tobler") {
			t.Errorf("%s: %d requests, can request %t", who, len(got.Requests), got.CanRequest)
		}
	}
	for _, who := range []string{"Sandra Wyss", "Nora Keller"} {
		_, err := s.svc.GetSchedule(s.as(who), &schedulesv1.GetScheduleRequest{StudentId: leo})
		want(t, err, codes.NotFound, "student")
	}
	if got := s.get(s.as("Nora Keller"), ""); got.Current.HalfDays != "1111111010" || got.CanRequest || len(got.Requests) != 0 || got.SeesRequests {
		t.Errorf("Nora's own timetable: %+v", got)
	}
	if got := s.get(s.as("Mirjam Keller"), s.student("Norah", "Keller")); !got.SeesRequests || len(got.Requests) != 0 {
		t.Errorf("a mother sees that there is no request: %+v", got)
	}
	_, err := s.svc.GetSchedule(s.as("Mirjam Keller"), &schedulesv1.GetScheduleRequest{})
	want(t, err, codes.NotFound, "student")
	_, err = s.svc.GetSchedule(s.as("Mirjam Keller"), &schedulesv1.GetScheduleRequest{StudentId: "x"})
	want(t, err, codes.InvalidArgument, "student_id")

	// Academic view and an information-only link read the timetable; they neither see the requests nor send one. A link for bills
	// alone shows nothing.
	sandra := s.as("Sandra Wyss")
	for _, c := range []struct {
		flags string
		reads bool
	}{
		{"custody = false, academic_view = true, info_only = false", true},
		{"custody = false, academic_view = false, info_only = true", true},
		{"custody = false, academic_view = false, info_only = false, billing = true, pickup = true", false},
	} {
		s.exec(`UPDATE student_guardians SET `+c.flags+` WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`,
			mael, s.user("Sandra Wyss"))
		got, err := s.svc.GetSchedule(sandra, &schedulesv1.GetScheduleRequest{StudentId: mael})
		if c.reads != (err == nil) || got.GetCanRequest() || got.GetSeesRequests() {
			t.Errorf("%s: %+v, %v", c.flags, got, err)
		}
		_, err = s.ask(sandra, mael, "1111101110", date(2026, 10, 19))
		if !c.reads {
			want(t, err, codes.NotFound, "student")
			continue
		}
		want(t, err, codes.PermissionDenied, "custody")
		_, err = s.svc.PreviewScheduleChange(sandra, &schedulesv1.PreviewScheduleChangeRequest{StudentId: mael, HalfDays: leoLow, EffectiveFrom: date(2026, 10, 19)})
		want(t, err, codes.PermissionDenied, "custody")
	}
	// A teacher reads enrolled students only.
	s.clock.Set(time.Date(2027, 7, 5, 8, 0, 0, 0, clock.Zurich))
	_, err = s.svc.GetSchedule(s.as("Lukas Meier"), &schedulesv1.GetScheduleRequest{StudentId: leo})
	want(t, err, codes.NotFound, "student")
	if got := s.get(s.as("Mirjam Keller"), leo); got.Current != nil || got.CanRequest {
		t.Errorf("after the enrolment: %+v", got)
	}
}

func TestNoSession(t *testing.T) {
	s := newSite(t)
	for name, call := range map[string]func(context.Context) error{
		"GetSchedule":           func(c context.Context) error { _, err := s.svc.GetSchedule(c, nil); return err },
		"PreviewScheduleChange": func(c context.Context) error { _, err := s.svc.PreviewScheduleChange(c, nil); return err },
		"RequestScheduleChange": func(c context.Context) error { _, err := s.svc.RequestScheduleChange(c, nil); return err },
		"ListScheduleRequests":  func(c context.Context) error { _, err := s.svc.ListScheduleRequests(c, nil); return err },
		"ApproveScheduleChange": func(c context.Context) error { _, err := s.svc.ApproveScheduleChange(c, nil); return err },
		"SaveScheduleSettings":  func(c context.Context) error { _, err := s.svc.SaveScheduleSettings(c, nil); return err },
	} {
		if err := call(context.Background()); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
	}
}
