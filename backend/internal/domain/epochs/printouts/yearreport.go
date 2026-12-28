package printouts

import (
	"slices"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/texts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The report of a school year (*Jahresauswertung*; UJ-02.S12, S118; board ReportYearPdf): the figures and the epochs in the colours of the school, the
// sums by subject in the colours of the subjects, and below each other, in black and white, every module of each epoch with its weekly hours in the
// column of its status. An epoch is never cut by the end of a page (wish #473).

const (
	listSize  = 9.0
	listLead  = 12.0
	statusCol = 62.0
)

// strongTint is the dark side of a subject's colour, for the part of a bar that is completed; grey for no colour.
func strongTint(colour int32) pdf.RGB {
	if colour < 1 || int(colour) > len(subjectHues) {
		return pdf.RGB{R: 0.45, G: 0.45, B: 0.45}
	}
	return oklch(0.6, 0.12, subjectHues[colour-1])
}

// evaluation words the first part of a report; without a target and an average it says nothing of them.
func (c Context) evaluation(r *epochsv1.YearReport, average *int32) *people.YearEvaluation {
	byModules := r.Figures.GetByModules()
	key := i18n.ReportSubjectsWS
	if byModules {
		key = i18n.ReportSubjectsModules
	}
	out := &people.YearEvaluation{EpochsTitle: c.t(i18n.ReportEpochs, nil), Epochs: c.spans(r.Epochs, byModules), SubjectsTitle: c.t(key, nil),
		ModulesTitle: c.t(i18n.ReportAllModules, nil), Title: c.t(i18n.ReportYearTitle, map[string]string{"year": YearName(r.YearFirst, r.YearLast, "/")})}
	for _, b := range c.figureBoxes(r.Figures, r.Target, average) {
		out.Figures = append(out.Figures, pdf.Figure{Label: b.label, Value: b.value, Text: b.text})
	}
	for i, b := range c.subjectBars(r.Subjects, byModules) {
		colour := r.Subjects[i].Colour
		light, ok := Tint(colour)
		if !ok {
			light = pdf.RGB{R: 0.9, G: 0.9, B: 0.9}
		}
		out.Subjects = append(out.Subjects, pdf.Bar{Name: b.name, Value: b.value, Track: b.track, Fill: b.fill, Light: light, Strong: strongTint(colour)})
		out.Colours = append(out.Colours, colour)
	}
	return out
}

// spans are the lines of the epochs; the longest bar is that of the epoch with the most.
func (c Context) spans(epochs []*epochsv1.YearEpoch, byModules bool) []pdf.Span {
	size := func(f *epochsv1.ReportFigures) (done, all int32) {
		if byModules {
			return f.GetCompletedModules(), f.GetModules()
		}
		return f.GetCompletedTenths(), f.GetEnrolledTenths()
	}
	longest := int32(1)
	for _, y := range epochs {
		if _, all := size(y.Figures); startedEpoch(y) {
			longest = max(longest, all)
		}
	}
	out := make([]pdf.Span, len(epochs))
	for i, y := range epochs {
		d := y.Epoch.GetDates()
		x := pdf.Span{Name: c.n(i18n.ReportEpoch, y.Epoch.GetNumber()), Days: localDay(d.GetFirstDay()) + "–" + localDay(d.GetLastDay())}
		x.First, x.Second = c.epochSums(y)
		if done, all := size(y.Figures); startedEpoch(y) && all > 0 {
			x.Length, x.Done = float64(all)/float64(longest), float64(done)/float64(all)
		}
		out[i] = x
	}
	return out
}

// first draws the first part of the evaluation.
func (s *sheet) first(e *people.YearEvaluation) {
	accent := Accent(s.c.ThemeCSS)
	height := pdf.FiguresHeight(e.Figures, sheetWidth)
	s.need(height + 8)
	s.p.Figures(accent, pdf.Margin, s.y, sheetWidth, e.Figures)
	s.y -= height + 8
	s.heading(e.EpochsTitle, 2*pdf.SpanHeight)
	for i, x := range e.Epochs {
		s.need(pdf.SpanHeight)
		s.y -= pdf.SpanHeight
		s.p.Span(accent, pdf.Margin, s.y, sheetWidth, x, i%2 == 0)
	}
	s.y -= 4
	if len(e.Subjects) == 0 {
		return
	}
	s.heading(e.SubjectsTitle, 2*pdf.BarHeight)
	for _, b := range e.Subjects {
		s.need(pdf.BarHeight)
		s.y -= pdf.BarHeight
		s.p.Bar(pdf.Margin, s.y, sheetWidth, b)
	}
	s.y -= 4
}

// explain draws the text of the school in its box.
func (s *sheet) explain(b *pdf.TextBox) {
	if b == nil {
		return
	}
	s.y = b.Draw(s.p, pdf.Margin, s.y-4, sheetWidth, pageFoot, func() (*pdf.Page, float64) { s.page(); return s.p, s.y }) - 4
}

// epochSums are the two lines at the right of an epoch: how much is completed and how far the epoch is.
func (c Context) epochSums(y *epochsv1.YearEpoch) (first, second string) {
	switch {
	case !y.HasReport:
		return "–", c.t(i18n.ReportNoReport, nil)
	case !startedEpoch(y):
		return "–", c.t(i18n.ReportPlanned, nil)
	}
	f := y.Figures
	switch {
	case f.GetModules() == 0:
		first = c.t(i18n.ReportNoModules, nil)
	case f.GetByModules():
		first = c.of(i18n.ReportOfModules, itoa(f.CompletedModules), itoa(f.Modules)) + " · " + percentText(f)
	default:
		first = c.of(i18n.ReportOf, c.tenths(f.CompletedTenths), c.ws(f.EnrolledTenths)) + " · " + percentText(f)
		second = c.of(i18n.ReportOfModules, itoa(f.CompletedModules), itoa(f.Modules))
	}
	if y.State == epochsv1.ReportState_REPORT_STATE_RUNNING {
		second = strings.TrimSuffix(c.t(i18n.ReportRunning, nil)+" · "+second, " · ")
	}
	return first, second
}

// lists writes the modules of the epochs over the full width in black and white. With measure set nothing is drawn: height is what it would need.
type lists struct {
	s       *sheet
	measure bool
	height  float64
}

// need goes on with the next page unless the height fits on this one.
func (l *lists) need(h float64) {
	if !l.measure {
		l.s.need(h)
	}
}

func (l *lists) down(h float64) {
	l.height += h
	if !l.measure {
		l.s.y -= h
	}
}

// text is a paragraph, in bold or not.
func (l *lists) text(bold bool, body string) {
	for _, line := range pdf.Wrap(body, sheetWidth, listSize, bold, 0) {
		l.need(listLead)
		if !l.measure {
			l.s.p.TextIn(bold, listSize, pdf.Margin, l.s.y-listSize, sheetWidth, line)
		}
		l.down(listLead)
	}
}

// row is a line of a module: its title and the four status columns.
func (l *lists) row(title string, cells [4]string, bold bool) {
	r := pdf.StatusRow{X: pdf.Margin, Width: sheetWidth, Cell: statusCol, Size: listSize, Lead: listLead}
	h := r.Height(title, bold)
	l.need(h)
	if !l.measure {
		r.Draw(l.s.p, l.s.y, title, cells, bold)
	}
	l.down(h)
}

// statusColumn is the column of the year's lists a module stands in: 0 completed, 1 with an upgrade, 2 attended, 3 not completed (also a
// missing work and an open one).
func statusColumn(m *epochsv1.ReportModule) int {
	switch m.Status {
	case epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED:
		return 0
	case epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE:
		return 1
	case epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED:
		return 2
	}
	return 3
}

func (c Context) share(f *epochsv1.ReportFigures) string {
	if f.GetModules() == 0 {
		return c.t(i18n.ReportNoModules, nil)
	}
	if f.GetByModules() {
		return c.t(i18n.ReportShareModules, map[string]string{"p": itoa(f.Percent), "n": itoa(f.CompletedModules), "m": itoa(f.Modules)})
	}
	return c.t(i18n.ReportShareWS, map[string]string{"p": itoa(f.GetPercent()), "n": c.tenths(f.GetCompletedTenths()), "m": c.tenths(f.GetEnrolledTenths())})
}

// overviewColumns are the headings of the list: module, subject and the four status columns.
func (c Context) overviewColumns() []string {
	return []string{c.t(i18n.ReportColModule, nil), c.t(i18n.ReportColSubject, nil), c.t(i18n.ReportShortDone, nil), c.t(i18n.ReportShortUpgrade, nil),
		c.t(i18n.ReportShortAttended, nil), c.t(i18n.ReportShortNot, nil)}
}

// overviewEpoch is the list of one epoch: every module with its WS in the column of its status, the sums and the share.
func (c Context) overviewEpoch(y *epochsv1.YearEpoch) people.OverviewEpoch {
	out := people.OverviewEpoch{Name: c.n(i18n.ReportEpoch, y.Epoch.GetNumber()), Share: c.share(y.Figures)}
	var sums [4]int32
	for _, m := range y.Modules {
		r := people.OverviewRow{Module: c.moduleTitle(m)}
		i := statusColumn(m)
		r.Cells[i] = c.t(i18n.ReportNoWS, nil)
		if m.WorkloadTenths > 0 {
			r.Cells[i] = c.tenths(m.WorkloadTenths)
		}
		sums[i] += m.WorkloadTenths
		if y.Figures.GetByModules() {
			sums[i]++
		}
		if m.SelfModuleId == "" {
			r.Subject = c.moduleSubject(m)
		}
		if open(m) {
			r.Module += " (" + strings.ToLower(c.t(i18n.ReportOpenState, nil)) + ")"
		}
		out.Rows = append(out.Rows, r)
	}
	for i, n := range sums {
		out.Sums[i] = c.tenths(n)
		if y.Figures.GetByModules() {
			out.Sums[i] = itoa(n)
		}
	}
	return out
}

// Overview are the lists of the epochs that have begun as rows, for the enclosure of the year report; whole: with the first part of the evaluation, which
// says nothing of a target, because a family reads it.
func (c Context) Overview(r *epochsv1.YearReport, whole bool) *people.YearOverview {
	year := c.t(i18n.ReportYearSoFar, nil)
	if r.Complete {
		year = c.t(i18n.ReportWholeYear, nil)
	}
	out := &people.YearOverview{Columns: c.overviewColumns(), Total: year + ": " + c.share(r.Figures), Explanation: r.Explanation}
	if whole {
		out.Evaluation = c.evaluation(r, nil)
	}
	for _, y := range r.Epochs {
		if startedEpoch(y) {
			out.Epochs = append(out.Epochs, c.overviewEpoch(y))
		}
	}
	return out
}

// epochList draws the list of one epoch, and names what is not counted. It stands on one page: when it does not fit any more it begins on the next
// one, and only a list longer than a page goes on after it. first: only the heading of the lists stands above it, which took a page of its own for
// a list that long already, so it begins right there.
func (s *sheet) epochList(y *epochsv1.YearEpoch, first bool) {
	if h := s.drawEpoch(y, true); !first || h <= pageRoom {
		s.need(h)
	}
	s.drawEpoch(y, false)
}

// drawEpoch draws the list, or only measures it, and returns its height.
func (s *sheet) drawEpoch(y *epochsv1.YearEpoch, measure bool) float64 {
	c, l := s.c, &lists{s: s, measure: measure}
	e, head := c.overviewEpoch(y), c.overviewColumns()
	l.down(8)
	if !measure {
		s.p.Text(true, 12, pdf.Margin, s.y-12, e.Name)
	}
	l.down(20)
	l.row(head[0]+" · "+head[1], [4]string(head[2:]), true)
	for _, r := range e.Rows {
		title := r.Module
		if r.Subject != "" {
			title += " · " + r.Subject
		}
		l.row(title, r.Cells, false)
	}
	l.row(c.t(i18n.ReportSum, nil), e.Sums, true)
	l.down(3)
	l.text(true, e.Share)
	if len(y.Uncounted) > 0 {
		l.text(false, c.t(i18n.ReportUncounted, nil)+": "+c.uncounted(y.Uncounted))
	}
	return l.height
}

func startedEpoch(y *epochsv1.YearEpoch) bool {
	return y.HasReport && (y.State == epochsv1.ReportState_REPORT_STATE_RUNNING || y.State == epochsv1.ReportState_REPORT_STATE_ENDED)
}

// YearReport is the report of a school year as a PDF.
func YearReport(c Context, r *epochsv1.YearReport) []byte { return pdf.Compose(c.yearReport(r)) }

// yearReport draws the report of a school year and returns its pages with their footers.
func (c Context) yearReport(r *epochsv1.YearReport) []*pdf.Page {
	lh := c.reportHead(r.Name, r.ClassName, r.CoachName, r.Target)
	year := YearName(r.YearFirst, r.YearLast, "/")
	s := c.newSheet(c.t(i18n.ReportYearTitle, map[string]string{"year": year}), c.School.ShortName+" · "+localDay(r.YearFirst)+"–"+localDay(r.YearLast), lh)
	if !r.Complete {
		s.preliminary(r.AsOf)
	}
	first := c.evaluation(r, &r.AverageTenths)
	s.first(first)

	f := r.Figures
	whole := c.t(i18n.ReportYearSoFar, nil)
	if r.Complete {
		whole = c.t(i18n.ReportWholeYear, nil)
	}

	// The heading stands above the first epoch, which it takes along to the next page, with the box between them.
	above, below, box := 2*bodyLead, 0.0, texts.Box(r.Explanation)
	if box != nil {
		above += 8
	}
	at := slices.IndexFunc(r.Epochs, startedEpoch)
	if at >= 0 {
		below = s.drawEpoch(r.Epochs[at], true)
	}
	s.heading(first.ModulesTitle, box.Room(sheetWidth, above, below, pageRoom-20))
	s.text("", c.t(i18n.ReportNotCompletedHint, nil))
	s.explain(box)
	for i, y := range r.Epochs {
		if startedEpoch(y) {
			s.epochList(y, i == at)
		}
	}
	l := &lists{s: s}
	s.need(4 * listLead)
	l.down(8)
	l.text(true, whole)
	l.text(false, c.share(f))
	begun := false
	for _, y := range r.Epochs {
		for _, m := range y.Modules {
			if !startedEpoch(y) || !notCompleted(m) || m.Comment == "" {
				continue
			}
			if !begun {
				s.need(3 * listLead)
				l.down(8)
				l.text(true, c.t(i18n.ReportNotCompleted, nil))
				begun = true
			}
			l.text(false, c.moduleTitle(m)+" ("+c.n(i18n.ReportEpoch, y.Epoch.GetNumber())+"): "+m.Comment)
		}
	}
	return s.finish(lh)
}
