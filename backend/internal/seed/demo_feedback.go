package seed

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The feedbacks of the demo (REQ-TECH-QA-011, REQ-CUST-ACAD-051, REQ-CUST-ACAD-052): what the teachers wrote to the children of the
// *Basisstufe* and the *Mittelstufe*. UI German in the past tense, invented, about work and play only; %s is the first name, and no
// sentence needs a pronoun for the child.

// generalFeedbacks are the general part of an offering; %s is the title of the module.
var generalFeedbacks = []string{
	"In «%s» haben wir viel ausprobiert, zusammen gelacht und am Schluss gezeigt, was entstanden ist.",
	"Die Gruppe von «%s» hat gut zusammengearbeitet. Alle haben einander geholfen, und die Zeit ist schnell vergangen.",
	"Wir haben in «%s» klein angefangen und jede Woche etwas Neues dazugelernt. Zum Abschluss haben die Kinder ihre Arbeiten den anderen Klassen gezeigt.",
	"«%s» hat den Kindern sichtlich Freude gemacht. Besonders beliebt war die freie Zeit zum Ausprobieren am Ende jeder Lektion.",
	"In «%s» war es manchmal laut und oft sehr konzentriert. Wir haben gemeinsam Regeln gefunden, die gut funktioniert haben.",
	"Bei «%s» sind die Kinder mit vielen Fragen gekommen und mit eigenen Antworten gegangen. Das gemeinsame Anschauen der Ergebnisse war ein schöner Abschluss.",
}

// Personal sentences: how the child took part, what happened in the subject (feedbackOfSubject), and a closing one for some.
var (
	feedbackOpenings = []string{
		"%s hat mit viel Freude mitgemacht.", "%s war von Anfang an mit Eifer dabei.", "%s hat ruhig und sorgfältig gearbeitet.",
		"%s hat viele eigene Ideen eingebracht.", "%s hat sich in der Gruppe eingelebt und anderen geholfen.",
		"%s hat am Anfang gezögert und ist dann richtig aufgetaut.", "%s hat neugierig gefragt und vieles selber ausprobiert.",
		"%s hat auch bei schwierigen Aufgaben nicht aufgegeben.", "%s hat sich jede Woche auf die Gruppe gefreut.",
		"%s hat aufmerksam zugehört und gut mitgedacht.",
	}
	feedbackClosings = []string{
		"Das hat mich sehr gefreut.", "Der Stolz auf das Ergebnis war am Schluss gut zu sehen.", "Zu zweit hat das besonders gut geklappt.",
		"Beim Zuhören im Kreis hat ab und zu eine Erinnerung geholfen.", "Bei längeren Aufgaben hat eine kurze Pause geholfen.",
		"Das eigene Tempo hat gut gepasst.", "Die anderen Kinder haben gerne mit %s zusammengearbeitet.", "Das Aufräumen hat fast immer ohne Aufforderung geklappt.",
	}
	feedbackOfSubject = map[string][]string{
		"Gestalten":  {"Es sind schöne, eigene Arbeiten entstanden.", "Farben und Material waren mit Bedacht gewählt.", "Das fertige Werk hat in der Ausstellung viel Lob bekommen."},
		"Werken":     {"Das Werkstück ist sauber gelungen.", "Der Umgang mit dem Werkzeug wurde von Woche zu Woche sicherer.", "Der eigene Plan hat bis zum Schluss gehalten."},
		"Naturlehre": {"Die Beobachtungen waren genau und gut beschrieben.", "Das Vermuten vor jedem Versuch hat besonders Spass gemacht.", "Draussen ist kaum eine Spur unentdeckt geblieben."},
		"Deutsch":    {"Die eigene Geschichte war spannend erzählt.", "Beim Vorlesen war die Stimme klar und deutlich.", "Viele neue Wörter sind dazugekommen."},
		"Mathematik": {"Das Rechnen mit Material ist immer leichter gefallen.", "Die Lösungswege waren gut erklärt.", "Auch knifflige Aufgaben wurden mit Geduld gelöst."},
		"Geografie":  {"Der gezeichnete Weg hat auf der Karte gestimmt.", "Unterwegs sind viele Einzelheiten aufgefallen.", "Die Fragen zu Bergen und Flüssen waren klug."},
		"Sport":      {"Die Bewegungen wurden sicherer und mutiger.", "Fairness war beim Spielen immer zu sehen.", "Auch nach einem verlorenen Spiel blieb die Laune gut."},
		"Theater":    {"Auf der Bühne war viel Mut zu sehen.", "Die Rolle war mit Herz gespielt.", "Die eigenen Ideen haben dem Stück gutgetan."},
		"":           {"Kleine Aufträge wurden zuverlässig erledigt.", "Die gemeinsame Arbeit hat sichtbar Spass gemacht.", "Neues ist schnell gelungen."},
	}
)

