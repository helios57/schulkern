package authz_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// The marks of the personal API keys (slice 1D.20, API-AND-MCP §4): a read never carries an idempotency key, every
// mark names an RPC of the generated code, and the health tier and payroll stay in the browser.
func TestAPIMarks_readsAreReadsAndNameRealRPCs(t *testing.T) {
	generated := generatedRPCs(t)
	commands := map[string]bool{}
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		for i := range fd.Services().Len() {
			sd := fd.Services().Get(i)
			for j := range sd.Methods().Len() {
				m := sd.Methods().Get(j)
				if m.Input().Fields().ByName("idempotency_key") != nil || m.IsStreamingClient() || m.IsStreamingServer() {
					commands["/"+string(sd.FullName())+"/"+string(m.Name())] = true
				}
			}
		}
		return true
	})
	reads := authz.ReadOnlyRPCs()
	if len(reads) == 0 {
		t.Fatal("no RPC is marked as a read")
	}
	for _, m := range reads {
		if !slices.Contains(generated, m) {
			t.Errorf("%s is marked as a read but is no RPC", m)
		}
		if commands[m] {
			t.Errorf("%s is marked as a read but carries an idempotency key or streams", m)
		}
	}
	browserOnly := 0
	for _, m := range generated {
		if authz.BrowserOnlyRPC(m) {
			browserOnly++
		}
		if strings.HasPrefix(m, "/schulkern.events.") && !authz.BrowserOnlyRPC(m) {
			t.Errorf("%s streams but goes through a key", m)
		}
	}
	if browserOnly != 243 {
		t.Errorf("%d RPCs stay in the browser, want 243 (the keys, the holidays from a calendar file, the letter with the dates as a file, the children of the next school year, the stream, the own sign-in and passkeys, a recovery, the pushes to this device, sessions, appearance, feedback, the calendar links, those of other people, the catalog import, the answer to an anonymous survey and the file of its results, the lunch import, the shared tablets, the health data with its access log and the emergency list, the telephone list, the class list and the coach list with their files, the phone list of the parents for the staff and as a file, a round of conferences and its file, the notes of the conferences and short talks, the children's logins, their week plans, who is there with its week, the lunch list with its week, the alarms at the assembly point with their log, a child missing after one, the check-in of a half-day with its overview, the form of the families, the documents and the letters of the school, the communes with their confirmations, the lists the team puts together)", browserOnly)
	}
	for _, m := range []string{"/schulkern.health.v1.HealthService/GetHealthProfile", "/schulkern.payroll.v1.PayrollService/GetPayslip",
		"/schulkern.account.v1.AccountService/CreateApiKey", "/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey"} {
		if !authz.BrowserOnlyRPC(m) {
			t.Errorf("%s goes through a key", m)
		}
	}
	for _, m := range []string{"/schulkern.core.v1.MasterDataService/CreateStudent", "/schulkern.core.v1.SessionService/WhoAmI",
		"/schulkern.account.v1.AccountService/ListNotifications"} {
		if authz.BrowserOnlyRPC(m) {
			t.Errorf("%s stays in the browser", m)
		}
	}
	if authz.ReadOnlyRPC("/schulkern.core.v1.MasterDataService/CreateStudent") || !authz.ReadOnlyRPC("/schulkern.core.v1.MasterDataService/ListPeople") {
		t.Error("the read marks of CreateStudent and ListPeople")
	}
}

// The documentation reads the rights from authz (slice 1D.21): every RPC with a rule has a row of PROFILES §3 that the
// document holds, the step-up marks name real RPCs, and the allowed roles are what Allow decides.
func TestDocs_rowsAreInProfilesAndMarksAreRealRPCs(t *testing.T) {
	profiles, err := os.ReadFile("../../../../docs/user-profiles/PROFILES.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(profiles), "*", "")
	for _, row := range authz.ActionRows() {
		if !strings.Contains(text, "| "+row) {
			t.Errorf("PROFILES §3 has no row that starts with %q", row)
		}
	}
	generated := generatedRPCs(t)
	for _, m := range authz.RPCs() {
		if authz.ActionRow(m) == "" {
			t.Errorf("%s has no row of PROFILES §3 for the documentation", m)
		}
	}
	for _, m := range authz.StepUpRPCs() {
		if !slices.Contains(generated, m) {
			t.Errorf("%s is marked as a step-up but is no RPC", m)
		}
	}
	if got := authz.AllowedRoles("/schulkern.core.v1.MasterDataService/CreateStudent"); !slices.Equal(got, []string{"SECRETARY", "SCHOOL_ADMIN"}) {
		t.Errorf("CreateStudent roles = %v", got)
	}
	if got := authz.AllowedRoles("/schulkern.core.v1.SettingsService/SetSubjectColour"); !slices.Equal(got, []string{"SCHOOL_ADMIN"}) {
		t.Errorf("SetSubjectColour roles = %v", got)
	}
	if authz.AllowedRoles("/nothing/Here") != nil || authz.ActionRow("/nothing/Here") != "" {
		t.Error("an RPC without a rule has no roles and no row")
	}
}

func TestDocs_stepUpMarks(t *testing.T) {
	if !authz.StepUpRPC("/schulkern.core.v1.MasterDataService/SetRoles") || authz.StepUpRPC("/schulkern.core.v1.MasterDataService/ListPeople") {
		t.Error("SetRoles asks for a second factor, ListPeople does not")
	}
}

// The step-up marks of the documentation follow the code: a package that asks for a second factor (auth.StepUp,
// auth.StepUpHeld or auth.Confirmed, or inside core/auth the same without the qualifier) is one of those of the marked RPCs. A new caller in another package fails here until its RPC is
// marked in docs.go.
var stepUpCall = regexp.MustCompile(`(?m)^[^/\n]*[^A-Za-z.\n](auth\.)?(StepUp(Held)?|Confirmed)\(`)

func TestDocs_stepUpMarksCoverTheCallers(t *testing.T) {
	// The services of the marked RPCs and the packages that hold them.
	byService := map[string]string{
		"MasterDataService": "core/people", "AdapterService": "core/adapters", "AccountService": "core/auth",
		"CatalogImportService": "domain/epochs/importer", "StaffService": "core/staff", "DeviceService": "core/account", "MealImportService": "domain/meals", "HealthService": "domain/health", "EmergencyListService": "domain/health", "DiagnosisService": "domain/health",
		"LoginsService": "domain/logins", "PickupService": "core/people", "FamilyFormService": "core/familyform", "RollCallService": "domain/safety", "DocumentService": "core/papers", "ChildListService": "core/childlists", "ListRequestService": "core/childlists",
	}
	want := map[string]bool{}
	for _, m := range authz.StepUpRPCs() {
		service := m[strings.LastIndex(m[:strings.LastIndex(m, "/")], ".")+1 : strings.LastIndex(m, "/")]
		dir, ok := byService[service]
		if !ok {
			t.Fatalf("%s: no package known for the service %s", m, service)
		}
		want[dir] = true
	}
	got := map[string]bool{}
	root := "../.." // backend/internal
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if stepUpCall.Match(src) {
			rel, _ := filepath.Rel(root, filepath.Dir(path))
			got[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range got {
		if !want[dir] {
			t.Errorf("%s asks for a step-up but none of the RPCs marked in docs.go lives there: mark its RPC (authz.stepUp)", dir)
		}
	}
	for dir := range want {
		if !got[dir] {
			t.Errorf("%s holds a marked step-up RPC but no caller of auth.StepUp was found there", dir)
		}
	}
}
