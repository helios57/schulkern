//go:build e2e

package server

import (
	"testing"
	"uuid"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-16.E26 (slice 2D.13, REQ-CUST-ACAD-042): an unlock holds only for its school year. Nora has the grid Oberstufe Spielhausen
// unlocked for 2026/27 and an enrolment in an offering on it; with the school year 2027/28, her enrolment in it, a released
// offering on the same grid and the clock on 2027-08-16 the new year shows no unlock and not that offering, nobody was told,
// and her Epoch 3 plan of 2026/27 still lists the unlock and keeps the enrolment.
//
// @UJ-16.E26
func TestUnlock_endsWithTheSchoolYear(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 12, 8, 9))
	karin, mirjam := h.rpcAs(seed.Karin), h.rpcAs(seed.Mirjam)

	// The grids: the Spielhausen with a grid of its own and a level other than Nora's; her class is at the Spielhausen.
	nora := h.text(`SELECT s.student_id::text FROM students s JOIN users u ON u.user_id = s.user_id WHERE lower(u.email::text) = lower($1)`, seed.Nora.Email)
	h.text(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	site := h.text(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	h.exec(`UPDATE classes SET site_id = $2::uuid WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, nora, site)
	level := h.text(`SELECT level_id::text FROM school_levels WHERE level_id <> (SELECT l.level_id FROM student_enrollments se
		JOIN school_levels l ON se.grade BETWEEN l.grade_from AND l.grade_to WHERE se.student_id = $1::uuid LIMIT 1) ORDER BY grade_from DESC LIMIT 1`, nora)
	upper := h.text(`INSERT INTO time_grids (name, site_id, level_id) VALUES ('Oberstufe Spielhausen', $1::uuid, $2::uuid) RETURNING time_grid_id::text`, site, level)
	h.exec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '13:15', '14:45', 'MODULE')`, upper)

	// A released offering of Epoch 3 on that grid; the school admin unlocks the grid for Nora and enrols her in it.
	module, teacher := h.text(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`), h.text(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	release := func(epoch string) string {
		var made epochsv1.CreateOfferingResponse
		unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), TeacherId: teacher, ModuleId: module,
			Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: upper}}, &made)
		unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
			OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})
		return made.Offering.Id
	}
	epoch3 := h.text(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	photo := release(epoch3)
	var unlocked epochsv1.SetGridUnlockResponse
	unary(t, karin, planService+"SetGridUnlock", &epochsv1.SetGridUnlockRequest{IdempotencyKey: uuid.New().String(), StudentId: nora, EpochId: epoch3, GridId: upper, Unlock: true}, &unlocked)
	if len(unlocked.GridUnlocks.Unlocked) != 1 || unlocked.GridUnlocks.YearName != "2026/27" {
		t.Fatalf("the unlock: %v", &unlocked)
	}
	unary(t, karin, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: photo, StudentId: nora}, &epochsv1.EnrolResponse{})

	// The school year 2027/28 with its Epoch 1, her enrolment in it (the same site) and an offering on the same grid.
	h.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-14'), '2026-08-17')`)
	epoch1 := h.text(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, 1, daterange('2027-08-16', '2027-10-09'), tstzrange('2027-06-14', '2027-06-25'), daterange('2027-10-04', '2027-10-09'), 1
		FROM academic_years WHERE name = '2027/28' RETURNING epoch_id::text`)
	h.exec(`
		WITH c AS (INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id)
		           SELECT (SELECT academic_year_id FROM academic_years WHERE name = '2027/28'), '3./4. Klasse', c.class_teacher_user_id, c.site_id
		           FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid RETURNING class_id),
		     old AS (UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-16') WHERE student_id = $1::uuid
		             RETURNING grade, coach_user_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT $1::uuid, daterange('2027-08-16', NULL), old.grade + 1, c.class_id, old.coach_user_id FROM old, c`, nora)
	next := release(epoch1)

	h.quiesce()
	// What the epochs that ended meanwhile tell about their completions is another matter (package evaluation).
	const notices = `SELECT count(*)::integer FROM notifications WHERE kind NOT LIKE 'epochs.completions%'`
	told := h.count(notices)
	h.setClock(zurich(2027, 8, 16, 9))
	h.quiesce()

	// Epoch 1 of 2027/28: no unlock, and the offering of the grid is not in her search (for her mother), nor on her plan.
	var plan epochsv1.GetPlanResponse
	unary(t, karin, planService+"GetPlan", &epochsv1.GetPlanRequest{StudentId: nora, EpochId: epoch1}, &plan)
	if len(plan.GridUnlocks.Unlocked) != 0 || plan.GridUnlocks.YearName != "2027/28" {
		t.Errorf("the new school year shows an unlock: %v", plan.GridUnlocks)
	}
	var hits epochsv1.SearchOfferingsResponse
	unary(t, mirjam, planService+"SearchOfferings", &epochsv1.SearchOfferingsRequest{StudentId: nora, EpochId: epoch1, Query: "Töpfern"}, &hits)
	for _, hit := range hits.Hits {
		if hit.Offering.Id == next {
			t.Errorf("the offering of the grid is found in the new school year")
		}
	}
	if code, _ := mirjam.Unary(planService+"GetOfferingInfo", &epochsv1.GetOfferingInfoRequest{StudentId: nora, OfferingId: next}, &epochsv1.GetOfferingInfoResponse{}); code != codeNotFound {
		t.Errorf("the offering's page: %d, want NOT_FOUND", code)
	}
	if got := h.count(notices); got != told {
		t.Errorf("the end of the school year told %d people", got-told)
	}

	// Her Epoch 3 plan of 2026/27 still lists the unlock and keeps the enrolment.
	unary(t, karin, planService+"GetPlan", &epochsv1.GetPlanRequest{StudentId: nora, EpochId: epoch3}, &plan)
	if len(plan.GridUnlocks.Unlocked) != 1 || plan.GridUnlocks.Unlocked[0].Name != "Oberstufe Spielhausen" || plan.GridUnlocks.YearName != "2026/27" || plan.GridUnlocks.CanUnlock {
		t.Errorf("the old school year: %v", plan.GridUnlocks)
	}
	if len(plan.Plan.Enrolments) != 1 || plan.Plan.Enrolments[0].OfferingId != photo {
		t.Errorf("the enrolment stays: %v", plan.Plan)
	}
	if h.count(`SELECT count(*)::integer FROM student_grid_unlocks`) != 1 {
		t.Error("nothing is deleted at the end of the school year")
	}
}
