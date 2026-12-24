// Package yearreport is the year report (*Jahresbericht*) of the feature learning (milestone 6B; YEAR-REPORT; REQ-CUST-ACAD-069 to -078,
// REQ-CUST-GOV-046): the templates the school puts together and the report of one child that the team writes. A level that reports in
// chosen sentences, one that reports by subject and one that reports in a single text differ only in their template.
package yearreport

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// Conn is the database: the pool, or the transaction of a caller that runs the services inside it (the demo seed, whose reset is one
// transaction); a transaction nests as a savepoint.
type Conn interface {
	Querier
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Deps are the parts of core the year report asks.
type Deps struct {
	Pool  Conn
	Clock clock.Clock
	Log   *slog.Logger
	// Terms knows when the last epoch of the year begins; nil knows nothing.
	Terms *halfdays.Hooks
	// Blobs holds the PDFs and the logos of finished reports.
	Blobs *blob.Store
	// Exported writes a print into the history of the exports (adapters.RecordExport): how many reports of which filter, by whom.
	Exported func(ctx context.Context, tx pgx.Tx, now time.Time, yearID, label string, reports int, by string) error
	// People tells the followers when the tick of a child changes; nil tells nobody.
	People *people.Hooks
}

// base is what both services share.
type base struct{ Deps }

// Templates implements YearReportTemplateService, Reports YearReportService.
type (
	Templates struct {
		learningv1.UnimplementedYearReportTemplateServiceServer
		base
	}
	Reports struct {
		learningv1.UnimplementedYearReportServiceServer
		base
	}
)

// NewTemplates returns the service of the templates.
func NewTemplates(d Deps) *Templates { return &Templates{base: base{d}} }

// NewReports returns the service of the reports.
func NewReports(d Deps) *Reports { return &Reports{base: base{d}} }

// dayOf is the school's date in Zurich of an instant.
func dayOf(t time.Time) time.Time {
	t = t.In(clock.Zurich)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// iso is a day as a query parameter.
func iso(t time.Time) string { return t.Format(time.DateOnly) }

func dateProto(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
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

func bad(field string) error { return status.Error(codes.InvalidArgument, field) }

var errStale = status.Error(codes.Aborted, "stale")

// tooLong reports whether a text has more characters than it may.
func tooLong(s string, most int) bool { return utf8.RuneCountInString(s) > most }

// done maps an error to the answer: a status error as it is, a text of a template that is wrong to INVALID_ARGUMENT, anything else is
// INTERNAL (logged without detail).
func (s base) done(what string, err error) error {
	var wrong textError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &wrong):
		return bad("text:" + wrong.code)
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.Log, "learning", what, err)
}

// read runs a read in one snapshot; inside the transaction of a caller it reads what that one sees.
func (s base) read(ctx context.Context, do func(tx pgx.Tx, now time.Time) error) error {
	now := s.Clock.Now()
	run := func(tx pgx.Tx) error { return do(tx, now) }
	if pool, ok := s.Pool.(interface {
		BeginTx(ctx context.Context, o pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, run)
	}
	return pgx.BeginFunc(ctx, s.Pool, run)
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer, IDs and versions only, is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer and writes nothing twice.
func (s base) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return bad("idempotency_key")
	}
	now := s.Clock.Now()
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return bad("idempotency_key")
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
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

func stamp(now time.Time) *timestamppb.Timestamp { return timestamppb.New(now) }

// The live events: IDs only. They reach the teachers and the school admin, the office, and the care staff the template names; never a
// family.
var (
	EventReport   = string((&learningv1.YearReportChanged{}).ProtoReflect().Descriptor().FullName())
	EventTemplate = string((&learningv1.YearReportTemplateChanged{}).ProtoReflect().Descriptor().FullName())
)

// readers are the scopes of the people who may have a report of the template open.
func readers(ctx context.Context, db Querier, templateID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text FROM year_report_team WHERE template_id = $1::uuid
		UNION SELECT p.user_id::text FROM year_report_people p JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id)
		      WHERE s.template_id = $1::uuid`, templateID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	scopes := []string{events.ScopeTeachers, events.ScopeOffice}
	for _, id := range ids {
		scopes = append(scopes, events.UserScope(id))
	}
	slices.Sort(scopes)
	return scopes, err
}

// reportChanged tells the open pages that a report changed.
func reportChanged(ctx context.Context, tx pgx.Tx, now time.Time, templateID, studentID, yearID string, version int64) error {
	scopes, err := readers(ctx, tx, templateID)
	if err != nil {
		return err
	}
	payload, err := proto.Marshal(&learningv1.YearReportChanged{StudentId: studentID, AcademicYearId: yearID})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventReport, EntityID: studentID, RowVersion: version, Payload: payload})
}
