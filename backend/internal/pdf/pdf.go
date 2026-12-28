// Package pdf is the in-house PDF 1.4 writer (OVERVIEW, *PDF + QR*; ADR-14): official printouts are
// server PDFs, A4 portrait (AGENTS.md §5). Slice 1D.1 brings its first use, a table on A4 portrait
// pages in Helvetica (the weekly chore grid); later slices extend it. The output is deterministic
// (no dates, no IDs), so a golden file pins it.
//
// The content of a page is compressed; a test reads it with pdftest.Plain.
//
// Text is set in the standard fonts Helvetica and Helvetica-Bold, so the PDF carries no font file; letters.go says which letters they set.
package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// A4 portrait in points (1/72 inch).
const (
	PageWidth  = 595.28
	PageHeight = 841.89
	margin     = 40.0
)

// The type sizes of a table.
const (
	titleSize = 14.0
	subSize   = 9.0
	cellSize  = 9.0
	leading   = 11.0
	padding   = 3.0
)

// Column is a column of a table: its header and its share of the page's width (any positive
// weights; they are scaled to the width between the margins).
type Column struct {
	Header string
	Weight float64
}

// Table is a table on A4 portrait pages: a title and a subtitle on the first page, the header row on
// every page. A cell may hold several lines, separated by "\n"; a line too wide for its column is
// cut with "…". Rows that do not fit on a page continue on the next one.
type Table struct {
	Title    string
	Subtitle string
	Columns  []Column
	Rows     [][]string
	// Letterhead (slice 2E.1) is the school's mark and theme colour, the facts of the printout and its
	// footer; the zero value draws none of it.
	Letterhead Letterhead
}

// RGB is a colour in 0–1 per channel.
type RGB struct{ R, G, B float64 }

// Fact is one line under the title: a label and its value.
type Fact struct{ Label, Value string }

// Letterhead is what makes a list an official printout: the school's mark (its initials) in the theme
// colour left of the title, facts under it, and on every page a footer with the print time and the page.
type Letterhead struct {
	// Accent is the theme colour; the zero value is black.
	Accent RGB
	// Mark is the letters in the square before the title ("" for no mark and no colour).
	Mark string
	// Logo is the school's logo, drawn in the place of the letters (slice 5A.1); nil for none. Only with a Mark.
	Logo  image.Image
	Facts []Fact
	// Footer is the left text of the footer line (the print time); "" for no footer.
	Footer string
	// PageOf is the footer's page text with {n} and {m} ("Seite {n} von {m}").
	PageOf string
}

// factWidth is the width reserved for the labels of the facts.
const factWidth = 70.0

// About is what a document says about itself: its title for the window of a reader, and the language a screen reader speaks it in.
type About struct{ Title, Language string }

// ErrNoColumns is the error of a table without columns or with a weight that is not positive.
var ErrNoColumns = errors.New("pdf: a table needs columns with positive weights")

// Render returns the table as a PDF document.
func (t Table) Render() ([]byte, error) {
	pages, err := t.build()
	if err != nil {
		return nil, err
	}
	drawFooters(pages, t.Letterhead)
	logos := make([]image.Image, len(pages))
	for i := range logos {
		logos[i] = t.Letterhead.Logo
	}
	var out bytes.Buffer
	err = assemble(&out, pages, logos, make([][]*Picture, len(pages)), make([]bool, len(pages)), About{})
	return out.Bytes(), err
}

// Pages returns the table's pages without the footer, to be put into a document with other pages (Compose).
func (t Table) Pages() ([]*Page, error) {
	bufs, err := t.build()
	if err != nil {
		return nil, err
	}
	out := make([]*Page, len(bufs))
	for i, b := range bufs {
		out[i] = &Page{b: b, logo: t.Letterhead.Logo}
	}
	return out, nil
}

func (t Table) build() ([]*bytes.Buffer, error) {
	total := 0.0
	for _, c := range t.Columns {
		if !(c.Weight > 0) {
			return nil, ErrNoColumns
		}
		total += c.Weight
	}
	if len(t.Columns) == 0 {
		return nil, ErrNoColumns
	}
	widths := make([]float64, len(t.Columns))
	for i, c := range t.Columns {
		widths[i] = (PageWidth - 2*margin) * c.Weight / total
	}
	header := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		header[i] = c.Header
	}

	var pages []*bytes.Buffer
	var page *bytes.Buffer
	y := 0.0
	newPage := func() {
		page = &bytes.Buffer{}
		pages = append(pages, page)
		y = PageHeight - margin
		if len(pages) == 1 {
			y = drawHeader(page, PageWidth, PageHeight, t.Title, t.Subtitle, t.Letterhead)
		}
		y = row(page, widths, header, y, true)
	}
	newPage()
	for _, cells := range t.Rows {
		if y-rowHeight(cells) < margin {
			newPage()
		}
		y = row(page, widths, cells, y, false)
	}
	return pages, nil
}

