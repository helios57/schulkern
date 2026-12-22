package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The catalog of the demo (REQ-TECH-QA-011): the 16 modules of Modules plus the ones below, so a
// school year of offerings has variety. They exist only on a demo or test instance (Reset), never in
// the fixture template, which keeps the world the journeys were written against.

const (
	selfStudy = epochsv1.ModuleKind_MODULE_KIND_SELF
	studyTime = epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME
	offer     = epochsv1.ModuleKind_MODULE_KIND_OFFER
)

// StudyTimeTitle is the module of the study-time offerings: one per module window of every epoch.
const StudyTimeTitle = "Lernzeit"

// demoModule is a module of the demo catalog. Grades is a GRADE_RANGE rule (0 0 for none), Requires
// the title of a module that is a PREREQUISITE, Agreement the AGREEMENT rule; Own offers it at an own
// time (afternoon) instead of in windows; Max and Min limit its offerings.
type demoModule struct {
	Title       string
	Subject     string
	Kind        epochsv1.ModuleKind
	Workload    int
	Owner       string
	Description string
	Goals       []string
	Topics      []string
	Grades      [2]int
	Requires    string
	Agreement   bool
	Own         bool
	// NotCounted marks it *Zählt nicht in der Auswertung*.
	NotCounted bool
	Max, Min   int
}

