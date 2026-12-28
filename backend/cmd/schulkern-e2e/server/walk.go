//go:build e2e

package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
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
	markPersonal          = "Einzelstunde Marks" // the title of the module of her personal offering
	markRestriction       = "KESB 2026-114"
	markInfo              = "Zmarkasthma" // her important information
	formService           = "/schulkern.core.v1.FamilyFormService/"
	markPlace             = "ZMARK" // begins everything that says where the child is: a room, a title, a note, an event
)

// ownNotices are the notices about a matter of his own that he still reads as a guardian, with his account as the subject.
var ownNotices = map[string]string{
	notify.KindGuardianLinked:   "his own rights",
	notify.KindGuardianFlags:    "his own rights",
	notify.KindGuardianUnlinked: "his own rights",
	"comm.conference_booked":    "the conference he booked",
	"comm.request_hint":         "his own list: that answers are missing, and how many but those of his own child and household, where no health field chose the children",
	"comm.conference_joined":    "the conference he booked",
	"comm.conference_left":      "the conference he booked",
	"comm.conference_moved":     "the conference he booked",
	"comm.conference_off":       "the conference he booked",
	"comm.conference_day_off":   "the conference he booked",
	"comm.conference_entered":   "the conference he booked",
	"comm.conferences_open":     "the conferences he may book",
	"comm.conference_invited":   "the conferences he may book",
	"comm.conference_reminder":  "the conferences he may book",
	"comm.conference_assigned":  "the conference he comes to",
	"comm.conference_confirmed": "the conference he booked",
	"comm.conference_without":   "a conference of a member of the team",
	"comm.conference_again":     "the conference he booked",
	"comm.conference_declined":  "the conference he asked for",
	"comm.conference_notes":     "the notes of the conference he came to",
}

// noChild are the notices to an account that name no child and are about none: about the work of a teacher, or the school.
var noChild = map[string]string{
	"documents.due":                    "a letter of the school is due, no child and no document",
	"documents.overdue":                "the day of a letter is over, no child and no document",
	"documents.ending":                 "documents run out, no child and no document",
	"documents.team_sent":              "a member of the team sent something, no child and no document",
	"documents.confirmations_ready":    "the confirmations for the communes wait, no child and no commune",
	"documents.team_due":               "a letter to the team is due, no child and no document",
	"documents.team_overdue":           "the day of a letter to the team is over, no child and no document",
	"documents.team_ending":            "documents of the team run out, no child and no document",
	"documents.team_returned":          "her own document, no child",
	"documents.team_removed":           "her own document, no child",
	"documents.team_letter":            "her own documents, no child",
	"documents.team_reminder":          "her own documents, no child",
	"documents.team_expires":           "her own document, no child",
	"comm.conference_round":            "a round of conferences by its name, no child",
	"comm.conference_unplaced":         "how many children have no slot, no name",
	"comm.conference_gone":             "her own time that is free again, no child",
	"comm.conference_unstaffed":        "who of the school left and for how many children, no name of a child",
	"comm.message_waits":               "during her own absence a message waits for her",
	"bus.driver_ends":                  "her work as the driver, no child",
	"bus.driver_rides":                 "about a child it is hidden; without one it names none",
	"bus.driver_route":                 "her work as the driver, no child",
	"bus.driver_set":                   "her work as the driver, no child",
	"bus.driver_unset":                 "her work as the driver, no child",
	"comm.back":                        "who stands in for whom, no child",
	"comm.delegate_away":               "who stands in for whom, no child",
	"comm.delegate_gone":               "who stands in for whom, no child",
	"comm.delegate_gone_office":        "who stands in for whom, no child",
	"comm.message":                     "about a child it is hidden; without one it names none",
	"meals.weekly":                     "her own lunch, no child",
	"meals.own_added":                  "her own lunch, no child",
	"meals.own_cancelled":              "her own lunch, no child",
	"meals.own_guest_cancelled":        "a guest of hers, no child",
	"comm.message_for":                 "about a child it is hidden; without one it names none",
	"comm.message_urgent":              "about a child it is hidden; without one it names none",
	"comm.quiet_hours":                 "who stands in for whom, no child",
	"comm.stand_in":                    "who stands in for whom, no child",
	"comm.stand_in_over":               "who stands in for whom, no child",
	"core.api_access_narrowed":         "accounts, roles and classes of the school, no child",
	"core.api_key_revoked":             "accounts, roles and classes of the school, no child",
	"core.calendar_renewed":            "accounts, roles and classes of the school, no child",
	"core.class_teacher_changed":       "accounts, roles and classes of the school, no child",
	"core.coach_deputy":                "accounts, roles and classes of the school, no child",
	"core.coach_deputy_office":         "accounts, roles and classes of the school, no child",
	"core.language_off":                "accounts, roles and classes of the school, no child",
	"core.provider_off":                "accounts, roles and classes of the school, no child",
	"core.recovery_decided":            "accounts, roles and classes of the school, no child",
	"core.recovery_opened":             "accounts, roles and classes of the school, no child",
	"core.recovery_own":                "accounts, roles and classes of the school, no child",
	"core.role_days":                   "accounts, roles and classes of the school, no child",
	"core.roles_changed":               "accounts, roles and classes of the school, no child",
	"core.staff_exit":                  "accounts, roles and classes of the school, no child",
	"core.staff_handover":              "accounts, roles and classes of the school, no child",
	"core.staff_away":                  "the staff plan of an adult, no child",
	"core.staff_day":                   "the staff plan of an adult, no child",
	"core.staff_plan":                  "the staff plan of an adult, no child",
	"core.visit":                       "a visitor of the school, no child",
	"safety.missing":                   "about a child it is hidden; without one it names none",
	"safety.alarm":                     "an alarm at a site, how many are missing only for a reader who sees everybody",
	"safety.roll_call":                 "about a child it is hidden; without one it names a list of the check-in",
	"dates.entered":                    "who of the team is there on a date",
	"dates.taken_off":                  "who of the team is there on a date",
	"dates.self_in":                    "who of the team is there on a date",
	"dates.self_out":                   "who of the team is there on a date",
	"dates.part_open":                  "the dates of the next school year, for the team",
	"dates.part_withdrawn":             "the dates of the next school year, for the team",
	"dates.part_deadline":              "the dates of the next school year, for the team",
	"dates.part_news":                  "the dates of the next school year, for the team",
	"dates.part_told":                  "the dates of the next school year, for the team",
	"dates.part_reminder":              "the dates of the next school year, for the team",
	"dates.part_feedback":              "the dates of the next school year, for the team",
	"year_coaches.part_open":           "that the coaches of the next school year are ready for the team; whatever names a child carries her",
	"year_coaches.part_withdrawn":      "that the coaches of the next school year are ready for the team; whatever names a child carries her",
	"year_coaches.part_deadline":       "that the coaches of the next school year are ready for the team; whatever names a child carries her",
	"year_coaches.part_reminder":       "that the coaches of the next school year are ready for the team; whatever names a child carries her",
	"year_classes.part_open":           "that the classes of the next school year are ready for the team; whatever names a child carries her",
	"year_classes.part_withdrawn":      "that the classes of the next school year are ready for the team; whatever names a child carries her",
	"year_classes.part_deadline":       "that the classes of the next school year are ready for the team; whatever names a child carries her",
	"year_classes.part_reminder":       "that the classes of the next school year are ready for the team; whatever names a child carries her",
	"dates.cancelled":                  "a date of the school",
	"dates.moved":                      "a date of the school",
	"dates.new":                        "a date of the school",
	"epochs.cancel_decided":            "an offering by its title, no child",
	"epochs.cancel_requested":          "an offering by its title, no child",
	"epochs.completions_open":          "an offering by its title, no child",
	"epochs.enrolment_open":            "the epochs and surveys of the school",
	"epochs.epoch_changed":             "the epochs and surveys of the school",
	"epochs.feedback_open":             "an offering by its title, no child",
	"epochs.module_hours_gone":         "an offering by its title, no child",
	"epochs.offering_cancelled":        "an offering by its title, no child",
	"epochs.offering_cancelled_plan":   "an offering by its title, no child",
	"epochs.offering_changed":          "an offering by its title, no child",
	"epochs.substitute":                "an offering by its title, no child",
	"epochs.offerings_copied":          "an offering by its title, no child",
	"epochs.offerings_created":         "an offering by its title, no child",
	"epochs.offerings_imported":        "an offering by its title, no child",
	"epochs.series_loosened_staff":     "an offering by its title, no child",
	"epochs.special_cover":             "an offering by its title, no child",
	"epochs.special_open":              "an offering by its title and who stood in, no child",
	"epochs.special_teacher":           "an offering by its title, no child",
	"epochs.special_teacher_day":       "a special day by its name, no child",
	"epochs.survey_moved":              "the epochs and surveys of the school",
	"epochs.survey_open":               "the epochs and surveys of the school",
	"epochs.survey_reminder":           "the epochs and surveys of the school",
	"epochs.survey_results":            "the epochs and surveys of the school",
	"epochs.taken_along":               "how many children a copy takes along, no name",
	"epochs.taken_dropped":             "how many children did not come along, no name",
	"epochs.copy_undone":               "the epochs of the school",
	"epochs.preparer_named":            "her own right, no child",
	"epochs.preparer_removed":          "her own right, no child",
	"epochs.teacher_added":             "an offering by its title, no child",
	"epochs.teacher_lead":              "an offering by its title, no child",
	"epochs.teacher_removed":           "an offering by its title, no child",
	"epochs.teacher_second":            "an offering by its title, no child",
	"epochs.window_changed":            "the epochs and surveys of the school",
	"epochs.year_planning_open":        "the epochs and surveys of the school",
	"health.emergency":                 "about a child it is hidden; without one it names none",
	"learning.year_report_due":         "how many reports wait, without a name",
	"learning.year_report_due_finish":  "how many reports wait, without a name",
	"learning.year_report_due_reading": "how many reports wait, without a name",
	"learning.year_report_handed_on":   "how many reports wait, without a name",
	"learning.year_report_opens":       "how many reports wait, without a name",
	"learning.year_report_read":        "how many reports wait, without a name",
	"learning.year_report_reopened":    "a report that is read, without a name",
	"learning.year_report_reminded":    "how many reports wait, without a name",
}

