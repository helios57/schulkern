package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of the notices of the staff plan (slice 7B.2).
func TestRenderStaff(t *testing.T) {
	for _, c := range []struct {
		kind   string
		params Params
		role   authz.Role
		want   string
		link   string
	}{
		{KindStaffPlan, Params{From: "11.01.2027"}, authz.RoleTeacher, "Dein Einsatzplan ab 11.01.2027 ist eingetragen.", "/my-staff-week"},
		{KindStaffPlan, Params{From: "01.02.2027", After: "ended"}, authz.RoleTeacher, "Ab 01.02.2027 stehst du nicht mehr im Einsatzplan.", "/my-staff-week"},
		{KindStaffDay, Params{Before: "2027-01-12|3", After: "place", Message: "Spielhausen"}, authz.RoleTeacher, "Dein Einsatz am 12.01.2027, Nachmittag: in Spielhausen.", "/my-staff-week"},
		{KindStaffDay, Params{Subject: "Lukas Meier", Before: "2027-01-12|1", After: "nowhere"}, authz.RoleSecretary, "Lukas Meier, 12.01.2027, Vormittag: nicht da.", "/people/staff-plan"},
		{KindStaffDay, Params{Subject: "Lukas Meier", Before: "2027-01-12|2", After: "planned"}, authz.RoleSecretary, "Lukas Meier, 12.01.2027, Mittag: wie im Plan.", "/people/staff-plan"},
		{KindStaffDay, Params{Before: "2027-01-12|2", After: "place"}, authz.RoleTeacher, "Dein Einsatz am 12.01.2027, Mittag: da.", "/my-staff-week"},
		{KindStaffAway, Params{Subject: "Lukas Meier", After: "2027-01-13|2027-01-15|111"}, authz.RoleSchoolAdmin, "Lukas Meier ist weg: 13.01.2027–15.01.2027.", "/people/staff-plan"},
		{KindStaffAway, Params{Before: "2027-01-13|2027-01-15|111", After: "2027-01-13|2027-01-13|110"}, authz.RoleTeacher, "Du bist als weg eingetragen: 13.01.2027 (Vormittag, Mittag) (vorher 13.01.2027–15.01.2027).", "/my-staff-week"},
		{KindStaffAway, Params{Subject: "Lukas Meier", Before: "2027-01-13|2027-01-13|111"}, authz.RoleSecretary, "Lukas Meier ist nicht mehr weg: 13.01.2027.", "/people/staff-plan"},
	} {
		got := renderStaff(i18n.DeCH, View{Kind: c.kind, Params: c.params, Reader: authz.Subject{UserID: "x", Roles: c.role}})
		if got.What != c.want || got.Link != c.link || got.Topic != "Einsatzplan" {
			t.Errorf("%+v, want %q %s", got, c.want, c.link)
		}
	}
}
