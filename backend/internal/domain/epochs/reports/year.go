package reports

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The report of a school year (slice 2G.2; REQ-CUST-ACAD-019; UJ-02.S12, UJ-15.S69; boards Reports and ReportYearPdf).

func started(s epochsv1.ReportState) bool {
	return s == epochsv1.ReportState_REPORT_STATE_RUNNING || s == epochsv1.ReportState_REPORT_STATE_ENDED
}

// yearSums are the figures of a student's year, for her report and for the statistics.
type yearSums struct {
	epochs []*epochsv1.YearEpoch
	// targets are those of the epochs, in their order; the report of the year does not show them (wish #472).
	targets []*epochsv1.ReportTarget
	// all are the counted modules of the epochs that have started, whose sums figures holds.
	all     []module
	figures *epochsv1.ReportFigures
	average int32
	// averageEnrolled is the average of the hours enrolled over the same epochs.
	averageEnrolled int32
	// averaged is how many epochs the two averages run over; 0 for no average.
	averaged int32
	target   *epochsv1.ReportTarget
	// reported: at least one epoch of the year has completion sheets for her.
	reported bool
}

// roundedDiv divides with the half rounded up.
func roundedDiv(sum, n int32) int32 { return (2*sum + n) / (2 * n) }

// yearOf computes a student's year from the facts: the sums of the epochs that have started, and the average per epoch of those that are over,
// against the average of their targets. An epoch in which her modules have no weekly hours is not in the average; one in which she held no
// module at all counts with 0, because she had a target in it. A year without any weekly hours counts modules and has no average.
func (f *facts) yearOf(student string, epochs []catalog.Epoch) yearSums {
	var out yearSums
	var done, enrolled, lo, hi, n int32
	individual, running := false, false
	for _, e := range epochs {
		k := slot{student, e.ID}
		if !f.hasReport(k) {
			out.epochs, out.targets = append(out.epochs, &epochsv1.YearEpoch{Epoch: catalog.EpochProto(e, f.now), State: f.stateOf(e, 0)}), append(out.targets, nil)
			continue
		}
		out.reported = true
		list := f.counted(k)
		y := &epochsv1.YearEpoch{Epoch: catalog.EpochProto(e, f.now), State: f.stateOf(e, len(list)), HasReport: true, Figures: sum(list)}
		t := judge(y.State, y.Figures, f.targets[k])
		out.epochs, out.targets = append(out.epochs, y), append(out.targets, t)
		if !started(y.State) {
			continue
		}
		out.all = append(out.all, list...)
		if y.State != epochsv1.ReportState_REPORT_STATE_ENDED {
			running = true
			continue
		}
		if t == nil {
			continue
		}
		n++
		enrolled += y.Figures.EnrolledTenths
		done, lo, hi = done+y.Figures.CompletedTenths, lo+t.MinTenths, hi+t.MaxTenths
		individual = individual || t.Individual
	}
	out.figures = sum(out.all)
	switch {
	case out.figures.ByModules:
	case n > 0:
		out.average, out.averageEnrolled, out.averaged = roundedDiv(done, n), roundedDiv(enrolled, n), n
		out.target = &epochsv1.ReportTarget{MinTenths: roundedDiv(lo, n), MaxTenths: roundedDiv(hi, n), Individual: individual,
			Standing: epochsv1.TargetStanding_TARGET_STANDING_REACHED}
		if done < lo {
			out.target.Standing, out.target.MissingTenths = epochsv1.TargetStanding_TARGET_STANDING_UNDER, max(1, roundedDiv(lo-done, n))
		}
	case running:
		for i, y := range out.epochs {
			if y.State == epochsv1.ReportState_REPORT_STATE_RUNNING {
				out.target = out.targets[i]
			}
		}
	}
	return out
}

