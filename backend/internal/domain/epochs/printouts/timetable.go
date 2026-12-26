package printouts

import (
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The geometry of the timetable of all offerings (points): the lowest line of a page above its footer, and the gap between cards.
const (
	timetableBottom = 50.0
	timetableGap    = 2.0
	timetableTime   = 9.0
)

// ttCard is one offering in a window: its lines and its colour.
type ttCard struct {
	lines  []planLine
	fill   pdf.RGB
	tinted bool
	fixed  bool
	other  bool   // an offering of another grid: the frame
	mark   string // *eingeschrieben*, *wartet* or *Schnuppern* of the student whose timetable it is, at the top right
	waits  bool   // the hourglass instead of the tick
}

func (k ttCard) height() float64 {
	h := float64(len(k.lines))*planLead + 2*planPad
	if k.mark != "" {
		h += planLead
	}
	return h
}

// markOf is the mark of the student's own enrolment in an offering, "" without one, and whether it waits.
func (c Context) markOf(v *epochsv1.GetTimetableResponse, offering string) (string, bool) {
	for _, e := range v.GetEnrolments() {
		switch {
		case e.GetOfferingId() != offering:
		case e.GetStatus() != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED:
			return c.t(i18n.PrintMarkWaits, nil), true
		case e.GetTrial():
			return c.t(i18n.PrintMarkTrial, nil), false
		default:
			return c.t(i18n.PrintMarkIn, nil), false
		}
	}
	return "", false
}

// sign draws the tick or the hourglass, five points wide, with its lower left corner at x and y.
func sign(p *pdf.Page, waits bool, x, y float64) {
	lines := [][4]float64{{0, 2.2, 1.8, 0.4}, {1.8, 0.4, 5, 4.8}}
	if waits {
		lines = [][4]float64{{0.5, 5, 4.5, 5}, {0.5, 0, 4.5, 0}, {0.5, 5, 4.5, 0}, {4.5, 5, 0.5, 0}}
	}
	for _, l := range lines {
		p.Line(x+l[0], y+l[1], x+l[2], y+l[3], 0.8)
	}
}

// timetableSheet is the page being written.
type timetableSheet struct {
	c       Context
	heading string
	pages   []*pdf.Page
	p       *pdf.Page
	y       float64
	colW    float64
	left    float64
}

// next starts a page with the heading and, inside the grid, the weekdays.
func (t *timetableSheet) next(days bool) {
	t.p = pdf.NewPage()
	t.pages = append(t.pages, t.p)
	t.y = pdf.PageHeight - pdf.Margin
	t.p.Text(true, 10, pdf.Margin, t.y-10, t.heading)
	t.y -= 20
	if days {
		t.days()
	}
}

func (t *timetableSheet) days() {
	t.p.Fill(pdf.RGB{R: 0.9, G: 0.9, B: 0.9}, t.left, t.y-planHeadRow, pdf.PageWidth-2*pdf.Margin, planHeadRow)
	for wd := 1; wd <= 5; wd++ {
		t.p.TextCentre(true, 8, t.left+planTimeWidth+float64(wd-1)*t.colW, t.y-planHeadRow+4, t.colW, t.c.weekday(wd))
	}
	t.y -= planHeadRow
}

// card is what an offering shows in the timetable: the title, its own time, the room, the teachers, WS and Art. Participants are
// never printed.
func (c Context) card(o *epochsv1.Offering, width float64) ttCard {
	k := ttCard{other: o.GetOtherGrid()}
	k.fill, k.tinted = colourOf(o)
	add := func(bold bool, text string, limit int) {
		if text == "" {
			return
		}
		for _, l := range pdf.Wrap(text, width-2*planPad, planBodySize, bold, limit) {
			k.lines = append(k.lines, planLine{bold, l, planBodySize})
		}
	}
	add(true, titleOf(o), 4)
	if o.GetFields().GetOwnStart() != "" {
		add(false, o.GetStartsAt()+"–"+o.GetEndsAt(), 1)
	}
	add(false, o.GetRoomName(), 2)
	add(false, strings.Join(o.GetTeacherNames(), ", "), 3)
	add(false, c.kindLine(o), 2)
	if k.other {
		add(false, o.GetGridName(), 2)
	}
	return k
}

// kindLine is "1,5 WS · Input", without weekly hours only the Art.
func (c Context) kindLine(o *epochsv1.Offering) string {
	if ws := o.GetWorkloadTenths(); ws > 0 {
		return c.t(i18n.PrintWS, map[string]string{"n": c.tenths(ws)}) + " · " + c.artOf(o)
	}
	return c.artOf(o)
}

// Timetable is the timetable of all offerings of an epoch on one grid (*Angebote nach Zeitfenstern*): the weekdays side by side,
// one row per window with every offering in it, also the extra windows, on as many A4 pages as it needs, and below it the offerings
// without a fixed time.
func Timetable(c Context, e catalog.Epoch, v *epochsv1.GetTimetableResponse) []byte {
	grid := ""
	for _, g := range v.GetGrids() {
		if g.GetId() == v.GetGridId() {
			grid = g.GetName()
		}
	}
	facts := []pdf.Fact{{Label: c.t(i18n.ExportFactEpoch, nil), Value: c.t(i18n.PrintCatalogueEpoch,
		map[string]string{"n": strconv.Itoa(e.Number), "first": e.First.Format("02.01."), "last": Day(e.Last)})}}
	if len(v.GetGrids()) > 1 {
		facts = append(facts, pdf.Fact{Label: c.t(i18n.PrintFactGrid, nil), Value: grid})
	}
	if c.Student != "" {
		facts = append(facts, pdf.Fact{Label: c.t(i18n.PrintFactStudent, nil), Value: c.Student})
	}
	lh := c.letterhead(facts)
	t := &timetableSheet{c: c, heading: c.t(i18n.PrintTimetableTitle, nil), left: pdf.Margin,
		colW: (pdf.PageWidth - 2*pdf.Margin - planTimeWidth) / 5}
	t.p = pdf.NewPage()
	t.pages = []*pdf.Page{t.p}
	t.y = t.p.Header(t.heading, c.School.Name, lh)
	t.days()

	byID := map[string]*epochsv1.Offering{}
	for _, o := range v.GetOfferings() {
		byID[o.GetId()] = o
	}
	last := int32(0)
	slots := map[[2]int32]*epochsv1.TimetableSlot{}
	for _, s := range v.GetSlots() {
		slots[[2]int32{s.GetWeekday(), s.GetRow()}] = s
		last = max(last, s.GetRow())
	}
	for line := int32(1); line <= last; line++ {
		label := "" // an extra window has none
		var cards [5][]ttCard
		var times [5]string
		for wd := int32(1); wd <= 5; wd++ {
			s := slots[[2]int32{wd, line}]
			if s == nil {
				continue
			}
			if s.GetPosition() > 0 {
				label = "W" + strconv.Itoa(int(s.GetPosition()))
			}
			times[wd-1] = s.GetStartsAt() + "–" + s.GetEndsAt()
			if s.GetFixedLabel() != "" {
				k := ttCard{fixed: true}
				for _, l := range pdf.Wrap(s.GetFixedLabel(), t.colW-2*timetableGap-2*planPad, planBodySize, false, 2) {
					k.lines = append(k.lines, planLine{false, l, planBodySize})
				}
				cards[wd-1] = []ttCard{k}
			}
			for _, id := range s.GetOfferingIds() {
				if o := byID[id]; o != nil {
					k := c.card(o, t.colW-2*timetableGap)
					k.mark, k.waits = c.markOf(v, id)
					cards[wd-1] = append(cards[wd-1], k)
				}
			}
		}
		t.row(label, times, cards)
	}
	t.outside(v, byID)
	return compose(t.pages, lh)
}

// stack is the height of a column of cards.
func stack(cards []ttCard) float64 {
	h := 0.0
	for _, k := range cards {
		h += k.height() + timetableGap
	}
	return h
}

// row writes the windows of one line. A row that does not fit the rest of the page starts on the next one; a row taller than a
// page goes on there, card by card.
func (t *timetableSheet) row(label string, times [5]string, cards [5][]ttCard) {
	fresh := pdf.PageHeight - pdf.Margin - 20 - planHeadRow - timetableBottom
	for part := 0; ; part++ {
		need := planMinRow
		for _, col := range cards {
			need = max(need, timetableTime+planPad+stack(col))
		}
		if need > t.y-timetableBottom && (part == 0 && need <= fresh || t.y < pdf.PageHeight/3) {
			t.next(true)
		}
		room := t.y - timetableBottom - timetableTime - planPad
		height := min(need, t.y-timetableBottom)
		top, bottom := t.y, t.y-height
		t.p.Text(true, planBodySize, t.left+2, top-planPad-planBodySize, label)
		left := false
		for wd := range cards {
			x := t.left + planTimeWidth + float64(wd)*t.colW
			if times[wd] == "" {
				t.p.Fill(pdf.RGB{R: 0.95, G: 0.95, B: 0.95}, x, bottom, t.colW, height)
				continue
			}
			t.p.Grey(0.45)
			t.p.TextIn(false, 6, x+planPad, top-planPad-6, t.colW-2*planPad, times[wd])
			t.p.Grey(0)
			y, used := top-timetableTime-planPad, 0.0
			for len(cards[wd]) > 0 {
				k := cards[wd][0]
				if used += k.height() + timetableGap; used > room+0.01 {
					break
				}
				t.draw(k, x+timetableGap, y)
				y -= k.height() + timetableGap
				cards[wd] = cards[wd][1:]
			}
			left = left || len(cards[wd]) > 0
		}
		for i := 0; i <= 5; i++ {
			x := t.left + planTimeWidth + float64(i)*t.colW
			t.p.Line(x, top, x, bottom, 0.25)
		}
		t.p.Line(t.left, top, t.left, bottom, 0.25)
		t.p.Line(t.left, top, pdf.PageWidth-pdf.Margin, top, 0.25)
		t.p.Line(t.left, bottom, pdf.PageWidth-pdf.Margin, bottom, 0.25)
		t.y = bottom
		if !left {
			return
		}
		t.next(true)
	}
}

// draw writes one card with its top at y.
func (t *timetableSheet) draw(k ttCard, x, y float64) {
	w, h := t.colW-2*timetableGap, k.height()
	switch {
	case k.fixed:
		t.p.Fill(pdf.RGB{R: 0.85, G: 0.85, B: 0.85}, x, y-h, w, h)
	case k.tinted:
		t.p.Fill(k.fill, x, y-h, w, h)
	}
	t.p.Box(x, y-h, w, h, 0.5)
	if k.other {
		t.p.Frame(OtherGrid(t.c.ThemeCSS), x+planFrame/2+0.25, y-h+planFrame/2+0.25, w-planFrame-0.5, h-planFrame-0.5, planFrame)
	}
	ty := y - planPad - planBodySize
	if k.mark != "" {
		word := pdf.Cut(k.mark, w-2*planPad-7, planBodySize, true)
		t.p.TextRight(true, planBodySize, x+w-planPad, ty, w-2*planPad, word)
		sign(t.p, k.waits, x+w-planPad-pdf.Measure(word, planBodySize, true)-7, ty)
		ty -= planLead
	}
	for _, l := range k.lines {
		t.p.TextIn(l.bold, planBodySize, x+planPad, ty, w-2*planPad, l.text)
		ty -= planLead
	}
}

// outside lists the offerings that stand in no window: those without a fixed time.
func (t *timetableSheet) outside(v *epochsv1.GetTimetableResponse, byID map[string]*epochsv1.Offering) {
	if len(v.GetUnplacedOfferingIds()) == 0 {
		return
	}
	line := func(bold bool, size, lead float64, text string) {
		if t.y-lead < timetableBottom {
			t.next(false)
		}
		t.p.Text(bold, size, pdf.Margin, t.y-size, text)
		t.y -= lead
	}
	t.y -= 14
	line(true, 9, 14, t.c.t(i18n.PrintUnplaced, nil))
	for _, id := range v.GetUnplacedOfferingIds() {
		o := byID[id]
		if o == nil {
			continue
		}
		parts := []string{titleOf(o)}
		if o.GetFields().GetWeekday() > 0 {
			parts = append(parts, t.c.weekday(int(o.GetFields().GetWeekday()))+" "+o.GetStartsAt()+"–"+o.GetEndsAt())
		}
		for _, x := range []string{o.GetRoomName(), strings.Join(o.GetTeacherNames(), ", "), t.c.kindLine(o)} {
			if x != "" {
				parts = append(parts, x)
			}
		}
		if mark, _ := t.c.markOf(v, id); mark != "" {
			parts = append(parts, mark)
		}
		for _, l := range pdf.Wrap("• "+strings.Join(parts, " · "), pdf.PageWidth-2*pdf.Margin, 8, false, 0) {
			line(false, 8, 10.5, l)
		}
	}
}
