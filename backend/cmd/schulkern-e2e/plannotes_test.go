//go:build e2e

package main

import (
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-15.E17 (slice 2F.4, REQ-CUST-ACAD-024, -037): every teacher reads a student's weekly and epoch reflections and her goal, read-only;
// another student and a guardian who is information only are denied, each by the student's ID, and nobody but the student saves them.
// Nora writes a week and the epoch of Epoch 2 on the test build with the epochs feature.
//
// @UJ-15.E17
func TestPlanReflections_aTeacherReadsAndAnotherStudentAndAnInfoOnlyGuardianAreDenied(t *testing.T) {
	h := epochsHarness(t)
	h.setClock(zurich(2026, 11, 13, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email IN ($1, 'jonas.flury@example.ch')`, seed.Nora.Email)
	nora, mirjam := h.rpcAs(seed.Nora), h.rpcAs(seed.Mirjam)
	jonas := h.rpcAs(seed.Person{Email: "jonas.flury@example.ch", FirstName: "Jonas", LastName: "Flury", Roles: authz.RoleStudentOS})
	petra := h.rpcAs(seed.Person{Email: "petra.lang@example.ch", FirstName: "Petra", LastName: "Lang", Roles: authz.RoleTeacher})
	student := h.text(`SELECT student_id::text FROM students WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, seed.Nora.Email)
	epoch := h.text(`SELECT epoch_id::text FROM epochs WHERE number = 2`)

	save := func(rpc *testfx.RPC, week *commonv1.LocalDate, answers ...string) (int, string) {
		return rpc.Unary(completionService+"SavePlanReflection", &epochsv1.SavePlanReflectionRequest{IdempotencyKey: uuid.New().String(), StudentId: student,
			EpochId: epoch, WeekStart: week, Answers: answers}, &epochsv1.SavePlanReflectionResponse{})
	}
	if code, msg := save(nora, &commonv1.LocalDate{Year: 2026, Month: 11, Day: 9}, "Gebaut."); code != 0 {
		t.Fatalf("Nora saves a week: %d %s", code, msg)
	}
	if code, msg := save(nora, nil, "Gut."); code != 0 {
		t.Fatalf("Nora saves the epoch: %d %s", code, msg)
	}
	var goal epochsv1.SaveMyGoalResponse
	unary(t, nora, completionService+"SaveMyGoal", &epochsv1.SaveMyGoalRequest{IdempotencyKey: uuid.New().String(), StudentId: student, EpochId: epoch, Goal: "Das Werkstück."}, &goal)

	// Petra Lang, who neither teaches nor coaches Nora, reads both, read-only; so does Mirjam, who has custody.
	for name, rpc := range map[string]*testfx.RPC{"Petra": petra, "Mirjam": mirjam} {
		var got epochsv1.GetPlanReflectionsResponse
		if code, msg := rpc.Unary(completionService+"GetPlanReflections", &epochsv1.GetPlanReflectionsRequest{StudentId: student, EpochId: epoch}, &got); code != 0 {
			t.Fatalf("%s reads: %d %s", name, code, msg)
		}
		if got.Reflections.CanEdit || got.Reflections.Weeks[2].Answers[0] != "Gebaut." || got.Reflections.EpochAnswers[0] != "Gut." {
			t.Errorf("%s reads read-only: %v", name, got.Reflections)
		}
		var g epochsv1.GetMyGoalResponse
		if code, msg := rpc.Unary(completionService+"GetMyGoal", &epochsv1.GetMyGoalRequest{StudentId: student, EpochId: epoch}, &g); code != 0 || g.Goal.Goal != "Das Werkstück." || g.Goal.CanEdit {
			t.Errorf("%s reads the goal: %d %s %v", name, code, msg, g.Goal)
		}
		if code, msg := save(rpc, nil, "Fremd."); code != codePermissionDenied {
			t.Errorf("%s saves: %d %s, want PERMISSION_DENIED", name, code, msg)
		}
	}

	deny := func(who string, rpc *testfx.RPC) {
		t.Helper()
		var got epochsv1.GetPlanReflectionsResponse
		if code, msg := rpc.Unary(completionService+"GetPlanReflections", &epochsv1.GetPlanReflectionsRequest{StudentId: student, EpochId: epoch}, &got); code != codePermissionDenied {
			t.Errorf("%s reads: %d %s, want PERMISSION_DENIED", who, code, msg)
		}
		if got.Reflections != nil {
			t.Errorf("%s reads: the answer holds %v", who, got.Reflections)
		}
		var g epochsv1.GetMyGoalResponse
		if code, msg := rpc.Unary(completionService+"GetMyGoal", &epochsv1.GetMyGoalRequest{StudentId: student, EpochId: epoch}, &g); code != codePermissionDenied || g.Goal != nil {
			t.Errorf("%s reads the goal: %d %s %v", who, code, msg, g.Goal)
		}
	}
	deny("Jonas", jonas)
	h.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true
		WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = (SELECT user_id FROM users WHERE email = $2))`, student, seed.Mirjam.Email)
	deny("Mirjam, information only", mirjam)
}
