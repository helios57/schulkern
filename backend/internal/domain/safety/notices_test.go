package safety

import (
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of the notices, with the way to the page: whoever does not read the lists stays on hers, and a reader without numbers reads none.
func TestRenderAlarm(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
		{notify.Params{Subject: caseAgain}, "Julia Widmer fehlt wieder."},
		{notify.Params{Subject: casePolice}, "Julia Widmer: Die Polizei ist informiert."},
		{notify.Params{Subject: casePoliceWait}, "Julia Widmer: Die Polizei ist informiert. Sollen es die Eltern jetzt erfahren?"},
		{notify.Params{Subject: caseWithParent, Message: "Urs Widmer"}, "Julia Widmer ist bei Urs Widmer. Der Fall bleibt offen, bis die Polizei abgesagt ist."},
		{notify.Params{Subject: caseSeen, After: "PRESENT|14:12", Message: "Lukas Meier"}, "Julia Widmer wurde am Sammelplatz gesehen, um 14:12, von Lukas Meier. Das kam erst jetzt an."},
		{notify.Params{Subject: caseSeen, After: "NOT_HERE|14:12", Message: "Lukas Meier"}, "Julia Widmer wurde um 14:12 als nicht anwesend gemeldet, von Lukas Meier. Das kam erst jetzt an."},
		{notify.Params{Subject: caseSeen, After: "HERE|15:02", Message: "Petra Lang"}, "Julia Widmer ist da, um 15:02 abgehakt von Petra Lang. Der Fall bleibt offen, bis die Polizei abgesagt ist."},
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
	// Of every kind of case and both half-days: the parents, whoever is told first, and the office read the same as on the card, in four languages (REQ-CUST-SAFE-002).
	for _, c := range []struct {
		before          string
		parents, opened [4]string // de, fr, it, en
	}{
		{"ROLL_CALL1|08:30|", [4]string{"heute nicht in der Schule", "à l'école aujourd'hui", "oggi non è", "at school today"}, [4]string{"am Vormittag", "le matin", "la mattina", "in the morning"}},
		{"ROLL_CALL3|13:45|", [4]string{"am Nachmittag nicht in der Schule", "à l'école cet après-midi", "nel pomeriggio non è", "at school in the afternoon"}, [4]string{"am Nachmittag", "l'après-midi", "il pomeriggio", "in the afternoon"}},
		{"GONE|10:20|", [4]string{"seit 10:20 nicht mehr in der Klasse", "n'est plus dans la classe depuis 10:20", "10:20", "10:20"}, [4]string{"seit dem Check-in", "", "", ""}},
		{"DRILL|14:21|", [4]string{"nach der Übung, seit", "après l'exercice", "dopo l'esercitazione", "after the drill"}, [4]string{"nach der Übung, seit", "après l'exercice", "dopo l'esercitazione", "after the drill"}},
		{"DRILL|14:21|Lernwil", [4]string{"nach der Übung in Lernwil", "Lernwil", "Lernwil", "Lernwil"}, [4]string{"nach der Übung in Lernwil", "Lernwil", "Lernwil", "Lernwil"}},
		{"EMERGENCY|14:21|", [4]string{"nach dem Ernstfall, seit", "l'urgence", "l'emergenza", "after the emergency"}, [4]string{"nach dem Ernstfall, seit", "l'urgence", "l'emergenza", "after the emergency"}},
		{"EMERGENCY|14:21|Lernwil", [4]string{"nach dem Ernstfall in Lernwil", "Lernwil", "Lernwil", "Lernwil"}, [4]string{"nach dem Ernstfall in Lernwil", "Lernwil", "Lernwil", "Lernwil"}},
	} {
		for i, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			for what, want := range map[string]string{caseParents: c.parents[i], caseOpened: c.opened[i]} {
				got := renderMissing(l, notify.View{RelatedID: "x", Params: notify.Params{Subject: what, Before: c.before}, Student: julia})
				if !strings.Contains(got.What, want) || strings.Contains(got.What, "{") || !strings.Contains(got.What, "Julia") {
					t.Errorf("%s, %s, %s: %q without %q", c.before, l, what, got.What, want)
				}
				afternoon := []string{"Nachmittag", "après-midi", "pomeriggio", "afternoon"}[i]
				if strings.Contains(got.What, afternoon) != strings.HasPrefix(c.before, "ROLL_CALL3") {
					t.Errorf("%s, %s, %s speaks of the wrong half-day: %q", c.before, l, what, got.What)
				}
				// A push and the subject of an email are the topic alone.
				if got.Topic != i18n.T(l, i18n.NoticeTopicMissing, nil) || strings.Contains(got.Topic, "Julia") {
					t.Errorf("%s, %s: the topic %q", c.before, l, got.Topic)
				}
			}
		}
	}
	// Nothing of the child for whoever may not see her: the topic alone, as on a locked phone.
	if got := renderMissing(i18n.DeCH, notify.View{RelatedID: "x", Params: notify.Params{Subject: caseOpened, Before: "DRILL|14:21|Lernwil"}}); got.What != "" || got.Topic != "Wichtige Mitteilung der Schule" {
		t.Errorf("without the child: %v", got)
	}
}
