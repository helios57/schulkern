package safety

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of the notices, with the way to the page: whoever does not read the lists stays on hers, and a reader without numbers reads none.
func TestRenderAlarm(t *testing.T) {
	for _, c := range []struct {
		params notify.Params
		roles  authz.Role
		want   string
		link   string
	}{
		{notify.Params{Subject: alarmStarted, Before: "EMERGENCY|14:05|12.01.2027|Lernwil"}, authz.RoleTeacher, "Ernstfall in Lernwil seit 14:05. Geh zum Sammelplatz und hilf beim Zählen.", alarmPath("x")},
		{notify.Params{Subject: alarmStarted, Before: "DRILL|14:05|12.01.2027|"}, authz.RoleKitchenStaff, "Übung seit 14:05. Geh zum Sammelplatz und hilf beim Zählen.", notify.NotificationsPath},
		{notify.Params{Subject: alarmEnded, Before: "DRILL|14:05|12.01.2027|Lernwil", After: "0|0|0"}, authz.RoleTeacher, "Übung in Lernwil beendet: Auf deiner Liste sind alle da.", alarmPath("x")},
		{notify.Params{Subject: alarmEnded, Before: "DRILL|14:05|12.01.2027|Lernwil", After: "0|1|1"}, authz.RoleTeacher, "Übung in Lernwil beendet: 1 erwachsene Person und 1 Besuch fehlen.", alarmPath("x")},
		{notify.Params{Subject: alarmEnded, Before: "DRILL|14:05|12.01.2027|Lernwil"}, authz.RoleTeacher, "Übung in Lernwil beendet.", alarmPath("x")},
		{notify.Params{Subject: alarmEnded, Before: "DRILL|14:05|12.01.2027|Lernwil", After: "?"}, authz.RoleTeacher, "Übung in Lernwil beendet.", alarmPath("x")},
		{notify.Params{Subject: alarmNotEnded, Before: "DRILL|14:05|12.01.2027|Lernwil", After: "2|0|0"}, authz.RoleSchoolAdmin, "Übung in Lernwil vom 12.01.2027, 14:05, hat niemand beendet: 2 Kinder fehlen. Bitte sag, was war.", alarmPath("x")},
		{notify.Params{Subject: alarmNotEnded, Before: "DRILL|14:05|12.01.2027|Lernwil"}, authz.RoleSchoolAdmin, "Übung in Lernwil vom 12.01.2027, 14:05, hat niemand beendet. Bitte schau nach.", alarmPath("x")},
		{notify.Params{Before: "x"}, authz.RoleTeacher, "", alarmPath("x")},
	} {
		got := renderAlarm(i18n.DeCH, notify.View{RelatedID: "x", Params: c.params, Reader: authz.Subject{UserID: "u", Roles: c.roles}})
		if got.What != c.want || got.Link != c.link {
			t.Errorf("%v: %q to %s", c.params, got.What, got.Link)
		}
	}
}

func TestRenderMissing(t *testing.T) {
	julia := &notify.Student{FirstName: "Julia", LastName: "Widmer"}
	for _, c := range []struct {
		params notify.Params
		want   string
	}{
		{notify.Params{Subject: caseOpened}, "Julia Widmer fehlt nach der Übung in Lernwil, seit 14:21."},
		{notify.Params{Subject: caseParents, Before: "EMERGENCY|14:21|"}, "Julia fehlt nach dem Ernstfall, seit 14:21. Bitte antworte sofort, ob dein Kind bei dir ist."},
		{notify.Params{Subject: caseUndecided}, "Julia Widmer fehlt seit 14:21, und die Eltern wissen es noch nicht. Bitte entscheide jetzt."},
		{notify.Params{Subject: caseUnreached}, "Julia Widmer fehlt seit 14:21, und niemand von den Eltern konnte benachrichtigt werden. Bitte ruf sie an."},
		{notify.Params{Subject: caseUnseen, After: "|14:12"}, "Julia Widmer: Die Meldung von 14:12 wurde zurückgenommen."},
		{notify.Params{Subject: casePolice}, "Julia Widmer: Die Polizei ist informiert."},
		{notify.Params{Subject: casePoliceWait}, "Julia Widmer: Die Polizei ist informiert. Sollen es die Eltern jetzt erfahren?"},
		{notify.Params{Subject: caseWithParent, Message: "Urs Widmer"}, "Julia Widmer ist bei Urs Widmer. Der Fall bleibt offen, bis die Polizei abgesagt ist."},
		{notify.Params{Subject: caseSeen, After: "PRESENT|14:12", Message: "Lukas Meier"}, "Julia Widmer wurde am Sammelplatz gesehen, um 14:12, von Lukas Meier. Das kam erst jetzt an."},
		{notify.Params{Subject: caseSeen, After: "NOT_HERE|14:12", Message: "Lukas Meier"}, "Julia Widmer wurde um 14:12 als nicht anwesend gemeldet, von Lukas Meier. Das kam erst jetzt an."},
		{notify.Params{Subject: caseClosed, After: outcomeFound}, "Julia Widmer ist gefunden."},
		{notify.Params{Subject: caseClosed, After: outcomeFound + "|untold"}, "Julia Widmer ist gefunden. Die Eltern haben keinen Alarm erhalten."},
		{notify.Params{Subject: caseClosed, After: outcomeWithParent, Message: "Urs Widmer"}, "Julia Widmer ist bei Urs Widmer."},
	} {
		if c.params.Before == "" {
			c.params.Before = "DRILL|14:21|Lernwil"
		}
		if got := renderMissing(i18n.DeCH, notify.View{RelatedID: "x", Params: c.params, Student: julia}); got.What != c.want || got.Link != casePath("x") {
			t.Errorf("%v: %q to %s", c.params, got.What, got.Link)
		}
	}
	// Nothing of the child for whoever may not see her: the topic alone, as on a locked phone.
	if got := renderMissing(i18n.DeCH, notify.View{RelatedID: "x", Params: notify.Params{Subject: caseOpened, Before: "DRILL|14:21|Lernwil"}}); got.What != "" || got.Topic != "Wichtige Mitteilung der Schule" {
		t.Errorf("without the child: %v", got)
	}
}
