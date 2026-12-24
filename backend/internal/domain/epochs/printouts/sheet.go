package printouts

import (
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// sheet writes blocks one under the other on A4 pages: a block that does not fit goes on the next page (the reports and statistics of
// milestone 2G).
type sheet struct {
	c     Context
	pages []*pdf.Page
	p     *pdf.Page
	y     float64
}

const (
	pageFoot   = 42.0 // above the footer line
	pageRoom   = pdf.PageHeight - pdf.Margin - pageFoot
	sheetWidth = pdf.PageWidth - 2*pdf.Margin
	bodySize   = 9.0
	bodyLead   = 11.5
)

func (c Context) newSheet(title, subtitle string, lh pdf.Letterhead) *sheet {
	s := &sheet{c: c}
	s.page()
	s.y = s.p.Header(title, subtitle, lh)
	return s
}

func (s *sheet) page() {
	s.p = pdf.NewPage()
	s.pages = append(s.pages, s.p)
	s.y = pdf.PageHeight - pdf.Margin
}

// need starts a new page unless the height fits on this one.
func (s *sheet) need(h float64) {
	if s.y-h < pageFoot {
		s.page()
	}
}

// finish writes the footers: the pages count from 1 within this sheet, also when it becomes a part of a larger file.
func (s *sheet) finish(lh pdf.Letterhead) []*pdf.Page {
	for i, p := range s.pages {
		p.Footer(lh, i+1, len(s.pages))
	}
	return s.pages
}

// heading is the title of a block; with is the height of what must follow on the same page.
func (s *sheet) heading(text string, with float64) {
	s.need(20 + with)
	s.y -= 8
	s.p.Text(true, 10.5, pdf.Margin, s.y-10.5, text)
	s.y -= 16
}

// text is a paragraph over the full width; lead is a bold beginning on its first line ("" for none).
func (s *sheet) text(lead, body string) {
	if lead != "" {
		lead += " "
	}
	in := pdf.Measure(lead, bodySize, true)
	body = strings.Join(strings.Fields(body), " ")
	lines := pdf.Wrap(body, sheetWidth-in, bodySize, false, 0)
	if in > 0 && len(lines) > 1 {
		// Only the first line stands beside the lead.
		lines = append(lines[:1:1], pdf.Wrap(strings.TrimPrefix(body, lines[0]), sheetWidth, bodySize, false, 0)...)
	}
	for i, l := range lines {
		s.need(bodyLead)
		x := pdf.Margin
		if i == 0 && lead != "" {
			s.p.Text(true, bodySize, x, s.y-bodySize, lead)
			x += in
		}
		s.p.Text(false, bodySize, x, s.y-bodySize, l)
		s.y -= bodyLead
	}
}

// box is a figure of the row of figures.
type box struct{ label, value, text string }

// boxes draws up to four figures side by side.
func (s *sheet) boxes(list []box) {
	const height, gap = 46.0, 8.0
	s.need(height + 6)
	w := (sheetWidth - 3*gap) / 4
	for i, b := range list {
		x := pdf.Margin + float64(i)*(w+gap)
		s.p.Box(x, s.y-height, w, height, 0.7)
		s.p.TextIn(false, 8, x+6, s.y-12, w-8, b.label)
		s.p.TextIn(true, 15, x+6, s.y-28, w-12, b.value)
		s.p.TextIn(false, 8, x+6, s.y-40, w-8, b.text)
	}
	s.y -= height + 4
}

// col is a column of a table: its share of the width, and whether its cells stand at the right.
type col struct {
	head  string
	share float64
	right bool
}

// cell is one cell of a table.
type cell struct {
	text string
	bold bool
}

func plain(texts ...string) []cell {
	out := make([]cell, len(texts))
	for i, t := range texts {
		out[i] = cell{text: t}
	}
	return out
}

func strong(texts ...string) []cell {
	out := plain(texts...)
	for i := range out {
		out[i].bold = true
	}
	return out
}

// table draws a table over the full width; its head is repeated on every page, and a cell is wrapped to at most two lines.
func (s *sheet) table(cols []col, rows [][]cell) {
	const pad = 3.0
	total := 0.0
	for _, c := range cols {
		total += c.share
	}
	// A column at the left that follows one at the right keeps a gap to its figures.
	widths, gaps := make([]float64, len(cols)), make([]float64, len(cols))
	for i, c := range cols {
		widths[i] = sheetWidth * c.share / total
		if i > 0 && !c.right && cols[i-1].right {
			gaps[i] = 7
		}
	}
	draw := func(cells []cell, lines [][]string, bold bool, height float64) {
		x := pdf.Margin
		for i, c := range cols {
			for n, l := range lines[i] {
				y := s.y - pad - bodySize - float64(n)*(bodySize+1.5) + 1
				if c.right {
					s.p.TextRight(bold || cells[i].bold, bodySize, x+widths[i]-pad, y, widths[i]-pad, l)
				} else {
					s.p.TextIn(bold || cells[i].bold, bodySize, x+gaps[i], y, widths[i]-gaps[i]-pad, l)
				}
			}
			x += widths[i]
		}
		s.y -= height
	}
	wrap := func(cells []cell, bold bool) ([][]string, float64) {
		out, most := make([][]string, len(cols)), 1
		for i := range cols {
			out[i] = pdf.Wrap(cells[i].text, widths[i]-gaps[i]-pad, bodySize, bold || cells[i].bold, 2)
			most = max(most, len(out[i]))
		}
		return out, float64(most)*(bodySize+1.5) + pad
	}
	heads := make([]cell, len(cols))
	for i, c := range cols {
		heads[i] = cell{text: c.head}
	}
	headLines, headHeight := wrap(heads, true)
	head := func() {
		draw(heads, headLines, true, headHeight)
		s.p.Line(pdf.Margin, s.y, pdf.PageWidth-pdf.Margin, s.y, 0.8)
	}
	s.need(headHeight + 16)
	head()
	for _, r := range rows {
		lines, height := wrap(r, false)
		if s.y-height < pageFoot {
			s.page()
			head()
		}
		draw(r, lines, false, height)
		s.p.Line(pdf.Margin, s.y, pdf.PageWidth-pdf.Margin, s.y, 0.25)
	}
}

// bar is one line of a summary with bars: the track is its share of the longest one, the fill the share completed.
type bar struct {
	name, value string
	track, fill float64
}

// bars draws the lines in three columns, read from left to right.
func (s *sheet) bars(list []bar) {
	const gap, name, value, height = 14.0, 64.0, 60.0, 13.0
	w := (sheetWidth - 2*gap) / 3
	for i, b := range list {
		if i%3 == 0 {
			s.need(height)
			s.y -= height
		}
		x := pdf.Margin + float64(i%3)*(w+gap)
		s.p.TextIn(false, 8, x, s.y+3, name-3, b.name)
		s.p.TextRight(false, 8, x+w, s.y+3, value, b.value)
		room := w - name - value - 4
		if b.track > 0 {
			s.p.Box(x+name, s.y+2.5, room*b.track, 6, 0.5)
			s.p.Fill(pdf.RGB{}, x+name, s.y+2.5, room*b.track*b.fill, 6)
		}
	}
	s.y -= 2
}

// count is a text with a number, in the singular for one.
func (c Context) count(one, many i18n.Key, n int32) string {
	if n == 1 {
		return c.t(one, nil)
	}
	return c.n(many, n)
}

func (c Context) n(key i18n.Key, n int32) string {
	return c.t(key, map[string]string{"n": strconv.Itoa(int(n))})
}
