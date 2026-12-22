// Package learning is the feature of the reports about a child (ADR-24, ADR-27; PLAN milestone 6B): the year report from the templates of the
// school. It imports only core and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays.
package learning

import (
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "learning"

// Feature is the learning feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:     Name,
		Services: []*grpc.ServiceDesc{&learningv1.YearReportTemplateService_ServiceDesc, &learningv1.YearReportService_ServiceDesc},
		Register: func(r *feature.Registrar) error {
			d := yearreport.Deps{Pool: r.Pool, Clock: r.Clock, Log: r.Log, Terms: r.HalfDays, People: r.People}
			r.Service(&learningv1.YearReportTemplateService_ServiceDesc, yearreport.NewTemplates(d))
			r.Service(&learningv1.YearReportService_ServiceDesc, yearreport.NewReports(d))
			// A changed name, form or day of a child reaches the open reports (REQ-CUST-GOV-046).
			if r.People != nil {
				r.People.AddReportFollower(yearreport.FactsChanged)
			}
			return nil
		},
	}
}
