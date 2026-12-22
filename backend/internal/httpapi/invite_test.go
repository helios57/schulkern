package httpapi

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Step 2 of an invitation offers a provider only when its routes exist (it is configured) and the
// school switched it on: a student's school account first, a guardian's Google account after the
// sign-in link (staff alike), a passkey where the installation can have one, the password last.
func TestViewOf_offersOnlyMethodsThatWork(t *testing.T) {
	both := map[string]bool{oidc.Google: true, oidc.Microsoft: true}
	cases := []struct {
		roles     authz.Role
		on        bool
		providers map[string]bool
		want      []string
	}{
		{authz.RoleGuardian, true, both, []string{"LINK", "GOOGLE", "PASSWORD"}},
		{authz.RoleStudentOS, true, both, []string{"MICROSOFT", "LINK", "PASSWORD"}},
		{authz.RoleTeacher, true, both, []string{"LINK", "GOOGLE", "PASSWORD"}},
		// Switched on but not configured: no button that ends on a 404.
		{authz.RoleGuardian, true, nil, []string{"LINK", "PASSWORD"}},
		{authz.RoleStudentOS, true, map[string]bool{oidc.Google: true}, []string{"LINK", "PASSWORD"}},
		// Configured but switched off by the school.
		{authz.RoleGuardian, false, both, []string{"LINK", "PASSWORD"}},
		{authz.RoleStudentOS, false, both, []string{"LINK", "PASSWORD"}},
	}
	for _, c := range cases {
		v := viewOf(auth.Invitation{Roles: c.roles, Google: c.on, Microsoft: c.on}, c.providers, false)
		if !slices.Equal(v.Methods, c.want) {
			t.Errorf("%v on=%v %v: methods %v, want %v", c.roles, c.on, c.providers, v.Methods, c.want)
		}
		if v.Children == nil || v.InviterRoles == nil {
			t.Errorf("%v: nil lists are encoded as null", c.roles)
		}
		with := slices.Insert(slices.Clone(c.want), slices.Index(c.want, "LINK")+1, "PASSKEY")
		if v := viewOf(auth.Invitation{Roles: c.roles, Google: c.on, Microsoft: c.on}, c.providers, true); !slices.Equal(v.Methods, with) {
			t.Errorf("%v with passkeys: methods %v, want %v", c.roles, v.Methods, with)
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
