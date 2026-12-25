//go:build e2e

package main

import (
	"testing"

	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// settingsService is the prefix of the settings RPCs.
const settingsService = "/schulkern.core.v1.SettingsService/"

// sandra is Mael's mother of the roster (UP-02): she has an account; Reto, who is invited only, has none, so she searches for Mael (UJ-17.E62).
var sandra = seed.Person{Persona: "UP-02", Email: "sandra@example.ch", FirstName: "Sandra", LastName: "Wyss",
	Roles: authz.RoleGuardian, Status: auth.StatusActive, Locale: i18n.DeCH}

// UJ-17.E62 (slice 2D.17, REQ-CUST-ACAD-043): the school's rule *Auch sichtbar für* follows the grade of the school year of the
// epoch. The rule shows *Oberstufe Spielhausen* to grade 6 at the Spielhausen. The school year 2027/28 with its Epoch 1 is created
// through the settings and the epoch dialog, and *Schach* is released on the grid in it. On 2027-08-16, before the roster's
// change of grades, neither Leo (UP-01) nor Mael (UP-02) is enrolled in 2027/28 and neither sees *Schach*; once every student of
// *3./4. Klasse* is one grade up (Leo 6, Mael 7), the search of Leo's mother lists *Schach* and the search for Mael does not.
// Nobody was told on either side of the change of year.
//
// @UJ-17.E62
func TestGridRule_followsTheGradeOfTheSchoolYear(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 12, 8, 9))
	karin, mirjam, wyss := h.rpcAs(seed.Karin), h.rpcAs(seed.Mirjam), h.rpcAs(sandra)

	// The Spielhausen with the class *3./4. Klasse*, the grid *Oberstufe Spielhausen* (a level of its own) with its window and the
	// offering *Schach*, all through the services as the school admin does it.
	leo := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	mael := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	settings := func() *corev1.SchoolSettings {
		var got corev1.GetSchoolSettingsResponse
		unary(t, karin, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &got)
		return got.GetSettings()
	}
	save := func(section *corev1.SaveSchoolSettingsRequest_Sites) *corev1.SchoolSettings {
		var saved corev1.SaveSchoolSettingsResponse
		unary(t, karin, settingsService+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: uuid.New().String(),
			ExpectedVersion: settings().GetVersion(), Section: section}, &saved)
		return saved.GetSettings()
	}
	named := save(&corev1.SaveSchoolSettingsRequest_Sites{Sites: &corev1.SiteList{Sites: []*corev1.Site{{Name: "Lernwil"}, {Name: "Spielhausen"}}}})
	var site string
	for _, x := range named.GetSites() {
		if x.GetName() == "Spielhausen" {
			site = x.GetId()
		}
	}
	var classes corev1.ListClassesResponse
	unary(t, karin, "/schulkern.core.v1.MasterDataService/ListClasses", &corev1.ListClassesRequest{}, &classes)
	var spielhausen []*corev1.SiteAssignment
	for _, c := range classes.GetClasses() {
		if c.GetName() == "3./4. Klasse" {
			spielhausen = append(spielhausen, &corev1.SiteAssignment{Id: c.GetId(), SiteId: site})
		}
	}
	save(&corev1.SaveSchoolSettingsRequest_Sites{Sites: &corev1.SiteList{Sites: named.GetSites(), Classes: spielhausen}})
	level := h.text(`SELECT level_id::text FROM school_levels l WHERE NOT EXISTS (
		SELECT 1 FROM student_enrollments se WHERE se.student_id IN ($1::uuid, $2::uuid) AND se.grade + 1 BETWEEN l.grade_from AND l.grade_to
		    OR se.student_id IN ($1::uuid, $2::uuid) AND se.grade BETWEEN l.grade_from AND l.grade_to) ORDER BY grade_from DESC LIMIT 1`, leo, mael)
	var grid corev1.SaveTimeGridResponse
	unary(t, karin, settingsService+"SaveTimeGrid", &corev1.SaveTimeGridRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: settings().GetVersion(),
		Name: "Oberstufe Spielhausen", SiteId: site, LevelId: level}, &grid)
	upper := grid.GetGridId()
	unary(t, karin, settingsService+"SaveTimeWindows", &corev1.SaveTimeWindowsRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: settings().GetVersion(),
		GridId: upper, TimeWindows: []*corev1.TimeWindow{{Weekday: 4, Position: 1, StartsAt: "13:15", EndsAt: "14:45", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}}},
		&corev1.SaveTimeWindowsResponse{})
	unary(t, karin, catalogService+"SaveGridGradeRules", &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: uuid.New().String(), GridId: upper,
		Rules: []*epochsv1.GridGradeRule{{Grade: 6}}}, &epochsv1.SaveGridGradeRulesResponse{})
	var chess epochsv1.CreateModuleResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(), Fields: &epochsv1.ModuleFields{
		Title: "Schach", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Schach: der Inhalt des Moduls."}}, &chess)

	// The school year 2027/28 and its Epoch 1, as the school admin creates them, with a released offering of the grid.
	var current corev1.GetSchoolSettingsResponse
	unary(t, karin, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &current)
	unary(t, karin, settingsService+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{
		IdempotencyKey: uuid.New().String(), ExpectedVersion: current.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: &corev1.SchoolCalendar{FirstDay: week(2027, 8, 16), LastDay: week(2028, 7, 31)}},
	}, &corev1.SaveSchoolSettingsResponse{})
	var years epochsv1.ListEpochsResponse
	unary(t, karin, catalogService+"ListEpochs", &epochsv1.ListEpochsRequest{}, &years)
	var next string
	for _, y := range years.Years {
		if y.Next {
			next = y.Id
		}
	}
	var saved epochsv1.SaveEpochResponse
	unary(t, karin, catalogService+"SaveEpoch", &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), YearId: next, Dates: &epochsv1.EpochDates{
		FirstDay: week(2027, 8, 16), LastDay: week(2027, 10, 1), EnrolmentFirstDay: week(2027, 7, 5), EnrolmentLastDay: week(2027, 7, 9),
		EnrolmentClosesAt: "12:00", ClosingFirstDay: week(2027, 9, 27), ClosingLastDay: week(2027, 10, 1)}}, &saved)
	epoch1 := saved.Epoch.GetId()
	teacher := h.text(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	var made epochsv1.CreateOfferingResponse
	unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), TeacherId: teacher, ModuleId: chess.GetModule().GetId(),
		Fields: &epochsv1.OfferingFields{EpochId: epoch1, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: upper}}, &made)
	unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})

	found := func(parent *testfx.RPC, child string) bool {
		var hits epochsv1.SearchOfferingsResponse
		unary(t, parent, planService+"SearchOfferings", &epochsv1.SearchOfferingsRequest{StudentId: child, EpochId: epoch1, Query: "Schach"}, &hits)
		for _, hit := range hits.Hits {
			if hit.Offering.Id == made.Offering.Id {
				return true
			}
		}
		return false
	}
	h.quiesce()
	told := h.count(`SELECT count(*)::integer FROM notifications`)
	if code, body := h.call("POST", "/school-year/release", ""); code != 204 {
		t.Fatalf("releasing the school year: %d %s", code, body)
	}
	// Every student of 3./4. Klasse is one grade up in a class of the new school year (the roster's yearly change).
	h.setClock(zurich(2027, 8, 16, 9))
	h.quiesce()
	// The new school year has begun, the roster's change of grades has not: nobody is enrolled in it yet, so nobody sees the grid.
	if found(mirjam, leo) || found(wyss, mael) {
		t.Error("before the grades change nobody sees the offering of the grid")
	}
	class := h.text(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse' AND academic_year_id = $1::uuid`, next)
	for _, child := range []string{leo, mael} {
		h.exec(`
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
			SELECT student_id, daterange('2027-08-16', NULL), grade + 1, $2::uuid, coach_user_id FROM student_enrollments
			WHERE student_id = $1::uuid ORDER BY lower(active_period) DESC LIMIT 1`, child, class)
	}
	h.quiesce()
	if !found(mirjam, leo) {
		t.Error("Leo is in grade 6 now: the search lists the offering")
	}
	if found(wyss, mael) {
		t.Error("Mael is in grade 7 now: the search does not list it")
	}
	if got := h.count(`SELECT count(*)::integer FROM notifications`); got != told {
		t.Errorf("the new school year told %d people", got-told)
	}
}
