package printouts_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The reports as PDFs (slice 2G.2; UJ-02.S11, S12, E13, UJ-15.S69; boards ReportPdf and ReportYearPdf). The figures come in the message; the
// tests of the package reports check them.

const (
	doneStatus     = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	upgradeStatus  = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE
	attendedStatus = epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED
	notStatus      = epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
	missingStatus  = epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING
	openStatus     = epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED
)

func day(y, m, d int) *commonv1.LocalDate {
	return catalog.DateProto(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC))
}

func epochProto(n int, from, to *commonv1.LocalDate) *epochsv1.Epoch {
	return &epochsv1.Epoch{Id: fmt.Sprint("e", n), Number: int32(n), Dates: &epochsv1.EpochDates{FirstDay: from, LastDay: to}}
}

func module(title, subject string, ws int32, st epochsv1.CompletionStatus, comment string) *epochsv1.ReportModule {
	return &epochsv1.ReportModule{Title: title, SubjectName: subject, WorkloadTenths: ws, Status: st, Comment: comment, Teachers: "Petra Lang",
		Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED}
}

// norasReport is Epoch 2 of Nora: 7.5 of 9 WS.
func norasReport() *epochsv1.EpochReport {
	holz := module("Holzwerkstatt II", "Werken", 20, doneStatus, "Sorgfältig gearbeitet, die Zinken sitzen sauber.")
	holz.TestsPercent, holz.AssignmentsPercent = proto.Int32(85), proto.Int32(90)
	self := module("Solar-Wetterstation", "", 15, doneStatus, "Die Station läuft seit November ohne Ausfall. Als Nächstes die Messwerte in einer Tabelle auswerten und mit denen der Schulwetterstation vergleichen, dann im Coaching zeigen.")
	self.SelfModuleId, self.Kind = "s1", epochsv1.ModuleKind_MODULE_KIND_SELF
	return &epochsv1.EpochReport{StudentId: "n", FirstName: "Nora", Name: "Nora Keller", ClassName: "OS 8", CoachName: "Lukas Meier",
		Epoch: epochProto(2, day(2026, 10, 26), day(2026, 12, 18)), State: epochsv1.ReportState_REPORT_STATE_ENDED, AsOf: day(2026, 12, 19),
		Modules: []*epochsv1.ReportModule{holz, module("Chor", "Musik", 10, attendedStatus, ""), module("Kunst", "", 15, upgradeStatus, ""),
			module("Deutsch: Rechtschreibung", "Deutsch", 15, notStatus, "Drei Aufträge fehlen, der Abschlusstest liegt unter dem Ziel."), self,
			module("Wald", "", 0, doneStatus, "")},
		Uncounted: []*epochsv1.UncountedModule{{Title: "Schulband", Reason: epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN, WorkloadTenths: 10, EndedOn: day(2026, 11, 10)},
			{Title: "Robotik-Labor", Reason: epochsv1.UncountedReason_UNCOUNTED_REASON_TRIAL}, {Title: "Lernzeit", Reason: epochsv1.UncountedReason_UNCOUNTED_REASON_STUDY_TIME}},
		Figures: &epochsv1.ReportFigures{Modules: 6, CompletedModules: 5, NotCompletedModules: 1, EnrolledTenths: 75, CompletedTenths: 60, NotCompletedTenths: 15, Percent: 80},
		Target:  &epochsv1.ReportTarget{MinTenths: 220, MaxTenths: 240, Individual: true, Standing: epochsv1.TargetStanding_TARGET_STANDING_UNDER, MissingTenths: 160},
		Subjects: []*epochsv1.SubjectFigures{{Name: "Werken", Colour: 2, Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SUBJECT, Figures: &epochsv1.ReportFigures{EnrolledTenths: 20, CompletedTenths: 20}},
			{Name: "Deutsch", Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SUBJECT, Figures: &epochsv1.ReportFigures{EnrolledTenths: 15}},
			{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_NONE, Figures: &epochsv1.ReportFigures{EnrolledTenths: 15, CompletedTenths: 15}},
			{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SELF, Figures: &epochsv1.ReportFigures{EnrolledTenths: 15, CompletedTenths: 15}}}}
}

