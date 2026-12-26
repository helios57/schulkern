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

// Module is a module of the catalog as the seed creates it (seed v4, slice 2A.2): its author is a
// teacher of the roster by last name; Subject is a name of Subjects; Workload is in tenths of a WS.
type Module struct {
	Code        string
	Title       string
	Subject     string
	Kind        epochsv1.ModuleKind
	Workload    int
	Owner       string
	Description string
}

const (
	guided      = epochsv1.ModuleKind_MODULE_KIND_GUIDED
	guidedTasks = epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS
	tasks       = epochsv1.ModuleKind_MODULE_KIND_TASKS
)

// Modules are the 16 modules of the catalog (UJ-14 preconditions, UJ-14.S14; the modules of Nora's
// Epoch 2 in UJ-02). Lukas Meier wrote the three wood workshops and two mathematics modules. No module
// has the subject Technik or none, so the first of them gets TEC-001 and MOD-001 (UJ-14.S1, E21). The
// codes follow from the order of creation.
var Modules = []Module{
	{"WER-001", "Holzwerkstatt I", "Werken", guided, 20, "Meier", "Wir lernen die Werkzeuge kennen und bauen eine kleine Kiste aus Fichtenholz."},
	{"WER-002", "Holzwerkstatt II", "Werken", guided, 20, "Meier", "Wir bauen ein eigenes Möbelstück aus Massivholz: planen, zuschneiden, verbinden, ölen."},
	{"WER-003", "Holzwerkstatt III", "Werken", guided, 20, "Meier", "Ein freies Werkstück mit Holzverbindungen, von der Skizze bis zur Oberfläche."},
	{"MAT-001", "Mathematik: Prozentrechnen", "Mathematik", guidedTasks, 15, "Meier", "Prozente, Rabatte und Zinsen im Alltag rechnen, mit Aufträgen für die Blockzeit."},
	{"MAT-002", "Geometrie: Dreiecke", "Mathematik", guided, 10, "Meier", "Dreiecke konstruieren, Winkel messen und Flächen berechnen."},
	{"GES-001", "Geschichte: Entdeckungen", "Geschichte", guidedTasks, 15, "Lang", "Die grossen Entdeckungsreisen und was sie für die Welt bedeuteten."},
	{"ENG-001", "Englisch A2", "Englisch", guidedTasks, 15, "Ryser", "Sprechen, lesen und schreiben auf Niveau A2."},
	{"FRA-001", "Französisch B1", "Französisch", guided, 15, "Ryser", "Gespräche und Texte auf Niveau B1."},
	{"GEO-001", "Geografie: Alpen", "Geografie", guidedTasks, 15, "Lang", "Entstehung, Klima und Leben in den Alpen."},
	{"DEU-001", "Deutsch: Erzählen", "Deutsch", guidedTasks, 15, "Lang", "Eigene Geschichten planen, schreiben und überarbeiten."},
	{"DEU-002", "Deutsch: Rechtschreibung", "Deutsch", guidedTasks, 15, "Lang", "Regeln der Rechtschreibung üben und sicher anwenden."},
	{"DEU-003", "Deutsch: Lesetagebuch", "Deutsch", tasks, 10, "Lang", "Ein Buch nach Wahl lesen und ein Lesetagebuch führen."},
	{"NAT-001", "Naturlehre: Wasser", "Naturlehre", guidedTasks, 15, "Hunziker", "Versuche rund ums Wasser: Dichte, Druck und Kreislauf."},
	{"THE-001", "Theater", "Theater", guided, 20, "Ryser", "Ein Stück einstudieren und am Ende der Epoche aufführen."},
	{"GST-001", "Töpfern", "Gestalten", guided, 10, "Ammann", "Gefässe aus Ton formen, glasieren und brennen."},
	{"GST-002", "Zeichnen", "Gestalten", guided, 10, "Ammann", "Zeichnen nach der Natur: Licht, Schatten und Perspektive."},
}

// writeModules creates the modules of the catalog through the module service's Create.
func writeModules(ctx context.Context, tx pgx.Tx, now time.Time) error {
	for _, m := range Modules {
		var subjectID, ownerID string
		if err := tx.QueryRow(ctx, `SELECT subject_id::text FROM subjects WHERE name = $1`, m.Subject).Scan(&subjectID); err != nil {
			return fmt.Errorf("module %s: subject: %w", m.Code, err)
		}
		t := TeacherNamed(m.Owner)
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2 AND roles & $3 <> 0`,
			t.FirstName, t.LastName, int32(authz.RoleTeacher)).
			Scan(&ownerID); err != nil {
			return fmt.Errorf("module %s: owner: %w", m.Code, err)
		}
		id, err := modules.Create(ctx, tx, now, ownerID, modules.Fields{
			Title: m.Title, SubjectID: subjectID, Kind: m.Kind, Workload: m.Workload, Description: m.Description,
		})
		if err != nil {
			return fmt.Errorf("module %s: %w", m.Code, err)
		}
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM modules WHERE module_id = $1::uuid`, id).Scan(&code); err != nil || code != m.Code {
			return fmt.Errorf("module %s got the code %q: %v", m.Code, code, err)
		}
	}
	return nil
}

// exportedModule is a module of the catalog in e2e/fixtures/seed.json; the owner by full name, the
// kind as the proto names it, the weekly hours in tenths.
type exportedModule struct {
	Code     string `json:"code"`
	Title    string `json:"title"`
	Subject  string `json:"subject"`
	Kind     string `json:"kind"`
	Workload int    `json:"workloadTenths"`
	Owner    string `json:"owner"`
}

func exportModules() []exportedModule {
	out := make([]exportedModule, 0, len(Modules))
	for _, m := range Modules {
		t := TeacherNamed(m.Owner)
		out = append(out, exportedModule{m.Code, m.Title, m.Subject, m.Kind.String(), m.Workload, t.FirstName + " " + t.LastName})
	}
	return out
}
