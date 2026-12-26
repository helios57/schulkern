// Package health is the feature of the health data (ADR-24; milestone 6A; REQ-CUST-GOV-004, REQ-CUST-GOV-005): the consent of the family, the
// allergies, the emergency hint and the parents' note, the emergency card, the diagnoses with their documents, and the log of every access. It imports only core and the shared
// libraries; disabled, its services answer UNIMPLEMENTED and its data stays, while its maintenance (retention, key rotation) goes on.
//
// The hint and the note are the health tier: sealed with internal/crypto, opened only for the answer to somebody who may read them, and
// each access is an entry of the access log (internal/core/accesslog) in the same transaction, a refusal in one of its own. No log line,
// event, notice, error, job or stored answer of a command carries a content.
package health

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "health"

// Feature is the health feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name: Name,
		Services: []*grpc.ServiceDesc{&healthv1.HealthService_ServiceDesc, &healthv1.HealthAccessLogService_ServiceDesc, &healthv1.EmergencyListService_ServiceDesc,
			&healthv1.DiagnosisService_ServiceDesc},
		Maintain: func(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
			return errors.Join(Retention(ctx, pool, now), DiagnosisRetention(ctx, pool, now))
		},
		Sealed: []sealed.Column{
			{Table: "student_health_profiles", ID: "student_id", Column: "emergency_hint_sealed", Field: FieldHint, Health: true},
			{Table: "student_health_profiles", ID: "student_id", Column: "parents_note_sealed", Field: FieldNote, Health: true},
			{Table: "student_important_infos", ID: "student_id", Column: "text_sealed", Field: importantinfo.Field, Health: true},
			{Table: "student_important_info_reports", ID: "student_id", Column: "text_sealed", Field: importantinfo.ReportField, Health: true},
			{Table: "student_diagnoses", ID: "student_id", Column: "text_sealed", Field: FieldDiagnosis, Health: true},
		},
		SchoolYear: feature.SchoolYear{Nothing: "health data and consents belong to a child until somebody changes them"},
		Register: func(r *feature.Registrar) error {
			// Without a key nothing could be sealed, without the access log nothing logged: the installation does not start.
			if r.FieldKeys == nil || r.FieldKeys.Version() == 0 {
				return errors.New("SCHULKERN_FIELD_KEYS is required")
			}
			if ok, err := accesslog.Installed(context.Background(), r.Pool); err != nil {
				return err
			} else if !ok {
				return errors.New("the schema audit is missing: a new installation runs `schulkern bootstrap`, one that had it follows OPERATIONS-AND-DEPLOYMENT §5.6")
			}
			s := NewService(r.Pool, r.Clock, r.Log, r.FieldKeys, r.Duty)
			r.Service(&healthv1.HealthService_ServiceDesc, s)
			r.Service(&healthv1.HealthAccessLogService_ServiceDesc, s.Log())
			r.Service(&healthv1.EmergencyListService_ServiceDesc, s.EmergencyList())
			diagnoses := s.Diagnoses(r.People, r.Blobs, r.Person)
			r.Service(&healthv1.DiagnosisService_ServiceDesc, diagnoses)
			if r.Blobs != nil && r.Person != nil {
				r.Route("POST "+DocumentsPath, http.NewCrossOriginProtection().Handler(http.HandlerFunc(diagnoses.Upload)))
			}
			r.OnDenied(s.Denied)
			r.OnFact(settings.CoDecideGradeChanged{}.FactName(), GradeChanged)
			if r.ChildData != nil {
				r.ChildData.Add(s.EmergencyList().ChildData(), diagnoses.ChildData())
				r.ChildData.AddFiles(diagnoses.Kept)
			}
			RegisterTopics()
			if r.Notices != nil {
				for kind, renderer := range Renderers() {
					r.Notices.Register(kind, renderer)
				}
			}
			return nil
		},
	}
}
