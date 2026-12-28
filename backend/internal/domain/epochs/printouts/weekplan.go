package printouts

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The geometry of the week plan (points).
const (
	planTimeWidth = 20.0
	planHeadRow   = 14.0
	planMinRow    = 26.0
	planBodySize  = 7.0
	planLead      = 8.2
	planPad       = 3.0
	planTimeSize  = 6.0
	planBottom    = 46.0 // the footer stands below
	planFrame     = 1.5  // the frame around an offering of another grid, inside its cell
	// planTextTop is where the text of a block begins below the top of its row: one line under the time of the window.
	planTextTop = planPad + planTimeSize + planLead - planBodySize
)

// kindKeys name the module kinds (*Modulform*); every kind of the contract has its name (TestKindName).
var kindKeys = map[epochsv1.ModuleKind]i18n.Key{
	epochsv1.ModuleKind_MODULE_KIND_GUIDED:       i18n.PrintKindGuided,
	epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS: i18n.PrintKindGuidedTasks,
	epochsv1.ModuleKind_MODULE_KIND_TASKS:        i18n.PrintKindTasks,
	epochsv1.ModuleKind_MODULE_KIND_SELF:         i18n.PrintKindSelf,
	epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME:   i18n.PrintKindStudy,
	epochsv1.ModuleKind_MODULE_KIND_OFFER:        i18n.PrintKindOffer,
}

// KindName is the name of a module kind: the school's own one of the Modulform Blockzeit, else the built-in one in the reader's language, ""
// for one without a name. Every text of the server that names a Modulform takes it from here.
func (c Context) KindName(k epochsv1.ModuleKind) string {
	if k == epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME && c.StudyTime != "" {
		return c.StudyTime
	}
	key, ok := kindKeys[k]
	if !ok {
		return ""
	}
	return c.t(key, nil)
}

// artOf is what an offering shows for its Art: the school's label, else the name of its kind.
func (c Context) artOf(o *epochsv1.Offering) string {
	if o.GetTypeLabel() != "" {
		return o.GetTypeLabel()
	}
	return c.KindName(o.GetModuleKind())
}

// colourOf is the colour of an offering's Art, also of one without a label of its own, else of its subject, as the planner shows it
// (REQ-CUST-ACAD-039); ok is false for neutral.
func colourOf(o *epochsv1.Offering) (pdf.RGB, bool) {
	if o.GetTypeColour() > 0 {
		return Tint(o.GetTypeColour())
	}
	return Tint(o.GetSubjectColour())
}

// planLine is one line of a block.
type planLine struct {
	bold bool
	text string
	size float64
}

// planBlock is one module, self module or fixed block placed in the grid: the rows it covers on its weekday.
type planBlock struct {
	weekday, from, to int
	lead              string // the bold title
	when              string // the time, from the first window's start to the last one's end, or the own time
	info              []string
	fill              pdf.RGB
	tinted, fixed     bool
	other             bool                        // an offering of another grid: the frame
	entry             *epochsv1.PlanOverviewEntry // the same for the overview, with its own time when it has one; nil for a fixed block
	lane              int
}

// windowNumber is what people read at windows that share a line or a column of the week: "4", or "4/5" when a fixed block shifts the number on some days;
// "" when none of them has one.
func windowNumber(numbers []int32) string {
	list := slices.Clone(numbers)
	slices.Sort(list)
	var out []string
	for _, n := range slices.Compact(list) {
		if n > 0 {
			out = append(out, strconv.Itoa(int(n)))
		}
	}
	return strings.Join(out, "/")
}

// windowLabel is it with the letter: "W4".
func windowLabel(numbers []int32) string {
	if n := windowNumber(numbers); n != "" {
		return "W" + n
	}
	return ""
}

// planRow is a line of the week: the windows of one position (W1, W2, …), or extra windows and fixed blocks (no label).
type planRow struct {
	row   int32
	label string
}