// demoModules are the modules added to the catalog, in the order of creation (the codes continue the
// numbering of each subject). Authors are the teachers of the roster; the study-time module has no
// subject.
var demoModules = []demoModule{
	{Title: "Mathematik: Algebra", Subject: "Mathematik", Kind: guided, Workload: 20, Owner: "Meier", Description: "Terme, Gleichungen und Formeln sicher umformen.",
		Goals: []string{"Terme vereinfachen", "Gleichungen lösen", "Formeln umstellen"}, Topics: []string{"Terme", "Gleichungen", "Formeln"}},
	{Title: "Mathematik: Funktionen", Subject: "Mathematik", Kind: guided, Workload: 15, Owner: "Meier", Description: "Lineare Funktionen zeichnen und im Alltag lesen.",
		Goals: []string{"Wertetabellen erstellen", "Graphen zeichnen", "Steigung deuten"}, Requires: "Mathematik: Algebra", Grades: [2]int{9, 11}},
	{Title: "Mathematik: Wahrscheinlichkeit", Subject: "Mathematik", Kind: tasks, Workload: 10, Owner: "Meier", Description: "Zufall und Statistik mit Würfeln, Karten und Umfragen.",
		Goals: []string{"Häufigkeiten auswerten", "Wahrscheinlichkeiten berechnen"}},
	{Title: "Mathematik: Knobeln", Subject: "Mathematik", Kind: selfStudy, Workload: 10, Owner: "Meier", Description: "Logikrätsel und Denkaufgaben in der eigenen Zeit lösen."},
	{Title: "Metallwerkstatt", Subject: "Werken", Kind: guided, Workload: 20, Owner: "Meier", Description: "Feilen, bohren und löten: ein Schlüsselbrett aus Metall.",
		Goals: []string{"Sicher mit Werkzeug arbeiten", "Metall bearbeiten", "Ein Werkstück planen"}, Topics: []string{"Schlüsselbrett", "Windlicht"}, Grades: [2]int{8, 11}, Max: 8, Min: 4},
	{Title: "Elektronik: Lichterkette", Subject: "Werken", Kind: guided, Workload: 15, Owner: "Meier", Description: "Einen Stromkreis löten und eine Lichterkette bauen.",
		Goals: []string{"Schaltpläne lesen", "Bauteile löten"}, Max: 10},
	{Title: "Holzwerkstatt: Drechseln", Subject: "Werken", Kind: guided, Workload: 20, Owner: "Meier", Description: "An der Drechselbank Schalen und Stifte formen.",
		Requires: "Holzwerkstatt II", Max: 6, Min: 3},
	{Title: "Robotik", Subject: "Technik", Kind: guided, Workload: 20, Owner: "Hunziker", Description: "Roboter bauen und programmieren, bis sie einen Parcours schaffen.",
		Goals: []string{"Sensoren auslesen", "Motoren steuern", "Einen Ablauf programmieren"}, Topics: []string{"Linienfolger", "Hindernislauf"}, Agreement: true, Max: 8, Min: 4},
	{Title: "Programmieren mit Scratch", Subject: "Technik", Kind: guidedTasks, Workload: 15, Owner: "Hunziker", Description: "Spiele und Animationen mit Blöcken programmieren.",
		Goals: []string{"Schleifen und Bedingungen einsetzen", "Ein kleines Spiel bauen"}},
	{Title: "Programmieren: Python", Subject: "Technik", Kind: guidedTasks, Workload: 15, Owner: "Hunziker", Description: "Die ersten Programme in Python schreiben und testen.",
		Requires: "Programmieren mit Scratch", Grades: [2]int{9, 11}},
	{Title: "Digitale Medien", Subject: "Technik", Kind: tasks, Workload: 10, Owner: "Hunziker", Description: "Recherchieren, quellenkritisch lesen und eigene Beiträge gestalten."},
	{Title: "Naturlehre: Strom", Subject: "Naturlehre", Kind: guidedTasks, Workload: 15, Owner: "Hunziker", Description: "Stromkreise, Spannung und Widerstand im Versuch.",
		Goals: []string{"Stromkreise aufbauen", "Spannung und Strom messen"}},
	{Title: "Naturlehre: Chemie im Alltag", Subject: "Naturlehre", Kind: guidedTasks, Workload: 15, Owner: "Hunziker", Description: "Säuren, Laugen und Reaktionen in Küche und Haushalt.",
		Goals: []string{"Stoffe untersuchen", "Reaktionen beschreiben"}, Grades: [2]int{9, 11}},
	{Title: "Biologie: Wald", Subject: "Naturlehre", Kind: guided, Workload: 15, Owner: "Hunziker", Description: "Lebensraum Wald erkunden: Bäume, Pilze und Tiere.",
		Topics: []string{"Bäume", "Boden", "Waldtiere"}},
	{Title: "Astronomie", Subject: "Naturlehre", Kind: selfStudy, Workload: 10, Owner: "Hunziker", Description: "Sterne, Planeten und Raumfahrt mit eigenem Projekt."},
	{Title: "Deutsch: Zeitung", Subject: "Deutsch", Kind: guided, Workload: 15, Owner: "Lang", Description: "Eine Klassenzeitung planen, schreiben und layouten.",
		Goals: []string{"Berichte schreiben", "Interviews führen", "Texte redigieren"}},
	{Title: "Deutsch: Debattieren", Subject: "Deutsch", Kind: guided, Workload: 15, Owner: "Lang", Description: "Argumente sammeln und in der Debatte vertreten.",
		Goals: []string{"Argumentieren", "Zuhören und Erwidern"}, Grades: [2]int{9, 11}},
	{Title: "Deutsch: Gedichte", Subject: "Deutsch", Kind: tasks, Workload: 10, Owner: "Lang", Description: "Gedichte lesen, auswendig lernen und selber schreiben."},
	{Title: "Deutsch: Bewerbung schreiben", Subject: "Deutsch", Kind: guidedTasks, Workload: 10, Owner: "Lang", Description: "Lebenslauf und Bewerbungsschreiben für die Schnupperlehre.",
		Grades: [2]int{10, 11}},
	{Title: "Geschichte: Schweiz im Mittelalter", Subject: "Geschichte", Kind: guidedTasks, Workload: 15, Owner: "Lang", Description: "Burgen, Städte und Bünde: wie die Schweiz entstand.",
		Topics: []string{"Burgen", "Städte", "Bünde"}},
	{Title: "Geschichte: Das 20. Jahrhundert", Subject: "Geschichte", Kind: guided, Workload: 15, Owner: "Lang", Description: "Zwei Weltkriege, Neutralität und der Alltag der Grosseltern.",
		Grades: [2]int{9, 11}},
	{Title: "Geografie: Klima", Subject: "Geografie", Kind: guidedTasks, Workload: 15, Owner: "Lang", Description: "Wetter, Klima und Klimawandel messen und verstehen."},
	{Title: "Geografie: Karten lesen", Subject: "Geografie", Kind: guided, Workload: 10, Owner: "Lang", Description: "Mit Karte und Kompass im Gelände zurechtfinden.", Own: true},
	{Title: "Englisch B1", Subject: "Englisch", Kind: guidedTasks, Workload: 15, Owner: "Ryser", Description: "Texte und Gespräche auf Niveau B1.", Requires: "Englisch A2"},
	{Title: "English Conversation", Subject: "Englisch", Kind: guided, Workload: 10, Owner: "Ryser", Description: "Frei sprechen über Alltag, Musik und Filme."},
	{Title: "Englisch: Filme", Subject: "Englisch", Kind: tasks, Workload: 10, Owner: "Ryser", Description: "Englische Filme schauen und besprechen."},
	{Title: "Französisch A2", Subject: "Französisch", Kind: guidedTasks, Workload: 15, Owner: "Ryser", Description: "Einfache Gespräche und Texte auf Niveau A2."},
	{Title: "Französisch B2", Subject: "Französisch", Kind: guidedTasks, Workload: 15, Owner: "Ryser", Description: "Sicher sprechen und schreiben auf Niveau B2.", Requires: "Französisch B1",
		Grades: [2]int{10, 11}},
	{Title: "Theater: Improvisation", Subject: "Theater", Kind: guided, Workload: 15, Owner: "Ryser", Description: "Szenen ohne Text spielen und aufeinander reagieren.", Own: true},
	{Title: "Theater: Bühnenbild", Subject: "Theater", Kind: guided, Workload: 10, Owner: "Ryser", Description: "Kulissen und Requisiten für ein Stück entwerfen und bauen."},
	{Title: "Malen mit Acryl", Subject: "Gestalten", Kind: guided, Workload: 15, Owner: "Ammann", Description: "Farbmischen, Komposition und ein eigenes Bild auf Leinwand.",
		Topics: []string{"Landschaft", "Porträt"}},
	{Title: "Fotografie", Subject: "Gestalten", Kind: guided, Workload: 15, Owner: "Ammann", Description: "Bildaufbau, Licht und Bildbearbeitung.", Own: true, Max: 12},
	{Title: "Textiles Gestalten", Subject: "Gestalten", Kind: guided, Workload: 15, Owner: "Ammann", Description: "Nähen, sticken und färben: ein eigenes Stück entsteht."},
	{Title: "Linoldruck", Subject: "Gestalten", Kind: guided, Workload: 10, Owner: "Ammann", Description: "Motive schneiden und drucken."},
	{Title: "Sport: Ballspiele", Subject: "Sport", Kind: guided, Workload: 10, Owner: "Hofer", Description: "Fussball, Basketball und Volleyball im Wechsel."},
	{Title: "Sport: Klettern", Subject: "Sport", Kind: guided, Workload: 15, Owner: "Hofer", Description: "Sichern, klettern und Vertrauen aufbauen.", Agreement: true, Own: true, Max: 10, Min: 4},
	{Title: "Sport: Schwimmen", Subject: "Sport", Kind: guided, Workload: 10, Owner: "Hofer", Description: "Technik und Ausdauer im Hallenbad.", Own: true},
	{Title: "Sport: Tanzen", Subject: "Sport", Kind: guided, Workload: 10, Owner: "Hofer", Description: "Choreografien zu Pop und Volkstanz."},
	{Title: "Yoga und Entspannung", Subject: "Sport", Kind: guided, Workload: 10, Owner: "Hofer", Description: "Dehnen, atmen und zur Ruhe kommen."},
	{Title: "Kochen und Backen", Subject: "", Kind: guided, Workload: 20, Owner: "Hofer", Description: "Saisonal kochen und backen in der Schulküche.",
		Goals: []string{"Hygiene und Sicherheit in der Küche", "Rezepte umsetzen"}, Agreement: true, Max: 8, Min: 4},
	{Title: "Projekt: Schülerfirma", Subject: "", Kind: guidedTasks, Workload: 20, Owner: "Hofer", Description: "Ein Produkt entwickeln, herstellen und am Markt verkaufen.",
		Grades: [2]int{9, 11}},
	{Title: StudyTimeTitle, Subject: "", Kind: studyTime, Workload: 0, Owner: "Hofer", Description: "Ruhige Zeit zum Üben, Lesen und Aufholen.", NotCounted: true},
}

