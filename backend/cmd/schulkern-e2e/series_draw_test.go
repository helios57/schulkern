//go:build e2e

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The one draw of a whole-year series with a maximum (UJ-15.S43, slice 2D.24): *Theater* in Epochs 2-5 as a whole-year series
// with the maximum 2; three students ask for it on 2026-08-20; the draw runs once, at the close of the window of Epoch 2, and
// puts every student in all four offerings or in none. The world is saved as a template and drawn on two clones with the same
// seed, which give the same result.

// seriesWorld builds the world on the server of h: the series, the seed that puts the third student last, the requests.
func seriesWorld(t *testing.T, h *harness) (offerings []string, students []string, lukasEmail string) {
	t.Helper()
	h.setClock(zurich(2026, 8, 10, 9))
	karin := h.rpcAs(seed.Karin)
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, karin, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	var modules epochsv1.ListAllModulesResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
	var module string
	for _, m := range modules.Modules {
		if m.Title == "Theater" {
			module = m.Id
		}
	}
	var teacher string
	for _, tc := range mine.Teachers {
		if tc.Name == "Daniel Ryser" {
			teacher = tc.UserId
		}
	}
	if module == "" || teacher == "" {
		t.Fatalf("module %q teacher %q", module, teacher)
	}
	for _, e := range mine.Epochs {
		if e.Number < 2 {
			continue
		}
		var made epochsv1.CreateOfferingResponse
		unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module, TeacherId: teacher,
			Fields: &epochsv1.OfferingFields{EpochId: e.Id, Weekday: 4, FirstWindow: 4, LastWindow: 5, MaxParticipants: 2}}, &made)
		unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id}, &epochsv1.ReleaseOfferingResponse{})
		offerings = append(offerings, made.Offering.Id)
	}
	unary(t, karin, catalogService+"SaveOfferingSeries", &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: uuid.New().String(), OfferingId: offerings[0],
		LinkedOfferingIds: offerings[1:], WholeYear: true}, &epochsv1.SaveOfferingSeriesResponse{})
	// The year planning lets the students enrol before the windows open; saving Epochs 2 and 3 queues their draws.
	h.setClock(zurich(2026, 8, 20, 9))
	unary(t, karin, catalogService+"SetYearPlanningDate", &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: uuid.New().String(),
		Date: &commonv1.LocalDate{Year: 2026, Month: 8, Day: 17}}, &epochsv1.SetYearPlanningDateResponse{})
	var list epochsv1.ListEpochsResponse
	unary(t, karin, catalogService+"ListEpochs", &epochsv1.ListEpochsRequest{}, &list)
	for _, e := range list.Epochs {
		if e.Number == 2 || e.Number == 3 {
			unary(t, karin, catalogService+"SaveEpoch", &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), Id: e.Id, Dates: e.Dates}, &epochsv1.SaveEpochResponse{})
		}
	}
	// A clone starts at the fixture instant, when these draws are already overdue: the jobs wait 1000 years until the clone has set its clock.
	h.exec(`UPDATE background_jobs SET run_at = run_at + interval '1000 years' WHERE kind = 'epochs.draw'`)
	people := osStudents(t, 3)
	for _, p := range people {
		students = append(students, h.text(`SELECT s.student_id::text FROM students s JOIN users u ON u.user_id = s.user_id WHERE u.email = $1`, p.Email))
	}
	// The seed of Epoch 2 puts the third student last.
	var chosen int64
	for s := int64(1); s < 1000; s++ {
		if order := plans.Lottery(s, offerings[0], students); order[2] == students[2] {
			chosen = s
			break
		}
	}
	h.exec(`UPDATE epochs SET draw_seed = $1 WHERE number = 2`, chosen)
	for _, p := range people {
		unary(t, h.rpcAs(p), planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: offerings[0]}, &epochsv1.EnrolResponse{})
	}
	return offerings, students, seed.Lukas.Email
}

// seriesDrawn draws the clone of a template at the close of Epoch 2 and returns the result of every student in every offering.
func seriesDrawn(t *testing.T, template string) (result string, h *harness) {
	t.Helper()
	h = startFrom(t, template)
	// The world saved the epochs, which queued the draws: the one of Epoch 2 is due at its close.
	h.setClock(zurich(2026, 10, 9, 17))
	h.exec(`UPDATE background_jobs SET run_at = run_at - interval '1000 years' WHERE kind = 'epochs.draw' AND run_at > '2999-01-01T00:00:00Z'`)
	h.quiesce()
	if n := h.count(`SELECT count(*) FROM draw_runs`); n != 0 {
		t.Fatalf("drawn before the close: %d", n)
	}
	h.setClock(zurich(2026, 10, 9, 18))
	h.quiesce()
	result = h.text(`SELECT string_agg(pl.student_id::text || ':' || o.offering_id::text || ':' || en.status || ':' || coalesce(en.draw_position, 0), ',' ORDER BY pl.student_id, e.number)
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.series_id IS NOT NULL`)
	return result, h
}

