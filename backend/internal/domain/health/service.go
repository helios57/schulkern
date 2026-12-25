package health

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// The names of the fields: the AAD of a sealed value (student_id ":" name) and what an entry of the access log says.
const (
	FieldHint = "emergency_hint"
	FieldNote = "parents_note"

	fieldAllergies = "allergies"
	fieldConsent   = "consent"
	fieldFlag      = "safety_flag"
	fieldCard      = "emergency_card"
	fieldProfile   = "health_profile"
)

// The purposes of the entries (HealthAccess.purpose).
const (
	purposeProfile   = "PROFILE"
	purposeConsent   = "CONSENT"
	purposeRevoked   = "CONSENT_REVOKED"
	purposeVital     = "VITAL_INTEREST"
	purposeForFamily = "CONSENT_REVOKED_FOR"
	purposeTalk      = "TALK_WITH_PARENTS"
	purposeNew       = "NEW_CONSENT"
	purposeCard      = "EMERGENCY_CARD"
	purposeNote      = "PARENTS_NOTE"
	purposeSingle    = "SINGLE_CASE"
	purposeEmergency = "EMERGENCY"
	purposeNoRight   = "NO_RIGHT"
	// purposeNoRightAgain is the entry of the same refusals within a minute; its reason is how many there were.
	purposeNoRightAgain = "NO_RIGHT_AGAIN"
	purposeRetention    = "RETENTION"
)

// The roles of the entries.
const (
	asGuardian = "GUARDIAN"
	asStudent  = "STUDENT_OS"
	asTeacher  = "TEACHER"
	asAdmin    = "SCHOOL_ADMIN"
)

// The longest texts.
const (
	MaxHint   = 300
	MaxNote   = 1000
	MaxReason = 200
)

// EventChanged is the type of the live event of changed health data.
var EventChanged = string((&healthv1.HealthChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements HealthService.
type Service struct {
	healthv1.UnimplementedHealthServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	keys  *crypto.Keys
	duty  *duty.Hooks
	// denials counts the refusals that come again within a minute; the log of the DPO writes what it counted.
	denials *refusals
}

// NewService returns the service. hooks may be nil: nobody is absent, nobody stands in for anyone.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *duty.Hooks) *Service {
	if keys == nil {
		keys = &crypto.Keys{}
	}
	return &Service{pool: pool, clock: c, log: log, keys: keys, duty: hooks, denials: newRefusals()}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

var errDenied = status.Error(codes.PermissionDenied, "student")

func invalid(field string) error { return status.Error(codes.InvalidArgument, field) }

// done maps an error to the answer: a status error as it is, anything else is INTERNAL (logged without detail).
func (s *Service) done(what string, err error) error { return done(s.log, what, err) }

func done(log *slog.Logger, what string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, auth.ErrStepUpRequired) {
		return status.Error(codes.FailedPrecondition, auth.StepUpRequired)
	}
	if errors.Is(err, auth.ErrNoSession) {
		return status.Error(codes.Unauthenticated, "no session")
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(log, "health", what, err)
}

// access runs the read of health data in a transaction that commits with its entry of the access log: no entry, no answer. Everything about the
// student is read in one statement (load), so the transaction needs no lock but the end of the chain, which it takes last: a card opens
// also while an import holds the student's row.
func (s *Service) access(ctx context.Context, do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, do))
}

// logTimeout limits the entry of a refusal.
const logTimeout = 5 * time.Second

// refuse logs a refused access and returns the answer. An ID that is no student gets the same answer without an entry: there is nobody the log could
// name. The same person asking for the same field of the same child again within a minute is counted, not written (refusals.go), and one refusal is
// written at a time, so whoever hammers at a closed door never queues up at the end of the chain, where *Notfall* needs to pass.
func (s *Service) refuse(ctx context.Context, p session.Principal, studentID, field string, answer error) error {
	now := s.clock.Now()
	if id, err := uuid.Parse(studentID); err == nil {
		studentID = id.String() // an ID has many spellings, a child is counted once
	}
	r := refusal{user: p.UserID, role: strings.Join(p.Roles.Names(), "|"), student: studentID, field: field}
	if s.denials.again(r, now) {
		return answer
	}
	// The entry does not depend on the caller: hanging up at once leaves the refusal in the log all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logTimeout)
	defer cancel()
	known, err := false, s.denials.write(ctx, s.pool, now)
	if err == nil {
		known, err = s.denials.first(ctx, s.pool, r, now)
	}
	if err != nil {
		s.denials.forget(r)
		return s.done("logging a refusal", err)
	}
	if !known {
		s.denials.forget(r)
	}
	return answer
}

