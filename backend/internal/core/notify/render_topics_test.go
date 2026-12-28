package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A role that the office took away names the role and the child, never the contact; a renewed calendar link names the child to her family alone.
func TestRender_contactRoleAndCalendar(t *testing.T) {
	leo := func(s authz.StudentSight) *Student { return &Student{ID: "leo", FirstName: "Leo", Sight: s} }
	mother := View{Student: leo(authz.StudentSight{Guardian: true}), Params: Params{Before: "Grossmutter"}}
	role := renderContactRole(i18n.DeCH, mother)
	if role.Topic != "Notfallkontakte" || role.What != "Bei einem Notfallkontakt von Leo steht keine Rolle mehr: Das Sekretariat hat «Grossmutter» entfernt. Bitte wähle eine andere." || role.Link != "/" {
		t.Errorf("%+v", role)
	}
	if got := renderContactRole(i18n.DeCH, View{}); got.What != "" || got.Topic != role.Topic {
		t.Errorf("without the child: %+v", got)
	}
	for want, v := range map[string]View{"Leo · Kalender-Link": mother, "Kalender-Link": {Student: leo(authz.StudentSight{Own: true})}} {
		if got := renderCalendar(i18n.DeCH, v); got.Topic != want || got.Link != "/account" || got.What != "Wurde erneuert. Der alte Link funktioniert nicht mehr." {
			t.Errorf("%s: %+v", want, got)
		}
	}
}

// A feature puts one of its kinds under a topic of its own; its other kinds and those of core stay where they are.
func TestRegisterCategory(t *testing.T) {
	RegisterCategory("choir.rehearsal", "choir.rehearsals")
	for kind, want := range map[string]string{"choir.rehearsal": "choir.rehearsals", "choir.concert": "choir", KindLanguageOff: CategoryPeople} {
		if got := CategoryOf(kind); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}
