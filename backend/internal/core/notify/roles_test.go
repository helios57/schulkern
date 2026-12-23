package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The roles with their days in a notice and an email, with the school's own names (REQ-CUST-GOV-066).
func TestRolesText(t *testing.T) {
	own := i18n.RoleNames{"CARE_STAFF": "Hort-Team"}
	for stored, want := range map[string]string{
		"":                              "keine",
		"TEACHER":                       "Lehrperson",
		"TEACHER,CARE_STAFF":            "Lehrperson, Hort-Team",
		"CARE_STAFF@2027-02-01/":        "Hort-Team (ab 01.02.2027)",
		"SECRETARY@/2027-03-31":         "Sekretariat (bis 31.03.2027)",
		"TEACHER@2027-02-01/2027-03-31": "Lehrperson (ab 01.02.2027 bis 31.03.2027)",
		"TEACHER@bald/":                 "Lehrperson (ab bald)",
	} {
		if got := RolesText(i18n.DeCH, own, stored); got != want {
			t.Errorf("%q: %q", stored, got)
		}
	}
	if got := By(i18n.En, own, "Claudia", "Schmid", authz.RoleCareStaff); got != "Claudia Schmid (Hort-Team)" {
		t.Error(got)
	}
}
