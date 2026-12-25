package health_test

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// trip takes the database away at the nth statement of a call: the statement's context has ended, as when the connection is lost. The rollback of a
// transaction that is given up anyway is no statement here.
type trip struct{ n, calls atomic.Int64 }

func (f *trip) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if q.SQL == "rollback" || f.calls.Add(1) != f.n.Load() {
		return ctx
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	return gone
}

func (*trip) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Whatever statement of a call fails, the answer is INTERNAL without a health text, and nothing half done stays: no answer without its entry of the
// access log and no entry without its answer, no consent without the data's end, no opened card without the people being told.
func TestEveryStatementFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t)
	s.filled()
	mirjam, lukas, karin, simon, marc := s.as("Mirjam Keller"), s.as("Lukas Meier"), s.as("Karin Tobler"), s.as("Simon Hunziker"), s.as("Marc Bühler")
	fault := &trip{}
	cfg := s.pool.Config().Copy()
	cfg.ConnConfig.Tracer = fault
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.NewTextHandler(s.logged, nil))
	svc := health.NewService(pool, s.clock, log, s.keys, &duty.Hooks{Absences: s.away, Substitutions: s.away, Teaching: s.away})
	dpo := svc.Log()
	state := func() string {
		return s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM audit.entries), (SELECT count(*) FROM notifications), (SELECT count(*) FROM processed_commands),
			(SELECT count(*) FROM consents WHERE revoked_at IS NULL), (SELECT count(*) FROM consents), (SELECT count(*) FROM vital_interest_flags WHERE closed_at IS NULL),
			(SELECT count(*) FROM student_diet_tags), (SELECT sum(row_version) FROM student_health_profiles), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM access_log_checks))`)
	}
	flag := func() string { return s.text(`SELECT flag_id::text FROM vital_interest_flags WHERE closed_at IS NULL`) }
	// The calls in the order of a story: each one finds what the one before it left.
	everyStatement(t, fault, state, []faulted{
		{"GetHealthProfile", func() error {
			_, err := svc.GetHealthProfile(mirjam, &healthv1.GetHealthProfileRequest{StudentId: s.leo})
			return err
		}},
		{"GetHealthSummary", func() error {
			_, err := svc.GetHealthSummary(lukas, &healthv1.GetHealthSummaryRequest{StudentId: s.leo})
			return err
		}},
		{"SaveHealthData", func() error {
			_, err := svc.SaveHealthData(mirjam, &healthv1.SaveHealthDataRequest{IdempotencyKey: key(), StudentId: s.leo, RowVersion: 1, EmergencyHint: hint, Allergies: []*healthv1.Allergy{peanuts()}})
			return err
		}},
		{"ListEmergencyCards", func() error {
			_, err := svc.ListEmergencyCards(lukas, &healthv1.ListEmergencyCardsRequest{})
			return err
		}},
		{"OpenEmergencyCard", func() error {
			_, err := svc.OpenEmergencyCard(lukas, &healthv1.OpenEmergencyCardRequest{StudentId: s.leo})
			return err
		}},
		{"ReadParentsNote", func() error {
			_, err := svc.ReadParentsNote(lukas, &healthv1.ReadParentsNoteRequest{StudentId: s.leo})
			return err
		}},
		{"ReadHealthInSingleCase", func() error {
			_, err := svc.ReadHealthInSingleCase(karin, &healthv1.ReadHealthInSingleCaseRequest{StudentId: s.leo, Reason: "Gespräch"})
			return err
		}},
		{"ListStudentsInEmergency", func() error {
			_, err := svc.ListStudentsInEmergency(simon, &healthv1.ListStudentsInEmergencyRequest{})
			return err
		}},
		{"OpenEmergencyCardInEmergency", func() error {
			_, err := svc.OpenEmergencyCardInEmergency(simon, &healthv1.OpenEmergencyCardInEmergencyRequest{IdempotencyKey: key(), StudentId: s.leo})
			return err
		}},
		{"RevokeHealthConsent", func() error {
			_, err := svc.RevokeHealthConsent(mirjam, &healthv1.RevokeHealthConsentRequest{IdempotencyKey: key(), StudentId: s.leo})
			return err
		}},
		{"ListSafetyFlags", func() error {
			_, err := svc.ListSafetyFlags(karin, &healthv1.ListSafetyFlagsRequest{})
			return err
		}},
		{"CloseSafetyFlag", func() error {
			_, err := svc.CloseSafetyFlag(karin, &healthv1.CloseSafetyFlagRequest{IdempotencyKey: key(), FlagId: flag(), Talked: true})
			return err
		}},
		{"GiveHealthConsent", func() error {
			_, err := svc.GiveHealthConsent(mirjam, &healthv1.GiveHealthConsentRequest{IdempotencyKey: key(), StudentId: s.leo})
			return err
		}},
		{"ListHealthAccess", func() error {
			_, err := dpo.ListHealthAccess(marc, &healthv1.ListHealthAccessRequest{StudentName: "Leo"})
			return err
		}},
		{"CheckAccessLog", func() error {
			_, err := dpo.CheckAccessLog(marc, &healthv1.CheckAccessLogRequest{})
			return err
		}},
		{"a refusal", func() error {
			_, err := svc.ReadParentsNote(simon, &healthv1.ReadParentsNoteRequest{StudentId: s.leo})
			if status.Code(err) == codes.PermissionDenied {
				return nil
			}
			return err
		}},
		{"Retention", func() error {
			if err := health.Retention(ctx, pool, s.clock.Now().AddDate(20, 0, 0)); err != nil {
				return status.Error(codes.Internal, "internal")
			}
			return nil
		}},
	})
}

// faulted is a call whose statements fail one after the other.
type faulted struct {
	name string
	do   func() error
}

// everyStatement runs each call as often as it has statements, with another one failing each time, and at last with all of them.
func everyStatement(t *testing.T, fault *trip, state func() string, calls []faulted) {
	t.Helper()
	for _, call := range calls {
		for n := int64(1); ; n++ {
			before := state()
			fault.n.Store(n)
			fault.calls.Store(0)
			err := call.do()
			if fault.calls.Load() < n {
				if err != nil || n < 2 {
					t.Errorf("%s with a database: %v after %d statements", call.name, err, n-1)
				}
				break
			}
			if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
				t.Errorf("%s: statement %d fails and the answer is %v", call.name, n, err)
			}
			if after := state(); after != before {
				t.Errorf("%s: statement %d fails and leaves %s, before %s", call.name, n, after, before)
				break
			}
			if n > 60 {
				t.Fatalf("%s does not end", call.name)
			}
		}
	}
}

// The same for the diagnoses: no answer without its entry of the access log, no text without the guardians being told, and no file left without its row
// or a row without its file; a file without a row waits for the clean-up (core documents).
func TestEveryStatementFails_diagnoses(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, karin, mirjam, lukas := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Mirjam Keller"), d.as("Lukas Meier")
	fault := &trip{}
	cfg := d.pool.Config().Copy()
	cfg.ConnConfig.Tracer = fault
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d.svc = health.NewService(pool, d.clock, slog.New(slog.NewTextHandler(d.logged, nil)), d.keys, &duty.Hooks{Substitutions: d.away}).
		Diagnoses(nil, d.blobs, func(r *http.Request) (session.Principal, bool) { return session.PrincipalFrom(r.Context()) })
	state := func() string {
		return d.text(`SELECT concat_ws(' ', (SELECT count(*) FROM audit.entries), (SELECT count(*) FROM notifications), (SELECT count(*) FROM processed_commands),
			(SELECT count(*) FROM consents WHERE revoked_at IS NULL), (SELECT sum(row_version) FROM student_diagnoses), (SELECT string_agg(d::text, ' ') FROM student_documents d),
			(SELECT count(*) FROM domain_events), (SELECT s::text FROM diagnosis_settings s), (SELECT count(*) FROM admin_audit_log))`)
	}
	doc := func() string { return d.text(`SELECT document_id::text FROM student_documents`) }
	answered := func(got, want string) error {
		switch got {
		case want:
			return nil
		case `500 {"error":"internal"}`:
			return status.Error(codes.Internal, "internal")
		}
		return status.Error(codes.Unknown, got)
	}
	everyStatement(t, fault, state, []faulted{
		{"an upload", func() error { return answered(d.upload(mirjam, d.leo, scan), "204") }},
		{"SaveDiagnosis", func() error { return second(d.write(andrea, d.leo, 0, finding, true)) }},
		{"SetDiagnosisConsent", func() error { return d.consent(mirjam, d.leo, true) }},
		{"GetDiagnosis", func() error { return second(d.get(mirjam, d.leo)) }},
		{"ListDiagnoses", func() error { return third(d.list(lukas)) }},
		{"OpenDiagnosisDocument", func() error { return third(d.open(lukas, d.leo, doc())) }},
		{"PrintDiagnoses", func() error {
			return third(d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo}}))
		}},
		{"CheckDiagnosisDocument", func() error { return d.check(andrea, d.leo, doc()) }},
		{"DeleteDiagnosisDocument", func() error { return d.remove(andrea, d.leo, doc()) }},
		{"GetDiagnosisSettings", func() error {
			return second(d.svc.GetDiagnosisSettings(karin, &healthv1.GetDiagnosisSettingsRequest{}))
		}},
		{"SaveDiagnosisSettings", func() error {
			return second(d.svc.SaveDiagnosisSettings(karin, &healthv1.SaveDiagnosisSettingsRequest{IdempotencyKey: key(), RowVersion: 1, RetentionYears: 5}))
		}},
		{"DiagnosisRetention", func() error {
			if health.DiagnosisRetention(context.Background(), pool, d.clock.Now().AddDate(30, 0, 0)) != nil {
				return status.Error(codes.Internal, "internal")
			}
			return nil
		}},
	})
}