// plan is what the week plan draws, derived from the view.
type plan struct {
	rows    []planRow
	windows []*epochsv1.GridWindow // of the grid, and the extra ones that hold something
	blocks  []*planBlock
	outside []string
	untimed []*epochsv1.PlanOverviewEntry // the same as outside, for the overview
}

func titleOf(o *epochsv1.Offering) string {
	t := o.GetModuleTitle()
	if g := o.GetFields().GetGroupLabel(); g != "" {
		t += " · " + g
	}
	return t
}

// holding returns the windows of the grid and the extra windows that hold something of this plan: the grid also has extra windows for
// offerings the student sees and does not hold, and the paper shows none of those (#215).
func (c Context) holding(v *epochsv1.GetCoacheePlanResponse) []*epochsv1.GridWindow {
	held := map[string]bool{}
	for _, en := range v.GetPlan().GetEnrolments() {
		held[en.OfferingId] = true
	}
	holds := func(w *epochsv1.GridWindow) bool {
		in := func(weekday int32, start, end string) bool {
			return weekday == w.Weekday && start != "" && start < w.EndsAt && w.StartsAt < end
		}
		return slices.ContainsFunc(v.GetGrid().GetOfferings(), func(o *epochsv1.Offering) bool {
			return held[o.Id] && in(o.GetFields().GetWeekday(), o.GetFields().GetOwnStart(), o.GetFields().GetOwnEnd())
		}) || slices.ContainsFunc(v.GetPlan().GetSelfModules(), func(m *epochsv1.SelfModule) bool {
			return m.GetState() == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED && in(m.GetFields().GetWeekday(), m.GetStartsAt(), m.GetEndsAt())
		}) || slices.ContainsFunc(c.Coaching[v.GetStudentId()], func(a *epochsv1.CoachingAppointment) bool {
			return in(a.GetWeekday(), a.GetStartsAt(), a.GetEndsAt())
		})
	}
	out := slices.Clone(v.GetGrid().GetWindows())
	for _, w := range v.GetGrid().GetExtraWindows() {
		if holds(w) {
			out = append(out, w)
		}
	}
	return out
}

// StandsIn is the rule which window of its weekday something stands in (DATA-MODEL §4, *Placement on a grid*): by its real times in each window it
// overlaps (touching ends do not overlap), also an extra one; by its windows in those it names.
func StandsIn(w *epochsv1.GridWindow, first, last int32, start, end string, byTime bool) bool {
	if byTime {
		return start < w.EndsAt && w.StartsAt < end
	}
	return w.Position > 0 && first <= w.Position && w.Position <= last
}

