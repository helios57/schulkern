//go:build e2e

package server

import (
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-15.E7 (slice 2B.7): nobody reads the plan of a student she has no relation to. Nora asks for Jonas
// Flury's plan and week, Mirjam for Mael's (a child of Reto and Sandra Wyss), each by ID, on the test
// build with the epochs feature. The completions and the calendar file of the step follow with their
// slices (2D, 2F).

// @UJ-15.E7
func TestPlans_noPlanOfAStudentWithoutARelation(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, seed.Nora.Email)
	nora, mirjam := h.rpcAs(seed.Nora), h.rpcAs(seed.Mirjam)
	jonas := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Jonas' AND last_name = 'Flury'`)
	mael := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	leo := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	if jonas == "" || mael == "" || leo == "" {
		t.Fatalf("the students: %q %q %q", jonas, mael, leo)
	}

	denied := func(who string, rpc interface {
		Unary(method string, req, res proto.Message) (int, string)
	}, student string) {
		t.Helper()
		var plan epochsv1.GetPlanResponse
		var grid epochsv1.GetWeekGridResponse
		var search epochsv1.SearchOfferingsResponse
		var enrol epochsv1.EnrolResponse
		var submit epochsv1.SubmitPlanResponse
		for _, c := range []struct {
			method string
			req    proto.Message
			res    proto.Message
		}{
			{"GetPlan", &epochsv1.GetPlanRequest{StudentId: student}, &plan},
			{"GetWeekGrid", &epochsv1.GetWeekGridRequest{StudentId: student}, &grid},
			{"SearchOfferings", &epochsv1.SearchOfferingsRequest{StudentId: student}, &search},
			{"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), StudentId: student, OfferingId: uuid.New().String()}, &enrol},
			{"SubmitPlan", &epochsv1.SubmitPlanRequest{IdempotencyKey: uuid.New().String(), StudentId: student}, &submit},
		} {
			code, msg := rpc.Unary(planService+c.method, c.req, c.res)
			if code != codePermissionDenied {
				t.Errorf("%s asks %s: %d %s, want PERMISSION_DENIED", who, c.method, code, msg)
			}
			if proto.Size(c.res) != 0 {
				t.Errorf("%s asks %s: the answer holds %v", who, c.method, c.res)
			}
		}
	}
	denied("Nora", nora, jonas)
	denied("Mirjam", mirjam, mael)

	// The denial is about the relation, not the call: each reads what is hers.
	var own epochsv1.GetPlanResponse
	unary(t, nora, planService+"GetPlan", &epochsv1.GetPlanRequest{}, &own)
	if !own.CanAct {
		t.Errorf("Nora's own plan: %v", &own)
	}
	var child epochsv1.GetPlanResponse
	unary(t, mirjam, planService+"GetPlan", &epochsv1.GetPlanRequest{StudentId: leo}, &child)
	if !child.CanAct {
		t.Errorf("Leo's plan for Mirjam: %v", &child)
	}
}
