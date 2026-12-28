package reports

import (
	"context"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The PDFs of a coach (slice 2G.4; REQ-CUST-ACAD-019, REQ-TECH-SYS-009; UJ-16.S17, S18, S77): the overview of the group and all reports in one
// file, for whoever reads the statistics of the coach. The facts of all coachees are read once.

// group is what both files are made of.
type group struct {
	p      session.Principal
	now    time.Time
	coach  *epochsv1.StatisticsCoach
	period period
	stats  *epochsv1.Statistics
	facts  *facts
	filter *epochsv1.ReportFilter
	search lists.Search
}

type groupRequest interface {
	GetCoachUserId() string
	GetEpochId() string
	GetWholeYear() bool
	GetYearId() string
	GetChoice() *epochsv1.ReportChoice
	GetSearch() *commonv1.ListSearch
}

func (s *Service) groupOf(ctx context.Context, req groupRequest) (*group, error) {
	p, err := caller(ctx, authz.ActionCoachPlans)
	if err != nil {
		return nil, err
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	coach, _, students, filter, err := coachGroup(ctx, s.db, now, p, req.GetCoachUserId(), req.GetChoice())
	if err != nil {
		return nil, s.done("finding the coachees", err)
	}
	if len(students) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty")
	}
	span, err := periodOf(ctx, s.db, now, req.GetEpochId(), req.GetYearId(), req.GetWholeYear())
	if err != nil {
		return nil, s.done("finding the period", err)
	}
	if first := span.covered(); len(first) == 0 || first[0].First.After(catalog.Day(now)) {
		return nil, status.Error(codes.FailedPrecondition, "not_started")
	}
	stats, f, err := statistics(ctx, s.db, now, p.UserID, span, students)
	if err != nil {
		return nil, s.done("reading the statistics", err)
	}
	if searched(stats, span, search); search.On() && len(stats.Rows)+len(stats.Feedback) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty")
	}
	return &group{p: p, now: now, coach: coach, period: span, stats: stats, facts: f, filter: filter, search: search}, nil
}

// searched leaves the students whom a search of the page found, and sums them up again.
func searched(st *epochsv1.Statistics, p period, search lists.Search) {
	if !search.On() {
		return
	}
	st.Rows = lists.Found(search, st.Rows, (*epochsv1.StatisticsRow).GetStudentId)
	st.Feedback = lists.Found(search, st.Feedback, (*epochsv1.FeedbackStatistics).GetStudentId)
	st.Summary = summarize(st.Rows, p.epoch != nil, st.State)
}

// name is the period in a file name and in the audit trail.
func (g *group) name() (file, trail string) {
	if g.period.epoch != nil {
		n := strconv.Itoa(g.period.epoch.Number)
		return "epoche-" + n, "group-epoch=" + n
	}
	y := printouts.YearName(catalog.DateProto(g.period.year.First), catalog.DateProto(g.period.year.Last), "-")
	return y, "group-year=" + y
}

// exportedGroup writes the audit row of a file the school admin downloads, on the coach; a coach's own download writes none.
func (s *Service) exportedGroup(ctx context.Context, g *group) error {
	if !g.p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil
	}
	related := g.period.year.ID
	if g.period.epoch != nil {
		related = g.period.epoch.ID
	}
	_, trail := g.name()
	trail += searchedTrail(g.search)
	return audit.Append(ctx, s.db, g.now, audit.Entry{ActorUserID: g.p.UserID, ActorRoles: g.p.Roles, Action: audit.ReportExported,
		SubjectKind: audit.KindStaff, SubjectID: g.coach.UserId, RelatedID: related, Field: "report", After: trail})
}

// searchedTrail is what the audit trail says about a file of a searched page: that it was, never for what (REQ-CUST-GOV-078).
func searchedTrail(s lists.Search) string {
	if !s.On() {
		return ""
	}
	return "=searched"
}

