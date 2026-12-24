package printouts_test

import (
	"fmt"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The statistics as PDFs (slice 2G.4; UJ-16.S17, S18, S77; board StatisticsPdf).

func statPeriod(epoch string) *epochsv1.StatisticsPeriod {
	return &epochsv1.StatisticsPeriod{YearId: "y", YearFirst: day(2026, 8, 17), YearLast: day(2027, 7, 2), EpochId: epoch,
		Epochs: []*epochsv1.Epoch{epochProto(1, day(2026, 8, 17), day(2026, 10, 9)), epochProto(2, day(2026, 10, 26), day(2026, 12, 18))}}
}

func groupStatistics() *epochsv1.Statistics {
	row := func(name, class string, f *epochsv1.ReportFigures, st epochsv1.TargetStanding) *epochsv1.StatisticsRow {
		r := &epochsv1.StatisticsRow{StudentId: name, Name: name, ClassName: class, CoachName: "Lukas Meier", Figures: f, AverageCompletedTenths: f.CompletedTenths, AverageEnrolledTenths: f.EnrolledTenths, AveragedEpochs: 1}
		if !f.ByModules {
			r.Target = &epochsv1.ReportTarget{MinTenths: 220, MaxTenths: 240, Standing: st}
		}
		return r
	}
	under, reached, open := epochsv1.TargetStanding_TARGET_STANDING_UNDER, epochsv1.TargetStanding_TARGET_STANDING_REACHED, epochsv1.TargetStanding_TARGET_STANDING_OPEN
	return &epochsv1.Statistics{State: epochsv1.ReportState_REPORT_STATE_ENDED, AsOf: day(2026, 12, 19), Rows: []*epochsv1.StatisticsRow{
		row("Nora Keller", "OS 8", &epochsv1.ReportFigures{Modules: 14, NotCompletedModules: 1, EnrolledTenths: 205, CompletedTenths: 190}, under),
		row("Finn Gerber", "OS 8", &epochsv1.ReportFigures{Modules: 14, EnrolledTenths: 230, CompletedTenths: 230}, reached),
		row("Jonas Flury", "OS 9", &epochsv1.ReportFigures{Modules: 9, OpenModules: 2, EnrolledTenths: 145, CompletedTenths: 100}, open),
		row("Mael Wyss", "4. Klasse", &epochsv1.ReportFigures{ByModules: true, Modules: 5, CompletedModules: 4, NotCompletedModules: 1}, 0)},
		Feedback: []*epochsv1.FeedbackStatistics{{StudentId: "l", Name: "Leo Keller", ClassName: "3. Klasse", CoachName: "Lukas Meier", Offerings: 4, Written: 3}},
		Summary: &epochsv1.StatisticsSummary{Students: 4, WithHours: 3, Averaged: 3, AverageCompletedTenths: 173, AverageEnrolledTenths: 193, Judged: 2, BelowTarget: []string{"Nora Keller"},
			NotCompletedModules: 2, NotCompletedStudents: 2}}
}

func TestGroupOverview(t *testing.T) {
	lukas := &epochsv1.StatisticsCoach{UserId: "u", Name: "Lukas Meier", Coachees: 5}
	doc := printouts.GroupOverview(newContext(i18n.DeCH), lukas, statPeriod("e2"), groupStatistics(), nil)
	golden(t, "statistics-group", doc)
	all := lines(doc)
	noCut(t, all)
	has(t, all, "Gruppenübersicht Epoche 2", "5 Coachees", "3 mit Wochenstunden", "17,3 WS", "Ø 19,3 WS eingeschrieben", "1 von 2", "Module von 2 Lernenden", "unter dem Ziel", "im Ziel",
		"noch offen", "ohne Ziel", "4 von 5 Modulen", "– · 2 offen", "Mit Rückmeldung (keine Abschlüsse, kein Ziel)", "3 von 4")

	st := groupStatistics()
	st.State, st.Feedback, st.Summary = epochsv1.ReportState_REPORT_STATE_RUNNING, nil, &epochsv1.StatisticsSummary{Students: 4, WithHours: 3, OpenModules: 2}
	lukas.Coachees = 1
	all = lines(printouts.GroupOverview(newContext(i18n.DeCH), lukas, statPeriod(""), st, nil))
	has(t, all, "Gruppenübersicht Schuljahr 2026/27", "1 Coachee", "Vorläufig · Stand 19.12.2026", "2 offen", "19 (Ø 19)", "nach dem Ende der Epoche")
	if count(all, "0 WS") != 0 {
		t.Error("an average of nobody")
	}
	if count(all, "Mit Rückmeldung (keine Abschlüsse, kein Ziel)") != 0 {
		t.Error("a table of nobody")
	}
	st.Rows, st.Summary = nil, &epochsv1.StatisticsSummary{}
	has(t, lines(printouts.GroupOverview(newContext(i18n.FrCH), lukas, statPeriod("e2"), st, nil)), "pas de modules")

	// A group whose modules have no weekly hours: no average and no target, and not one that comes later.
	mael := groupStatistics().Rows[3]
	st = &epochsv1.Statistics{State: epochsv1.ReportState_REPORT_STATE_ENDED, AsOf: day(2026, 12, 19), Rows: []*epochsv1.StatisticsRow{mael},
		Summary: &epochsv1.StatisticsSummary{Students: 1, NotCompletedModules: 1, NotCompletedStudents: 1}}
	all = lines(printouts.GroupOverview(newContext(i18n.DeCH), lukas, statPeriod("e2"), st, nil))
	if count(all, "ohne Wochenstunden") != 2 || count(all, "nach dem Ende der Epoche") != 0 || count(all, "mit Wochenstunden") != 0 {
		t.Errorf("without weekly hours: %q", all)
	}
}

// Every report of the file begins on its own page with its own page numbers.
func TestReportsOfAGroup(t *testing.T) {
	list := make([]*epochsv1.EpochReport, 3)
	for i := range list {
		list[i] = norasReport()
		list[i].Name = fmt.Sprintf("Kind %d", i)
	}
	first, last := day(2026, 8, 17), day(2027, 7, 2)
	doc := printouts.EpochReports(newContext(i18n.DeCH), list, first, last)
	if all := lines(doc); pageCount(doc) != 3 || count(all, "Seite 1 von 1") != 3 || count(all, "Kind 1") != 1 {
		t.Errorf("%d pages", pageCount(doc))
	}
	years := []*epochsv1.YearReport{year(), year()}
	if doc = printouts.YearReports(newContext(i18n.DeCH), years); count(lines(doc), "Jahresauswertung 2026/27") != 2 {
		t.Error("two year reports")
	}
}
