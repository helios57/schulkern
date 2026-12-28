package notify

import (
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of an exit (slice 5C.3; UJ-11.S4, S41): the leaver reads her own, the successor hers, a former successor that
// she is none any more; what is handed over is a list with one and more; and those of a recovery (slice 5C.2).
func TestRenderExit(t *testing.T) {
	reader := func(id string) authz.Subject { return authz.Subject{UserID: id} }
	exit := func(who string, p Params) Text {
		p.Subject, p.From = "Lukas Meier", first(p.From, "Petra Lang")
		return renderExit(i18n.DeCH, View{Kind: KindStaffExit, RelatedID: "lukas", Reader: reader(who), Params: p})
	}
	handover := func(after string) string {
		return renderHandover(i18n.DeCH, View{Kind: KindStaffHandover, Params: Params{Subject: "Lukas Meier", After: after}}).What
	}
	fallback := func(reason, after string) string {
		return renderHandover(i18n.DeCH, View{Kind: KindStaffHandover, RelatedID: "lukas", Params: Params{Subject: "Lukas Meier", After: after, Before: reason, From: "Petra Lang"}}).What
	}
	recovery := func(after string) string {
		return renderRecovery(i18n.DeCH, View{Kind: KindRecoveryDecided, Params: Params{Subject: "Lukas Meier", After: after}}).What
	}
	own := func(after string) string {
		return renderOwnRecovery(i18n.DeCH, View{Kind: KindRecoveryOwn, Params: Params{After: after}}).What
	}
	const old, new = "2027-01-15", "2027-01-29"
	for i, c := range []struct{ got, want string }{
		{exit("lukas", Params{After: old}).What, "Geplant auf 15.01.2027, 23:59. Petra Lang übernimmt deine Aufgaben"},
		{exit("lukas", Params{Before: old, After: new}).What, "Geplant auf 15.01.2027 → 29.01.2027, 23:59. Petra Lang übernimmt deine Aufgaben"},
		{exit("lukas", Params{Before: old}).What, "Geplant auf 15.01.2027 → aufgehoben"},
		{exit("lukas", Params{Before: old, After: "2027-01-16", From: ExitOnlyAdmin}).What,
			"Verschoben auf 16.01.2027: Du bist die einzige Person mit der Rolle Schuladministration. Gib die Rolle zuerst jemand anderem"},
		{exit("karin", Params{Before: old, After: "2027-01-16", From: ExitOnlyAdmin}).What,
			"Verschoben auf 16.01.2027: Lukas Meier ist die einzige Person mit der Rolle Schuladministration, die im Moment handeln kann"},
		{exit("karin", Params{After: old, From: ExitAccessOpen}).What,
			"Der Zugang konnte am 15.01.2027 um 23:59 nicht beendet werden. Sperre das Konto jetzt auf der Personenseite und plane den Austritt neu"},
		{exit("petra", Params{After: old}).What, "Geplant auf 15.01.2027. Du bist die Nachfolge"},
		{exit("petra", Params{Before: old, After: old}).What, "Geplant auf 15.01.2027. Du bist die Nachfolge"},
		{exit("petra", Params{Before: old, After: new}).What, "Geplant auf 15.01.2027 → 29.01.2027. Du bist die Nachfolge"},
		{exit("petra", Params{Before: old}).What, "Geplant auf 15.01.2027 → aufgehoben. Du übernimmst nichts"},
		{exit("andrea", Params{Before: old, After: ExitReplaced}).What, "Die Nachfolge übernimmt jetzt Petra Lang, nicht mehr du"},
		{handover("classes=1;coachees=10;offerings=6"), "Du übernimmst 1 Klassenleitung, 10 Coachees und 6 Angebote"},
		{handover("coachees=1"), "Du übernimmst 1 Coachee"},
		{handover("modules=1;deputies=2;offerings=1"), "Du übernimmst 1 Angebot, 1 Modul und 2 Stellvertretungen"},
		{handover("sheets=1"), "Du übernimmst 1 offener Abschlussbogen"},
		{fallback(HandoverLocked, "coachees=2"), "Du übernimmst 2 Coachees, weil Petra Lang kein aktives Konto hat"},
		{fallback(HandoverGone, "coachees=2"), "Du übernimmst 2 Coachees, weil Petra Lang nicht mehr zum Team gehört"},
		{fallback(HandoverFailed, "coachees=2"), "Du übernimmst 2 Coachees, weil es nicht an Petra Lang übergeben werden konnte"},
		{fallback(HandoverOpen, "coachees=2;modules=1"), "Noch offen: 2 Coachees und 1 Modul. Bestimme auf der Personenseite, wer übernimmt"},
		{fallback(HandoverOpen, ""), "Noch offen. Bestimme auf der Personenseite, wer übernimmt"},
		{handover(""), "Du bist die Nachfolge. Es war nichts zu übergeben"},
		{recovery(""), "Für Lukas Meier eröffnet, wartet auf deine Bewilligung"},
		{recovery("APPROVED"), "Für Lukas Meier: offen → bewilligt, der Link ist unterwegs"},
		{recovery("DECLINED"), "Für Lukas Meier: offen → abgelehnt"},
		{recovery("REPLACED"), "Für Lukas Meier: von einer anderen Person neu eröffnet"},
		{recovery("EXPIRED"), "Für Lukas Meier: nach 24 Stunden ohne Entscheid beendet"},
		{recovery("CLOSED"), "Für Lukas Meier: beendet, weil sich ein Konto oder eine Rolle geändert hat"},
		{own(""), "Für dein Konto wurde eine Wiederherstellung eröffnet. Warst du das nicht? Melde es sofort dem Sekretariat."},
		{own("ENDED"), "Die Wiederherstellung deines Kontos wurde nicht bewilligt und ist beendet. An deinem Zugang hat sich nichts geändert."},
		{own("ENDED_LOCKED"), "Die Wiederherstellung deines Kontos wurde nicht bewilligt und ist beendet."},
	} {
		if c.got != c.want {
			t.Errorf("%d: got %q, want %q", i, c.got, c.want)
		}
	}
	if a, b := exit("lukas", Params{After: old}), exit("petra", Params{After: old}); a.Topic != "Dein Austritt" || b.Topic != "Austritt von Lukas Meier" {
		t.Errorf("topics %q and %q", a.Topic, b.Topic)
	}
	nora := &Student{FirstName: "Nora", LastName: "Keller"}
	left := renderCoach(i18n.DeCH, View{Student: nora, Params: Params{Before: "Lukas Meier", After: "Petra Lang", Subject: CoachLeaves}}).What
	if !strings.HasSuffix(left, "Lukas Meier → Petra Lang. Lukas Meier verlässt die Schule. Petra Lang übernimmt.") {
		t.Errorf("the coach who leaves: %q", left)
	}
	// The neutral email carries the topic alone: it names nobody, in every language.
	for _, kind := range []string{KindStaffExit, KindStaffHandover, KindRecoveryOpened, KindRecoveryDecided, KindRecoveryOwn} {
		for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			if topic := i18n.T(l, topics[kind], nil); topic == "" || strings.Contains(topic, "{") {
				t.Errorf("the topic of %s in %s: %q", kind, l, topic)
			}
		}
	}
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
