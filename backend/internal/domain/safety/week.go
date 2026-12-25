package safety

import (
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The week overview for the emergency folder (REQ-CUST-SAFE-014; board AttendanceWeekPdf): who is at the site in which part of which weekday, by the
// weeks alone, on A4 portrait. It is what is left when power and network fail.

// sheet is one of them.
type sheet struct {
	look         lists.Look
	site         place
	levels       []place
	monday       time.Time
	days         []onsite.Day
	phone        string
	noNumbers    bool
	ask          string
	columns      []column
	sums         [][2]int // the children and the adults of each column
	names        map[string]string
	groups       []sheetGroup
	missingStaff bool
}

// column is a part of a weekday.
type column struct {
	day  int
	part settings.Part
}

type sheetGroup struct {
	name string
	rows []sheetRow
}

type sheetRow struct {
	name  string
	adult bool
	marks []mark
}

// mark says how much of a part somebody is there.
type mark int

const (
	absent mark = iota
	partly
	whole
)

func (w *sheet) t(k i18n.Key, p map[string]string) string { return i18n.T(w.look.Locale, k, p) }

func (w *sheet) name() string {
	return strings.Trim(w.t(i18n.AttendanceWeekFile, nil)+"-"+lists.FileWord(w.site.Name), "-") + "-" + w.monday.Format(time.DateOnly) + ".pdf"
}

// markOf is how much of the part she is at the site.
func markOf(s onsite.Somebody, siteID, from, until string) mark {
	there, all := false, from
	for _, x := range s.Stays {
		if x.State != onsite.Here || x.SiteID != siteID || x.From >= until || x.Until <= from {
			continue
		}
		there = true
		if x.From <= all {
			all = max(all, x.Until)
		}
	}
	switch {
	case !there:
		return absent
	case all >= until:
		return whole
	}
	return partly
}

// collect turns the five days into one row per person with a mark per part.
func (w *sheet) collect() {
	for i, d := range w.days {
		for _, part := range settings.DayParts {
			if from, until := d.Times.Window(part); from < until {
				w.columns = append(w.columns, column{i, part})
			}
		}
	}
	w.sums = make([][2]int, len(w.columns))
	type somebody struct {
		onsite.Entry
		marks []mark
	}
	byID := map[string]*somebody{}
	var order []string
	for c, col := range w.columns {
		d := w.days[col.day]
		from, until := d.Times.Window(col.part)
		for _, s := range d.People {
			m := markOf(s, w.site.ID, from, until)
			if m == absent {
				continue
			}
			if byID[s.ID] == nil {
				// An adult stands with the level of her first part.
				i := slices.IndexFunc(s.Stays, func(x onsite.Stay) bool { return x.State == onsite.Here && x.SiteID == w.site.ID })
				byID[s.ID] = &somebody{Entry: onsite.Entry{Somebody: s, Level: s.Stays[i].LevelID}, marks: make([]mark, len(w.columns))}
				order = append(order, s.ID)
			}
			byID[s.ID].marks[c] = m
		}
		// The numbers are those of the list: whoever is at two sites in a part counts at one of them.
		for _, e := range d.In(w.site.ID, col.part).Here {
			if e.Kind == onsite.Grownup {
				w.sums[c][1]++
			} else {
				w.sums[c][0]++
			}
		}
	}
	var all onsite.View
	for _, id := range order {
		all.Here = append(all.Here, byID[id].Entry)
	}
	w.names = all.Names()
	slices.SortStableFunc(all.Here, func(a, b onsite.Entry) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		return strings.Compare(people.Sorted(w.names[a.ID]), people.Sorted(w.names[b.ID]))
	})
	w.missingStaff = !slices.ContainsFunc(w.days, func(d onsite.Day) bool { return d.Planned[w.site.ID] })
	known := func(id string) bool { return slices.ContainsFunc(w.levels, func(l place) bool { return l.ID == id }) }
	for _, l := range append(slices.Clone(w.levels), place{Name: w.t(i18n.AttendanceNoLevel, nil)}) {
		g := sheetGroup{name: l.Name}
		for _, e := range all.Here {
			if e.Level == l.ID || l.ID == "" && !known(e.Level) {
				g.rows = append(g.rows, sheetRow{w.names[e.ID], e.Kind == onsite.Grownup, byID[e.ID].marks})
			}
		}
		if len(g.rows) > 0 {
			w.groups = append(w.groups, g)
		}
	}
}

// The measures of the table, in points.
const (
	weekWidth = pdf.PageWidth - 2*pdf.Margin
	weekName  = 118.0
	weekSize  = 8.0
	weekRow   = 11.0
	weekFoot  = pdf.Margin + 39
)

