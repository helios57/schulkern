//go:build e2e

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The walk of REQ-CUST-SAFE-012 (slice 9B.2): the person whom a pickup restriction names calls every RPC there is, with every feature on, as a
// guardian and as each kind of staff, and nothing she gets back holds what the restriction keeps from her. A new RPC is walked without a word here;
// a request with an ID the walk does not know fails, and so does a new kind of notice that is not hidden from her and not named as open.

// The marks stand where the child is, and where the other parent lives. They stand in no other place of the school.
const (
	markChild, markParent = "Zmarkmael", "Zmarksandra"
	markMail, markPhone   = "zmark@example.ch", "+41790007777"
	markStreet            = "Zmarkweg"
	markRoom              = "Zimmer Marks"
	markModule            = "Marksmodul"
	markRestriction       = "KESB 2026-114"
	markPlace             = "ZMARK" // begins everything that says where the child is: a room, a title, a note, an event
)

// ownNotices are the notices about a matter of his own that he still reads as a guardian, with his account as the subject.
var ownNotices = map[string]string{
	notify.KindGuardianLinked:   "his own rights",
	notify.KindGuardianFlags:    "his own rights",
	notify.KindGuardianUnlinked: "his own rights",
	"comm.conference_booked":    "the conference he booked",
	"comm.conference_joined":    "the conference he booked",
	"comm.conference_left":      "the conference he booked",
	"comm.conference_moved":     "the conference he booked",
	"comm.conference_off":       "the conference he booked",
	"comm.conference_day_off":   "the conference he booked",
	"comm.conference_entered":   "the conference he booked",
	"comm.conferences_open":     "the conferences he may book",
}

// noChild are the notices to an account that name no child and are about none: about the work of a teacher, or the school.
var noChild = map[string]string{}

