//go:build e2e

package main

import (
	"strings"
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// prepareYear creates 2027/28 as the school admin and returns its ID.
func prepareYear(t *testing.T, h *harness, karin *testfx.RPC) string {
	t.Helper()
	var now corev1.GetSchoolSettingsResponse
	unary(t, karin, settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now)
	unary(t, karin, settingsService+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: now.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: &corev1.SchoolCalendar{FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2028, Month: 7, Day: 7},
			Holidays: []*corev1.Holiday{{Name: "Herbstferien", FirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 11}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 22}}}}}},
		&corev1.SaveSchoolSettingsResponse{})
	return h.text(`SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)`)
}

// REQ-CUST-GOV-062, REQ-CUST-ACAD-080: the guardian of a child who enters is nobody's guardian before the child is enrolled. An account of the staff keeps
// its roles, a closed one stays closed, an unknown address gets none, and no link holds, also on the first school day without a release.
func TestSchoolYear_theGuardianOfAChildWhoEnters(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, walkFeatures)
	karin, lukas := h.rpcAs(seed.Karin), h.rpcAs(seed.Lukas)
	year := prepareYear(t, h, karin)
	left := h.text(`UPDATE users SET roles = 0, status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE user_id = (SELECT user_id FROM users WHERE last_name = 'Ammann') RETURNING email::text`)
	state := func() string {
		var me corev1.WhoAmIResponse
		unary(t, lukas, "/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me)
		return me.String() + h.text(`SELECT string_agg(concat_ws(' ', email, roles, status, status_before_lock), ', ' ORDER BY email) || ' ' || (SELECT count(*) FROM guardians) || ' ' || (SELECT count(*) FROM student_guardians) FROM users`)
	}
	before := state()
	for first, address := range map[string]string{"Noa": seed.Lukas.Email, "Ilan": left, "Ava": "vera.zimmerli@example.ch"} {
		unary(t, karin, "/schulkern.core.v1.SchoolYearService/AddYearStudent", &corev1.AddYearStudentRequest{IdempotencyKey: uuid.New().String(), YearId: year, FirstName: first, LastName: "Zimmerli",
			Grade: 1, Locale: "de-CH", GuardianFirstName: "Vera", GuardianLastName: "Zimmerli", GuardianEmail: address}, &corev1.AddYearStudentResponse{})
	}
	h.quiesce()
	if got := state(); got != before {
		t.Errorf("after adding the children:\n%s\nbefore\n%s", got, before)
	}
	h.setClock(zurich(2027, 8, 16, 9))
	h.quiesce()
	if n := h.count(`SELECT count(*)::integer FROM student_guardians sg JOIN students s USING (student_id) WHERE s.last_name = 'Zimmerli' AND sg.valid_period @> '2027-08-16'::date`); n != 0 {
		t.Errorf("%d links hold on the first school day without a release", n)
	}
}

// REQ-CUST-ACAD-080: a year with something planned in it is not removed.
func TestSchoolYear_whatIsPlannedStays(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, walkFeatures)
	karin := h.rpcAs(seed.Karin)
	year := prepareYear(t, h, karin)
	for what, sql := range map[string]string{
		"a date":                   `INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT $1::uuid, kind_id, 'Startfest', '2027-08-20', '2027-08-20' FROM date_kinds LIMIT 1`,
		"a year report template":   `INSERT INTO year_report_templates (academic_year_id, title, language, opens_on, created_at, updated_at) VALUES ($1::uuid, 'Zeugnis', 'de-CH', '2028-05-01', '2027-01-11', '2027-01-11')`,
		"the date of the planning": `INSERT INTO epoch_year_settings (academic_year_id, year_planning_from, updated_at) VALUES ($1::uuid, '2027-06-01', '2027-01-11')`,
	} {
		h.exec(sql, year)
		var seen corev1.PreviewYearResetResponse
		unary(t, karin, "/schulkern.core.v1.SchoolYearService/PreviewYearReset", &corev1.PreviewYearResetRequest{YearId: year}, &seen)
		if seen.GetRemovable() {
			t.Errorf("a year with %s can be removed", what)
		}
		h.exec(`DELETE FROM school_dates WHERE academic_year_id = $1::uuid`, year)
		h.exec(`DELETE FROM year_report_templates WHERE academic_year_id = $1::uuid`, year)
		h.exec(`DELETE FROM epoch_year_settings WHERE academic_year_id = $1::uuid`, year)
	}
}

