package reports

import (
	"context"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The reports as A4 PDFs (slice 2G.2; REQ-CUST-ACAD-019, REQ-TECH-SYS-009; UJ-02.S11, S12, E10, E12, E13). The PDF draws the same message
// the screen shows, so the two never differ, and the file is written for the answer only: none is stored.

// maxPDF is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxPDF = 240 << 10

// pdfFile wraps a PDF as the answer, refusing one over the transport's limit.
func pdfFile(name string, data []byte, rows int) (*epochsv1.ExportFile, error) {
	if len(data) > maxPDF {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	return &epochsv1.ExportFile{FileName: name, ContentType: "application/pdf", Data: data, Rows: int32(rows)}, nil
}

// exported writes the audit row of a report the school admin downloads (she hands it over, for example to a guardian who is only informed);
// a download by the family or a teacher writes none.
func (s *Service) exported(ctx context.Context, p session.Principal, now time.Time, student, related, what string) error {
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil
	}
	return audit.Append(ctx, s.db, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ReportExported,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: related, Field: "report", After: what})
}

// GetEpochReportPdf is the report of an epoch as an A4 PDF. See the contract in reports.proto.
func (s *Service) GetEpochReportPdf(ctx context.Context, req *epochsv1.GetEpochReportPdfRequest) (*epochsv1.GetEpochReportPdfResponse, error) {
	p, err := caller(ctx, authz.ActionReportsRead)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, guardian, err := readable(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	if !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	r, err := readEpochReport(ctx, s.db, now, student, req.GetEpochId())
	if err != nil {
		return nil, s.done("reading a report", err)
	}
	if guardian || !r.Report.PrintTarget {
		r.Report.Target = nil
	}
	if !started(r.Report.State) {
		return nil, status.Error(codes.FailedPrecondition, "not_started")
	}
	pc, err := printouts.LoadContext(ctx, s.db, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	number := strconv.Itoa(int(r.Report.Epoch.Number))
	file, err := pdfFile("auswertung-epoche-"+number+".pdf", printouts.EpochReport(pc, r.Report, r.YearFirst, r.YearLast), len(r.Report.Modules))
	if err != nil {
		return nil, err
	}
	if err := s.exported(ctx, p, now, student, r.Report.Epoch.Id, "epoch="+number); err != nil {
		return nil, s.done("writing the audit row", err)
	}
	return &epochsv1.GetEpochReportPdfResponse{File: file}, nil
}

// GetYearReportPdf is the report of a school year as an A4 PDF. See the contract in reports.proto.
func (s *Service) GetYearReportPdf(ctx context.Context, req *epochsv1.GetYearReportPdfRequest) (*epochsv1.GetYearReportPdfResponse, error) {
	p, err := caller(ctx, authz.ActionReportsRead)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, guardian, err := readable(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	r, err := readYearReport(ctx, s.db, now, student, req.GetYearId())
	if err != nil {
		return nil, s.done("reading a year report", err)
	}
	if guardian || !r.PrintTarget {
		r.Target = nil
	}
	if len(r.Epochs) == 0 || !started(r.Epochs[0].State) {
		return nil, status.Error(codes.FailedPrecondition, "not_started")
	}
	pc, err := printouts.LoadContext(ctx, s.db, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	if r.Explanation, err = catalog.Explanation(ctx, s.db, pc.Locale); err != nil {
		return nil, s.done("reading the explanation", err)
	}
	year := printouts.YearName(r.YearFirst, r.YearLast, "-")
	file, err := pdfFile("jahresauswertung-"+year+".pdf", printouts.YearReport(pc, r), int(r.Figures.Modules))
	if err != nil {
		return nil, err
	}
	if err := s.exported(ctx, p, now, student, r.YearId, "year="+year); err != nil {
		return nil, s.done("writing the audit row", err)
	}
	return &epochsv1.GetYearReportPdfResponse{File: file}, nil
}