// openAnswers are the answers that hold a mark and still tell nothing about the child, with the reason.
var openAnswers = map[string]map[string]string{
	"/schulkern.epochs.v1.ModuleService/ListAllModules":      {markModule: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/ListMyModules":       {markModule: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/GetModule":           {markModule: "the catalog"},
	"/schulkern.core.v1.SettingsService/GetSchoolSettings":   {markRoom: "the rooms of the school"},
	"/schulkern.epochs.v1.CatalogService/GetOffering":        {markModule: "the catalog", markRoom: "an offering of the catalog, without who is in it"},
	"/schulkern.epochs.v1.CatalogService/ListEpochOfferings": {markModule: "the catalog", markRoom: "the catalog"},
	"/schulkern.epochs.v1.TimetableService/GetTimetable":     {markModule: "the catalog", markRoom: "the timetable of the school, without who is in it"},
	"/schulkern.epochs.v1.TimetableService/GetTimetablePdf":  {markModule: "the catalog", markRoom: "the timetable of the school, without who is in it"},
	"/schulkern.epochs.v1.TeacherService/GetTeacherOffering": {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.core.v1.FamilyService/ListMyChildren":        {markChild: "his own child, by name", "ID": "his own child, by name"},
	"/schulkern.core.v1.ChoreService/ListFamilyChores":       {markChild: "the chores of his own child, no day and no place", "ID": "the chores of his own child"},
	"/schulkern.account.v1.AccountService/ListNotifications": {"ID": "his own rights link to the child"},
}

// notWalked are the RPCs the walk cannot call, with the reason.
var notWalked = map[string]string{
	"/schulkern.events.v1.EventService/Subscribe":            "the live stream; its scopes are tested in core/events",
	"/schulkern.epochs.v1.SurveyService/ExportSurveyResults": "a stream of answers without persons",
}

// walkWorld is a school in which everything there is about Mael exists.
type walkWorld struct {
	*harness
	mael, reto, retoGuardian, sandra, sandraUser string
	feeds                                        map[string]string // the paths of his calendar links from before
	ids                                          map[string][]string
}

// newWalkWorld builds it; without the ban it is the twin: the same school in which no restriction was recorded.
func newWalkWorld(t *testing.T, ban bool) *walkWorld {
	t.Helper()
	w := &walkWorld{harness: apiHarness(t, "epochs,schedules,comm,meals,learning,health")}
	w.setClock(zurich(2026, 10, 6, 9))
	w.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, reto.Email)
	w.exec(`UPDATE students SET first_name = $1 WHERE first_name = 'Mael' AND last_name = 'Wyss'`, markChild)
	w.exec(`UPDATE users SET first_name = $1 WHERE email = 'sandra@example.ch'`, markParent)
	w.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, notify_guardians, updated_at) SELECT time_grid_id, true, true, '2026-10-01' FROM time_grids
		ON CONFLICT (grid_id) DO UPDATE SET enabled = true, notify_guardians = true`)
	w.exec(`UPDATE rooms SET name = $1 WHERE name = 'Zimmer 2'`, markRoom)
	w.mael = w.text(`SELECT student_id::text FROM students WHERE first_name = $1`, markChild)
	w.reto = w.userID(reto)
	w.sandraUser = w.text(`SELECT user_id::text FROM users WHERE first_name = $1`, markParent)
	w.sandra = w.text(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, w.sandraUser)
	w.retoGuardian = w.text(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, w.reto)
	karin, lukas := w.rpcAs(seed.Karin), w.rpcAs(seed.Lukas)
	sandra := w.rpcAs(seed.Person{Email: "sandra@example.ch", FirstName: markParent, LastName: "Wyss", Roles: authz.RoleGuardian})
	key := func() string { return uuid.New().String() }

	unary(t, karin, "/schulkern.core.v1.MasterDataService/UpdateGuardianContact", &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(), Id: w.sandra,
		Address: &corev1.Address{Street: markStreet, BuildingNumber: "7", PostalCode: "3700", Town: "Spiez", CountryCode: "CH"},
		Phones:  []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: markPhone}}}, &corev1.UpdateGuardianContactResponse{})

	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	epoch := mine.Epochs[1].Id
	var settings corev1.GetSchoolSettingsResponse
	unary(t, lukas, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	room := settings.Settings.Rooms[slices.IndexFunc(settings.Settings.Rooms, func(r *corev1.Room) bool { return r.Name == markRoom })].Id
	subject := settings.Settings.Subjects[0].Id
	offer := func(title string, window int32, personal bool) (module, offering string) {
		var m epochsv1.CreateModuleResponse
		unary(t, lukas, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{
			Title: title, SubjectId: subject, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Beschreibung."}}, &m)
		req := &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: m.Module.Id,
			Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 1, FirstWindow: window, LastWindow: window, RoomId: room}}
		if personal {
			req.Fields.PersonalForStudentId = w.mael
		}
		var o epochsv1.CreateOfferingResponse
		unary(t, lukas, catalogService+"CreateOffering", req, &o)
		unary(t, lukas, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Offering.Id, OverrideReason: "x"}, &epochsv1.ReleaseOfferingResponse{})
		return m.Module.Id, o.Offering.Id
	}
	module, offering := offer(markModule, 3, false)
	_, personal := offer("ZMARKPERSONAL", 4, true)
	var enrolled epochsv1.EnrolResponse
	unary(t, karin, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.mael, OfferingId: offering}, &enrolled)
	w.exec(`UPDATE enrolments SET student_note = 'ZMARKNOTE' WHERE enrolment_id = $1::uuid`, enrolled.Enrolment.Id)
	unary(t, lukas, "/schulkern.epochs.v1.CoachingService/SaveCoachingAppointment", &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), OverrideReason: "x",
		Appointment: &epochsv1.CoachingAppointment{CoachUserId: w.userID(seed.Lukas), Weekday: 2, StartsAt: "10:10", EndsAt: "10:20", Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY,
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 13}, Note: "ZMARKCOACH", StudentIds: []string{w.mael}}}, &epochsv1.SaveCoachingAppointmentResponse{})
	var event commv1.SaveAnnouncementResponse
	unary(t, lukas, postService+"SaveAnnouncement", &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), Publish: true, Content: &commv1.AnnouncementContent{
		Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_EVENT, Title: "ZMARKEVENT", Text: "Warme Kleider.",
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, GroupName: "Gruppe", Ids: []string{w.mael}},
		Event: &commv1.EventDetails{Day: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 9}, StartsAt: "08:30", EndsAt: "11:30", Place: "ZMARKWALD", Registration: true,
			RegisterUntil: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 4}}}}, &event)
	unary(t, sandra, postService+"RegisterChild", &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: event.Announcement.Id, StudentId: w.mael, Coming: true, Message: "ZMARKMESSAGE"},
		&commv1.RegisterChildResponse{})
	var conference commv1.PublishConferencesResponse
	class := w.text(`SELECT e.class_id::text FROM student_enrollments e WHERE e.student_id = $1::uuid ORDER BY active_period LIMIT 1`, w.mael)
	unary(t, lukas, "/schulkern.comm.v1.ConferenceService/PublishConferences", &commv1.PublishConferencesRequest{IdempotencyKey: key(), TeacherId: w.userID(seed.Lukas),
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_CLASSES, Ids: []string{class}}, Day: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 10},
		First: "17:00", Count: 4, Minutes: 15, SeparateParents: true}, &conference)
	slot := w.text(`SELECT slot_id::text FROM conference_slots ORDER BY 1 LIMIT 1`)
	unary(t, sandra, "/schulkern.comm.v1.ConferenceService/BookConference", &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: w.mael, Note: "ZMARKTALK", AcceptOverlap: true},
		&commv1.BookConferenceResponse{})
	unary(t, karin, "/schulkern.meals.v1.MealService/SubscribeMeals", &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: w.mael,
		Plan: &mealsv1.MealPlan{Weekdays: []int32{1, 2}, Menu: mealsv1.MealMenu_MEAL_MENU_STANDARD, Period: mealsv1.MealPeriod_MEAL_PERIOD_YEAR,
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2}}}, &mealsv1.SubscribeMealsResponse{})
	// New half-days from a later day on, approved, and a request of his own that is still open.
	changed := func(who *testfx.RPC, halfDays string) string {
		var asked schedulesv1.RequestScheduleChangeResponse
		unary(t, who, scheduleService+"RequestScheduleChange", &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: key(), StudentId: w.mael, HalfDays: halfDays,
			EffectiveFrom: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 2}, Reason: "ZMARKREASON"}, &asked)
		return asked.Request.Id
	}
	approved := changed(sandra, "1111111110")
	var open schedulesv1.ListScheduleRequestsResponse
	unary(t, karin, scheduleService+"ListScheduleRequests", &schedulesv1.ListScheduleRequestsRequest{}, &open)
	unary(t, karin, scheduleService+"ApproveScheduleChange", &schedulesv1.ApproveScheduleChangeRequest{IdempotencyKey: key(), RequestId: approved, ScheduleVersion: open.Open[0].Preview.ScheduleVersion, OverrideReason: "x"}, &schedulesv1.ApproveScheduleChangeResponse{})
	pending := changed(w.rpcAs(reto), "1111111111")
	// Sandra's other child, for whom she books too; an event for both.
	leo := w.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	w.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		VALUES ($1::uuid, $2::uuid, true, true, true, true, true, false, '[2026-08-17,)')`, leo, w.sandra)
	unary(t, sandra, "/schulkern.comm.v1.ConferenceService/BookConference", &commv1.BookConferenceRequest{IdempotencyKey: key(), StudentId: leo, AcceptOverlap: true,
		SlotId: w.text(`SELECT slot_id::text FROM conference_slots ORDER BY 1 OFFSET 2 LIMIT 1`)}, &commv1.BookConferenceResponse{})
	unary(t, karin, "/schulkern.meals.v1.MealService/SubscribeMeals", &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: leo,
		Plan: &mealsv1.MealPlan{Weekdays: []int32{1}, Menu: mealsv1.MealMenu_MEAL_MENU_STANDARD, Period: mealsv1.MealPeriod_MEAL_PERIOD_YEAR,
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2}}}, &mealsv1.SubscribeMealsResponse{})
	var both commv1.SaveAnnouncementResponse
	unary(t, lukas, postService+"SaveAnnouncement", &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), Publish: true, Content: &commv1.AnnouncementContent{
		Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_LETTER, Title: "Theatergruppe", Text: "Kostüme mitbringen.",
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, GroupName: "Theater", Ids: []string{w.mael, leo}}}}, &both)
	// He teaches her personal offering, and has the links of both his calendars.
	w.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, personal, w.reto)
	w.feeds = map[string]string{}
	w.setClock(zurich(2026, 10, 7, 0))
	him := w.as(authz.RoleGuardian | authz.RoleTeacher)
	for name, kind := range map[string]accountv1.CalendarKind{"family": accountv1.CalendarKind_CALENDAR_KIND_FAMILY, "teacher": accountv1.CalendarKind_CALENDAR_KIND_TEACHER} {
		var feed accountv1.CreateCalendarFeedResponse
		unary(t, him, calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: kind}, &feed)
		w.feeds[name] = feed.Path
		if body := w.calendar(feed.Path); !strings.Contains(body, "ZMARK") && !strings.Contains(body, markModule) {
			t.Fatalf("his calendar %s without the restriction: %s", name, body)
		}
	}
	w.as(authz.RoleGuardian)
	restriction := corev1.SavePickupRestrictionResponse{RestrictionId: "00000000-0000-7000-8000-000000000000"}
	if ban {
		unary(t, w.again(seed.Karin), pickupService+"SavePickupRestriction", &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(), StudentId: w.mael, GuardianId: w.retoGuardian,
			Reference: markRestriction}, &restriction)
	}

	one := func(sql string, args ...any) []string { return []string{w.text(sql, args...)} }
	lukasID, nobody := w.userID(seed.Lukas), "00000000-0000-7000-8000-000000000000"
	student := []string{w.mael}
	w.ids = map[string][]string{
		"student_id": student, "student_ids": student,
		"id": {w.mael, w.sandra, w.retoGuardian, lukasID, offering, module, class}, "ids": {w.mael, w.sandra}, "person_id": {w.mael, w.sandra, w.sandraUser},
		"user_id": {w.sandraUser, lukasID}, "user_ids": {w.sandraUser}, "guardian_id": {w.sandra}, "guardian_user_id": {w.sandraUser}, "target_id": student,
		"epoch_id": {epoch}, "source_epoch_id": {epoch}, "target_epoch_id": {epoch}, "offering_id": {offering, personal}, "alternative_offering_id": {""}, "target_offering_id": {personal},
		"linked_offering_ids": {offering}, "module_id": {module}, "enrolment_id": {enrolled.Enrolment.Id},
		"replace_enrolment_id": {""}, "enrolment_ids": {enrolled.Enrolment.Id}, "appointment_id": one(`SELECT appointment_id::text FROM coaching_appointments WHERE note = 'ZMARKCOACH'`),
		"announcement_id": {event.Announcement.Id, both.Announcement.Id}, "slot_id": {slot}, "booking_id": one(`SELECT booking_id::text FROM conference_bookings LIMIT 1`),
		"subscription_id": one(`SELECT subscription_id::text FROM meal_subscriptions WHERE student_id = $1::uuid`, w.mael), "withdraw_subscription_id": {""}, "resume_subscription_id": {""},
		"request_id": {pending, approved}, "restriction_id": {restriction.RestrictionId}, "class_id": {class, ""}, "coach_user_id": {lukasID, ""}, "teacher_id": {lukasID}, "teacher_user_id": {lukasID}, "class_teacher_id": {lukasID},
		"successor_user_id": {lukasID}, "replacement_user_id": {lukasID}, "deputy_user_id": {lukasID}, "actor_user_id": {""},
		"grid_id": {""}, "students_grid_id": {""}, "site_id": {""}, "level_id": {"", w.text(`SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16')::text`, w.mael)},
		"room_id": {room}, "subject_id": {subject}, "year_id": {"", w.text(`SELECT academic_year_id::text FROM academic_years WHERE period @> date '2026-11-16'`)},
		"academic_year_id": {w.text(`SELECT academic_year_id::text FROM academic_years WHERE period @> date '2026-11-16'`)},
		"window_id":        {w.text(`SELECT w.time_window_id::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id WHERE g.is_default AND w.weekday = 1 AND w.position = 3`)},
		"idempotency_key":  nil, // a new one for each call
	}
	// Nothing of these exists about the child here; the walk names nobody with them.
	for _, name := range []string{"survey_id", "template_id", "self_module_id", "run_id", "recovery_id", "block_id", "sentence_id", "section_id", "key_id", "entry_id",
		"deputy_id", "chore_id", "catalog_id", "wave_id", "takedown_id", "staff_meal_id", "session_id", "removal_id", "passkey_id", "check_id", "assignment_id", "flag_id", "contact_id"} {
		w.ids[name] = []string{nobody}
	}
	return w
}

