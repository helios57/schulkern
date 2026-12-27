package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/importer"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every RPC that the documentation marks as a sensitive action (authz.StepUpRPCs; REQ-TECH-SEC-010) really refuses a session whose second
// factor is older than ten minutes, and a call with an API key; with a fresh factor the same request is not held back by it. A
// marked RPC without a request here fails: whoever marks one adds it.
func TestStepUp_everyMarkedRPCRefuses(t *testing.T) {
	const ruth = "ruth.ammann@example.ch"
	calls := map[string]func(ctx context.Context, w *stepUpWorld) error{
		"/schulkern.core.v1.MasterDataService/CreateStaff": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.people.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: newKey(), FirstName: "Nadia", LastName: "Neu", Email: "nadia.neu@example.ch",
				Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}})
			return err
		},
		"/schulkern.core.v1.MasterDataService/SetRoles": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.people.SetRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: newKey(), Id: w.user(ruth), Roles: []corev1.Role{corev1.Role_ROLE_SECRETARY}})
			return err
		},
		"/schulkern.core.v1.MasterDataService/SaveCoachSettings": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.people.SaveCoachSettings(ctx, &corev1.SaveCoachSettingsRequest{IdempotencyKey: newKey(), ExpectedVersion: 1, RoleRequired: true})
			return err
		},
		"/schulkern.core.v1.PickupService/SavePickupRestriction": func(ctx context.Context, w *stepUpWorld) error { // on fewer days than before
			_, err := w.people.Pickup().SavePickupRestriction(ctx, &corev1.SavePickupRestrictionRequest{IdempotencyKey: newKey(), RestrictionId: w.restriction(), StudentId: w.leo(),
				PersonName: "Peter Muster", Reference: "KESB 2026-1", ValidFrom: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 11}, ValidUntil: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 31}, RowVersion: 1})
			return err
		},
		"/schulkern.core.v1.PickupService/EndPickupRestriction": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.people.Pickup().EndPickupRestriction(ctx, &corev1.EndPickupRestrictionRequest{IdempotencyKey: newKey(), RestrictionId: w.restriction(), RowVersion: 1})
			return err
		},
		"/schulkern.core.v1.StaffService/OpenStaffRecovery": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.staff.OpenStaffRecovery(ctx, &corev1.OpenStaffRecoveryRequest{IdempotencyKey: newKey(), UserId: w.user(ruth), CheckedInPerson: true, Reason: "geprüft"})
			return err
		},
		"/schulkern.core.v1.StaffService/ApproveStaffRecovery": func(ctx context.Context, w *stepUpWorld) error {
			id := w.text(`INSERT INTO recovery_requests (user_id, opened_by, opened_at, reason) SELECT $1::uuid, user_id, $2, 'geprüft' FROM users
				WHERE email = 'andrea.brunner@example.ch' RETURNING recovery_id::text`, w.user(ruth), w.clock.Now())
			_, err := w.staff.ApproveStaffRecovery(ctx, &corev1.ApproveStaffRecoveryRequest{IdempotencyKey: newKey(), RecoveryId: id})
			return err
		},
		"/schulkern.core.v1.StaffService/PlanStaffExit": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.staff.PlanStaffExit(ctx, &corev1.PlanStaffExitRequest{IdempotencyKey: newKey(), UserId: w.user(ruth), SuccessorUserId: w.user("lukas.meier@example.ch"),
				LastDay: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 29}})
			return err
		},
		"/schulkern.core.v1.StaffService/LiftStaffExit": func(ctx context.Context, w *stepUpWorld) error {
			w.exit(ruth, "PLANNED")
			_, err := w.staff.LiftStaffExit(ctx, &corev1.LiftStaffExitRequest{IdempotencyKey: newKey(), UserId: w.user(ruth), Version: 1})
			return err
		},
		"/schulkern.core.v1.StaffService/CompleteStaffHandover": func(ctx context.Context, w *stepUpWorld) error {
			w.exit(ruth, "ENDED")
			_, err := w.staff.CompleteStaffHandover(ctx, &corev1.CompleteStaffHandoverRequest{IdempotencyKey: newKey(), UserId: w.user(ruth),
				SuccessorUserId: w.user("lukas.meier@example.ch"), Version: 1})
			return err
		},
		"/schulkern.core.v1.FamilyFormService/GetFamilyFormChanges": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.form.GetFamilyFormChanges(ctx, &corev1.GetFamilyFormChangesRequest{StudentId: w.leo()})
			return err
		},
		"/schulkern.core.v1.FamilyFormService/DecideFamilyFormChange": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.form.DecideFamilyFormChange(ctx, &corev1.DecideFamilyFormChangeRequest{IdempotencyKey: newKey(), StudentId: w.leo(), ChangeId: newKey(), Reason: "Kein Platz"})
			return err
		},
		"/schulkern.core.v1.AdapterService/ApplyRoster": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.adapters.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: newKey()})
			return err
		},
		"/schulkern.meals.v1.MealImportService/ApplyMealImport": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.meals.ApplyMealImport(ctx, &mealsv1.ApplyMealImportRequest{RunId: newKey(), Csv: []byte("a;b")})
			return err
		},
		"/schulkern.account.v1.DeviceService/PairDevice": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.devices.PairDevice(ctx, &accountv1.PairDeviceRequest{Code: "K7Q-4MXD", Name: "Küche", Scope: "KITCHEN"})
			return err
		},
		"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.importer.ApplyCatalogImport(ctx, &epochsv1.ApplyCatalogImportRequest{RunId: newKey()})
			return err
		},
		"/schulkern.account.v1.AccountService/EndAllSessions": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.account.EndAllSessions(ctx, &accountv1.EndAllSessionsRequest{IdempotencyKey: newKey()})
			return err
		},
		"/schulkern.account.v1.AccountService/RemovePasskey": func(ctx context.Context, w *stepUpWorld) error {
			id := w.text(`INSERT INTO auth_passkeys (user_id, credential_id, public_key, sign_count, backup_eligible, backup_state, label, created_at)
				SELECT user_id, sha256(gen_random_uuid()::text::bytea), '\x00', 0, false, false, 'Laptop', $1
				FROM users WHERE email = 'karin.tobler@example.ch' RETURNING passkey_id::text`, w.clock.Now())
			_, err := w.account.RemovePasskey(ctx, &accountv1.RemovePasskeyRequest{IdempotencyKey: newKey(), PasskeyId: id})
			return err
		},
		"/schulkern.logins.v1.LoginsService/RevealLogin": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.logins.RevealLogin(ctx, &loginsv1.RevealLoginRequest{StudentId: w.nora(), ServiceId: newKey()})
			return err
		},
		"/schulkern.logins.v1.LoginsService/SaveLogins": func(ctx context.Context, w *stepUpWorld) error {
			field := func(what string) string {
				return w.text(`SELECT ` + what + `::text FROM login_fields WHERE secret AND service_id = (SELECT service_id FROM login_services WHERE all_levels)`)
			}
			_, err := w.logins.SaveLogins(ctx, &loginsv1.SaveLoginsRequest{IdempotencyKey: newKey(), ServiceId: field("service_id"), Rows: []*loginsv1.NewLogin{
				{StudentId: w.nora(), RowVersion: 1, Values: []*loginsv1.NewLoginValue{{FieldId: field("field_id"), Text: "Neu-1"}}}}})
			return err
		},
		"/schulkern.logins.v1.LoginsService/PrintLogins": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.logins.PrintLogins(ctx, &loginsv1.PrintLoginsRequest{StudentId: w.nora()})
			return err
		},
		"/schulkern.account.v1.AccountService/CreateApiKey": func(ctx context.Context, w *stepUpWorld) error {
			_, err := w.account.CreateApiKey(ctx, &accountv1.CreateApiKeyRequest{IdempotencyKey: newKey(), Name: "Werkzeug", Mode: corev1.ApiKeyMode_API_KEY_MODE_READ})
			return err
		},
	}
	// The health data that staff read (REQ-CUST-GOV-004). The emergency card with *Notfall* is another RPC, which asks for no factor (below).
	calls[healthRPC+"OpenEmergencyCard"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.OpenEmergencyCard(ctx, &healthv1.OpenEmergencyCardRequest{StudentId: w.leo()})
		return err
	}
	calls[healthRPC+"ReadParentsNote"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.ReadParentsNote(ctx, &healthv1.ReadParentsNoteRequest{StudentId: w.leo()})
		return err
	}
	calls[healthRPC+"ReadHealthInSingleCase"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.ReadHealthInSingleCase(ctx, &healthv1.ReadHealthInSingleCaseRequest{StudentId: w.leo(), Reason: "Gespräch mit dem Rettungsdienst"})
		return err
	}
	// The important information and the emergency list (UJ-06.S80, S83), for the office.
	const listRPC = "/schulkern.health.v1.EmergencyListService/"
	calls[listRPC+"GetImportantInfo"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.EmergencyList().GetImportantInfo(ctx, &healthv1.GetImportantInfoRequest{StudentId: w.leo()})
		return err
	}
	calls["/schulkern.safety.v1.RollCallService/GetRollCallChild"] = func(ctx context.Context, w *stepUpWorld) error { // with the important information
		_, err := w.rolls.GetRollCallChild(ctx, &safetyv1.GetRollCallChildRequest{StudentId: w.leo(), OpenInfo: true})
		return err
	}
	calls[listRPC+"SaveImportantInfo"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.EmergencyList().SaveImportantInfo(ctx, &healthv1.SaveImportantInfoRequest{IdempotencyKey: newKey(), StudentId: w.leo(), Text: "Asthma"})
		return err
	}
	calls[listRPC+"DecideImportantInfoReport"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.health.EmergencyList().DecideImportantInfoReport(ctx, &healthv1.DecideImportantInfoReportRequest{IdempotencyKey: newKey(), StudentId: w.leo()})
		return err
	}
	calls[listRPC+"GetEmergencyList"] = func(ctx context.Context, w *stepUpWorld) error {
		return w.health.EmergencyList().GetEmergencyList(&healthv1.GetEmergencyListRequest{}, &dropped[healthv1.GetEmergencyListResponse]{ctx: ctx})
	}
	const diagnosisRPC = "/schulkern.health.v1.DiagnosisService/"
	diagnoses := func(w *stepUpWorld) *health.Diagnoses { return w.health.Diagnoses(nil, nil, nil) }
	calls[diagnosisRPC+"GetDiagnosis"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := diagnoses(w).GetDiagnosis(ctx, &healthv1.GetDiagnosisRequest{StudentId: w.leo()})
		return err
	}
	calls[diagnosisRPC+"SaveDiagnosis"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := diagnoses(w).SaveDiagnosis(ctx, &healthv1.SaveDiagnosisRequest{IdempotencyKey: newKey(), StudentId: w.leo(), Text: "Dyskalkulie"})
		return err
	}
	calls[diagnosisRPC+"CheckDiagnosisDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := diagnoses(w).CheckDiagnosisDocument(ctx, &healthv1.CheckDiagnosisDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey()})
		return err
	}
	calls[diagnosisRPC+"DeleteDiagnosisDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := diagnoses(w).DeleteDiagnosisDocument(ctx, &healthv1.DeleteDiagnosisDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey()})
		return err
	}
	calls[diagnosisRPC+"OpenDiagnosisDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		return diagnoses(w).OpenDiagnosisDocument(&healthv1.OpenDiagnosisDocumentRequest{StudentId: w.leo(), DocumentId: newKey()}, &dropped[healthv1.OpenDiagnosisDocumentResponse]{ctx: ctx})
	}
	calls[diagnosisRPC+"ListDiagnoses"] = func(ctx context.Context, w *stepUpWorld) error {
		return diagnoses(w).ListDiagnoses(&healthv1.ListDiagnosesRequest{}, &dropped[healthv1.ListDiagnosesResponse]{ctx: ctx})
	}
	calls[diagnosisRPC+"PrintDiagnoses"] = func(ctx context.Context, w *stepUpWorld) error {
		return diagnoses(w).PrintDiagnoses(&healthv1.PrintDiagnosesRequest{}, &dropped[healthv1.PrintDiagnosesResponse]{ctx: ctx})
	}
	calls[listRPC+"PrintEmergencyList"] = func(ctx context.Context, w *stepUpWorld) error {
		return w.health.EmergencyList().PrintEmergencyList(&healthv1.PrintEmergencyListRequest{}, &dropped[healthv1.PrintEmergencyListResponse]{ctx: ctx})
	}
	const documentRPC = "/schulkern.core.v1.DocumentService/"
	sick := func() *corev1.ReadChildListRequest {
		return &corev1.ReadChildListRequest{OpeningId: newKey(), Definition: &corev1.ChildListDefinition{Columns: []*corev1.ChildListColumn{{Key: "test.sick"}}}}
	}
	calls["/schulkern.core.v1.ChildListService/ReadChildList"] = func(ctx context.Context, w *stepUpWorld) error {
		return w.lists.ReadChildList(sick(), &dropped[corev1.ReadChildListResponse]{ctx: ctx})
	}
	const requestRPC = "/schulkern.comm.v1.ListRequestService/"
	// An own list that a field of the health tier narrows.
	narrowed := func(w *stepUpWorld) string {
		return w.text(`WITH l AS (INSERT INTO child_lists (owner_id, title) SELECT user_id, 'Notfall' FROM users WHERE email = $1 RETURNING list_id)
			INSERT INTO child_list_columns (list_id, place, field_key, filter) SELECT list_id, 0, 'test.sick', '{filled}' FROM l RETURNING list_id::text`, seed.Karin.Email)
	}
	calls[requestRPC+"GetListRequest"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.requests.GetListRequest(ctx, &commv1.GetListRequestRequest{OpeningId: newKey(), ListId: narrowed(w)})
		return err
	}
	calls[requestRPC+"SendListRequest"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.requests.SendListRequest(ctx, &commv1.SendListRequestRequest{OpeningId: newKey(), IdempotencyKey: newKey(), ListId: narrowed(w), AnswerUntil: &commonv1.LocalDate{Year: 2027, Month: 2, Day: 1}})
		return err
	}
	calls[requestRPC+"ExtendListRequest"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.requests.ExtendListRequest(ctx, &commv1.ExtendListRequestRequest{OpeningId: newKey(), IdempotencyKey: newKey(), ListId: narrowed(w)})
		return err
	}
	calls["/schulkern.core.v1.ChildListService/PrintChildList"] = func(ctx context.Context, w *stepUpWorld) error {
		return w.lists.PrintChildList(&corev1.PrintChildListRequest{List: sick()}, &dropped[corev1.PrintChildListResponse]{ctx: ctx})
	}
	contract := func(w *stepUpWorld) string {
		w.t.Helper()
		var id string
		if err := w.pool.QueryRow(context.Background(), `SELECT kind_id::text FROM document_kinds WHERE name = 'Vertrag'`).Scan(&id); err != nil {
			w.t.Fatal(err)
		}
		return id
	}
	calls[documentRPC+"SaveDocumentKind"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.SaveDocumentKind(ctx, &corev1.SaveDocumentKindRequest{IdempotencyKey: newKey(), Kind: &corev1.DocumentKind{Name: "Ausweis", Bin: true, WarnDays: 60,
			Frequency: corev1.DocumentFrequency_DOCUMENT_FREQUENCY_ONCE, Office: corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS}})
		return err
	}
	calls[documentRPC+"RemoveDocumentKind"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.RemoveDocumentKind(ctx, &corev1.RemoveDocumentKindRequest{IdempotencyKey: newKey(), KindId: contract(w)})
		return err
	}
	calls[documentRPC+"SendDocumentLetter"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.SendDocumentLetter(ctx, &corev1.SendDocumentLetterRequest{IdempotencyKey: newKey(), KindId: contract(w)})
		return err
	}
	calls[documentRPC+"OpenDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		return w.papers.OpenDocument(&corev1.OpenDocumentRequest{StudentId: w.leo(), DocumentId: newKey()}, &dropped[corev1.OpenDocumentResponse]{ctx: ctx})
	}
	calls[documentRPC+"CheckDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.CheckDocument(ctx, &corev1.CheckDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey()})
		return err
	}
	calls[documentRPC+"ReturnDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.ReturnDocument(ctx, &corev1.ReturnDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey(), Remark: "Seite 2 fehlt"})
		return err
	}
	calls[documentRPC+"DeleteDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.DeleteDocument(ctx, &corev1.DeleteDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey()})
		return err
	}
	calls[documentRPC+"SettleDeletedDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.SettleDeletedDocument(ctx, &corev1.SettleDeletedDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey()})
		return err
	}
	calls[documentRPC+"CorrectDocument"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.CorrectDocument(ctx, &corev1.CorrectDocumentRequest{IdempotencyKey: newKey(), StudentId: w.leo(), DocumentId: newKey(), Reason: "falsch abgelegt"})
		return err
	}
	calls[documentRPC+"SetDocumentMark"] = func(ctx context.Context, w *stepUpWorld) error {
		_, err := w.papers.SetDocumentMark(ctx, &corev1.SetDocumentMarkRequest{IdempotencyKey: newKey(), StudentId: w.leo(), KindId: contract(w),
			Mark: corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, Reason: "zieht weg"})
		return err
	}
	// Who calls what the school admin may not: Leo's class teacher.
	caller := map[string]string{healthRPC + "OpenEmergencyCard": seed.Lukas.Email, healthRPC + "ReadParentsNote": seed.Lukas.Email}
	marked := authz.StepUpRPCs()
	slices.Sort(marked)
	for _, rpc := range marked {
		t.Run(rpc[strings.LastIndex(rpc, "/")+1:], func(t *testing.T) {
			call := calls[rpc]
			if call == nil {
				t.Fatalf("%s is marked as a sensitive action (authz/docs.go): add a request to this test", rpc)
			}
			who := cmp.Or(caller[rpc], seed.Karin.Email)
			w := newStepUpWorld(t)
			if err := call(w.as(who, 11*time.Minute), w); grpcstatus.Code(err) != codes.FailedPrecondition || grpcstatus.Convert(err).Message() != auth.StepUpRequired {
				t.Errorf("a second factor of eleven minutes ago: %v", err)
			}
			w = newStepUpWorld(t)
			err := call(w.as(who, time.Minute), w)
			if grpcstatus.Convert(err).Message() == auth.StepUpRequired || (strings.HasPrefix(rpc, healthRPC) && err != nil) {
				t.Errorf("a fresh second factor is refused: %v", err)
			}
			if authz.BrowserOnlyRPC(rpc) {
				return // the API refuses a key before the service is asked
			}
			w = newStepUpWorld(t)
			key := session.WithPrincipal(context.Background(), session.Principal{UserID: w.user("karin.tobler@example.ch"), Roles: authz.RoleSchoolAdmin, APIKeyID: newKey(), APIKeyName: "Werkzeug"})
			if err := call(key, w); grpcstatus.Convert(err).Message() != auth.StepUpRequired {
				t.Errorf("an API key: %v", err)
			}
		})
	}
	for rpc := range calls {
		if !slices.Contains(marked, rpc) {
			t.Errorf("%s asks for a second factor here and is not marked in authz/docs.go", rpc)
		}
	}
}

