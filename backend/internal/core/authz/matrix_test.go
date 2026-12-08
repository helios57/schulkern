package authz_test

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	// Every generated package registers its services; a new package is added here.
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The authorization matrix (REQ-TECH-QA-008, AGENTS.md §6.7): every RPC × persona, with the
// expected decision, from PROFILES §3 by way of PROTO-CONTRACTS §5. An RPC of the generated code
// without a row fails, and so does a row or a rule for an RPC that does not exist.
//
// The columns are the personas of the seed and "nobody" (no session). Relationship facts arrive
// with slice 1A.1; until then a row decides by role alone.
var matrix = map[string]map[string]bool{
	// Own account and notifications: every signed-in person.
	"/schulkern.core.v1.SessionService/WhoAmI": {"nobody": false, "UP-01": true, "UP-03": true, "UP-04": true, "UP-09": true},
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
