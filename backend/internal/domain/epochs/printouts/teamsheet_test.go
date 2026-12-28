package printouts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The day sheet of the team (REQ-CUST-GOV-100; UJ-17.S245): what stands in which column of a person, that a colour never stands without a word or a sign, and
// that a long team goes on under the same head on the next page, with the notes at the end.
func TestTeamSheet(t *testing.T) {
	const names, reminders, windows = 84.0, 104.0, 3
	width := (pdf.PageWidth - 2*pdf.Margin - names - reminders) / windows
	col := func(x float64) int {
		if x < pdf.Margin+names {
			return 0
		}
		return min(int((x-pdf.Margin-names)/width)+1, windows+1)
	}
	d := printouts.TeamSheetData{Epoch: 3, Weekday: 1, Date: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), Site: "Lernwil", Level: "Primarschule", Present: 5,
		Windows: []printouts.SheetWindow{{Number: 1, Start: "08:30", End: "09:30"}, {Start: "09:45", End: "10:10", Fixed: true, Label: "Blockzeit"}, {Number: 2, Start: "10:15", End: "11:00"}},
		Rows: []printouts.TeamSheetRow{
			{Name: "Frei Anna", Cells: []printouts.TeamSheetCell{{}, {}, {}}, Reminders: []string{"Beamer holen"}},
			{Name: "Weg Bea", Cells: []printouts.TeamSheetCell{{Kind: printouts.TeamAbsent, Duties: []printouts.TeamSheetDuty{{Lines: []string{"Turnen", "offen"}, Open: true, Colour: 3}}},
				{Kind: printouts.TeamOff}, {Kind: printouts.TeamElsewhere, Place: "Spielhausen"}}},
			{Name: "Voll Cem", Cells: []printouts.TeamSheetCell{{Duties: []printouts.TeamSheetDuty{{Lines: []string{"Deutsch"}, Colour: 2}, {Lines: []string{"Coaching"}, Grey: true}}},
				{Kind: printouts.TeamElsewhere, Place: "Spielhausen", Duties: []printouts.TeamSheetDuty{{Lines: []string{"Pause"}}}}, {Kind: printouts.TeamUnknown}}},
			{Name: "Kurz Dan"},
		}, Notes: "Feueralarm um zehn\nElternabend"}
	for i := range 60 {
		d.Rows = append(d.Rows, printouts.TeamSheetRow{Name: fmt.Sprintf("Person %02d", i), Cells: []printouts.TeamSheetCell{{}, {}, {}}})
	}
	doc, err := printouts.TeamSheet(newContext(i18n.DeCH), d)
	if err != nil {
		t.Fatal(err)
	}
	pages := pagesOf(doc)
	if len(pages) < 2 {
		t.Fatalf("%d pages", len(pages))
	}
	// row reads the texts of a person per column: from her name down to the next name.
	row := func(name string) (out [windows + 2][]string) {
		t.Helper()
		for _, p := range pages {
			var tops []item
			for _, x := range p.texts {
				if x.size == 8 && col(x.x) == 0 && x.text != "Name" {
					tops = append(tops, x)
				}
			}
			i := slices.IndexFunc(tops, func(x item) bool { return x.text == name })
			if i < 0 || i+1 == len(tops) {
				continue
			}
			for _, x := range p.texts {
				if x.y <= tops[i].y+4 && x.y > tops[i+1].y+4 {
					out[col(x.x)] = append(out[col(x.x)], x.text)
				}
			}
			return out
		}
		t.Fatalf("no row of %s", name)
		return out
	}
	for name, want := range map[string]string{
		"Frei Anna": "Frei Anna|1||2|Beamer holen",
		"Weg Bea":   "Weg Bea|nicht da, Turnen, offen|–|Spielhausen|",
		"Voll Cem":  "Voll Cem|Deutsch, Coaching|Pause||",
		"Kurz Dan":  "Kurz Dan||||",
	} {
		var got []string
		for _, c := range row(name) {
			got = append(got, strings.Join(c, ", "))
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%s: %q, want %q", name, s, want)
		}
	}
	for i, p := range pages {
		var all []string
		for _, x := range p.texts {
			all = append(all, x.text)
		}
		for _, want := range []string{"W1", "Blockzeit", "W2", "08:30–09:30"} {
			if !slices.Contains(all, want) {
				t.Errorf("page %d has no %q in its head", i+1, want)
			}
		}
		if last := i+1 == len(pages); slices.Contains(all, "Feueralarm um zehn") != last || slices.Contains(all, "Elternabend") != last {
			t.Errorf("the notes on page %d of %d: %q", i+1, len(pages), all)
		}
	}
	// Without a site, a level and people it is a sheet to write on by hand.
	empty, err := printouts.TeamSheet(newContext(i18n.DeCH), printouts.TeamSheetData{Epoch: 3, Weekday: 1, Date: d.Date})
	if err != nil || len(pagesOf(empty)) != 1 {
		t.Errorf("an empty sheet: %d pages, %v", len(pagesOf(empty)), err)
	}
}