// ADR-18: *Notfall* opens the card of a child at school for a teacher on duty with a factor of eleven minutes ago; nobody waits for a code then. The same teacher is asked
// for it on the ordinary way.
func TestStepUp_notfallAsksForNoFactor(t *testing.T) {
	w := newStepUpWorld(t)
	ctx := w.as(seed.Lukas.Email, 11*time.Minute)
	got, err := w.health.OpenEmergencyCardInEmergency(ctx, &healthv1.OpenEmergencyCardInEmergencyRequest{IdempotencyKey: newKey(), StudentId: w.leo()})
	if err != nil || got.GetCard().GetEmergencyHint().GetText() != seed.Health.Hint {
		t.Errorf("Notfall: %v, %v", got, err)
	}
	if _, err := w.health.OpenEmergencyCard(ctx, &healthv1.OpenEmergencyCardRequest{StudentId: w.leo()}); grpcstatus.Convert(err).Message() != auth.StepUpRequired {
		t.Errorf("the ordinary way: %v", err)
	}
}

func newKey() string { return uuid.New().String() }

type stepUpWorld struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	people   *people.Service
	staff    *staff.Service
	account  *account.Service
	adapters *adapters.Service
	importer *importer.Service
	devices  *account.DeviceService
	meals    meals.MealImportService
	health   *health.Service
	rolls    *safety.RollCalls
	logins   *logins.Service
	form     *familyform.Service
	papers   *papers.Service
	lists    *childlists.Service
	requests comm.RequestService
}

