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
	"In «%s» haben wir viel ausprobiert, zusammen gelacht und voneinander gelernt.",
	"Die Gruppe von «%s» hat gut zusammengearbeitet. Alle haben einander geholfen, und die Zeit ist schnell vergangen.",
	"Wir haben in «%s» klein angefangen und jede Woche etwas Neues dazugelernt. Zum Abschluss haben wir gemeinsam zurückgeschaut.",
	"«%s» hat den Kindern sichtlich Freude gemacht. Besonders beliebt war die freie Zeit zum Ausprobieren am Ende jeder Lektion.",
	"In «%s» war es oft lustig und manchmal ganz still vor Konzentration. Wir haben gemeinsam Regeln gefunden, die gut funktioniert haben.",
	"Bei «%s» sind die Kinder mit vielen Fragen gekommen und mit eigenen Antworten gegangen. Die letzte Lektion war ein schöner Abschluss.",
}

// Personal sentences: how the child took part, what happened in the module (feedbackOfModule), and a closing one for some.
var (
	feedbackOpenings = []string{
		"%s hat mit viel Freude mitgemacht.", "%s war von Anfang an mit Eifer dabei.", "%s war ruhig und sorgfältig bei der Sache.",
		"%s hat viele eigene Ideen eingebracht.", "%s hat sich in der Gruppe eingelebt und anderen geholfen.",
		"%s hat am Anfang gezögert und ist dann richtig aufgetaut.", "%s hat neugierig gefragt und vieles selber ausprobiert.",
		"%s hat nicht aufgegeben, wenn etwas schwierig war.", "%s hat sich jede Woche auf die Gruppe gefreut.",
		"%s hat aufmerksam zugehört und gut mitgedacht.",
	}
	feedbackClosings = []string{
		"Das hat mich sehr gefreut.", "Der Stolz war am Schluss gut zu sehen.", "Zu zweit hat das besonders gut geklappt.",
		"Beim Zuhören im Kreis hat ab und zu eine Erinnerung geholfen.", "An langen Tagen hat eine kurze Pause geholfen.",
		"Das eigene Tempo hat gut gepasst.", "Die anderen Kinder haben gerne mit %s zusammengearbeitet.", "Das Aufräumen hat fast immer ohne Aufforderung geklappt.",
	}
	feedbackOfModule = map[string][]string{
		"Zeichnen":                       {"Die Schatten auf dem Blatt sind gut gelungen.", "Beim genauen Hinschauen sind viele Einzelheiten aufs Papier gekommen.", "Das Skizzenheft war am Schluss voll."},
		"Töpfern":                        {"Die Schale aus Ton hat den Brand gut überstanden.", "Das Formen mit den Händen ging immer leichter.", "Die Glasur war mit Bedacht gewählt."},
		"Naturlehre: Wasser":             {"Das Vermuten vor jedem Versuch hat besonders Spass gemacht.", "Der Weg des Wassers war gut erklärt.", "Beim Schwimmen und Sinken hat fast jede Vermutung gestimmt."},
		"Deutsch: Erzählen":              {"Die eigene Geschichte war spannend erzählt.", "Beim Überarbeiten sind schöne Sätze dazugekommen.", "Die Figuren der Geschichte waren lebendig beschrieben."},
		"Deutsch: Lesetagebuch":          {"Das Buch war gut gewählt und wurde bis zum Schluss gelesen.", "Im Lesetagebuch standen eigene Gedanken und kleine Bilder.", "Die liebste Stelle hat allen gefallen."},
		"Geografie: Alpen":               {"Auf der Karte waren die Pässe bald gefunden.", "Die Fragen zu Bergen und Gletschern waren klug.", "Das Bild vom Leben auf der Alp war gut beschrieben."},
		"Biologie: Wald":                 {"Fünf Bäume waren am Schluss am Blatt zu erkennen.", "Im Wald ist kaum eine Spur unentdeckt geblieben.", "Die Beobachtungen im Heft waren genau."},
		"Theater: Bühnenbild":            {"Die gemalte Kulisse hat dem Stück gutgetan.", "Die Requisiten waren mit viel Fantasie gebaut.", "Beim Malen der grossen Wände war Ausdauer gefragt, und sie war da."},
		"Malen mit Acryl":                {"Die Farben waren mit Bedacht gemischt.", "Das Bild auf der Leinwand hatte eine ganz eigene Stimmung.", "Der Mut zu grossen Flächen hat sich gelohnt."},
		"Textiles Gestalten":             {"Die Nähte sind gerade und sauber geworden.", "Das selber genähte Stück wurde gleich gebraucht.", "Der Umgang mit Nadel und Faden wurde immer sicherer."},
		"Linoldruck":                     {"Das Motiv war klar geschnitten und sauber gedruckt.", "Beim Drucken in zwei Farben war Geduld gefragt, und sie war da.", "Aus dem Linol ist eine kleine Serie entstanden."},
		"Sport: Ballspiele":              {"Fairness war beim Spielen immer zu sehen.", "Auch nach einem verlorenen Spiel blieb die Laune gut.", "Das Zuspiel wurde von Woche zu Woche genauer."},
		"Sport: Tanzen":                  {"Die Schritte sassen am Schluss fast von allein.", "Für die gemeinsame Choreografie kamen gute Vorschläge.", "Beim Vortanzen war viel Mut zu sehen."},
		"Yoga und Entspannung":           {"Das ruhige Atmen ist immer besser gelungen.", "Die Übungen auf der Matte wurden sicherer.", "In der stillen Zeit am Schluss war es wirklich still."},
		"Gestalten: Comic zeichnen":      {"Die Figuren im Comic waren sofort wiederzuerkennen.", "Die Bildgeschichte hatte einen lustigen Schluss.", "In den Sprechblasen stand genau das Richtige."},
		"Projekt: Schulgarten":           {"Das eigene Beet war immer gut gepflegt.", "Die ersten Radieschen wurden stolz geerntet.", "Das Giessen ging nie vergessen."},
		"Singen und Rhythmus":            {"Die Lieder waren bald auswendig gelernt.", "Beim Klatschen im Takt war gutes Hören gefragt, und es gelang.", "Die Trommel war das liebste Instrument."},
		"Geschichten hören und spielen":  {"Beim Nachspielen war die Rolle mit Herz gespielt.", "Die Geschichte wurde zu Hause weitererzählt.", "Vor dem Publikum war viel Mut zu sehen."},
		"Spiele erfinden":                {"Das eigene Brettspiel wurde in jeder Pause gespielt.", "Die Regeln waren gut überlegt.", "Beim Basteln der Spielfiguren kamen immer neue Ideen."},
		"Zahlen entdecken":               {"Das Rechnen mit Material ist immer leichter gefallen.", "Die Lösungswege waren gut erklärt.", "Auch knifflige Aufgaben wurden mit Geduld gelöst."},
		"Buchstaben und Wörter":          {"Viele neue Wörter sind dazugekommen.", "Beim Reimen gab es viel zu lachen.", "Beim Vorlesen der Karten war die Stimme klar und deutlich."},
		"Papierwerkstatt":                {"Die gefalteten Tiere haben das ganze Fensterbrett gefüllt.", "Das selber geschöpfte Papier ist schön geworden.", "Beim Schneiden und Kleben wurde sehr genau gearbeitet."},
		"Tiere und ihre Spuren":          {"Draussen ist kaum eine Spur unentdeckt geblieben.", "Das Raten, wer hier war, hat besonders Spass gemacht.", "Die Spuren waren im Heft gut gezeichnet."},
		"Bauen mit Holz und Karton":      {"Das gebaute Haus stand fest und gerade.", "Der eigene Plan hat bis zum Schluss gehalten.", "Der Umgang mit Säge und Leim wurde immer sicherer."},
		"Forschen mit Luft und Magneten": {"Die Versuche waren genau beobachtet.", "Was der Magnet anzieht, war bald herausgefunden.", "Das Papierflugzeug wurde so lange verbessert, bis es flog."},
		"Bewegung und Spiel":             {"Im Parcours wurden die Sprünge mutiger.", "Beim Fangen war immer Platz für die Kleineren.", "Die Regeln der Spiele wurden gut eingehalten."},
		"Märchen aus aller Welt":         {"Das liebste Märchen wurde als Bild gemalt.", "Beim Zuhören war es ganz still.", "Beim Vergleichen der Märchen sind kluge Dinge aufgefallen."},
		"Unser Dorf":                     {"Der gezeichnete Schulweg hat auf der Karte gestimmt.", "Unterwegs sind viele Einzelheiten aufgefallen.", "Auf dem Dorfplatz wurden gute Fragen gestellt."},
	}
)

// yearTexts are the texts of a year summary, about one module the child took in one epoch; %[1]s is the first name, %[2]s the title of the module.
var yearTexts = []string{
	"%[1]s hat in «%[2]s» Schritt für Schritt dazugelernt und das Gelernte auch ausserhalb des Moduls gezeigt. Am Anfang brauchte es noch Hilfe, am Schluss gelang vieles allein.",
	"In «%[2]s» war %[1]s mit Ausdauer dabei. Von Woche zu Woche kam mehr Sicherheit dazu, und die Freude daran ist geblieben.",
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
	text := from(feedbackOpenings, turn) + " " + from(feedbackOfModule[m.Title], turn)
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
	svc := evaluation.NewServiceOn(alone{y.tx}, y.at(at), y.log, plans.PlanFor, nil)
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
