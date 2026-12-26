package printouts

import (
	"slices"
	"strings"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The statistics as A4 PDFs (slice 2G.4; REQ-CUST-ACAD-019; UJ-16.S17, S18, S77; board StatisticsPdf): the overview of a coach's group, and all
// her coachees' reports in one file. They draw the messages the screen shows.

// periodName is "Epoche 2" or "Schuljahr 2026/27", and the days it covers.
func (c Context) periodName(p *epochsv1.StatisticsPeriod) (name, days string) {
	for _, e := range p.Epochs {
		if e.Id == p.EpochId {
			d := e.GetDates()
			return c.n(i18n.ReportEpoch, e.Number), localDay(d.GetFirstDay()) + "–" + localDay(d.GetLastDay())
		}
	}
	return c.t(i18n.ReportSchoolYear, map[string]string{"year": YearName(p.YearFirst, p.YearLast, "/")}), localDay(p.YearFirst) + "–" + localDay(p.YearLast)
}

// statisticsBoxes are the figures of a group.
func (c Context) statisticsBoxes(label string, st *epochsv1.Statistics) []box {
	m := st.GetSummary()
	not := c.t(i18n.ReportNoModules, nil)
	if slices.ContainsFunc(st.GetRows(), func(r *epochsv1.StatisticsRow) bool { return r.GetFigures().GetModules() > 0 }) {
		not = c.t(i18n.ReportRestNone, nil)
	}
	if m.GetNotCompletedModules() > 0 {
		not = c.count(i18n.StatisticsByStudent, i18n.StatisticsByStudents, m.NotCompletedStudents)
	}
	if m.GetOpenModules() > 0 {
		not = c.t(i18n.ReportRestOpen, map[string]string{"n": itoa(m.OpenModules)})
	}
	below := c.of(i18n.ReportOf, itoa(int32(len(m.GetBelowTarget()))), itoa(m.GetJudged()))
	if m.GetJudged() == 0 {
		below = "–"
	}
	average, enrolled := c.ws(m.GetAverageCompletedTenths()), c.t(i18n.StatisticsAverageEnrolled, map[string]string{"n": c.ws(m.GetAverageEnrolledTenths())})
	if m.GetAveraged() == 0 {
		// Nothing is over or recorded yet: no average, and not one of 0.
		average = "–"
		if m.GetAverageEnrolledTenths() == 0 {
			enrolled = c.t(i18n.ReportLater, nil)
		}
	}
	target := c.t(i18n.StatisticsHoursOnly, nil)
	if m.GetWithHours() == 0 && m.GetStudents() > 0 {
		// Nobody has weekly hours: there is no average and no target, now or later.
		enrolled, target = c.t(i18n.ReportNoHours, nil), c.t(i18n.ReportNoHours, nil)
	}
	return []box{
		{label, itoa(m.GetStudents()), c.n(i18n.StatisticsWithHours, m.GetWithHours())},
		{c.t(i18n.StatisticsAverage, nil), average, enrolled},
		{c.t(i18n.StatisticsBelow, nil), below, target},
		{c.t(i18n.CompletionStateNotCompleted, nil), itoa(m.GetNotCompletedModules()), not},
	}
}

// rowStanding is the last column of a student: where she stands.
func (c Context) rowStanding(r *epochsv1.StatisticsRow) (string, bool) {
	switch r.Target.GetStanding() {
	case epochsv1.TargetStanding_TARGET_STANDING_REACHED:
		return c.t(i18n.ReportReached, nil), false
	case epochsv1.TargetStanding_TARGET_STANDING_UNDER:
		return c.t(i18n.StatisticsUnder, nil), true
	}
	if r.Target == nil {
		return c.t(i18n.StatisticsNoTarget, nil), false
	}
	return c.t(i18n.StatisticsOpen, nil), false
}

// people is the table of the students, with the column of the coach for a whole school.
func (s *sheet) people(rows []*epochsv1.StatisticsRow, withCoach, year bool) {
	c := s.c
	cols := []col{{c.t(i18n.ExportColName, nil), 108, false}, {c.t(i18n.ExportColClass, nil), 62, false}, {c.t(i18n.StatisticsColTarget, nil), 46, true},
		{c.t(i18n.ReportColEnrolled, nil), 70, true}, {c.t(i18n.ReportColDone, nil), 78, true}, {c.t(i18n.CompletionStateNotCompleted, nil), 76, true},
		{c.t(i18n.StatisticsColStanding, nil), 82, false}}
	if withCoach {
		// Nine columns: the long heads are broken by hand.
		cols = []col{{c.t(i18n.ExportColName, nil), 80, false}, {c.t(i18n.ExportColClass, nil), 42, false}, {c.t(i18n.ExportColCoach, nil), 66, false},
			{c.t(i18n.StatisticsColTarget, nil), 36, true}, {c.t(i18n.StatisticsShortEnrolled, nil), 50, true}, {c.t(i18n.StatisticsShortDone, nil), 52, true},
			{c.t(i18n.StatisticsShortNot, nil), 52, true}, {c.t(i18n.StatisticsShortWithdrawn, nil), 52, true}, {c.t(i18n.StatisticsColStanding, nil), 72, false}}
	}
	number := func(n int32) string {
		if n == 0 {
			return "–"
		}
		return itoa(n)
	}
	cells := make([][]cell, len(rows))
	for i, r := range rows {
		f := r.Figures
		target, enrolled, done := "–", c.tenths(f.EnrolledTenths), c.tenths(f.CompletedTenths)
		if r.Target != nil {
			target = c.target(r.Target.MinTenths, r.Target.MaxTenths)
		}
		if year && r.AveragedEpochs > 0 {
			done += " (Ø " + c.tenths(r.AverageCompletedTenths) + ")"
		}
		if f.ByModules {
			enrolled, done = "–", c.of(i18n.ReportOfModules, itoa(f.CompletedModules), itoa(f.Modules))
		}
		not := number(f.NotCompletedModules)
		if f.OpenModules > 0 {
			not += " · " + c.t(i18n.ReportRestOpen, map[string]string{"n": itoa(f.OpenModules)})
		}
		standing, under := c.rowStanding(r)
		if prints, listed := c.PrintsTarget[r.StudentId]; listed && !prints && r.Target != nil {
			target, standing, under = "–", "–", false
		}
		texts := []string{r.Name, r.ClassName}
		if withCoach {
			texts = append(texts, r.CoachName)
		}
		texts = append(texts, target, enrolled, done, not)
		if withCoach {
			texts = append(texts, number(r.Withdrawn))
		}
		cells[i] = plain(append(texts, standing)...)
		cells[i][len(cells[i])-1].bold = under
	}
	s.table(cols, cells)
}

// feedback is the table of the students whose level has feedback: no status, no weekly hours, no target.
func (s *sheet) feedback(rows []*epochsv1.FeedbackStatistics) {
	if len(rows) == 0 {
		return
	}
	c := s.c
	s.heading(c.t(i18n.StatisticsFeedback, nil), 40)
	cells := make([][]cell, len(rows))
	for i, r := range rows {
		cells[i] = plain(r.Name, r.ClassName, r.CoachName, itoa(r.Offerings), c.of(i18n.ReportOf, itoa(r.Written), itoa(r.Offerings)))
	}
	s.table([]col{{c.t(i18n.ExportColName, nil), 140, false}, {c.t(i18n.ExportColClass, nil), 90, false}, {c.t(i18n.ExportColCoach, nil), 110, false},
		{c.t(i18n.StatisticsColOfferings, nil), 70, true}, {c.t(i18n.StatisticsColFeedback, nil), 90, true}}, cells)
}

// narrowedTo names the site, the level and the coach the figures are narrowed to, " · Lernwil · Oberstufe"; "" for everybody.
func narrowedTo(f *epochsv1.ReportFilter) string {
	var out string
	name := func(list []*epochsv1.ReportOption, id string) {
		for _, o := range list {
			if o.Id == id {
				out += " · " + o.Name
			}
		}
	}
	name(f.GetSites(), f.GetChoice().GetSiteId())
	name(f.GetLevels(), f.GetChoice().GetLevelId())
	name(f.GetCoaches(), f.GetChoice().GetCoachUserId())
	return out
}

// GroupOverview is the overview of a coach's group as a PDF.
func GroupOverview(c Context, coach *epochsv1.StatisticsCoach, p *epochsv1.StatisticsPeriod, st *epochsv1.Statistics, f *epochsv1.ReportFilter) []byte {
	name, days := c.periodName(p)
	size := coach.Coachees
	if c.Search != "" {
		size = int32(len(st.Rows) + len(st.Feedback))
	}
	group := c.count(i18n.StatisticsCoachee, i18n.StatisticsCoachees, size)
	lh := c.letterhead([]pdf.Fact{{Label: c.t(i18n.ExportColCoach, nil), Value: coach.Name}, {Label: c.t(i18n.StatisticsGroup, nil), Value: group}})
	s := c.newSheet(c.t(i18n.StatisticsGroupTitle, map[string]string{"period": name}), c.School.ShortName+" · "+days+narrowedTo(f)+c.searched(), lh)
	s.stand(st.State, st.AsOf)
	s.boxes(c.statisticsBoxes(c.t(i18n.StatisticsColCoachees, nil), st))
	if len(st.Rows) > 0 {
		s.y -= 6
		s.people(st.Rows, false, p.EpochId == "")
	}
	s.feedback(st.Feedback)
	s.y -= 6
	s.text("", c.t(i18n.StatisticsNote, map[string]string{"study": c.KindName(epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME)}))
	return pdf.Compose(s.finish(lh))
}

// stand marks the figures of a period that is not over.
func (s *sheet) stand(state epochsv1.ReportState, day *commonv1.LocalDate) {
	if state == epochsv1.ReportState_REPORT_STATE_RUNNING {
		s.preliminary(day)
	}
}

// EpochReports are the reports of several students in one file, each on its own pages with its own page numbers.
func EpochReports(c Context, reports []*epochsv1.EpochReport, first, last *commonv1.LocalDate) []byte {
	var pages []*pdf.Page
	for _, r := range reports {
		pages = append(pages, c.epochReport(r, first, last)...)
	}
	return pdf.Compose(pages)
}

// YearReports are the year reports of several students in one file.
func YearReports(c Context, reports []*epochsv1.YearReport) []byte {
	var pages []*pdf.Page
	for _, r := range reports {
		pages = append(pages, c.yearReport(r)...)
	}
	return pdf.Compose(pages)
}

// SchoolStatistics is one view of the statistics of the school as a PDF (slice 2G.6; UJ-17.S56, S109; board StatisticsPdf): per student or per
// subject, for the grades chosen by their labels (none for all).
func SchoolStatistics(c Context, st *epochsv1.SchoolStatistics, grades []string, bySubject bool) []byte {
	name, days := c.periodName(st.Period)
	key := i18n.StatisticsSchoolPeople
	if bySubject {
		key = i18n.StatisticsSchoolSubjects
	}
	who := c.t(i18n.StatisticsAllGrades, nil)
	if len(grades) > 0 {
		who = strings.Join(grades, ", ")
	}
	s, year := st.Statistics, st.Period.EpochId == ""
	count := c.count(i18n.StatisticsStudent, i18n.StatisticsStudents, int32(len(s.Rows)))
	if n := len(s.Feedback); n > 0 {
		count += " · " + c.n(i18n.StatisticsPlusFeedback, int32(n))
	}
	lh := c.letterhead([]pdf.Fact{{Label: c.t(i18n.StatisticsGrades, nil), Value: who}, {Label: c.t(i18n.StatisticsCount, nil), Value: count}})
	sh := c.newSheet(c.t(key, map[string]string{"period": name}), c.School.ShortName+" · "+days+narrowedTo(st.Filter)+c.searched(), lh)
	sh.stand(s.State, s.AsOf)
	sh.boxes(c.statisticsBoxes(c.t(i18n.StatisticsReports, nil), s))
	sh.y -= 6
	switch {
	case bySubject && len(st.Subjects) > 0:
		sh.subjectTable(st.Subjects)
		sh.y -= 6
		sh.text("", c.t(i18n.StatisticsSubjectNote, map[string]string{"study": c.KindName(epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME)}))
	case !bySubject && len(s.Rows) > 0:
		sh.people(s.Rows, true, year)
	default:
		sh.text("", c.t(i18n.StatisticsNobody, nil))
	}
	if !bySubject {
		sh.feedback(s.Feedback)
		sh.y -= 6
		sh.text("", c.t(i18n.StatisticsNote, map[string]string{"study": c.KindName(epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME)}))
	}
	return pdf.Compose(sh.finish(lh))
}

// subjectTable is the table *pro Fach*.
func (s *sheet) subjectTable(list []*epochsv1.SubjectStatistics) {
	c := s.c
	rows := make([][]cell, len(list))
	for i, x := range list {
		name, offerings, ws := x.Name, itoa(x.Offerings), "–"
		switch x.Group {
		case epochsv1.SubjectGroup_SUBJECT_GROUP_NONE:
			name = c.t(i18n.ReportNoSubject, nil)
		case epochsv1.SubjectGroup_SUBJECT_GROUP_SELF:
			name, offerings = c.t(i18n.ReportSelf, nil), "–"
		}
		f := x.Figures
		if f.EnrolledTenths > 0 {
			ws = c.tenths(f.CompletedTenths)
		}
		not := itoa(f.NotCompletedModules)
		if f.OpenModules > 0 {
			not += " · " + c.t(i18n.ReportRestOpen, map[string]string{"n": itoa(f.OpenModules)})
		}
		rows[i] = plain(name, offerings, itoa(f.Modules), itoa(f.CompletedModules), not, ws)
	}
	s.table([]col{{c.t(i18n.ReportColSubject, nil), 130, false}, {c.t(i18n.StatisticsColOfferings, nil), 60, true}, {c.t(i18n.StatisticsColEnrolments, nil), 90, true},
		{c.t(i18n.ReportCompleted, nil), 80, true}, {c.t(i18n.CompletionStateNotCompleted, nil), 100, true}, {c.t(i18n.ReportColDone, nil), 90, true}}, rows)
}
