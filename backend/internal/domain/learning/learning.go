// Package learning is the feature of the reports about a child (ADR-24, ADR-27; PLAN milestone 6B): the year report from the templates of the
// school. It imports only core and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays.
package learning

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "learning"

// Feature is the learning feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&learningv1.YearReportTemplateService_ServiceDesc, &learningv1.YearReportService_ServiceDesc},
		Sealed:     yearreport.Sealed,
		SchoolYear: feature.SchoolYear{Nothing: "a report belongs to its school year, and the school admin copies a template when she wants it"},
		Register: func(r *feature.Registrar) error {
			d := yearreport.Deps{Pool: r.Pool, Clock: r.Clock, Log: r.Log, Terms: r.HalfDays, People: r.People, Blobs: r.Blobs, Signers: r.Letters, Keys: r.FieldKeys,
				Exported: func(ctx context.Context, tx pgx.Tx, now time.Time, yearID, label string, reports int, by string) error {
					return adapters.RecordExport(ctx, tx, now, adapters.ExportRun{Kind: adapters.ExportYearReportsPDF, Subject: yearID, Label: label, Rows: reports, By: by})
				}}
			r.Service(&learningv1.YearReportTemplateService_ServiceDesc, yearreport.NewTemplates(d))
			reports := yearreport.NewReports(d)
			r.Service(&learningv1.YearReportService_ServiceDesc, reports)
			r.Job(yearreport.JobVisible, reports.RunVisible)
			r.Job(yearreport.JobOpens, reports.RunOpens)
			r.Job(yearreport.JobReminder, reports.RunReminder)
			r.Job(yearreport.JobPrint, reports.RunPrint)
			r.Job(yearreport.JobPrintExpired, reports.RunPrintExpired)
			yearreport.RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeCategoryReports)
			}
			if r.Notices != nil {
				for kind, renderer := range yearreport.Renderers() {
					r.Notices.Register(kind, renderer)
				}
			}
			// A changed name, form or day of a child reaches the open reports (REQ-CUST-GOV-046).
			if r.People != nil {
				r.People.AddReportFollower(yearreport.FactsChanged)
				// A year summary that has its field in a report is written there (REQ-CUST-ACAD-052).
				r.People.SetYearReportFields(yearreport.YearReportFields{Reports: reports})
			}
			return nil
		},
	}
}
