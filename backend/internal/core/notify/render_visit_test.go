package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// REQ-CUST-GOV-056: the reminder of a visit, its change and its end, each while the visit exists and after it.
func TestRenderVisit(t *testing.T) {
	const thursday, monday = "2027-01-14|110|Orientierungsschule Lernwil", "2027-01-18|111|"
	for _, c := range []struct {
		visitor string
		params  Params
		want    string
	}{
		{"Sara W.", Params{Subject: "tomorrow", Before: thursday}, "Morgen Besuch, Orientierungsschule Lernwil: Sara W., Vormittag und Mittag"},
		{"Sara W.", Params{Subject: "day+none", Before: monday}, "Am Montag, 18.01.2027: Besuch: Sara W., Vormittag, Mittag und Nachmittag Für diesen Tag ist dort niemand eingeteilt."},
		{"Sara W.", Params{Subject: "day", Before: "2027-01-16|001|Lernwil"}, "Am 16.01.2027: Besuch, Lernwil: Sara W., Nachmittag"},
		{"Sara W.", Params{Subject: "changed", Before: thursday, After: "2027-01-15|100|Lernwil"},
			"Besuch geändert: Sara W., 15.01.2027, Vormittag, Lernwil (vorher 14.01.2027, Vormittag und Mittag, Orientierungsschule Lernwil)"},
		{"Sara W.", Params{Subject: "cancelled", Before: monday}, "Besuch abgesagt: Sara W., 18.01.2027, Vormittag, Mittag und Nachmittag"},
		{"", Params{Subject: "changed", Before: thursday, After: monday}, "Besuch vom 14.01.2027"},
	} {
		if got := renderVisit(i18n.DeCH, View{Visitor: c.visitor, Params: c.params}); got.What != c.want || got.Link != "/visits" || got.Topic != "Besuche" {
			t.Errorf("%+v: %+v, want %q", c.params, got, c.want)
		}
	}
}

// REQ-CUST-GOV-055: the staff plan for the person herself and for the office, never with a reason.
func TestRenderStaff_everyKind(t *testing.T) {
	for _, c := range []struct {
		kind   string
		params Params
		want   string
	}{
		{KindStaffPlan, Params{From: "11.01.2027"}, "Dein Einsatzplan ab 11.01.2027 ist eingetragen."},
		{KindStaffPlan, Params{From: "01.02.2027", After: "ended"}, "Ab 01.02.2027 stehst du nicht mehr im Einsatzplan."},
		{KindStaffDay, Params{Before: "2027-01-12|3", Message: "Spielhausen"}, "Dein Einsatz am 12.01.2027, Nachmittag: in Spielhausen."},
		{KindStaffDay, Params{Before: "2027-01-12|1", After: "nowhere"}, "Dein Einsatz am 12.01.2027, Vormittag: nicht da."},
		{KindStaffDay, Params{Subject: "Lukas Meier", Before: "2027-01-12|2", After: "planned"}, "Lukas Meier, 12.01.2027, Mittag: wie im Plan."},
		{KindStaffDay, Params{Subject: "Lukas Meier", Before: "2027-01-12|2"}, "Lukas Meier, 12.01.2027, Mittag: da."},
		{KindStaffAway, Params{After: "2027-01-13|2027-01-15|111"}, "Du bist als weg eingetragen: 13.01.2027–15.01.2027."},
		{KindStaffAway, Params{Subject: "Lukas Meier", Before: "2027-01-13|2027-01-15|111", After: "2027-01-13|2027-01-13|101"},
			"Lukas Meier ist weg: 13.01.2027 (Vormittag, Nachmittag) (vorher 13.01.2027–15.01.2027)."},
		{KindStaffAway, Params{Subject: "Lukas Meier", Before: "2027-01-13|2027-01-13|111"}, "Lukas Meier ist nicht mehr weg: 13.01.2027."},
	} {
		got := renderStaff(i18n.DeCH, View{Kind: c.kind, Params: c.params, Reader: authz.Subject{Roles: authz.RoleSchoolAdmin}})
		if link := map[bool]string{true: staffPlanPath, false: myStaffPath}[c.params.Subject != ""]; got.What != c.want || got.Link != link {
			t.Errorf("%s %+v: %+v, want %q and %s", c.kind, c.params, got, c.want, link)
		}
	}
}
