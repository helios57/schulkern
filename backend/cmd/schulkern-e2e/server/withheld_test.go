//go:build e2e

package server

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-10.E52, and beside the walk of E50 (slice 9B.2; REQ-CUST-SAFE-012, REQ-TECH-SEC-009): Reto Wyss, whom a pickup restriction names for Mael, asks for everything that
// tells when and where Mael is, over the socket and by link, as a father who keeps custody and as a member of the staff. The same calls for Leo,
// whose guardian he is too for these tests, prove that the denial is about the restriction.

const (
	emergencyService = "/schulkern.health.v1.EmergencyListService/"
	weekPlanService  = "/schulkern.weekplans.v1.WeekPlanService/"
	pickupService    = "/schulkern.core.v1.PickupService/"
	scheduleService  = "/schulkern.schedules.v1.ScheduleService/"
	postService      = "/schulkern.comm.v1.AnnouncementService/"
)

var reto = seed.Person{Email: "reto@example.ch", FirstName: "Reto", LastName: "Wyss", Roles: authz.RoleGuardian}

// restrictedHarness starts the test build with the features that tell where a child is; Reto keeps custody of Mael and has Leo as well.
func restrictedHarness(t *testing.T) (h *harness, karin *testfx.RPC, mael, leo, restriction string) {
	t.Helper()
	h = startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": os.Getenv(testfx.EnvSMTPAddr), "SCHULKERN_FEATURES": "epochs,schedules,comm,meals"})
	t.Cleanup(h.stop)
	h.setClock(zurich(2026, 10, 6, 9))
	mael = h.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	leo = h.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, reto.Email)
	h.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-17,)' FROM guardians JOIN users USING (user_id) WHERE email = $2`, leo, reto.Email)
	karin = h.rpcAs(seed.Karin)
	var saved corev1.SavePickupRestrictionResponse
	unary(t, karin, pickupService+"SavePickupRestriction", &corev1.SavePickupRestrictionRequest{IdempotencyKey: uuid.New().String(), StudentId: mael,
		GuardianId: h.text(`SELECT guardian_id::text FROM guardians JOIN users USING (user_id) WHERE email = $1`, reto.Email), Reference: "KESB 2027-014"}, &saved)
	return h, karin, mael, leo, saved.RestrictionId
}

// asked is a call about a student, made for Mael and for Leo.
type asked struct {
	method string
	req    func(student string) proto.Message
	res    proto.Message
}

func compare(t *testing.T, who *testfx.RPC, mael, leo string, calls []asked) {
	t.Helper()
	for _, c := range calls {
		proto.Reset(c.res)
		if code, msg := who.Unary(c.method, c.req(mael), c.res); code != codePermissionDenied || msg != "student" || proto.Size(c.res) != 0 {
			t.Errorf("%s for Mael: %d %q %v, want PERMISSION_DENIED student", c.method, code, msg, c.res)
		}
		// Leo has an empty plan, which nobody can send: that is no denial.
		if code, msg := who.Unary(c.method, c.req(leo), c.res); code != 0 && code != codeFailedPrecondition {
			t.Errorf("%s for Leo: %d %s", c.method, code, msg)
		}
		proto.Reset(c.res)
	}
}