// yearReport is the report of a student's year from the facts, with every module.
func (f *facts) yearReport(h head, year catalog.Year, epochs []catalog.Epoch) *epochsv1.YearReport {
	y := f.yearOf(h.id, epochs)
	out := &epochsv1.YearReport{StudentId: h.id, FirstName: h.first, Name: h.name, ClassName: h.class, CoachName: h.coach, YearId: year.ID,
		YearFirst: catalog.DateProto(year.First), YearLast: catalog.DateProto(year.Last), AsOf: catalog.DateProto(catalog.Day(f.now)),
		Complete: yearComplete(f.now, epochs), Epochs: y.epochs, Figures: y.figures, AverageTenths: y.average, Target: y.target, Subjects: bySubject(y.all)}
	for i, e := range epochs {
		if !y.epochs[i].HasReport {
			continue
		}
		k := slot{h.id, e.ID}
		for _, m := range f.counted(k) {
			y.epochs[i].Modules = append(y.epochs[i].Modules, m.proto())
		}
		for _, m := range f.uncounted(k) {
			y.epochs[i].Uncounted = append(y.epochs[i].Uncounted, m.uncountedProto())
		}
	}
	return out
}

// yearComplete tells whether every epoch of a year is over.
func yearComplete(now time.Time, epochs []catalog.Epoch) bool {
	for _, e := range epochs {
		if !catalog.Day(now).After(e.Last) {
			return false
		}
	}
	return true
}

// yearByRequest is the school year named, or the one that began last, with its epochs.
func yearByRequest(ctx context.Context, db catalog.DB, now time.Time, id string) (year catalog.Year, epochs []catalog.Epoch, err error) {
	if id == "" {
		year, err = currentYear(ctx, db, now)
	} else {
		if !isUUID(id) {
			return year, nil, status.Error(codes.InvalidArgument, "year_id")
		}
		var ok bool
		if year, ok, err = catalog.YearByID(ctx, db, id); err == nil && !ok {
			err = status.Error(codes.NotFound, "year")
		}
	}
	if err != nil {
		return year, nil, err
	}
	epochs, err = catalog.List(ctx, db, year.ID)
	return year, epochs, err
}

// readYearReport is the report of a student's school year ("" for the one that began last).
func readYearReport(ctx context.Context, db catalog.DB, now time.Time, student, yearID string) (*epochsv1.YearReport, error) {
	year, epochs, err := yearByRequest(ctx, db, now, yearID)
	if err != nil {
		return nil, err
	}
	f, err := load(ctx, db, now, epochs, []string{student})
	if err != nil {
		return nil, err
	}
	if _, ok := chooseEpoch(f, epochs, student); !ok && len(epochs) > 0 {
		return nil, f.noReport(student, epochs...)
	}
	if err := f.loadDetails(ctx, db); err != nil {
		return nil, err
	}
	heads, err := headsOf(ctx, db, now, year.First, year.Last, []string{student})
	if err != nil {
		return nil, err
	}
	prints, err := printTargets(ctx, db, []string{student})
	if err != nil {
		return nil, err
	}
	out := f.yearReport(heads[student], year, epochs)
	out.PrintTarget = prints[student]
	return out, nil
}

// GetYearReport reads the report of a school year. See the contract in reports.proto.
func (s *Service) GetYearReport(ctx context.Context, req *epochsv1.GetYearReportRequest) (*epochsv1.GetYearReportResponse, error) {
	p, err := caller(ctx, authz.ActionReportsRead)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, guardian, err := readable(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	report, err := readYearReport(ctx, s.db, now, student, req.GetYearId())
	if err != nil {
		return nil, s.done("reading a year report", err)
	}
	if guardian {
		report.Target = nil
	}
	l, err := localeOf(ctx, s.db, p.UserID)
	if err == nil {
		report.Explanation, err = catalog.Explanation(ctx, s.db, l)
	}
	if err != nil {
		return nil, s.done("reading the explanation", err)
	}
	return &epochsv1.GetYearReportResponse{Report: report}, nil
}
