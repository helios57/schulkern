//go:build e2e

package server

import (
	"testing"
	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-CUST-GOV-062, REQ-CUST-ACAD-080: the guardian of a child who enters is nobody's guardian before the child is enrolled. An account of the staff keeps
// its roles, a closed one stays closed, an unknown address gets none, and no link holds, also on the first school day without a release.
func TestSchoolYear_theGuardianOfAChildWhoEnters(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, allFeatures)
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
	h := apiHarness(t, allFeatures)
	karin := h.rpcAs(seed.Karin)
	year := prepareYear(t, h, karin)
	for what, sql := range map[string]string{
		"a date":                   `INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT $1::uuid, kind_id, 'Startfest', '2027-08-20', '2027-08-20' FROM date_kinds LIMIT 1`,
		"a year report template":   `INSERT INTO year_report_templates (academic_year_id, title, language, opens_on, created_at, updated_at) VALUES ($1::uuid, 'Zeugnis', 'de-CH', '2028-05-01', '2027-01-11', '2027-01-11')`,
		"the date of the planning": `INSERT INTO epoch_year_settings (academic_year_id, year_planning_from, updated_at) VALUES ($1::uuid, '2027-06-01', '2027-01-11')`,
	} {
		h.exec(sql, year)
		var seen corev1.PreviewYearRemovalResponse
		unary(t, karin, "/schulkern.core.v1.SchoolYearService/PreviewYearRemoval", &corev1.PreviewYearRemovalRequest{YearId: year}, &seen)
		if seen.GetRemovable() {
			t.Errorf("a year with %s can be removed", what)
		}
		h.exec(`DELETE FROM school_dates WHERE academic_year_id = $1::uuid`, year)
		h.exec(`DELETE FROM year_report_templates WHERE academic_year_id = $1::uuid`, year)
		h.exec(`DELETE FROM epoch_year_settings WHERE academic_year_id = $1::uuid`, year)
	}
}