// markNotices writes a notice of every kind to Reto, as a change before the restriction left it: about the child, and about his own account with the
// child as the other record or without one.
func (w *walkWorld) markNotices(kinds []string) {
	w.t.Helper()
	w.exec(`DELETE FROM notifications WHERE user_id = $1::uuid`, w.reto)
	mark := "ZMARKNOTICE"
	payload := notify.Params{Before: mark, After: mark, Message: mark, Subject: mark, From: "16.11.2026"}.Marshal()
	for i, kind := range kinds {
		for j, about := range [][3]string{{"STUDENT", w.mael, ""}, {"ACCOUNT", w.reto, w.mael}, {"ACCOUNT", w.reto, ""}} {
			w.exec(`INSERT INTO notifications (user_id, created_at, category, kind, subject_kind, subject_id, related_id, payload)
				VALUES ($1::uuid, $2::timestamptz, 'people', $3, $4, $5::uuid, NULLIF($6, '')::uuid, $7)`,
				w.reto, fmt.Sprintf("2026-11-10 08:%02d:%02d+01", i, j), kind, about[0], about[1], about[2], payload)
		}
	}
}

// noticeKinds are the kinds of notices the installation renders.
func (w *walkWorld) noticeKinds() []string {
	w.t.Helper()
	var kinds []string
	if code, body := w.call("GET", "/notice-kinds", ""); code != 200 || json.Unmarshal([]byte(body), &kinds) != nil || len(kinds) < 40 {
		w.t.Fatalf("the kinds of notices: %d %s", code, body)
	}
	return kinds
}