// openAnswers are the answers that hold a mark and still tell nothing about the child, with the reason.
var openAnswers = map[string]map[string]string{
	"/schulkern.epochs.v1.ReportService/GetEpochReport":                {markModule: "what the child learns, without a time or a place"},
	"/schulkern.epochs.v1.ReportService/GetEpochReportPdf":             {markModule: "what the child learns, without a time or a place"},
	"/schulkern.epochs.v1.ReportService/GetYearReport":                 {markModule: "what the child learns, without a time or a place"},
	"/schulkern.epochs.v1.ReportService/GetYearReportPdf":              {markModule: "what the child learns, without a time or a place"},
	"/schulkern.epochs.v1.ModuleService/ListAllModules":                {markModule: "the catalog", markPersonal: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/ListMyModules":                 {markModule: "the catalog", markPersonal: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/GetModule":                     {markModule: "the catalog"},
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialDay":             {markSpecial: "the offering itself, without her", markModule: "the offering of the epoch itself, without her", markRoom: "the rooms of the school"},
	"/schulkern.epochs.v1.SpecialDayService/SetOfferingCover":          {markModule: "the offering of the epoch itself, without her"},
	"/schulkern.epochs.v1.ModuleService/ArchiveModule":                 {markModule: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/RestoreModule":                 {markModule: "the catalog"},
	"/schulkern.epochs.v1.ModuleService/SetModuleRules":                {markModule: "the catalog"},
	"/schulkern.epochs.v1.CatalogService/CancelOffering":               {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.epochs.v1.CatalogService/CopyOffering":                 {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.epochs.v1.CatalogService/ReleaseOffering":              {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.epochs.v1.DaySheetService/GetDaySheetPdf":              {markModule: "the offerings of a day, without her"},
	"/schulkern.epochs.v1.DaySheetService/ListModuleCheckIns":          {markModule: "the offerings of a day, without her"},
	"/schulkern.epochs.v1.TeamDayService/GetTeamDay":                   {markModule: "the offerings of a day, without her"},
	"/schulkern.epochs.v1.TeamDayService/GetTeamDayPdf":                {markModule: "the offerings of a day, without her"},
	"/schulkern.epochs.v1.EnrolmentAdminService/GetOfferingEnrolments": {markModule: "the offering itself, without her", markRoom: "the offering itself, without her"},
	"/schulkern.epochs.v1.EvaluationService/GetOfferingFeedback":       {markModule: "the offering itself, without her"},
	"/schulkern.epochs.v1.ExportService/ExportControlSheet":            {markModule: "the offering itself, without her", markRoom: "the offering itself, without her"},
	"/schulkern.epochs.v1.ExportService/ExportParticipants":            {markModule: "the offering itself, without her", markRoom: "the offering itself, without her"},
	"/schulkern.epochs.v1.ExportService/GetExports":                    {markModule: "the offerings of the epoch", markRoom: "the offerings of the epoch"},
	"/schulkern.comm.v1.ConferenceService/GetConferenceForm":           {markRoom: "the rooms of the school"},
	"/schulkern.core.v1.SettingsService/GetSchoolSettings":             {markRoom: "the rooms of the school"},
	"/schulkern.epochs.v1.CatalogService/GetOffering":                  {markModule: "the catalog", markRoom: "an offering of the catalog, without who is in it"},
	"/schulkern.epochs.v1.CatalogService/ListEpochOfferings":           {markModule: "the catalog", markRoom: "the catalog"},
	"/schulkern.epochs.v1.TimetableService/GetTimetable":               {markModule: "the catalog", markRoom: "the timetable of the school, without who is in it"},
	"/schulkern.epochs.v1.TimetableService/GetTimetablePdf":            {markModule: "the catalog", markRoom: "the timetable of the school, without who is in it"},
	"/schulkern.epochs.v1.TeacherService/GetTeacherOffering":           {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.core.v1.SettingsService/SaveSchoolSettings":            {markRoom: "the rooms of the school"},
	"/schulkern.core.v1.SettingsService/SaveTimeGrid":                  {markRoom: "the rooms of the school"},
	"/schulkern.core.v1.SettingsService/SaveTimeWindows":               {markRoom: "the rooms of the school"},
	"/schulkern.core.v1.SettingsService/SetSubjectColour":              {markRoom: "the rooms of the school"},
	"/schulkern.core.v1.PickupService/SavePickupRestriction":           {markRestriction: "the one she has just recorded herself, about another child"},
	"/schulkern.epochs.v1.CatalogService/CreateOffering":               {markModule: "the offering itself", markRoom: "the offering itself"},
	"/schulkern.epochs.v1.CatalogService/UpdateOffering":               {markModule: "the offering itself, without her", markRoom: "the offering itself, without her"},
	"/schulkern.epochs.v1.EvaluationService/SaveOfferingFeedback":      {markModule: "the offering itself, without her"},
	"/schulkern.meals.v1.MenuService/SaveMenuWeek":                     {"2026-12-02": "a day of the menu of the school"},
	"/schulkern.health.v1.EmergencyListService/GetImportantInfo":       {markInfo: "what the team must know in an emergency, without who else wrote it"},
	"/schulkern.health.v1.DiagnosisService/GetDiagnosis":               {markInfo: "what he reads as a guardian with custody, without who else wrote it", markChild: "his own child, by name", "ID": "his own child"},
	"/schulkern.core.v1.FamilyService/ListMyChildren":                  {markChild: "his own child, by name", "ID": "his own child, by name"},
	"/schulkern.core.v1.ChoreService/ListFamilyChores":                 {markChild: "the chores of his own child, no day and no place", "ID": "the chores of his own child"},
	"/schulkern.account.v1.AccountService/ListNotifications":           {"ID": "his own rights link to the child"},
}

// notWalked are the RPCs the walk cannot call, with the reason.
var notWalked = map[string]string{
	"/schulkern.account.v1.AccountService/EndAllSessions": "it signs her out and says nothing",
	"/schulkern.events.v1.EventService/Subscribe":         "the live stream; its scopes are tested in core/events",
}

const (
	emergencyService = "/schulkern.health.v1.EmergencyListService/"
	weekPlanService  = "/schulkern.weekplans.v1.WeekPlanService/"
	pickupService    = "/schulkern.core.v1.PickupService/"
	scheduleService  = "/schulkern.schedules.v1.ScheduleService/"
	postService      = "/schulkern.comm.v1.AnnouncementService/"
	catalogService   = "/schulkern.epochs.v1.CatalogService/"
	planService      = "/schulkern.epochs.v1.PlanService/"
)

// Status codes of the answers.
const (
	codePermissionDenied = 7
	codeInternal         = 13
	codeUnauthenticated  = 16
)

var reto = seed.Person{Email: "reto@example.ch", FirstName: "Reto", LastName: "Wyss", Roles: authz.RoleGuardian}

// walkWorld is a school in which everything there is about Mael exists.
type walkWorld struct {
	*harness
	mael, reto, retoGuardian, sandra, sandraUser string
	feeds                                        map[string]string // the paths of his calendar links from before
	ids                                          map[string][]string
	neutral                                      map[string]string // IDs of records that are not about the child alone (walkWorld.full)
	// leosDraft is a draft of a week plan of Leo.
	leosDraft string
	// picture is a file that is a picture.
	picture []byte
}

// ban is what is recorded about Reto in a school of the walk.
type ban int

const (
	noBan       ban = iota // the twin: the same school in which no restriction was recorded
	banned                 // from the day on which it is recorded
	bannedLater            // from a day after everything the walk asks about: it counts from the day on which it is recorded too
)

// walkSchools are the schools of the walk as templates: the school is built once, a restriction is recorded in a clone of it once for each kind, and every
// test starts from a clone.
type walkSchools struct {
	templates map[ban]string
	built     map[ban]*walkWorld
}

// server starts one at the instant, on a clone of a template ("" for the fixture template), and saves the clone at its end when save is given.
func (s *walkSchools) server(t *testing.T, at time.Time, template, save string) *harness {
	t.Helper()
	return s.serverWith(t, at, template, save, nil)
}

// serverWith is server with more of the environment.
func (s *walkSchools) serverWith(t *testing.T, at time.Time, template, save string, more map[string]string) *harness {
	t.Helper()
	env := map[string]string{"SCHULKERN_TEST_SMTP_ADDR": os.Getenv(testfx.EnvSMTPAddr), "SCHULKERN_FEATURES": walkFeatures, "SCHULKERN_E2E_SAVE_AS": save,
		"SCHULKERN_E2E_NOW": at.Format(time.RFC3339)}
	if template != "" {
		env["SCHULKERN_E2E_TEMPLATE"], env["SCHULKERN_E2E_BUILT"] = template, "1"
	}
	maps.Copy(env, more)
	return startHarness(t, env)
}

// keep ends the server of a school and keeps its database as the template of a kind.
func (s *walkSchools) keep(kind ban, w *walkWorld) {
	w.t.Helper()
	w.save()
	s.built[kind] = w
}

func newWalkSchools(t *testing.T) *walkSchools {
	t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		t.Fatal(err)
	}
	s := &walkSchools{templates: map[ban]string{}, built: map[ban]*walkWorld{}}
	for _, kind := range []ban{noBan, banned, bannedLater} {
		var random [12]byte
		_, _ = rand.Read(random[:])
		s.templates[kind] = testfx.SessionTemplatePrefix + hex.EncodeToString(random[:])
	}
	t.Cleanup(func() {
		for _, name := range s.templates {
			_ = testfx.DropSessionTemplate(context.Background(), admin, name)
		}
	})
	s.keep(noBan, buildWalkWorld(t, s.server(t, zurich(2026, 10, 6, 9), "", s.templates[noBan])))
	for kind, from := range map[ban]*commonv1.LocalDate{banned: nil, bannedLater: {Year: 2027, Month: 6, Day: 1}} {
		w := s.built[noBan].on(s.server(t, zurich(2026, 10, 7, 4), s.templates[noBan], s.templates[kind]))
		var restriction corev1.SavePickupRestrictionResponse
		unary(t, w.again(seed.Karin), pickupService+"SavePickupRestriction", &corev1.SavePickupRestrictionRequest{IdempotencyKey: uuid.New().String(), StudentId: w.mael,
			GuardianId: w.retoGuardian, Reference: markRestriction, ValidFrom: from}, &restriction)
		w.ids["restriction_id"] = []string{restriction.RestrictionId}
		s.keep(kind, w)
	}
	return s
}

// on is the same school on another server: a clone of the database it was built in.
func (w *walkWorld) on(h *harness) *walkWorld {
	out := *w
	out.harness, out.ids, out.neutral = h, maps.Clone(w.ids), maps.Clone(w.neutral)
	return &out
}

// world starts a school of a kind for one test.
func (s *walkSchools) world(t *testing.T, kind ban) *walkWorld {
	t.Helper()
	h := s.server(t, zurich(2026, 10, 7, 6), s.templates[kind], "")
	t.Cleanup(h.stop)
	return s.built[kind].on(h)
}

// buildWalkWorld builds the school, without a restriction.
func buildWalkWorld(t *testing.T, h *harness) *walkWorld {
	t.Helper()
	w := &walkWorld{harness: h}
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
	_, personal := offer(markPersonal, 4, true)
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
	// Sandra reports her absent, writes to a teacher about her, and the office enters her bus and her access to a service.
	unary(t, sandra, "/schulkern.absences.v1.AbsenceService/ReportAbsence", &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: w.mael, Note: "ZMARKABSENCE",
		Days:       &absencesv1.AbsenceDays{FirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 18}, Half: absencesv1.AbsenceHalf_ABSENCE_HALF_DAY},
		CategoryId: w.text(`SELECT category_id::text FROM absence_categories WHERE builtin = 'ILLNESS'`)}, &absencesv1.ReportAbsenceResponse{})
	var thread commv1.StartThreadResponse
	unary(t, sandra, "/schulkern.comm.v1.MessageService/StartThread", &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: w.mael, Topic: "ZMARKTHREAD", Text: "ZMARKTEXT",
		Recipient: &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_TEACHER, UserId: w.userID(seed.Lukas)}}, &thread)
	var line busv1.SaveBusRouteResponse
	unary(t, karin, "/schulkern.bus.v1.BusRouteService/SaveBusRoute", &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: &busv1.BusRoute{Name: "Route Nord", Seats: 8, DriverUserId: w.userID(seed.Beat),
		Timetables: []*busv1.BusTimetable{{OutWeekdays: []int32{1, 2, 3, 4, 5}, ArrivesAt: "07:50", HomeWeekdays: []int32{1, 2, 4, 5}, DepartsAt: "15:50",
			Stops: []*busv1.BusStop{{Name: "Hofmatt", OutTime: "07:20", HomeTime: "16:10"}}}}}}, &line)
	unary(t, karin, "/schulkern.bus.v1.BusRouteService/SetStudentRides", &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: w.mael, FromDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2},
		Rides: []*busv1.StudentRide{{Weekday: 1, Direction: busv1.BusDirection_BUS_DIRECTION_OUT, StopId: line.Route.Timetables[0].Stops[0].Id}}}, &busv1.SetStudentRidesResponse{})
	unary(t, karin, "/schulkern.logins.v1.LoginServicesService/SaveLoginService", &loginsv1.SaveLoginServiceRequest{IdempotencyKey: key(),
		Service: &loginsv1.LoginServiceSettings{Name: "Leseclub", AllLevels: true, Fields: []*loginsv1.LoginField{{Name: "Konto"}}}}, &loginsv1.SaveLoginServiceResponse{})
	service, field := w.text(`SELECT service_id::text FROM login_services WHERE name = 'Leseclub'`), w.text(`SELECT field_id::text FROM login_fields f JOIN login_services s USING (service_id) WHERE s.name = 'Leseclub'`)
	unary(t, karin, "/schulkern.logins.v1.LoginsService/SaveLogins", &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: service,
		Rows: []*loginsv1.NewLogin{{StudentId: w.mael, Values: []*loginsv1.NewLoginValue{{FieldId: field, Text: "ZMARKLOGIN"}}}}}, &loginsv1.SaveLoginsResponse{})
	// Her week plan with a look back, and one of Leo's.
	unary(t, karin, "/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanLevel", &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), Enabled: true, Areas: []string{"Lesen"},
		LevelId: w.text(`SELECT student_level_id($1::uuid, '2026-10-06', '2026-10-06')::text`, w.mael)}, &weekplansv1.SaveWeekPlanLevelResponse{})
	var drawn bytes.Buffer
	if err := png.Encode(&drawn, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	w.picture = drawn.Bytes()
	var picture weekplansv1.AddWeekPlanPictureResponse
	unary(t, karin, weekPlanService+"AddWeekPlanPicture", &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Data: drawn.Bytes()}, &picture)
	weekPlan := func(student, text string) string {
		var plan weekplansv1.SaveWeekPlanResponse
		unary(t, karin, weekPlanService+"SaveWeekPlan", &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: student, Release: true,
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 5}, LastDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 9},
			Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: text, PictureId: picture.PictureId, Table: &weekplansv1.WeekPlanTable{Columns: []string{text}, Rows: 1}, Steps: []*weekplansv1.NewWeekPlanStep{{Text: text}}}}}}}, &plan)
		unary(t, karin, weekPlanService+"SaveWeekPlanReflection", &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Insights: text},
			&weekplansv1.SaveWeekPlanReflectionResponse{})
		return plan.PlanId
	}
	herPlan, leosPlan := weekPlan(w.mael, "ZMARKTASK"), weekPlan(leo, "Buch weiterlesen")
	var draft weekplansv1.SaveWeekPlanResponse
	unary(t, karin, weekPlanService+"SaveWeekPlan", &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: leo, FirstDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 12},
		LastDay: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 16}, Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Lesen"}}}, &draft)
	w.leosDraft = draft.PlanId
	// What is important about her, what Sandra reports and agrees to, and the emergency list that hangs.
	unary(t, karin, emergencyService+"SaveImportantInfo", &healthv1.SaveImportantInfoRequest{IdempotencyKey: key(), StudentId: w.mael, Text: markInfo}, &healthv1.SaveImportantInfoResponse{})
	unary(t, sandra, emergencyService+"ReportImportantInfo", &healthv1.ReportImportantInfoRequest{IdempotencyKey: key(), StudentId: w.mael, RowVersion: 1, Text: markInfo + ", Spray"},
		&healthv1.ReportImportantInfoResponse{})
	unary(t, sandra, emergencyService+"SetEmergencyListConsent", &healthv1.SetEmergencyListConsentRequest{IdempotencyKey: key(), StudentId: w.mael, Agree: true}, &healthv1.SetEmergencyListConsentResponse{})
	unary(t, sandra, emergencyService+"ReportImportantInfo", &healthv1.ReportImportantInfoRequest{IdempotencyKey: key(), StudentId: leo, Text: "Bienenstiche"}, &healthv1.ReportImportantInfoResponse{})
	if code, msg, paper := ask(karin, emergencyService+"PrintEmergencyList", &healthv1.PrintEmergencyListRequest{}, (&healthv1.PrintEmergencyListResponse{}).ProtoReflect().Type()); code != 0 ||
		len(scanAll(paper, []string{markInfo})) == 0 {
		t.Fatalf("the emergency list: %d %q", code, msg)
	}
	// Her diagnosis, a document about it and the consent for the team of her level.
	unary(t, karin, "/schulkern.health.v1.DiagnosisService/SaveDiagnosis", &healthv1.SaveDiagnosisRequest{IdempotencyKey: key(), StudentId: w.mael, Text: markInfo}, &healthv1.SaveDiagnosisResponse{})
	unary(t, sandra, "/schulkern.health.v1.DiagnosisService/SetDiagnosisConsent", &healthv1.SetDiagnosisConsentRequest{IdempotencyKey: key(), StudentId: w.mael, Agree: true}, &healthv1.SetDiagnosisConsentResponse{})
	w.exec(`INSERT INTO student_documents (document_id, student_id, shelf, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_by, uploaded_at)
		VALUES (gen_random_uuid(), $1::uuid, 'DIAGNOSES', decode(repeat('01', 40), 'hex'), repeat('0', 64), 'application/pdf', 1, true, $2::uuid, '2026-10-01')`, w.mael, w.sandraUser)
	// A document of the school's kinds about her, and one she does not need.
	contract, dentist := w.text(`SELECT kind_id::text FROM document_kinds WHERE name = 'Vertrag'`), w.text(`SELECT kind_id::text FROM document_kinds WHERE name = 'Zahnarztbestätigung'`)
	w.exec(`INSERT INTO student_documents (document_id, student_id, shelf, kind_id, dated_on, info_sealed, file_sha256, content_type, size_bytes, by_family, uploaded_by, uploaded_at)
		VALUES (gen_random_uuid(), $1::uuid, 'SCHOOL', $3::uuid, '2026-10-01', decode(repeat('02', 40), 'hex'), repeat('1', 64), 'application/pdf', 1, true, $2::uuid, '2026-10-01')`, w.mael, w.sandraUser, contract)
	unary(t, karin, "/schulkern.core.v1.DocumentService/SetDocumentMark", &corev1.SetDocumentMarkRequest{IdempotencyKey: key(), StudentId: w.mael, KindId: dentist,
		Mark: corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, Reason: "ZMARKNOTNEEDED"}, &corev1.SetDocumentMarkResponse{})
	// A letter about her that both parents have.
	letter := &corev1.GetLetterDraftRequest{StudentId: w.mael, TemplateId: w.text(`SELECT template_id::text FROM letter_templates WHERE name = 'Anmeldebestätigung'`), SignerUserId: w.userID(seed.Karin),
		Values: []*corev1.LetterValue{{Placeholder: "Eintrittsdatum", Value: "17. August 2026"}}}
	place, address := "Spielwil", "Sandra Wyss"
	letter.Place, letter.Address = &place, &address
	var drafted corev1.GetLetterDraftResponse
	unary(t, karin, letterService+"GetLetterDraft", letter, &drafted)
	var written corev1.WriteLetterResponse
	unary(t, karin, letterService+"WriteLetter", &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: letter, Fingerprint: drafted.Fingerprint}, &written)
	w.exec(`INSERT INTO letter_recipients (letter_id, guardian_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, written.Id, []string{w.sandra, w.retoGuardian})
	w.exec(`UPDATE letter_recipients SET sent_at = '2026-10-02'`)
	// Her commune, whose confirmation about her is finished; that about Leo waits.
	commune := w.text(`INSERT INTO communes (name, email) VALUES ('Gemeinde Talwil', 'schule@talwil.example.ch') RETURNING commune_id::text`)
	w.exec(`INSERT INTO student_communes (student_id, commune_id) SELECT unnest(ARRAY[$1::uuid, $2::uuid]), $3::uuid`, w.mael, leo, commune)
	w.exec(`UPDATE commune_settings SET prepare_month = 9, prepare_day = 1, since = '2026-08-01'`)
	w.exec(`INSERT INTO commune_preparations (academic_year_id, prepared_on) SELECT academic_year_id, '2026-09-01' FROM academic_years WHERE period @> date '2026-11-16'`)
	w.exec(`INSERT INTO letter_signers (user_id) VALUES ($1::uuid) ON CONFLICT DO NOTHING`, w.userID(seed.Karin))
	finished := finishConfirmation(w, karin, w.mael, commune)
	// The form: Sandra asks for a change of her health data and of what the school asks, and one she has not confirmed.
	form := func() *corev1.GetFamilyFormResponse {
		var f corev1.GetFamilyFormResponse
		unary(t, sandra, formService+"GetFamilyForm", &corev1.GetFamilyFormRequest{StudentId: w.mael}, &f)
		return &f
	}
	answer := func(field, text string) {
		for _, x := range form().Sections {
			for _, i := range x.Items {
				if i.Field.Key == field {
					unary(t, sandra, formService+"SaveFamilyFormAnswer", &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: w.mael, FieldKey: field, Seen: i.Seen,
						Value: &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: text}}}, &corev1.SaveFamilyFormAnswerResponse{})
				}
			}
		}
	}
	answer("health.important", markInfo+", Inhalator")
	answer("form.skills", markPlace+"SKILLS")
	unary(t, sandra, formService+"ConfirmFamilyForm", &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: w.mael, Seen: form().Seen}, &corev1.ConfirmFamilyFormResponse{})
	// The yearly check runs, and her family has not confirmed: she stands in the list of the open ones.
	unary(t, karin, formService+"SaveFamilyFormCheck", &corev1.SaveFamilyFormCheckRequest{IdempotencyKey: key(), Check: &corev1.FamilyFormCheck{
		Deadline: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 11}, RemindDays: []int32{7, 0}, EntryDays: 14}}, &corev1.SaveFamilyFormCheckResponse{})
	answer("form.skills", markPlace+"LATER")
	// The school asks for one thing more, and what Sandra answered waits for the office; she may consent for him.
	w.exec(`UPDATE student_guardians SET consent_authority = true WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, w.mael, w.sandra)
	village := w.text(`INSERT INTO permission_topics (name, description, options, position) VALUES ('Dorf', '', '{Nein,Ja}', 90) RETURNING topic_id::text`)
	unary(t, sandra, "/schulkern.core.v1.PermissionService/AnswerPermission", &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: w.mael, TopicId: village, Choice: 1, TextVersion: 1}, &corev1.AnswerPermissionResponse{})
	// The overview of the week plans is on for every level, and a date of the school is for hers.
	w.exec(`INSERT INTO plan_overview_levels (level_id, enabled, updated_at) SELECT level_id, true, '2026-10-01' FROM school_levels ON CONFLICT (level_id) DO UPDATE SET enabled = true`)
	w.exec(`WITH d AS (INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT (SELECT academic_year_id FROM academic_years WHERE period @> date '2026-11-16'),
			(SELECT kind_id FROM date_kinds WHERE NOT day_off LIMIT 1), 'Stufenabend', '2026-11-19', '2026-11-19' RETURNING date_id)
		INSERT INTO school_date_places (date_id, level_id) SELECT date_id, student_level_id($1::uuid, '2026-11-16', '2026-11-16') FROM d`, w.mael)
	// He teaches her personal offering, and has the links of both his calendars.
	w.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, personal, w.reto)
	w.feeds = map[string]string{}
	w.setClock(zurich(2026, 10, 7, 0))
	him := w.as(authz.RoleGuardian | authz.RoleTeacher)
	for name, kind := range map[string]accountv1.CalendarKind{"family": accountv1.CalendarKind_CALENDAR_KIND_FAMILY, "teacher": accountv1.CalendarKind_CALENDAR_KIND_TEACHER} {
		var feed accountv1.CreateCalendarFeedResponse
		unary(t, him, calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: kind}, &feed)
		w.feeds[name] = feed.Path
		if body := w.calendar(feed.Path); !strings.Contains(body, "ZMARK") && !strings.Contains(body, markModule) && !strings.Contains(body, markPersonal) {
			t.Fatalf("his calendar %s without the restriction: %s", name, body)
		}
	}

	// The next school year in preparation, with every child of today in its lists (REQ-CUST-GOV-062).
	var now corev1.GetSchoolSettingsResponse
	unary(t, karin, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now)
	unary(t, karin, settingsService+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: key(), ExpectedVersion: now.Settings.Version,
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: &corev1.SchoolCalendar{FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2028, Month: 7, Day: 7}}}},
		&corev1.SaveSchoolSettingsResponse{})
	// A child who enters keeps the year from being removed by the walk.
	w.exec(`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Noa', 'Zimmerli', 'de-CH', '2026-10-06', '2026-10-06') RETURNING student_id)
		INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) SELECT student_id, '2027-08-16', 1, 'OFFICE', '2026-10-06' FROM s`)
	prepared := w.text(`SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)`)

	one := func(sql string, args ...any) []string { return []string{w.text(sql, args...)} }
	rounds := w.conferenceRounds(karin, sandra)
	lukasID, nobody := w.userID(seed.Lukas), "00000000-0000-7000-8000-000000000000"
	student := []string{w.mael}
	w.ids = map[string][]string{
		"student_id": student, "student_ids": student,
		"id": {w.mael, w.sandra, w.retoGuardian, lukasID, offering, module, class, written.Id}, "ids": {w.mael, w.sandra}, "person_id": {w.mael, w.sandra, w.sandraUser},
		"user_id": {w.sandraUser, lukasID}, "user_ids": {w.sandraUser}, "add_user_ids": {lukasID}, "remove_user_ids": {lukasID}, "guardian_id": {w.sandra}, "guardian_ids": {w.sandra}, "overwrite_ids": {}, "guardian_user_id": {w.sandraUser}, "target_id": student,
		"for_user_id": {"", w.sandraUser}, "also_student_ids": student,
		"epoch_id": {epoch}, "source_epoch_id": {epoch}, "target_epoch_id": {epoch}, "offering_id": {offering, personal}, "alternative_offering_id": {""}, "target_offering_id": {personal},
		"duty_id": append([]string{offering, personal}, one(`SELECT appointment_id::text FROM coaching_appointments WHERE note = 'ZMARKCOACH'`)...), "teacher_ids": {lukasID}, "replaced_id": {lukasID},
		"linked_offering_ids": {offering}, "module_id": {module}, "enrolment_id": {enrolled.Enrolment.Id},
		"replace_enrolment_id": {""}, "instead_enrolment_id": {enrolled.Enrolment.Id}, "enrolment_ids": {enrolled.Enrolment.Id}, "appointment_id": one(`SELECT appointment_id::text FROM coaching_appointments WHERE note = 'ZMARKCOACH'`),
		"announcement_id": {event.Announcement.Id, both.Announcement.Id}, "slot_id": {slot}, "booking_id": one(`SELECT booking_id::text FROM conference_bookings LIMIT 1`),
		"subscription_id": one(`SELECT subscription_id::text FROM meal_subscriptions WHERE student_id = $1::uuid`, w.mael), "withdraw_subscription_id": {""}, "resume_subscription_id": {""}, "seen_subscription_ids": {},
		"request_id": {pending, approved}, "restriction_id": {nobody}, "class_id": {class, ""}, "coach_user_id": {lukasID, ""}, "teacher_id": {lukasID}, "teacher_user_id": {lukasID}, "class_teacher_id": {lukasID},
		"successor_user_id": {lukasID}, "replacement_user_id": {lukasID}, "deputy_user_id": {lukasID}, "actor_user_id": {""},
		"grid_id": {""}, "students_grid_id": {""}, "site_id": {""}, "level_id": {"", w.text(`SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16')::text`, w.mael)},
		"room_id": {room}, "subject_id": {subject}, "year_id": {"", w.text(`SELECT academic_year_id::text FROM academic_years WHERE period @> date '2026-11-16'`), prepared},
		"from_class_id": {class}, "to_class_id": {""},
		"academic_year_id": {w.text(`SELECT academic_year_id::text FROM academic_years WHERE period @> date '2026-11-16'`)},
		"window_id":        {w.text(`SELECT w.time_window_id::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id WHERE g.is_default AND w.weekday = 1 AND w.position = 3`)},
		"idempotency_key":  nil, // a new one for each call
		"absence_id":       one(`SELECT absence_id::text FROM absences WHERE note = 'ZMARKABSENCE'`), "route_id": {line.Route.Id}, "service_id": {service}, "field_id": {field}, "field_ids": {field},
		"category_id": one(`SELECT category_id::text FROM absence_categories WHERE builtin = 'ILLNESS'`), "list_id": {w.text(`SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16')::text`, w.mael), ""}, "role_id": one(`SELECT role_id::text FROM contact_roles ORDER BY 1 LIMIT 1`), "thread_id": one(`SELECT thread_id::text FROM threads WHERE topic = 'ZMARKTHREAD'`),
		"driver_user_id": {w.userID(seed.Beat)}, "co_teacher_id": {""}, "responsible_user_id": {lukasID}, "reader_user_id": {lukasID}, "seen_user_id": {""}, "date_ids": one(`SELECT date_id::text FROM school_dates WHERE title = 'Stufenabend'`), "date_id": one(`SELECT date_id::text FROM school_dates WHERE title = 'Stufenabend'`),
		"unit_id":    student,
		"commune_id": {commune, ""}, "seen_commune_id": {commune, ""}, "sending_id": {finished},
		"trial_child_id": {""}, "template_id": {""}, "signer_user_id": {""}, "letter_id": {written.Id},
		"print_id":    one(`SELECT print_id::text FROM emergency_list_prints`),
		"change_id":   one(`SELECT change_id::text FROM family_form_changes WHERE field_key = 'form.skills'`),
		"block_ids":   one(`SELECT block_id::text FROM family_form_blocks WHERE builtin = 'SKILLS'`),
		"document_id": append(one(`SELECT document_id::text FROM student_documents WHERE kind_id IS NULL`), one(`SELECT document_id::text FROM student_documents WHERE kind_id IS NOT NULL`)...),
		"level_ids":   one(`SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16')::text`, w.mael),
	}
	w.sharedTalk(karin)
	w.ids["topic_id"], w.ids["topic_ids"], w.ids["request_ids"] = []string{village}, []string{village}, one(`SELECT request_id::text FROM permission_requests`)
	w.ids["round_id"], w.ids["plan_id"] = rounds, one(`SELECT plan_id::text FROM conference_plans`)
	w.ids["series_id"] = one(`SELECT c.series_id::text FROM conference_series c JOIN conference_series_students x USING (series_id) WHERE c.group_id IS NOT NULL AND x.student_id = $1::uuid`, w.mael)
	w.ids["kind_id"] = append(one(`SELECT kind_id::text FROM document_kinds WHERE name = 'Vertrag'`), one(`SELECT kind_id::text FROM date_kinds WHERE NOT day_off LIMIT 1`)...)
	w.ids["opening_id"] = []string{uuid.New().String()}
	w.ids["list_id"] = one(`SELECT list_id::text FROM child_lists WHERE title = 'Klassenliste'`)
	w.ids["visit_id"] = one(`INSERT INTO visits (day, parts, first_name, last_name, eats, updated_at) VALUES ('2026-11-20', B'100', 'Karl', 'Rundgang', false, '2026-11-01') RETURNING visit_id::text`)
	// A drill that ended with the child missing, and one that runs, on which somebody has ticked her.
	for _, ended := range []string{"'2026-11-13 09:20+01'", "NULL"} {
		alarm := one(`INSERT INTO evacuation_events (kind, site_name, day, unknown, school, coming_from, started_at, counting_since, last_sign_at, expected, ended_at, missing_children, unanswered)
			SELECT 'DRILL', '', at::date, false, true, '', at, at, at, 1, ` + ended + `, CASE WHEN ` + ended + ` IS NULL THEN 0 ELSE 1 END, CASE WHEN ` + ended + ` IS NULL THEN 0 ELSE 1 END
			FROM (SELECT CASE WHEN ` + ended + ` IS NULL THEN timestamptz '2026-11-16 00:00+01' ELSE '2026-11-13 09:00+01' END AS at) x RETURNING event_id::text`)
		w.exec(`WITH p AS (INSERT INTO evacuation_people (event_id, person_id, student_id, who, first_name, last_name, class_name, standing, why, other_site, from_time, until_time, remark)
			SELECT $1::uuid, student_id, student_id, 'CHILD', first_name, last_name, '', 'EXPECTED', 2, CASE WHEN student_id = $2::uuid THEN 'ZMARKALARM' ELSE '' END, '', '09:55', '' FROM students WHERE student_id IN ($2::uuid, $3::uuid) RETURNING entry_id)
			INSERT INTO evacuation_marks (mark_id, entry_id, state, user_id, tapped_at, received_at, late, replaces) SELECT gen_random_uuid(), entry_id, 'MISSING', $4::uuid, started_at, started_at, false, '{}'
			FROM p JOIN evacuation_events e ON e.event_id = $1::uuid`, alarm[0], w.mael, leo, lukasID)
		w.ids["evacuation_id"] = append(w.ids["evacuation_id"], alarm...)
	}
	// Her case is open, and the colleagues who were told of it are not the named person.
	w.ids["case_id"] = one(`INSERT INTO missing_child_cases (student_id, source, event_id, drill, site_name, class_name, opened_at, opened_by, told, tells_office, parents_wait_since)
		VALUES ($1::uuid, 'EVACUATION', $2::uuid, true, 'ZMARKCASE', '', '2026-11-13 09:20+01', $3::uuid, 'ZMARKTOLD', true, '2026-11-13 09:20+01') RETURNING case_id::text`, w.mael, w.ids["evacuation_id"][0], lukasID)
	w.ids["plan_id"], w.ids["plan_ids"] = []string{herPlan}, []string{herPlan}
	w.ids["picture_id"] = one(`SELECT picture_id::text FROM week_plan_tasks WHERE plan_id = $1::uuid`, herPlan)
	w.ids["area_id"] = one(`SELECT area_id::text FROM week_plan_areas WHERE plan_id = $1::uuid`, herPlan)
	w.ids["task_id"] = one(`SELECT task_id::text FROM week_plan_tasks WHERE plan_id = $1::uuid`, herPlan)
	w.ids["step_id"] = one(`SELECT step_id::text FROM week_plan_steps WHERE task_id = $1::uuid`, w.ids["task_id"][0])
	w.ids["before_id"], w.ids["missing_ids"], w.ids["unsettled_ids"] = []string{""}, student, student
	// The chores of her level are given by the day (REQ-CUST-OPS-042): hers of a day would say that she is there on it.
	w.exec(`INSERT INTO chore_rules (level_id, by_level, period, checking, parents, again) SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16'), true, 'DAY', 'DAILY', true, true`, w.mael)
	w.ids["chore_id"] = one(`INSERT INTO chores (level_id, site_id, name, created_by, created_at) SELECT student_level_id($1::uuid, '2026-11-16', '2026-11-16'), student_site_id($1::uuid, '2026-11-16'), 'Garderobe', $2::uuid, '2026-11-13' RETURNING chore_id::text`, w.mael, lukasID)
	w.ids["assignment_id"] = one(`INSERT INTO chore_assignments (chore_id, student_id, day, skipped, created_by, created_at) VALUES ($1::uuid, $2::uuid, '2026-12-02', false, $3::uuid, '2026-11-13') RETURNING assignment_id::text`, w.ids["chore_id"][0], w.mael, lukasID)
	w.ids["term_id"], w.ids["again_of"] = []string{epoch}, []string{""}
	// Nothing of these exists about the child here; the walk names nobody with them.
	for _, name := range []string{"survey_id", "self_module_id", "run_id", "recovery_id", "block_id", "sentence_id", "section_id", "key_id", "entry_id",
		"deputy_id", "catalog_id", "wave_id", "takedown_id", "staff_meal_id", "session_id", "removal_id", "passkey_id", "check_id", "flag_id", "contact_id", "attachment_ids", "extra_id", "message_id", "move_id", "offer_id", "other_user_ids",
		"suggestion_id", "copy_id", "meeting_id"} {
		w.ids[name] = []string{nobody}
	}
	w.neutral = map[string]string{"chore_id": w.ids["chore_id"][0], "term_id": epoch, "student_id": leo, "student_ids": leo, "guardian_id": w.text(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'mirjam@example.ch'`), "guardian_ids": w.text(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'mirjam@example.ch'`),
		"user_id": lukasID, "user_ids": lukasID, "teacher_id": lukasID, "coach_user_id": lukasID, "teacher_user_id": lukasID, "class_teacher_id": lukasID, "successor_user_id": w.userID(seed.TeacherNamed("Lang").Person()),
		"driver_user_id": w.userID(seed.Beat), "offering_id": offering, "duty_id": offering, "module_id": module, "class_id": class, "class_ids": class, "epoch_id": epoch, "room_id": room, "subject_id": subject,
		"service_id": service, "field_id": field, "route_id": line.Route.Id, "grid_id": w.text(`SELECT time_grid_id::text FROM time_grids WHERE is_default`), "level_id": w.ids["level_ids"][0], "level_ids": w.ids["level_ids"][0],
		"kind_id": w.text(`SELECT kind_id::text FROM date_kinds WHERE NOT day_off LIMIT 1`), "date_id": w.ids["date_id"][0], "academic_year_id": w.ids["academic_year_id"][0], "delegate_id": w.userID(seed.Lukas),
		"visit_id": w.ids["visit_id"][0], "category_id": w.ids["category_id"][0], "deputy_user_id": w.userID(seed.TeacherNamed("Lang").Person()), "year_id": w.ids["academic_year_id"][0],
		"evacuation_id": w.ids["evacuation_id"][1], "missing_ids": leo, "picture_id": w.ids["picture_id"][0], "plan_id": leosPlan, "plan_ids": leosPlan, "round_id": rounds[0],
		"commune_id": commune, "seen_commune_id": commune, "signer_user_id": w.userID(seed.Karin), "template_id": w.text(`SELECT template_id::text FROM letter_templates WHERE name = 'Schulbestätigung'`),
		"series_id": w.text(`SELECT c.series_id::text FROM conference_series c JOIN conference_series_students x USING (series_id) WHERE c.group_id IS NOT NULL AND x.student_id = $1::uuid`, leo)}
	// A special day that names her, on a Friday beside what the other requests look at, and her offering in it.
	special, only := w.special("2026-11-27", markSpecial, lukasID, true)
	w.exec(`DELETE FROM special_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid`, only, w.reto)
	w.exec(`DELETE FROM special_enrolments WHERE offering_id = $1::uuid AND student_id <> $2::uuid`, only, w.mael)
	w.exec(`DELETE FROM special_day_students WHERE special_day_id = $1::uuid AND student_id <> $2::uuid`, special, w.mael)
	w.ids["special_day_id"], w.ids["substitute_id"] = []string{special}, []string{"", lukasID}
	return w
}

