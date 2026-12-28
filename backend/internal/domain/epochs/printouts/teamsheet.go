package printouts

import (
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The day sheet of the team (#565; REQ-CUST-GOV-100; UJ-17.S245): one row per person, one column per block and *Erinnern*, on A4 portrait pages with the head
// of the table on every page, the notes of the day under it. The colour of a cell never says anything alone: a word or a sign stands with it.

const (
	teamNameWidth   = 84.0
	teamRemindWidth = 104.0
	teamNotesHeight = 64.0
)

// TeamCellKind is how somebody is in a block.
type TeamCellKind int

// The kinds; TeamHere is the zero value.
const (
	TeamHere TeamCellKind = iota
	TeamOff
	TeamElsewhere
	TeamAbsent
	// TeamUnknown: she is in no staff plan.
	TeamUnknown
)

// TeamSheetDuty is an offering or a coaching in a cell: its lines, the first one what it is.
type TeamSheetDuty struct {
	Lines  []string
	Colour int32
	Grey   bool
	Open   bool
}

// TeamSheetCell is one block of a person; Place says where she is when it is elsewhere.
type TeamSheetCell struct {
	Kind   TeamCellKind
	Place  string
	Duties []TeamSheetDuty
}

// TeamSheetRow is a person.
type TeamSheetRow struct {
	Name      string
	Cells     []TeamSheetCell
	Reminders []string
}

// TeamSheetData is the day sheet of the team.
type TeamSheetData struct {
	Epoch, Weekday int
	Date           time.Time
	Site, Level    string
	Present        int
	Windows        []SheetWindow
	Rows           []TeamSheetRow
	Notes          string
}

var (
	teamYellow = pdf.RGB{R: 1, G: 0.95, B: 0.66}
	teamGrey   = pdf.RGB{R: 0.86, G: 0.86, B: 0.86}
	teamNumber = pdf.RGB{R: 0.45, G: 0.45, B: 0.45}
)

type teamBlock struct {
	lines  []string
	fill   pdf.RGB
	filled bool
	bold   bool
	number bool // the grey number of a block in which she is there and not assigned
}

// teamBlocks lays out a cell: what she does, else the word or sign of how she is.
func (c Context) teamBlocks(x TeamSheetCell, win SheetWindow, width float64) (out []teamBlock) {
	wrap := func(lines ...string) (all []string) {
		for _, l := range lines {
			all = append(all, pdf.Wrap(l, width, sheetBodySize, false, 3)...)
		}
		return all
	}
	switch x.Kind {
	case TeamHere:
		if len(x.Duties) == 0 && !win.Fixed {
			out = append(out, teamBlock{lines: []string{strconv.Itoa(win.Number)}, number: true})
		}
	case TeamAbsent:
		out = append(out, teamBlock{lines: []string{c.t(i18n.DaySheetNotThere, nil)}, fill: teamGrey, filled: true, bold: true})
	case TeamElsewhere:
		if len(x.Duties) == 0 {
			out = append(out, teamBlock{lines: wrap(x.Place), fill: teamGrey, filled: true})
		}
	case TeamOff:
		if len(x.Duties) == 0 {
			out = append(out, teamBlock{lines: []string{"–"}, fill: teamYellow, filled: true})
		}
	}
	for _, d := range x.Duties {
		b := teamBlock{lines: wrap(d.Lines...), bold: d.Open}
		if b.fill, b.filled = Tint(d.Colour); d.Grey {
			b.fill, b.filled = teamGrey, true
		}
		out = append(out, b)
	}
	return out
}

func (b teamBlock) height() float64 { return float64(len(b.lines))*sheetLead + 2*sheetPad }

// TeamSheet draws the day sheet of the team as an A4 portrait PDF.
func TeamSheet(c Context, d TeamSheetData) ([]byte, error) {
	day := c.t(i18n.Key("daysheet.day."+strconv.Itoa(d.Weekday)), nil) + " " + Day(d.Date)
	heading := c.t(i18n.TeamSheetTitle, map[string]string{"day": day, "n": strconv.Itoa(d.Epoch)})
	var facts []pdf.Fact
	if d.Site != "" {
		facts = append(facts, pdf.Fact{Label: c.t(i18n.TeamSheetSite, nil), Value: d.Site})
	}
	if d.Level != "" {
		facts = append(facts, pdf.Fact{Label: c.t(i18n.TeamSheetLevel, nil), Value: d.Level})
	}
	lh := c.letterhead(facts)
	left, right := pdf.Margin, pdf.PageWidth-pdf.Margin
	width := (right - left - teamNameWidth - teamRemindWidth) / float64(max(len(d.Windows), 1))
	var pages []*pdf.Page
	var page *pdf.Page
	var top, y float64
	remindX := right - teamRemindWidth
	start := func() {
		page = pdf.NewPage()
		if len(pages) == 0 {
			top = page.Header(heading, c.t(i18n.TeamSheetPresent, map[string]string{"n": strconv.Itoa(d.Present)}), lh)
		} else {
			top = pdf.PageHeight - pdf.Margin
			page.Text(true, 11, left, top-11, heading)
			top -= 22
		}
		bottom := top - sheetHeadHeight
		page.Fill(pdf.RGB{R: 0.9, G: 0.9, B: 0.9}, left, bottom, right-left, sheetHeadHeight)
		page.Line(left, top, right, top, 0.4)
		page.Line(left, bottom, right, bottom, 0.4)
		page.Text(true, 8, left+sheetPad, bottom+sheetHeadHeight/2-3, c.t(i18n.ExportColName, nil))
		for w, win := range d.Windows {
			x, label := left+teamNameWidth+float64(w)*width, "W"+strconv.Itoa(win.Number)
			if win.Fixed {
				label = win.Label
			}
			page.TextIn(true, 7, x+sheetPad, bottom+sheetHeadHeight-10, width-2*sheetPad, label)
			page.TextIn(false, 5.6, x+sheetPad, bottom+4, width-2*sheetPad, win.Start+"–"+win.End)
		}
		page.TextIn(true, 8, remindX+sheetPad, bottom+sheetHeadHeight/2-3, teamRemindWidth-2*sheetPad, c.t(i18n.TeamSheetRemind, nil))
		y = bottom
		pages = append(pages, page)
	}
	finish := func() {
		for w := 0; w <= len(d.Windows); w++ {
			page.Line(left+teamNameWidth+float64(w)*width, y, left+teamNameWidth+float64(w)*width, top, 0.4)
		}
		page.Line(left, y, left, top, 0.4)
		page.Line(right, y, right, top, 0.4)
	}
	start()
	for _, r := range d.Rows {
		height := sheetMinRow
		blocks := make([][]teamBlock, len(d.Windows))
		for w := range d.Windows {
			if w >= len(r.Cells) {
				continue
			}
			blocks[w] = c.teamBlocks(r.Cells[w], d.Windows[w], width-2*sheetPad)
			h := 0.0
			for _, b := range blocks[w] {
				h += b.height()
			}
			height = max(height, h)
		}
		var remind []string
		for _, l := range r.Reminders {
			remind = append(remind, pdf.Wrap(l, teamRemindWidth-2*sheetPad, sheetBodySize, false, 3)...)
		}
		height = max(height, float64(len(remind))*sheetLead+2*sheetPad)
		if y-height < sheetBottom {
			finish()
			start()
		}
		page.TextIn(true, 8, left+sheetPad, y-sheetPad-8, teamNameWidth-2*sheetPad, r.Name)
		for w := range d.Windows {
			x, at := left+teamNameWidth+float64(w)*width, y
			for i, b := range blocks[w] {
				h := b.height()
				if i+1 == len(blocks[w]) {
					h = at - (y - height) // the last one fills the cell, so a colour never ends in the middle
				}
				if b.filled {
					page.Fill(b.fill, x, at-h, width, h)
				}
				for n, line := range b.lines {
					if b.number {
						page.TextColoured(teamNumber, false, sheetBodySize, x+sheetPad, at-sheetPad-sheetBodySize, width-2*sheetPad, line)
						continue
					}
					page.TextIn(b.bold, sheetBodySize, x+sheetPad, at-sheetPad-sheetBodySize-float64(n)*sheetLead, width-2*sheetPad, line)
				}
				at -= h
			}
		}
		for n, line := range remind {
			page.TextIn(false, sheetBodySize, remindX+sheetPad, y-sheetPad-sheetBodySize-float64(n)*sheetLead, teamRemindWidth-2*sheetPad, line)
		}
		y -= height
		page.Line(left, y, right, y, 0.25)
	}
	finish()
	// The notes of the day: what is written, and room to write by hand.
	var notes []string
	for _, l := range strings.Split(d.Notes, "\n") {
		notes = append(notes, pdf.Wrap(l, right-left-2*sheetPad, 8, false, 12)...)
	}
	legend := pdf.Wrap(c.t(i18n.TeamSheetLegend, nil), right-left, 7, false, 3)
	box := max(teamNotesHeight, float64(len(notes))*10+24)
	if y-box-float64(len(legend))*9-14 < sheetBottom {
		start()
		finish()
	}
	for i, l := range legend {
		page.Text(false, 7, left, y-10-float64(i)*9, l)
	}
	y -= float64(len(legend))*9 + 14
	page.Line(left, y, right, y, 0.4)
	page.Line(left, y-box, right, y-box, 0.4)
	page.Line(left, y, left, y-box, 0.4)
	page.Line(right, y, right, y-box, 0.4)
	page.Text(true, 8, left+sheetPad, y-11, c.t(i18n.TeamSheetNotes, nil))
	for i, l := range notes {
		page.Text(false, 8, left+sheetPad, y-22-float64(i)*10, l)
	}
	return compose(pages, lh), nil
}