// calendar is what a calendar link serves.
func (w *walkWorld) calendar(path string) string {
	w.t.Helper()
	res, err := http.Get(w.ready.URL + path)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return string(body)
}

// scan returns the marks in an answer, also inside its files.
func scan(m proto.Message, marks []string) []string {
	var hits []string
	look := func(text string) {
		for _, mark := range marks {
			if i := strings.Index(text, mark); i >= 0 && !slices.ContainsFunc(hits, func(h string) bool { return strings.HasPrefix(h, mark) }) {
				hits = append(hits, mark+" in «"+strings.ToValidUTF8(text[max(0, i-20):min(len(text), i+30)], "?")+"»")
			}
		}
	}
	named := func(field string) { // a filled field that is about a restriction tells that there is one
		if slices.Contains(marks, markRestriction) && (field == "not_to" || strings.Contains(field, "restriction")) {
			hits = append(hits, markRestriction+" in «"+field+"»")
		}
	}
	var walk func(protoreflect.Message)
	value := func(fd protoreflect.FieldDescriptor, v protoreflect.Value) {
		switch fd.Kind() {
		case protoreflect.StringKind:
			look(v.String())
		case protoreflect.BytesKind:
			look(plain(v.Bytes()))
		case protoreflect.MessageKind:
			walk(v.Message())
		}
	}
	walk = func(m protoreflect.Message) {
		if d, ok := m.Interface().(*commonv1.LocalDate); ok {
			look(fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day))
			return
		}
		m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			named(string(fd.Name()))
			switch {
			case fd.IsMap():
				v.Map().Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
					look(k.String())
					value(fd.MapValue(), v)
					return true
				})
			case fd.IsList():
				for i := range v.List().Len() {
					value(fd, v.List().Get(i))
				}
			default:
				value(fd, v)
			}
			return true
		})
	}
	walk(m.ProtoReflect())
	return hits
}

