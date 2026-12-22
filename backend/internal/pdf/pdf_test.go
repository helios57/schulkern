package pdf

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

var update = flag.Bool("update", false, "write the golden files")

// The weekly grid of a class as the chore lists print it (UJ-19.S3): the golden file pins the bytes.
func TestTable_matchesTheGoldenFile(t *testing.T) {
	table := Table{
		Title:    "Ämtli 3./4. Klasse",
		Subtitle: "Spiel-Schule · Wochen 39–41 (21.09.2026 – 09.10.2026)",
		Columns:  []Column{{"Schüler/in", 1.2}, {"Woche 39", 1}, {"Woche 40", 1}, {"Woche 41", 1}},
		Rows: [][]string{
			{"Keller Leo", "Tafel putzen\nerledigt", "Tafel putzen\noffen", ""},
			{"Wyss Mael", "Pflanzen giessen\nnicht erledigt", "Pflanzen giessen\noffen", "Pflanzen giessen\noffen"},
			{"Nussbaum Anna", "", "", ""},
		},
	}
	got, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, got, 1)
	got = pdftest.Plain(got)
	golden := filepath.Join("testdata", "table.golden.pdf")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/pdf -update to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the PDF differs from %s (run go test ./internal/pdf -update after checking it)", golden)
	}
	checkStructure(t, got, 1)
	for _, s := range []string{"/MediaBox [0 0 595.28 841.89]", "/BaseFont /Helvetica ", "/BaseFont /Helvetica-Bold ",
		"(Keller Leo)", "(Tafel putzen)", "(nicht erledigt)", "(\xc4mtli 3./4. Klasse)", "Wochen 39\x9641"} {
		if !bytes.Contains(got, []byte(s)) {
			t.Errorf("the PDF lacks %q", s)
		}
	}
}

// checkStructure parses the cross-reference table and the page count: every offset points at its
// object, and the document has the pages.
func checkStructure(t *testing.T, doc []byte, pages int) {
	t.Helper()
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(doc)
	if m == nil {
		t.Fatal("no startxref at the end")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(doc[xref:], []byte("xref\n")) {
		t.Fatalf("startxref %d does not point at the xref table", xref)
	}
	lines := strings.Split(string(doc[xref:]), "\n")
	var count int
	fmt.Sscanf(lines[1], "0 %d", &count)
	for i := 1; i < count; i++ {
		off, _ := strconv.Atoi(lines[2+i][:10])
		if want := strconv.Itoa(i) + " 0 obj\n"; !bytes.HasPrefix(doc[off:], []byte(want)) {
			t.Fatalf("object %d is not at %d", i, off)
		}
	}
	if got := bytes.Count(doc, []byte("/Type /Page ")); got != pages {
		t.Fatalf("%d pages, want %d", got, pages)
	}
	if !bytes.Contains(doc, []byte(fmt.Sprintf("/Count %d ", pages))) {
		t.Fatalf("the page tree does not count %d pages", pages)
	}
	// Every content stream has its stated length (pdftest.Plain checks a compressed one).
	for _, m := range regexp.MustCompile(`(?s)<< /Length (\d+) >>\nstream\n(.*?)endstream`).FindAllSubmatch(doc, -1) {
		if n, _ := strconv.Atoi(string(m[1])); n != len(m[2]) {
			t.Fatalf("a stream of %d bytes says /Length %d", len(m[2]), n)
		}
	}
}

// Rows that do not fit continue on a new page with the header again.
func TestTable_breaksPages(t *testing.T) {
	table := Table{Title: "Liste", Columns: []Column{{"Name", 1}, {"Wert", 1}}}
	for i := range 120 {
		table.Rows = append(table.Rows, []string{"Zeile " + strconv.Itoa(i), "a\nb"})
	}
	doc, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, doc, 5)
	doc = pdftest.Plain(doc)
	if got := bytes.Count(doc, []byte("(Name)")); got != 5 {
		t.Fatalf("the header is on %d pages, want 5", got)
	}
	if !bytes.Contains(doc, []byte("(Zeile 119)")) {
		t.Fatal("the last row is missing")
	}
}

func TestTable_refusesNoColumns(t *testing.T) {
	for _, cols := range [][]Column{nil, {{"A", 0}}, {{"A", 1}, {"B", -1}}} {
		if _, err := (Table{Columns: cols}).Render(); err != ErrNoColumns {
			t.Errorf("columns %v: %v", cols, err)
		}
	}
}