// conferenceRounds makes a template and two rounds of conferences for the whole school, the first one open: Lukas is in the team of the child, Sandra has a
// slot with a remark, and the team wrote one of its own.
func (w *walkWorld) conferenceRounds(karin, sandra *testfx.RPC) []string {
	w.t.Helper()
	const service = "/schulkern.comm.v1.ConferenceRoundService/"
	settings := &commv1.ConferenceSettings{Minutes: 20, Starts: []string{"08:00", "08:25", "08:50"}, ForAll: true, DeadlineDays: 7, Remind: true, RemindDays: 3, Assign: true}
	unary(w.t, karin, service+"SaveConferencePlan", &commv1.SaveConferencePlanRequest{IdempotencyKey: uuid.New().String(), Plan: &commv1.ConferencePlan{Name: "Runde", Groups: []*commv1.ConferenceSettings{settings}}},
		&commv1.SaveConferencePlanResponse{})
	var out []string
	for _, day := range []string{"2026-12-16", "2027-01-20"} {
		date := w.text(`INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT (SELECT academic_year_id FROM academic_years WHERE period @> $1::date),
			(SELECT kind_id FROM date_kinds WHERE NOT day_off LIMIT 1), 'Gespräche', $1::date, $1::date RETURNING date_id::text`, day)
		var saved commv1.SaveConferenceRoundResponse
		unary(w.t, karin, service+"SaveConferenceRound", &commv1.SaveConferenceRoundRequest{IdempotencyKey: uuid.New().String(), Round: &commv1.ConferenceRound{Name: "Runde",
			Groups: []*commv1.ConferenceGroup{{Settings: settings, DateId: date, Deadline: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 9}}}}}, &saved)
		out = append(out, saved.RoundId)
	}
	unary(w.t, karin, service+"OpenConferenceRound", &commv1.OpenConferenceRoundRequest{IdempotencyKey: uuid.New().String(), RoundId: out[0], Version: 1}, &commv1.OpenConferenceRoundResponse{})
	w.exec(`UPDATE conference_round_students SET remark = 'ZMARKREMARK', exclude_reason = 'ZMARKEXCLUDED' WHERE student_id = $1::uuid`, w.mael)
	unary(w.t, sandra, "/schulkern.comm.v1.ConferenceService/BookConference", &commv1.BookConferenceRequest{IdempotencyKey: uuid.New().String(), StudentId: w.mael, Note: "ZMARKROUND", AcceptOverlap: true,
		SlotId: w.text(`SELECT s.slot_id::text FROM conference_slots s JOIN conference_series c USING (series_id) JOIN conference_series_students x USING (series_id)
			WHERE c.group_id IS NOT NULL AND x.student_id = $1::uuid ORDER BY lower(s.period) LIMIT 1`, w.mael)}, &commv1.BookConferenceResponse{})
	return out
}