// layoutPlan places every active enrolment and approved self module of the view in the grid of the student: an own time and a self
// module sit in each window of their weekday that they overlap, also an extra one, a module of windows in the windows it names, one
// without a fixed time under the grid.
// waiting asks also for the self modules that are not approved, which the paper does not show.
func (c Context) layoutPlan(v *epochsv1.GetCoacheePlanResponse, waiting bool) plan {
	var out plan
	windows := c.holding(v)
	out.windows = windows
	// The rows are the positions of the windows, whose windows have the times of their weekday, and the extra windows between.
	numbers := map[int32][]int32{}
	for _, w := range windows {
		if _, ok := numbers[w.Row]; !ok {
			out.rows = append(out.rows, planRow{row: w.Row})
		}
		numbers[w.Row] = append(numbers[w.Row], w.Number)
	}
	for i, r := range out.rows {
		out.rows[i].label = windowLabel(numbers[r.row])
	}
	sort.Slice(out.rows, func(i, j int) bool { return out.rows[i].row < out.rows[j].row })
	rowOf := out.rowOf
	for _, w := range windows {
		if w.Fixed {
			r := rowOf(w)
			out.blocks = append(out.blocks, &planBlock{weekday: int(w.Weekday), from: r, to: r, lead: w.Label, when: w.StartsAt + "–" + w.EndsAt, fixed: true})
		}
	}
	// covered are the rows an offering, self module or appointment fills on its weekday, by window position or by overlap of real times;
	// only an appointment also stands beside a fixed block.
	covered := func(weekday, first, last int, start, end string, byTime, beside bool) (from, to int, when string) {
		from, to = -1, -1
		var begins, ends string
		for _, w := range windows {
			if int(w.Weekday) != weekday || w.Fixed && !beside {
				continue
			}
			if !StandsIn(w, int32(first), int32(last), start, end, byTime) {
				continue
			}
			if r := rowOf(w); from < 0 || r < from {
				from = r
			}
			if r := rowOf(w); r > to {
				to = r
			}
			if begins == "" || w.StartsAt < begins {
				begins = w.StartsAt
			}
			if w.EndsAt > ends {
				ends = w.EndsAt
			}
		}
		return from, to, begins + "–" + ends
	}
	byID := map[string]*epochsv1.Offering{}
	for _, o := range v.GetGrid().GetOfferings() {
		byID[o.Id] = o
	}
	for _, en := range v.GetPlan().GetEnrolments() {
		o := byID[en.OfferingId]
		if o == nil {
			continue
		}
		entry := &epochsv1.PlanOverviewEntry{Title: titleOf(o), Status: en.Status, Trial: en.Trial, OfferingId: o.GetId()}
		if o.GetOtherGrid() {
			entry.GridName = o.GetGridName()
		}
		// The name of its grid is the last line of an offering of another grid.
		info := []string{c.artOf(o)}
		if ws := o.GetWorkloadTenths(); ws > 0 {
			info[0] += " · " + c.t(i18n.PrintWS, map[string]string{"n": c.tenths(ws)})
		}
		f := o.GetFields()
		own := f.GetOwnStart() != ""
		if place := strings.Join(append([]string{o.GetRoomName()}, o.GetTeacherNames()...), " · "); strings.Trim(place, " ·") != "" {
			info = append(info, strings.TrimPrefix(place, " · "))
		}
		status := ""
		switch {
		case en.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING && en.Trial:
			status = c.t(i18n.PrintTrial, nil) + " · " + c.t(i18n.PrintPending, nil)
		case en.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING:
			status = c.t(i18n.PrintPending, nil)
		case en.Trial:
			status = c.t(i18n.PrintTrial, nil)
		case en.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED:
			status = c.t(i18n.PrintRequested, nil)
		case en.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED:
			status = c.t(i18n.PrintWaitlist, nil)
		case en.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED && c.Completions != nil:
			switch c.Completions[en.Id] {
			case NoCompletion:
			case "COMPLETED":
				status = c.t(i18n.CompletionStateCompleted, nil)
			case "COMPLETED_UPGRADE":
				status = c.t(i18n.CompletionStateUpgrade, nil)
			case "ATTENDED":
				status = c.t(i18n.CompletionStateAttended, nil)
			case "NOT_COMPLETED":
				status = c.t(i18n.CompletionStateNotCompleted, nil)
			case "WORK_MISSING":
				status = c.t(i18n.CompletionStateWorkMissing, nil)
			default:
				// Also *Bitte abmelden*: between the teacher and the coach, the family reads the module as open.
				status = c.t(i18n.PrintCompletionOpen, nil)
			}
		}
		if status != "" {
			info = append(info, status)
		}
		// What the student wrote stands under the title, above everything else.
		if text := c.Texts[en.Id]; text != "" {
			info = append([]string{text}, info...)
		}
		if o.GetExcludedFromEvaluation() {
			info = append(info, c.t(i18n.ReportExcluded, nil))
		}
		if o.GetOtherGrid() {
			info = append(info, o.GetGridName())
		}
		if f.GetWeekday() == 0 {
			out.untimed = append(out.untimed, entry)
			out.outside = append(out.outside, titleOf(o)+" · "+strings.Join(info, " · "))
			continue
		}
		if own {
			entry.StartsAt, entry.EndsAt = o.GetStartsAt(), o.GetEndsAt()
		}
		from, to, when := covered(int(f.GetWeekday()), int(f.GetFirstWindow()), int(f.GetLastWindow()), o.GetStartsAt(), o.GetEndsAt(), own, false)
		if from < 0 {
			out.untimed = append(out.untimed, entry)
			out.outside = append(out.outside, titleOf(o)+" · "+c.weekday(int(f.GetWeekday()))+" "+o.GetStartsAt()+"–"+o.GetEndsAt()+" · "+strings.Join(info, " · "))
			continue
		}
		if own {
			when = f.GetOwnStart() + "–" + f.GetOwnEnd()
		}
		b := &planBlock{weekday: int(f.GetWeekday()), from: from, to: to, lead: titleOf(o), when: when, info: info, other: o.GetOtherGrid(), entry: entry}
		b.fill, b.tinted = colourOf(o)
		out.blocks = append(out.blocks, b)
	}
	for _, m := range v.GetPlan().GetSelfModules() {
		approved := m.GetState() == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED
		if !approved && !waiting {
			continue
		}
		f := m.GetFields()
		art := m.GetTypeLabel()
		if art == "" {
			art = c.t(i18n.PrintKindSelf, nil)
		}
		entry := &epochsv1.PlanOverviewEntry{Title: f.GetTitle(), StartsAt: m.GetStartsAt(), EndsAt: m.GetEndsAt()}
		if !approved {
			entry.SelfState = m.GetState()
		}
		info := []string{art + " · " + c.t(i18n.PrintWS, map[string]string{"n": c.tenths(f.GetWorkloadTenths())})}
		from, to, when := -1, -1, ""
		if f.GetWeekday() > 0 {
			from, to, _ = covered(int(f.GetWeekday()), 0, 0, m.GetStartsAt(), m.GetEndsAt(), true, false)
			when = m.GetStartsAt() + "–" + m.GetEndsAt()
		}
		if from < 0 {
			out.untimed = append(out.untimed, entry)
			out.outside = append(out.outside, f.GetTitle()+" · "+strings.Join(info, " · "))
			continue
		}
		b := &planBlock{weekday: int(f.GetWeekday()), from: from, to: to, lead: f.GetTitle(), when: when, info: info, entry: entry}
		b.fill, b.tinted = Tint(m.GetTypeColour())
		out.blocks = append(out.blocks, b)
	}
	c.layoutCoaching(&out, v, covered)
	return out
}