// A line too wide for its column is cut with "…"; delimiters are escaped; characters outside
// Windows-1252 print as "?".
func TestText(t *testing.T) {
	long := strings.Repeat("Pflanzen giessen ", 10)
	cut := fit(long, 100)
	if !strings.HasSuffix(cut, "…") || Width(cut, cellSize) > 100 || len(cut) >= len(long) {
		t.Fatalf("fit: %q (%v pt)", cut, Width(cut, cellSize))
	}
	if got := fit("WWWW", 1); got != "…" {
		t.Fatalf("fit into nothing: %q", got)
	}
	if got := fit("kurz", 100); got != "kurz" {
		t.Fatalf("fit of a short line: %q", got)
	}
	if got := escape(runs("a(b)c\\d")[0].b); got != `a\(b\)c\\d` {
		t.Fatalf("escape: %q", got)
	}
	if got := runs("é€–\t✓\x7f")[0].b; !bytes.Equal(got, []byte{0xe9, 0x80, 0x96, ' ', '?', '?'}) {
		t.Fatalf("encode: % x", got)
	}
	if got := string(Literal("Rüegg (2)")); got != "(R\xfcegg \\(2\\))" {
		t.Fatalf("Literal: %q", got)
	}
	if w := Width("Ä", 1000); w != 667 {
		t.Fatalf("width of Ä: %v", w)
	}
	if w := Width("é", 1000); w != 556 {
		t.Fatalf("width of é: %v", w)
	}
	if w := Width("i", 10); w != 2.22 {
		t.Fatalf("width of i at 10 pt: %v", w)
	}
	var b bytes.Buffer
	text(&b, "F1", 9, 0, 0, "")
	if b.Len() != 0 {
		t.Fatal("an empty line writes text")
	}
	if num(12.345) != "12.35" || num(10) != "10" {
		t.Fatalf("num: %s %s", num(12.345), num(10))
	}
}

// A participant list as the exports print it (UJ-16.S10): the mark in the theme colour, the facts, the footer with the
// print time and the page. The golden file pins the bytes.
func TestTable_letterheadMatchesTheGoldenFile(t *testing.T) {
	table := Table{
		Title:    "Holzwerkstatt II · G1",
		Subtitle: "Epoche 2",
		Columns:  []Column{{"Name", 2}, {"Klasse", 1}, {"Coach", 2}},
		Rows:     [][]string{{"Keller Leo", "7a", "Lukas Meier"}, {"Müller Zoë", "8b", "Ruth Ammann"}},
		Letterhead: Letterhead{
			Accent: RGB{0.1, 0.35, 0.6}, Mark: "SS",
			Facts:  []Fact{{"Zeit", "Di 13:30–15:45"}, {"Raum", "Werkraum"}},
			Footer: "Gedruckt am 12.10.2026 um 09:30", PageOf: "Seite {n} von {m}",
		},
	}
	got, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	checkStructure(t, got, 1)
	got = pdftest.Plain(got)
	golden := filepath.Join("testdata", "letterhead.golden.pdf")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/pdf -update to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the PDF differs from %s (run go test ./internal/pdf -update after checking it)", golden)
	}
	checkStructure(t, got, 1)
	for _, s := range []string{"0.1 0.35 0.6 rg", "(SS)", "(Zeit)", "(Werkraum)", "(Gedruckt am 12.10.2026 um 09:30)", "(Seite 1 von 1)", "(M\xfcller Zo\xeb)"} {
		if !bytes.Contains(got, []byte(s)) {
			t.Errorf("the PDF lacks %q", s)
		}
	}
}

// A long list breaks into pages with the header row and the footer on each, and no row is split.
func TestTable_letterheadOnManyPages(t *testing.T) {
	var rows [][]string
	for i := 0; i < 120; i++ {
		rows = append(rows, []string{fmt.Sprintf("Schüler %d mit einem sehr langen Namen, der die Spalte sprengt und gekürzt werden muss", i), "7a"})
	}
	doc, err := Table{Title: "Ein sehr langer Titel, der nicht in die Zeile passt und deshalb gekürzt wird, damit nichts abgeschnitten wird", Columns: []Column{{"Name", 3}, {"Klasse", 1}}, Rows: rows,
		Letterhead: Letterhead{Mark: "S", Footer: "Gedruckt", PageOf: "Seite {n} von {m}"}}.Render()
	if err != nil {
		t.Fatal(err)
	}
	doc = pdftest.Plain(doc)
	pages := bytes.Count(doc, []byte("/Type /Page "))
	if pages < 2 {
		t.Fatalf("%d pages", pages)
	}
	if got := bytes.Count(doc, []byte("(Klasse)")); got != pages {
		t.Errorf("the header row appears %d times on %d pages", got, pages)
	}
	if !bytes.Contains(doc, []byte(fmt.Sprintf("(Seite %d von %d)", pages, pages))) {
		t.Errorf("the last page has no page text")
	}
}