// dropped is a stream nobody reads.
type dropped[T any] struct {
	grpc.ServerStream
	ctx context.Context
}

func (d *dropped[T]) Context() context.Context { return d.ctx }
func (d *dropped[T]) Send(*T) error            { return nil }

// nora is a child whose logins the office opens.
func (w *stepUpWorld) nora() string {
	return w.text(`SELECT student_id::text FROM students WHERE first_name = 'Norah' AND last_name = 'Keller'`)
}

func newStepUpWorld(t *testing.T) *stepUpWorld {
	t.Helper()
	w := &stepUpWorld{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart())}
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	log := quiet()
	w.people = people.NewService(w.pool, w.clock, log, "").WithFieldKeys(keys)
	w.staff = staff.NewService(w.pool, w.clock, log, "", func() {}, func([]string) {}).WithPeople(w.people)
	sessions := auth.New(auth.Options{Pool: w.pool, Clock: w.clock, Log: log, BaseURL: "https://schule.example.ch", FieldKeys: keys})
	w.account = account.NewService(w.pool, w.clock, log).WithSessions(sessions)
	w.adapters = adapters.NewService(w.pool, w.clock, log, "", nil)
	w.importer = importer.NewService(w.pool, w.clock, log)
	w.devices = account.NewDeviceService(w.pool, w.clock, log, sessions, func() []string { return []string{"KITCHEN"} })
	w.meals = meals.MealImportService{Service: meals.NewService(w.pool, w.clock, log)}
	w.health = health.NewService(w.pool, w.clock, log, keys, nil)
	w.rolls = safety.NewRollCalls(command.Runner{Feature: safety.Name, Pool: w.pool, Clock: w.clock, Log: log}, onsite.NewHooks(&presence.Hooks{}), &duty.Hooks{}, keys)
	if err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error { return seed.WriteHealth(context.Background(), tx, keys, keys, w.clock.Now()) }); err != nil {
		t.Fatal(err)
	}
	w.logins = logins.NewService(w.pool, w.clock, log, keys, nil, nil)
	if err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error { return logins.WriteExample(context.Background(), tx, keys, w.clock.Now()) }); err != nil {
		t.Fatal(err)
	}
	w.form = familyform.NewService(w.pool, w.clock, log, keys, &childdata.Directory{}, nil, nil)
	files, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = files.Close() })
	w.papers = papers.NewService(w.pool, w.clock, log, keys, files, &childdata.Directory{}, func() {})
	// A field of the health tier, which she reads of every child.
	data := &childdata.Directory{}
	data.Add(childdata.School(nil)...)
	data.Add(childdata.Field{Key: "test.sick", Block: "HEALTH", Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH, ReadBy: childdata.ByOffice,
		Read: func(context.Context, pgx.Tx, time.Time, string, string) (*corev1.ChildValue, error) { return nil, nil }})
	w.lists = childlists.NewService(w.pool, w.clock, log, data, &duty.Hooks{}, nil)
	w.requests = comm.RequestService{Service: comm.NewService(feature.Deps{Pool: w.pool, Clock: w.clock, Log: log, People: &people.Hooks{}, ChildLists: w.lists})}
	// Another school admin, so nothing is refused for want of one.
	w.exec(`UPDATE users SET roles = roles | $1 WHERE email = 'petra.lang@example.ch'`, int32(authz.RoleSchoolAdmin))
	w.exec(`UPDATE school_settings SET api_access = 'staff'`)
	return w
}

