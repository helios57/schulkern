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

// UJ-16.E15 (slice 2F.5, REQ-CUST-ACAD-031): a teacher of another offering, the student and her mother are denied SetIndividualGoals,
// each by the enrolment's ID; the teacher of the offering is refused once the completion is recorded. No goals change and nobody is
// notified. Lukas Meier teaches Holzwerkstatt II in Epoch 2 of the test build with the epochs feature.
//
// @UJ-16.E15
func TestIndividualGoals_aStrangerAndTheFamilyAreDeniedAndARecordedSheetIsKept(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email IN ($1, 'jonas.flury@example.ch', 'cornelia.flury@example.ch')`, seed.Nora.Email)
	karin := h.rpcAs(seed.Karin)
	var modules epochsv1.ListAllModulesResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
	var module string
	for _, m := range modules.Modules {
		if m.Title == "Holzwerkstatt II" {
			module = m.Id
		}
	}
	var epoch string
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, karin, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	epoch = mine.Epochs[1].Id
	var made epochsv1.CreateOfferingResponse
	unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module,
		TeacherId: h.userID(seed.Lukas), Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 4, LastWindow: 4}}, &made)
	unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})
	byEmail := func(email string) string {
		return h.text(`SELECT student_id::text FROM students WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, email)
	}
	nora, jonas := byEmail(seed.Nora.Email), byEmail("jonas.flury@example.ch")
	for _, student := range []string{nora, jonas} {
		var enrolled epochsv1.EnrolResponse
		unary(t, karin, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), StudentId: student, OfferingId: made.Offering.Id}, &enrolled)
		if enrolled.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
			t.Fatalf("the school admin enrols %s: %v", student, enrolled.Enrolment)
		}
	}
	enrolment := func(student string) string {
		return h.text(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`,
			student, made.Offering.Id)
	}
	enNora, enJonas := enrolment(nora), enrolment(jonas)

	// The closing week: Lukas Meier records Nora's completion.
	h.setClock(zurich(2026, 12, 15, 9))
	lukas := h.rpcAs(seed.Lukas)
	unary(t, lukas, completionService+"RecordCompletions", &epochsv1.RecordCompletionsRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id,
		Entries: []*epochsv1.CompletionEntry{{StudentId: nora, Status: epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED}}}, &epochsv1.RecordCompletionsResponse{})
	notices := h.count(`SELECT count(*) FROM notifications`)

	set := func(rpc *testfx.RPC, enrolment string) (int, string) {
		return rpc.Unary(completionService+"SetIndividualGoals", &epochsv1.SetIndividualGoalsRequest{IdempotencyKey: uuid.New().String(), EnrolmentId: enrolment,
			Goals: []string{"Ein eigenes Ziel."}}, &epochsv1.SetIndividualGoalsResponse{})
	}
	petra := h.rpcAs(seed.Person{Email: "petra.lang@example.ch", FirstName: "Petra", LastName: "Lang", Roles: authz.RoleTeacher})
	jonasRPC := h.rpcAs(seed.Person{Email: "jonas.flury@example.ch", FirstName: "Jonas", LastName: "Flury", Roles: authz.RoleStudentOS})
	mother := h.rpcAs(seed.Person{Email: "cornelia.flury@example.ch", FirstName: "Cornelia", LastName: "Flury", Roles: authz.RoleGuardian})
	for name, rpc := range map[string]*testfx.RPC{"Petra Lang": petra, "Jonas": jonasRPC, "his mother": mother} {
		if code, msg := set(rpc, enJonas); code != codePermissionDenied {
			t.Errorf("%s: %d %s, want PERMISSION_DENIED", name, code, msg)
		}
	}
	// Lukas Meier teaches it, but Nora's completion is recorded.
	if code, msg := set(lukas, enNora); code != codeFailedPrecondition || msg != "completion_recorded" {
		t.Errorf("Nora's recorded sheet: %d %s, want FAILED_PRECONDITION completion_recorded", code, msg)
	}
	if n := h.count(`SELECT count(*) FROM enrolments WHERE individual_goals IS NOT NULL`); n != 0 {
		t.Errorf("%d enrolments hold individual goals", n)
	}
	if n := h.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Errorf("notices: %d, want %d", n, notices)
	}
	// His teacher sets them: the same call that the denied ones made.
	if code, msg := set(lukas, enJonas); code != 0 {
		t.Fatalf("Lukas Meier sets Jonas' goals: %d %s", code, msg)
	}
	if n := h.count(`SELECT count(*) FROM enrolments WHERE individual_goals IS NOT NULL`); n != 1 {
		t.Errorf("%d enrolments hold individual goals, want 1", n)
	}
}