// sharedTalk is a short talk about the child that both parents read, with an addition that is not shared yet.
func (w *walkWorld) sharedTalk(karin *testfx.RPC) {
	w.t.Helper()
	const service = "/schulkern.comm.v1.ConferenceNoteService/"
	w.exec(`UPDATE comm_settings SET separate_conferences = false`)
	var talk commv1.SaveShortTalkResponse
	unary(w.t, karin, service+"SaveShortTalk", &commv1.SaveShortTalkRequest{IdempotencyKey: uuid.New().String(), TalkId: uuid.New().String(), StudentId: w.mael, Kind: commv1.ShortTalkKind_SHORT_TALK_KIND_PHONE,
		Day: &commonv1.LocalDate{Year: 2026, Month: 10, Day: 1}, StartsAt: "10:00", GuardianId: w.sandra, Text: "ZMARKSHARED"}, &talk)
	var list commv1.ListConferenceNotesResponse
	unary(w.t, karin, service+"ListConferenceNotes", &commv1.ListConferenceNotesRequest{StudentId: w.mael}, &list)
	e := list.Entries[slices.IndexFunc(list.Entries, func(e *commv1.ConferenceEntry) bool { return e.TalkId == talk.TalkId })]
	share := &commv1.ShareConferenceNoteRequest{IdempotencyKey: uuid.New().String(), NoteId: e.Draft.NoteId, RowVersion: e.Draft.RowVersion}
	for _, r := range e.Readers {
		share.ReaderIds = append(share.ReaderIds, r.Id)
	}
	if !slices.Contains(share.ReaderIds, w.reto) {
		w.t.Fatal("he does not read the talk before the restriction")
	}
	unary(w.t, karin, service+"ShareConferenceNote", share, &commv1.ShareConferenceNoteResponse{})
	unary(w.t, karin, service+"SaveConferenceNote", &commv1.SaveConferenceNoteRequest{IdempotencyKey: uuid.New().String(), TalkId: talk.TalkId, Kind: commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS, Text: "ZMARKADDED"},
		&commv1.SaveConferenceNoteResponse{})
	w.exec(`UPDATE comm_settings SET separate_conferences = true`)
	w.ids["talk_id"], w.ids["reader_ids"] = []string{talk.TalkId}, []string{w.sandraUser}
	w.ids["note_id"] = []string{w.text(`SELECT note_id::text FROM conference_notes WHERE talk_id = $1::uuid AND shared_at IS NULL`, talk.TalkId)}
}