// plain is the text of a file: a PDF without its compression, a workbook as its sheets.
func plain(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF")):
		return string(pdftest.Plain(data))
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			panic(err)
		}
		var out strings.Builder
		for _, f := range r.File {
			c, err := f.Open()
			if err != nil {
				panic(err)
			}
			text, _ := io.ReadAll(c)
			c.Close()
			out.Write(text)
		}
		return out.String()
	}
	return string(data)
}

// requests are the requests of a method that the walk sends: every known ID of each field in turn.
func (w *walkWorld) requests(input protoreflect.MessageType) (out []proto.Message, unknown []string) {
	type choice struct {
		set func(protoreflect.Message)
		id  bool
	}
	base := input.New()
	var variants []choice
	fields := input.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		name := string(fd.Name())
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			continue
		}
		put := func(v protoreflect.Value) func(protoreflect.Message) {
			return func(m protoreflect.Message) {
				if fd.IsList() {
					m.Mutable(fd).List().Append(v)
				} else {
					m.Set(fd, v)
				}
			}
		}
		switch fd.Kind() {
		case protoreflect.StringKind:
			ids, known := w.ids[name]
			isID := name == "id" || name == "ids" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids")
			switch {
			case name == "idempotency_key":
			case isID && !known:
				unknown = append(unknown, name)
			case isID:
				for n, id := range ids {
					set := put(protoreflect.ValueOfString(id))
					if n == 0 {
						set(base)
					} else {
						clearAnd := func(m protoreflect.Message) { m.Clear(fd); set(m) }
						variants = append(variants, choice{clearAnd, true})
					}
				}
			case name == "locale":
				put(protoreflect.ValueOfString("de-CH"))(base)
			case name == "query" || name == "name":
				variants = append(variants, choice{put(protoreflect.ValueOfString(markChild[:5])), false})
			}
		case protoreflect.EnumKind:
			values := fd.Enum().Values()
			for n := 1; n < values.Len(); n++ {
				v := protoreflect.ValueOfEnum(values.Get(n).Number())
				if n == 1 && !fd.HasPresence() {
					put(v)(base)
				} else {
					variants = append(variants, choice{func(m protoreflect.Message) { m.Clear(fd); put(v)(m) }, false})
				}
			}
		case protoreflect.MessageKind:
			if fd.Message().FullName() == "schulkern.common.v1.LocalDate" && !fd.IsList() {
				day := (&commonv1.LocalDate{Year: 2026, Month: 11, Day: 16}).ProtoReflect()
				variants = append(variants, choice{put(protoreflect.ValueOfMessage(day)), false})
			}
		case protoreflect.Int32Kind:
			if name == "weekday" {
				variants = append(variants, choice{put(protoreflect.ValueOfInt32(1)), false})
			}
		}
	}
	add := func(m protoreflect.Message) {
		if fd := fields.ByName("idempotency_key"); fd != nil {
			m.Set(fd, protoreflect.ValueOfString(uuid.New().String()))
		}
		out = append(out, m.Interface())
	}
	add(proto.Clone(base.Interface()).ProtoReflect())
	for _, v := range variants {
		m := proto.Clone(base.Interface()).ProtoReflect()
		v.set(m)
		add(m)
	}
	if len(variants) > 1 { // all at once: a day with its weekday, a name with its kind
		m := proto.Clone(base.Interface()).ProtoReflect()
		for _, v := range variants {
			if !v.id {
				v.set(m)
			}
		}
		add(m)
	}
	return out, unknown
}

// hers are the IDs that are about the child or the other parent alone.
func (w *walkWorld) hers() []string {
	out := []string{w.mael, w.sandra, w.sandraUser}
	for _, name := range []string{"enrolment_id", "appointment_id", "booking_id", "subscription_id", "request_id"} {
		out = append(out, w.ids[name]...)
	}
	return append(out, w.ids["restriction_id"][0], w.ids["announcement_id"][0], w.ids["offering_id"][1])
}

// again signs a person in once more, later on the same or another day.
func (w *walkWorld) again(p seed.Person) *testfx.RPC {
	w.exec(`DELETE FROM auth_totp WHERE user_id = $1::uuid`, w.userID(p)) // the app is set up again, as the first time
	w.call("POST", "/quiesce", "")                                        // the mail of a notice would come between
	w.call("POST", "/clock", `{"advance":"61m"}`)                         // only a few sign-in links an hour
	return w.rpcAs(p)
}

