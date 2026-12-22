package authz_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// UJ-11.S5 (Go): a teacher who is a guardian too (UP-04 with a child at the school). For every RPC her one account may what
// a teacher may or a guardian may, and nothing else: the view she chose is not part of any decision, so a switch changes
// no right. A refusal of both stays one, the two staff rows of the office and the school admin among them.
func TestMatrix_teacherAndGuardian(t *testing.T) {
	refused := 0
	for rpc, row := range matrix {
		want := row["UP-01"] || row["UP-04"]
		both := authz.Subject{UserID: "u", Roles: authz.RoleTeacher | authz.RoleGuardian}
		if got := authz.AllowRPC(both, rpc); got != want {
			t.Errorf("%s: %v, want %v (guardian %v, teacher %v)", rpc, got, want, row["UP-01"], row["UP-04"])
		}
		if !want {
			refused++
		}
	}
	if refused == 0 || matrix["/schulkern.core.v1.MasterDataService/ListPeople"]["UP-04"] {
		t.Fatalf("%d RPCs refused: the rows of the office are gone", refused)
	}
}