// yearTexts are the texts of a year summary; %[1]s is the first name, %[2]s the title of the module.
var yearTexts = []string{
	"%[1]s hat in «%[2]s» Schritt für Schritt dazugelernt und das Gelernte auch ausserhalb des Moduls gezeigt. Am Anfang brauchte es noch Hilfe, am Schluss gelang vieles allein.",
	"In «%[2]s» war %[1]s mit Ausdauer dabei. Die Arbeiten wurden im Lauf des Jahres genauer, und die Freude daran ist geblieben.",
	"%[1]s hat «%[2]s» mit eigenen Ideen bereichert und in der Gruppe Verantwortung übernommen. Das war für alle ein Gewinn.",
}

// turnOf is where the texts of a name begin; the same name always gives the same ones.
func turnOf(name string) int {
	h := fnv.New32a()
	h.Write([]byte(name))
	return int(h.Sum32() % 1000)
}

// personalFeedback is the nth text that the teachers wrote to a child in the year: two or three sentences. The sentences take turns, so
// none comes twice in an epoch.
func personalFeedback(p pupil, m *entry, n int) string {
	turn := turnOf(p.name) + n
	from := func(list []string, i int) string { return strings.ReplaceAll(list[i%len(list)], "%s", p.first) }
	text := from(feedbackOpenings, turn) + " " + from(feedbackOfSubject[m.Subject], turn)
	if turn%2 == 0 {
		text += " " + from(feedbackClosings, turn/2)
	}
	return text
}

// feedback writes the feedback of an offering to its participants as its teacher.
func (y *year) feedback(svc *evaluation.Service, e catalog.Epoch, s *spec, group []pupil) error {
	general := generalFeedbacks[turnOf(fmt.Sprintf("%s/%s/%d", s.e.Title, s.group, e.Number))%len(generalFeedbacks)]
	req := &epochsv1.SaveOfferingFeedbackRequest{IdempotencyKey: y.key(), OfferingId: s.id,
		GeneralText: proto.String(fmt.Sprintf(general, s.e.Title))}
	for _, p := range group {
		req.Entries = append(req.Entries, &epochsv1.FeedbackEntry{StudentId: p.studentID, Text: personalFeedback(p, s.e, y.written[p.studentID])})
		y.written[p.studentID]++
	}
	_, err := svc.SaveOfferingFeedback(y.teacher(s.teacher), req)
	return err
}

// summaries writes one year summary for each child whose level prints them in the *Jahresbericht*, about the first module she took, by
// its teacher. They can be written from the first day of the year's last epoch on, so an earlier reset writes none.
func (y *year) summaries(eps []catalog.Epoch, pupils []pupil) error {
	last := eps[len(eps)-1]
	at := catalog.StartOf(last.First, 14).Add(15 * time.Hour)
	if y.now.Before(at) {
		at = y.now
	}
	if catalog.Day(at).Before(last.First) {
		return nil
	}
	var ids []string
	for _, p := range pupils {
		ids = append(ids, p.studentID)
	}
	modes, err := evaluation.ModesIn(y.ctx, y.tx, at, last, ids...)
	if err != nil {
		return err
	}
	svc := evaluation.NewServiceOn(y.tx, y.at(at), y.log, plans.PlanFor)
	for i, p := range pupils {
		if modes.Of(p.studentID) != evaluation.ModeYearReport {
			continue
		}
		s := y.first[p.studentID]
		if s == nil {
			continue
		}
		if _, err := svc.SaveYearSummary(y.teacher(s.teacher), &epochsv1.SaveYearSummaryRequest{IdempotencyKey: y.key(), StudentId: p.studentID,
			ModuleId: y.modules[s.e.Title], AcademicYearId: last.YearID, Text: fmt.Sprintf(yearTexts[i%len(yearTexts)], p.first, s.e.Title)}); err != nil {
			return fmt.Errorf("the year summary of %s: %w", p.name, err)
		}
	}
	return nil
}