// render draws the sheet.
func (w *sheet) render() []byte {
	w.collect()
	lh := w.look.Letterhead()
	cell := (weekWidth - weekName) / float64(max(len(w.columns), 1))
	x := func(c int) float64 { return pdf.Margin + weekName + float64(c)*cell }
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	// Each day begins with a line from the head to the last row.
	var top float64
	lines := func() {
		for c, col := range w.columns {
			if c == 0 || w.columns[c-1].day != col.day {
				page.Line(x(c), top, x(c), y, .8)
			}
		}
	}
	turn := func() {
		if page != nil {
			lines()
		}
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			title := w.t(i18n.AttendanceWeekTitle, nil)
			if w.site.Name != "" {
				title += ": " + w.site.Name
			}
			y = page.Header(title, w.look.School.Name+" · "+w.t(i18n.AttendanceWeekOf, map[string]string{"date": w.monday.Format("02.01.2006")}), lh)
			numbers := w.t(i18n.AttendanceWeekNumbers, nil)
			if w.phone != "" {
				numbers += " · " + w.t(i18n.ListEmergencySchool, map[string]string{"phone": lists.FormatPhone(w.phone)})
			}
			for _, t := range pdf.Wrap(numbers, weekWidth, 11, true, 0) {
				page.TextIn(true, 11, pdf.Margin, y-11, weekWidth, t)
				y -= 14
			}
			for _, t := range w.notes() {
				for _, s := range pdf.Wrap(t, weekWidth, 9, true, 0) {
					page.TextIn(true, 9, pdf.Margin, y-9, weekWidth, s)
					y -= 12
				}
			}
			y -= 4
		}
		top = y
		for c, col := range w.columns {
			if c == 0 || w.columns[c-1].day != col.day {
				n := 1
				for c+n < len(w.columns) && w.columns[c+n].day == col.day {
					n++
				}
				day := w.t(i18n.WeekdayShort(col.day+1), nil)
				page.TextCentre(true, weekSize, x(c), y-weekSize-1, float64(n)*cell, day)
			}
			page.TextCentre(true, weekSize, x(c), y-weekSize-1-weekRow, cell, w.t(partShort[col.part], nil))
		}
		y -= 2*weekRow + 2
		page.Line(pdf.Margin, y, pdf.Margin+weekWidth, y, .8)
	}
	turn()
	room := func(rows int) {
		if y-float64(rows)*weekRow < weekFoot {
			turn()
		}
	}
	for _, g := range w.groups {
		room(3)
		page.TextIn(true, 9, pdf.Margin, y-weekRow-1, weekWidth, g.name)
		y -= weekRow + 4
		for _, r := range g.rows {
			room(1)
			name := r.name
			if r.adult {
				name += " (" + w.t(i18n.AttendanceAdult, nil) + ")"
			}
			page.TextIn(r.adult, weekSize, pdf.Margin+2, y-weekSize, weekName-4, name)
			for c, m := range r.marks {
				side := 5.0
				left, bottom := x(c)+(cell-side)/2, y-weekSize-.5
				switch m {
				case whole:
					page.Fill(pdf.RGB{}, left, bottom, side, side)
				case partly:
					page.Box(left, bottom, side, side, 1)
				}
			}
			y -= weekRow
			page.Line(pdf.Margin, y, pdf.Margin+weekWidth, y, .2)
		}
	}
	if !w.noNumbers {
		room(4)
		y -= 4
		for i, k := range []i18n.Key{i18n.AttendanceChildren, i18n.AttendanceAdults, i18n.AttendanceAll} {
			page.TextIn(true, weekSize, pdf.Margin+2, y-weekSize, weekName-4, w.t(k, nil))
			for c, n := range w.sums {
				page.TextCentre(true, weekSize, x(c), y-weekSize, cell, itoa([]int{n[0], n[1], n[0] + n[1]}[i]))
			}
			y -= weekRow
			page.Line(pdf.Margin, y, pdf.Margin+weekWidth, y, .4)
		}
	}
	lines()
	for i, p := range pages {
		legend := pdf.Wrap(w.t(i18n.AttendanceWeekLegend, nil), weekWidth, weekSize, false, 0)
		for k, t := range legend {
			p.TextIn(false, weekSize, pdf.Margin, pdf.Margin+18+float64(len(legend)-1-k)*9, weekWidth, t)
		}
		p.TextIn(true, weekSize, pdf.Margin, pdf.Margin+8, weekWidth, w.t(i18n.AttendanceWeekFoot, nil))
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}

// notes are what the reader of the paper must know first.
func (w *sheet) notes() []string {
	var out []string
	if w.missingStaff {
		out = append(out, w.t(i18n.AttendanceNoPlan, map[string]string{"site": w.site.Name}))
	}
	if w.noNumbers {
		out = append(out, w.t(i18n.AttendanceAsk, map[string]string{"name": w.ask}))
	}
	return out
}

var partShort = map[settings.Part]i18n.Key{settings.Morning: i18n.AttendanceMorningShort, settings.Midday: i18n.AttendanceMiddayShort, settings.Afternoon: i18n.AttendanceAfternoonShort}
