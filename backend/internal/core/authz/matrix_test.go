package authz_test

import (
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	// Every generated package registers its services; a new package is added here, and
	// TestMatrix_seesEveryProtoFile fails until it is.
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/care/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// Every .proto file under proto/ is registered by an import above, so no service escapes the matrix.
func TestMatrix_seesEveryProtoFile(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "proto")
	found := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".proto") {
			return err
		}
		found++
		rel, _ := filepath.Rel(root, path)
		if _, err := protoregistry.GlobalFiles.FindFileByPath(filepath.ToSlash(rel)); err != nil {
			t.Errorf("%s is not registered: add a blank import of its generated package to matrix_test.go", rel)
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatalf("no .proto file found under %s: %v", root, err)
	}
}

// everyone is the row of an RPC every signed-in person may call: one column per persona of the seed
// (one per role since slice K10, the demo profiles) and nobody.
var everyone = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": true, "UP-06": true,
	"UP-07": true, "UP-08": true, "UP-09": true, "UP-10": true, "UP-12": true,
}

// Who reads, lists, makes and ticks off week plans, and who adds a task of her own.
var (
	weekPlanRead  = map[string]bool{"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false, "UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false}
	weekPlanList  = map[string]bool{"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false, "UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false}
	weekPlanWrite = map[string]bool{"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false, "UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false}
	weekPlanTick  = map[string]bool{"nobody": false, "UP-01": false, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false, "UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false}
	weekPlanOwn   = map[string]bool{"nobody": false, "UP-01": false, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false, "UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false}
)

// The authorization matrix (REQ-TECH-QA-008, AGENTS.md §6.7): every RPC × persona, with the
// expected decision, from PROFILES §3 by way of PROTO-CONTRACTS §5. An RPC of the generated code
// without a row fails, and so does a row or a rule for an RPC that does not exist.
//
// The columns are the personas of the seed and "nobody" (no session). The relationship facts
// (authz.Relations, slice 1A.1) decide inside a service; no RPC row depends on them yet.
var matrix = map[string]map[string]bool{
	// Own account and notifications: every signed-in person.
	"/schulkern.core.v1.SessionService/WhoAmI": everyone,
	// The live stream of the own scopes: every signed-in person.
	"/schulkern.events.v1.EventService/Subscribe": everyone,
	// Feedback on the test instance: ◐ own for every role.
	"/schulkern.core.v1.FeedbackService/Send":     everyone,
	"/schulkern.core.v1.FeedbackService/ListMine": everyone,
	// People list, manual entry, local corrections, coach assignment, invitation waves: ✓ secretary
	// and school admin, – everyone else.
	"/schulkern.core.v1.MasterDataService/GetDashboard":      office,
	"/schulkern.core.v1.MasterDataService/ListPeople":        office,
	"/schulkern.core.v1.MasterDataService/GetPerson":         personReaders, // a teacher reads a student only (slice 2D.16)
	"/schulkern.core.v1.MasterDataService/ListClasses":       office,
	"/schulkern.core.v1.MasterDataService/GetCoaching":       office,
	"/schulkern.core.v1.MasterDataService/MoveCoachees":      office,
	"/schulkern.core.v1.MasterDataService/UndoCoachMove":     office,      // slice 9B.7, UJ-17.E129
	"/schulkern.core.v1.MasterDataService/SaveCoachSettings": schoolAdmin, // UJ-17.E128
	"/schulkern.core.v1.MasterDataService/SetCoachRole":      schoolAdmin,
	// A coach's deputy (slice 2D.19): the secretary and the school admin; coach, teacher, student and guardian are refused.
	"/schulkern.core.v1.MasterDataService/SetCoachDeputy":    personReaders,
	"/schulkern.core.v1.MasterDataService/RemoveCoachDeputy": personReaders,
	"/schulkern.core.v1.MasterDataService/GetOwnDeputies":    personReaders,
	"/schulkern.core.v1.MasterDataService/SaveClass":         schoolAdmin,
	"/schulkern.core.v1.MasterDataService/ArchiveClass":      schoolAdmin,
	"/schulkern.core.v1.MasterDataService/RestoreClass":      schoolAdmin,
	"/schulkern.core.v1.MasterDataService/CreateStudent":     office,
	// Roles, staff lifecycle, guardian links and flags, account locks: ✓ school admin; the
	// secretary's ◐ (contact changes) does not cover adding staff with roles.
	"/schulkern.core.v1.MasterDataService/CreateStaff": schoolAdmin,
	// Local corrections (slice 1A.2): the office.
	"/schulkern.core.v1.MasterDataService/UpdateStudent":    office,
	"/schulkern.core.v1.MasterDataService/RemoveCorrection": office,
	// The real grade and class (UJ-17.E145): UP-09 and UP-12; UP-04, her coach, UP-01 and she herself are refused.
	"/schulkern.core.v1.MasterDataService/SetStudentClass": office,
	// Guardian links and flags, account locks (slice 1A.2): the school admin.
	"/schulkern.core.v1.MasterDataService/LinkGuardian":         schoolAdmin,
	"/schulkern.core.v1.MasterDataService/SetGuardianFlags":     schoolAdmin,
	"/schulkern.core.v1.MasterDataService/UnlinkGuardian":       schoolAdmin,
	"/schulkern.core.v1.MasterDataService/LockAccount":          schoolAdmin,
	"/schulkern.core.v1.MasterDataService/UnlockAccount":        schoolAdmin,
	"/schulkern.core.v1.MasterDataService/GetGuardianDefaults":  schoolAdmin,
	"/schulkern.core.v1.MasterDataService/SaveGuardianDefaults": schoolAdmin,
	// The pickup restrictions (slice 9B.2; UJ-10.S3, E50): the secretary reads, the school admin records; the list of who may collect a
	// child is for the care staff and the office; the contract to check for finance and the school admin.
	"/schulkern.core.v1.PickupService/ListPickupRestrictions":      office,
	"/schulkern.core.v1.PickupService/SavePickupRestriction":       schoolAdmin,
	"/schulkern.core.v1.PickupService/EndPickupRestriction":        schoolAdmin,
	"/schulkern.core.v1.PickupService/FindPickupPersons":           schoolAdmin,
	"/schulkern.core.v1.PickupService/GetPickupList":               pickupReaders,
	"/schulkern.core.v1.FamilyChangeService/ListFamilyChanges":     familyChecks,
	"/schulkern.core.v1.FamilyChangeService/CompleteContractCheck": familyChecks,
	// Roles (slice 1A.3): the school admin; the secretary is denied (UJ-17.E6).
	"/schulkern.core.v1.MasterDataService/SetRoles": office,
	// A staff member's recovery (slice 5C.2; UJ-11.E41): the secretary and the school admin open it, the school admin alone
	// approves or declines; a teacher (UP-04) and a guardian (UP-01) are refused.
	"/schulkern.core.v1.StaffService/GetStaffStanding":      office,
	"/schulkern.core.v1.StaffService/OpenStaffRecovery":     office,
	"/schulkern.core.v1.StaffService/PreviewStaffExit":      schoolAdmin,
	"/schulkern.core.v1.StaffService/PlanStaffExit":         schoolAdmin,
	"/schulkern.core.v1.StaffService/LiftStaffExit":         schoolAdmin,
	"/schulkern.core.v1.StaffService/CompleteStaffHandover": schoolAdmin,
	"/schulkern.core.v1.StaffService/WithdrawStaffRecovery": office,
	"/schulkern.core.v1.StaffService/ApproveStaffRecovery":  schoolAdmin,
	"/schulkern.core.v1.StaffService/DeclineStaffRecovery":  schoolAdmin,
	// Roster import/sync, exports, pupil lists (slice 1A.4): ✓ secretary and school admin.
	"/schulkern.core.v1.AdapterService/DryRunRoster": office,
	"/schulkern.core.v1.AdapterService/ApplyRoster":  office,
	"/schulkern.core.v1.AdapterService/GetSyncRun":   office,
	// Invitations (slice 1A.6): the row "invitation waves", ✓ secretary and school admin.
	"/schulkern.core.v1.MasterDataService/InvitePeople": office,
	// Invitation waves (slice 1A.7): the same row (UJ-17.S14–S16, E11).
	"/schulkern.core.v1.MasterDataService/GetInvitations":    office,
	"/schulkern.core.v1.MasterDataService/ResendInvitations": office,
	"/schulkern.core.v1.MasterDataService/CorrectEmail":      office,
	// A family's address and phone numbers, the class list (slice 1A.10): the office; teachers and
	// guardians have no export (UJ-17.E7).
	"/schulkern.core.v1.MasterDataService/UpdateGuardianContact": office,
	"/schulkern.core.v1.MasterDataService/ExportClassList":       office,
	// A student's level by hand (slice 2D.15): UP-04 (own coachees with epochs on, the service decides) and UP-09; the
	// secretary, other roles, students and guardians are denied.
	"/schulkern.core.v1.MasterDataService/SetStudentLevel": moduleWriters,
	// A guardian's own children (start page): every signed-in person, the own links only.
	"/schulkern.core.v1.FamilyService/ListMyChildren": everyone,
	// The telephone list (slice 9B.5; UJ-17.E122), "Telephone list and class list": R UP-04, UP-09 and UP-12; a guardian, a student, the
	// kitchen, bus, care, finance and the DPO nothing. "Roles of the contact persons": UP-09 and UP-12. Who sees which children: UP-09.
	"/schulkern.core.v1.ContactListService/GetPhoneList":            personReaders,
	"/schulkern.core.v1.ContactListService/SetListScope":            everyone, // whoever may read the list: lists.ScopeLists
	"/schulkern.core.v1.ContactListService/ExportPhoneList":         personReaders,
	"/schulkern.core.v1.ContactListService/GetClassList":            personReaders, // slice 9B.6, UJ-17.E127
	"/schulkern.core.v1.ContactListService/ExportClassListPdf":      personReaders,
	"/schulkern.core.v1.ContactListService/GetCoachList":            yearReportListers, // teachers, care, office: slice 9B.7, UJ-17.E129
	"/schulkern.core.v1.ContactListService/ExportCoachListPdf":      yearReportListers,
	"/schulkern.core.v1.ContactListService/GetContactPersons":       office,
	"/schulkern.core.v1.ContactListService/SetGuardianRole":         office,
	"/schulkern.core.v1.ContactListService/GetRoleHolders":          office,
	"/schulkern.core.v1.ContactListService/ClearContactRole":        office,
	"/schulkern.core.v1.ContactListService/GetContactRoles":         office,
	"/schulkern.core.v1.ContactListService/SaveContactRoles":        office,
	"/schulkern.core.v1.ContactListService/SaveContactListSettings": schoolAdmin,
	// Whom the school calls (slice 6A.1), "Emergency card": ◐ own children for UP-01, who alone keeps the list, ◐ own for UP-03, ◐ class
	// teacher and coach UP-04, UP-09 and UP-12 read. The service decides about the student (contacts/service_test.go).
	"/schulkern.core.v1.EmergencyContactService/ListEmergencyContacts":  offeringReaders,
	"/schulkern.core.v1.EmergencyContactService/SaveEmergencyContact":   guardianOnly,
	"/schulkern.core.v1.EmergencyContactService/MoveEmergencyContact":   guardianOnly,
	"/schulkern.core.v1.EmergencyContactService/RemoveEmergencyContact": guardianOnly,
	// The health data (slice 6A.1), "Full health profile" and "Emergency card": ◐ UP-01 and UP-03 their own, ◐ UP-04 the card and the note of
	// her class and coachees, ◐ UP-09 a single case; UP-05, UP-06, UP-07, UP-08, UP-10 and UP-12 nothing (UJ-06.E20). "Diet/allergen tags"
	// on the student's page: ◐ UP-04, ✓ UP-09 and UP-12. "Close the to-do …": UP-09 alone. "Health-data access log": UP-10 alone, UP-09
	// denied. Who may what for which student: domain/health.
	"/schulkern.health.v1.HealthService/GetHealthProfile":             familyOnly,
	"/schulkern.health.v1.HealthService/GiveHealthConsent":            familyOnly,
	"/schulkern.health.v1.HealthService/RevokeHealthConsent":          familyOnly,
	"/schulkern.health.v1.HealthService/AskForHealthConsent":          familyOnly,
	"/schulkern.health.v1.HealthService/SaveHealthData":               familyOnly,
	"/schulkern.health.v1.HealthService/GetHealthSummary":             personReaders,
	"/schulkern.health.v1.HealthService/ListEmergencyCards":           teacherOnly,
	"/schulkern.health.v1.HealthService/OpenEmergencyCard":            teacherOnly,
	"/schulkern.health.v1.HealthService/ListStudentsInEmergency":      teacherOnly,
	"/schulkern.health.v1.HealthService/OpenEmergencyCardInEmergency": teacherOnly,
	"/schulkern.health.v1.HealthService/ReadParentsNote":              teacherOnly,
	"/schulkern.health.v1.HealthService/ReadHealthInSingleCase":       schoolAdmin,
	"/schulkern.health.v1.HealthService/ListSafetyFlags":              schoolAdmin,
	"/schulkern.health.v1.HealthService/CloseSafetyFlag":              schoolAdmin,
	// The important information and the emergency list (slice 9B.16; UJ-06.E80).
	"/schulkern.health.v1.EmergencyListService/GetImportantInfo":          importantReaders,
	"/schulkern.health.v1.EmergencyListService/SaveImportantInfo":         personReaders,
	"/schulkern.health.v1.EmergencyListService/ReportImportantInfo":       guardianOnly,
	"/schulkern.health.v1.EmergencyListService/SetEmergencyListConsent":   guardianOnly,
	"/schulkern.health.v1.EmergencyListService/DecideImportantInfoReport": office,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyListTasks":     office,
	"/schulkern.health.v1.EmergencyListService/TakeDownEmergencyList":     office,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyList":          listReaders,
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList":        listReaders,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyListSettings":  schoolAdmin,
	"/schulkern.health.v1.EmergencyListService/SaveEmergencyListSettings": schoolAdmin,
	// The form of the families (slice 9B.18; UJ-17.E160).
	"/schulkern.core.v1.PermissionService/GetPermissionSettings":  schoolAdmin,
	"/schulkern.core.v1.PermissionService/SavePermissionTopic":    schoolAdmin,
	"/schulkern.core.v1.PermissionService/RemovePermissionTopic":  schoolAdmin,
	"/schulkern.core.v1.PermissionService/SavePermissionRules":    schoolAdmin,
	"/schulkern.core.v1.PermissionService/ListPermissions":        permissionAnswerers,
	"/schulkern.core.v1.PermissionService/AnswerPermission":       permissionAnswerers,
	"/schulkern.core.v1.PermissionService/ListAllowed":            yearReportListers,
	"/schulkern.core.v1.PermissionService/TakeOverPermissions":    office,
	"/schulkern.core.v1.PermissionService/ExportAllowed":          yearReportListers,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormSettings":  schoolAdmin,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormLevel":    schoolAdmin,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormBlock":    schoolAdmin,
	"/schulkern.core.v1.FamilyFormService/RemoveFamilyFormBlock":  schoolAdmin,
	"/schulkern.core.v1.FamilyFormService/ListFamilyForms":        guardianOnly,
	"/schulkern.core.v1.FamilyFormService/GetFamilyForm":          formFillers,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormAnswer":   formFillers,
	"/schulkern.core.v1.FamilyFormService/ConfirmFamilyForm":      formFillers,
	"/schulkern.core.v1.FamilyFormService/PrintFamilyForm":        formFillers,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormCheck":     office,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormCheck":    schoolAdmin,
	"/schulkern.core.v1.FamilyFormService/RemindFamilyForms":      office,
	"/schulkern.core.v1.FamilyFormService/ListFamilyFormChanges":  office,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormChanges":   office,
	"/schulkern.core.v1.FamilyFormService/DecideFamilyFormChange": office,
	"/schulkern.core.v1.FamilyFormService/GetChildData":           personReaders,
	// The diagnoses of the children (slice 9B.17; UJ-06.E83).
	"/schulkern.core.v1.ChildListService/ListChildLists":  yearReportListers,
	"/schulkern.core.v1.ChildListService/ReadChildList":   yearReportListers,
	"/schulkern.core.v1.ChildListService/SaveChildList":   yearReportListers,
	"/schulkern.core.v1.ChildListService/DeleteChildList": yearReportListers,
	"/schulkern.core.v1.ChildListService/PrintChildList":  yearReportListers,
	"/schulkern.core.v1.ChildListService/ShareChildList":  yearReportListers,
	"/schulkern.core.v1.ChildListService/FillChildList":   yearReportListers,

	"/schulkern.comm.v1.ListRequestService/GetListRequest":      yearReportListers,
	"/schulkern.comm.v1.ListRequestService/SendListRequest":     moduleReaders,
	"/schulkern.comm.v1.ListRequestService/ExtendListRequest":   moduleReaders,
	"/schulkern.comm.v1.ListRequestService/ChangeListRequest":   moduleReaders,
	"/schulkern.comm.v1.ListRequestService/GetListQuestions":    guardians,
	"/schulkern.comm.v1.ListRequestService/AnswerListQuestions": guardians,
	"/schulkern.core.v1.LetterService/GetLetterSettings":        schoolAdmin,
	"/schulkern.core.v1.LetterService/SaveLetterTemplate":       schoolAdmin,
	"/schulkern.core.v1.LetterService/RemoveLetterTemplate":     schoolAdmin,
	"/schulkern.core.v1.LetterService/SaveLetterRules":          schoolAdmin,
	"/schulkern.core.v1.LetterService/GetOwnSignature":          ownSigners,
	"/schulkern.core.v1.LetterService/SaveOwnSignature":         ownSigners,
	"/schulkern.core.v1.LetterService/ListTrialChildren":        office,
	"/schulkern.core.v1.LetterService/SaveTrialChild":           office,
	"/schulkern.core.v1.LetterService/RemoveTrialChild":         office,
	"/schulkern.core.v1.LetterService/GetLetterDraft":           office,
	"/schulkern.core.v1.LetterService/WriteLetter":              office,
	"/schulkern.core.v1.LetterService/ListLetters":              office,
	"/schulkern.core.v1.LetterService/SendLetter":               office,
	"/schulkern.core.v1.LetterService/RemoveLetter":             office,
	"/schulkern.core.v1.LetterService/OpenLetter":               consentReaders,
	"/schulkern.core.v1.LetterService/ListMyLetters":            guardians,
	"/schulkern.core.v1.CommuneService/ListCommunes":            office,
	"/schulkern.core.v1.CommuneService/SaveCommune":             office,
	"/schulkern.core.v1.CommuneService/RemoveCommune":           office,
	"/schulkern.core.v1.CommuneService/SaveCommuneRules":        schoolAdmin,
	"/schulkern.core.v1.CommuneService/GetStudentCommune":       office,
	"/schulkern.core.v1.CommuneService/SetStudentCommune":       office,
	"/schulkern.core.v1.CommuneService/ListConfirmations":       office,
	"/schulkern.core.v1.CommuneService/FinishConfirmations":     office,
	"/schulkern.core.v1.CommuneService/MarkConfirmationsSent":   office,
	"/schulkern.core.v1.CommuneService/SettleConfirmation":      office,
	"/schulkern.core.v1.CommuneService/OpenConfirmations":       office,
	"/schulkern.core.v1.DocumentService/GetDocumentSettings":    schoolAdmin,
	"/schulkern.core.v1.DocumentService/SaveDocumentKind":       schoolAdmin,
	"/schulkern.core.v1.DocumentService/RemoveDocumentKind":     schoolAdmin,
	"/schulkern.core.v1.DocumentService/ListDocumentStates":     office,
	"/schulkern.core.v1.DocumentService/ExportDocumentStates":   office,
	"/schulkern.core.v1.DocumentService/SendDocumentLetter":     office,
	"/schulkern.core.v1.DocumentService/GetDocuments":           guardianOrStaff,
	"/schulkern.core.v1.DocumentService/ListMyDocuments":        guardianOrStaff,
	"/schulkern.core.v1.DocumentService/OpenDocument":           guardianOrStaff,
	"/schulkern.core.v1.DocumentService/OpenDocumentLetter":     guardianOrStaff,
	"/schulkern.core.v1.DocumentService/CheckDocument":          office,
	"/schulkern.core.v1.DocumentService/ReturnDocument":         office,
	"/schulkern.core.v1.DocumentService/DeleteDocument":         guardianOrStaff,
	"/schulkern.core.v1.DocumentService/SettleDeletedDocument":  schoolAdmin,
	"/schulkern.core.v1.DocumentService/CorrectDocument":        schoolAdmin,
	"/schulkern.core.v1.DocumentService/SetDocumentMark":        office,

	"/schulkern.health.v1.DiagnosisService/GetDiagnosis":            diagnosisReaders,
	"/schulkern.health.v1.DiagnosisService/SaveDiagnosis":           office,
	"/schulkern.health.v1.DiagnosisService/SetDiagnosisConsent":     guardianOnly,
	"/schulkern.health.v1.DiagnosisService/CheckDiagnosisDocument":  office,
	"/schulkern.health.v1.DiagnosisService/DeleteDiagnosisDocument": diagnosisSenders,
	"/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument":   personReaders,
	"/schulkern.health.v1.DiagnosisService/ListDiagnoses":           listReaders,
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":          schoolAdmin,
	"/schulkern.health.v1.DiagnosisService/GetDiagnosisSettings":    schoolAdmin,
	"/schulkern.health.v1.DiagnosisService/SaveDiagnosisSettings":   schoolAdmin,
	"/schulkern.health.v1.HealthAccessLogService/ListHealthAccess":  dpoOnly,
	"/schulkern.health.v1.HealthAccessLogService/CheckAccessLog":    dpoOnly,
	// The dates of the school year: R everyone, which of them the service decides; ✓ UP-09 alone; the letters: UP-09, UP-12.
	"/schulkern.core.v1.SchoolDatesService/ListSchoolDates":     everyone,
	"/schulkern.core.v1.SchoolDatesService/SaveSchoolDate":      schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/ChangeDateTeam":      staffOnly,
	"/schulkern.core.v1.YearPartService/GetYearPart":            staffOnly,
	"/schulkern.core.v1.YearPartService/ConfirmYearPart":        staffOnly,
	"/schulkern.core.v1.YearPartService/AddYearPartFeedback":    staffOnly,
	"/schulkern.core.v1.YearPartService/SaveYearPart":           schoolAdmin,
	"/schulkern.core.v1.YearPartService/WithdrawYearPart":       schoolAdmin,
	"/schulkern.core.v1.YearPartService/SendYearPartNews":       schoolAdmin,
	"/schulkern.core.v1.YearPartService/SettleYearPartFeedback": schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/RemoveSchoolDate":    schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/CopySchoolDates":     schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/ReleaseSchoolDates":  schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/SaveDateKind":        schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/RemoveDateKind":      schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/SaveStaffPlaces":     schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/GetStaffPlaces":      office,
	"/schulkern.core.v1.SchoolDatesService/ListDateLetters":     office,
	"/schulkern.core.v1.SchoolDatesService/SetDateLetter":       office,
	"/schulkern.core.v1.SchoolDatesService/GetDateLetter":       office,
	"/schulkern.core.v1.SchoolDatesService/ExportDateLetterPdf": office,
	"/schulkern.core.v1.SchoolDatesService/SaveDateLetterText":  schoolAdmin,
	"/schulkern.core.v1.SchoolDatesService/PreviewHolidayFile":  office,
	"/schulkern.core.v1.SchoolDatesService/ImportHolidayFile":   office,
	// The children's logins for external services (feature logins): ◐ UP-01 her children, ◐ UP-03 her own, ◐ UP-04 whom she teaches in the
	// running epoch and her coachees, ✓ UP-09 and UP-12; UP-05 to UP-08 and UP-10 nothing. Changing them: ◐ UP-04 her coachees, ✓ UP-09 and
	// UP-12. The services: UP-09 alone; the log: UP-09 and UP-10. Who may open whose: domain/logins.
	"/schulkern.logins.v1.LoginsService/ListLogins":                offeringReaders,
	"/schulkern.logins.v1.LoginsService/GetStudentLogins":          offeringReaders,
	"/schulkern.logins.v1.LoginsService/RevealLogin":               offeringReaders,
	"/schulkern.logins.v1.LoginsService/PrintLogins":               offeringReaders,
	"/schulkern.logins.v1.LoginsService/GetLoginEntry":             personReaders,
	"/schulkern.logins.v1.LoginsService/SaveLogins":                personReaders,
	"/schulkern.logins.v1.LoginsService/SetLoginScope":             personReaders,
	"/schulkern.logins.v1.LoginServicesService/ListLoginServices":  schoolAdmin,
	"/schulkern.logins.v1.LoginServicesService/SaveLoginService":   schoolAdmin,
	"/schulkern.logins.v1.LoginServicesService/DeleteLoginService": schoolAdmin,
	"/schulkern.logins.v1.LoginServicesService/SaveLoginSettings":  schoolAdmin,
	"/schulkern.logins.v1.LoginServicesService/ListLoginLog":       auditReaders,
	// The week plans (issue #518; UJ-16.E100).
	"/schulkern.weekplans.v1.WeekPlanService/ListWeekPlans":                 weekPlanList,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanChoice":            weekPlanList,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlans":                  weekPlanRead,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlanStart":              weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlan":                  weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/ReleaseWeekPlan":               weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/DeleteWeekPlan":                weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/AddTaskToWeekPlans":            weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/TickWeekPlanTask":              weekPlanTick,
	"/schulkern.weekplans.v1.WeekPlanService/SaveOwnWeekPlanTask":           weekPlanOwn,
	"/schulkern.weekplans.v1.WeekPlanService/RemoveOwnWeekPlanTask":         weekPlanTick,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanReflection":        weekPlanTick,
	"/schulkern.weekplans.v1.WeekPlanService/HideWeekPlanReflection":        weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/ListWeekPlanLevels":    schoolAdmin,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanLevel":     schoolAdmin,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanCell":              weekPlanTick,
	"/schulkern.weekplans.v1.WeekPlanService/AddWeekPlanPicture":            weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/ListWeekPlanPictures":          weekPlanWrite,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlanPicture":            weekPlanRead,
	"/schulkern.weekplans.v1.WeekPlanService/PrintWeekPlans":                weekPlanRead,
	"/schulkern.weekplans.v1.WeekPlanService/ExportWeekPlans":               weekPlanRead,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/GetWeekPlanSettings":   schoolAdmin,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanSettings":  schoolAdmin,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/RemoveWeekPlanPicture": schoolAdmin,
	// Own account: the own appearance and language, for every signed-in person.
	"/schulkern.account.v1.DeviceService/ListDevices":    deviceAdmins,
	"/schulkern.account.v1.DeviceService/PairDevice":     deviceAdmins,
	"/schulkern.account.v1.DeviceService/RevokeDevice":   deviceAdmins,
	"/schulkern.account.v1.DeviceService/SetDeviceDays":  deviceAdmins,
	"/schulkern.account.v1.AccountService/SetAppearance": everyone,
	// Own account and notifications: the notification list (slice 1A.9), every signed-in person,
	// her own entries only (the service refuses another person's: UJ-11.E15).
	"/schulkern.account.v1.AccountService/ListNotifications":     everyone,
	"/schulkern.account.v1.AccountService/MarkNotificationsRead": everyone,
	// The own choice how a topic is mailed (slice 2E.3): every signed-in person, the own one only (account/notifications_choice_test.go).
	"/schulkern.account.v1.AccountService/GetNotificationPreferences": everyone,
	"/schulkern.account.v1.AccountService/SetNotificationPreference":  everyone,
	"/schulkern.account.v1.AccountService/GetSignInMethods":           everyone,
	// The pushes to the device of the own session (slice 8A.5), every signed-in person (account/push_test.go).
	"/schulkern.account.v1.AccountService/GetPush":   everyone,
	"/schulkern.account.v1.AccountService/SetPush":   everyone,
	"/schulkern.account.v1.AccountService/RenewPush": everyone,
	// Own account: devices and sessions (slice 1C.3), every signed-in person, her own sessions only
	// (another person's session answers NOT_FOUND: account_test.go).
	"/schulkern.account.v1.AccountService/ListSessions":   everyone,
	"/schulkern.account.v1.AccountService/EndSession":     everyone,
	"/schulkern.account.v1.AccountService/EndAllSessions": everyone,
	// Own passkeys (slice 5C.1): every signed-in person, her own (another person's answers NOT_FOUND).
	"/schulkern.account.v1.AccountService/RemovePasskey": everyone,
	// Own API keys (slice 1D.20): every signed-in person, her own keys (the school's setting decides in the service).
	"/schulkern.account.v1.AccountService/CreateApiKey": everyone,
	"/schulkern.account.v1.AccountService/ListApiKeys":  everyone,
	"/schulkern.account.v1.AccountService/RevokeApiKey": everyone,
	// The own calendar file and links (slice 2E.2): every signed-in person; which kinds she has is decided in the service from her
	// relations (calendar_test.go, the deny rows per persona).
	"/schulkern.account.v1.CalendarService/ListCalendarFeeds":  everyone,
	"/schulkern.account.v1.CalendarService/ExportCalendar":     everyone,
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed": everyone,
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":  everyone,
	// The calendars of other people (slice 5A.4), the row "Calendar links of other people": ✓ secretary and school admin, – everyone else.
	"/schulkern.core.v1.OfficeCalendarService/ListPersonCalendars":      office,
	"/schulkern.core.v1.OfficeCalendarService/ExportPersonCalendar":     office,
	"/schulkern.core.v1.OfficeCalendarService/CreatePersonCalendarFeed": office,
	"/schulkern.core.v1.OfficeCalendarService/RenewPersonCalendarFeed":  office,
	// API access of the school and every key of the school (slice 1D.20): ✓ school admin, – everyone else.
	"/schulkern.core.v1.GovernanceService/ListSchoolApiKeys":  schoolAdmin,
	"/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey": schoolAdmin,
	// School settings: the reads are data the UI needs, for every signed-in role (PROTO-CONTRACTS
	// §5); saving is the row "School settings, rooms, subjects, time windows, epochs of the year":
	// ✓ school admin, – everyone else.
	"/schulkern.core.v1.SettingsService/GetSchoolSettings":  everyone,
	"/schulkern.core.v1.SettingsService/SaveSchoolSettings": schoolAdmin,
	"/schulkern.core.v1.SettingsService/SaveTimeWindows":    schoolAdmin,
	"/schulkern.core.v1.SettingsService/SaveTimeGrid":       schoolAdmin,
	"/schulkern.core.v1.SettingsService/DeleteTimeGrid":     schoolAdmin,
	// The subject colours (slice 2A.11): ✓ school admin, – everyone else.
	"/schulkern.core.v1.SettingsService/SetSubjectColour": schoolAdmin,
	// The school theme (slice 5A.1): everyone reads it like the settings; the row "School theme": ✓ school admin, – everyone else.
	"/schulkern.core.v1.SettingsService/GetTheme": everyone,
	"/schulkern.core.v1.SettingsService/SetTheme": schoolAdmin,
	// Administrative audit trail (slice 1B.3): R school admin and DPO, – everyone else.
	"/schulkern.core.v1.GovernanceService/ListAuditEntries": auditReaders,
	// The epochs of the year (slice 2A.1): the row "School settings, rooms, subjects, time windows,
	// epochs of the year": ✓ school admin, – everyone else (the secretary too).
	"/schulkern.epochs.v1.CatalogService/ListEpochs":             moduleReaders,
	"/schulkern.epochs.v1.CatalogService/SaveEpoch":              moduleReaders,
	"/schulkern.epochs.v1.CatalogService/SetYearPlanningDate":    schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/ListLevelWorkloadBands": schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/SaveLevelWorkloadBands": schoolAdmin,
	// The next school year (slice 11A.2a), "School year in preparation: read": the office; for everybody else there is none.
	"/schulkern.core.v1.SchoolYearService/GetYearPreparation":   office,
	"/schulkern.core.v1.SchoolYearService/ListYearStudents":     office,
	"/schulkern.core.v1.SchoolYearService/SaveYearStudents":     office,
	"/schulkern.core.v1.SchoolYearService/SetYearClassMove":     office,
	"/schulkern.core.v1.SchoolYearService/AddYearStudent":       office,
	"/schulkern.core.v1.SchoolYearService/SaveYearClass":        office,
	"/schulkern.core.v1.SchoolYearService/RemoveYearClass":      office,
	"/schulkern.core.v1.SchoolYearService/GetYearSettings":      schoolAdmin,
	"/schulkern.core.v1.SchoolYearService/SaveYearSettings":     schoolAdmin,
	"/schulkern.core.v1.SchoolYearService/PreviewYearReset":     schoolAdmin,
	"/schulkern.core.v1.SchoolYearService/ResetYearPreparation": schoolAdmin,
	"/schulkern.core.v1.SchoolYearService/RemoveSchoolYear":     schoolAdmin,
	// Chore lists (slice 1D.1, 1D.15): R own children, R own, R every class (every teacher, ADR-27), R secretary, ✓ school admin; the
	// changes: ◐ own class (the class teacher; the service refuses another class, UJ-19.E1) and ✓
	// school admin.
	"/schulkern.core.v1.ChoreService/ListChoreClasses": choreReaders,
	"/schulkern.core.v1.ChoreService/GetClassChores":   choreReaders,
	"/schulkern.core.v1.ChoreService/ListFamilyChores": choreReaders,
	"/schulkern.core.v1.ChoreService/ExportChoreGrid":  choreReaders,
	"/schulkern.core.v1.ChoreService/AddChore":         choreWriters,
	"/schulkern.core.v1.ChoreService/AssignChore":      choreWriters,
	"/schulkern.core.v1.ChoreService/SetChoreCheck":    choreWriters,
	"/schulkern.core.v1.ChoreService/RemoveChore":      choreWriters,
	// The lists by the epoch and the day (REQ-CUST-OPS-041, -042): the staff that reads chore lists; their rules the school admin alone.
	"/schulkern.core.v1.ChoreService/GetChorePlan":          yearReportListers,
	"/schulkern.core.v1.ChoreService/ChangeChore":           choreWriters,
	"/schulkern.core.v1.ChoreService/RemoveChoreAssignment": choreWriters,
	"/schulkern.core.v1.ChoreService/MarkChore":             choreWriters,
	"/schulkern.core.v1.ChoreService/WaiveChore":            choreWriters,
	"/schulkern.core.v1.ChoreService/ListChoreRules":        schoolAdmin,
	"/schulkern.core.v1.ChoreService/SaveChoreRules":        schoolAdmin,
	// Announced visits (slice 7B.8): ✓ teacher, care staff, secretary and school admin; their kinds the school admin alone.
	"/schulkern.core.v1.VisitService/ListVisits":        yearReportListers,
	"/schulkern.core.v1.VisitService/SaveVisit":         yearReportListers,
	"/schulkern.core.v1.VisitService/CancelVisit":       yearReportListers,
	"/schulkern.core.v1.VisitService/SaveVisitSettings": schoolAdmin,
	// Attendance list (slice 7B.3): R teacher, care staff, secretary and school admin.
	"/schulkern.safety.v1.AttendanceService/GetAttendance":        yearReportListers,
	"/schulkern.safety.v1.AttendanceService/ExportAttendanceWeek": yearReportListers,
	// Check-in of a half-day and the overview (slices 7A.1 to 7A.3).
	"/schulkern.safety.v1.RollCallService/GetRollCalls":             yearReportListers,
	"/schulkern.safety.v1.RollCallService/MarkRollCall":             yearReportListers,
	"/schulkern.safety.v1.RollCallService/FinishRollCall":           yearReportListers,
	"/schulkern.safety.v1.RollCallService/GetRollCallChild":         yearReportListers,
	"/schulkern.safety.v1.RollCallService/GetRollCallSettings":      schoolAdmin,
	"/schulkern.safety.v1.RollCallService/SaveRollCallSettings":     schoolAdmin,
	"/schulkern.safety.v1.RollCallService/GetAttendanceOverview":    moduleReaders,
	"/schulkern.safety.v1.RollCallService/ExportAttendanceOverview": office,
	"/schulkern.safety.v1.MissingCaseService/TakeMissingCase":       missingStaff,
	"/schulkern.safety.v1.MissingCaseService/AddMissingCall":        missingStaff,
	// A child missing after an alarm (slice 7B.5): ◐ guardian, teacher, care staff, ✓ office; the parents are told by the school admin alone.
	"/schulkern.safety.v1.MissingCaseService/ListOpenCases":      missingReaders,
	"/schulkern.safety.v1.MissingCaseService/GetMissingCase":     missingReaders,
	"/schulkern.safety.v1.MissingCaseService/TellParents":        parentTellers,
	"/schulkern.safety.v1.MissingCaseService/SetPoliceInformed":  missingStaff,
	"/schulkern.safety.v1.MissingCaseService/AnswerMissingCase":  missingParents,
	"/schulkern.safety.v1.MissingCaseService/CloseMissingCase":   missingStaff,
	"/schulkern.safety.v1.MissingCaseService/GetSafetySettings":  schoolAdmin,
	"/schulkern.safety.v1.MissingCaseService/SaveSafetySettings": schoolAdmin,
	// The assembly point (slice 7B.4): ✓ teacher, care staff, secretary and school admin; its log R secretary and school admin.
	"/schulkern.safety.v1.AttendanceService/ListRunningEvacuations": yearReportListers,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLists":     yearReportListers,
	"/schulkern.safety.v1.AttendanceService/StartEvacuation":        yearReportListers,
	"/schulkern.safety.v1.AttendanceService/TurnIntoEmergency":      yearReportListers,
	"/schulkern.safety.v1.AttendanceService/GetEvacuation":          yearReportListers,
	"/schulkern.safety.v1.AttendanceService/MarkEvacuation":         yearReportListers,
	"/schulkern.safety.v1.AttendanceService/EndEvacuation":          yearReportListers,
	"/schulkern.safety.v1.AttendanceService/AnswerOpenPerson":       yearReportListers,
	"/schulkern.safety.v1.AttendanceService/ListEvacuations":        office,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLog":       office,
	// Staff plan (slice 7B.2): ✓ secretary and school admin for everybody; ◐ every other role that works at the school, her own week, days and
	// absences (the service refuses somebody else's, UJ-09.E80).
	"/schulkern.core.v1.StaffPlanService/ListStaffPlans":     office,
	"/schulkern.core.v1.StaffPlanService/SaveStaffPlan":      office,
	"/schulkern.core.v1.StaffPlanService/SaveStaffMember":    office,
	"/schulkern.core.v1.StaffPlanService/GetMyStaffWeek":     staffMealBookers,
	"/schulkern.core.v1.StaffPlanService/SaveStaffDay":       staffMealBookers,
	"/schulkern.core.v1.StaffPlanService/SaveStaffAbsence":   staffMealBookers,
	"/schulkern.core.v1.StaffPlanService/RemoveStaffAbsence": staffMealBookers,
	// Epochs: catalog and offerings (slice 2A.2): R teacher (others), R secretary, ✓ school admin
	// read the module catalog; ◐ own for a teacher and ✓ the school admin create and edit modules.
	"/schulkern.epochs.v1.ModuleService/ListMyModules":  moduleReaders,
	"/schulkern.epochs.v1.ModuleService/ListAllModules": moduleReaders,
	"/schulkern.epochs.v1.ModuleService/GetModule":      moduleReaders,
	"/schulkern.epochs.v1.ModuleService/CreateModule":   moduleWriters,
	"/schulkern.epochs.v1.ModuleService/UpdateModule":   moduleWriters,
	"/schulkern.epochs.v1.ModuleService/SetModuleRules": moduleWriters,
	"/schulkern.epochs.v1.ModuleService/DeleteModule":   moduleWriters,
	"/schulkern.epochs.v1.ModuleService/ArchiveModule":  moduleWriters,
	"/schulkern.epochs.v1.ModuleService/RestoreModule":  moduleWriters,
	// The offerings (slice 2A.4), the same row: the teacher's own offerings and the epochs to offer in;
	// one offering also for the families (R released; a draft is NOT_FOUND for them, the service
	// decides); a teacher creates, changes and releases her own, the school admin all.
	"/schulkern.epochs.v1.CatalogService/ListMyOfferings": moduleReaders,
	"/schulkern.epochs.v1.CatalogService/GetOffering":     offeringReaders,
	"/schulkern.epochs.v1.CatalogService/CreateOffering":  moduleWriters,
	"/schulkern.epochs.v1.CatalogService/UpdateOffering":  moduleWriters,
	"/schulkern.epochs.v1.CatalogService/ReleaseOffering": moduleWriters,
	"/schulkern.epochs.v1.CatalogService/CopyOffering":    moduleWriters,
	"/schulkern.epochs.v1.CatalogService/CancelOffering":  moduleWriters,
	// The series of offerings (slice 2D.22): written like the offering.
	"/schulkern.epochs.v1.CatalogService/SaveOfferingSeries":     moduleWriters,
	"/schulkern.epochs.v1.CatalogService/DissolveOfferingSeries": moduleWriters,
	// The week programme (slice 2A.10): read like one offering, written like the offering.
	"/schulkern.epochs.v1.CatalogService/GetWeekProgramme":  offeringReaders,
	"/schulkern.epochs.v1.CatalogService/SaveWeekProgramme": moduleWriters,
	// The office catalog (slice 2A.7): the offerings of an epoch, the same readers as the module
	// catalog (R teacher, R secretary, ✓ school admin); copying an epoch's offerings, the school admin
	// alone (the row of the epochs of the year).
	"/schulkern.epochs.v1.CatalogService/ListEpochOfferings": moduleReaders,
	"/schulkern.epochs.v1.CatalogService/SearchStudents":     moduleReaders,
	// The kinds of the time grids (slice 2D.11): R every signed-in role, ✓ school admin saves and removes, – everyone else.
	"/schulkern.epochs.v1.CatalogService/ListOfferingTypes":  everyone,
	"/schulkern.epochs.v1.CatalogService/SaveOfferingTypes":  schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/ListGridGradeRules": schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/SaveGridGradeRules": schoolAdmin,
	// The coaching settings of the time grids (slice 2F.9c): R every signed-in role, ✓ school admin saves, – everyone else.
	"/schulkern.epochs.v1.CatalogService/ListCoachingSettings": everyone,
	"/schulkern.epochs.v1.CatalogService/SaveCoachingSettings": schoolAdmin,
	// The questions of the reflection (slice 2F.11): ✓ school admin, – everyone else.
	"/schulkern.epochs.v1.ReflectionCatalogService/GetReflectionCatalog":  schoolAdmin,
	"/schulkern.epochs.v1.ReflectionCatalogService/SaveReflectionCatalog": schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/DeleteOfferingType":              schoolAdmin,
	// The week planner (slice 2B.1): guardians and students; the service decides whose plan. GetWeekGrid: every
	// teacher also reads any student's grid (slice 2D.9, the service decides).
	"/schulkern.epochs.v1.PlanService/GetWeekGrid":       planBuilders,
	"/schulkern.epochs.v1.PlanService/GetPlan":           planBuilders,
	"/schulkern.epochs.v1.PlanService/Enrol":             planBuilders,
	"/schulkern.epochs.v1.PlanService/EnrolSeries":       planBuilders,
	"/schulkern.epochs.v1.PlanService/Withdraw":          planBuilders,
	"/schulkern.epochs.v1.PlanService/RemoveEnrolments":  planBuilders,
	"/schulkern.epochs.v1.PlanService/RestoreEnrolments": planBuilders,
	"/schulkern.epochs.v1.PlanService/SearchOfferings":   planBuilders,
	"/schulkern.epochs.v1.PlanService/GetOfferingInfo":   planBuilders,
	"/schulkern.epochs.v1.PlanService/SetAlternative":    planBuilders,
	"/schulkern.epochs.v1.PlanService/ConvertTrial":      planBuilders,
	"/schulkern.epochs.v1.PlanService/SubmitPlan":        planBuilders,
	// The coach's plans (slice 2C.1): UP-04 (own coachees, the service decides) and UP-09.
	// The coaching appointments (slice 2F.9d): teachers and the school admin change (the service checks the coachee), the plan viewers read.
	"/schulkern.epochs.v1.CoachingService/SaveCoachingAppointment":   moduleWriters,
	"/schulkern.epochs.v1.CoachingService/DeleteCoachingAppointment": moduleWriters,
	"/schulkern.epochs.v1.CoachingService/ListCoachingAppointments":  planBuilders,
	"/schulkern.epochs.v1.CoachService/ListCoachees":                 moduleWriters,
	"/schulkern.epochs.v1.CoachService/GetCoacheePlan":               moduleWriters,
	"/schulkern.epochs.v1.CoachService/ConfirmPlan":                  moduleWriters,
	"/schulkern.epochs.v1.CoachService/ReturnPlan":                   moduleWriters,
	"/schulkern.epochs.v1.CoachService/SetTargetBand":                moduleWriters,
	// Deciding pending enrolments and the teacher's week (slice 2C.2): UP-04 (own offerings and coachees, the
	// service decides) and UP-09; the secretary never decides.
	// The offerings of another level for one student (slice 2D.13): UP-04 (own coachees, the service decides), UP-09 and the
	// secretary UP-12; students, guardians and the other roles are denied.
	"/schulkern.epochs.v1.PlanService/SetGridUnlock":         gridUnlockers,
	"/schulkern.epochs.v1.PlanService/UnlockGridForStudents": gridUnlockers,
	"/schulkern.epochs.v1.PlanService/ListPendingEnrolments": moduleWriters,
	"/schulkern.epochs.v1.PlanService/DecideEnrolment":       moduleWriters,
	"/schulkern.epochs.v1.PlanService/RemoveFromSeries":      moduleWriters,
	"/schulkern.epochs.v1.PlanService/GetSeriesEnrolments":   moduleWriters,
	"/schulkern.epochs.v1.TeacherService/GetTeacherWeek":     moduleWriters,
	"/schulkern.epochs.v1.TeacherService/GetTeacherOffering": planReaders,
	// The week plan of any student, read-only (slice 2D.9; row "Plan of any student, read-only, in any epoch"):
	// every teacher (UP-04) and the school admin (UP-09); students, guardians, the secretary and the rest denied.
	"/schulkern.epochs.v1.TeacherService/FindStudents":       planReaders,
	"/schulkern.epochs.v1.TeacherService/GetStudentWeekPlan": planReaders,
	// Self modules (slice 2D.1): UP-03 and guardians propose and revise (the service decides whose child), UP-04
	// (own coachees, the service decides) and UP-09 decide; the secretary never decides.
	"/schulkern.epochs.v1.SelfModuleService/GetSelfModule":      planBuilders,
	"/schulkern.epochs.v1.SelfModuleService/ProposeSelfModule":  planBuilders,
	"/schulkern.epochs.v1.SelfModuleService/ResubmitSelfModule": planBuilders,
	"/schulkern.epochs.v1.SelfModuleService/DecideSelfModule":   moduleWriters,
	// The office's enrolments (slice 2B.6): R secretary and ✓ school admin read; the school admin alone changes.
	"/schulkern.epochs.v1.EnrolmentAdminService/GetEnrolmentOverview":  moduleReaders,
	"/schulkern.epochs.v1.EnrolmentAdminService/GetOfferingEnrolments": office,
	"/schulkern.epochs.v1.EnrolmentAdminService/AddToWaitlist":         schoolAdmin,
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolStudents":         moduleWriters,
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolOverMaximum":      moduleWriters,
	// The requests to the owners of soft rules (slice 2D.4): ◐ own coachees, offerings and events for a teacher, ◐ own events for the
	// secretary (slice 8A.1; the service decides), ✓ school admin.
	"/schulkern.core.v1.OverrideService/ListOverrideRequests":     moduleReaders,
	"/schulkern.core.v1.OverrideService/DecideOverrideRequest":    moduleReaders,
	"/schulkern.epochs.v1.EnrolmentAdminService/MoveEnrolment":    schoolAdmin,
	"/schulkern.epochs.v1.EnrolmentAdminService/SendPlanReminder": schoolAdmin,
	"/schulkern.epochs.v1.CatalogService/CopyEpochOfferings":      moduleReaders,
	"/schulkern.epochs.v1.EpochCopyService/ListEpochCopies":       moduleReaders,
	"/schulkern.epochs.v1.EpochCopyService/UndoEpochCopy":         moduleReaders,
	"/schulkern.epochs.v1.EpochCopyService/GetTakenAlong":         moduleReaders,
	"/schulkern.epochs.v1.EpochCopyService/ChangeTakenAlong":      moduleReaders,
	"/schulkern.epochs.v1.EpochCopyService/SaveEpochPreparers":    schoolAdmin,
	// The special days (issue #562; UJ-17.S230 to S234).
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialDays":         moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialDay":           moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/SaveSpecialDay":          moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/ReleaseSpecialDay":       moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/DeleteSpecialDay":        moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/SaveSpecialOffering":     moduleWriters,
	"/schulkern.epochs.v1.SpecialDayService/ReleaseSpecialOffering":  moduleWriters,
	"/schulkern.epochs.v1.SpecialDayService/DeleteSpecialOffering":   moduleWriters,
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialParticipants": moduleReaders,
	"/schulkern.epochs.v1.SpecialDayService/SetSpecialEnrolment":     planBuilders,
	"/schulkern.epochs.v1.SpecialDayService/SetOfferingCover":        schoolAdmin,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialWeek":          planBuilders,
	"/schulkern.epochs.v1.CatalogService/SetCatalogScope":            moduleWriters,
	"/schulkern.epochs.v1.CatalogImportService/DryRunCatalogImport":  schoolAdmin,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":   schoolAdmin,
	"/schulkern.epochs.v1.CatalogImportService/GetCatalogImportRun":  schoolAdmin,
	// The exports (slice 2E.1): every teacher (UP-04), the secretary (UP-12) and the school admin (UP-09) download a participant
	// list; the enrolments CSV and the history are the office's (UP-09, UP-12).
	"/schulkern.epochs.v1.ExportService/GetExports":         office,
	"/schulkern.epochs.v1.ExportService/ExportParticipants": moduleReaders,
	"/schulkern.epochs.v1.ExportService/ExportEnrolments":   office,
	// The printouts (slice 2E.5).
	"/schulkern.epochs.v1.ExportService/ExportControlSheet":           moduleReaders,
	"/schulkern.epochs.v1.PlanService/GetWeekPlanPdf":                 planBuilders,
	"/schulkern.epochs.v1.PlanService/GetCataloguePdf":                planBuilders,
	"/schulkern.epochs.v1.TimetableService/GetTimetable":              offeringReaders,
	"/schulkern.epochs.v1.TimetableService/GetTimetablePdf":           offeringReaders,
	"/schulkern.epochs.v1.TimetableService/ListTimetableParticipants": moduleReaders,
	"/schulkern.epochs.v1.TimetableService/ListFreeStudents":          moduleReaders,
	"/schulkern.epochs.v1.TimetableService/GetTimetableSettings":      offeringReaders,
	"/schulkern.epochs.v1.TimetableService/SaveTimetableSettings":     schoolAdmin,
	"/schulkern.epochs.v1.PlanOverviewService/GetPlanOverview":        moduleReaders,
	"/schulkern.epochs.v1.PlanOverviewService/SavePlanOverviewChoice": moduleReaders,
	"/schulkern.epochs.v1.PlanOverviewService/ExportWeekPlans":        moduleReaders,
	"/schulkern.epochs.v1.PlanOverviewService/ListPlanOverviewLevels": schoolAdmin,
	"/schulkern.epochs.v1.PlanOverviewService/SavePlanOverviewLevel":  schoolAdmin,
	"/schulkern.epochs.v1.EnrolmentRuleService/ListEnrolmentRules":    schoolAdmin,
	"/schulkern.epochs.v1.EnrolmentRuleService/SaveEnrolmentRule":     schoolAdmin,
	"/schulkern.epochs.v1.EnrolmentRuleService/GetPlacePriority":      moduleReaders,
	"/schulkern.epochs.v1.EnrolmentRuleService/SavePlacePriority":     schoolAdmin,
	"/schulkern.epochs.v1.PlanTextService/ListPlanTexts":              planBuilders,
	"/schulkern.epochs.v1.PlanTextService/SavePlanText":               planBuilders,
	"/schulkern.epochs.v1.PlanTextService/ListOfferingTexts":          moduleReaders,
	"/schulkern.epochs.v1.CoachService/GetWeekOverviewPdf":            planReaders,
	// The day sheet and the marks *nicht da* (slice 2E.6): every teacher (UP-04), the secretary (UP-12) and the school admin (UP-09).
	"/schulkern.epochs.v1.DaySheetService/GetDaySheet":            moduleReaders,
	"/schulkern.epochs.v1.DaySheetService/ListNotThere":           moduleReaders,
	"/schulkern.epochs.v1.DaySheetService/GetDaySheetPdf":         moduleReaders,
	"/schulkern.epochs.v1.DaySheetService/SetNotThere":            moduleReaders,
	"/schulkern.epochs.v1.DaySheetService/ClearNotThere":          moduleReaders,
	"/schulkern.epochs.v1.DaySheetService/ListModuleCheckIns":     staffMealBookers,
	"/schulkern.epochs.v1.DaySheetService/TickModule":             staffMealBookers,
	"/schulkern.epochs.v1.DaySheetService/FinishModule":           staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/GetTeamDay":              staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/GetTeamDayPdf":           staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/SetTeamAway":             staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/SaveSubstitute":          staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/SaveTeamMeeting":         staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/RemoveTeamMeeting":       staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/SaveTeamNote":            staffMealBookers,
	"/schulkern.epochs.v1.TeamDayService/GetOfferingTimeWarnings": staffMealBookers,
	// The completions (slice 2F.1): every teacher (UP-04) and the school admin (UP-09) read and record (the service limits a teacher to her own offerings).
	"/schulkern.epochs.v1.CompletionService/GetCompletions":             planReaders,
	"/schulkern.epochs.v1.CompletionService/RecordCompletions":          moduleWriters,
	"/schulkern.epochs.v1.CompletionService/GetCompletionSheet":         planReaders,
	"/schulkern.epochs.v1.CompletionService/GetSelfModuleCompletion":    planReaders,
	"/schulkern.epochs.v1.CompletionService/RecordSelfModuleCompletion": moduleWriters,
	"/schulkern.epochs.v1.CompletionService/GetMyCompletions":           planBuilders,
	"/schulkern.epochs.v1.CompletionService/GetSelfReflection":          planBuilders,
	"/schulkern.epochs.v1.CompletionService/SaveSelfReflection":         planBuilders,
	"/schulkern.epochs.v1.CompletionService/SetIndividualGoals":         moduleWriters,
	"/schulkern.epochs.v1.CompletionService/GetPlanReflections":         planBuilders,
	"/schulkern.epochs.v1.CompletionService/SavePlanReflection":         planBuilders,
	"/schulkern.epochs.v1.CompletionService/GetMyGoal":                  planBuilders,
	"/schulkern.epochs.v1.CompletionService/SaveMyGoal":                 planBuilders,
	"/schulkern.epochs.v1.CompletionService/GetTimeLog":                 planBuilders,
	"/schulkern.epochs.v1.CompletionService/SaveTimeEntry":              planBuilders,
	"/schulkern.epochs.v1.CompletionService/DeleteTimeEntry":            planBuilders,
	// The evaluation of an epoch (slice 2F.10): the reminders are a setting, the progress and *Eltern benachrichtigen* are the coach's.
	"/schulkern.epochs.v1.CoachService/SetCoachRemark":           moduleWriters,
	"/schulkern.epochs.v1.ReportService/SetReportTargetPrint":    moduleWriters,
	"/schulkern.epochs.v1.ReportService/SaveReportChoice":        moduleWriters,
	"/schulkern.epochs.v1.ReportService/GetOverviewSettings":     schoolAdmin,
	"/schulkern.epochs.v1.ReportService/PreviewOverviewSettings": schoolAdmin,
	"/schulkern.epochs.v1.ReportService/SaveOverviewSettings":    schoolAdmin,
	// The reports (slice 2G.1): UP-01 her children, UP-03 her own, UP-04 every student (read-only), UP-09; the service decides whose.
	"/schulkern.epochs.v1.ReportService/GetEpochReport":    reportReaders,
	"/schulkern.epochs.v1.ReportService/GetYearReport":     reportReaders,
	"/schulkern.epochs.v1.ReportService/GetEpochReportPdf": reportReaders,
	"/schulkern.epochs.v1.ReportService/GetYearReportPdf":  reportReaders,
	// The statistics (slices 2G.3, 2G.4 and 2G.6): every teacher and the school admin; the service decides which coach.
	"/schulkern.epochs.v1.ReportService/GetCoachStatistics":          moduleWriters,
	"/schulkern.epochs.v1.ReportService/GetCoachOverviewPdf":         moduleWriters,
	"/schulkern.epochs.v1.ReportService/GetCoachReportsPdf":          moduleWriters,
	"/schulkern.epochs.v1.ReportService/GetSchoolStatistics":         moduleWriters,
	"/schulkern.epochs.v1.ReportService/GetSchoolStatisticsPdf":      moduleWriters,
	"/schulkern.epochs.v1.ReportService/ListTeacherYear":             moduleWriters,
	"/schulkern.epochs.v1.ReportService/ExportTeacherYear":           moduleWriters,
	"/schulkern.epochs.v1.EvaluationService/GetCompletionReminders":  everyone,
	"/schulkern.epochs.v1.EvaluationService/SaveCompletionReminders": schoolAdmin,
	"/schulkern.epochs.v1.EvaluationService/GetCompletionProgress":   moduleWriters,
	"/schulkern.epochs.v1.EvaluationService/NotifyParents":           moduleWriters,
	// The evaluation per level and the feedback (slice 2F.12): the setting is the school admin's, the feedback the teachers'.
	"/schulkern.epochs.v1.EvaluationService/ListLevelEvaluations": schoolAdmin,
	"/schulkern.epochs.v1.EvaluationService/SaveLevelEvaluation":  schoolAdmin,
	"/schulkern.epochs.v1.EvaluationService/GetMyEvaluation":      planBuilders,
	"/schulkern.epochs.v1.EvaluationService/GetOfferingFeedback":  planReaders,
	"/schulkern.epochs.v1.EvaluationService/SaveOfferingFeedback": moduleWriters,
	"/schulkern.epochs.v1.EvaluationService/GetStudentFeedback":   planReaders,
	"/schulkern.epochs.v1.EvaluationService/GetYearSummary":       planReaders,
	"/schulkern.epochs.v1.EvaluationService/SaveYearSummary":      moduleWriters,
	// The half-days (slice 5B.1): "View child schedule & calendar" ◐ guardian, ◐ own student, R teacher, ✓ office (the service decides
	// which student); "Request a schedule change" ◐ custody, decided by the school admin alone (UP-12 is denied, UJ-02.E1); the rules
	// are "School settings", the school admin (UP-04 and UP-12 are denied, UJ-02.E31).
	"/schulkern.schedules.v1.ScheduleService/GetSchedule":            offeringReaders,
	"/schulkern.schedules.v1.ScheduleService/PreviewScheduleChange":  guardians,
	"/schulkern.schedules.v1.ScheduleService/RequestScheduleChange":  guardians,
	"/schulkern.schedules.v1.ScheduleService/ListScheduleRequests":   schoolAdmin,
	"/schulkern.schedules.v1.ScheduleService/ApproveScheduleChange":  schoolAdmin,
	"/schulkern.schedules.v1.ScheduleService/RejectScheduleChange":   schoolAdmin,
	"/schulkern.schedules.v1.ScheduleService/WithdrawScheduleChange": guardians,
	"/schulkern.schedules.v1.ScheduleService/GetScheduleSettings":    schoolAdmin,
	"/schulkern.schedules.v1.ScheduleService/SaveScheduleSettings":   schoolAdmin,
	// The year report (slice 6B.2): the templates are the school admin's (UP-04, UP-07 and UP-12 are denied); a draft is written by teachers and
	// care staff of its team, the coach and whoever is responsible for a field (the service decides); the secretary only lists. The tick
	// *Vorname statt sie/er* is the coach's and the office's.
	"/schulkern.learning.v1.YearReportTemplateService/ListYearReportTemplates":      schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportTemplate":        schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/CreateYearReportTemplate":     schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTemplate":       schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSection":        schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportBlock":          schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/MoveYearReportPart":           schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/DeleteYearReportTemplate":     schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/ArchiveYearReportPart":        schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/RestoreYearReportPart":        schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/CheckYearReportSentences":     schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/AddYearReportSentences":       schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSentence":       schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportPeople":          schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTeam":           schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTextSuggestion": schoolAdmin,
	"/schulkern.learning.v1.YearReportService/SaveYearReportExtraField":             yearReportWriters,
	"/schulkern.learning.v1.YearReportService/RemoveYearReportExtraField":           yearReportWriters,
	"/schulkern.learning.v1.YearReportService/MarkYearReportFeedback":               yearReportWriters,
	"/schulkern.learning.v1.YearReportService/ListYearReports":                      yearReportListers,
	"/schulkern.learning.v1.YearReportService/ListStudentYearReports":               yearReportListers,
	"/schulkern.learning.v1.YearReportService/GetYearReport":                        yearReportListers,
	// Finishing is the coach's and the school admin's; the finished report is read by the staff and, from its day on, by the family; all of
	// them are printed by the office (slice 6B.3).
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTimeline": schoolAdmin,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportReader":   schoolAdmin,
	"/schulkern.learning.v1.YearReportService/HandOnYearReport":               yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/CloseYearReportReading":         yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/ReopenYearReportReading":        yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/SaveYearReportNote":             yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/TickYearReportNote":             yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/RemindYearReportField":          yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/SwitchYearReportTemplate":       yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/PreviewYearReport":              yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/FinishYearReport":               yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/CorrectYearReport":              yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/SetYearReportWithdrawal":        yearReportFinishers,
	"/schulkern.learning.v1.YearReportService/GetYearReportFile":              yearReportReaders,
	"/schulkern.learning.v1.YearReportService/ListMyYearReports":              yearReportFamily,
	"/schulkern.learning.v1.YearReportService/GetFinishedYearReport":          yearReportFamily,
	"/schulkern.learning.v1.YearReportService/RequestYearReportPrint":         office,
	"/schulkern.learning.v1.YearReportService/GetYearReportPrintFile":         office,
	"/schulkern.learning.v1.YearReportService/SaveYearReportField":            yearReportWriters,
	"/schulkern.learning.v1.YearReportService/ListOpenFields":                 yearReportWriters,
	"/schulkern.learning.v1.YearReportService/SaveGeneralDescription":         yearReportWriters,
	"/schulkern.learning.v1.YearReportService/SetFirstNameForm":               personReaders,
	"/schulkern.learning.v1.YearReportService/SeeYearReportFacts":             yearReportWriters,
	// The surveys (slice 2H.1): kept by the school admin, answered by the families, read by teachers (own) and the school admin.
	"/schulkern.epochs.v1.SurveyService/ListSurveys":         schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/SaveSurvey":          schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/SendSurveyReminder":  schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/WithdrawSurvey":      schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/ListSurveyMissing":   schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/ListSurveyComments":  moduleWriters,
	"/schulkern.epochs.v1.SurveyService/GetSurveySettings":   schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/SaveSurveySettings":  schoolAdmin,
	"/schulkern.epochs.v1.SurveyService/ListMySurveys":       surveyAnswerers,
	"/schulkern.epochs.v1.SurveyService/GetSurveyForm":       surveyAnswerers,
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey":        surveyAnswerers,
	"/schulkern.epochs.v1.SurveyService/ListSurveyResults":   moduleWriters,
	"/schulkern.epochs.v1.SurveyService/GetSurveyResults":    moduleWriters,
	"/schulkern.epochs.v1.SurveyService/ExportSurveyResults": schoolAdmin,
	// The announcements (slice 8A.1): R guardians and students, ◐ teachers, ✓ secretary and school admin; registering ◐ guardians alone.
	"/schulkern.comm.v1.AnnouncementService/ListAnnouncements":    announcementReaders,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncement":      announcementReaders,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncementForm":  moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/CountAudience":        moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/SaveAnnouncement":     moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/CancelAnnouncement":   moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/DeleteAnnouncement":   moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/ListRegistrations":    moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/ExportRegistrations":  moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/RegisterChild":        guardians,
	"/schulkern.comm.v1.AnnouncementService/MarkAnnouncementRead": announcementReaders,
	"/schulkern.comm.v1.AnnouncementService/GetReadReceipts":      moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/RemindUnread":         moduleReaders,
	"/schulkern.comm.v1.AnnouncementService/WithdrawRequest":      guardians,
	// The conferences (slice 8A.6): ◐ guardians book, ◐ teachers and ✓ the office keep the slots, both sides cancel.
	"/schulkern.comm.v1.ConferenceService/ListFamilyConferences":  guardians,
	"/schulkern.comm.v1.ConferenceService/BookConference":         guardians,
	"/schulkern.comm.v1.ConferenceService/MoveConference":         conferenceCancellers,
	"/schulkern.comm.v1.ConferenceService/JoinConference":         guardians,
	"/schulkern.comm.v1.ConferenceService/CancelConference":       conferenceCancellers,
	"/schulkern.comm.v1.ConferenceService/ListTeacherConferences": moduleReaders,
	"/schulkern.comm.v1.ConferenceService/GetConferenceForm":      moduleReaders,
	"/schulkern.comm.v1.ConferenceService/PublishConferences":     moduleReaders,
	"/schulkern.comm.v1.ConferenceService/RemoveConferenceSlot":   moduleReaders,
	"/schulkern.comm.v1.ConferenceService/CancelConferenceDay":    moduleReaders,
	"/schulkern.comm.v1.ConferenceService/EnterConference":        moduleReaders,
	"/schulkern.comm.v1.ConferenceService/AnswerConference":       guardians,
	// The rounds of conferences (slice 9B.40): ✓ the office, ◐ whoever is in a team, ◐ the coach.
	"/schulkern.comm.v1.ConferenceRoundService/ListConferencePlans":      office,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferencePlan":       office,
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferencePlan":     office,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRound":      office,
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferenceRound":    office,
	"/schulkern.comm.v1.ConferenceRoundService/OpenConferenceRound":      office,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceRounds":     yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/GetConferenceRound":       yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceChild":      moduleReaders,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceView":       yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRemark":     yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/BlockConferenceTime":      yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/UnblockConferenceTime":    yearReportListers,
	"/schulkern.comm.v1.ConferenceRoundService/DeclineOtherDate":         moduleReaders,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceTimes":      moduleReaders,
	"/schulkern.comm.v1.ConferenceRoundService/ExportConferenceRoundPdf": yearReportListers,
	// The notes and the short talks (slice 9B.45): ◐ the team, the secretary that they took place; ◐ guardians what was shared.
	"/schulkern.comm.v1.ConferenceNoteService/ListConferenceNotes":       yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/SaveConferenceNote":        yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/ShareConferenceNote":       yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/GetShortTalkForm":          yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/SaveShortTalk":             yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/RemoveShortTalk":           yearReportListers,
	"/schulkern.comm.v1.ConferenceNoteService/ListSharedConferenceNotes": guardians,
	// The consents (slice 8A.8): ◐ guardians answer, the office reads and enters a paper; the list of the public photos is the office's.
	"/schulkern.comm.v1.ConsentService/ListConsents":    consentReaders,
	"/schulkern.comm.v1.ConsentService/SetPhotoConsent": consentReaders,
	"/schulkern.comm.v1.ConsentService/AnswerConsent":   consentReaders,
	"/schulkern.comm.v1.ConsentService/ListTakedowns":   office,
	"/schulkern.comm.v1.ConsentService/SettleTakedown":  office,
	// The phone list (slice 8A.10): ◐ guardians alone.
	"/schulkern.comm.v1.ChildCalendarService/GetChildCalendar": calendarReaders,
	"/schulkern.comm.v1.MessageService/ListThreads":            messageWriters,
	"/schulkern.comm.v1.MessageService/GetThread":              messageWriters,
	"/schulkern.comm.v1.MessageService/GetThreadForm":          messageWriters,
	"/schulkern.comm.v1.MessageService/StartThread":            messageWriters,
	"/schulkern.comm.v1.MessageService/SendMessage":            messageWriters,
	"/schulkern.comm.v1.MessageService/MarkThreadRead":         messageWriters,
	"/schulkern.comm.v1.MessageService/GetOutOfOffice":         teachersOnly,
	"/schulkern.comm.v1.MessageService/SetOutOfOffice":         teachersOnly,
	"/schulkern.comm.v1.MessageService/GetQuietHours":          teachersOnly,
	"/schulkern.comm.v1.MessageService/SetQuietHours":          teachersOnly,
	"/schulkern.comm.v1.PhoneListService/GetPhoneList":         guardians, // UJ-04.E11, E61
	"/schulkern.comm.v1.PhoneListService/GetSchoolPhoneList":   personReaders,
	"/schulkern.comm.v1.PhoneListService/ExportPhoneListPdf":   phoneReaders,
	"/schulkern.comm.v1.PhoneListService/GetPhoneEntries":      phoneWriters,
	"/schulkern.comm.v1.PhoneListService/SavePhoneEntry":       phoneWriters,
	"/schulkern.comm.v1.PhoneListService/RemovePhoneEntry":     phoneWriters,
	"/schulkern.comm.v1.PhoneListService/ConfirmPhoneEntries":  guardians,
	"/schulkern.comm.v1.CommSettingsService/GetCommSettings":   schoolAdmin,
	"/schulkern.comm.v1.CommSettingsService/SaveCommSettings":  schoolAdmin,
	// The lunch (slice 3A.1): "Meal / bus / care bookings" ◐ guardian (the service checks the child), ✓ finance, secretary, school admin;
	// the count R kitchen, ✓ school admin; "Meals: percentage reduction, *Kulanz*" ✓ finance and school admin.
	"/schulkern.meals.v1.MealService/GetFamilyMeals":             mealBookers,
	"/schulkern.meals.v1.MealService/GetStudentMeals":            mealBookers,
	"/schulkern.meals.v1.MealService/QuoteMeals":                 mealBookers,
	"/schulkern.meals.v1.MealService/SubscribeMeals":             mealBookers,
	"/schulkern.meals.v1.MealService/ChangeMeals":                mealBookers,
	"/schulkern.meals.v1.MealService/EndMeals":                   mealBookers,
	"/schulkern.meals.v1.MealService/ListMealStudents":           mealStaff,
	"/schulkern.meals.v1.MealService/AddMeal":                    mealBookers,
	"/schulkern.meals.v1.MealService/GetMealSettings":            schoolAdmin,
	"/schulkern.meals.v1.MealService/SaveMealSettings":           schoolAdmin,
	"/schulkern.meals.v1.MealService/CancelMeal":                 mealBookers,
	"/schulkern.meals.v1.MealService/ListMealSubscriptions":      mealStaff,
	"/schulkern.meals.v1.MealService/WaiveMeal":                  financeAndAdmin,
	"/schulkern.meals.v1.MenuService/GetMenuWeek":                everyone,
	"/schulkern.meals.v1.MenuService/SaveMenuWeek":               kitchenReaders,
	"/schulkern.meals.v1.LunchListService/GetLunchList":          lunchListReaders,
	"/schulkern.meals.v1.LunchListService/ExportLunchWeek":       lunchListReaders,
	"/schulkern.meals.v1.StaffMealService/GetMyStaffMeals":       staffMealBookers,
	"/schulkern.meals.v1.StaffMealService/BookStaffMeals":        staffMealBookers,
	"/schulkern.meals.v1.StaffMealService/CancelStaffMeal":       staffMealBookers,
	"/schulkern.meals.v1.StaffMealService/SaveStaffSubscription": staffMealBookers,
	"/schulkern.meals.v1.StaffMealService/GetStaffMealOverview":  mealStaff,
	"/schulkern.meals.v1.MealBillingService/GetMealExport":       mealStaff,
	"/schulkern.meals.v1.MealBillingService/ExportMealLines":     mealStaff,
	"/schulkern.meals.v1.MealService/ConfirmWeekdays":            mealBookers,
	"/schulkern.meals.v1.MealImportService/DryRunMealImport":     schoolAdmin,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":      schoolAdmin,
	"/schulkern.meals.v1.MealService/GetKitchenDay":              kitchenReaders,
	// Report / cancel absence (slices 6C.1, 6C.2): ◐ guardian; R teacher, ✓ office; a student, the kitchen, the bus and the care are denied.
	"/schulkern.absences.v1.AbsenceService/GetFamilyAbsences": guardians,
	"/schulkern.absences.v1.AbsenceService/PreviewAbsence":    guardians,
	"/schulkern.absences.v1.AbsenceService/ReportAbsence":     guardians,
	"/schulkern.absences.v1.AbsenceService/TakeBackReport":    guardians,
	"/schulkern.absences.v1.AbsenceService/ChangeAbsence":     guardiansAndOffice,
	"/schulkern.absences.v1.AbsenceService/CancelAbsence":     guardiansAndOffice,
	"/schulkern.absences.v1.AbsenceService/ListAbsences":      personReaders,
	"/schulkern.absences.v1.AbsenceService/GetAbsenceWeek":    personReaders,
	// The master data of the daily features (slice 6C.0): the school admin keeps it, the secretary reads the lines and keeps the rides,
	// the care reads its groups.
	"/schulkern.bus.v1.BusRouteService/ListBusRoutes":                       office,
	"/schulkern.bus.v1.BusRouteService/SaveBusRoute":                        schoolAdmin,
	"/schulkern.bus.v1.BusRouteService/RemoveBusRoute":                      schoolAdmin,
	"/schulkern.bus.v1.BusRouteService/ListBusRiders":                       office,
	"/schulkern.bus.v1.BusRouteService/SetStudentRides":                     office,
	"/schulkern.care.v1.CareOfferService/ListCareOffers":                    careReaders,
	"/schulkern.care.v1.CareOfferService/SaveCareOffer":                     schoolAdmin,
	"/schulkern.care.v1.CareOfferService/RemoveCareOffer":                   schoolAdmin,
	"/schulkern.safety.v1.BroadcastTemplateService/ListBroadcastTemplates":  schoolAdmin,
	"/schulkern.safety.v1.BroadcastTemplateService/SaveBroadcastTemplate":   schoolAdmin,
	"/schulkern.safety.v1.BroadcastTemplateService/RemoveBroadcastTemplate": schoolAdmin,
}

// reportReaders is the row "Epoch and year reports": the family, every teacher and the school admin; the secretary has none.
var reportReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// announcementReaders read announcements: the families and the staff who write some.
var announcementReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// consentReaders read consents: guardians and the office.
var consentReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// messageWriters write messages: the families, teachers, the office, finance, and the care and the drivers for their duty (the service decides which).
var messageWriters = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": true,
	"UP-07": true, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": true,
}

// teachersOnly is what only a teacher has: her quiet hours.
var teachersOnly = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// conferenceCancellers cancel a conference: its guardian, its teacher and the office (the service decides which).
var conferenceCancellers = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// missingReaders is the row "Case of a child missing after an alarm": the parents (UP-01) of a child of whom they were told, the coach and whoever ended the
// alarm (UP-04, UP-07), UP-12 (secretary) and UP-09 (school admin); missingStaff are who informs the police and closes it, missingParents who answers an alert.
var missingReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

var missingStaff = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// parentTellers decide about the parents: the school admin, and for a child missing at the check-in the team of her level (UP-04, UP-07).
var parentTellers = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

var missingParents = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// yearReportListers is the row of the list of the year reports: UP-04 (teacher), UP-07 (care), UP-12 (secretary) and UP-09 (school admin).
var yearReportListers = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// ownSigners is the row "Own signature": UP-04 (who coaches a child) and UP-09, each her own.
var ownSigners = yearReportFinishers

// yearReportFinishers is the row "Year report: hand on for reading, finish, correct": UP-04 (own coachees) and UP-09.
var yearReportFinishers = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// yearReportReaders is the row "Year report, finished": the family, every teacher, care staff of the team, the office.
var yearReportReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// yearReportFamily is the family's part of that row.
var yearReportFamily = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// yearReportWriters is the row "Year report, a draft": UP-04, UP-07 and UP-09; the secretary (UP-12) and the families are denied.
var yearReportWriters = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// guardians is the row of what only a guardian does (the service checks custody of the child).
var guardians = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// calendarReaders read the calendar of a child: her guardians and she herself.
var calendarReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// mealBookers keep the lunch of a child: a guardian (own children), finance, the secretary and the school admin.
var mealBookers = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": true,
}

