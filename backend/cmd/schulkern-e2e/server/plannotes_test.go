//go:build e2e

package server

import (
	"testing"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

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
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 11, 13, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email IN ($1, 'jonas.flury@example.ch')`, seed.Nora.Email)
	nora, mirjam := h.rpcAs(seed.Nora), h.rpcAs(seed.Mirjam)
	jonas := h.rpcAs(seed.Person{Email: "jonas.flury@example.ch", FirstName: "Jonas", LastName: "Flury", Roles: authz.RoleStudentOS})
	petra := h.rpcAs(seed.Person{Email: "petra.lang@example.ch", FirstName: "Petra", LastName: "Lang", Roles: authz.RoleTeacher})
	student := h.text(`SELECT student_id::text FROM students WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, seed.Nora.Email)
	epoch := h.text(`SELECT epoch_id::text FROM epochs WHERE number = 2`)

	save := func(rpc *testfx.RPC, req *epochsv1.SavePlanReflectionRequest) (int, string) {
		req.IdempotencyKey, req.StudentId, req.EpochId = uuid.New().String(), student, epoch
		return rpc.Unary(completionService+"SavePlanReflection", req, &epochsv1.SavePlanReflectionResponse{})
	}
	theEpoch := func(text string) *epochsv1.SavePlanReflectionRequest {
		return &epochsv1.SavePlanReflectionRequest{Texts: []*epochsv1.QuestionAnswer{{Question: 1, Text: text}}}
	}
	if code, msg := save(nora, &epochsv1.SavePlanReflectionRequest{WeekStart: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 9},
		Statements: []*epochsv1.StatementAnswer{{Statement: 9, Answer: 2}}}); code != 0 {
		t.Fatalf("Nora saves a week: %d %s", code, msg)
	}
	if code, msg := save(nora, theEpoch("Gut.")); code != 0 {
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
		if got.Reflections.CanEdit || got.Reflections.Weeks[2].Statements[8] != 2 || got.Reflections.EpochTexts[0] != "Gut." {
			t.Errorf("%s reads read-only: %v", name, got.Reflections)
		}
		var g epochsv1.GetMyGoalResponse
		if code, msg := rpc.Unary(completionService+"GetMyGoal", &epochsv1.GetMyGoalRequest{StudentId: student, EpochId: epoch}, &g); code != 0 || g.Goal.Goal != "Das Werkstück." || g.Goal.CanEdit {
			t.Errorf("%s reads the goal: %d %s %v", name, code, msg, g.Goal)
		}
		if code, msg := save(rpc, theEpoch("Fremd.")); code != codePermissionDenied {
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

// UJ-15.E34 (slice 2F.11, REQ-CUST-ACAD-024): Nora's week 02.–06.11. and her Epoch 2 reflection were saved by the previous binary with
// three answers each. The new binary serves both read-only next to the new answers of the week, which leave the earlier ones as they
// are; the form of the previous binary is no longer written, and nobody gets a notice.
//
// @UJ-15.E34
func TestPlanReflections_theThreeEarlierAnswersStay(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 11, 13, 9))
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, seed.Nora.Email)
	nora := h.rpcAs(seed.Nora)
	student := h.text(`SELECT student_id::text FROM students WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, seed.Nora.Email)
	epoch := h.text(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	notices := h.text(`SELECT count(*)::text FROM notifications`)
	insert := func(week string, answers ...string) {
		t.Helper()
		raw, err := proto.Marshal(&epochsv1.StoredPlanReflection{Answers: answers})
		if err != nil {
			t.Fatal(err)
		}
		// The statement of the previous binary: it knows no version of the questions.
		h.exec(`INSERT INTO plan_reflections (student_id, epoch_id, week_start, payload, updated_at) VALUES ($1::uuid, $2::uuid, nullif($3, '')::date, $4, $5)`,
			student, epoch, week, raw, zurich(2026, 11, 6, 9))
	}
	insert("2026-11-02", "Das Gehäuse gebaut.", "Das Löten.", "Die Messwerte.")
	insert("", "Die Zusammenarbeit.", "Mittel.", "Früher anfangen.")

	read := func() *epochsv1.PlanReflections {
		t.Helper()
		var got epochsv1.GetPlanReflectionsResponse
		unary(t, nora, completionService+"GetPlanReflections", &epochsv1.GetPlanReflectionsRequest{StudentId: student, EpochId: epoch}, &got)
		return got.Reflections
	}
	earlier := func(r *epochsv1.PlanReflections) {
		t.Helper()
		if a := r.Weeks[1].Answers; len(a) != 3 || a[0] != "Das Gehäuse gebaut." || a[1] != "Das Löten." || a[2] != "Die Messwerte." || !r.Weeks[1].Filled {
			t.Errorf("the week: %v", r.Weeks[1])
		}
		if a := r.EpochAnswers; len(a) != 3 || a[0] != "Die Zusammenarbeit." || a[1] != "Mittel." || a[2] != "Früher anfangen." {
			t.Errorf("the epoch: %v", a)
		}
	}
	got := read()
	earlier(got)
	week := &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2}
	var saved epochsv1.SavePlanReflectionResponse
	unary(t, nora, completionService+"SavePlanReflection", &epochsv1.SavePlanReflectionRequest{IdempotencyKey: uuid.New().String(), StudentId: student, EpochId: epoch,
		WeekStart: week, CatalogId: got.Weeks[1].CatalogId, Statements: []*epochsv1.StatementAnswer{{Statement: 1, Answer: 1}}}, &saved)
	got = read()
	earlier(got)
	if got.Weeks[1].Statements[0] != 1 {
		t.Errorf("the new answer: %v", got.Weeks[1])
	}
	if code, msg := nora.Unary(completionService+"SavePlanReflection", &epochsv1.SavePlanReflectionRequest{IdempotencyKey: uuid.New().String(), StudentId: student,
		EpochId: epoch, WeekStart: week, Answers: []string{"Neu."}}, &epochsv1.SavePlanReflectionResponse{}); code != int(codes.InvalidArgument) || msg != "answers" {
		t.Errorf("the earlier form: %d %s", code, msg)
	}
	earlier(read())
	if n := h.text(`SELECT count(*)::text FROM notifications`); n != notices {
		t.Errorf("notifications: %s, want %s", n, notices)
	}
}
