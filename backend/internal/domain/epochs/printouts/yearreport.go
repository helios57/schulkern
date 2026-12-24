package printouts

import (
	"slices"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/people"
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
	statusCol = 58.0
	// epochLine is the height of an epoch in the overview, subjectLine that of a subject.
	epochLine   = 27.0
	subjectLine = 17.0
)

// soft is a colour mixed with white, for a surface that black text stands on.
func soft(c pdf.RGB) pdf.RGB {
	const share = 0.13
	mix := func(v float64) float64 { return 1 - share*(1-v) }
	return pdf.RGB{R: mix(c.R), G: mix(c.G), B: mix(c.B)}
}

// strongTint is the dark side of a subject's colour, for the part of a bar that is completed; grey for no colour.
func strongTint(colour int32) pdf.RGB {
	if colour < 1 || int(colour) > len(subjectHues) {
		return pdf.RGB{R: 0.45, G: 0.45, B: 0.45}
	}
	return oklch(0.6, 0.12, subjectHues[colour-1])
}

// colouredBoxes are the figures of a report on the soft colour of the school.
func (s *sheet) colouredBoxes(list []box) {
	const gap = 10.0
	accent := Accent(s.c.ThemeCSS)
	w := (sheetWidth - float64(len(list)-1)*gap) / float64(len(list))
	texts, most := make([][]string, len(list)), 1
	for i, b := range list {
		texts[i] = pdf.Wrap(b.text, w-14, 8.5, false, 2)
		most = max(most, len(texts[i]))
	}
	height := 43 + float64(most)*10
	s.need(height + 8)
	for i, b := range list {
		x := pdf.Margin + float64(i)*(w+gap)
		s.p.Fill(soft(accent), x, s.y-height, w, height)
		s.p.Fill(accent, x, s.y-height, 3, height)
		s.p.TextIn(false, 8.5, x+10, s.y-14, w-14, b.label)
		s.p.TextColoured(accent, true, 16, x+10, s.y-32, w-14, b.value)
		for n, l := range texts[i] {
			s.p.TextIn(false, 8.5, x+10, s.y-46-float64(n)*10, w-14, l)
		}
	}
	s.y -= height + 8
}

// epochOverview draws a line per epoch in the colours of the school: its name and days, a bar with what is completed of the largest one, and the sums.
func (s *sheet) epochOverview(epochs []*epochsv1.YearEpoch, byModules bool) {
	const name, value, pad = 120.0, 178.0, 8.0
	accent := Accent(s.c.ThemeCSS)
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
	for i, y := range epochs {
		s.need(epochLine)
		s.y -= epochLine
		if i%2 == 0 {
			s.p.Fill(soft(accent), pdf.Margin, s.y, sheetWidth, epochLine)
		}
		d := y.Epoch.GetDates()
		s.p.TextColoured(accent, true, 10, pdf.Margin+pad, s.y+15, name-pad, s.c.n(i18n.ReportEpoch, y.Epoch.GetNumber()))
		s.p.TextIn(false, 8, pdf.Margin+pad, s.y+5, name-pad, localDay(d.GetFirstDay())+"–"+localDay(d.GetLastDay()))
		first, second := s.c.epochSums(y)
		right := pdf.PageWidth - pdf.Margin - pad
		s.p.TextRight(true, 9.5, right, s.y+15, value, first)
		s.p.TextRight(false, 8, right, s.y+5, value, second)
		done, all := size(y.Figures)
		if !startedEpoch(y) || all == 0 {
			continue
		}
		room := (sheetWidth - name - value - 2*pad) * float64(all) / float64(longest)
		s.p.Fill(pdf.RGB{R: 1, G: 1, B: 1}, pdf.Margin+name+pad, s.y+9, room, 9)
		if done > 0 {
			s.p.Fill(accent, pdf.Margin+name+pad, s.y+9, room*float64(done)/float64(all), 9)
		}
		s.p.Frame(accent, pdf.Margin+name+pad, s.y+9, room, 9, 0.6)
	}
	s.y -= 4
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

// colouredSubjects are the sums by subject, one below the other, each in the colour of its subject.
func (s *sheet) colouredSubjects(list []*epochsv1.SubjectFigures, byModules bool) {
	if len(list) == 0 {
		return
	}
	key := i18n.ReportSubjectsWS
	if byModules {
		key = i18n.ReportSubjectsModules
	}
	s.heading(s.c.t(key, nil), 2*subjectLine)
	const name, value = 130.0, 90.0
	for i, b := range s.c.subjectBars(list, byModules) {
		s.need(subjectLine)
		s.y -= subjectLine
		s.p.TextIn(false, 9, pdf.Margin, s.y+5, name-6, b.name)
		s.p.TextRight(false, 9, pdf.PageWidth-pdf.Margin, s.y+5, value, b.value)
		if b.track == 0 {
			continue
		}
		track, ok := Tint(list[i].Colour)
		if !ok {
			track = pdf.RGB{R: 0.9, G: 0.9, B: 0.9}
		}
		room := (sheetWidth - name - value - 8) * b.track
		s.p.Fill(track, pdf.Margin+name, s.y+3, room, 10)
		if b.fill > 0 {
			s.p.Fill(strongTint(list[i].Colour), pdf.Margin+name, s.y+3, room*b.fill, 10)
		}
	}
	s.y -= 4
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

// Overview are the lists of the epochs that have begun as rows, for the enclosure of the year report.
func (c Context) Overview(epochs []*epochsv1.YearEpoch, year *epochsv1.ReportFigures, complete bool) *people.YearOverview {
	whole := c.t(i18n.ReportYearSoFar, nil)
	if complete {
		whole = c.t(i18n.ReportWholeYear, nil)
	}
	out := &people.YearOverview{Columns: c.overviewColumns(), Total: whole + ": " + c.share(year)}
	for _, y := range epochs {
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
	s.colouredBoxes(c.figureBoxes(r.Figures, r.Target, &r.AverageTenths))

	f := r.Figures
	whole := c.t(i18n.ReportYearSoFar, nil)
	if r.Complete {
		whole = c.t(i18n.ReportWholeYear, nil)
	}
	s.heading(c.t(i18n.ReportEpochs, nil), 2*epochLine)
	s.epochOverview(r.Epochs, f.GetByModules())
	s.colouredSubjects(r.Subjects, f.GetByModules())

	// The heading stands above the first epoch, which it takes along to the next page.
	with := 2 * bodyLead
	at := slices.IndexFunc(r.Epochs, startedEpoch)
	if at >= 0 {
		with += s.drawEpoch(r.Epochs[at], true)
	}
	s.heading(c.t(i18n.ReportAllModules, nil), with)
	s.text("", c.t(i18n.ReportNotCompletedHint, nil))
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
	first := true
	for _, y := range r.Epochs {
		for _, m := range y.Modules {
			if !startedEpoch(y) || !notCompleted(m) || m.Comment == "" {
				continue
			}
			if first {
				s.need(3 * listLead)
				l.down(8)
				l.text(true, c.t(i18n.ReportNotCompleted, nil))
				first = false
			}
			l.text(false, c.moduleTitle(m)+" ("+c.n(i18n.ReportEpoch, y.Epoch.GetNumber())+"): "+m.Comment)
		}
	}
	return s.finish(lh)
}