// demoRules are the rules of modules of Modules (the 16 of the fixtures stay without any there).
var demoRules = []demoModule{
	{Title: "Holzwerkstatt II", Requires: "Holzwerkstatt I"},
	{Title: "Holzwerkstatt III", Requires: "Holzwerkstatt II"},
	{Title: "Französisch B1", Grades: [2]int{9, 11}},
	{Title: "Theater", Agreement: true},
}

// demoLimits are the places of the offerings of modules of Modules: maximum, minimum.
var demoLimits = map[string][2]int{"Holzwerkstatt I": {8, 4}, "Holzwerkstatt II": {8, 4}, "Holzwerkstatt III": {6, 3}, "Töpfern": {10, 4}, "Theater": {14, 6}}

// demoTopics are the topics of offerings of modules of Modules, one per epoch in turn.
var demoTopics = map[string][]string{
	"Holzwerkstatt I": {"Kiste", "Vogelhaus"}, "Holzwerkstatt II": {"Hocker", "Regal"}, "Geschichte: Entdeckungen": {"Seewege", "Handel"},
	"Naturlehre: Wasser": {"Dichte", "Wasserkreislauf"}, "Theater": {"Komödie", "Schattentheater"}, "Töpfern": {"Schalen", "Tiere"},
}

// rulesOf is the rules of the module as the rule service takes them; ids names the modules by title.
func (m demoModule) rules(ids map[string]string) ([]*epochsv1.ModuleRule, error) {
	var out []*epochsv1.ModuleRule
	if m.Grades != ([2]int{}) {
		out = append(out, &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_GRADE_RANGE, GradeFrom: int32(m.Grades[0]), GradeTo: int32(m.Grades[1])})
	}
	if m.Requires != "" {
		id, ok := ids[m.Requires]
		if !ok {
			return nil, fmt.Errorf("module %s: the required module %q does not exist", m.Title, m.Requires)
		}
		out = append(out, &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_PREREQUISITE, RequiredModuleId: id})
	}
	if m.Agreement {
		out = append(out, &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_AGREEMENT})
	}
	return out, nil
}