// fitAt cuts a line to the width at the size with "…".
func fitAt(s string, width, size float64) string {
	if Width(s, size) <= width {
		return s
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(runes[:n]), " ") + "…"
		if Width(cut, size) <= width {
			return cut
		}
	}
	return "…"
}

// rowHeight is the height of a row with the cells' lines.
func rowHeight(cells []string) float64 {
	lines := 1
	for _, c := range cells {
		lines = max(lines, strings.Count(c, "\n")+1)
	}
	return float64(lines)*leading + 2*padding
}

// row draws one row from the top y and returns the y below it. A header row is bold on grey.
func row(b *bytes.Buffer, widths []float64, cells []string, y float64, head bool) float64 {
	h := rowHeight(cells)
	font, scale := "F1", 1.0
	if head {
		font, scale = "F2", 1.08
		fmt.Fprintf(b, "0.9 g %s %s %s %s re f 0 g\n", num(margin), num(y-h), num(sum(widths)), num(h))
	}
	x := margin
	for i, w := range widths {
		fmt.Fprintf(b, "0.5 w %s %s %s %s re S\n", num(x), num(y-h), num(w), num(h))
		if i < len(cells) {
			for j, line := range strings.Split(cells[i], "\n") {
				line = fit(line, (w-2*padding)/scale)
				text(b, font, cellSize, x+padding, y-padding-float64(j+1)*leading+2, line)
			}
		}
		x += w
	}
	return y - h
}

func sum(xs []float64) float64 {
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s
}

// text sets one line at x, y (its baseline).
func text(b *bytes.Buffer, font string, size, x, y float64, s string) {
	if s == "" {
		return
	}
	fmt.Fprintf(b, "BT %s %s Td ", setFont(font, false, size), num(x)+" "+num(y))
	show(b, font, size, s)
	fmt.Fprint(b, " ET\n")
}

// setFont is the operator that chooses a face: F1 and F2 set Windows-1252, F3 and F4 the other letters.
func setFont(font string, extra bool, size float64) string {
	if extra {
		font = map[string]string{"F1": "F3", "F2": "F4"}[font]
	}
	return "/" + font + " " + num(size) + " Tf"
}

// show writes a line where the text position stands, with the face already chosen.
func show(b *bytes.Buffer, font string, size float64, s string) {
	other := false
	for i, r := range runs(s) {
		if i > 0 {
			b.WriteByte(' ')
		}
		if r.extra != other {
			other = r.extra
			b.WriteString(setFont(font, other, size) + " ")
		}
		fmt.Fprintf(b, "(%s) Tj", escape(r.b))
	}
}

// num writes a number with at most two decimals and no trailing zeros.
func num(f float64) string {
	return strconv.FormatFloat(float64(int64(f*100+0.5))/100, 'f', -1, 64)
}

// fit cuts a line to the width (in points at the cell size) with "…".
func fit(s string, width float64) string {
	if Width(s, cellSize) <= width {
		return s
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(runes[:n]), " ") + "…"
		if Width(cut, cellSize) <= width {
			return cut
		}
	}
	return "…"
}

// Width is the width of a line of Helvetica at the size, in points.
func Width(s string, size float64) float64 {
	units := 0
	for _, r := range runs(s) {
		for _, c := range r.b {
			if r.extra {
				units += extra[c-firstExtra].width
			} else {
				units += helvetica(c)
			}
		}
	}
	return float64(units) * size / 1000
}

// counted knows how much was written, and keeps the first error: nothing is written after it.
type counted struct {
	w   io.Writer
	n   int
	err error
}

func (c *counted) Write(b []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.w.Write(b)
	c.n, c.err = c.n+n, err
	return n, err
}

// packers are the writers that pack the pages: each takes more than a megabyte to set up, a page a few kilobytes.
var packers = sync.Pool{New: func() any { return zlib.NewWriter(io.Discard) }}

