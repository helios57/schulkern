//go:build e2e

package server

import (
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// @UJ-16.E1
func TestDecide_aTeacherWhoIsNeitherTeacherNorCoachIsDenied(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	karin := h.rpcAs(seed.Karin)

	// Töpfern and Zeichnen are offered for Epoch 2 at the same time and released; a student who holds the one picks the other: the
	// enrolment waits for a decision (CLASH).
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, karin, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	var modules epochsv1.ListAllModulesResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
	offer := func(title string) *epochsv1.CreateOfferingResponse {
		var module string
		for _, m := range modules.Modules {
			if m.Title == title {
				module = m.Id
			}
		}
		var made epochsv1.CreateOfferingResponse
		unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module,
			TeacherId: mine.Teachers[0].UserId,
			Fields:    &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 2, FirstWindow: 4, LastWindow: 4}}, &made)
		unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
			OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})
		return &made
	}
	held, made := offer("Zeichnen"), offer("Töpfern")
	student := h.rpcAs(osStudent(t))
	unary(t, student, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: held.Offering.Id}, &epochsv1.EnrolResponse{})
	var enrolled epochsv1.EnrolResponse
	unary(t, student, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id}, &enrolled)
	if enrolled.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("the enrolment waits: %v", enrolled.Enrolment)
	}

	// Petra Lang teaches neither Töpfern nor coaches the student: PERMISSION_DENIED, and the enrolment is
	// not in her lists.
	petra := h.rpcAs(seed.Person{Email: "petra.lang@example.ch", FirstName: "Petra", LastName: "Lang", Roles: authz.RoleTeacher})
	code, msg := petra.Unary(planService+"DecideEnrolment", &epochsv1.DecideEnrolmentRequest{IdempotencyKey: uuid.New().String(),
		EnrolmentId: enrolled.Enrolment.Id, Accept: true}, &epochsv1.DecideEnrolmentResponse{})
	if code != codePermissionDenied {
		t.Fatalf("DecideEnrolment: %d %s, want PERMISSION_DENIED", code, msg)
	}
	var list epochsv1.ListPendingEnrolmentsResponse
	unary(t, petra, planService+"ListPendingEnrolments", &epochsv1.ListPendingEnrolmentsRequest{}, &list)
	if len(list.Items) != 0 {
		t.Errorf("the enrolment is in her list: %v", &list)
	}
	var week epochsv1.GetTeacherWeekResponse
	unary(t, petra, "/schulkern.epochs.v1.TeacherService/GetTeacherWeek", &epochsv1.GetTeacherWeekRequest{}, &week)
	if len(week.Pending) != 0 {
		t.Errorf("the enrolment is in her week: %v", &week)
	}
	if h.text(`SELECT status FROM enrolments WHERE enrolment_id = $1::uuid`, enrolled.Enrolment.Id) != "PENDING" {
		t.Error("the enrolment was decided")
	}
}
