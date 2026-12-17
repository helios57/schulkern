package printouts

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The geometry of the control sheet (points).
const (
	controlWeeksPerPage = 4
	controlNameWidth    = 120.0
	controlHeadHeight   = 88.0
	controlRowHeight    = 22.0
	controlBox          = 12.0
	controlBottom       = 50.0
)

// WeekDates writes the days of a school week (its Monday to Friday) as "26.–30.10." or, across a month, "30.11.–04.12.".
func WeekDates(monday time.Time) string {
	friday := monday.AddDate(0, 0, 4)
	if monday.Month() == friday.Month() {
		return fmt.Sprintf("%d.–%d.%02d.", monday.Day(), friday.Day(), int(friday.Month()))
	}
	return fmt.Sprintf("%d.%02d.–%d.%02d.", monday.Day(), int(monday.Month()), friday.Day(), int(friday.Month()))
}

// ControlSheet is the control sheet (*Kontrollblatt*) of an offering: one row per participant and per school week of the
// epoch a group of four empty boxes to fill in by hand, at most four weeks to a page, the names repeated on each page.
// weeks are the Mondays of the epoch's school weeks. Nothing is entered digitally.
func ControlSheet(c Context, e catalog.Epoch, o *epochsv1.Offering, names []string, weeks []time.Time) ([]byte, error) {
	title := o.GetModuleTitle()
	if g := o.GetFields().GetGroupLabel(); g != "" {
		title += " · " + g
	}
	group := o.GetFields().GetGroupLabel()
	if group == "" {
		group = "–"
	}
	when := c.t(i18n.ExportNoTime, nil)
	if wd := o.GetFields().GetWeekday(); wd >= 1 && wd <= 5 && !o.GetFields().GetNoFixedTime() {
		when = c.weekday(int(wd)) + " " + o.GetStartsAt() + "–" + o.GetEndsAt()
	}
	room := o.GetRoomName()
	if room == "" {
		room = c.t(i18n.ExportNoRoom, nil)
	}
	lh := c.letterhead([]pdf.Fact{
		{Label: c.t(i18n.PrintFactOffering, nil), Value: o.GetModuleTitle()},
		{Label: c.t(i18n.PrintFactGroup, nil), Value: group},
		{Label: c.t(i18n.ExportFactEpoch, nil), Value: c.t(i18n.ExportEpoch, map[string]string{"n": strconv.Itoa(e.Number), "first": Day(e.First), "last": Day(e.Last)})},
		{Label: c.t(i18n.ExportFactTime, nil), Value: when},
		{Label: c.t(i18n.ExportFactRoom, nil), Value: room},
		{Label: c.t(i18n.ExportFactTeacher, nil), Value: strings.Join(o.GetTeacherNames(), ", ")},
	})
	heading := c.t(i18n.PrintControlTitle, map[string]string{"title": title})
	labels := []string{c.t(i18n.PrintBoxPresent, nil), c.t(i18n.PrintBoxOnTime, nil), c.t(i18n.PrintBoxTasks, nil), c.t(i18n.PrintBoxEffort, nil)}

	var pages []*pdf.Page
	for from := 0; from < max(len(weeks), 1); from += controlWeeksPerPage {
		chunk := weeks[min(from, len(weeks)):min(from+controlWeeksPerPage, len(weeks))]
		for start := 0; start < max(len(names), 1); {
			p := pdf.NewPage()
			var top float64
			if len(pages) == 0 {
				top = p.Header(heading, "", lh)
			} else {
				top = pdf.PageHeight - pdf.Margin
				p.Text(true, 11, pdf.Margin, top-11, heading)
				top -= 22
			}
			// The rows that fit below the head of the table.
			fit := max(1, int((top-controlHeadHeight-controlBottom)/controlRowHeight))
			end := min(start+fit, len(names))
			drawControlPage(p, top, chunk, labels, c.t(i18n.ExportColName, nil), names[start:end])
			pages = append(pages, p)
			start = end
			if start >= len(names) {
				break
			}
		}
	}
	return compose(pages, lh), nil
}

// drawControlPage draws the head (the dates of each week over four turned labels) and one row per name below y.
func drawControlPage(p *pdf.Page, top float64, weeks []time.Time, labels []string, nameHeader string, names []string) {
	cell := (pdf.PageWidth - 2*pdf.Margin - controlNameWidth) / float64(controlWeeksPerPage*4)
	left := pdf.Margin
	headBottom := top - controlHeadHeight
	bottom := headBottom - float64(len(names))*controlRowHeight
	p.Fill(pdf.RGB{R: 0.9, G: 0.9, B: 0.9}, left, headBottom, pdf.PageWidth-2*pdf.Margin, controlHeadHeight)
	p.Box(left, bottom, pdf.PageWidth-2*pdf.Margin, top-bottom, 0.5)
	p.Line(left, headBottom, pdf.PageWidth-pdf.Margin, headBottom, 0.5)
	p.Text(true, 9, left+3, headBottom+4, nameHeader)
	for i, monday := range weeks {
		x := left + controlNameWidth + float64(i*4)*cell
		p.Line(x, bottom, x, top, 0.5)
		p.TextCentre(true, 8, x, top-11, 4*cell, WeekDates(monday))
		p.Line(x, top-16, x+4*cell, top-16, 0.5)
		for j, l := range labels {
			bx := x + float64(j)*cell
			if j > 0 {
				p.Line(bx, bottom, bx, top-16, 0.25)
			}
			p.TextUp(false, 6.5, bx+cell/2+2.5, headBottom+3, controlHeadHeight-22, l)
		}
	}
	for r, name := range names {
		y := headBottom - float64(r+1)*controlRowHeight
		p.Line(left, y, pdf.PageWidth-pdf.Margin, y, 0.25)
		p.TextIn(false, 9, left+3, y+7, controlNameWidth-6, name)
		for i := range weeks {
			for j := 0; j < 4; j++ {
				bx := left + controlNameWidth + float64(i*4+j)*cell + (cell-controlBox)/2
				p.Box(bx, y+(controlRowHeight-controlBox)/2, controlBox, controlBox, 0.6)
			}
		}
	}
}