// rowOf is the index of the row a window stands in.
func (p plan) rowOf(w *epochsv1.GridWindow) int {
	return slices.IndexFunc(p.rows, func(r planRow) bool { return r.row == w.Row })
}

// lines breaks a block's text for the width: the title in bold up to two lines, each info line up to two.
func (b *planBlock) lines(width float64) []planLine {
	var out []planLine
	for _, l := range pdf.Wrap(b.lead, width, planBodySize, true, 5) {
		out = append(out, planLine{true, l, planBodySize})
	}
	if b.when != "" {
		out = append(out, whenLines(b.when, width)...)
	}
	for _, t := range b.info {
		for _, l := range pdf.Wrap(t, width, planBodySize, false, 4) {
			out = append(out, planLine{false, l, planBodySize})
		}
	}
	return out
}

// whenLines sets a time so that it is never cut: on one line, in a narrow lane with the end on a second one, and in a very narrow one
// smaller.
func whenLines(when string, width float64) []planLine {
	fits := func(s string, size float64) bool { return pdf.Measure(s, size, false) <= width }
	if fits(when, planBodySize) {
		return []planLine{{false, when, planBodySize}}
	}
	start, end, _ := strings.Cut(when, "–")
	size := planBodySize
	for size > 3 && !(fits(start+"–", size) && fits(end, size)) {
		size -= 0.25
	}
	return []planLine{{false, start + "–", size}, {false, end, size}}
}

