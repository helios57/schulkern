package authz_test

import (
	"os"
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
	if browserOnly != 13 {
		t.Errorf("%d RPCs stay in the browser, want 13 (the keys, the stream, the own sign-in, sessions, appearance, feedback)", browserOnly)
	}
	for _, m := range []string{"/schulkern.health.v1.HealthService/GetProfile", "/schulkern.payroll.v1.PayrollService/GetPayslip",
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
