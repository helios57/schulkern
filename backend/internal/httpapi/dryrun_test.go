package httpapi

import (
	"slices"
	"testing"
	"uuid"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1" // registers the descriptors of epochs
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The dry run (slice 1D.23; REQ-TECH-RPC-017, API-AND-MCP §8).

// Every RPC whose request has a bool preview knows a dry run, every other does not; today these are the level of a student and four of epochs.
func TestDryRun_everyRPCWithAPreviewKnowsOne(t *testing.T) {
	var with []string
	protoregistry.GlobalFiles.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		for i := 0; i < f.Services().Len(); i++ {
			sd := f.Services().Get(i)
			for j := 0; j < sd.Methods().Len(); j++ {
				md := sd.Methods().Get(j)
				full := "/" + string(sd.FullName()) + "/" + string(md.Name())
				has := md.Input().Fields().ByName("preview") != nil
				if got := supportsDryRun(full); got != has {
					t.Errorf("%s: supportsDryRun %v, but preview in the request is %v", full, got, has)
				}
				if has {
					with = append(with, full)
				}
			}
		}
		return true
	})
	slices.Sort(with)
	want := []string{
		"/schulkern.core.v1.MasterDataService/SetStudentLevel",
		"/schulkern.epochs.v1.CatalogService/CancelOffering",
		"/schulkern.epochs.v1.CatalogService/UpdateOffering",
		"/schulkern.epochs.v1.EnrolmentAdminService/EnrolStudents",
		"/schulkern.epochs.v1.PlanService/UnlockGridForStudents",
	}
	if !slices.Equal(with, want) {
		t.Fatalf("the methods with a preview: %v, want %v", with, want)
	}
	for _, bad := range []string{"", "x", "/nothing/Nothing", "/schulkern.core.v1.MasterDataService/Nothing", "/schulkern.core.v1.MasterDataService"} {
		if supportsDryRun(bad) {
			t.Errorf("%q knows a dry run", bad)
		}
	}
}

// A method without a preview answers dry_run_unsupported (also for a key that only reads), and nothing is written;
// without the header the same key's command runs.
func TestDryRun_aMethodWithoutOneIsRefused(t *testing.T) {
	s := newAPISite(t, nil)
	s.access(auth.APIAccessAll)
	write := s.key(seed.Karin, auth.APIModeWrite, authz.RoleSchoolAdmin)
	read := s.key(seed.Karin, auth.APIModeRead, authz.RoleSchoolAdmin)
	chores := s.count(`SELECT count(*) FROM chores`)
	body := `{"name":"Tische abwischen","idempotencyKey":"` + uuid.New().String() + `"}`
	const addChore = "schulkern.core.v1.ChoreService/AddChore"
	for name, key := range map[string]string{"write": write, "read": read} {
		res, e, _ := s.call(addChore, key, body, DryRunHeader, "1")
		if res.StatusCode != 400 || e.Code != "INVALID_ARGUMENT" || e.Reason != "dry_run_unsupported" {
			t.Errorf("%s key: %d %+v", name, res.StatusCode, e)
		}
	}
	// A read with the header is refused too (it has no preview); another value of the header is no dry run.
	if res, e, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", read, "{}", DryRunHeader, "1"); res.StatusCode != 400 || e.Reason != "dry_run_unsupported" {
		t.Errorf("WhoAmI as a dry run: %d %+v", res.StatusCode, e)
	}
	if res, _, _ := s.call("schulkern.core.v1.SessionService/WhoAmI", read, "{}", DryRunHeader, "0"); res.StatusCode != 200 {
		t.Errorf("the header 0: %d", res.StatusCode)
	}
	if n := s.count(`SELECT count(*) FROM chores`); n != chores {
		t.Errorf("%d chores after the refusals, %d before", n, chores)
	}
	// A key Nur lesen still cannot make the command itself.
	if res, e, _ := s.call(addChore, read, body); res.StatusCode != 403 || e.Reason != "read_only_key" {
		t.Errorf("the command with a key Nur lesen: %d %+v", res.StatusCode, e)
	}
}