// assemble writes the document: catalog, pages, the two fonts, then each page and its content, and at the end the logo (nil
// for none) and what else the pages show (shown, by page). landscape says which pages are turned.
func assemble(w io.Writer, pages []*bytes.Buffer, logos []image.Image, shown [][]*Picture, landscape []bool, about About) error {
	out := &counted{w: w}
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.n)
		fmt.Fprintf(out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	_, _ = io.WriteString(out, "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = strconv.Itoa(5+2*i) + " 0 R"
	}
	// Behind the pages and the logos: the two faces for other letters, and what the document says about itself.
	wide := slices.ContainsFunc(pages, func(p *bytes.Buffer) bool {
		return bytes.Contains(p.Bytes(), []byte("/F3 ")) || bytes.Contains(p.Bytes(), []byte("/F4 "))
	})
	var seen []image.Image
	for _, l := range logos {
		if l != nil && !slices.Contains(seen, l) {
			seen = append(seen, l)
		}
	}
	behind := 5 + 2*len(pages) + 2*len(seen)
	fonts, catalog := "", ""
	if wide {
		fonts = fmt.Sprintf(" /F3 %d 0 R /F4 %d 0 R", behind, behind+1)
		behind += 2
	}
	var other []*Picture // each once, behind everything that names nothing
	fonts += monoResource(pages)
	if about.Language != "" {
		catalog = " /Lang (" + escape([]byte(about.Language)) + ") /ViewerPreferences << /DisplayDocTitle true >>"
	}
	obj("<< /Type /Catalog /Pages 2 0 R" + catalog + " >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	picture := 5 + 2*len(pages) // the object after the last page's content
	var pictures []image.Image  // every logo once, each with the object of its transparency behind it
	for i, p := range pages {
		xobject := ""
		if logos[i] != nil {
			n := slices.Index(pictures, logos[i])
			if n < 0 {
				n, pictures = len(pictures), append(pictures, logos[i])
			}
			xobject = fmt.Sprintf(" /L1 %d 0 R", picture+2*n)
		}
		for k, x := range shown[i] {
			n := slices.Index(other, x)
			if n < 0 {
				n, other = len(other), append(other, x)
			}
			xobject += fmt.Sprintf(" /P%d %d 0 R", k+1, behind+n)
		}
		if xobject != "" {
			xobject = " /XObject <<" + xobject + " >>"
		}
		width, height := PageWidth, PageHeight
		if landscape[i] {
			width, height = height, width
		}
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 3 0 R /F2 4 0 R%s >>%s >> /Contents %d 0 R >>",
			num(width), num(height), fonts, xobject, 6+2*i))
		var z bytes.Buffer
		w := packers.Get().(*zlib.Writer)
		w.Reset(&z)
		_, _ = w.Write(p.Bytes()) // a bytes.Buffer never fails
		_ = w.Close()
		packers.Put(w)
		obj(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.String()))
	}
	for n, logo := range pictures {
		img, mask := logoObjects(logo, picture+2*n+1)
		obj(img)
		obj(mask)
	}
	if wide {
		for _, face := range []string{"Helvetica", "Helvetica-Bold"} {
			obj("<< /Type /Font /Subtype /Type1 /BaseFont /" + face + " /Encoding " + differences() + " >>")
		}
	}
	for _, x := range other {
		file, err := x.object()
		if err != nil {
			return err
		}
		obj(file)
	}
	info := ""
	if about.Title != "" {
		obj("<< /Title " + utf16(compose(about.Title)) + " >>")
		info = fmt.Sprintf(" /Info %d 0 R", len(offsets))
	}
	xref(out, offsets, info)
	return out.err
}

// xref writes the table of the objects and the end of the document.
func xref(out *counted, offsets []int, info string) {
	at := out.n
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(out, "trailer\n<< /Size %d /Root 1 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, info, at)
}

// escape protects the delimiters of a PDF string.
func escape(b []byte) string {
	var s strings.Builder
	for _, c := range b {
		if c == '(' || c == ')' || c == '\\' {
			s.WriteByte('\\')
		}
		s.WriteByte(c)
	}
	return s.String()
}

// ascii are the Helvetica widths (AFM, units of 1/1000 em) of 0x20–0x7E.
var ascii = [...]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space – /
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, // 0 – ?
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, // @ – O
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556, // P – _
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, // ` – o
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584, // p – ~
}

