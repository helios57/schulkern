package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notice of a class changed by hand (UJ-17.S149): the family by the child's first name, the student herself in the second person, the staff by the full
// name, each with the old and the new grade and class; the school's own label of a grade stands for its name. Without the child it says nothing.
func TestRenderStudentClass(t *testing.T) {
	leo := Student{ID: "11111111-1111-4111-8111-111111111111", FirstName: "Leo", LastName: "Keller"}
	family, own, staff := leo, leo, leo
	family.Sight, own.Sight = authz.StudentSight{Guardian: true}, authz.StudentSight{Own: true}
	p := Params{Before: "3./4. Klasse", After: "OS 7/8", Subject: "5", From: "11:Abschlussklasse"}
	for _, c := range []struct {
		l     i18n.Locale
		s     *Student
		roles authz.Role
		want  string
	}{
		{i18n.DeCH, &family, authz.RoleGuardian, "Neue Klasse von Leo: Abschlussklasse · OS 7/8 (bisher 3. Klasse · 3./4. Klasse)"},
		{i18n.DeCH, &own, authz.RoleStudentOS, "Deine neue Klasse: Abschlussklasse · OS 7/8 (bisher 3. Klasse · 3./4. Klasse)"},
		{i18n.DeCH, &staff, authz.RoleTeacher, "Neue Klasse von Leo Keller: Abschlussklasse · OS 7/8 (bisher 3. Klasse · 3./4. Klasse)"},
		{i18n.FrCH, &family, authz.RoleGuardian, "Nouvelle classe de Leo: Abschlussklasse · OS 7/8 (jusqu'ici 3e classe · 3./4. Klasse)"},
		{i18n.ItCH, &own, authz.RoleStudentOS, "La tua nuova classe: Abschlussklasse · OS 7/8 (finora 3a classe · 3./4. Klasse)"},
		{i18n.En, &staff, authz.RoleTeacher, "New class of Leo Keller: Abschlussklasse · OS 7/8 (before Grade 3 · 3./4. Klasse)"},
	} {
		got := renderStudentClass(c.l, View{Params: p, Student: c.s, Reader: authz.Subject{UserID: "x", Roles: c.roles}})
		if got.What != c.want || got.Topic == "" {
			t.Errorf("%s: %+v, want %q", c.l, got, c.want)
		}
	}
	if got := renderStudentClass(i18n.DeCH, View{Params: p}); got.What != "" || got.Topic != "Klasse" {
		t.Errorf("without the child: %+v", got)
	}
	if topics[KindStudentClass] != i18n.NoticeTopicClass {
		t.Error("the email topic")
	}
}

// The notice of the days of somebody's roles (REQ-CUST-GOV-066): the end planned, moved or lifted, and a role that could not begin or end.
func TestRenderRoleDays(t *testing.T) {
	const ends = ", danach endet der Zugang."
	for want, p := range map[string]Params{
		"Die letzte Rolle endet am 31.01.2027" + ends + " Wer etwas übernimmt, legst du mit dem Austritt auf der Personenseite fest.":                                                {After: "2027-01-31"},
		"Die letzte Rolle endet am 28.02.2027 statt am 31.01.2027" + ends:                                                                                                            {Before: "2027-01-31", After: "2027-02-28"},
		"Der Zugang endet nicht mehr am 31.01.2027.":                                                                                                                                 {Before: "2027-01-31"},
		"Eine Rolle konnte am 31.01.2027 nicht beginnen oder enden. Was zu Ende ist, gilt nicht mehr; was beginnen sollte, gilt noch nicht. Prüfe die Rollen auf der Personenseite.": {After: "2027-01-31", From: RoleDaysFailed},
	} {
		p.Subject = "Petra Lang"
		if got := renderRoleDays(i18n.DeCH, View{RelatedID: "petra", Params: p}); got.What != want || got.Link != "/people/petra" || got.Topic == "" {
			t.Errorf("%+v, want %q", got, want)
		}
	}
}
