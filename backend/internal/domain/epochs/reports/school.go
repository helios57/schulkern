package reports

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The statistics of the whole school (slice 2G.6; REQ-CUST-ACAD-026; UJ-17.S56, S109, UJ-16.E14; board CoachReports): per student and per
// subject, for some grades or all, for every teacher and the school admin.

// pupil is a student enrolled in a period, with her grade in it and where she belongs.
type pupil struct {
	placed
	grade int32
}

// pupilsIn are the students enrolled at some time of a period, by name, with the grade, the site, the level and the coach of the day nearest to today
// (as headsOf reads the class).
func pupilsIn(ctx context.Context, db catalog.DB, now, first, last time.Time) ([]pupil, error) {
	day := catalog.Day(now)
	if day.Before(first) {
		day = first
	}
	if day.After(last) {
		day = last
	}
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, se.grade, coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, ''),
		       coalesce(student_level_id(st.student_id, se.day, se.day)::text, ''), coalesce(u.user_id::text, ''), coalesce(u.first_name || ' ' || u.last_name, '')
		FROM students st JOIN LATERAL (
		    SELECT e.grade, e.class_id, e.coach_user_id, greatest(lower(e.active_period), least($3::date, coalesce(upper(e.active_period) - 1, $3::date))) AS day
		    FROM student_enrollments e WHERE e.student_id = st.student_id AND e.active_period && daterange($1::date, $2::date, '[]')
		    ORDER BY e.active_period @> $3::date DESC, lower(e.active_period) DESC LIMIT 1) se ON true
		JOIN classes c ON c.class_id = se.class_id LEFT JOIN users u ON u.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)
		ORDER BY st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`, dayText(first), dayText(last), dayText(day))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pupil, err error) {
		return p, r.Scan(&p.id, &p.grade, &p.site, &p.level, &p.coach, &p.coachName)
	})
}

// bySubjectOf are the sums by subject over the reports of a group.
func (f *facts) bySubjectOf(epochs []catalog.Epoch, students []string) []*epochsv1.SubjectStatistics {
	var all []module
	offerings := map[string]map[string]bool{}
	for _, id := range students {
		for _, e := range epochs {
			k := slot{id, e.ID}
			if !f.hasReport(k) {
				continue
			}
			for _, m := range f.counted(k) {
				all = append(all, m)
				if m.offering != "" {
					if offerings[m.subject] == nil {
						offerings[m.subject] = map[string]bool{}
					}
					offerings[m.subject][m.offering] = true
				}
			}
		}
	}
	var out []*epochsv1.SubjectStatistics
	for _, s := range bySubject(all) {
		x := &epochsv1.SubjectStatistics{Name: s.Name, Group: s.Group, Figures: s.Figures}
		if s.Group != epochsv1.SubjectGroup_SUBJECT_GROUP_SELF {
			x.Offerings = int32(len(offerings[s.Name]))
		}
		out = append(out, x)
	}
	return out
}

type schoolRequest interface {
	GetEpochId() string
	GetWholeYear() bool
	GetYearId() string
	GetGrades() []int32
	GetChoice() *epochsv1.ReportChoice
}

// school reads the statistics of a request with the period they cover and when.
func (s *Service) school(ctx context.Context, user string, req schoolRequest) (*epochsv1.SchoolStatistics, period, time.Time, error) {
	now := s.clock.Now()
	for _, g := range req.GetGrades() {
		if g < 0 || g > 12 {
			return nil, period{}, now, status.Error(codes.InvalidArgument, "grades")
		}
	}
	span, err := periodOf(ctx, s.db, now, req.GetEpochId(), req.GetYearId(), req.GetWholeYear())
	if err != nil {
		return nil, span, now, s.done("finding the period", err)
	}
	first, last := span.days()
	pupils, err := pupilsIn(ctx, s.db, now, first, last)
	if err != nil {
		return nil, span, now, s.done("listing the students", err)
	}
	want, err := chosen(ctx, s.db, user, req.GetChoice())
	if err != nil {
		return nil, span, now, s.done("reading the choice", err)
	}
	all := make([]placed, len(pupils))
	for i, p := range pupils {
		all[i] = p.placed
	}
	there, filter, err := narrow(ctx, s.db, all, want)
	if err != nil {
		return nil, span, now, s.done("reading the sites and levels", err)
	}
	filter.Asked = want
	out := &epochsv1.SchoolStatistics{Period: span.proto(now), Filter: filter}
	var students []string
	for _, p := range pupils {
		if !slices.Contains(there, p.placed) {
			continue
		}
		if !slices.Contains(out.Grades, p.grade) {
			out.Grades = append(out.Grades, p.grade)
		}
		if len(req.GetGrades()) == 0 || slices.Contains(req.GetGrades(), p.grade) {
			students = append(students, p.id)
		}
	}
	slices.Sort(out.Grades)
	stats, f, err := statistics(ctx, s.db, now, user, span, students)
	if err != nil {
		return nil, span, now, s.done("reading the statistics", err)
	}
	out.Statistics = stats
	covered := span.covered()
	if span.epoch == nil {
		// The year sums the epochs that have started, as each student's report does.
		covered = slices.DeleteFunc(slices.Clone(covered), func(e catalog.Epoch) bool { return e.First.After(catalog.Day(now)) })
	}
	out.Subjects = f.bySubjectOf(covered, students)
	return out, span, now, nil
}

// GetSchoolStatistics reads the statistics of the whole school. See the contract in reports.proto.
func (s *Service) GetSchoolStatistics(ctx context.Context, req *epochsv1.GetSchoolStatisticsRequest) (*epochsv1.GetSchoolStatisticsResponse, error) {
	p, err := caller(ctx, authz.ActionSchoolStatistics)
	if err != nil {
		return nil, err
	}
	out, _, _, err := s.school(ctx, p.UserID, req)
	if err != nil {
		return nil, err
	}
	return &epochsv1.GetSchoolStatisticsResponse{Statistics: out}, nil
}

// gradeNames are the names of the grades: the school's own labels, else the built-in ones.
func gradeNames(ctx context.Context, db catalog.DB, grades []int32) ([]string, error) {
	own, err := settings.ReadGradeLabels(ctx, db)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(grades))
	for i, g := range grades {
		out[i] = settings.BuiltinName(int(g))
		for _, l := range own {
			if l.Grade == int(g) {
				out[i] = l.Label
			}
		}
	}
	return out, nil
}

// GetSchoolStatisticsPdf is one view of the statistics of the school as an A4 PDF. See the contract in reports.proto.
func (s *Service) GetSchoolStatisticsPdf(ctx context.Context, req *epochsv1.GetSchoolStatisticsPdfRequest) (*epochsv1.GetSchoolStatisticsPdfResponse, error) {
	p, err := caller(ctx, authz.ActionSchoolStatistics)
	if err != nil {
		return nil, err
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	stats, span, now, err := s.school(ctx, p.UserID, req)
	if err != nil {
		return nil, err
	}
	// The view by subject lists nobody, so there is nobody to search for.
	if req.GetBySubject() {
		search = lists.Search{}
	}
	if searched(stats.Statistics, span, search); search.On() && len(stats.Statistics.Rows)+len(stats.Statistics.Feedback) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "empty")
	}
	if covered := span.covered(); len(covered) == 0 || covered[0].First.After(catalog.Day(now)) {
		return nil, status.Error(codes.FailedPrecondition, "not_started")
	}
	pc, err := printouts.LoadContext(ctx, s.db, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	if pc.PrintsTarget, err = printTargets(ctx, s.db, studentsOf(stats.Statistics)); err != nil {
		return nil, s.done("reading what is printed", err)
	}
	pc.Search = search.Line(pc.Locale)
	g := &group{p: p, now: now, period: span}
	name, _ := g.name()
	labels, err := gradeNames(ctx, s.db, req.GetGrades())
	if err != nil {
		return nil, s.done("reading the grades", err)
	}
	view, rows := "person", len(stats.Statistics.Rows)+len(stats.Statistics.Feedback)
	if req.GetBySubject() {
		view, rows = "fach", len(stats.Subjects)
	}
	file, err := pdfFile("schulstatistik-"+name+"-"+view+".pdf", printouts.SchoolStatistics(pc, stats, labels, req.GetBySubject()), rows)
	if err != nil {
		return nil, err
	}
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		what := "school-year=" + printouts.YearName(catalog.DateProto(span.year.First), catalog.DateProto(span.year.Last), "-")
		if span.epoch != nil {
			what = fmt.Sprintf("school-epoch=%d", span.epoch.Number)
		}
		if err := audit.Append(ctx, s.db, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ReportExported,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: span.year.ID, Field: "report", After: what + searchedTrail(search)}); err != nil {
			return nil, s.done("writing the audit row", err)
		}
	}
	return &epochsv1.GetSchoolStatisticsPdfResponse{File: file}, nil
}
