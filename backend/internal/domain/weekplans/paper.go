package weekplans

import (
	"io"
	"strconv"

	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// type sizes of a paper, in points.
type sizes struct {
	text, small, area, days float64
	// picture is how high a picture is at most; 0 for none.
	picture float64
}

var (
	largeSizes   = sizes{text: 15, small: 11.5, area: 18, days: 20, picture: 150}
	compactSizes = sizes{text: 10, small: 8.5, area: 11.5, days: 13}
	exportSizes  = sizes{text: 10.5, small: 9, area: 12, days: 14, picture: 110}
)

func (z sizes) by(f float64) sizes {
	return sizes{text: z.text * f, small: z.small * f, area: z.area * f, days: z.days * f, picture: z.picture * f}
}

// scales are how much smaller the letters get before a plan goes on to another page.
var scales = []float64{1, 0.9, 0.8, 0.7}

const (
	bottom  = 44.0 // above the footer
	between = 18.0 // between two weeks on a page
)

// block is a piece of a plan that no page break cuts; keep binds it to the one after it.
type block struct {
	height float64
	keep   bool
	draw   func(p *pdf.Page, top float64)
}

// column puts the blocks of a week together.
type column struct {
	f      *printed
	z      sizes
	blocks []block
}

func (c *column) t(key i18n.Key, params map[string]string) string {
	return i18n.T(c.f.look.Locale, key, params)
}

func (c *column) add(height float64, keep bool, draw func(p *pdf.Page, top float64)) {
	c.blocks = append(c.blocks, block{height, keep, draw})
}

func (c *column) gap(h float64) { c.add(h, false, func(*pdf.Page, float64) {}) }

// lines sets a text, line by line; box draws a box to tick off before the first one.
func (c *column) lines(bold bool, size, indent float64, text string, box, ticked, keep bool) {
	left := pdf.Margin + indent
	if box {
		left += size * 1.45
	}
	for i, line := range pdf.Wrap(text, pdf.PageWidth-pdf.Margin-left, size, bold, 0) {
		c.add(size*1.4, keep, func(p *pdf.Page, top float64) {
			base := top - size*1.05
			if box && i == 0 {
				tickBox(p, pdf.Margin+indent, base-size*0.12, size*0.95, ticked)
			}
			p.Text(bold, size, left, base, line)
		})
	}
}

func tickBox(p *pdf.Page, x, y, side float64, ticked bool) {
	p.Box(x, y, side, side, 1)
	if ticked {
		p.Line(x+side*0.18, y+side*0.5, x+side*0.42, y+side*0.2, 1.6)
		p.Line(x+side*0.42, y+side*0.2, x+side*0.84, y+side*0.82, 1.6)
	}
}

// rule is a line to write on, with a box when it is a task.
func (c *column) rule(box bool) {
	size := c.z.text
	c.add(size*1.9, false, func(p *pdf.Page, top float64) {
		base, left := top-size*1.5, pdf.Margin
		if box {
			tickBox(p, left, base, size*0.95, false)
			left += size * 1.45
		}
		p.Line(left, base, pdf.PageWidth-pdf.Margin, base, 0.5)
	})
}

func numeric(d *commonv1.LocalDate) string {
	two := func(n int32) string {
		if n < 10 {
			return "0" + strconv.Itoa(int(n))
		}
		return strconv.Itoa(int(n))
	}
	return two(d.GetDay()) + "." + two(d.GetMonth()) + "." + strconv.Itoa(int(d.GetYear()))
}

// head says of which days the week is, and who the coach is.
func (c *column) head(w week) {
	days := c.t(i18n.WeekPlanDaysEmpty, nil)
	if w.plan != nil {
		days = c.t(i18n.WeekPlanDays, map[string]string{"first": numeric(w.plan.FirstDay), "last": numeric(w.plan.LastDay)})
		if !w.plan.Released {
			days += " – " + c.t(i18n.WeekPlanDraft, nil)
		}
	}
	c.lines(true, c.z.days, 0, days, false, false, true)
	c.lines(false, c.z.small, 0, c.t(i18n.WeekPlanWho, map[string]string{"class": w.class, "coach": w.coach}), false, false, true)
}

// week is a filled plan.
func (c *column) week(w week, reflection, lines bool) {
	c.head(w)
	for _, a := range w.plan.Areas {
		c.area(a.Name, a.Tasks)
	}
	if len(w.plan.Loose) > 0 {
		c.area(c.t(i18n.WeekPlanLoose, nil), w.plan.Loose)
	}
	if reflection {
		c.lookBack(w.plan.Reflection, lines)
	}
}

func (c *column) area(name string, tasks []*weekplansv1.WeekPlanTask) {
	c.gap(c.z.text * 0.7)
	c.lines(true, c.z.area, 0, name, false, false, len(tasks) > 0)
	for _, t := range tasks {
		c.task(t)
	}
}

func (c *column) task(t *weekplansv1.WeekPlanTask) {
	z, indent := c.z, c.z.text*1.45
	text := t.Text
	if t.Important {
		text = c.t(i18n.WeekPlanImportant, nil) + ": " + text
	}
	c.lines(t.Important, z.text, 0, text, true, t.Done, false)
	if t.Own {
		c.lines(false, z.small, indent, c.t(i18n.WeekPlanOwn, nil), false, false, false)
	}
	for _, x := range t.Steps {
		c.lines(false, z.text, indent, x.Text, true, x.Done, false)
	}
	for _, x := range []struct {
		label i18n.Key
		text  string
	}{{i18n.WeekPlanGoal, t.Goal}, {i18n.WeekPlanMaterial, t.Material}, {i18n.WeekPlanLink, t.Link}} {
		if x.text != "" {
			c.lines(false, z.small, indent, c.t(x.label, nil)+": "+x.text, false, false, false)
		}
	}
	if x := c.f.pictures[t.PictureId]; x != nil && z.picture > 0 {
		h := z.picture
		w := h * float64(x.Width) / float64(x.Height)
		if most := pdf.PageWidth - 2*pdf.Margin - indent; w > most {
			w, h = most, most*float64(x.Height)/float64(x.Width)
		}
		c.add(h+z.text*0.6, false, func(p *pdf.Page, top float64) { p.Picture(x, pdf.Margin+indent, top-h-z.text*0.3, w, h) })
	}
	c.table(t.Table, indent)
}

// table is the small table of a task with what is filled in.
func (c *column) table(x *weekplansv1.WeekPlanTable, indent float64) {
	if x == nil {
		return
	}
	n, size := len(x.Columns), c.z.small
	width := (pdf.PageWidth - 2*pdf.Margin - indent) / float64(n)
	row := func(cells []string, bold bool) {
		texts, high := make([][]string, n), 1
		for i, text := range cells {
			texts[i] = pdf.Wrap(text, width-8, size, bold, 0)
			high = max(high, len(texts[i]))
		}
		h := float64(high)*size*1.3 + size*0.8
		c.add(h, bold, func(p *pdf.Page, top float64) {
			for i, lines := range texts {
				left := pdf.Margin + indent + float64(i)*width
				p.Box(left, top-h, width, h, 0.6)
				for k, line := range lines {
					p.TextIn(bold, size, left+4, top-size*1.3-float64(k)*size*1.3, width-8, line)
				}
			}
		})
	}
	row(x.Columns, true)
	for i := range int(x.Rows) {
		row(x.Cells[i*n:(i+1)*n], false)
	}
	c.gap(c.z.text * 0.4)
}

// lookBack prints the look back; without words it is lines to write on where lines is set, else nothing. One that is hidden comes as none.
func (c *column) lookBack(r *weekplansv1.WeekPlanReflection, lines bool) {
	parts := []struct {
		label i18n.Key
		text  string
	}{{i18n.WeekPlanInsights, r.GetInsights()}, {i18n.WeekPlanProgress, r.GetProgress()}, {i18n.WeekPlanChallenges, r.GetChallenges()}}
	written := parts[0].text+parts[1].text+parts[2].text != ""
	if !written && !lines && !r.GetUnreadable() {
		return
	}
	c.gap(c.z.text * 0.9)
	c.lines(true, c.z.area, 0, c.t(i18n.WeekPlanLookBack, nil), false, false, true)
	if r.GetUnreadable() {
		c.lines(false, c.z.text, 0, c.t(i18n.WeekPlanUnreadable, nil), false, false, false)
		return
	}
	for _, x := range parts {
		if x.text == "" && !lines {
			continue
		}
		c.lines(true, c.z.small, 0, c.t(x.label, nil), false, false, true)
		if x.text != "" {
			c.lines(false, c.z.text, 0, x.text, false, false, false)
		} else {
			c.rule(false)
		}
	}
}

// form is an empty week: as many lines in each area as the height holds, at least two and at most eight.
func (c *column) form(w week, reflection bool, height float64) {
	n := 0
	for n < 8 {
		next := &column{f: c.f, z: c.z}
		next.head(w)
		for _, name := range w.areas {
			next.area(name, nil)
			for range n + 1 {
				next.rule(true)
			}
		}
		if reflection {
			next.lookBack(nil, true)
		}
		if n >= 2 && high(next.blocks) > height {
			return
		}
		c.blocks = next.blocks
		n++
	}
}

func high(blocks []block) float64 {
	sum := 0.0
	for _, b := range blocks {
		sum += b.height
	}
	return sum
}

// paper is the pages of a file.
type paper struct {
	f     *printed
	pages []*pdf.Page
	title string
	// top is where a page begins, y where it goes on.
	top, y float64
}

func (q *paper) page() {
	p := pdf.NewPage()
	q.top = p.Header(q.title, q.f.look.School.Name, q.f.look.Letterhead())
	q.y = q.top
	q.pages = append(q.pages, p)
}

// child begins a new sheet.
func (q *paper) child(x sheet, w week) {
	q.of(x, w)
	q.page()
}

// of names the child and the class of the week on every page that begins from now on: a page that falls out of the pile finds its way back.
func (q *paper) of(x sheet, w week) {
	name := x.name
	if w.class != "" {
		name += ", " + w.class
	}
	q.title = i18n.T(q.f.look.Locale, i18n.WeekPlanTitle, map[string]string{"name": name})
}

// put draws the blocks one after the other, on further pages where they do not fit.
func (q *paper) put(blocks []block) {
	for i := range blocks {
		need := 0.0
		for k := i; k < len(blocks); k++ {
			need += blocks[k].height
			if !blocks[k].keep {
				break
			}
		}
		if q.y-need < bottom && q.y < q.top {
			q.page()
		}
		blocks[i].draw(q.pages[len(q.pages)-1], q.y)
		q.y -= blocks[i].height
	}
}

// write writes the file.
func (q *paper) write(w io.Writer) error {
	lh := q.f.look.Letterhead()
	for i, p := range q.pages {
		p.Footer(lh, i+1, len(q.pages))
	}
	title := q.title
	if len(q.f.sheets) > 1 {
		title = q.f.name // several children
	}
	return pdf.Write(w, q.pages, pdf.About{Title: title, Language: string(q.f.look.Locale)})
}

// fitted sets a week as large as it fits into the height; where even the smallest letters do not fit, they are a little smaller and it goes on.
func (f *printed) fitted(w week, z sizes, reflection bool, height float64) []block {
	if w.plan == nil {
		c := &column{f: f, z: z}
		c.form(w, reflection, height)
		return c.blocks
	}
	for _, scale := range scales {
		c := &column{f: f, z: z.by(scale)}
		if c.week(w, reflection, true); high(c.blocks) <= height {
			return c.blocks
		}
	}
	c := &column{f: f, z: z.by(0.8)}
	c.week(w, reflection, true)
	return c.blocks
}

// large gives each plan pages of its own.
func (f *printed) large(reflection bool) *paper {
	q := &paper{f: f}
	for _, x := range f.sheets {
		for _, w := range x.weeks {
			q.child(x, w)
			q.put(f.fitted(w, largeSizes, reflection, q.y-bottom))
		}
	}
	return q
}

// compact gives each child a page with two weeks; what does not fit into its half goes on.
func (f *printed) compact(reflection bool) *paper {
	q := &paper{f: f}
	for _, x := range f.sheets {
		q.child(x, x.weeks[0])
		half := (q.y - bottom - between) / 2
		middle, sheets := q.y-half-between, len(q.pages)
		for i, w := range x.weeks {
			q.of(x, w)
			if i > 0 {
				if len(q.pages) == sheets && q.y >= middle {
					q.y = middle
				} else if q.y -= between; q.y-bottom < half*0.7 {
					q.page()
				}
				q.pages[len(q.pages)-1].Line(pdf.Margin, q.y+between/2, pdf.PageWidth-pdf.Margin, q.y+between/2, 0.5)
			}
			q.put(f.fitted(w, compactSizes, reflection, min(half, q.y-bottom)))
		}
	}
	return q
}

// all gives a child her plans one after the other.
func (f *printed) all() *paper {
	q := &paper{f: f}
	for _, x := range f.sheets {
		q.child(x, x.weeks[0])
		full := q.y - bottom
		for i, w := range x.weeks {
			q.of(x, w)
			c := &column{f: f, z: exportSizes}
			c.week(w, true, false)
			if i > 0 {
				if q.y -= between; q.y-bottom < high(c.blocks) && q.y-bottom < full*0.4 {
					q.page()
				} else {
					q.pages[len(q.pages)-1].Line(pdf.Margin, q.y+between/2, pdf.PageWidth-pdf.Margin, q.y+between/2, 0.5)
				}
			}
			q.put(c.blocks)
		}
	}
	return q
}