// mealStaff keep the lunch of every child: finance, the secretary and the school admin.
var mealStaff = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": true,
}

// staffMealBookers book a meal for themselves and a guest: every staff role but the DPO, never a guardian or a student.
var staffMealBookers = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": true, "UP-06": true,
	"UP-07": true, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": true,
}

// financeAndAdmin is the row of *Kulanz* and the reductions: finance and the school admin, never the secretary.
var financeAndAdmin = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": false,
}

// kitchenReaders read the kitchen list: the kitchen and the school admin.
var kitchenReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": true, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// surveyAnswerers is the row of answering a survey: UP-01 (guardian) and UP-03 (student); the staff never answers.
var surveyAnswerers = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
}

// The rows of the health data: the family, a guardian, a teacher and the DPO each alone.
var (
	familyOnly = map[string]bool{
		"nobody": false, "UP-01": true, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
	}
	guardianOnly = map[string]bool{
		"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
	}
	teacherOnly = map[string]bool{
		"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": false, "UP-12": false,
	}
	// importantReaders: a guardian with custody, the coach, the office; listReaders: the teachers, the care staff, the office.
	importantReaders = map[string]bool{
		"nobody": false, "UP-01": true, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
	}
	// diagnosisReaders: a guardian with custody, the teachers and the care staff of the level, the office; diagnosisSenders: a guardian and the office.
	diagnosisReaders = map[string]bool{
		"nobody": false, "UP-01": true, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
		"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
	}
	diagnosisSenders = map[string]bool{
		"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
	}
	listReaders = map[string]bool{
		"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
		"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
	}
	dpoOnly = map[string]bool{
		"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
		"UP-07": false, "UP-08": false, "UP-09": false, "UP-10": true, "UP-12": false,
	}
)

