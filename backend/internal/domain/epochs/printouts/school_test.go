package printouts_test

import (
	"fmt"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The statistics of the school as a PDF (slice 2G.6; UJ-17.S56, S109; board StatisticsPdf).
func TestSchoolStatistics(t *testing.T) {
	st := &epochsv1.SchoolStatistics{Period: statPeriod("e2"), Statistics: groupStatistics(), Subjects: []*epochsv1.SubjectStatistics{
		{Name: "Deutsch", Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SUBJECT, Offerings: 6, Figures: &epochsv1.ReportFigures{Modules: 25, CompletedModules: 23, NotCompletedModules: 1, OpenModules: 1, EnrolledTenths: 380, CompletedTenths: 360}},
		{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_NONE, Offerings: 2, Figures: &epochsv1.ReportFigures{ByModules: true, Modules: 5, CompletedModules: 5}},
		{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SELF, Figures: &epochsv1.ReportFigures{Modules: 3, CompletedModules: 3, EnrolledTenths: 45, CompletedTenths: 45}}}}
	st.Statistics.Rows[0].Withdrawn = 1
	people := printouts.SchoolStatistics(newContext(i18n.DeCH), st, []string{"OS 7", "OS 8"}, false)
	golden(t, "statistics-school", people)
	all := lines(people)
	noCut(t, all)
	has(t, all, "Schulstatistik Epoche 2, pro Person", "OS 7, OS 8", "4 Schülerinnen und Schüler · dazu 1 mit Rückmeldung", "Nora Keller", "Lukas Meier", "Leo Keller")
	subjects := printouts.SchoolStatistics(newContext(i18n.DeCH), st, nil, true)
	golden(t, "statistics-subjects", subjects)
	all = lines(subjects)
	noCut(t, all)
	has(t, all, "Schulstatistik Epoche 2, pro Fach", "Alle", "Deutsch", "25", "23", "1 · 1 offen", "36", "ohne Fach", "Selbstmodule")
	if count(all, "Leo Keller") != 0 {
		t.Error("the view per subject names nobody")
	}
	st.Subjects, st.Statistics.Rows = nil, nil
	for _, bySubject := range []bool{false, true} {
		has(t, lines(printouts.SchoolStatistics(newContext(i18n.DeCH), st, []string{"6. Klasse"}, bySubject)), "Keine Auswertung für diese Klassenstufen.")
	}
	// A school with many students goes over many pages and stays small.
	for i := range 400 {
		r := groupStatistics().Rows[0]
		r.Name = fmt.Sprintf("Kind %03d", i)
		st.Statistics.Rows = append(st.Statistics.Rows, r)
	}
	doc := printouts.SchoolStatistics(newContext(i18n.DeCH), st, nil, false)
	if len(doc) > 150<<10 || pageCount(doc) < 8 {
		t.Errorf("%d bytes on %d pages", len(doc), pageCount(doc))
	}
}
