package reports

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// errFeedback answers for a student whose level has no completion sheets (REQ-CUST-ACAD-051).
var errFeedback = status.Error(codes.FailedPrecondition, "feedback_level")

// errNotEnrolled answers for a student who was not at the school in the epoch: she joined later or left before.
var errNotEnrolled = status.Error(codes.FailedPrecondition, "not_enrolled")

func percentField(v *int16) *int32 {
	if v == nil {
		return nil
	}
	out := int32(*v)
	return &out
}

func (m module) proto() *epochsv1.ReportModule {
	return &epochsv1.ReportModule{EnrolmentId: m.enrolment, SelfModuleId: m.selfModule, Title: m.title, SubjectName: m.subject, Kind: modules.KindOf(m.kind),
		WorkloadTenths: m.tenths, Teachers: m.teachers, Status: completions.StatusOf(m.status), TestsPercent: percentField(m.tests),
		AssignmentsPercent: percentField(m.tasks), Comment: m.comment}
}

func (m module) uncountedProto() *epochsv1.UncountedModule {
	out := &epochsv1.UncountedModule{Title: m.title, Reason: m.uncounted(), Teachers: m.teachers}
	switch out.Reason {
	case epochsv1.UncountedReason_UNCOUNTED_REASON_EXCLUDED:
		out.Status = completions.StatusOf(m.status)
	case epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN:
		out.WorkloadTenths, out.ApprovedByName = m.tenths, m.approvedBy
		if m.endedOn != nil {
			out.EndedOn = catalog.DateProto(catalog.Day(*m.endedOn))
		}
	}
	return out
}

// epochReport is the report of a student's epoch from the facts.
func (f *facts) epochReport(h head, e catalog.Epoch) *epochsv1.EpochReport {
	k := slot{h.id, e.ID}
	list := f.counted(k)
	out := &epochsv1.EpochReport{StudentId: h.id, FirstName: h.first, Name: h.name, ClassName: h.class, CoachName: h.coach,
		Epoch: catalog.EpochProto(e, f.now), State: f.stateOf(e, len(list)), Figures: sum(list), Subjects: bySubject(list),
		AsOf: catalog.DateProto(catalog.Day(f.now))}
	out.Target = judge(out.State, out.Figures, f.targets[k])
	for _, m := range list {
		out.Modules = append(out.Modules, m.proto())
	}
	for _, m := range f.uncounted(k) {
		out.Uncounted = append(out.Uncounted, m.uncountedProto())
	}
	return out
}

// chooseEpoch is the epoch a report opens with: the last one of the year that has started and has a report for the student, else the first
// of the year.
func chooseEpoch(f *facts, epochs []catalog.Epoch, student string) (catalog.Epoch, bool) {
	var out catalog.Epoch
	found := false
	for _, e := range epochs {
		if !f.hasReport(slot{student, e.ID}) || (found && e.First.After(catalog.Day(f.now))) {
			continue
		}
		out, found = e, true
	}
	return out, found
}

// epochsOf are the year of a request with its epochs: that of the epoch named, else the current one.
func epochsOf(ctx context.Context, db catalog.DB, now time.Time, epochID string) (catalog.Year, []catalog.Epoch, error) {
	var year catalog.Year
	if epochID == "" {
		y, err := currentYear(ctx, db, now)
		if err != nil {
			return y, nil, err
		}
		year = y
	} else {
		if !isUUID(epochID) {
			return year, nil, status.Error(codes.InvalidArgument, "epoch_id")
		}
		e, err := catalog.Find(ctx, db, epochID)
		if errors.Is(err, catalog.ErrNotFound) {
			return year, nil, status.Error(codes.NotFound, "epoch")
		}
		if err != nil {
			return year, nil, err
		}
		if year, _, err = catalog.YearByID(ctx, db, e.YearID); err != nil {
			return year, nil, err
		}
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err == nil && len(list) == 0 {
		err = status.Error(codes.NotFound, "epoch")
	}
	return year, list, err
}

// readEpochReport is the report of a student's epoch ("" for the one it opens with).
func readEpochReport(ctx context.Context, db catalog.DB, now time.Time, student, epochID string) (*epochsv1.GetEpochReportResponse, error) {
	year, epochs, err := epochsOf(ctx, db, now, epochID)
	if err != nil {
		return nil, err
	}
	f, err := load(ctx, db, now, epochs, []string{student})
	if err != nil {
		return nil, err
	}
	e, ok := chooseEpoch(f, epochs, student)
	if epochID != "" {
		for _, x := range epochs {
			if x.ID == epochID {
				e, ok = x, f.hasReport(slot{student, x.ID})
			}
		}
	}
	if !ok {
		if epochID != "" {
			return nil, f.noReport(student, e)
		}
		return nil, f.noReport(student, epochs...)
	}
	if err := f.loadDetails(ctx, db); err != nil {
		return nil, err
	}
	heads, err := headsOf(ctx, db, now, e.First, e.Last, []string{student})
	if err != nil {
		return nil, err
	}
	report := f.epochReport(heads[student], e)
	if report.Remark, err = plans.RemarkOf(ctx, db, student, e.ID); err != nil {
		return nil, err
	}
	prints, err := printTargets(ctx, db, []string{student})
	if err != nil {
		return nil, err
	}
	report.PrintTarget = prints[student]
	out := &epochsv1.GetEpochReportResponse{Report: report, YearFirst: catalog.DateProto(year.First), YearLast: catalog.DateProto(year.Last)}
	for _, x := range epochs {
		out.Epochs = append(out.Epochs, catalog.EpochProto(x, now))
	}
	return out, nil
}

// GetEpochReport reads the report of an epoch. See the contract in reports.proto.
func (s *Service) GetEpochReport(ctx context.Context, req *epochsv1.GetEpochReportRequest) (*epochsv1.GetEpochReportResponse, error) {
	p, err := caller(ctx, authz.ActionReportsRead)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, guardian, err := readable(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	out, err := readEpochReport(ctx, s.db, now, student, req.GetEpochId())
	if err != nil {
		return nil, s.done("reading a report", err)
	}
	if guardian {
		out.Report.Target = nil
	}
	return out, nil
}