// offeringReaders is the row of reading one offering: UP-01 (guardian) and UP-03 (student) read
// released ones, UP-04 (teacher), UP-12 (secretary) and UP-09 (school admin) also drafts.
var offeringReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// choreReaders is the row of the chore lists' reads: UP-01 (guardian), UP-03 (student), UP-04
// (teacher), UP-07 (care, owner 2026-12-18), UP-12 (secretary) and UP-09 (school admin).
var choreReaders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// choreWriters is the row of the chore lists' changes: UP-04 (class teacher) and UP-09 (school admin).
var choreWriters = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// moduleReaders is the row of the module catalog's reads: UP-04 (teacher), UP-12 (secretary) and
// UP-09 (school admin).
var moduleReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// moduleWriters is the row of creating and editing modules: UP-04 (teacher, own) and UP-09 (school admin).
var moduleWriters = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// gridUnlockers is who shows another level's offerings to a student: UP-04 (a teacher, own coachees), UP-09 and UP-12.
var gridUnlockers = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// phoneReaders have the phone list of the parents as a file, phoneWriters enter numbers: UJ-04.S12, S64, E61.
var phoneReaders, phoneWriters = either(guardians, personReaders), either(guardians, office)

func either(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for who := range a {
		out[who] = a[who] || b[who]
	}
	return out
}

