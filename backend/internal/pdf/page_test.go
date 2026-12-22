package pdf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

func TestWrap(t *testing.T) {
	// Words fill a line up to the width; a word wider than the line is broken; a line feed starts a new line.
	for _, l := range Wrap("Wir bauen ein Möbelstück aus Massivholz", 90, 9, false, 0) {
		if Measure(l, 9, false) > 90 {
			t.Errorf("%q is wider than the line", l)
		}
	}
	if got := Wrap("Prozentrechnenlernen", 40, 9, false, 0); len(got) < 2 || strings.Join(got, "") != "Prozentrechnenlernen" {
		t.Errorf("broken word: %q", got)
	}
	if got := Wrap("a\n\nb", 100, 9, false, 0); len(got) != 3 || got[1] != "" {
		t.Errorf("paragraphs: %q", got)
	}
	// With a limit the last line ends in an ellipsis; a text that fits is untouched.
	got := Wrap(strings.Repeat("Wort ", 40), 60, 9, true, 3)
	if len(got) != 3 || !strings.HasSuffix(got[2], "…") {
		t.Errorf("limited: %q", got)
	}
	if got := Wrap("kurz", 60, 9, false, 3); len(got) != 1 || got[0] != "kurz" {
		t.Errorf("short: %q", got)
	}
}

func TestCutAndMeasure(t *testing.T) {
	if Cut("Aufträge erledigt", 1000, 9, false) != "Aufträge erledigt" {
		t.Error("a line that fits is cut")
	}
	if got := Cut("Aufträge erledigt", 30, 9, false); !strings.HasSuffix(got, "…") || Measure(got, 9, false) > 30 {
		t.Errorf("cut: %q", got)
	}
	if Cut("Aufträge", 1, 9, false) != "…" {
		t.Error("nothing fits")
	}
	if Measure("Name", 9, true) <= Measure("Name", 9, false) {
		t.Error("bold is wider")
	}
}

func TestPage_composesADocument(t *testing.T) {
	var pages []*Page
	for i := 0; i < 2; i++ {
		p := NewPage()
		y := p.Header("Kontrollblatt", "Spiel-Schule", Letterhead{Mark: "SS", Accent: RGB{0.1, 0.3, 0.6}, Facts: []Fact{{"Raum", "Werkraum"}}})
		p.Text(true, 9, Margin, y-9, "Name")
		p.TextIn(false, 9, Margin, y-20, 40, "Ein sehr langer Name")
		p.TextRight(false, 9, PageWidth-Margin, y-30, 60, "rechts")
		p.TextCentre(false, 9, Margin, y-40, 100, "Mitte")
		p.TextUp(false, 7, Margin, y-100, 50, "Anwesend")
		p.TextUp(false, 7, Margin, y-100, 50, "")
		p.Fill(RGB{0.9, 0.8, 0.7}, Margin, y-60, 20, 10)
		p.Box(Margin, y-60, 20, 10, 0.5)
		p.Line(Margin, y-70, Margin+50, y-70, 0.25)
		p.Grey(0.4)
		pages = append(pages, p)
	}
	letterhead := Letterhead{Footer: "Gedruckt", PageOf: "Seite {n} von {m}"}
	pages[0].Footer(letterhead, 1, 2)
	pages[1].Footer(letterhead, 2, 2)
	pages[1].Footer(Letterhead{}, 2, 2) // no footer without a text
	doc := Compose(pages)
	checkStructure(t, doc, 2)
	doc = pdftest.Plain(doc)
	for _, want := range []string{"(Seite 1 von 2)", "(Seite 2 von 2)", "(Anwesend)", "0 1 -1 0 ", "(Mitte)", "(rechts)"} {
		if !bytes.Contains(doc, []byte(want)) {
			t.Errorf("the document lacks %q", want)
		}
	}
}

func TestTable_pagesJoinOtherPages(t *testing.T) {
	table := Table{Title: "Übersicht", Columns: []Column{{"Name", 1}}, Rows: [][]string{{"Nora"}}}
	pages, err := table.Pages()
	if err != nil || len(pages) != 1 {
		t.Fatalf("%v %d", err, len(pages))
	}
	checkStructure(t, Compose(append(pages, NewPage())), 2)
	if _, err := (Table{}).Pages(); err == nil {
		t.Error("a table without columns has no pages")
	}
}
