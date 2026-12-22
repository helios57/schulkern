package printouts

import (
	"strconv"
	"strings"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The reports of a student as A4 PDFs (slice 2G.2; REQ-CUST-ACAD-019; UJ-02.S11, S12, E12, E13; boards ReportPdf and ReportYearPdf). They draw
// the messages the screen shows: every figure comes from the server's one computation.

// localDay writes a date as "02.01.2006" ("" for none).
func localDay(d *commonv1.LocalDate) string {
	if d == nil {
		return ""
	}
	two := func(n int32) string {
		if n < 10 {
			return "0" + strconv.Itoa(int(n))
		}
		return strconv.Itoa(int(n))
	}
	return two(d.Day) + "." + two(d.Month) + "." + strconv.Itoa(int(d.Year))
}

// YearName is a school year as "2026/27", with the separator given.
func YearName(first, last *commonv1.LocalDate, separator string) string {
	end := strconv.Itoa(int(last.GetYear()))
	return strconv.Itoa(int(first.GetYear())) + separator + end[max(0, len(end)-2):]
}

func (c Context) ws(tenths int32) string {
	return c.t(i18n.ReportWS, map[string]string{"n": c.tenths(tenths)})
}

func (c Context) modules(n int32) string {
	if n == 1 {
		return c.n(i18n.ReportModuleOne, n)
	}
	return c.n(i18n.ReportModuleMany, n)
}

func (c Context) of(key i18n.Key, n, m string) string {
	return c.t(key, map[string]string{"n": n, "m": m})
}

func itoa(n int32) string { return strconv.Itoa(int(n)) }

// percentText is the share completed, "–" without a module.
func percentText(f *epochsv1.ReportFigures) string {
	if f.GetModules() == 0 {
		return "–"
	}
	return itoa(f.GetPercent()) + " %"
}

// status is a completion as the reports print it.
func (c Context) status(st epochsv1.CompletionStatus) string {
	switch st {
	case epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED:
		return c.t(i18n.CompletionStateCompleted, nil)
	case epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE:
		return c.t(i18n.CompletionStateUpgrade, nil)
	case epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED:
		return c.t(i18n.CompletionStateAttended, nil)
	case epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED:
		return c.t(i18n.CompletionStateNotCompleted, nil)
	case epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING:
		return c.t(i18n.CompletionStateWorkMissing, nil)
	}
	return c.t(i18n.ReportOpenState, nil)
}

func open(m *epochsv1.ReportModule) bool {
	return m.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED
}

func notCompleted(m *epochsv1.ReportModule) bool {
	return m.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED || m.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING
}

func (c Context) moduleTitle(m *epochsv1.ReportModule) string {
	if m.SelfModuleId != "" {
		return c.t(i18n.ReportSelfTitle, map[string]string{"title": m.Title})
	}
	return m.Title
}

func (c Context) moduleSubject(m *epochsv1.ReportModule) string {
	switch {
	case m.SelfModuleId != "":
		return "–"
	case m.SubjectName == "":
		return c.t(i18n.ReportNoSubject, nil)
	}
	return m.SubjectName
}

// rest names what is missing beside what is completed: "1,5 WS offen · 2 WS nicht abgeschlossen", or that nothing is; "–" without a module.
func (c Context) rest(f *epochsv1.ReportFigures) string {
	if f.GetModules() == 0 {
		return "–"
	}
	openText, notText := c.ws(f.GetOpenTenths()), c.ws(f.GetNotCompletedTenths())
	if f.GetByModules() {
		openText, notText = itoa(f.GetOpenModules()), itoa(f.GetNotCompletedModules())
	}
	var parts []string
	if f.GetOpenModules() > 0 {
		parts = append(parts, c.t(i18n.ReportRestOpen, map[string]string{"n": openText}))
	}
	if f.GetNotCompletedModules() > 0 {
		parts = append(parts, c.t(i18n.ReportRestNot, map[string]string{"n": notText}))
	}
	if len(parts) == 0 {
		return c.t(i18n.ReportRestNone, nil)
	}
	return strings.Join(parts, " · ")
}

// standingText is where the figures stand against the target.
func (c Context) standingText(t *epochsv1.ReportTarget) string {
	switch t.GetStanding() {
	case epochsv1.TargetStanding_TARGET_STANDING_REACHED:
		return c.t(i18n.ReportReached, nil)
	case epochsv1.TargetStanding_TARGET_STANDING_UNDER:
		return c.t(i18n.ReportUnder, map[string]string{"n": c.ws(t.GetMissingTenths())})
	}
	return c.t(i18n.ReportLater, nil)
}

// standingOf is where the average of the year stands, with the average of the targets once it is judged.
func (c Context) standingOf(t *epochsv1.ReportTarget) string {
	if t.GetStanding() == epochsv1.TargetStanding_TARGET_STANDING_OPEN {
		return c.standingText(t)
	}
	return c.standingText(t) + " " + c.target(t.MinTenths, t.MaxTenths)
}

// figureBoxes are the figures of a report; average is the box of the school year in place of the target.
func (c Context) figureBoxes(f *epochsv1.ReportFigures, t *epochsv1.ReportTarget, average *int32) []box {
	enrolled, completed := c.t(i18n.ReportEnrolled, nil), c.t(i18n.ReportCompleted, nil)
	if f.GetByModules() {
		return []box{
			{enrolled, c.modules(f.Modules), c.t(i18n.ReportNoHours, nil)},
			{completed, c.of(i18n.ReportOf, itoa(f.CompletedModules), itoa(f.Modules)), c.rest(f)},
			{c.t(i18n.ReportShare, nil), itoa(f.Percent) + " %", c.of(i18n.ReportOfModules, itoa(f.CompletedModules), itoa(f.Modules))},
		}
	}
	out := []box{
		{enrolled, c.ws(f.GetEnrolledTenths()), c.modules(f.GetModules())},
		{completed, c.ws(f.GetCompletedTenths()), c.rest(f)},
		{c.t(i18n.ReportModules, nil), c.of(i18n.ReportOf, itoa(f.GetCompletedModules()), itoa(f.GetModules())), percentText(f)},
	}
	switch {
	case t == nil:
	case average != nil && t.GetStanding() == epochsv1.TargetStanding_TARGET_STANDING_OPEN:
		out = append(out, box{c.t(i18n.ReportAverage, nil), "–", c.standingOf(t)})
	case average != nil:
		out = append(out, box{c.t(i18n.ReportAverage, nil), c.ws(*average), c.standingOf(t)})
	default:
		out = append(out, box{c.t(i18n.ReportTarget, nil), c.target(t.MinTenths, t.MaxTenths), c.standingText(t)})
	}
	return out
}

// uncounted is the list of the modules that are listed and not counted, as one line.
func (c Context) uncounted(list []*epochsv1.UncountedModule) string {
	parts := make([]string, len(list))
	for i, u := range list {
		text := u.Title + " · "
		switch u.Reason {
		case epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN:
			text += c.t(i18n.ReportWithdrawn, map[string]string{"date": localDay(u.EndedOn)})
			if u.WorkloadTenths > 0 {
				text += " · " + c.ws(u.WorkloadTenths)
			}
		case epochsv1.UncountedReason_UNCOUNTED_REASON_EXCLUDED:
			text += c.t(i18n.ReportExcluded, nil) + " · " + c.status(u.Status)
		case epochsv1.UncountedReason_UNCOUNTED_REASON_TRIAL:
			text += c.t(i18n.ReportTrial, nil)
		default:
			text += c.t(i18n.ReportNoWS, nil)
		}
		parts[i] = text
	}
	return strings.Join(parts, ". ") + "."
}

// subjectBars are the sums by subject; byModules is the basis of the report.
func (c Context) subjectBars(list []*epochsv1.SubjectFigures, byModules bool) []bar {
	size := func(f *epochsv1.ReportFigures) (done, all int32) {
		if byModules {
			return f.CompletedModules, f.Modules
		}
		return f.CompletedTenths, f.EnrolledTenths
	}
	longest := int32(1)
	for _, x := range list {
		_, all := size(x.Figures)
		longest = max(longest, all)
	}
	out := make([]bar, len(list))
	for i, x := range list {
		done, all := size(x.Figures)
		b := bar{name: x.Name, value: c.of(i18n.ReportOf, c.tenths(done), c.tenths(all)), track: float64(all) / float64(longest)}
		if byModules {
			b.value = c.of(i18n.ReportOf, itoa(done), itoa(all))
		}
		switch x.Group {
		case epochsv1.SubjectGroup_SUBJECT_GROUP_NONE:
			b.name = c.t(i18n.ReportNoSubject, nil)
		case epochsv1.SubjectGroup_SUBJECT_GROUP_SELF:
			b.name = c.t(i18n.ReportSelf, nil)
		}
		if all > 0 {
			b.fill = float64(done) / float64(all)
		}
		out[i] = b
	}
	return out
}

func (s *sheet) subjects(list []*epochsv1.SubjectFigures, byModules bool) {
	if len(list) == 0 {
		return
	}
	key := i18n.ReportSubjectsWS
	if byModules {
		key = i18n.ReportSubjectsModules
	}
	s.heading(s.c.t(key, nil), 26)
	s.bars(s.c.subjectBars(list, byModules))
}

// reportHead is the letterhead of a report: the student, her class, her coach and the target.
func (c Context) reportHead(name, class, coach string, t *epochsv1.ReportTarget) pdf.Letterhead {
	facts := []pdf.Fact{{Label: c.t(i18n.PrintFactStudent, nil), Value: name}, {Label: c.t(i18n.ExportColClass, nil), Value: class},
		{Label: c.t(i18n.ExportColCoach, nil), Value: coach}}
	if t != nil {
		value := c.target(t.MinTenths, t.MaxTenths) + " " + c.t(i18n.ReportColWS, nil)
		if t.Individual {
			value += " (" + c.t(i18n.ReportIndividual, nil) + ")"
		}
		facts = append(facts, pdf.Fact{Label: c.t(i18n.ReportTarget, nil), Value: value})
	}
	return c.letterhead(facts)
}

// preliminary marks a report whose figures may still change, at the right of the facts.
func (s *sheet) preliminary(day *commonv1.LocalDate) {
	text := s.c.t(i18n.ReportPreliminary, map[string]string{"date": localDay(day)})
	w := pdf.Measure(text, 10, true) + 14
	x, y := pdf.PageWidth-pdf.Margin-w, s.y+18
	s.p.Box(x, y, w, 19, 1.2)
	s.p.Text(true, 10, x+7, y+6, text)
}

// remark is the coach's remark in a box, with who wrote it and when; nothing without one.
func (s *sheet) remark(r *epochsv1.CoachRemark) {
	if r == nil {
		return
	}
	const pad = 8.0
	lines := pdf.Wrap(strings.Join(strings.Fields(r.Text), " "), sheetWidth-2*pad, bodySize, false, 0)
	height := float64(len(lines)+1)*bodyLead + pad + 3
	s.heading(s.c.t(i18n.ReportRemark, nil), height)
	s.p.Box(pdf.Margin, s.y-height, sheetWidth, height, 0.8)
	y := s.y - pad/2
	for _, l := range lines {
		s.p.Text(false, bodySize, pdf.Margin+pad, y-bodySize, l)
		y -= bodyLead
	}
	by := localDay(r.WrittenOn)
	if r.ByName != "" {
		by = r.ByName + " · " + by
	}
	s.p.Text(false, 8, pdf.Margin+pad, y-bodySize-1, by)
	s.y -= height
}

// EpochReport is the report of an epoch as a PDF.
func EpochReport(c Context, r *epochsv1.EpochReport, first, last *commonv1.LocalDate) []byte {
	return pdf.Compose(c.epochReport(r, first, last))
}

// epochReport draws the report of an epoch and returns its pages with their footers.
func (c Context) epochReport(r *epochsv1.EpochReport, first, last *commonv1.LocalDate) []*pdf.Page {
	lh := c.reportHead(r.Name, r.ClassName, r.CoachName, r.Target)
	d := r.Epoch.GetDates()
	s := c.newSheet(c.n(i18n.ReportEpochTitle, r.Epoch.GetNumber()),
		c.School.ShortName+" · "+c.t(i18n.ReportSchoolYear, map[string]string{"year": YearName(first, last, "/")})+" · "+localDay(d.GetFirstDay())+"–"+localDay(d.GetLastDay()), lh)
	running := r.State == epochsv1.ReportState_REPORT_STATE_RUNNING
	if running {
		s.preliminary(r.AsOf)
	}
	s.boxes(c.figureBoxes(r.Figures, r.Target, nil))

	byModules := r.Figures.GetByModules()
	cols := []col{{c.t(i18n.ReportColModule, nil), 132, false}, {c.t(i18n.ReportColSubject, nil), 60, false}, {c.t(i18n.ReportColKind, nil), 80, false}}
	if !byModules {
		cols = append(cols, col{c.t(i18n.ReportColWS, nil), 24, true})
	}
	cols = append(cols, col{c.t(i18n.ReportColStatus, nil), 136, false}, col{c.t(i18n.ReportColTests, nil), 76, true}, col{c.t(i18n.ReportColTasks, nil), 48, true})
	rows := make([][]cell, len(r.Modules))
	percent := func(v *int32) string {
		if v == nil {
			return "–"
		}
		return itoa(*v) + " %"
	}
	var openTitles []string
	for i, m := range r.Modules {
		row := plain(c.moduleTitle(m), c.moduleSubject(m), c.KindName(m.Kind))
		if !byModules {
			ws := "–"
			if m.WorkloadTenths > 0 {
				ws = c.tenths(m.WorkloadTenths)
			}
			row = append(row, cell{text: ws})
		}
		rows[i] = append(row, cell{text: c.status(m.Status), bold: notCompleted(m)}, cell{text: percent(m.TestsPercent)}, cell{text: percent(m.AssignmentsPercent)})
		if open(m) {
			openTitles = append(openTitles, c.moduleTitle(m))
		}
	}
	s.heading(c.t(i18n.ReportModules, nil), 40)
	s.table(cols, rows)
	s.y -= 3
	if len(r.Uncounted) > 0 {
		s.text(c.t(i18n.ReportUncounted, nil)+":", c.uncounted(r.Uncounted))
	}
	if running && len(openTitles) > 0 {
		s.heading(c.t(i18n.ReportOpenHead, nil), bodyLead)
		s.text("", strings.Join(openTitles, ", ")+". "+c.t(i18n.ReportOpenText, nil))
	}
	comments := false
	for _, m := range r.Modules {
		if m.Comment == "" {
			continue
		}
		if !comments {
			s.heading(c.t(i18n.ReportComments, nil), bodyLead)
			comments = true
		}
		lead := c.moduleTitle(m)
		if m.Teachers != "" {
			lead += " (" + m.Teachers + ")"
		}
		s.text(lead+":", m.Comment)
	}
	s.subjects(r.Subjects, byModules)
	s.remark(r.Remark)
	return s.finish(lh)
}