// lunchListReaders is the row "Lunch list, week and day" (slice 7B.7): the teachers, the kitchen, the care staff and the office.
var lunchListReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": true, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// personReaders is who reads a student's person page (slice 2D.16): every teacher and the office; the service answers a
// teacher for students only.
var personReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// planReaders is the row "Plan of any student, read-only, in any epoch": UP-04 (teacher) and UP-09 (school admin).
var planReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// guardianOrStaff is everybody but a student: a guardian for her children, everybody of the staff for herself.
var guardianOrStaff = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": true, "UP-05": true, "UP-06": true,
	"UP-07": true, "UP-08": true, "UP-09": true, "UP-10": true, "UP-12": true,
}

// staffOnly is everybody of the staff, whatever the role.
var staffOnly = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": true, "UP-05": true, "UP-06": true,
	"UP-07": true, "UP-08": true, "UP-09": true, "UP-10": true, "UP-12": true,
}

// office is the row of the office's people RPCs: UP-12 (secretary) and UP-09 (school admin).
var office = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// pickupReaders is the row "Pickup verification & restrictions": the care staff and the office.
var pickupReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// familyChecks is the row "Changes in a family: check the contract": finance and the school admin.
var familyChecks = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": true, "UP-09": true, "UP-10": false, "UP-12": false,
}

