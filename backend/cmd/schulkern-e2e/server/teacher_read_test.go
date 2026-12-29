//go:build e2e

package server

import (
	"bytes"
	"strings"
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-16.E8 (slice 2E.7, REQ-CUST-ACAD-008): a teacher who is neither the coach nor the teacher reads a student's plan, the
// participant list of a colleague's offering and the enrolment overview, and enrolls nobody in her name.
//
// @UJ-16.E8
func TestTeacherReads_readsEverythingAndEnrolsNobodyForAStudentOfAnotherCoach(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	karin := h.rpcAs(seed.Karin)
	lukas := h.rpcAs(seed.Lukas)

	// Lukas offers Holzwerkstatt II and Simon Hunziker Robotik-Labor (Tue W4, at most 8), both released for Epoch 2.
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	epoch := mine.Epochs[1].Id
	var modules epochsv1.ListAllModulesResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/ListAllModules", &epochsv1.ListAllModulesRequest{}, &modules)
	var holzModule string
	for _, m := range modules.Modules {
		if m.Title == "Holzwerkstatt II" {
			holzModule = m.Id
		}
	}
	if holzModule == "" {
		t.Fatal("no module Holzwerkstatt II")
	}
	var holz epochsv1.CreateOfferingResponse
	unary(t, lukas, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: holzModule,
		Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 4, LastWindow: 5, MaxParticipants: 12}}, &holz)
	unary(t, lukas, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: holz.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})

	var settings corev1.GetSchoolSettingsResponse
	unary(t, karin, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	var technik string
	for _, s := range settings.Settings.Subjects {
		if s.Name == "Technik" {
			technik = s.Id
		}
	}
	var robotModule epochsv1.CreateModuleResponse
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(),
		Fields: &epochsv1.ModuleFields{Title: "Robotik-Labor", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			WorkloadTenths: 10, Description: "Roboter bauen und programmieren."}}, &robotModule)
	var robot epochsv1.CreateOfferingResponse
	unary(t, karin, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: robotModule.Module.Id,
		TeacherId: h.userID(seed.Person{Email: "simon.hunziker@example.ch"}),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 4, LastWindow: 4, MaxParticipants: 8}}, &robot)
	unary(t, karin, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: robot.Offering.Id,
		OverrideReason: "test"}, &epochsv1.ReleaseOfferingResponse{})

	// Holzwerkstatt II takes agreement: Yara Sommer (coach Petra Lang) enrols and waits for a decision, also after the window closed.
	unary(t, karin, "/schulkern.epochs.v1.ModuleService/SetModuleRules", &epochsv1.SetModuleRulesRequest{IdempotencyKey: uuid.New().String(), ModuleId: holzModule,
		Rules: []*epochsv1.ModuleRule{{Kind: epochsv1.RuleKind_RULE_KIND_AGREEMENT}}}, &epochsv1.SetModuleRulesResponse{})
	yara := h.rpcAs(seed.Person{Email: "yara.sommer@example.ch", FirstName: "Yara", LastName: "Sommer", Roles: authz.RoleStudentOS})
	var waiting epochsv1.EnrolResponse
	unary(t, yara, planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: holz.Offering.Id,
		StudentNote: "habe zu Hause eine Werkbank"}, &waiting)
	if waiting.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("Yara's enrolment waits: %v", waiting.Enrolment)
	}
	h.setClock(zurich(2026, 10, 12, 9))
	yaraID := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Yara' AND last_name = 'Sommer'`)
	enrolments := func() int {
		return h.count(`SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE pl.student_id = $1::uuid`, yaraID)
	}
	before := enrolments()

	// He reads her plan, read-only.
	var week epochsv1.GetStudentWeekPlanResponse
	unary(t, lukas, "/schulkern.epochs.v1.TeacherService/GetStudentWeekPlan", &epochsv1.GetStudentWeekPlanRequest{StudentId: yaraID, EpochId: epoch}, &week)
	if v := week.Plan.View; !v.ReadOnly || v.Name != "Yara Sommer" || len(v.Plan.GetEnrolments()) != 1 {
		t.Errorf("her plan, read-only with her one enrolment: %v", week.Plan)
	}

	// The participant list of Robotik-Labor, which he does not teach, as CSV and as PDF.
	var csv epochsv1.ExportParticipantsResponse
	unary(t, lukas, "/schulkern.epochs.v1.ExportService/ExportParticipants", &epochsv1.ExportParticipantsRequest{OfferingId: robot.Offering.Id,
		Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}, &csv)
	first, _, _ := strings.Cut(strings.TrimPrefix(string(csv.File.Data), "\xef\xbb\xbf"), "\n")
	if want := "external_id,name,class,coach,module_code,status,trial"; strings.TrimSpace(first) != want || csv.File.Rows != 0 {
		t.Errorf("CSV header %q, want %q (%d rows)", first, want, csv.File.Rows)
	}
	var pdf epochsv1.ExportParticipantsResponse
	unary(t, lukas, "/schulkern.epochs.v1.ExportService/ExportParticipants", &epochsv1.ExportParticipantsRequest{OfferingId: robot.Offering.Id,
		Format: epochsv1.ExportFormat_EXPORT_FORMAT_PDF}, &pdf)
	if !bytes.HasPrefix(pdf.File.Data, []byte("%PDF")) {
		t.Errorf("PDF starts with %q", pdf.File.Data[:min(8, len(pdf.File.Data))])
	}

	// The enrolment overview of Epoch 2, read-only.
	var overview epochsv1.GetEnrolmentOverviewResponse
	unary(t, lukas, "/schulkern.epochs.v1.EnrolmentAdminService/GetEnrolmentOverview", &epochsv1.GetEnrolmentOverviewRequest{EpochId: epoch}, &overview)
	if !overview.ReadOnly {
		t.Error("the overview is not read-only for a teacher")
	}

	// Enrolling Yara in Robotik-Labor in her name is refused, and nothing is saved.
	code, msg := lukas.Unary(planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), StudentId: yaraID,
		OfferingId: robot.Offering.Id}, &epochsv1.EnrolResponse{})
	if code != codePermissionDenied {
		t.Errorf("Enrol for Yara: %d %s, want PERMISSION_DENIED", code, msg)
	}
	if after := enrolments(); after != before {
		t.Errorf("Yara has %d enrolments, had %d", after, before)
	}

	// Her waiting enrolment in his Holzwerkstatt II stays on his list, with her note.
	var list epochsv1.ListPendingEnrolmentsResponse
	unary(t, lukas, planService+"ListPendingEnrolments", &epochsv1.ListPendingEnrolmentsRequest{}, &list)
	if len(list.Items) != 1 || list.Items[0].EnrolmentId != waiting.Enrolment.Id || list.Items[0].StudentName != "Yara Sommer" {
		t.Errorf("his pending list: %v", &list)
	}
}