// markNotices writes a notice of every kind to Reto, as a change before the restriction left it: about the child, and about his own account with the
// child as the other record or, with alone, without one (walkTheNotices says of each kind why that tells nothing).
func (w *walkWorld) markNotices(kinds []string, alone bool) {
	w.t.Helper()
	w.exec(`DELETE FROM notifications WHERE user_id = $1::uuid`, w.reto)
	mark := "ZMARKNOTICE"
	payload := notify.Params{Before: mark, After: mark, Message: mark, Subject: mark, From: "16.11.2026"}.Marshal()
	for i, kind := range kinds {
		for j, about := range [][3]string{{"STUDENT", w.mael, ""}, {"ACCOUNT", w.reto, w.mael}, {"ACCOUNT", w.reto, ""}} {
			if j == 2 && !alone {
				continue
			}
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

// requests are the requests of a method that the walk sends: every known ID of each field in turn, in every view the caller has.
func (w *walkWorld) requests(input protoreflect.MessageType, roles authz.Role) (out []proto.Message, unknown []string) {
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
			if name == "view" {
				for _, view := range session.Roles(roles) {
					variants = append(variants, choice{put(protoreflect.ValueOfEnum(view.Number())), false})
				}
				continue
			}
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
	for _, name := range []string{"enrolment_id", "appointment_id", "booking_id", "subscription_id", "request_id", "absence_id", "thread_id", "case_id", "talk_id", "note_id", "letter_id", "sending_id", "assignment_id"} {
		out = append(out, w.ids[name]...)
	}
	return append(out, w.ids["restriction_id"][0], w.ids["announcement_id"][0], w.ids["offering_id"][1], w.ids["plan_id"][0], w.ids["task_id"][0])
}

// again signs a person in once more, later on the same or another day.
func (w *walkWorld) again(p seed.Person) *testfx.RPC {
	w.exec(`DELETE FROM auth_totp WHERE user_id = $1::uuid`, w.userID(p)) // whatever a command made of it, she has her app again (bringApp)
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
var notAsTwin = map[string]string{
	"/schulkern.core.v1.MasterDataService/ArchiveClass":        "the refusal counts the children he sees in the class, and without one it says that somebody else of the office archives it, whether she is in it or nobody",
	"/schulkern.core.v1.SettingsService/SaveTimeWindows":       "a new time that touches her alone is saved without asking him for a reason: he would learn of her",
	"/schulkern.core.v1.SchoolDatesService/ListSchoolDates":    "whoever works at the school too asks as a guardian alone, who knows of no year in preparation",
	"/schulkern.core.v1.YearPartService/GetYearPart":           "whoever works at the school too asks as a guardian alone, who knows of no year in preparation",
	"/schulkern.core.v1.YearPartService/ConfirmYearPart":       "whoever works at the school too asks as a guardian alone, who knows of no year in preparation",
	"/schulkern.core.v1.YearPartService/SendYearPartNews":      "the request that releases the dates holds an account of hers, which the walk does not ask the twin: only here the team has them",
	"/schulkern.core.v1.MasterDataService/SaveClass":           "the refusal names who would have no coach, without her",
	"/schulkern.comm.v1.MessageService/StartThread":            "about another child: he is no guardian of any child here",
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed": "a family calendar without a child is none, for whomever",
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":  "a family calendar without a child is none, for whomever",
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncement":   "a teacher reads the letters to the children she looks after: this one reached none she has here",
	"/schulkern.core.v1.ChoreService/GetClassChores":           "whoever works at the school too asks as a guardian alone, for her child's class",
	"/schulkern.account.v1.CalendarService/ExportCalendar":     "a family calendar without a child is none, for whomever",
	"/schulkern.epochs.v1.CatalogService/GetOffering":          "a guardian reads the offerings of the grids of the children she has here",
	"/schulkern.epochs.v1.CatalogService/GetWeekProgramme":     "a guardian reads the offerings of the grids of the children she has here",
}

// walkNamed is the walk (TestWalk).
func walkNamed(t *testing.T) {
	t.Parallel()
	schools := newWalkSchools(t)
	for name, part := range map[string]func(*testing.T, *walkSchools){
		"nothingTellsTheNamedPerson": walkNothingTellsTheNamedPerson,
		"theNotices":                 walkTheNotices,
		"theEmergencyList":           walkTheEmergencyList,
		"theCalendarLinks":           walkTheCalendarLinks,
		"theStream":                  walkTheStream,
		"theOtherChildStays":         walkTheOtherChildStays,
		"savingAListLosesNobody":     walkSavingAListLosesNobody,
		"theCommandsAreCarriedOut":   walkTheCommandsAreCarriedOut,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			part(t, schools)
		})
	}
}

// Every RPC in every role, reads first and then the commands, in two schools that differ by the restriction alone. What he names is refused in the
// same words; what he gets back holds no mark; and an RPC that answers him with an error the twin does not get is a finding too, so is every
// INTERNAL: a read that breaks on a view would only look closed.
func walkNothingTellsTheNamedPerson(t *testing.T, schools *walkSchools) {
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
	carried := map[string]bool{}
	for _, name := range commandsToCarryOut(methods) {
		carried[name] = true
	}
	type walk struct {
		roles authz.Role
		kind  ban
	}
	walks := map[string]walk{}
	for who, roles := range walkedRoles {
		walks[who] = walk{roles, banned}
	}
	// What a guardian still reads is judged by each feature, and each of them asks for its own days: the same calls while the restriction begins later.
	// As staff alone he is stopped by the guard, before any of them.
	for _, who := range []string{"a guardian", "a guardian and a teacher"} {
		walks[who+", from a later day on"] = walk{walkedRoles[who], bannedLater}
	}
	// Who may ask the most comes first, so that no long walk is left alone at the end.
	most := func(who string) (n int) {
		for _, name := range names {
			if authz.AllowRPC(authz.Subject{UserID: "x", Roles: walks[who].roles}, name) {
				n++
			}
		}
		return n
	}
	for _, who := range slices.SortedFunc(maps.Keys(walks), func(a, b string) int { return most(b) - most(a) }) {
		walk := walks[who]
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			roles := walk.roles
			w, twin := schools.world(t, walk.kind), schools.world(t, noBan)
			for _, x := range []*walkWorld{w, twin} {
				x.setClock(zurich(2026, 11, 16, 0))
				x.markNotices(slices.DeleteFunc(x.noticeKinds(), func(k string) bool { return ownNotices[k] != "" })[:40], false)
			}
			marks := w.marks(roles)
			him, his := w.as(roles), twin.as(roles)
			subject := authz.Subject{UserID: w.reto, Roles: roles}
			guardian, calls, findings := roles.Has(authz.RoleGuardian), 0, 0
			said := map[string]bool{}
			find := func(where, format string, args ...any) {
				t.Helper()
				if text := fmt.Sprintf(where+format, args...); said[text] {
					return
				} else {
					said[text] = true
				}
				findings++
				t.Errorf("%s: "+format, append([]any{where}, args...)...)
			}
			for _, name := range names {
				m := methods[name]
				reqs, unknown := w.requests(m.input, roles)
				same, _ := twin.requests(m.input, roles)
				if len(unknown) > 0 {
					find(name, "the walk does not know what %v are: add them to walkWorld.ids", unknown)
				}
				if notWalked[name] != "" || !authz.AllowRPC(subject, name) {
					continue
				}
				if carried[name] || realRequests[name] != nil {
					reqs, same = append(reqs, w.carriedOut(him, name, m.input)...), append(same, twin.carriedOut(his, name, m.input)...)
					if len(reqs) != len(same) {
						find(name, "%d requests, the twin %d", len(reqs), len(same))
						continue
					}
				}
				told := map[string]bool{}
				for i, req := range reqs {
					named := w.namesHer(name, req)
					// The twin is asked at the same time: they are two schools.
					var twinCode int
					var twinMsg string
					var twinAsked sync.WaitGroup
					if !named {
						twinAsked.Go(func() { twinCode, twinMsg, _ = ask(his, name, same[i], m.output) })
					}
					code, msg, res := ask(him, name, req, m.output)
					twinAsked.Wait()
					if code == codeUnauthenticated { // a command of his locked him out
						him = w.as(roles)
						code, msg, res = ask(him, name, req, m.output)
					}
					calls++
					where := fmt.Sprintf("%s(%s)", name, shortRequest(req))
					for _, mark := range marks { // a refusal names nobody either
						if strings.Contains(msg, mark) {
							find(where, "%d %q", code, msg)
						}
					}
					switch {
					case code == codeInternal:
						find(where, "INTERNAL")
					case named && guardian && authz.OpenToNamed(name): // the feature answers; the marks below say what it may not hold
					case named:
						if code != codePermissionDenied || msg != "student" {
							find(where, "%d %q for what is hers", code, msg)
						}
					default:
						if twinCode == codeUnauthenticated {
							his = twin.as(roles)
							twinCode, twinMsg, _ = ask(his, name, same[i], m.output)
						}
						if (code != twinCode || msg != twinMsg) && notAsTwin[name] == "" {
							find(where, "%d %q, the twin %d %q", code, msg, twinCode, twinMsg)
						}
					}
					if hits := w.told(name, scanAll(res, marks)); code == 0 && len(hits) > 0 && !told[name] {
						told[name] = true
						find(where, "%s", strings.Join(hits, "; "))
					}
				}
			}
			t.Logf("%d calls, %d findings", calls, findings)
		})
	}
}

