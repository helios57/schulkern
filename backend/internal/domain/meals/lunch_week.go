package meals

import (
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The week of the lunch list on paper (board LunchWeekPdf; REQ-CUST-OPS-021, UJ-03.S88), A4 portrait: a column for each weekday, without hints.

// lunchWeek is one of them.
type lunchWeek struct {
	look      lists.Look
	list      lunchList
	site      string
	levelID   string
	monday    time.Time
	days      []listDay
	noNumbers bool
	ask       string
	search    lists.Search
}

const (
	lunchWidth = pdf.PageWidth - 2*pdf.Margin
	lunchSize  = 8.5
	lunchRow   = 11.0
	// lunchFoot is where the names end: the legend, the warning and the foot stand below it.
	lunchFoot = pdf.Margin + 48
)

func (w *lunchWeek) t(k i18n.Key, p map[string]string) string { return i18n.T(w.look.Locale, k, p) }

func (w *lunchWeek) name() string {
	parts := []string{w.t(i18n.LunchWeekFile, nil)}
	if w.site != "" {
		parts = append(parts, lists.FileWord(w.site))
	}
	return strings.Join(append(parts, w.monday.Format(time.DateOnly)), "-") + ".pdf"
}

// row is a line of a column.
type row struct {
	text string
	bold bool
}

func (w *lunchWeek) counted(name string, n int) string {
	if w.noNumbers {
		return name
	}
	return name + " (" + strconv.Itoa(n) + ")"
}

// column are the lines of a weekday: the portions, then every group with its names, then those with their own food.
func (w *lunchWeek) column(d listDay) (out []row) {
	names := d.names()
	switch {
	case !d.served:
		out = append(out, row{w.t(i18n.LunchWeekNone, nil), false})
	case !w.noNumbers && d.portions == 1:
		out = append(out, row{w.t(i18n.LunchWeekPortion, nil), true})
	case !w.noNumbers:
		out = append(out, row{w.t(i18n.LunchWeekPortions, map[string]string{"n": strconv.Itoa(d.portions)}), true})
	}
	if w.levelID != "" && d.served && !w.noNumbers && !w.search.On() {
		// Only the children of a level stand below, the number is everybody's.
		of := i18n.LunchWeekOfAll
		if w.site != "" {
			of = i18n.LunchWeekOfSite
		}
		out = append(out, row{w.t(of, nil), false})
	}
	add := func(name string, list []listed) {
		out = append(out, row{}, row{w.counted(name, len(list)), true})
		for _, x := range list {
			out = append(out, row{names[x.id], false})
		}
	}
	for _, g := range w.list.groups(d, names, w.levelID) {
		name := g.level.Name
		if g.kind == mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_STAFF {
			name = w.t(i18n.LunchWeekStaff, nil)
		} else if name == "" {
			name = w.t(i18n.LunchWeekNoLevel, nil)
		}
		add(name, g.list)
	}
	if own := d.ownFood(names, w.levelID); len(own) > 0 {
		add(w.t(i18n.LunchWeekOwn, nil), own)
	}
	return out
}

func (w *lunchWeek) render() []byte {
	lh := w.look.Letterhead()
	cell := lunchWidth / float64(len(w.days))
	left := func(i int) float64 { return pdf.Margin + float64(i)*cell }
	columns := make([][]row, len(w.days))
	most := 0
	for i, d := range w.days {
		for _, r := range w.column(d) {
			for _, line := range pdf.Wrap(r.text, cell-8, lunchSize, r.bold, 0) {
				columns[i] = append(columns[i], row{line, r.bold})
			}
			if r.text == "" {
				columns[i] = append(columns[i], row{})
			}
		}
		most = max(most, len(columns[i]))
	}
	var pages []*pdf.Page
	for from := 0; from == 0 || from < most; {
		page := pdf.NewPage()
		pages = append(pages, page)
		y := pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			title := w.t(i18n.LunchWeekTitle, nil)
			if w.site != "" {
				title += " " + w.site
			}
			y = page.Header(title, w.look.School.Name+" · "+strings.TrimSuffix(w.t(i18n.LunchWeekOf, map[string]string{"date": w.monday.Format("02.01.2006")})+" · "+w.search.Line(w.look.Locale), " · "), lh)
			if w.noNumbers {
				for _, t := range pdf.Wrap(w.t(i18n.LunchWeekAsk, map[string]string{"name": w.ask}), lunchWidth, 9, true, 0) {
					page.TextIn(true, 9, pdf.Margin, y-9, lunchWidth, t)
					y -= 12
				}
				y -= 4
			}
		}
		top := y
		for i, d := range w.days {
			page.TextIn(true, 10, left(i)+4, y-12, cell-8, w.t(i18n.MealWeekday(isoWeekday(d.day)), nil))
		}
		y -= 17
		page.Line(pdf.Margin, y, pdf.Margin+lunchWidth, y, .8)
		fits := int((y - lunchFoot) / lunchRow)
		for i, c := range columns {
			for k := from; k < min(from+fits, len(c)); k++ {
				page.TextIn(c[k].bold, lunchSize, left(i)+4, y-float64(k-from+1)*lunchRow, cell-8, c[k].text)
			}
		}
		bottom := y - float64(min(fits, max(most-from, 1)))*lunchRow - 4
		for i := range w.days {
			if i > 0 {
				page.Line(left(i), top, left(i), bottom, .3)
			}
		}
		from += fits
	}
	for i, p := range pages {
		for k, t := range pdf.Wrap(w.t(i18n.LunchWeekLegend, nil), lunchWidth, 8, false, 0) {
			p.TextIn(false, 8, pdf.Margin, pdf.Margin+28-float64(k)*9, lunchWidth, t)
		}
		p.TextIn(true, 8, pdf.Margin, pdf.Margin+8, lunchWidth, w.t(i18n.LunchWeekFoot, nil))
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