// permissionAnswerers answer what the school asks about a child: a guardian, the child herself, and the office from paper.
var permissionAnswerers = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// formFillers fill in the form of the families: a guardian her own, the office that of a guardian from paper.
var formFillers = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// schoolAdmin is the row of an RPC of the school admin alone.
var schoolAdmin = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// guardiansAndOffice adds UP-12 (secretary) and UP-09 (school admin).
var guardiansAndOffice = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// careReaders is who reads the groups of the care: UP-07 (care), UP-12 (secretary) and UP-09 (school admin).
var careReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": true, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// auditReaders is the row "Administrative audit trail": UP-09 (school admin) and UP-10 (DPO) read it.
var auditReaders = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": true, "UP-12": false,
}

func subjects() map[string]authz.Subject {
	out := map[string]authz.Subject{"nobody": {}}
	for _, p := range seed.People() {
		out[p.Persona] = authz.Subject{UserID: "user-" + p.Persona, Roles: p.Roles}
	}
	return out
}

// generatedRPCs lists every method of every service in the schulkern.* proto packages.
func generatedRPCs(t *testing.T) []string {
	t.Helper()
	var out []string
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(fd.Package()), "schulkern.") {
			return true
		}
		services := fd.Services()
		for i := range services.Len() {
			sd := services.Get(i)
			for j := range sd.Methods().Len() {
				out = append(out, "/"+string(sd.FullName())+"/"+string(sd.Methods().Get(j).Name()))
			}
		}
		return true
	})
	if len(out) == 0 {
		t.Fatal("no RPC found in the generated code; is the package imported above?")
	}
	sort.Strings(out)
	return out
}