// ask calls an RPC and returns what it answers with, one message or the messages of a stream.
func ask(who *testfx.RPC, name string, req proto.Message, output protoreflect.MessageType) (code int, msg string, answers []proto.Message) {
	stream := who.Open(name, req)
	for {
		m := output.New().Interface()
		r, ok := who.Recv(stream, m)
		if !ok {
			return r.Code, r.Message, answers
		}
		answers = append(answers, m)
	}
}

// scanAll is scan for the messages of an answer; a file that comes in pieces is looked at as a whole.
func scanAll(answers []proto.Message, marks []string) (hits []string) {
	var file []byte
	for _, m := range answers {
		if fd := m.ProtoReflect().Descriptor().Fields().ByName("data"); len(answers) > 1 && fd != nil && fd.Kind() == protoreflect.BytesKind {
			file = append(file, m.ProtoReflect().Get(fd).Bytes()...)
			m.ProtoReflect().Clear(fd)
		}
		hits = append(hits, scan(m, marks)...)
	}
	return append(hits, scan(&corev1.ExportChoreGridResponse{Pdf: file}, marks)...)
}

// marks are what nothing may hold that somebody with the roles gets back.
func (w *walkWorld) marks(roles authz.Role) []string {
	// The first day of the new half-days, as an answer or a text writes it, stands for the days.
	out := []string{markPlace, "2026-12-02", "02.12.2026", "2. Dezember", markRoom, markModule, markPersonal, markSpecial, markRestriction, markParent, markMail, markPhone, markStreet, markInfo, "sandra@example.ch"}
	if !roles.Has(authz.RoleGuardian) {
		out = append(out, markChild, w.mael)
	}
	return out
}

