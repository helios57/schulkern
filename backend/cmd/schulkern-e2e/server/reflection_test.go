//go:build e2e

package server

import (
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const completionService = "/schulkern.epochs.v1.CompletionService/"

// UJ-15.E16 (slice 2F.3, REQ-CUST-ACAD-020): every teacher reads a student's self-reflection, read-only; another student and a guardian
// who is information only are denied, each by the enrolment's ID, and nobody but the student saves it. Nora fills it in for a module
// of Epoch 2 on the test build with the epochs feature.
//
// @UJ-15.E16
func TestSelfReflection_aTeacherReadsAndAnotherStudentAndAnInfoOnlyGuardianAreDenied(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email IN ($1, 'jonas.flury@example.ch')`, seed.Nora.Email)
	karin := h.rpcAs(seed.Karin)

	var mine epochsv1.ListMyOfferingsResponse
	unary(t, karin, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	var modules epochsv1.ListAllModulesResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
	var module string
	for _, m := range modules.Modules {
		if m.Title == "Töpfern" {
			module = m.Id
		}
	}
	var made epochsv1.CreateOfferingResponse
	unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module,
		TeacherId: mine.Teachers[0].UserId,
		Fields:    &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 2, FirstWindow: 4, LastWindow: 4}}, &made)
	unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})

	nora, mirjam := h.rpcAs(seed.Nora), h.rpcAs(seed.Mirjam)
	jonas := h.rpcAs(seed.Person{Email: "jonas.flury@example.ch", FirstName: "Jonas", LastName: "Flury", Roles: authz.RoleStudentOS})
	petra := h.rpcAs(seed.Person{Email: "petra.lang@example.ch", FirstName: "Petra", LastName: "Lang", Roles: authz.RoleTeacher})
	var enrolled epochsv1.EnrolResponse
	unary(t, nora, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id}, &enrolled)
	if enrolled.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("Nora is enrolled: %v", enrolled.Enrolment)
	}
	enrolment := enrolled.Enrolment.Id

	// Nora fills it in.
	var saved epochsv1.SaveSelfReflectionResponse
	unary(t, nora, completionService+"SaveSelfReflection", &epochsv1.SaveSelfReflectionRequest{IdempotencyKey: uuid.New().String(), EnrolmentId: enrolment,
		Answers: []string{"Das Zentrieren."}}, &saved)
	if !saved.Reflection.CanEdit || saved.Reflection.Answers[0] != "Das Zentrieren." {
		t.Fatalf("saved: %v", saved.Reflection)
	}

	// Petra Lang, who neither teaches it nor coaches Nora, reads it, read-only; so does Mirjam, who has custody.
	for name, rpc := range map[string]*testfx.RPC{"Petra": petra, "Mirjam": mirjam} {
		var got epochsv1.GetSelfReflectionResponse
		if code, msg := rpc.Unary(completionService+"GetSelfReflection", &epochsv1.GetSelfReflectionRequest{EnrolmentId: enrolment}, &got); code != 0 {
			t.Fatalf("%s reads: %d %s", name, code, msg)
		}
		if got.Reflection.CanEdit || got.Reflection.Answers[0] != "Das Zentrieren." {
			t.Errorf("%s reads read-only: %v", name, got.Reflection)
		}
		code, msg := rpc.Unary(completionService+"SaveSelfReflection", &epochsv1.SaveSelfReflectionRequest{IdempotencyKey: uuid.New().String(), EnrolmentId: enrolment,
			Answers: []string{"Fremd."}}, &epochsv1.SaveSelfReflectionResponse{})
		if code != codePermissionDenied {
			t.Errorf("%s saves: %d %s, want PERMISSION_DENIED", name, code, msg)
		}
	}

	// Jonas Flury, another student, is denied.
	denyRead := func(who string, rpc *testfx.RPC) {
		t.Helper()
		var got epochsv1.GetSelfReflectionResponse
		code, msg := rpc.Unary(completionService+"GetSelfReflection", &epochsv1.GetSelfReflectionRequest{EnrolmentId: enrolment}, &got)
		if code != codePermissionDenied {
			t.Errorf("%s reads: %d %s, want PERMISSION_DENIED", who, code, msg)
		}
		if got.Reflection != nil {
			t.Errorf("%s reads: the answer holds %v", who, got.Reflection)
		}
	}
	denyRead("Jonas", jonas)

	// Mirjam as a guardian who is information only is denied too.
	h.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true
		WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Norah' AND last_name = 'Keller')
		  AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = (SELECT user_id FROM users WHERE email = $1))`, seed.Mirjam.Email)
	denyRead("Mirjam, information only", mirjam)
}