func TestMatrix_everyRPCHasARowAndARule(t *testing.T) {
	generated := generatedRPCs(t)
	for _, method := range generated {
		if _, ok := matrix[method]; !ok {
			t.Errorf("%s has no row in the authorization matrix (matrix_test.go)", method)
		}
		if _, ok := authz.RPCAction(method); !ok {
			t.Errorf("%s has no rule in internal/core/authz/rpc.go", method)
		}
	}
	for method := range matrix {
		if !slices.Contains(generated, method) {
			t.Errorf("the matrix has a row for %s, which the generated code does not have", method)
		}
	}
	for _, method := range authz.RPCs() {
		if !slices.Contains(generated, method) {
			t.Errorf("authz has a rule for %s, which the generated code does not have", method)
		}
	}
}

func TestMatrix_everyRPCTimesEveryPersona(t *testing.T) {
	people := subjects()
	for method, row := range matrix {
		if len(row) != len(people) {
			t.Errorf("%s: the row has %d columns, want one per persona and nobody (%d)", method, len(row), len(people))
		}
		for persona, subject := range people {
			want, ok := row[persona]
			if !ok {
				continue
			}
			if got := authz.AllowRPC(subject, method); got != want {
				t.Errorf("%s for %s: allowed %v, want %v", method, persona, got, want)
			}
		}
	}
}