// writeDemoModules adds the demo modules and the rules of the catalog (modules.Create, modules.SetRules)
// and returns the ID of every module of the catalog by its title.
func writeDemoModules(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT title, module_id::text FROM modules`)
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for rows.Next() {
		var title, id string
		if err := rows.Scan(&title, &id); err != nil {
			return nil, err
		}
		ids[title] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, m := range demoModules {
		var subjectID, ownerID string
		if m.Subject != "" {
			if err := tx.QueryRow(ctx, `SELECT subject_id::text FROM subjects WHERE name = $1`, m.Subject).Scan(&subjectID); err != nil {
				return nil, fmt.Errorf("module %s: subject: %w", m.Title, err)
			}
		}
		t := TeacherNamed(m.Owner)
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2 AND roles & $3 <> 0`,
			t.FirstName, t.LastName, int32(authz.RoleTeacher)).Scan(&ownerID); err != nil {
			return nil, fmt.Errorf("module %s: owner: %w", m.Title, err)
		}
		id, err := modules.Create(ctx, tx, now, ownerID, modules.Fields{
			Title: m.Title, SubjectID: subjectID, Kind: m.Kind, Workload: m.Workload, Description: m.Description, LearningGoals: m.Goals,
			CompletionCriteria: completion(m), Excluded: &m.NotCounted,
		})
		if err != nil {
			return nil, fmt.Errorf("module %s: %w", m.Title, err)
		}
		ids[m.Title] = id
	}
	// The rules last: a prerequisite names a module that exists.
	for _, m := range append(append([]demoModule{}, demoRules...), demoModules...) {
		rules, err := m.rules(ids)
		if err != nil {
			return nil, err
		}
		if len(rules) == 0 {
			continue
		}
		if err := modules.SetRules(ctx, tx, now, ids[m.Title], rules); err != nil {
			return nil, fmt.Errorf("module %s: rules: %w", m.Title, err)
		}
	}
	return ids, nil
}

// completion is the completion criterion of a module with a pass mark (guided modules with tasks).
func completion(m demoModule) string {
	if m.Kind == guidedTasks || m.Kind == tasks {
		return "Die Aufgaben sind bearbeitet und besprochen."
	}
	return ""
}
