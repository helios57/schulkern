package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notice of a student's level by hand (UJ-17.S76, E54): set until the end of the school year, or reset, for the
// family by the child's first name, for the student herself in the second person, for the staff by the full name.
func TestRenderLevel(t *testing.T) {
	timo := &Student{ID: "11111111-1111-4111-8111-111111111111", FirstName: "Timo", LastName: "Brun"}
	family, own, staff := *timo, *timo, *timo
	family.Sight = authz.StudentSight{Guardian: true}
	own.Sight = authz.StudentSight{Own: true}
	set := Params{Before: "Unterstufe", After: "Mittelstufe", Subject: "2026/27"}
	reset := Params{Before: "Mittelstufe", After: "Unterstufe"}
	none := Params{Before: "Mittelstufe"}
	from := func(p Params) Params { p.From = "11.01.2027"; return p }
	for _, c := range []struct {
		l      i18n.Locale
		s      *Student
		params Params
		want   string
	}{
		{i18n.DeCH, &family, set, "Timo hat jetzt die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)."},
		{i18n.DeCH, &family, reset, "Timo hat wieder die Stufe Unterstufe."},
		{i18n.DeCH, &own, set, "Du hast jetzt die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)."},
		{i18n.DeCH, &own, reset, "Du hast wieder die Stufe Unterstufe."},
		{i18n.DeCH, &staff, set, "Timo hat jetzt die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)."},
		{i18n.FrCH, &family, reset, "Timo est de nouveau au niveau Unterstufe."},
		{i18n.ItCH, &family, set, "Timo è ora nel livello Mittelstufe (fino alla fine dell'anno scolastico 2026/27)."},
		{i18n.En, &family, reset, "Timo is back at level Unterstufe."},
		{i18n.DeCH, &family, none, "Timo hat keine eigene Stufe mehr; die Klassenstufe hat keine Stufe."},
		{i18n.DeCH, &own, none, "Du hast keine eigene Stufe mehr; deine Klassenstufe hat keine Stufe."},
		{i18n.En, &family, none, "Timo no longer has a level of their own; the grade has no level."},
		// From a day on (issue #361); a notice stored before has no day and keeps its text.
		{i18n.DeCH, &family, from(set), "Timo hat ab 11.01.2027 die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)."},
		{i18n.DeCH, &own, from(set), "Du hast ab 11.01.2027 die Stufe Mittelstufe (bis Ende Schuljahr 2026/27)."},
		{i18n.DeCH, &family, from(reset), "Timo hat ab 11.01.2027 wieder die Stufe Unterstufe."},
		{i18n.DeCH, &own, from(reset), "Du hast ab 11.01.2027 wieder die Stufe Unterstufe."},
		{i18n.DeCH, &family, from(none), "Timo hat ab 11.01.2027 keine eigene Stufe mehr; die Klassenstufe hat keine Stufe."},
		{i18n.FrCH, &own, from(none), "Tu n'as plus de niveau propre dès le 11.01.2027 ; ton degré n'a pas de niveau."},
		{i18n.ItCH, &family, from(reset), "Timo è di nuovo nel livello Unterstufe dal 11.01.2027."},
		{i18n.En, &family, from(set), "Timo is at level Mittelstufe from 11.01.2027 (until the end of school year 2026/27)."},
	} {
		got := renderLevel(c.l, View{Params: c.params, Student: c.s, Reader: authz.Subject{UserID: "x", Roles: authz.RoleGuardian}})
		if got.What != c.want || got.Topic == "" {
			t.Errorf("%s: %+v, want %q", c.l, got, c.want)
		}
	}
	if got := renderLevel(i18n.DeCH, View{Params: set}); got.What != "" || got.Topic == "" {
		t.Errorf("a notice without a student: %+v", got)
	}
	if topics[KindStudentLevel] != i18n.NoticeTopicLevel {
		t.Fatal("the email topic")
	}
}
