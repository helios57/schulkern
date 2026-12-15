package authz_test

import (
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