// Denied logs a call that authz refused before the service saw it (feature.Registrar.OnDenied): the secretary or finance asking for a health
// profile (UJ-06.E20). Only calls that name a student are accesses to her data.
func (s *Service) Denied(ctx context.Context, p session.Principal, fullMethod string, req any) {
	about, ok := req.(interface{ GetStudentId() string })
	if !ok || !isUUID(about.GetStudentId()) {
		return
	}
	field := fieldProfile
	switch fullMethod[strings.LastIndex(fullMethod, "/")+1:] {
	case "OpenEmergencyCard", "OpenEmergencyCardInEmergency":
		field = fieldCard
	case "ReadParentsNote":
		field = FieldNote
	case "GetImportantInfo", methodSaveInfo, methodReportInfo, methodDecideInfo, methodListConsent:
		field = importantinfo.Field
	case "GetDiagnosis", "SaveDiagnosis", "SetDiagnosisConsent":
		field = FieldDiagnosis
	case "CheckDiagnosisDocument", "DeleteDiagnosisDocument", "OpenDiagnosisDocument":
		field = fieldDocuments
	case "GetHealthSummary":
		return // the allergies are no health tier
	}
	_ = s.refuse(ctx, p, about.GetStudentId(), field, nil)
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4). The stored answer never holds a content: the messages of the feature's
// commands have none. rights runs before the look at the key, so a repeated call of somebody who lost the right is refused too.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, rights func(tx pgx.Tx, now time.Time) error,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return invalid("idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		if err := rights(tx, now); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return invalid("idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
			key, p.UserID, method, response, now)
		return err
	})
}

// familyOf reads in which role the person keeps the student's health data: a guardian with custody today, or the student herself; "" for
// neither. Custody decides about the consent too: consent_authority is the right of the consents to photos and Microsoft 365 (PROFILES §3).
func familyOf(ctx context.Context, db people.Querier, now time.Time, p session.Principal, studentID string) (string, error) {
	var own bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid AND user_id = $2::uuid)`, studentID, p.UserID).Scan(&own); err != nil {
		return "", err
	}
	if own && p.Roles.Has(authz.RoleStudentOS) {
		return asStudent, nil
	}
	if !p.Roles.Has(authz.RoleGuardian) {
		return "", nil
	}
	custodians, err := people.CustodiansOf(ctx, db, duty.DayOf(now), studentID)
	if err != nil {
		return "", err
	}
	for _, c := range custodians {
		if c.UserID == p.UserID {
			return asGuardian, nil
		}
	}
	return "", nil
}

// changed tells the open pages that a student's health data changed: whom it concerns and the office (its persons' page and to-dos). It names the
// student only.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, version int64) error {
	who, err := people.CircleOf(ctx, tx, duty.DayOf(now), studentID)
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, id := range who {
		scopes = append(scopes, events.UserScope(id))
	}
	payload, err := proto.Marshal(&healthv1.HealthChanged{StudentId: studentID})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: studentID, RowVersion: version, Payload: payload})
}

// admins are the active accounts of the school admins.
func admins(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSchoolAdmin), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// opened is a sealed field after opening it.
type opened struct {
	text    string
	stored  bool
	failure error // crypto.ErrOpen, crypto.ErrKeyUnavailable or crypto.ErrGivenUp
}

// givenUp reports whether the operator gave the value up: whoever keeps it enters it anew.
func (o opened) givenUp() bool { return errors.Is(o.failure, crypto.ErrGivenUp) }

func (o opened) proto() *healthv1.SealedText {
	return &healthv1.SealedText{Text: o.text, Unreadable: o.failure != nil, GivenUp: o.givenUp()}
}

func (s *Service) open(sealed []byte, studentID, field string) opened {
	if sealed == nil {
		return opened{}
	}
	plain, err := s.keys.Open(sealed, crypto.AAD(studentID, field))
	if err != nil {
		return opened{stored: true, failure: err}
	}
	return opened{text: string(plain), stored: true}
}

// entry appends what was read of the fields: one entry for those that opened (or for the access itself when none is stored) and one for
// those that did not, with the alarm for the operator and the DPO; of a value she gave up herself the operator hears no more. It is the last statement of the transaction.
func (s *Service) entry(ctx context.Context, tx pgx.Tx, e accesslog.Entry, fields map[string]opened) error {
	var failed []string
	kind, alarm := alerts.KeyUnavailable, false
	for _, name := range []string{FieldHint, FieldNote} {
		o, asked := fields[name]
		switch {
		case !asked || !o.stored:
		case o.failure != nil:
			failed = append(failed, name)
			if o.givenUp() {
				continue
			}
			alarm = true
			if !errors.Is(o.failure, crypto.ErrKeyUnavailable) {
				kind = alerts.AADFailure
			}
		default:
			e.Fields = append(e.Fields, name)
		}
	}
	if len(e.Fields) > 0 {
		if _, err := accesslog.Append(ctx, tx, e); err != nil {
			return err
		}
	}
	if len(failed) == 0 {
		return nil
	}
	e.Action, e.Fields = accesslog.Failed, failed
	no, err := accesslog.Append(ctx, tx, e)
	if err != nil || !alarm {
		return err
	}
	s.log.Error("health: a stored value does not open", "class", string(kind), "entry", no)
	return alerts.Raise(ctx, tx, e.At, alerts.Alarm{Kind: kind, Entry: no})
}

func stamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil || t.IsZero() {
		return nil
	}
	return timestamppb.New(*t)
}

func dateProto(t *time.Time) *commonv1.LocalDate {
	if t == nil {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}
