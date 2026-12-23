package printouts

import (
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/people"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The report of a school year (*Jahresauswertung*; UJ-02.S12, board ReportYearPdf): the epochs in a table, the sums by subject, and every
// module of each epoch in two columns with its weekly hours in the column of its status.

const (
	listSize  = 8.0
	listLead  = 9.6
	listGap   = 18.0
	statusCol = 36.0
)

// lists writes lines in two columns: the left one down to the foot of the page, then the right one, then the next page.
type lists struct {
	s      *sheet
	column int
	top, y float64
	width  float64
}

func (s *sheet) twoColumns() *lists {
	return &lists{s: s, top: s.y, y: s.y, width: (sheetWidth - listGap) / 2}
}

func (l *lists) x() float64 { return pdf.Margin + float64(l.column)*(l.width+listGap) }

// need goes on in the next column unless the height fits in this one.
func (l *lists) need(h float64) {
	if l.y-h >= pageFoot {
		return
	}
	if l.column == 0 {
		l.column = 1
	} else {
		l.s.page()
		l.column, l.top = 0, l.s.y
	}
	l.y = l.top
}

// text is a paragraph in the column, in bold or not.
func (l *lists) text(bold bool, body string) {
	for _, line := range pdf.Wrap(body, l.width, listSize, bold, 0) {
		l.need(listLead)
		l.s.p.TextIn(bold, listSize, l.x(), l.y-listSize, l.width, line)
		l.y -= listLead
	}
}

// row is a line of a module: its title and the four status columns.
func (l *lists) row(title string, cells [4]string, bold bool) {
	r := pdf.StatusRow{Width: l.width, Cell: statusCol, Size: listSize, Lead: listLead}
	l.need(r.Height(title, bold))
	r.X = l.x()
	l.y -= r.Draw(l.s.p, l.y, title, cells, bold)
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

// epochList draws the list of one epoch, and names what is not counted.
func (l *lists) epochList(y *epochsv1.YearEpoch) {
	c := l.s.c
	e, head := c.overviewEpoch(y), c.overviewColumns()
	l.need(5 * listLead)
	l.text(true, e.Name)
	l.row(head[0]+" · "+head[1], [4]string(head[2:]), true)
	for _, r := range e.Rows {
		title := r.Module
		if r.Subject != "" {
			title += " · " + r.Subject
		}
		l.row(title, r.Cells, false)
	}
	l.row(c.t(i18n.ReportSum, nil), e.Sums, true)
	l.text(false, e.Share)
	if len(y.Uncounted) > 0 {
		l.text(false, c.t(i18n.ReportUncounted, nil)+": "+c.uncounted(y.Uncounted))
	}
	l.y -= 8
}

func startedEpoch(y *epochsv1.YearEpoch) bool {
	return y.HasReport && (y.State == epochsv1.ReportState_REPORT_STATE_RUNNING || y.State == epochsv1.ReportState_REPORT_STATE_ENDED)
}

// epochRow is the line of an epoch in the table of the year.
func (c Context) epochRow(y *epochsv1.YearEpoch) []cell {
	d := y.Epoch.GetDates()
	name, period := c.n(i18n.ReportEpoch, y.Epoch.GetNumber()), localDay(d.GetFirstDay())+"–"+localDay(d.GetLastDay())
	f := y.Figures
	switch {
	case !y.HasReport:
		return plain(name, period, "–", "–", "–", "–", c.t(i18n.ReportNoReport, nil))
	case !startedEpoch(y):
		return plain(name, period, "–", "–", "–", "–", c.t(i18n.ReportPlanned, nil))
	}
	ws := func(n int32) string {
		if f.ByModules {
			return "–"
		}
		return c.tenths(n)
	}
	standing := "–"
	switch {
	case y.State == epochsv1.ReportState_REPORT_STATE_RUNNING:
		standing = c.t(i18n.ReportRunning, nil)
	case y.Target != nil:
		standing = c.standingText(y.Target)
	}
	out := plain(name, period, c.of(i18n.ReportOf, itoa(f.CompletedModules), itoa(f.Modules)), ws(f.EnrolledTenths), ws(f.CompletedTenths), percentText(f), standing)
	out[6].bold = y.Target.GetStanding() == epochsv1.TargetStanding_TARGET_STANDING_UNDER
	return out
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
	s.boxes(c.figureBoxes(r.Figures, r.Target, &r.AverageTenths))

	cols := []col{{c.t(i18n.ExportFactEpoch, nil), 56, false}, {c.t(i18n.ReportColPeriod, nil), 118, false}, {c.t(i18n.ReportModules, nil), 62, true},
		{c.t(i18n.ReportColEnrolled, nil), 72, true}, {c.t(i18n.ReportColDone, nil), 72, true}, {c.t(i18n.ReportShare, nil), 44, true}, {c.t(i18n.ReportTarget, nil), 110, false}}
	rows := make([][]cell, 0, len(r.Epochs)+1)
	for _, y := range r.Epochs {
		rows = append(rows, c.epochRow(y))
	}
	f := r.Figures
	whole := c.t(i18n.ReportYearSoFar, nil)
	if r.Complete {
		whole = c.t(i18n.ReportWholeYear, nil)
	}
	total := strong(whole, "", c.of(i18n.ReportOf, itoa(f.GetCompletedModules()), itoa(f.GetModules())), c.tenths(f.GetEnrolledTenths()), c.tenths(f.GetCompletedTenths()), percentText(f), "")
	if f.GetByModules() {
		total[3].text, total[4].text = "–", "–"
	}
	s.heading(c.t(i18n.ReportEpochs, nil), 40)
	s.table(cols, append(rows, total))
	s.subjects(r.Subjects, f.GetByModules())

	s.heading(c.t(i18n.ReportAllModules, nil), 80)
	s.text("", c.t(i18n.ReportNotCompletedHint, nil))
	s.y -= 4
	l := s.twoColumns()
	for _, y := range r.Epochs {
		if startedEpoch(y) {
			l.epochList(y)
		}
	}
	l.need(4 * listLead)
	l.text(true, whole)
	l.text(false, c.share(f))
	l.y -= 8
	first := true
	for _, y := range r.Epochs {
		for _, m := range y.Modules {
			if !startedEpoch(y) || !notCompleted(m) || m.Comment == "" {
				continue
			}
			if first {
				l.need(3 * listLead)
				l.text(true, c.t(i18n.ReportNotCompleted, nil))
				first = false
			}
			l.text(false, c.moduleTitle(m)+" ("+c.n(i18n.ReportEpoch, y.Epoch.GetNumber())+"): "+m.Comment)
		}
	}
	return s.finish(lh)
}