// @UJ-10.E52
func TestRestriction_nothingTellsWhereTheChildIs(t *testing.T) {
	t.Parallel()
	h, _, mael, leo, _ := restrictedHarness(t)
	father, lukas := h.rpcAs(reto), h.rpcAs(seed.Lukas)
	day := &commonv1.LocalDate{Year: 2026, Month: 10, Day: 27}
	publish := func(title, child string) string {
		t.Helper()
		var saved commv1.SaveAnnouncementResponse
		unary(t, lukas, postService+"SaveAnnouncement", &commv1.SaveAnnouncementRequest{IdempotencyKey: uuid.New().String(), Publish: true, Content: &commv1.AnnouncementContent{
			Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_EVENT, Title: title, Text: "Warme Kleider mitgeben.",
			Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, GroupName: "Gruppe", Ids: []string{child}},
			Event:    &commv1.EventDetails{Day: day, StartsAt: "08:30", EndsAt: "11:30", Place: "Waldrand", Registration: true, RegisterUntil: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 20}},
		}}, &saved)
		return saved.Announcement.Id
	}
	events := map[string]string{mael: publish("Waldmorgen", mael), leo: publish("Museum", leo)}

	compare(t, father, mael, leo, []asked{
		{scheduleService + "GetSchedule", func(s string) proto.Message { return &schedulesv1.GetScheduleRequest{StudentId: s} }, &schedulesv1.GetScheduleResponse{}},
		{scheduleService + "RequestScheduleChange", func(s string) proto.Message {
			return &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: uuid.New().String(), StudentId: s, HalfDays: "1111111111", EffectiveFrom: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2}, Reason: "Arbeit"}
		}, &schedulesv1.RequestScheduleChangeResponse{}},
		{planService + "GetPlan", func(s string) proto.Message { return &epochsv1.GetPlanRequest{StudentId: s} }, &epochsv1.GetPlanResponse{}},
		{planService + "GetWeekGrid", func(s string) proto.Message { return &epochsv1.GetWeekGridRequest{StudentId: s} }, &epochsv1.GetWeekGridResponse{}},
		{planService + "SearchOfferings", func(s string) proto.Message { return &epochsv1.SearchOfferingsRequest{StudentId: s} }, &epochsv1.SearchOfferingsResponse{}},
		{planService + "GetWeekPlanPdf", func(s string) proto.Message { return &epochsv1.GetWeekPlanPdfRequest{StudentId: s} }, &epochsv1.GetWeekPlanPdfResponse{}},
		{planService + "SubmitPlan", func(s string) proto.Message {
			return &epochsv1.SubmitPlanRequest{IdempotencyKey: uuid.New().String(), StudentId: s}
		}, &epochsv1.SubmitPlanResponse{}},
		{"/schulkern.epochs.v1.CoachingService/ListCoachingAppointments", func(s string) proto.Message { return &epochsv1.ListCoachingAppointmentsRequest{StudentId: s} }, &epochsv1.ListCoachingAppointmentsResponse{}},
	})
	// His own events: Leo's he reads and answers, Mael's does not exist for him.
	for child, id := range events {
		want := 0
		if child == mael {
			want = codeNotFound
		}
		if code, msg := father.Unary(postService+"GetAnnouncement", &commv1.GetAnnouncementRequest{AnnouncementId: id}, &commv1.GetAnnouncementResponse{}); code != want {
			t.Errorf("the event: %d %s, want %d", code, msg, want)
		}
		if code, msg := father.Unary(postService+"RegisterChild", &commv1.RegisterChildRequest{IdempotencyKey: uuid.New().String(), AnnouncementId: id, StudentId: child, Coming: true}, &commv1.RegisterChildResponse{}); child == leo && code != 0 || child == mael && (code != codePermissionDenied || msg != "student") {
			t.Errorf("the registration: %d %s", code, msg)
		}
	}
	// The calendar, as a link his phone reads: Leo's event, nothing of Mael.
	var feed accountv1.CreateCalendarFeedResponse
	unary(t, father, calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY}, &feed)
	res, err := http.Get(h.ready.URL + feed.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "Leo: Museum") || strings.Contains(string(body), "Mael") || strings.Contains(string(body), "Waldmorgen") {
		t.Errorf("the calendar link:\n%s", body)
	}
	// The lunch stays readable, and he changes nothing of it (REQ-CUST-SAFE-012).
	var lunch mealsv1.GetFamilyMealsResponse
	unary(t, father, "/schulkern.meals.v1.MealService/GetFamilyMeals", &mealsv1.GetFamilyMealsRequest{}, &lunch)
	for _, c := range lunch.Children {
		if c.ByPhone != (c.StudentId == mael) {
			t.Errorf("the lunch of %s: by phone %t", c.FirstName, c.ByPhone)
		}
	}
	if len(lunch.Children) != 2 {
		t.Errorf("%d children with lunch", len(lunch.Children))
	}
	if code, msg := father.Unary("/schulkern.meals.v1.MealService/CancelMeal", &mealsv1.CancelMealRequest{IdempotencyKey: uuid.New().String(), StudentId: mael, Day: day}, &mealsv1.CancelMealResponse{}); code != codePermissionDenied || msg != "student" {
		t.Errorf("he cancels a lunch: %d %s", code, msg)
	}
	// What names no day, time or room stays: Mael's report of the year.
	if code, msg := father.Unary("/schulkern.epochs.v1.ReportService/GetYearReport", &epochsv1.GetYearReportRequest{StudentId: mael}, &epochsv1.GetYearReportResponse{}); code != 0 {
		t.Errorf("Mael's report: %d %s", code, msg)
	}
}