// WeekPlan is the week plan (*Epochenplan*) of one student for an epoch: the week grid by time window with every active enrolment,
// the fixed blocks, the modules without a fixed time and the WS total against the target.
func WeekPlan(c Context, e catalog.Epoch, v *epochsv1.GetCoacheePlanResponse) ([]byte, error) {
	pages, lh := c.drawWeekPlan(e, v)
	return compose(pages, lh), nil
}

// weekPlanLetterhead is the letterhead of one student's week plan.
func (c Context) weekPlanLetterhead(e catalog.Epoch, v *epochsv1.GetCoacheePlanResponse) pdf.Letterhead {
	facts := []pdf.Fact{
		{Label: c.t(i18n.PrintFactStudent, nil), Value: v.GetName()},
		{Label: c.t(i18n.ExportColClass, nil), Value: v.GetClassName()},
		{Label: c.t(i18n.ExportColCoach, nil), Value: v.GetCoachName()},
		{Label: c.t(i18n.ExportFactEpoch, nil), Value: c.t(i18n.ExportEpoch, map[string]string{"n": strconv.Itoa(e.Number), "first": Day(e.First), "last": Day(e.Last)})},
	}
	// A plan with a text field is one of a week.
	for _, en := range v.GetPlan().GetEnrolments() {
		if _, ok := c.Texts[en.Id]; ok {
			facts = append(facts, pdf.Fact{Label: c.t(i18n.PrintFactWeek, nil), Value: c.Week.Format("02.01.") + "–" + Day(c.Week.AddDate(0, 0, 4))})
			break
		}
	}
	return c.letterhead(facts)
}

// drawWeekPlan draws one student's week plan and returns its pages and the letterhead it used: one page, and further ones for a week
// that does not fit. A page ends between two rows, never within a block; the next one repeats the title and the weekdays.
func (c Context) drawWeekPlan(e catalog.Epoch, v *epochsv1.GetCoacheePlanResponse) ([]*pdf.Page, pdf.Letterhead) {
	lh := c.weekPlanLetterhead(e, v)
	title := c.t(i18n.PrintWeekPlanTitle, map[string]string{"name": v.GetName()})
	p := pdf.NewPage()
	pages := []*pdf.Page{p}
	y := p.Header(title, "", lh)
	next := func() {
		p = pdf.NewPage()
		pages = append(pages, p)
		y = pdf.PageHeight - pdf.Margin
		p.Text(true, 11, pdf.Margin, y-11, title)
		y -= 22
	}
	pl := c.layoutPlan(v, false)
	pn := v.GetPlan()
	total := c.t(i18n.PrintTotal, map[string]string{"n": strconv.Itoa(int(pn.GetModuleCount())), "ws": c.tenths(pn.GetTotalTenths()),
		"target": c.target(pn.GetTargetMinTenths(), pn.GetTargetMaxTenths())})
	p.Text(true, 10, pdf.Margin, y-10, total)
	y -= 20

	colW := (pdf.PageWidth - 2*pdf.Margin - planTimeWidth) / 5
	// Lanes: blocks that overlap on a weekday stand side by side.
	lanes := [6]int{}
	for wd := 1; wd <= 5; wd++ {
		var day []*planBlock
		for _, b := range pl.blocks {
			if b.weekday == wd {
				day = append(day, b)
			}
		}
		sort.SliceStable(day, func(i, j int) bool { return day[i].from < day[j].from })
		var ends []int
		for _, b := range day {
			lane := -1
			for i, end := range ends {
				if end < b.from {
					lane = i
					break
				}
			}
			if lane < 0 {
				ends = append(ends, 0)
				lane = len(ends) - 1
			}
			ends[lane], b.lane = b.to, lane
		}
		lanes[wd] = max(1, len(ends))
	}
	// Row heights: a block that does not fit its rows makes them taller.
	heights := make([]float64, len(pl.rows))
	for i := range heights {
		heights[i] = planMinRow
	}
	need := func(b *planBlock) float64 {
		return float64(len(b.lines(colW/float64(lanes[b.weekday])-2*planPad)))*planLead + planTextTop + planPad
	}
	for _, b := range pl.blocks {
		have := 0.0
		for r := b.from; r <= b.to; r++ {
			have += heights[r]
		}
		if need(b) > have {
			for r := b.from; r <= b.to; r++ {
				heights[r] += (need(b) - have) / float64(b.to-b.from+1)
			}
		}
	}
	for i, g := range c.rowGroups(pl, heights, need) {
		if i == 0 && y-planHeadRow-g.height < planBottom || i > 0 && y-g.height < planBottom {
			next()
			y = c.drawWeekHead(p, colW, y)
		} else if i == 0 {
			y = c.drawWeekHead(p, colW, y)
		}
		y = c.drawWeekRows(p, pl, lanes, heights, colW, y, g.first, g.last)
	}
	y -= 14
	if len(pl.outside) > 0 {
		if y-14-10.5 < planBottom { // the heading never stands alone
			next()
		}
		p.Text(true, 9, pdf.Margin, y-9, c.t(i18n.PrintOutside, nil))
		y -= 14
		for _, l := range pl.outside {
			for _, w := range pdf.Wrap("• "+l, pdf.PageWidth-2*pdf.Margin, 8, false, 0) {
				if y-10.5 < planBottom {
					next()
				}
				p.Text(false, 8, pdf.Margin, y-8, w)
				y -= 10.5
			}
		}
	}
	return pages, lh
}

