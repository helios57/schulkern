package httpapi

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Until the OAuth routes exist (slice 1C.4), step 2 of an invitation offers the sign-in link and the
// password only (slice 1C.1),
// also when the school switched Google and Microsoft on: a provider's button would end on a 404.
func TestViewOf_offersOnlyMethodsThatWork(t *testing.T) {
	if OAuthRoutes {
		t.Fatal("OAuthRoutes is on: extend this test with the providers' order (a student's school account first)")
	}
	for _, roles := range []authz.Role{authz.RoleGuardian, authz.RoleStudentOS, authz.RoleTeacher} {
		v := viewOf(auth.Invitation{Roles: roles, Google: true, Microsoft: true})
		if !slices.Equal(v.Methods, []string{"LINK", "PASSWORD"}) {
			t.Errorf("%v: methods %v, want LINK and PASSWORD", roles, v.Methods)
		}
		if v.Children == nil || v.InviterRoles == nil {
			t.Errorf("%v: nil lists are encoded as null", roles)
		}
	}
}

// A request that found every Argon2id slot taken gets 503 with the seconds to wait.
func TestAnswerBusy_is503WithRetryAfter(t *testing.T) {
	rec := httptest.NewRecorder()
	answerBusy(rec)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "2" || !strings.Contains(rec.Body.String(), `"busy"`) {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
}
