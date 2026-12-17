package printouts

import (
	"strconv"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The day sheet *Blockzeiten* (slice 2E.6; REQ-CUST-ACAD-034; UJ-17.S65, E34): one row per person, one column per time
// window of a weekday and the empty column *Notizen*, on A4 portrait pages with the head of the table on every page and no row
// split. The package only draws what it is given; the service decides who is on the sheet and what each cell holds.

// The geometry of the day sheet (points).
const (
	sheetNameWidth  = 104.0
	sheetNotesWidth = 80.0
	sheetHeadHeight = 24.0
	sheetMinRow     = 20.0
	sheetBodySize   = 6.5
	sheetLead       = 7.4
	sheetPad        = 2.6
	sheetBottom     = 46.0
	sheetCellLines  = 4
)

// SheetWindow is a column of the sheet: a time window of the weekday, or a fixed block with its label.
type SheetWindow struct {
	Position   int
	Start, End string
	Fixed      bool
	Label      string
}

// SheetCell is one offering in a cell: its title with the group, its real times when it has an own time, and the colour of its
// Art or subject (1 to 12, 0 neutral). NotThere replaces whatever the cell holds.
type SheetCell struct {
	Title, Times string
	Trial        bool
	Colour       int32
	NotThere     bool
}

// SheetRow is a person: a staff member (Class empty) or a student with her class, and her cells by window index.
type SheetRow struct {
	Name, Class string
	Staff       bool
	Cells       [][]SheetCell
}

// SheetData is a day sheet.
type SheetData struct {
	Epoch   int
	Weekday int
	// Date is the day shown with its marks, or the zero time for the sheet of the weekday.
	Date time.Time
	// Grid names the time grid when the school has more than one; empty otherwise.
	Grid    string
	Windows []SheetWindow
	Rows    []SheetRow
}

// sheetLines are the lines a cell sets, each with its colour; the cell's lines are cut to the column.
func (c Context) sheetLines(cells []SheetCell, width float64) []string {
	var lines []string
	for _, cell := range cells {
		if cell.NotThere {
			return []string{c.t(i18n.DaySheetNotThere, nil)}
		}
		lines = append(lines, pdf.Wrap(cell.Title, width, sheetBodySize, false, 2)...)
		if cell.Trial {
			lines = append(lines, c.t(i18n.PrintTrial, nil))
		}
		if cell.Times != "" {
			lines = append(lines, cell.Times)
		}
	}
	return lines
}

// sheetBlock is the part of a cell that one offering fills.
type sheetBlock struct {
	lines  []string
	tint   pdf.RGB
	tinted bool
	bold   bool
	grey   bool
}

// sheetBlocks lays out the cell: one block per offering, or the one block *nicht da*.
func (c Context) sheetBlocks(cells []SheetCell, width float64) []sheetBlock {
	var out []sheetBlock
	for _, cell := range cells {
		if cell.NotThere {
			return []sheetBlock{{lines: []string{c.t(i18n.DaySheetNotThere, nil)}, bold: true, grey: true}}
		}
		b := sheetBlock{lines: c.sheetLines([]SheetCell{cell}, width)}
		b.tint, b.tinted = Tint(cell.Colour)
		out = append(out, b)
	}
	return out
}

// DaySheet draws the day sheet as an A4 portrait PDF.
func DaySheet(c Context, d SheetData) ([]byte, error) {
	day := c.t(i18n.Key("daysheet.day."+strconv.Itoa(d.Weekday)), nil)
	if !d.Date.IsZero() {
		day += " " + Day(d.Date)
	}
	heading := c.t(i18n.DaySheetTitle, map[string]string{"day": day, "n": strconv.Itoa(d.Epoch)})
	var facts []pdf.Fact
	if d.Grid != "" {
		facts = append(facts, pdf.Fact{Label: c.t(i18n.DaySheetGrid, nil), Value: d.Grid})
	}
	lh := c.letterhead(facts)

	// The columns: the names, one per window and the notes. A fixed block is as wide as a window.
	n := max(len(d.Windows), 1)
	width := (pdf.PageWidth - 2*pdf.Margin - sheetNameWidth - sheetNotesWidth) / float64(n)
	inner := width - 2*sheetPad

	type placed struct {
		row    SheetRow
		blocks [][]sheetBlock
		height float64
	}
	rows := make([]placed, len(d.Rows))
	for i, r := range d.Rows {
		p := placed{row: r, blocks: make([][]sheetBlock, len(d.Windows))}
		p.height = sheetMinRow
		for w := range d.Windows {
			if d.Windows[w].Fixed || w >= len(r.Cells) {
				continue
			}
			p.blocks[w] = c.sheetBlocks(r.Cells[w], inner)
			h := 0.0
			for _, b := range p.blocks[w] {
				h += float64(min(len(b.lines), sheetCellLines))*sheetLead + 2*sheetPad
			}
			p.height = max(p.height, h)
		}
		rows[i] = p
	}

	var pages []*pdf.Page
	var page *pdf.Page
	var top, y float64
	start := func() {
		page = pdf.NewPage()
		if len(pages) == 0 {
			top = page.Header(heading, "", lh)
		} else {
			top = pdf.PageHeight - pdf.Margin
			page.Text(true, 11, pdf.Margin, top-11, heading)
			top -= 22
		}
		y = top
		drawSheetHead(c, page, d, y, width)
		y -= sheetHeadHeight
		pages = append(pages, page)
	}
	// finish closes the page: the lines between the columns from the head down to the last row.
	finish := func() {
		xs := []float64{pdf.Margin, pdf.Margin + sheetNameWidth}
		for w := range d.Windows {
			xs = append(xs, pdf.Margin+sheetNameWidth+float64(w+1)*width)
		}
		xs = append(xs, pdf.PageWidth-pdf.Margin)
		for _, x := range xs {
			page.Line(x, y, x, top, 0.4)
		}
		page.Line(pdf.Margin, y, pdf.PageWidth-pdf.Margin, y, 0.4)
	}
	start()
	for i, r := range rows {
		if y-r.height < sheetBottom {
			finish()
			start()
		}
		drawSheetRow(c, page, d, r.row, r.blocks, y, r.height, width)
		y -= r.height
		page.Line(pdf.Margin, y, pdf.PageWidth-pdf.Margin, y, 0.25)
		// A heavier line between the staff and the students.
		if r.row.Staff && (i+1 == len(rows) || !rows[i+1].row.Staff) {
			page.Line(pdf.Margin, y, pdf.PageWidth-pdf.Margin, y, 0.9)
		}
	}
	finish()
	return compose(pages, lh), nil
}

// drawSheetHead draws the head row of the table at y: the names, one column per window with its position and times (a fixed
// block with its label, shaded) and the notes.
func drawSheetHead(c Context, p *pdf.Page, d SheetData, y, width float64) {
	left := pdf.Margin
	bottom := y - sheetHeadHeight
	p.Fill(pdf.RGB{R: 0.9, G: 0.9, B: 0.9}, left, bottom, pdf.PageWidth-2*pdf.Margin, sheetHeadHeight)
	p.Line(left, y, pdf.PageWidth-pdf.Margin, y, 0.4)
	p.Line(left, bottom, pdf.PageWidth-pdf.Margin, bottom, 0.4)
	p.Text(true, 8, left+sheetPad, bottom+sheetHeadHeight/2-3, c.t(i18n.ExportColName, nil))
	for w, win := range d.Windows {
		x := left + sheetNameWidth + float64(w)*width
		label := "W" + strconv.Itoa(win.Position)
		if win.Fixed {
			label = win.Label
		}
		p.TextIn(true, 8, x+sheetPad, bottom+sheetHeadHeight-10, width-2*sheetPad, label)
		p.TextIn(false, 6.5, x+sheetPad, bottom+4, width-2*sheetPad, win.Start+"–"+win.End)
	}
	x := left + sheetNameWidth + float64(len(d.Windows))*width
	p.TextIn(true, 8, x+sheetPad, bottom+sheetHeadHeight/2-3, sheetNotesWidth-2*sheetPad, c.t(i18n.DaySheetNotes, nil))
}

// drawSheetRow draws one person: the name and class, the offerings of each window on the colour of their Art or subject, a
// shaded fixed block and the empty notes.
func drawSheetRow(c Context, p *pdf.Page, d SheetData, r SheetRow, blocks [][]sheetBlock, y, height, width float64) {
	left := pdf.Margin
	bottom := y - height
	p.TextIn(false, 8, left+sheetPad, y-sheetPad-8, sheetNameWidth-2*sheetPad, r.Name)
	sub := r.Class
	if r.Staff {
		sub = c.t(i18n.ExportFactTeacher, nil)
	}
	p.Grey(0.35)
	p.TextIn(false, sheetBodySize, left+sheetPad, y-sheetPad-8-sheetLead-1, sheetNameWidth-2*sheetPad, sub)
	p.Grey(0)
	for w, win := range d.Windows {
		x := left + sheetNameWidth + float64(w)*width
		if win.Fixed {
			p.Fill(pdf.RGB{R: 0.88, G: 0.88, B: 0.88}, x, bottom, width, height)
			continue
		}
		top := y
		for _, b := range blocks[w] {
			h := float64(min(len(b.lines), sheetCellLines))*sheetLead + 2*sheetPad
			if b.grey {
				p.Fill(pdf.RGB{R: 0.86, G: 0.86, B: 0.86}, x, top-h, width, h)
			} else if b.tinted {
				p.Fill(b.tint, x, top-h, width, h)
			}
			for i, line := range b.lines {
				if i >= sheetCellLines {
					break
				}
				p.TextIn(b.bold, sheetBodySize, x+sheetPad, top-sheetPad-sheetBodySize-float64(i)*sheetLead, width-2*sheetPad, line)
			}
			top -= h
		}
	}
}