func TestEpochReport(t *testing.T) {
	first, last := day(2026, 8, 17), day(2027, 7, 2)
	r := norasReport()
	doc := printouts.EpochReport(newContext(i18n.DeCH), r, first, last)
	golden(t, "report-epoch", doc)
	all := lines(doc)
	if count(all, "Bemerkung des Coachs") != 0 {
		t.Error("a heading without a remark")
	}
	noCut(t, all)
	has(t, all, "Epochenauswertung Epoche 2", "Spiel Schule · Schuljahr 2026/27 · 26.10.2026–18.12.2026", "22–24 WS (Eigene Vorgabe)", "7,5 WS", "6 WS", "1,5 WS nicht abgeschlossen",
		"5 von 6", "80 %", "16 WS unter dem Ziel", "Besucht", "Abgeschlossen mit Upgrade", "ohne Fach", "85 %", "90 %", "Rückmeldungen der Lehrpersonen", "0 von 1,5", "Seite 1 von 1")

	// The remark stands in a box with its writer and the day, at the length it may have (slice 2G.3); an account that is gone has no name.
	r.Remark = &epochsv1.CoachRemark{Text: strings.Repeat("Rechtschreibung in Epoche 3 nachholen. ", 12), ByName: "Lukas Meier", WrittenOn: day(2026, 12, 19)}
	doc = printouts.EpochReport(newContext(i18n.DeCH), r, first, last)
	golden(t, "report-remark", doc)
	has(t, lines(doc), "Bemerkung des Coachs", "Lukas Meier · 19.12.2026")
	r.Remark.ByName = ""
	has(t, lines(printouts.EpochReport(newContext(i18n.FrCH), r, first, last)), "Remarque du coach", "19.12.2026")
	r.Remark = nil

	// While the epoch runs it is preliminary, names what is open, and the target is not judged; the target is met later.
	r.State = epochsv1.ReportState_REPORT_STATE_RUNNING
	r.Modules[3].Status, r.Modules[3].Comment = openStatus, ""
	r.Figures.NotCompletedModules, r.Figures.NotCompletedTenths, r.Figures.OpenModules, r.Figures.OpenTenths = 0, 0, 1, 15
	r.Target.Standing = epochsv1.TargetStanding_TARGET_STANDING_OPEN
	all = lines(printouts.EpochReport(newContext(i18n.DeCH), r, first, last))
	has(t, all, "Vorläufig · Stand 19.12.2026", "Offene Abschlüsse", "Deutsch: Rechtschreibung. Die Zahlen können sich noch ändern.", "Offen", "1,5 WS offen", "nach dem Ende der Epoche")

	r = norasReport()
	r.Target.Standing, r.Modules = epochsv1.TargetStanding_TARGET_STANDING_REACHED, r.Modules[:1]
	r.Figures = &epochsv1.ReportFigures{Modules: 1, CompletedModules: 1, EnrolledTenths: 20, CompletedTenths: 20, Percent: 100}
	has(t, lines(printouts.EpochReport(newContext(i18n.En), r, first, last)), "Report of epoch 2", "1 module", "Page 1 of 1")
	has(t, lines(printouts.EpochReport(newContext(i18n.FrCH), r, first, last)), "Bilan de l’époque 2", "objectif atteint", "tout est terminé")
	has(t, lines(printouts.EpochReport(newContext(i18n.ItCH), r, first, last)), "Pagina 1 di 1")
}

// UJ-15.S69: modules without weekly hours count as modules, without a column WS and without a target.
func TestEpochReport_modules(t *testing.T) {
	r := norasReport()
	r.Target = nil
	r.Modules = []*epochsv1.ReportModule{module("Kochen", "", 0, doneStatus, ""), module("Werken", "", 0, missingStatus, "Das Vogelhaus ist noch nicht fertig."), module("Malen", "", 0, openStatus, "")}
	r.Figures = &epochsv1.ReportFigures{ByModules: true, Modules: 3, CompletedModules: 1, NotCompletedModules: 1, OpenModules: 1, Percent: 33}
	r.Subjects = []*epochsv1.SubjectFigures{{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_NONE, Figures: &epochsv1.ReportFigures{Modules: 3, CompletedModules: 1}}}
	all := lines(printouts.EpochReport(newContext(i18n.DeCH), r, day(2026, 8, 17), day(2027, 7, 2)))
	has(t, all, "3 Module", "ohne Wochenstunden", "1 von 3", "1 offen · 1 nicht abgeschlossen", "33 %", "1 von 3 Modulen", "LK oder Produkt fehlt", "Module nach Fach (abgeschlossen von eingeschrieben)")
	for _, l := range []string{"WS", "Ziel"} {
		if count(all, l) != 0 {
			t.Errorf("the line %q", l)
		}
	}
}

// A report of many modules and long comments goes on to further pages, each with the head of the table and its number.
func TestEpochReport_long(t *testing.T) {
	r := norasReport()
	for i := range 70 {
		r.Modules = append(r.Modules, module(fmt.Sprintf("Modul mit einem langen Titel über zwei Zeilen %02d", i), "Geografie", 10, notStatus, "Es fehlt der letzte Teil der Arbeit, die Zusammenfassung und das Bild."))
	}
	doc := printouts.EpochReport(newContext(i18n.DeCH), r, day(2026, 8, 17), day(2027, 7, 2))
	all, pages := lines(doc), pageCount(doc)
	if pages < 4 || count(all, "Modulform") < 2 || count(all, fmt.Sprintf("Seite %d von %d", pages, pages)) != 1 {
		t.Errorf("%d pages, the head of the table %d times", pages, count(all, "Modulform"))
	}
}