// rowGroup is a run of rows, first to last (exclusive), that a page keeps together.
type rowGroup struct {
	first, last int
	height      float64
}

// rowGroups cuts the week where a page may end: a block over several rows keeps them together. A run higher than a whole page is cut
// between its rows after all; its blocks then have their text in their first row, and only their frame continues.
func (c Context) rowGroups(pl plan, heights []float64, need func(*planBlock) float64) []rowGroup {
	const page = pdf.PageHeight - pdf.Margin - 22 - planHeadRow - planBottom
	var out []rowGroup
	for first := 0; first < len(pl.rows); {
		g := rowGroup{first: first, last: first + 1}
		for r := first; r < g.last; r++ {
			g.height += heights[r]
			for _, b := range pl.blocks {
				if b.from == r {
					g.last = max(g.last, b.to+1)
				}
			}
		}
		if g.height > page {
			for _, b := range pl.blocks {
				if g.first <= b.from && b.from < g.last {
					heights[b.from] = max(heights[b.from], need(b))
				}
			}
			for r := g.first; r < g.last; r++ {
				out = append(out, rowGroup{r, r + 1, heights[r]})
			}
		} else {
			out = append(out, g)
		}
		first = g.last
	}
	return out
}

// drawWeekHead draws the names of the weekdays at y and returns the y below them.
func (c Context) drawWeekHead(p *pdf.Page, colW, y float64) float64 {
	p.Fill(pdf.RGB{R: 0.9, G: 0.9, B: 0.9}, pdf.Margin, y-planHeadRow, pdf.PageWidth-2*pdf.Margin, planHeadRow)
	for wd := 1; wd <= 5; wd++ {
		p.TextCentre(true, 8, pdf.Margin+planTimeWidth+float64(wd-1)*colW, y-planHeadRow+4, colW, c.weekday(wd))
	}
	return y - planHeadRow
}

