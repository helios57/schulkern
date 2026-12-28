//go:build e2e

package server

import (
	"testing"
	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

const planService = "/schulkern.epochs.v1.PlanService/"

// @UJ-14.E22
func TestPlans_aDraftCannotBeEnrolled(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	lukas := h.rpcAs(seed.Lukas)

	// UJ-14.S6's draft, as in UJ-14.E7: Lukas offers a module for Epoch 2 on Mon W5 and does not release it.
	var settings corev1.GetSchoolSettingsResponse
	unary(t, lukas, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	var technik string
	for _, s := range settings.Settings.Subjects {
		if s.Name == "Technik" {
			technik = s.Id
		}
	}
	var module epochsv1.CreateModuleResponse
	unary(t, lukas, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(),
		Fields: &epochsv1.ModuleFields{Title: "Werkstatt: Velo flicken", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			WorkloadTenths: 10, Description: "Platten flicken, Bremsen und Schaltung einstellen."}}, &module)
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	var draft epochsv1.CreateOfferingResponse
	unary(t, lukas, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module.Module.Id,
		Fields: &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 1, FirstWindow: 5, LastWindow: 5, MaxParticipants: 8}}, &draft)

	// The student's Enrol answers NOT_FOUND, as for an offering that does not exist, and saves nothing.
	student := h.rpcAs(osStudent(t))
	for name, id := range map[string]string{"the draft": draft.Offering.Id, "an unknown ID": uuid.New().String()} {
		code, msg := student.Unary(planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: id}, &epochsv1.EnrolResponse{})
		if code != codeNotFound {
			t.Errorf("%s: %d %s, want NOT_FOUND", name, code, msg)
		}
	}
	var plan epochsv1.GetPlanResponse
	unary(t, student, planService+"GetPlan", &epochsv1.GetPlanRequest{}, &plan)
	if len(plan.Plan.Enrolments) != 0 || plan.Plan.Id != "" {
		t.Errorf("an enrolment was saved: %v", &plan)
	}
}