func year() *epochsv1.YearReport {
	r := norasReport()
	of := func(n int, from, to *commonv1.LocalDate, st epochsv1.ReportState) *epochsv1.YearEpoch {
		return &epochsv1.YearEpoch{Epoch: epochProto(n, from, to), State: st, HasReport: true, Figures: r.Figures, Target: r.Target, Modules: r.Modules, Uncounted: r.Uncounted}
	}
	ended := epochsv1.ReportState_REPORT_STATE_ENDED
	first := of(1, day(2026, 8, 17), day(2026, 10, 9), ended)
	first.Target = &epochsv1.ReportTarget{MinTenths: 160, MaxTenths: 180, Standing: epochsv1.TargetStanding_TARGET_STANDING_REACHED}
	feedback := &epochsv1.YearEpoch{Epoch: epochProto(3, day(2027, 1, 4), day(2027, 2, 19)), State: ended}
	running := of(4, day(2027, 3, 1), day(2027, 4, 23), epochsv1.ReportState_REPORT_STATE_RUNNING)
	planned := of(5, day(2027, 5, 3), day(2027, 7, 2), epochsv1.ReportState_REPORT_STATE_PLANNED)
	return &epochsv1.YearReport{StudentId: "n", FirstName: "Nora", Name: "Nora Keller", ClassName: "OS 8", CoachName: "Lukas Meier", YearId: "y", YearFirst: day(2026, 8, 17),
		YearLast: day(2027, 7, 2), AsOf: day(2027, 3, 8), Epochs: []*epochsv1.YearEpoch{first, of(2, day(2026, 10, 26), day(2026, 12, 18), ended), feedback, running, planned},
		Figures: &epochsv1.ReportFigures{Modules: 18, CompletedModules: 15, NotCompletedModules: 3, EnrolledTenths: 225, CompletedTenths: 180, NotCompletedTenths: 45, Percent: 80},
		Target:  &epochsv1.ReportTarget{MinTenths: 190, MaxTenths: 210, Standing: epochsv1.TargetStanding_TARGET_STANDING_UNDER, MissingTenths: 130}, AverageTenths: 60, Subjects: r.Subjects}
}

func TestYearReport(t *testing.T) {
	r := year()
	r.Explanation = catalog.OverviewSettings{PassPercent: 60}.Shown(i18n.DeCH, "Spiel-Schule")
	doc := printouts.YearReport(newContext(i18n.DeCH), r)
	golden(t, "report-year", doc)
	all := lines(doc)
	noCut(t, all)
	has(t, all, "Jahresauswertung 2026/27", "Vorläufig · Stand 08.03.2027", "Ø pro Epoche", "Schuljahr bisher", "keine Auswertung", "Alle Module im Schuljahr",
		"13 WS unter dem Ziel", "Nicht abgeschlossene Module", "geplant", "nicht abgeschl.", "Erklärungen zur Modulabschluss-Übersicht")
	r.Complete = true
	for _, y := range r.Epochs {
		y.State = epochsv1.ReportState_REPORT_STATE_ENDED
	}
	all = lines(printouts.YearReport(newContext(i18n.DeCH), r))
	has(t, all, "Ganzes Schuljahr")
	if count(all, "Vorläufig · Stand 08.03.2027") != 0 {
		t.Error("a year that is over is not preliminary")
	}
	// Without weekly hours the year counts modules.
	r.Target, r.AverageTenths = nil, 0
	r.Figures = &epochsv1.ReportFigures{ByModules: true, Modules: 5, CompletedModules: 4, NotCompletedModules: 1, Percent: 80}
	r.Epochs = r.Epochs[1:3]
	r.Epochs[0].Figures, r.Epochs[0].Target = r.Figures, nil
	r.Epochs[0].Modules = []*epochsv1.ReportModule{module("Kochen", "", 0, doneStatus, ""), module("Malen", "", 0, attendedStatus, "")}
	has(t, lines(printouts.YearReport(newContext(i18n.DeCH), r)), "80 % der Module abgeschlossen (4 von 5)", "ohne WS", "5 Module")
}

// UJ-02.S118: an epoch longer than a page begins below the heading of the lists, whose page is not left empty; one that fits a page is never broken.
func TestYearReport_long(t *testing.T) {
	r := year()
	short := r.Epochs[1]
	long := &epochsv1.YearEpoch{Epoch: r.Epochs[0].Epoch, State: r.Epochs[0].State, HasReport: true, Figures: r.Figures}
	for i := range 90 {
		long.Modules = append(long.Modules, module(fmt.Sprintf("Langes Modul %02d", i), "Geografie", 10, doneStatus, ""))
	}
	r.Epochs = []*epochsv1.YearEpoch{long, short}
	doc := pdftest.Plain(printouts.YearReport(newContext(i18n.DeCH), r))
	page := func(want string) int {
		for i, p := range bytes.Split(doc, []byte("endstream")) {
			if slices.Contains(linesIn(p), want) {
				return i
			}
		}
		t.Fatalf("%q is nowhere", want)
		return -1
	}
	head, first, last := page("Alle Module im Schuljahr"), page("Langes Modul 00 · Geografie"), page("Langes Modul 89 · Geografie")
	if first != head || last == head {
		t.Errorf("the heading on part %d, the long epoch from %d to %d", head, first, last)
	}
}