// REQ-CUST-SAFE-012: a school admin whom a restriction names reads the numbers without the child, and her reset goes through with them. A class in which
// only that child is left is refused without a number.
func TestSchoolYear_theResetOfSomebodyWhomARestrictionNames(t *testing.T) {
	t.Parallel()
	h, karin, mael, leo, _ := restrictedHarness(t)
	year := prepareYear(t, h, karin)
	h.exec(`UPDATE users SET roles = roles | $1 WHERE email = $2`, int32(authz.RoleSchoolAdmin), reto.Email)
	admin := reto
	admin.Roles |= authz.RoleSchoolAdmin
	named := h.rpcAs(admin)
	h.exec(`INSERT INTO classes (academic_year_id, name) VALUES ($1::uuid, 'Einzeln')`, year)
	h.exec(`INSERT INTO year_student_choices (academic_year_id, student_id, class_set, class_id, seen, set_at)
		SELECT $1::uuid, s, true, (SELECT class_id FROM classes WHERE academic_year_id = $1::uuid AND name = 'Einzeln'), '', '2026-10-06T07:00:00Z' FROM unnest($2::uuid[]) s`, year, []string{mael})
	h.exec(`INSERT INTO year_student_choices (academic_year_id, student_id, goes, seen, set_at) VALUES ($1::uuid, $2::uuid, true, '', '2026-10-06T07:00:00Z')`, year, leo)
	const service = "/schulkern.core.v1.SchoolYearService/"
	if code, msg := named.Unary(service+"RemoveYearClass", &corev1.RemoveYearClassRequest{IdempotencyKey: uuid.New().String(), YearId: year,
		ClassId: h.text(`SELECT class_id::text FROM classes WHERE name = 'Einzeln'`)}, &corev1.RemoveYearClassResponse{}); code != codeFailedPrecondition || msg != "class_used" {
		t.Errorf("removing the class of the child: %d %s", code, msg)
	}
	var seen, all corev1.PreviewYearResetResponse
	unary(t, named, service+"PreviewYearReset", &corev1.PreviewYearResetRequest{YearId: year}, &seen)
	unary(t, karin, service+"PreviewYearReset", &corev1.PreviewYearResetRequest{YearId: year}, &all)
	if seen.GetChoices() != 1 || all.GetChoices() != 2 {
		t.Errorf("she reads %d choices, the others %d", seen.GetChoices(), all.GetChoices())
	}
	unary(t, named, service+"ResetYearPreparation", &corev1.ResetYearPreparationRequest{IdempotencyKey: uuid.New().String(), YearId: year, State: seen.GetState()}, &corev1.ResetYearPreparationResponse{})
	if n := h.count(`SELECT count(*)::integer FROM year_student_choices`); n != 0 {
		t.Errorf("%d choices after the reset", n)
	}
	// The child enters with the year: the page says at once that the year cannot be removed, without a number and without a reason, and the call says no more.
	h.exec(`INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) VALUES ($1::uuid, '2027-08-16', 5, 'OFFICE', '2026-10-06T07:00:00Z')`, mael)
	h.exec(`DELETE FROM student_weekly_schedules WHERE student_id = $1::uuid`, mael)
	h.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid`, mael)
	var hers, theirs corev1.PreviewYearResetResponse
	unary(t, named, service+"PreviewYearReset", &corev1.PreviewYearResetRequest{YearId: year}, &hers)
	unary(t, karin, service+"PreviewYearReset", &corev1.PreviewYearResetRequest{YearId: year}, &theirs)
	if hers.GetRemovable() || hers.GetEntries() != 0 || theirs.GetRemovable() || theirs.GetEntries() != 1 {
		t.Errorf("she reads removable %t with %d entries, the others %t with %d", hers.GetRemovable(), hers.GetEntries(), theirs.GetRemovable(), theirs.GetEntries())
	}
	if code, msg := named.Unary(service+"RemoveSchoolYear", &corev1.RemoveSchoolYearRequest{IdempotencyKey: uuid.New().String(), YearId: year, State: hers.GetState()},
		&corev1.RemoveSchoolYearResponse{}); code != codeFailedPrecondition || strings.Contains(msg, "student") || strings.Contains(msg, "child") {
		t.Errorf("removing it: %d %s", code, msg)
	}
}