// latin are the Helvetica widths of the characters above 0x7F that differ from 556.
var latin = map[byte]int{
	0x82: 222, 0x84: 333, 0x85: 1000, 0x91: 222, 0x92: 222, 0x93: 333, 0x94: 333, 0x95: 350, 0x97: 1000,
	0xa0: 278, 0xa1: 333, 0xa6: 260, 0xa8: 333, 0xa9: 737, 0xaa: 370, 0xab: 556, 0xac: 584, 0xad: 333, 0xae: 737,
	0xaf: 333, 0xb0: 400, 0xb1: 584, 0xb2: 333, 0xb3: 333, 0xb4: 333, 0xb6: 537, 0xb7: 278, 0xb8: 333, 0xb9: 333,
	0xba: 365, 0xbc: 834, 0xbd: 834, 0xbe: 834, 0xbf: 611,
	0xc0: 667, 0xc1: 667, 0xc2: 667, 0xc3: 667, 0xc4: 667, 0xc5: 667, 0xc6: 1000, 0xc7: 722, 0xc8: 667, 0xc9: 667,
	0xca: 667, 0xcb: 667, 0xcc: 278, 0xcd: 278, 0xce: 278, 0xcf: 278, 0xd0: 722, 0xd1: 722, 0xd2: 778, 0xd3: 778,
	0xd4: 778, 0xd5: 778, 0xd6: 778, 0xd7: 584, 0xd8: 778, 0xd9: 722, 0xda: 722, 0xdb: 722, 0xdc: 722, 0xdd: 667,
	0xde: 667, 0xdf: 611, 0xe6: 889, 0xe7: 500, 0xec: 278, 0xed: 278, 0xee: 278, 0xef: 278, 0xf7: 584, 0xfd: 500,
	0xff: 500,
}

// helvetica is the width of one encoded character.
func helvetica(c byte) int {
	if c >= 0x20 && c <= 0x7e {
		return ascii[c-0x20]
	}
	if w, ok := latin[c]; ok {
		return w
	}
	return 556
}

// Literal is a line of text as a content stream holds it, "(…)" in WinAnsiEncoding: a test finds a
// printed line with it in the document of pdftest.Plain, whatever letters it has.
func Literal(s string) []byte {
	var b []byte
	for _, r := range runs(s) {
		b = append(b, r.b...)
	}
	return []byte("(" + escape(b) + ")")
}

// drawHeader draws the title block of a printout on its first page (the school's mark in the theme colour, the title, the
// subtitle and the facts) and returns the y below it.
func drawHeader(page *bytes.Buffer, width, height float64, title, subtitle string, lh Letterhead) float64 {
	y := height - margin
	x := margin
	switch {
	case lh.Mark != "" && lh.Logo != nil:
		drawLogo(page, lh.Logo, margin, y)
		x = margin + 38
	case lh.Mark != "":
		fmt.Fprintf(page, "%s %s %s rg %s %s 30 30 re f 1 g\n", num(lh.Accent.R), num(lh.Accent.G), num(lh.Accent.B), num(margin), num(y-30))
		mark := fitAt(lh.Mark, 26, 12)
		text(page, "F2", 12, margin+(30-Width(mark, 12))/2, y-19, mark)
		fmt.Fprint(page, "0 g\n")
		x = margin + 38
	}
	if title != "" {
		text(page, "F2", titleSize, x, y-titleSize, fitAt(title, width-margin-x, titleSize))
		y -= titleSize + 6
	}
	if subtitle != "" {
		text(page, "F1", subSize, x, y-subSize, fitAt(subtitle, width-margin-x, subSize))
		y -= subSize + 6
	}
	if lh.Mark != "" {
		y = min(y, height-margin-30) - 6
	}
	for _, f := range lh.Facts {
		text(page, "F2", subSize, margin, y-subSize, fitAt(f.Label, factWidth-4, subSize))
		text(page, "F1", subSize, margin+factWidth, y-subSize, fitAt(f.Value, width-margin-margin-factWidth, subSize))
		y -= subSize + 4
	}
	return y - 6
}

// drawFooters writes the footer line on every page.
func drawFooters(pages []*bytes.Buffer, lh Letterhead) {
	if lh.Footer == "" {
		return
	}
	for i, p := range pages {
		fmt.Fprint(p, "0.4 g\n")
		text(p, "F1", 8, margin, 24, fitAt(lh.Footer, PageWidth-2*margin-120, 8))
		if lh.PageOf != "" {
			s := strings.NewReplacer("{n}", strconv.Itoa(i+1), "{m}", strconv.Itoa(len(pages))).Replace(lh.PageOf)
			text(p, "F1", 8, PageWidth-margin-Width(s, 8), 24, s)
		}
		fmt.Fprint(p, "0 g\n")
	}
}
