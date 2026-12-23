package settingsrpc_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-11.S60 (Go): the school's own names of the roles are saved whole with one audit row and no notice, and a name that another role has is refused; only
// the school admin saves them.
func TestSaveRoleNames(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	req := func(names ...string) *corev1.SaveSchoolSettingsRequest {
		list := &corev1.RoleNameList{}
		for i := 0; i < len(names); i += 2 {
			list.Names = append(list.Names, &corev1.RoleName{Role: names[i], Name: names[i+1]})
		}
		return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_RoleNames{RoleNames: list}}
	}
	out, err := s.save(ctx, req("CARE_STAFF", "  Hort-  Team ", "TEACHER", "", "KITCHEN_STAFF", "Cucina"))
	if got := out.GetSettings().GetRoleNames(); err != nil || len(got) != 2 || got[0].GetRole() != "KITCHEN_STAFF" || got[1].GetName() != "Hort- Team" {
		t.Fatalf("%v, %v", got, err)
	}
	if rows := s.listAudit(); len(rows) != 1 || rows[0][0] != "role_names" {
		t.Fatalf("the trail: %v", rows)
	}
	s.noNotices(quiet)
	if _, err := s.save(ctx, req("CARE_STAFF", "Lehrperson")); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "role_name_taken:CARE_STAFF:TEACHER" {
		t.Fatalf("the name of another role: %v", err)
	}
}
