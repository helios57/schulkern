package notify

import (
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of a coach's deputy (slice 2D.19; UJ-17.S81, E60, E61): the deputy and the coach, the family with the child's
// first name, the coachee herself, a change with the old dates and the removal.
func TestRenderDeputy(t *testing.T) {
	text := func(kind string, st *Student, p Params) string {
		return renderDeputy(i18n.DeCH, View{Kind: kind, Params: p, Student: st}).What
	}
	p := Params{Subject: "Petra Lang", Message: "Lukas Meier", After: "2026-11-02|2026-11-13"}
	nora := &Student{FirstName: "Nora", LastName: "Keller"}
	own := &Student{FirstName: "Nora"}
	own.Sight.Own = true
	changed := func(before, after string) Params {
		return Params{Subject: "Petra Lang", Message: "Lukas Meier", Before: before, After: after}
	}
	for i, c := range []struct{ got, want string }{
		{text(KindCoachDeputy, nil, p), "Petra Lang vertritt Lukas Meier im Coaching vom 02.11. bis 13.11.2026."},
		{text(KindCoachDeputyFamily, nora, p), "Vom 02.11. bis 13.11.2026 vertritt Petra Lang Lukas Meier als Coach von Nora."},
		{text(KindCoachDeputyFamily, own, p), "Vom 02.11. bis 13.11.2026 vertritt Petra Lang Lukas Meier als deinen Coach."},
		{text(KindCoachDeputy, nil, changed("2026-11-02|2026-11-13", "2026-11-02|2026-11-06")),
			"Die Stellvertretung von Petra Lang für Lukas Meier gilt neu vom 02.11. bis 06.11.2026 (bisher bis 13.11.2026)."},
		{text(KindCoachDeputyFamily, nora, changed("2026-11-02|2026-11-13", "2026-11-02|2026-11-06")),
			"Die Stellvertretung von Petra Lang für Lukas Meier als Coach von Nora gilt neu vom 02.11. bis 06.11.2026 (bisher bis 13.11.2026)."},
		{text(KindCoachDeputyFamily, own, changed("2026-11-02|2026-11-13", "2026-11-03|2026-11-13")),
			"Die Stellvertretung von Petra Lang für Lukas Meier als deinen Coach gilt neu vom 03.11. bis 13.11.2026 (bisher ab 02.11.2026)."},
		{text(KindCoachDeputy, nil, changed("2026-12-28|2027-01-08", "2026-12-30|2027-01-06")),
			"Die Stellvertretung von Petra Lang für Lukas Meier gilt neu vom 30.12.2026 bis 06.01.2027 (bisher 28.12.2026 bis 08.01.2027)."},
		{text(KindCoachDeputyFamily, nora, Params{Subject: "Petra Lang", Message: "Lukas Meier"}),
			"Die Stellvertretung von Petra Lang für Lukas Meier ist beendet. Coach ist wieder Lukas Meier."},
		{text(KindCoachDeputyFamily, nora, changed("2026-11-02|2026-11-13", "")), "Die Stellvertretung von Petra Lang für Lukas Meier vom 02.11. bis 13.11.2026 findet nicht statt."},
	} {
		if c.got != c.want {
			t.Fatalf("%d: got %q, want %q", i, c.got, c.want)
		}
	}
	if from, to := DeputyDays("bad"); from != "bad" || to != "" {
		t.Fatalf("a malformed period: %q %q", from, to)
	}
	if got := renderDeputy(i18n.DeCH, View{Kind: KindCoachDeputy, Params: p}); got.Topic != "Stellvertretung im Coaching" || got.Link != "/" {
		t.Fatalf("topic %+v", got)
	}
	// The neutral email (and the push) carries the topic alone, which takes no parameter: it never names a child.
	for _, kind := range []string{KindCoachDeputy, KindCoachDeputyFamily} {
		for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			if topic := i18n.T(l, topics[kind], map[string]string{"student": "Nora"}); topic == "" || strings.Contains(topic, "Nora") || strings.Contains(topic, "{") {
				t.Fatalf("the topic of %s in %s: %q", kind, l, topic)
			}
		}
	}
}