// as gives Reto the roles and signs him in again.
func (w *walkWorld) as(roles authz.Role) *testfx.RPC {
	w.exec(`UPDATE users SET status = 'ACTIVE', roles = $2 WHERE user_id = $1::uuid`, w.reto, int32(roles))
	p := reto
	p.Roles = roles
	return w.again(p)
}

// walkedRoles are who he is while he asks: a guardian, each kind of staff, and both at once.
var walkedRoles = map[string]authz.Role{
	"a guardian":                    authz.RoleGuardian,
	"a teacher":                     authz.RoleTeacher,
	"the secretary":                 authz.RoleSecretary,
	"the school admin":              authz.RoleSchoolAdmin,
	"finance":                       authz.RoleFinanceAdmin,
	"the care staff":                authz.RoleCareStaff,
	"the kitchen":                   authz.RoleKitchenStaff,
	"the driver":                    authz.RoleBusDriver,
	"the data protection officer":   authz.RoleDPOAuditor,
	"a guardian and a teacher":      authz.RoleGuardian | authz.RoleTeacher,
	"a guardian and a school admin": authz.RoleGuardian | authz.RoleSchoolAdmin,
}

// notAsTwin are the RPCs whose answer differs from the twin's for a reason that is no error of the program, with the reason.
var notAsTwin = map[string]string{}

