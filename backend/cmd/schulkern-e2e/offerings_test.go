//go:build e2e

package main

import (
	"os"
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The offerings of UJ-14 (slice 2A.4) that are Go steps, on the test build with the epochs feature and
// its own clone.

const (
	catalogService = "/schulkern.epochs.v1.CatalogService/"
	codeNotFound   = 5
)

// epochsHarness starts the test build with the epochs feature and the shared Mailpit.
func epochsHarness(t *testing.T) *harness {
	t.Helper()
	smtpAddr := os.Getenv(testfx.EnvSMTPAddr)
	if smtpAddr == "" || os.Getenv(testfx.EnvMailpitURL) == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	h := startHarness(t, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_FEATURES": "epochs"})
	t.Cleanup(func() { h.call("POST", "/shutdown", ""); <-h.done })
	return h
}

// osStudent is the first OS student of the roster with an account of her own.
func osStudent(t *testing.T) seed.Person {
	t.Helper()
	for _, p := range seed.Pupils {
		if p.Persona == "" && p.Status == auth.StatusActive && p.Email() != "" {
			return seed.Person{Email: p.Email(), FirstName: p.FirstName, LastName: p.LastName, Roles: authz.RoleStudentOS}
		}
	}
	t.Fatal("no OS student with an account in the roster")
	return seed.Person{}
}

// @UJ-14.E7
func TestOfferings_aDraftDoesNotExistForAStudentOrAGuardian(t *testing.T) {
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	lukas := h.rpcAs(seed.Lukas)

	// UJ-14.S6's draft: Lukas offers Werkstatt: Velo flicken for Epoch 2 on Mon W5 in the Werkraum, at most 8.
	var settings corev1.GetSchoolSettingsResponse
	unary(t, lukas, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	var technik, werkraum string
	for _, s := range settings.Settings.Subjects {
		if s.Name == "Technik" {
			technik = s.Id
		}
	}
	for _, r := range settings.Settings.Rooms {
		if r.Name == "Werkraum" {
			werkraum = r.Id
		}
	}
	var module epochsv1.CreateModuleResponse
	unary(t, lukas, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(),
		Fields: &epochsv1.ModuleFields{Title: "Werkstatt: Velo flicken", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			WorkloadTenths: 10, Description: "Platten flicken, Bremsen und Schaltung einstellen."}}, &module)
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	if len(mine.Epochs) < 2 || mine.Epochs[1].Number != 2 {
		t.Fatalf("the epochs: %v", &mine)
	}
	var draft epochsv1.CreateOfferingResponse
	unary(t, lukas, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module.Module.Id,
		Fields: &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 1, FirstWindow: 5, LastWindow: 5, RoomId: werkraum, MaxParticipants: 8}}, &draft)
	if draft.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("the draft: %v", &draft)
	}

	// A student and a guardian request it by its ID: NOT_FOUND, as for an offering that does not
	// exist. (Enrolling arrives with PlanService.Enrol, milestone 2B; there is no enrol call yet.)
	student, mirjam := h.rpcAs(osStudent(t)), h.rpcAs(seed.Mirjam)
	for name, rpc := range map[string]*testfx.RPC{"student": student, "guardian": mirjam} {
		if code, msg := rpc.Unary(catalogService+"GetOffering", &epochsv1.GetOfferingRequest{OfferingId: draft.Offering.Id}, &epochsv1.GetOfferingResponse{}); code != codeNotFound {
			t.Errorf("%s: %d %s, want NOT_FOUND", name, code, msg)
		}
		if code, _ := rpc.Unary(catalogService+"GetOffering", &epochsv1.GetOfferingRequest{OfferingId: uuid.New().String()}, &epochsv1.GetOfferingResponse{}); code != codeNotFound {
			t.Errorf("%s, an unknown ID: %d", name, code)
		}
	}
	// The draft is visible to its teacher and the office.
	for name, rpc := range map[string]*testfx.RPC{"Lukas": lukas, "Karin": h.rpcAs(seed.Karin)} {
		var got epochsv1.GetOfferingResponse
		unary(t, rpc, catalogService+"GetOffering", &epochsv1.GetOfferingRequest{OfferingId: draft.Offering.Id}, &got)
		if got.Offering.Id != draft.Offering.Id {
			t.Errorf("%s: %v", name, &got)
		}
	}

	// Once released, the same request answers for the student and the guardian.
	unary(t, lukas, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: draft.Offering.Id},
		&epochsv1.ReleaseOfferingResponse{})
	for name, rpc := range map[string]*testfx.RPC{"student": student, "guardian": mirjam} {
		var got epochsv1.GetOfferingResponse
		unary(t, rpc, catalogService+"GetOffering", &epochsv1.GetOfferingRequest{OfferingId: draft.Offering.Id}, &got)
		if got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED || got.Offering.Editable {
			t.Errorf("%s: %v", name, &got)
		}
	}
}