// Every kind of notice the installation renders, written before the restriction: about the child, and to his own account with and without her.
func walkTheNotices(t *testing.T, schools *walkSchools) {
	w := schools.world(t, banned)
	w.setClock(zurich(2026, 11, 16, 0))
	kinds := w.noticeKinds()
	for _, roles := range []authz.Role{authz.RoleGuardian, authz.RoleGuardian | authz.RoleTeacher, authz.RoleTeacher, authz.RoleSchoolAdmin} {
		him := w.as(roles)
		for some := range slices.Chunk(kinds, 60) {
			w.markNotices(some, true)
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

// The emergency list of a secretary whom a restriction names from a later day on (UJ-06.E82): the child is on it nowhere, a list that hangs does not look out
// of date to her because the child is missing in her school, she prints none, and her colleague's still says today what holds today.
func walkTheEmergencyList(t *testing.T, schools *walkSchools) {
	w := schools.world(t, noBan)
	class := w.neutral["class_id"]
	karin := w.again(seed.Karin)
	unary(t, karin, pickupService+"SavePickupRestriction", &corev1.SavePickupRestrictionRequest{IdempotencyKey: uuid.New().String(), StudentId: w.mael, GuardianId: w.retoGuardian,
		Reference: markRestriction, ValidFrom: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 1}}, &corev1.SavePickupRestrictionResponse{})
	him := w.as(authz.RoleSecretary)
	list := func(who *testfx.RPC, method string, req proto.Message, res proto.Message) (int, string, []proto.Message) {
		return ask(who, emergencyService+method, req, res.ProtoReflect().Type())
	}
	if code, msg, got := list(him, "GetEmergencyList", &healthv1.GetEmergencyListRequest{}, &healthv1.GetEmergencyListResponse{}); code != 0 || len(scanAll(got, w.marks(authz.RoleSecretary))) > 0 ||
		len(scanAll(got, []string{"Keller"})) == 0 {
		t.Errorf("his list: %d %q %v", code, msg, scanAll(got, w.marks(authz.RoleSecretary)))
	}
	var tasks healthv1.GetEmergencyListTasksResponse
	unary(t, him, emergencyService+"GetEmergencyListTasks", &healthv1.GetEmergencyListTasksRequest{}, &tasks)
	if len(tasks.Reports) != 1 || tasks.Reports[0].StudentName != "Leo Keller" || len(tasks.Outdated) != 0 {
		t.Errorf("his tasks: %v", &tasks)
	}
	if code, msg, _ := list(him, "PrintEmergencyList", &healthv1.PrintEmergencyListRequest{}, &healthv1.PrintEmergencyListResponse{}); code != codePermissionDenied || msg != "student" {
		t.Errorf("he prints: %d %q", code, msg)
	}
	for _, stands := range []bool{false, true} {
		if stands {
			w.setClock(zurich(2026, 12, 1, 0))
		}
		karin = w.again(seed.Karin)
		code, msg, paper := list(karin, "PrintEmergencyList", &healthv1.PrintEmergencyListRequest{ClassId: class}, &healthv1.PrintEmergencyListResponse{})
		if got := len(scanAll(paper, []string{"Nicht an Reto Wyss"})) > 0; code != 0 || len(scanAll(paper, []string{markInfo})) == 0 || got != stands {
			t.Errorf("the paper, the restriction holds %t: %d %q, %t", stands, code, msg, got)
		}
	}
}

// His calendar links, as a father and as a teacher, both from before the restriction.
func walkTheCalendarLinks(t *testing.T, schools *walkSchools) {
	w := schools.world(t, banned)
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
func walkTheStream(t *testing.T, schools *walkSchools) {
	w := schools.world(t, banned)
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
		var info healthv1.GetImportantInfoResponse
		unary(t, karin, emergencyService+"GetImportantInfo", &healthv1.GetImportantInfoRequest{StudentId: id}, &info)
		unary(t, karin, emergencyService+"SaveImportantInfo", &healthv1.SaveImportantInfoRequest{IdempotencyKey: uuid.New().String(), StudentId: id, RowVersion: info.RowVersion, Text: "Neu"},
			&healthv1.SaveImportantInfoResponse{})
	}
	for seen := map[string]bool{}; !seen["schulkern.core.v1.PeopleChanged"] || !seen["schulkern.health.v1.ImportantInfoChanged"]; {
		for _, e := range next() {
			if e.Type == "schulkern.core.v1.ChildrenChanged" {
				continue // to his own account: the card of his child, which he reads by name and class
			}
			if e.EntityId == w.mael || bytes.Contains(e.Payload, []byte(w.mael)) {
				t.Errorf("%s about the child", e.Type)
			}
			seen[e.Type] = seen[e.Type] || e.EntityId == other
		}
	}
}

// Sandra has another child at the school, whom no restriction concerns: that child stays in every list, without a word about her mother.
func walkTheOtherChildStays(t *testing.T, schools *walkSchools) {
	w := schools.world(t, banned)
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
		if len(scan(c.res, []string{leo, "Keller"})) == 0 {
			t.Errorf("%s: Leo is missing: %v", c.method, c.res)
		}
		if hits := scan(c.res, w.marks(authz.RoleSecretary)); len(hits) > 0 {
			t.Errorf("%s: %s", c.method, strings.Join(hits, "; "))
		}
	}
}

// He reads a list, changes something and saves it: the child he did not see there is still in it. A record that names her is refused as a whole.
func walkSavingAListLosesNobody(t *testing.T, schools *walkSchools) {
	w := schools.world(t, banned)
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
	// A special day that names her too is saved as he saw it, and still names her.
	saves := realRequests[specialService+"SaveSpecialDay"](w, him)[0].(*epochsv1.SaveSpecialDayRequest)
	var saved epochsv1.SaveSpecialDayResponse
	unary(t, him, specialService+"SaveSpecialDay", saves, &saved)
	if f := saved.Day.GetFields(); !slices.Equal(f.GetStudentIds(), []string{leo}) || saved.Day.Children != 1 || len(saved.Day.Audience) != 1 {
		t.Errorf("he is told of the special day: %v", saved.Day)
	}
	if n := w.text(`SELECT count(*)::text FROM special_day_students WHERE special_day_id = $1::uuid AND student_id = $2::uuid`, saves.SpecialDayId, w.mael); n != "1" {
		t.Error("the special day lost the child")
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
	if authz.ClosedToNamed(name) {
		return true
	}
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
func walkedMethods(t testing.TB) map[string]walkedMethod {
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
		out[name] = walkedMethod{in, res}
	}
	return out
}