// studentsOf are the students with a row of figures, in the order of the rows.
func studentsOf(st *epochsv1.Statistics) []string {
	out := make([]string, len(st.Rows))
	for i, r := range st.Rows {
		out[i] = r.StudentId
	}
	return out
}

// GetCoachOverviewPdf is the overview of a coach's group as an A4 PDF. See the contract in reports.proto.
func (s *Service) GetCoachOverviewPdf(ctx context.Context, req *epochsv1.GetCoachOverviewPdfRequest) (*epochsv1.GetCoachOverviewPdfResponse, error) {
	g, err := s.groupOf(ctx, req)
	if err != nil {
		return nil, err
	}
	pc, err := printouts.LoadContext(ctx, s.db, g.p.UserID, g.now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	if pc.PrintsTarget, err = printTargets(ctx, s.db, studentsOf(g.stats)); err != nil {
		return nil, s.done("reading what is printed", err)
	}
	pc.Search = g.search.Line(pc.Locale)
	name, _ := g.name()
	file, err := pdfFile("gruppenuebersicht-"+name+".pdf", printouts.GroupOverview(pc, g.coach, g.period.proto(g.now), g.stats, g.filter), len(g.stats.Rows)+len(g.stats.Feedback))
	if err != nil {
		return nil, err
	}
	if err := s.exportedGroup(ctx, g); err != nil {
		return nil, s.done("writing the audit row", err)
	}
	return &epochsv1.GetCoachOverviewPdfResponse{File: file}, nil
}

// GetCoachReportsPdf are the reports of all coachees in one A4 PDF. See the contract in reports.proto.
func (s *Service) GetCoachReportsPdf(ctx context.Context, req *epochsv1.GetCoachReportsPdfRequest) (*epochsv1.GetCoachReportsPdfResponse, error) {
	g, err := s.groupOf(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(g.stats.Rows) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty")
	}
	if err := g.facts.loadDetails(ctx, s.db); err != nil {
		return nil, s.done("reading the modules", err)
	}
	pc, err := printouts.LoadContext(ctx, s.db, g.p.UserID, g.now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	students := studentsOf(g.stats)
	first, last := g.period.days()
	heads, err := headsOf(ctx, s.db, g.now, first, last, students)
	if err != nil {
		return nil, s.done("reading the students", err)
	}
	prints, err := printTargets(ctx, s.db, students)
	if err != nil {
		return nil, s.done("reading what is printed", err)
	}
	for _, r := range g.stats.Rows {
		// Her own child's row has no target either.
		prints[r.StudentId] = prints[r.StudentId] && r.Target != nil
	}
	var data []byte
	if e := g.period.epoch; e != nil {
		remarks, err := plans.RemarksOf(ctx, s.db, students, e.ID)
		if err != nil {
			return nil, s.done("reading the remarks", err)
		}
		list := make([]*epochsv1.EpochReport, len(students))
		for i, id := range students {
			list[i] = g.facts.epochReport(heads[id], *e)
			list[i].Remark = remarks[id]
			if !prints[id] {
				list[i].Target = nil
			}
		}
		data = printouts.EpochReports(pc, list, catalog.DateProto(g.period.year.First), catalog.DateProto(g.period.year.Last))
	} else {
		explanation, err := catalog.Explanation(ctx, s.db, pc.Locale)
		if err != nil {
			return nil, s.done("reading the explanation", err)
		}
		list := make([]*epochsv1.YearReport, len(students))
		for i, id := range students {
			list[i] = g.facts.yearReport(heads[id], g.period.year, g.period.epochs)
			list[i].Explanation = explanation
			if !prints[id] {
				list[i].Target = nil
			}
		}
		data = printouts.YearReports(pc, list)
	}
	name, _ := g.name()
	file, err := pdfFile("auswertungen-"+name+".pdf", data, len(students))
	if err != nil {
		return nil, err
	}
	if err := s.exportedGroup(ctx, g); err != nil {
		return nil, s.done("writing the audit row", err)
	}
	return &epochsv1.GetCoachReportsPdfResponse{File: file}, nil
}
