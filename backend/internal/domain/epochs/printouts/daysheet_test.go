package printouts_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The day sheet of slice 2E.6 (REQ-CUST-ACAD-034; UJ-17.S65, E34): the golden files pin the bytes, and the tests read where each
// text and each colour sits on its page, column by column, as a reader of the printed sheet would see it.

var (
	streamRe = regexp.MustCompile(`stream\n([\s\S]*?)endstream`)
	textRe   = regexp.MustCompile(`BT /F[12] ([0-9.]+) Tf ([0-9.-]+) ([0-9.-]+) Td \(((?:\\.|[^\\)])*)\) Tj ET`)
	fillRe   = regexp.MustCompile(`([0-9.]+) ([0-9.]+) ([0-9.]+) rg ([0-9.-]+) ([0-9.-]+) ([0-9.-]+) ([0-9.-]+) re f`)
)

// item is a text a page sets, at its left and baseline.
type item struct {
	x, y, size float64
	text       string
}

// fill is a coloured rectangle.
type fill struct {
	rgb        string
	x, y, w, h float64
}

type sheetPage struct {
	texts []item
	fills []fill
}

func num(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// pagesOf reads the texts and the fills of every page of a PDF of the in-house writer.
func pagesOf(doc []byte) []sheetPage {
	var out []sheetPage
	for _, m := range streamRe.FindAllSubmatch(pdftest.Plain(doc), -1) {
		var p sheetPage
		for _, t := range textRe.FindAllSubmatch(m[1], -1) {
			p.texts = append(p.texts, item{num(string(t[2])), num(string(t[3])), num(string(t[1])), strings.NewReplacer(`\(`, "(", `\)`, ")").Replace(decode(t[4]))})
		}
		for _, f := range fillRe.FindAllSubmatch(m[1], -1) {
			p.fills = append(p.fills, fill{string(f[1]) + " " + string(f[2]) + " " + string(f[3]), num(string(f[4])), num(string(f[5])), num(string(f[6])), num(string(f[7]))})
		}
		out = append(out, p)
	}
	return out
}

func decode(raw []byte) string {
	var b strings.Builder
	for _, c := range raw {
		if s, ok := winAnsi[c]; ok {
			b.WriteString(s)
		} else {
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

// The geometry the layout uses (daysheet.go).
const (
	sheetLeft = pdf.Margin
	sheetName = 104.0
	sheetNote = 80.0
)

// column is the index of the column a text starts in: 0 the names, 1… the windows, the last one the notes.
func column(x float64, windows int) int {
	width := (pdf.PageWidth - 2*pdf.Margin - sheetName - sheetNote) / float64(windows)
	if x < sheetLeft+sheetName {
		return 0
	}
	return min(int((x-sheetLeft-sheetName)/width)+1, windows+1)
}

// names are the names of the people of the page from the top down: the 8 point texts in the column of the names.
func (p sheetPage) names() (out []item) {
	for _, t := range p.texts {
		if t.size == 8 && t.x < sheetLeft+sheetName+1 && t.text != "Name" && t.y < 760 && t.y > 40 {
			out = append(out, t)
		}
	}
	return out
}

// rowOf are the items of the row of a person: everything from the top of her row down to the top of the next one (a name is set
// 10.6 points under the top of its row).
func (p sheetPage) rowOf(name string) (items []item, ok bool) {
	names := p.names()
	for i, n := range names {
		if n.text != name {
			continue
		}
		top, bottom := n.y+10.6, 0.0
		if i+1 < len(names) {
			bottom = names[i+1].y + 10.6
		}
		for _, t := range p.texts {
			if t.y <= top && t.y > bottom && t.y < 760 && !(t.x < sheetLeft+sheetName && t.size == 6.5 && t.y > n.y) {
				items = append(items, t)
			}
		}
		return items, true
	}
	return nil, false
}

func cellsAt(items []item, windows, col int) (out []string) {
	for _, t := range items {
		if column(t.x, windows) == col {
			out = append(out, t.text)
		}
	}
	return out
}

func joined(items []item, windows, col int) string {
	return strings.Join(cellsAt(items, windows, col), " ")
}

func mondaySheet() printouts.SheetData {
	d := printouts.SheetData{Epoch: 2, Weekday: 1, Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)}
	for i, w := range [][2]string{{"08:30", "09:30"}, {"09:45", "10:45"}, {"11:00", "12:00"}, {"13:30", "14:30"}, {"14:45", "15:45"}} {
		d.Windows = append(d.Windows, printouts.SheetWindow{Position: i + 1, Start: w[0], End: w[1]})
	}
	row := func(name, class string, cells map[int][]printouts.SheetCell) printouts.SheetRow {
		r := printouts.SheetRow{Name: name, Class: class, Staff: class == "", Cells: make([][]printouts.SheetCell, 5)}
		for i, c := range cells {
			r.Cells[i] = c
		}
		return r
	}
	math := printouts.SheetCell{Title: "Mathematik: Prozentrechnen", Colour: 8}
	wood := printouts.SheetCell{Title: "Holzwerkstatt II", Colour: 1}
	away := printouts.SheetCell{NotThere: true}
	d.Rows = []printouts.SheetRow{
		row("Lukas Meier", "", map[int][]printouts.SheetCell{3: {math}}),
		row("Petra Lang", "", map[int][]printouts.SheetCell{1: {{Title: "Geschichte: Entdeckungen"}}}),
	}
	classes := []string{"3./4. Klasse", "5./6. Klasse", "Basisstufe", "OS 7/8", "OS 8/9"}
	for i := 0; i < 55; i++ {
		name := fmt.Sprintf("Schüler%02d Muster", i+1)
		cells := map[int][]printouts.SheetCell{}
		switch i {
		case 0:
			name, cells = "Lara Wenger", map[int][]printouts.SheetCell{0: {away}, 1: {away}, 4: {wood}}
		case 1:
			name, cells = "Noah Stucki", map[int][]printouts.SheetCell{3: {math}}
		case 2:
			name, cells = "Tim Aebi", map[int][]printouts.SheetCell{3: {away}}
		case 3:
			name, cells = "Ben Kaufmann", map[int][]printouts.SheetCell{2: {{Title: "Deutsch: Lesetagebuch"}}}
		}
		d.Rows = append(d.Rows, row(name, classes[i/11], cells))
	}
	return d
}

// UJ-17.S65: two pages with the head of the table and the title on both, the staff first, the marks in their windows only.
func TestDaySheet_monday(t *testing.T) {
	got, err := printouts.DaySheet(newContext(i18n.DeCH), mondaySheet())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "daysheet-monday", got)
	pages := pagesOf(got)
	if pageCount(got) != 2 || len(pages) != 2 {
		t.Fatalf("%d pages, want 2", pageCount(got))
	}
	all := lines(got)
	noCut(t, all)
	for i, p := range pages {
		var heads []string
		for _, it := range p.texts {
			heads = append(heads, it.text)
		}
		has(t, heads, "Blockzeiten · Montag 02.11.2026 · Epoche 2", "Name", "W1", "08:30–09:30", "W5", "14:45–15:45", "Notizen")
		if i == 0 && count(heads, "Lukas Meier") != 1 {
			t.Error("the staff are not on the first page")
		}
	}
	// Every person once, the staff before the students, nobody split over two pages.
	seen := map[string]int{}
	for _, p := range pages {
		for _, it := range p.names() {
			seen[it.text]++
		}
	}
	for _, r := range mondaySheet().Rows {
		if seen[r.Name] != 1 {
			t.Errorf("%s is on the sheet %d times", r.Name, seen[r.Name])
		}
	}
	first, _ := pages[0].rowOf("Lukas Meier")
	last, _ := pages[0].rowOf("Petra Lang")
	if len(first) == 0 || first[0].y < last[0].y {
		t.Error("the staff are not in the order of their names")
	}
	// Lara: nicht da in W1 and W2, nothing in W3 and W4, her offering in W5.
	lara, ok := pages[0].rowOf("Lara Wenger")
	if !ok {
		t.Fatal("Lara is not on the first page")
	}
	for col, want := range map[int]string{1: "nicht da", 2: "nicht da", 3: "", 4: "", 5: "Holzwerkstatt II", 6: ""} {
		if g := joined(lara, 5, col); g != want {
			t.Errorf("Lara, column %d: %q, want %q", col, g, want)
		}
	}
	// Noah: his offering in W4 only, on the blue of the subject; Tim: nicht da in W4.
	noah, _ := pages[0].rowOf("Noah Stucki")
	for col, want := range map[int]string{1: "", 2: "", 3: "", 4: "Mathematik: Prozentrechnen", 5: ""} {
		got := strings.NewReplacer("Mathematik:", "Mathematik: ", "  ", " ").Replace(joined(noah, 5, col))
		if strings.TrimSpace(strings.ReplaceAll(got, "  ", " ")) != want {
			t.Errorf("Noah, column %d: %q, want %q", col, got, want)
		}
	}
	tim, _ := pages[0].rowOf("Tim Aebi")
	if joined(tim, 5, 4) != "nicht da" || joined(tim, 5, 1) != "" {
		t.Errorf("Tim: %v", tim)
	}
	// The colours sit in their columns: the blue (8) only in the W4 column of the people who hold Mathematik, orange (1) in W5.
	colourColumns := func(colour int32) map[int]int {
		tint, _ := printouts.Tint(colour)
		want := fmt.Sprintf("%.3f %.3f %.3f", tint.R, tint.G, tint.B)
		cols := map[int]int{}
		for _, p := range pages {
			for _, f := range p.fills {
				if f.rgb == want {
					cols[column(f.x+1, 5)]++
				}
			}
		}
		return cols
	}
	if c := colourColumns(8); len(c) != 1 || c[4] != 2 {
		t.Errorf("blue: %v", c)
	}
	if c := colourColumns(1); len(c) != 1 || c[5] != 1 {
		t.Errorf("orange: %v", c)
	}
}

// UJ-17.S65: without a date no cell reads nicht da, and the title has no date.
func TestDaySheet_withoutDate(t *testing.T) {
	d := mondaySheet()
	d.Date = time.Time{}
	for _, r := range d.Rows {
		for i, c := range r.Cells {
			for j := range c {
				if c[j].NotThere {
					r.Cells[i][j] = printouts.SheetCell{}
				}
			}
		}
	}
	got, err := printouts.DaySheet(newContext(i18n.DeCH), d)
	if err != nil {
		t.Fatal(err)
	}
	all := lines(got)
	if count(all, "nicht da") != 0 {
		t.Error("a sheet without a date shows a mark")
	}
	has(t, all, "Blockzeiten · Montag · Epoche 2")
}

// UJ-17.E34: a fixed block is a shaded, labelled column that holds nothing; an offering with its own time stands in every window it
// overlaps with its real times; a trial is marked.
func TestDaySheet_wednesdayAndOwnTime(t *testing.T) {
	d := printouts.SheetData{Epoch: 3, Weekday: 3, Date: time.Date(2027, 1, 6, 0, 0, 0, 0, time.UTC), Windows: []printouts.SheetWindow{
		{Position: 1, Start: "08:45", End: "09:45"}, {Position: 2, Start: "10:00", End: "11:00"}, {Position: 3, Start: "11:00", End: "11:45", Fixed: true, Label: "Coaching"}}}
	d.Rows = []printouts.SheetRow{{Name: "Tim Aebi", Class: "OS 7/8", Cells: make([][]printouts.SheetCell, 3)}, {Name: "Elin Bucher", Class: "OS 7/8", Cells: make([][]printouts.SheetCell, 3)}}
	d.Rows[0].Cells[0] = []printouts.SheetCell{{Title: "Holzwerkstatt III", Times: "08:45–10:15", Trial: true, Colour: 2}}
	d.Rows[0].Cells[1] = []printouts.SheetCell{{Title: "Holzwerkstatt III", Times: "08:45–10:15", Trial: true, Colour: 2}}
	got, err := printouts.DaySheet(newContext(i18n.DeCH), d)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "daysheet-wednesday", got)
	pages := pagesOf(got)
	if len(pages) != 1 {
		t.Fatalf("%d pages", len(pages))
	}
	head := joined(pages[0].texts, 3, 3)
	if !strings.Contains(head, "Coaching") || !strings.Contains(head, "11:00–11:45") {
		t.Errorf("the fixed block's head: %q", head)
	}
	tim, _ := pages[0].rowOf("Tim Aebi")
	for col, want := range map[int]string{1: "Holzwerkstatt III Schnuppern 08:45–10:15", 2: "Holzwerkstatt III Schnuppern 08:45–10:15", 3: "", 4: ""} {
		if g := joined(tim, 3, col); g != want {
			t.Errorf("Tim, column %d: %q, want %q", col, g, want)
		}
	}
	if elin, _ := pages[0].rowOf("Elin Bucher"); joined(elin, 3, 1)+joined(elin, 3, 2) != "" {
		t.Errorf("Elin's cells are not empty: %v", elin)
	}
	// The fixed block is shaded over the head and the rows: grey fills in the third window column and none in the first two.
	shaded := map[int]int{}
	for _, f := range pages[0].fills {
		if f.rgb == "0.880 0.880 0.880" {
			shaded[column(f.x+1, 3)]++
		}
	}
	if len(shaded) != 1 || shaded[3] != 2 {
		t.Errorf("the shaded column: %v", shaded)
	}
}

// A school with more than one grid names the grid on the sheet; other languages set the title in their own words.
func TestDaySheet_gridAndLanguages(t *testing.T) {
	d := mondaySheet()
	d.Grid = "Orientierungsstufe"
	d.Rows = d.Rows[:4]
	got, err := printouts.DaySheet(newContext(i18n.DeCH), d)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "daysheet-grid", got)
	has(t, lines(got), "Zeitraster", "Orientierungsstufe")
	for locale, want := range map[i18n.Locale]string{
		i18n.FrCH: "Horaires des blocs · lundi 02.11.2026 · Époque 2", i18n.ItCH: "Orari dei blocchi · lunedì 02.11.2026 · Epoca 2", i18n.En: "Block times · Monday 02.11.2026 · Epoch 2"} {
		got, err := printouts.DaySheet(newContext(locale), d)
		if err != nil {
			t.Fatal(err)
		}
		has(t, lines(got), want)
	}
}