// drawWeekRows draws the rows first to last (exclusive) of the week from y and returns the y below them.
func (c Context) drawWeekRows(p *pdf.Page, pl plan, lanes [6]int, heights []float64, colW, y float64, first, last int) float64 {
	left := pdf.Margin
	tops := make([]float64, len(pl.rows)+1)
	for i := first; i < last; i++ {
		tops[i] = y
		y -= heights[i]
	}
	tops[last] = y
	// Each weekday's window of a row shows its time; a weekday without a window in a row is shaded.
	has := map[[2]int]*epochsv1.GridWindow{}
	for _, w := range pl.windows {
		has[[2]int{int(w.Weekday), pl.rowOf(w)}] = w
	}
	for i := first; i < last; i++ {
		p.Text(true, planBodySize, left+2, tops[i]-planPad-planBodySize, pl.rows[i].label)
		for wd := 1; wd <= 5; wd++ {
			x := left + planTimeWidth + float64(wd-1)*colW
			if has[[2]int{wd, i}] == nil {
				p.Fill(pdf.RGB{R: 0.95, G: 0.95, B: 0.95}, x, tops[i+1], colW, heights[i])
			}
		}
	}
	for _, b := range pl.blocks {
		if b.to < first || b.from >= last {
			continue
		}
		w := colW / float64(lanes[b.weekday])
		x := left + planTimeWidth + float64(b.weekday-1)*colW + float64(b.lane)*w
		top, bottom := tops[max(b.from, first)], tops[min(b.to+1, last)]
		switch {
		case b.fixed:
			p.Fill(pdf.RGB{R: 0.85, G: 0.85, B: 0.85}, x, bottom, w, top-bottom)
		case b.tinted:
			p.Fill(b.fill, x, bottom, w, top-bottom)
		}
		p.Box(x, bottom, w, top-bottom, 0.5)
		if b.other {
			p.Frame(OtherGrid(c.ThemeCSS), x+planFrame/2+0.25, bottom+planFrame/2+0.25, w-planFrame-0.5, top-bottom-planFrame-0.5, planFrame)
		}
		if b.from < first {
			continue // its text stands on the page it begins on
		}
		ty := top - planTextTop - planBodySize
		for _, l := range b.lines(w - 2*planPad) {
			p.TextIn(l.bold, l.size, x+planPad, ty, w-2*planPad, l.text)
			ty -= planLead
		}
	}
	// The time of each window stands over the blocks, in the first line of its row, which every block leaves free: a colour never
	// covers it. A block that began in an earlier row keeps its text there, so the time moves to the first lane without one, and
	// is left out without room for it (the block prints its own time).
	p.Grey(0.35)
	for i := first; i < last; i++ {
		for wd := 1; wd <= 5; wd++ {
			w := has[[2]int{wd, i}]
			if w == nil {
				continue
			}
			taken := make([]bool, lanes[wd])
			for _, b := range pl.blocks {
				if b.weekday == wd && b.from < i && i <= b.to {
					taken[b.lane] = true
				}
			}
			lane := slices.Index(taken, false)
			if lane < 0 {
				continue
			}
			free := 1
			for lane+free < len(taken) && !taken[lane+free] {
				free++
			}
			width, times := colW/float64(len(taken)), w.StartsAt+"–"+w.EndsAt
			if room := float64(free)*width - 2*planPad; pdf.Measure(times, planTimeSize, false) <= room {
				p.TextIn(false, planTimeSize, left+planTimeWidth+float64(wd-1)*colW+float64(lane)*width+planPad, tops[i]-planPad-planTimeSize, room, times)
			}
		}
	}
	p.Grey(0)
	// The grid lines.
	for i := first; i < last; i++ {
		p.Line(left, tops[i], pdf.PageWidth-pdf.Margin, tops[i], 0.25)
	}
	p.Line(left, y, pdf.PageWidth-pdf.Margin, y, 0.25)
	for wd := 0; wd <= 5; wd++ {
		x := left + planTimeWidth + float64(wd)*colW
		p.Line(x, tops[first], x, y, 0.25)
	}
	p.Line(left, tops[first], left, y, 0.25)
	return y
}
