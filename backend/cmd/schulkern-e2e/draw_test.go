//go:build e2e

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The draw of UJ-02.S9 on three clones (UJ-02.E11, slice 2B.5). A first server writes the world through
// the domain services: Töpfern (max 8) asked for by eleven students, Zeichnen (max 5) by eight of them. It
// is kept as a session template; two clones draw it with its seed, a third with another one.

const draws = "SELECT string_agg(en.status || ':' || coalesce(en.draw_position, 0) || ':' || pl.student_id, ',' ORDER BY en.draw_position) " +
	"FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE en.offering_id = $1::uuid AND en.draw_position IS NOT NULL"

// text reads one value of the server's clone.
func (h *harness) text(sql string, args ...any) string {
	h.t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		h.t.Fatal(err)
	}
	cfg := admin.Copy()
	cfg.Database = h.ready.Database
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var out *string
	if err := conn.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// exec runs a statement in the server's clone (test setup that no RPC offers: the draw seed).
func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		h.t.Fatal(err)
	}
	cfg := admin.Copy()
	cfg.Database = h.ready.Database
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(context.Background(), sql, args...); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

// startFrom starts a server on a clone of the session template.
func startFrom(t *testing.T, template string) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_FEATURES": "epochs", "SCHULKERN_E2E_TEMPLATE": template})
	t.Cleanup(func() { h.call("POST", "/shutdown", ""); <-h.done })
	return h
}

// requestPlaces is the world: both offerings released, every request asked for through Enrol.
func requestPlaces(t *testing.T, h *harness) {
	t.Helper()
	h.setClock(zurich(2026, 10, 6, 9))
	karin := h.rpcAs(seed.Karin)
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, karin, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	offer := func(title string, weekday, window, max int32) {
		var modules epochsv1.ListAllModulesResponse
		unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
		var module string
		for _, m := range modules.Modules {
			if m.Title == title {
				module = m.Id
			}
		}
		var made epochsv1.CreateOfferingResponse
		unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module,
			TeacherId: mine.Teachers[0].UserId,
			Fields:    &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: weekday, FirstWindow: window, LastWindow: window, MaxParticipants: max}}, &made)
		unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
			OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})
	}
	// Saving the epoch queues the draw for the closing of its window; the clones set the time themselves.
	var list epochsv1.ListEpochsResponse
	unary(t, karin, catalogService+"ListEpochs", &epochsv1.ListEpochsRequest{}, &list)
	for _, e := range list.Epochs {
		if e.Number == 2 {
			unary(t, karin, catalogService+"SaveEpoch", &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), Id: e.Id, Dates: e.Dates}, &epochsv1.SaveEpochResponse{})
		}
	}
	h.exec(`UPDATE background_jobs SET run_at = '2999-01-01T00:00:00Z' WHERE kind = 'epochs.draw'`)
	offer("Töpfern", 2, 4, 8)
	offer("Zeichnen", 3, 2, 5)
	var grid epochsv1.GetWeekGridResponse
	students := osStudents(t, 11)
	for i, p := range students {
		rpc := h.rpcAs(p)
		if i == 0 {
			unary(t, rpc, planService+"GetWeekGrid", &epochsv1.GetWeekGridRequest{}, &grid)
		}
		for _, o := range grid.Offerings {
			if o.ModuleTitle == "Töpfern" || (o.ModuleTitle == "Zeichnen" && i < 8) {
				unary(t, rpc, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: o.Id}, &epochsv1.EnrolResponse{})
			}
		}
	}
}

// osStudents are the first n students of the roster with an account of their own.
func osStudents(t *testing.T, n int) []seed.Person {
	t.Helper()
	var out []seed.Person
	for _, p := range seed.Pupils {
		if p.Persona == "" && p.Status == auth.StatusActive && p.Email() != "" && len(out) < n {
			out = append(out, seed.Person{Email: p.Email(), FirstName: p.FirstName, LastName: p.LastName, Roles: authz.RoleStudentOS})
		}
	}
	if len(out) != n {
		t.Fatalf("%d students with an account, want %d", len(out), n)
	}
	return out
}

