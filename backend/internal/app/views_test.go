package app

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// oneCapacity are the calls that both a family and staff may make and that mean the same in every view: whole services, or one RPC.
var oneCapacity = map[string]string{
	"schulkern.account.v1.AccountService":                          "her own account",
	"schulkern.account.v1.CalendarService":                         "her own calendar",
	"schulkern.core.v1.FeedbackService":                            "her own feedback",
	"schulkern.core.v1.SessionService":                             "who she is, with every role",
	"schulkern.core.v1.FamilyFormService/GetFamilyForm":            "the office names the guardian of the paper in for_user_id; without it she is the guardian herself",
	"schulkern.core.v1.FamilyFormService/SaveFamilyFormAnswer":     "the office names the guardian of the paper in for_user_id; without it she is the guardian herself",
	"schulkern.core.v1.FamilyFormService/ConfirmFamilyForm":        "the office names the guardian of the paper in for_user_id; without it she is the guardian herself",
	"schulkern.core.v1.FamilyFormService/PrintFamilyForm":          "the office names the guardian of the paper in for_user_id; without it she is the guardian herself",
	"schulkern.core.v1.PermissionService/ListPermissions":          "her own children, herself, or the child the office names",
	"schulkern.core.v1.PermissionService/AnswerPermission":         "the office names the guardian or the child of the paper; without a name she answers for herself",
	"schulkern.core.v1.FamilyService":                              "her own children",
	"schulkern.core.v1.SettingsService":                            "settings everyone reads",
	"schulkern.core.v1.DocumentService":                            "reads: to each child she is either a guardian or staff, whatever the view (papers.sights)",
	"schulkern.core.v1.LetterService/OpenLetter":                   "reads: what was sent to her as a guardian, everything else as the office",
	"schulkern.core.v1.ContactListService/SetListScope":            "her own choice for a list she may read (lists.ScopeLists)",
	"schulkern.core.v1.ChoreService":                               "reads: her own children's chores, or those of a class she reads as staff",
	"schulkern.events.v1.EventService":                             "one stream for all her views",
	"schulkern.epochs.v1.CatalogService/GetOffering":               "a read of one offering; the family's page asks PlanService",
	"schulkern.epochs.v1.CatalogService/GetWeekProgramme":          "the same programme for everyone who sees the offering",
	"schulkern.epochs.v1.CatalogService/ListCoachingSettings":      "settings everyone reads",
	"schulkern.epochs.v1.CatalogService/ListOfferingTypes":         "settings everyone reads",
	"schulkern.epochs.v1.TimetableService/GetTimetableSettings":    "settings everyone reads",
	"schulkern.epochs.v1.EvaluationService/GetCompletionReminders": "settings everyone reads",
	"schulkern.epochs.v1.EvaluationService/GetMyEvaluation":        "how her own level or her children's are evaluated",
	"schulkern.comm.v1.AnnouncementService/MarkAnnouncementRead":   "her own receipt",
	"schulkern.safety.v1.MissingCaseService/ListOpenCases":         "an alert finds her in whatever view she is; a parent who was told reads as a parent",
	"schulkern.safety.v1.MissingCaseService/GetMissingCase":        "an alert finds her in whatever view she is; a parent who was told reads as a parent",
}

// UJ-11.S5: a call that one person could make in two capacities, as a guardian (or a student) and as staff, names the view: its request
// has the field view of type Role, which the client fills in (core/rpc/view.ts) and the server obeys (session.WithView). A new RPC of
// that kind without the field fails here, unless it means the same in every view.
func TestViews_everyCallOfTwoCapacitiesNamesIt(t *testing.T) {
	used := map[string]bool{}
	for _, rpc := range authz.RPCs() {
		may := func(roles ...authz.Role) bool {
			return slices.ContainsFunc(roles, func(r authz.Role) bool { return authz.AllowRPC(authz.Subject{UserID: "a", Roles: r}, rpc) })
		}
		if !may(authz.RoleGuardian, authz.RoleStudentOS) || !may(authz.RoleTeacher, authz.RoleSecretary, authz.RoleSchoolAdmin) {
			continue
		}
		service, method, _ := strings.Cut(strings.TrimPrefix(rpc, "/"), "/")
		if oneCapacity[service] != "" || oneCapacity[service+"/"+method] != "" {
			used[service], used[service+"/"+method] = true, true
			continue
		}
		d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service + "." + method))
		if err != nil {
			t.Fatal(err)
		}
		if f := d.(protoreflect.MethodDescriptor).Input().Fields().ByName("view"); f == nil || f.Enum() == nil || f.Enum().FullName() != "schulkern.core.v1.Role" {
			t.Errorf("%s: a family and staff may call it, and its request has no field view (schulkern.core.v1.Role)", rpc)
		}
	}
	for name := range oneCapacity {
		if !used[name] {
			t.Errorf("%s needs no exception", name)
		}
	}
}