// @UJ-10.E50
//
// Every RPC in every role, reads first and then the commands, in two schools that differ by the restriction alone. What he names is refused in the
// same words; what he gets back holds no mark; and an RPC that answers him with an error the twin does not get is a finding too, so is every
// INTERNAL: a read that breaks on a view would only look closed.
func TestWalk_nothingTellsTheNamedPerson(t *testing.T) {
	methods := walkedMethods(t)
	names := slices.SortedFunc(maps.Keys(methods), func(a, b string) int {
		if x, y := authz.Reads(a), authz.Reads(b); x != y {
			if x {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for who, roles := range walkedRoles {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			w, twin := newWalkWorld(t, true), newWalkWorld(t, false)
			for _, x := range []*walkWorld{w, twin} {
				x.setClock(zurich(2026, 11, 16, 0))
				x.markNotices(x.noticeKinds()[:40])
			}
			marks := w.marks(roles)
			him, his := w.as(roles), twin.as(roles)
			subject := authz.Subject{UserID: w.reto, Roles: roles}
			guardian, calls, findings := roles.Has(authz.RoleGuardian), 0, 0
			find := func(where, format string, args ...any) {
				t.Helper()
				findings++
				t.Errorf("%s: "+format, append([]any{where}, args...)...)
			}
			for _, name := range names {
				m := methods[name]
				reqs, unknown := w.requests(m.input)
				same, _ := twin.requests(m.input)
				if len(unknown) > 0 {
					find(name, "the walk does not know what %v are: add them to walkWorld.ids", unknown)
				}
				if notWalked[name] != "" || !authz.AllowRPC(subject, name) {
					continue
				}
				told := map[string]bool{}
				for i, req := range reqs {
					res := m.output.New().Interface()
					code, msg := him.Unary(name, req, res)
					if code == codeUnauthenticated { // a command of his locked him out
						him = w.as(roles)
						code, msg = him.Unary(name, req, res)
					}
					calls++
					where := fmt.Sprintf("%s(%s)", name, shortRequest(req))
					named := w.namesHer(name, req)
					switch {
					case code == codeInternal:
						find(where, "INTERNAL")
					case named && guardian && authz.OpenToNamed(name): // the feature answers; the marks below say what it may not hold
					case named:
						if code != codePermissionDenied || msg != "student" {
							find(where, "%d %q for what is hers", code, msg)
						}
					default:
						twinCode, twinMsg := his.Unary(name, same[i], m.output.New().Interface())
						if twinCode == codeUnauthenticated {
							his = twin.as(roles)
							twinCode, twinMsg = his.Unary(name, same[i], m.output.New().Interface())
						}
						if (code != twinCode || msg != twinMsg) && notAsTwin[name] == "" {
							find(where, "%d %q, the twin %d %q", code, msg, twinCode, twinMsg)
						}
					}
					if hits := w.told(name, scan(res, marks)); code == 0 && len(hits) > 0 && !told[name] {
						told[name] = true
						find(where, "%s", strings.Join(hits, "; "))
					}
				}
			}
			t.Logf("%d calls, %d findings", calls, findings)
		})
	}
}

// marks are what nothing may hold that somebody with the roles gets back.
func (w *walkWorld) marks(roles authz.Role) []string {
	// The first day of the new half-days, as an answer or a text writes it, stands for the days.
	out := []string{markPlace, "2026-12-02", "02.12.2026", "2. Dezember", markRoom, markModule, markRestriction, markParent, markMail, markPhone, markStreet, "sandra@example.ch"}
	if !roles.Has(authz.RoleGuardian) {
		out = append(out, markChild, w.mael)
	}
	return out
}

// Every kind of notice the installation renders, written before the restriction: about the child, and to his own account with and without her.
func TestWalk_theNotices(t *testing.T) {
	w := newWalkWorld(t, true)
	w.setClock(zurich(2026, 11, 16, 0))
	kinds := w.noticeKinds()
	for _, roles := range []authz.Role{authz.RoleGuardian, authz.RoleGuardian | authz.RoleTeacher, authz.RoleTeacher, authz.RoleSchoolAdmin} {
		him := w.as(roles)
		for some := range slices.Chunk(kinds, 60) {
			w.markNotices(some)
			var list accountv1.ListNotificationsResponse
			unary(t, him, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{Locale: "de-CH", Limit: 200}, &list)
			for _, n := range list.Notifications {
				row := strings.Split(w.text(`SELECT kind || '|' || subject_kind || '|' || coalesce(related_id::text, '') FROM notifications WHERE notification_id = $1::uuid`, n.Id), "|")
				kind, subject, related := row[0], row[1], row[2]
				switch {
				case subject == "ACCOUNT" && related != "" && ownNotices[kind] != "":
				case subject == "ACCOUNT" && related == "" && (noChild[kind] != "" || ownNotices[kind] != ""):
				default:
					t.Errorf("roles %d: %s (%s, child %t): %q", roles, kind, subject, related != "", n.What)
				}
			}
		}
	}
}

// His calendar links, as a father and as a teacher, both from before the restriction.
func TestWalk_theCalendarLinks(t *testing.T) {
	w := newWalkWorld(t, true)
	w.setClock(zurich(2026, 11, 16, 0))
	for _, roles := range []authz.Role{authz.RoleGuardian, authz.RoleTeacher | authz.RoleGuardian} {
		w.as(roles)
		for name, path := range w.feeds {
			body := w.calendar(path)
			for _, mark := range append(w.marks(roles), markChild) {
				if strings.Contains(body, mark) {
					t.Errorf("roles %d: the link of %s holds %s", roles, name, mark)
				}
			}
		}
	}
}

// The live stream of a secretary whom the restriction names: a change of the child does not reach it, one of another child does.
func TestWalk_theStream(t *testing.T) {
	w := newWalkWorld(t, true)
	him, karin := w.as(authz.RoleSecretary), w.again(seed.Karin)
	stream := him.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{})
	next := func() []*eventsv1.Event {
		var batch eventsv1.SubscribeResponse
		if _, ok := him.Recv(stream, &batch); !ok {
			t.Fatal("the stream ended")
		}
		return batch.Events
	}
	next() // where it begins
	other := w.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	for _, id := range []string{w.mael, other} {
		unary(t, karin, "/schulkern.core.v1.MasterDataService/SetStudentLevel", &corev1.SetStudentLevelRequest{IdempotencyKey: uuid.New().String(), StudentId: id,
			LevelId: w.text(`SELECT level_id::text FROM school_levels WHERE level_id <> student_level_id($1::uuid, '2026-10-06', '2026-10-06') ORDER BY 1 LIMIT 1`, id)}, &corev1.SetStudentLevelResponse{})
	}
	for seen := false; !seen; {
		for _, e := range next() {
			if e.EntityId == w.mael || bytes.Contains(e.Payload, []byte(w.mael)) {
				t.Errorf("%s about the child", e.Type)
			}
			seen = seen || e.EntityId == other
		}
	}
}

// Sandra has another child at the school, whom no restriction concerns: that child stays in every list, without a word about her mother.
func TestWalk_theOtherChildStays(t *testing.T) {
	w := newWalkWorld(t, true)
	leo := w.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	him := w.as(authz.RoleSecretary)
	for _, c := range []struct {
		method string
		req    proto.Message
		res    proto.Message
	}{
		{"/schulkern.core.v1.MasterDataService/GetPerson", &corev1.GetPersonRequest{Id: leo}, &corev1.GetPersonResponse{}},
		{"/schulkern.core.v1.MasterDataService/ListPeople", &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: "Leo Keller"}, &corev1.ListPeopleResponse{}},
		{"/schulkern.core.v1.MasterDataService/ExportClassList", &corev1.ExportClassListRequest{Query: "Leo Keller"}, &corev1.ExportClassListResponse{}},
		{"/schulkern.comm.v1.ConferenceService/ListTeacherConferences", &commv1.ListTeacherConferencesRequest{}, &commv1.ListTeacherConferencesResponse{}},
		{"/schulkern.meals.v1.MealService/ListMealSubscriptions", &mealsv1.ListMealSubscriptionsRequest{}, &mealsv1.ListMealSubscriptionsResponse{}},
	} {
		unary(t, him, c.method, c.req, c.res)
		if len(scan(c.res, []string{leo})) == 0 {
			t.Errorf("%s: Leo is missing: %v", c.method, c.res)
		}
		if hits := scan(c.res, w.marks(authz.RoleSecretary)); len(hits) > 0 {
			t.Errorf("%s: %s", c.method, strings.Join(hits, "; "))
		}
	}
}