// drawn runs the job of a clone at the close of the window and returns, per offering, the result of
// the draw and its checksum.
func drawn(t *testing.T, template string, seedShift int) (result map[string]string, sums map[string]string, offerings map[string]string) {
	t.Helper()
	h := startFrom(t, template)
	h.setClock(zurich(2026, 10, 6, 9))
	if seedShift != 0 {
		h.exec(`UPDATE epochs SET draw_seed = draw_seed + $1 WHERE number = 2`, seedShift)
	}
	// The world saved the epoch, which queued the draw; it is due at the closing of the window again.
	h.exec(`UPDATE background_jobs SET run_at = $1 WHERE kind = 'epochs.draw'`, zurich(2026, 10, 9, 18))
	h.setClock(zurich(2026, 10, 9, 17))
	h.quiesce()
	if n := h.count(`SELECT count(*) FROM draw_runs`); n != 0 {
		t.Fatalf("drawn before the close: %d", n)
	}
	h.setClock(zurich(2026, 10, 9, 18))
	h.quiesce()
	result, sums, offerings = map[string]string{}, map[string]string{}, map[string]string{}
	for _, title := range []string{"Töpfern", "Zeichnen"} {
		id := h.text(`SELECT o.offering_id::text FROM module_offerings o JOIN modules m USING (module_id) WHERE m.title = $1`, title)
		offerings[title] = id
		result[title] = h.text(draws, id)
		sums[title] = h.text(`SELECT result_sha256 FROM draw_runs WHERE offering_id = $1::uuid`, id)
	}
	return result, sums, offerings
}

// @UJ-02.E11
func TestDraw_theSameSeedAndInputGiveTheSameResult(t *testing.T) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	template := testfx.SessionTemplatePrefix + hex.EncodeToString(random[:])
	world := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": os.Getenv(testfx.EnvSMTPAddr), "SCHULKERN_FEATURES": "epochs", "SCHULKERN_E2E_SAVE_AS": template})
	requestPlaces(t, world)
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

	first, firstSums, offerings := drawn(t, template, 0)
	second, secondSums, _ := drawn(t, template, 0)
	third, thirdSums, _ := drawn(t, template, 1)

	for title, want := range map[string]struct{ confirmed, waitlisted int }{"Töpfern": {8, 3}, "Zeichnen": {5, 3}} {
		got := strings.Split(first[title], ",")
		var c, w int
		for _, r := range got {
			switch {
			case strings.HasPrefix(r, "CONFIRMED:"):
				c++
			case strings.HasPrefix(r, "WAITLISTED:"):
				w++
			}
		}
		if c != want.confirmed || w != want.waitlisted {
			t.Fatalf("%s: %d confirmed, %d waitlisted: %s", title, c, w, first[title])
		}
		// The first ones in the lottery are confirmed, the rest are waitlisted in that order.
		if !strings.HasPrefix(got[len(got)-1], "WAITLISTED:") || !strings.HasPrefix(got[0], "CONFIRMED:") {
			t.Fatalf("%s: %s", title, first[title])
		}
		// The first two clones agree on everything; the checksum is a hash of the result.
		if first[title] != second[title] || firstSums[title] != secondSums[title] || len(firstSums[title]) != 64 {
			t.Fatalf("%s: the same input and seed differ:\n%s\n%s", title, first[title], second[title])
		}
		// Another seed changes the order and the checksum.
		if first[title] == third[title] || firstSums[title] == thirdSums[title] {
			t.Fatalf("%s: another seed gives the same result", title)
		}
	}
	// The position of a student depends on the offering: the eight who asked for both are ordered differently.
	order := func(result string) []string {
		var students []string
		for _, r := range strings.Split(result, ",") {
			parts := strings.Split(r, ":")
			students = append(students, parts[2])
		}
		return students
	}
	zeichnen := order(first["Zeichnen"])
	var toepfern []string
	for _, s := range order(first["Töpfern"]) {
		if slices.Contains(zeichnen, s) {
			toepfern = append(toepfern, s)
		}
	}
	if slices.Equal(toepfern, zeichnen) {
		t.Fatalf("the order is the same in both offerings (%s and %s)", offerings["Töpfern"], offerings["Zeichnen"])
	}
}