// The restriction itself and the numbers around it, next to the walk (walk_test.go, UJ-10.E50): nothing says that there is one.
func TestRestriction_theNamedPersonAsStaff(t *testing.T) {
	t.Parallel()
	h, karin, mael, leo, restriction := restrictedHarness(t)
	h.exec(`UPDATE users SET roles = roles | $2 WHERE email = $1`, reto.Email, int32(authz.RoleTeacher|authz.RoleSchoolAdmin))
	him := h.rpcAs(reto)
	for _, c := range []struct {
		who  string
		rpc  *testfx.RPC
		want int
	}{{"Karin", karin, 1}, {"Reto", him, 0}} {
		var all, own corev1.ListPickupRestrictionsResponse
		unary(t, c.rpc, pickupService+"ListPickupRestrictions", &corev1.ListPickupRestrictionsRequest{}, &all)
		if code, msg := c.rpc.Unary(pickupService+"ListPickupRestrictions", &corev1.ListPickupRestrictionsRequest{StudentId: mael}, &own); (code == 0) != (c.want == 1) || code != 0 && msg != "student" {
			t.Errorf("%s asks about Mael: %d %s", c.who, code, msg)
		}
		var trail corev1.ListAuditEntriesResponse
		unary(t, c.rpc, "/schulkern.core.v1.GovernanceService/ListAuditEntries", &corev1.ListAuditEntriesRequest{Actions: []string{"PICKUP_RESTRICTION_RECORDED"}}, &trail)
		var list corev1.GetPickupListResponse
		unary(t, c.rpc, pickupService+"GetPickupList", &corev1.GetPickupListRequest{Query: "Mael Wyss"}, &list)
		if len(all.Restrictions) != c.want || len(own.Restrictions) != c.want || len(trail.Entries) != c.want || int(trail.Total) != c.want || len(list.Children) != c.want {
			t.Errorf("%s reads %d and %d restrictions, %d of %d entries and %d children, want %d of each", c.who, len(all.Restrictions), len(own.Restrictions), len(trail.Entries), trail.Total,
				len(list.Children), c.want)
		}
	}
	if code, _ := him.Unary(pickupService+"EndPickupRestriction", &corev1.EndPickupRestrictionRequest{IdempotencyKey: uuid.New().String(), RestrictionId: restriction, RowVersion: 1},
		&corev1.EndPickupRestrictionResponse{}); code != codePermissionDenied {
		t.Errorf("he ends it: %d", code)
	}
	compare(t, him, mael, leo, []asked{
		{scheduleService + "GetSchedule", func(s string) proto.Message { return &schedulesv1.GetScheduleRequest{StudentId: s} }, &schedulesv1.GetScheduleResponse{}},
		{"/schulkern.epochs.v1.TeacherService/GetStudentWeekPlan", func(s string) proto.Message { return &epochsv1.GetStudentWeekPlanRequest{StudentId: s} }, &epochsv1.GetStudentWeekPlanResponse{}},
		{planService + "GetPlan", func(s string) proto.Message { return &epochsv1.GetPlanRequest{StudentId: s} }, &epochsv1.GetPlanResponse{}},
		{"/schulkern.epochs.v1.CoachingService/ListCoachingAppointments", func(s string) proto.Message { return &epochsv1.ListCoachingAppointmentsRequest{StudentId: s} }, &epochsv1.ListCoachingAppointmentsResponse{}},
	})
}
