//go:build e2e

package main

import (
	"testing"
	"uuid"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-17.E62 (slice 2D.17, REQ-CUST-ACAD-043): the school's rule *Auch sichtbar für* follows the grade of the school year of
// the epoch. Leo's grade next school year is the grade of the rule, Nora's is not: with the clock on 2027-08-16 the search of
// their mother for Leo lists an offering of the grid, the search for Nora does not, and nobody was told.
//
// @UJ-17.E62
func TestGridRule_followsTheGradeOfTheSchoolYear(t *testing.T) {
	h := epochsHarness(t)
	h.setClock(zurich(2026, 12, 8, 9))
	karin, mirjam := h.rpcAs(seed.Karin), h.rpcAs(seed.Mirjam)

	leo := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	nora := h.text(`SELECT s.student_id::text FROM students s JOIN users u ON u.user_id = s.user_id WHERE lower(u.email::text) = lower($1)`, seed.Nora.Email)
	h.text(`INSERT INTO sites (name) VALUES ('Hauptgebäude') RETURNING site_id::text`)
	site := h.text(`INSERT INTO sites (name) VALUES ('Pavillon') RETURNING site_id::text`)
	for _, child := range []string{leo, nora} {
		h.exec(`UPDATE classes SET site_id = $2::uuid WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, child, site)
	}
	// A level that holds the grade of none of them, now or next year, so that the grid is nobody's own.
	level := h.text(`SELECT level_id::text FROM school_levels l WHERE NOT EXISTS (
		SELECT 1 FROM student_enrollments se WHERE se.student_id IN ($1::uuid, $2::uuid) AND se.grade + 1 BETWEEN l.grade_from AND l.grade_to
		    OR se.student_id IN ($1::uuid, $2::uuid) AND se.grade BETWEEN l.grade_from AND l.grade_to) ORDER BY grade_from DESC LIMIT 1`, leo, nora)
	upper := h.text(`INSERT INTO time_grids (name, site_id, level_id) VALUES ('Oberstufe Pavillon', $1::uuid, $2::uuid) RETURNING time_grid_id::text`, site, level)
	h.exec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '13:15', '14:45', 'MODULE')`, upper)

	// The rule is for Leo's grade of the next school year, and the school admin saves it.
	ruleGrade := int32(h.count(`SELECT grade::integer + 1 FROM student_enrollments WHERE student_id = $1::uuid`, leo))
	unary(t, karin, catalogService+"SaveGridGradeRules", &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: uuid.New().String(), GridId: upper,
		Rules: []*epochsv1.GridGradeRule{{Grade: ruleGrade}}}, &epochsv1.SaveGridGradeRulesResponse{})

	// The school year 2027/28 with its Epoch 1: every child one grade up in the same class (now at the Pavillon), and a released offering on the grid.
	h.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', daterange('2027-08-16', '2028-07-14'))`)
	epoch1 := h.text(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, 1, daterange('2027-08-16', '2027-10-09'), tstzrange('2027-06-14', '2027-06-25'), daterange('2027-10-04', '2027-10-09'), 1
		FROM academic_years WHERE name = '2027/28' RETURNING epoch_id::text`)
	for _, child := range []string{leo, nora} {
		h.exec(`
			WITH c AS (INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id)
			           SELECT (SELECT academic_year_id FROM academic_years WHERE name = '2027/28'), c.name || ' 27', c.class_teacher_user_id, c.site_id
			           FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid RETURNING class_id),
			     old AS (UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-16') WHERE student_id = $1::uuid
			             RETURNING grade, coach_user_id)
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
			SELECT $1::uuid, daterange('2027-08-16', NULL), old.grade + 1, c.class_id, old.coach_user_id FROM old, c`, child)
	}
	module, teacher := h.text(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`), h.text(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	var made epochsv1.CreateOfferingResponse
	unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), TeacherId: teacher, ModuleId: module,
		Fields: &epochsv1.OfferingFields{EpochId: epoch1, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: upper}}, &made)
	unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})

	h.quiesce()
	told := h.count(`SELECT count(*)::integer FROM notifications`)
	h.setClock(zurich(2027, 8, 16, 9))
	h.quiesce()

	found := func(child string) bool {
		var hits epochsv1.SearchOfferingsResponse
		unary(t, mirjam, planService+"SearchOfferings", &epochsv1.SearchOfferingsRequest{StudentId: child, EpochId: epoch1, Query: "Töpfern"}, &hits)
		for _, hit := range hits.Hits {
			if hit.Offering.Id == made.Offering.Id {
				return true
			}
		}
		return false
	}
	if !found(leo) {
		t.Error("Leo's grade matches the rule: the search lists the offering")
	}
	if found(nora) {
		t.Error("Nora's grade does not match: the search does not list it")
	}
	if got := h.count(`SELECT count(*)::integer FROM notifications`); got != told {
		t.Errorf("the new school year told %d people", got-told)
	}
}