// planBuilders is the row "Epoch plan: build and submit" for the planner's RPCs: UP-01 (guardian) and
// UP-03 (student); on a student's behalf UP-04 (own coachees, the service decides), UP-09 and UP-12.
var planBuilders = map[string]bool{
	"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": true,
}

// deviceAdmins pair and revoke the shared tablets: the school admin alone.
var deviceAdmins = map[string]bool{
	"nobody": false, "UP-01": false, "UP-03": false, "UP-04": false, "UP-05": false, "UP-06": false,
	"UP-07": false, "UP-08": false, "UP-09": true, "UP-10": false, "UP-12": false,
}

// The paired kitchen tablet calls what fills its view and nothing else (UJ-11.E6); a view nobody knows calls nothing.
func TestMatrix_everyRPCForThePairedTablet(t *testing.T) {
	allowed := []string{"/schulkern.core.v1.SessionService/WhoAmI", "/schulkern.events.v1.EventService/Subscribe",
		"/schulkern.account.v1.AccountService/SetAppearance", "/schulkern.meals.v1.MealService/GetKitchenDay"}
	for _, method := range generatedRPCs(t) {
		if got, want := authz.AllowRPC(authz.Subject{UserID: "d", Device: "kitchen"}, method), slices.Contains(allowed, method); got != want {
			t.Errorf("%s for the kitchen tablet: allowed %v, want %v", method, got, want)
		}
		if authz.AllowRPC(authz.Subject{UserID: "d", Roles: authz.RoleSchoolAdmin, Device: "x"}, method) {
			t.Errorf("%s: an unknown view is allowed", method)
		}
	}
	if authz.Allow(authz.Subject{UserID: "d", Roles: authz.RoleSchoolAdmin, Device: "kitchen"}, authz.ActionOwnSession) {
		t.Error("a device passes a rule of people")
	}
	if got := authz.DeviceViews([]string{"epochs", "meals"}); len(got) != 1 || got[0] != "kitchen" || len(authz.DeviceViews(nil)) != 0 {
		t.Errorf("the views: %v", got)
	}
}