func (w *stepUpWorld) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func (w *stepUpWorld) text(sql string, args ...any) string {
	w.t.Helper()
	var out string
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (w *stepUpWorld) user(email string) string {
	w.t.Helper()
	return w.text(`SELECT user_id::text FROM users WHERE email = $1`, email)
}

func (w *stepUpWorld) leo() string {
	w.t.Helper()
	return w.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
}

// restriction is a pickup restriction of Leo without an end.
func (w *stepUpWorld) restriction() string {
	w.t.Helper()
	return w.text(`INSERT INTO pickup_restrictions (student_id, person_name, reference, valid_period, recorded_at) VALUES ($1::uuid, 'Peter Muster', 'KESB 2026-1', '[2027-01-11,)', $2)
		RETURNING restriction_id::text`, w.leo(), w.clock.Now())
}

func (w *stepUpWorld) exit(email, state string) {
	w.t.Helper()
	w.exec(`INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version)
		VALUES ($1::uuid, '2027-01-29', $2::text, $3::timestamptz, CASE WHEN $2::text = 'PLANNED' THEN NULL ELSE $3::timestamptz END, 1)`, w.user(email), state, w.clock.Now())
}

// as is a call of a member of staff whose second factor is of that long ago.
func (w *stepUpWorld) as(email string, ago time.Duration) context.Context {
	w.t.Helper()
	id, now := w.user(email), w.clock.Now()
	var roles int32
	if err := w.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		w.t.Fatal(err)
	}
	w.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, now.Add(-ago))
	sid := w.text(`
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '15 minutes', sha256(gen_random_uuid()::text::bytea),
		        $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $3, $2, $3) RETURNING session_id::text`, id, now, now.Add(-ago))
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: sid, Roles: authz.Role(roles)})
}
