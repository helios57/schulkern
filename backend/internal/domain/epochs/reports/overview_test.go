package reports_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-02.S98: the enclosure of the year report has the numbers of the yearly evaluation of the same day: every module in the column of how it ended,
// without the one that does not count, also when the level shows such modules, and without Lernzeit. A level with feedback has none.
func TestOverview(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	s.take(nora, 3, mod{"A3", "Deutsch", "", 100}, upgraded)
	s.take(nora, 3, mod{"B3", "Mathematik", "", 120}, attended)
	s.take(nora, 3, mod{"C3", "Mathematik", "", 30}, missing)
	s.exec(`INSERT INTO level_evaluations (level_id, mode, shows_excluded_modules, updated_at) SELECT level_id, 'COMPLETION_SHEET', true, $1 FROM school_levels WHERE name = 'Orientierungsschule'`, s.clock.Now())
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE title = 'B3'`)
	s.at(2027, 7, 5)
	year := s.mustYear(nora)
	overview := evaluation.OfferingTexts{Table: reports.Overview}
	read := func(lang i18n.Locale) (names []string) {
		t.Helper()
		o, err := overview.Overview(context.Background(), s.pool, s.clock.Now(), lang, nora, year.YearId)
		if err != nil || o == nil {
			t.Fatalf("%v %v", o, err)
		}
		if len(o.Columns) != 6 || len(o.Epochs) == 0 {
			t.Fatalf("%v", o)
		}
		counted := 0
		for _, e := range o.Epochs {
			names = append(names, e.Name+": "+e.Share)
			counted += len(e.Rows)
			for _, r := range e.Rows {
				if r.Module == "B3" || r.Module == "Lernzeit" {
					t.Errorf("%s stands in the table", r.Module)
				}
				if lang == i18n.DeCH && r.Module == "A3" && (r.Cells != [4]string{1: "10"} || r.Subject != "Deutsch") {
					t.Errorf("%v", r)
				}
			}
		}
		if counted != int(year.Figures.Modules) {
			t.Errorf("%d modules, the evaluation has %d", counted, year.Figures.Modules)
		}
		return append(names, o.Total)
	}
	if got := read(i18n.DeCH); got[1] != "Epoche 2: 93 % der WS abgeschlossen (19 von 20,5 WS)" || got[2] != "Epoche 3: 77 % der WS abgeschlossen (10 von 13 WS)" {
		t.Errorf("%q", got)
	}
	read(i18n.FrCH)
	s.exec(`UPDATE level_evaluations SET mode = 'FEEDBACK'`)
	if o, err := overview.Overview(context.Background(), s.pool, s.clock.Now(), i18n.DeCH, nora, year.YearId); o != nil || err != nil {
		t.Errorf("a level with feedback: %v %v", o, err)
	}
}