// He reads a list, changes something and saves it: the child he did not see there is still in it. A record that names her is refused as a whole.
func TestWalk_savingAListLosesNobody(t *testing.T) {
	w := newWalkWorld(t, true)
	him := w.as(authz.RoleSchoolAdmin)
	leo := w.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	var read commv1.GetAnnouncementResponse
	unary(t, him, postService+"GetAnnouncement", &commv1.GetAnnouncementRequest{AnnouncementId: w.ids["announcement_id"][1]}, &read)
	content := read.Announcement.GetContent()
	if ids := content.GetAudience().GetIds(); !slices.Equal(ids, []string{leo}) {
		t.Fatalf("the group as he reads it: %v", ids)
	}
	content.Title = "Neuer Titel"
	if code, msg := him.Unary(postService+"SaveAnnouncement", &commv1.SaveAnnouncementRequest{IdempotencyKey: uuid.New().String(), AnnouncementId: w.ids["announcement_id"][1], Publish: true,
		Version: read.Announcement.Version, Content: content}, &commv1.SaveAnnouncementResponse{}); code != codePermissionDenied || msg != "student" {
		t.Errorf("he saves it: %d %q", code, msg)
	}
	if code, msg := him.Unary("/schulkern.epochs.v1.CoachingService/SaveCoachingAppointment", &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: uuid.New().String(), OverrideReason: "x",
		Appointment: &epochsv1.CoachingAppointment{Id: w.ids["appointment_id"][0], CoachUserId: w.userID(seed.Lukas), Weekday: 2, StartsAt: "10:10", EndsAt: "10:20",
			Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY, FirstDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 13}, StudentIds: []string{leo}}},
		&epochsv1.SaveCoachingAppointmentResponse{}); code != codePermissionDenied || msg != "student" {
		t.Errorf("he saves the appointment: %d %q", code, msg)
	}
	for table, id := range map[string]string{"announcement_audiences": w.ids["announcement_id"][1], "coaching_appointment_students": w.ids["appointment_id"][0]} {
		column := map[string]string{"announcement_audiences": "announcement_id", "coaching_appointment_students": "appointment_id"}[table]
		if n := w.text(`SELECT count(*)::text FROM `+table+` WHERE `+column+` = $1::uuid AND student_id = $2::uuid`, id, w.mael); n != "1" {
			t.Errorf("%s lost the child", table)
		}
	}
}

// namesHer reports whether the request holds an ID that is about the child or the other parent alone; for a command also of the group with her in it.
func (w *walkWorld) namesHer(name string, req proto.Message) bool {
	text, hers := fmt.Sprint(req), w.hers()
	if !authz.Reads(name) {
		hers = append(hers, w.ids["announcement_id"][1])
	}
	return slices.ContainsFunc(hers, func(id string) bool { return strings.Contains(text, id) })
}

// told are the marks that are no open answer.
func (w *walkWorld) told(method string, hits []string) []string {
	return slices.DeleteFunc(hits, func(hit string) bool {
		for mark := range openAnswers[method] {
			if mark == "ID" {
				mark = w.mael
			}
			if strings.HasPrefix(hit, mark+" in ") {
				return true
			}
		}
		return false
	})
}

// shortRequest names the fields a request sets, without the keys.
func shortRequest(m proto.Message) string {
	var out []string
	m.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Name() != "idempotency_key" {
			out = append(out, string(fd.Name()))
		}
		return true
	})
	return strings.Join(out, ", ")
}

type walkedMethod struct {
	input, output protoreflect.MessageType
}

// walkedMethods are all RPCs of the installation.
func walkedMethods(t *testing.T) map[string]walkedMethod {
	t.Helper()
	out := map[string]walkedMethod{}
	var rpcs []protoreflect.MethodDescriptor
	protoregistry.GlobalFiles.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		if strings.HasPrefix(string(f.Package()), "schulkern.") {
			for i := range f.Services().Len() {
				for j := range f.Services().Get(i).Methods().Len() {
					rpcs = append(rpcs, f.Services().Get(i).Methods().Get(j))
				}
			}
		}
		return true
	})
	if len(rpcs) < 300 {
		t.Fatalf("only %d RPCs", len(rpcs))
	}
	for _, rpc := range rpcs {
		name := fmt.Sprintf("/%s/%s", rpc.Parent().FullName(), rpc.Name())
		in, err := protoregistry.GlobalTypes.FindMessageByName(rpc.Input().FullName())
		if err != nil {
			t.Fatal(err)
		}
		res, err := protoregistry.GlobalTypes.FindMessageByName(rpc.Output().FullName())
		if err != nil {
			t.Fatal(err)
		}
		if rpc.IsStreamingServer() && notWalked[name] == "" {
			t.Errorf("%s is a stream: say in notWalked why it needs no walk", name)
		}
		out[name] = walkedMethod{in, res}
	}
	return out
}