// @UJ-15.S43
func TestSeriesDraw_oneDrawForAWholeYearSeries(t *testing.T) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	template := testfx.SessionTemplatePrefix + hex.EncodeToString(random[:])
	world := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": os.Getenv(testfx.EnvSMTPAddr), "SCHULKERN_FEATURES": "epochs", "SCHULKERN_E2E_SAVE_AS": template})
	offerings, students, lukas := seriesWorld(t, world)
	// Before the draw each of the three is REQUESTED in all four offerings.
	if n := world.count(`SELECT count(*) FROM enrolments WHERE offering_id = ANY($1::uuid[]) AND status = 'REQUESTED'`, offerings); n != 12 {
		t.Fatalf("%d requests before the draw, want 12", n)
	}
	if code, _ := world.call("POST", "/shutdown", ""); code != 202 {
		t.Fatalf("/shutdown: %d", code)
	}
	if err := <-world.done; err != nil {
		t.Fatal(err)
	}
	admin, err := testfx.AdminConfig()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testfx.DropSessionTemplate(context.Background(), admin, template) })

	first, h := seriesDrawn(t, template)
	// One run under the offering of Epoch 2, with its series; the order is the one the test computes.
	if n := h.count(`SELECT count(*) FROM draw_runs`); n != 1 {
		t.Fatalf("%d draw runs, want 1", n)
	}
	if n := h.count(`SELECT count(*) FROM draw_runs WHERE offering_id = $1::uuid AND series_id IS NOT NULL`, offerings[0]); n != 1 {
		t.Fatal("the run is not the series' under the offering of Epoch 2")
	}
	seedValue := h.count(`SELECT draw_seed FROM epochs WHERE number = 2`)
	order := plans.Lottery(int64(seedValue), offerings[0], students)
	if order[2] != students[2] {
		t.Fatalf("the seed does not put the third student last: %v", order)
	}
	for i, st := range order {
		want := "CONFIRMED"
		if i >= 2 {
			want = "WAITLISTED"
		}
		got := h.text(`SELECT string_agg(en.status || ':' || coalesce(en.draw_position, 0), ',' ORDER BY e.number) FROM enrolments en
			JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
			WHERE pl.student_id = $1::uuid AND o.series_id IS NOT NULL`, st)
		if wantAll := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%s:%d,", want, i+1), 4), ","); got != wantAll {
			t.Errorf("student %d of the order: %s, want %s", i, got, wantAll)
		}
	}
	// Every family got the result once, and her coach a note for the student left without a place.
	for _, st := range students {
		if n := h.count(`SELECT count(*) - count(DISTINCT user_id) FROM notifications WHERE kind = 'epochs.draw_result' AND subject_id = $1::uuid`, st); n != 0 {
			t.Errorf("%d people were told twice about %s", n, st)
		}
		if n := h.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.draw_result' AND subject_id = $1::uuid`, st); n == 0 {
			t.Errorf("nobody was told the result of %s", st)
		}
	}
	if n := h.count(`SELECT count(*) FROM notifications n JOIN users u ON u.user_id = n.user_id WHERE n.kind = 'epochs.draw_unplaced' AND n.subject_id = $1::uuid AND u.email = $2`, students[2], lukas); n != 1 {
		t.Errorf("Lukas Meier was told %d times about the student without a place", n)
	}
	// The draw of Epoch 3 leaves the series out: no second row, no change, no notice.
	notices := h.count(`SELECT count(*) FROM notifications WHERE kind IN ('epochs.draw_result', 'epochs.draw_unplaced')`)
	h.setClock(zurich(2026, 12, 12, 18))
	h.quiesce()
	closes := h.text(`SELECT to_char(upper(enrolment_window) AT TIME ZONE 'Europe/Zurich', 'YYYY-MM-DD HH24:MI') FROM epochs WHERE number = 3`)
	if n := h.count(`SELECT count(*) FROM draw_runs`); n != 1 {
		t.Fatalf("%d draw runs after the window of Epoch 3 (closes %s)", n, closes)
	}
	if after := h.count(`SELECT count(*) FROM notifications WHERE kind IN ('epochs.draw_result', 'epochs.draw_unplaced')`); after != notices {
		t.Errorf("the draw of Epoch 3 told %d people", after-notices)
	}

	// The same seed and the same requests on a new clone give the same result.
	second, h2 := seriesDrawn(t, template)
	if first != second || h.text(`SELECT result_sha256 FROM draw_runs`) != h2.text(`SELECT result_sha256 FROM draw_runs`) {
		t.Fatalf("the same input differs:\n%s\n%s", first, second)
	}
	if strings.Count(first, "CONFIRMED") != 8 || strings.Count(first, "WAITLISTED") != 4 || slices.Contains(strings.Split(first, ","), "") {
		t.Fatalf("the result: %s", first)
	}
}
