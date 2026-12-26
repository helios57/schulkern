// Package command runs the RPCs of a feature the way every feature needs it (PROTO-CONTRACTS §4): a read on one snapshot, a change once
// per idempotency key in one transaction, and an error that names no detail of the database.
package command

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB begins the transactions of a runner: the pool, or one transaction in which several commands run together (InTx).
type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error)
}

// InTx runs every command inside one transaction, which the caller commits: a seed that is there as a whole or not at all.
func InTx(tx pgx.Tx) DB { return inTx{tx} }

type inTx struct{ pgx.Tx }

func (t inTx) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) { return t.Begin(ctx) }

// Runner runs the RPCs of one feature.
type Runner struct {
	Feature string
	Pool    DB
	Clock   clock.Clock
	Log     *slog.Logger
	// Wake starts the job runner after a commit that queued the neutral emails of notices; nil for none.
	Wake func()
}

// ErrNothing ends a change that saves nothing because the caller has to confirm first (warnings, ADR-23): the transaction is rolled back,
// the answer goes out as filled, and the key stays free for the repeated call.
var ErrNothing = errors.New("command: nothing to save yet")

// Principal is the signed-in person of the call.
func Principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

// Subject is the person as authz knows her.
func Subject(p session.Principal) authz.Subject {
	return authz.Subject{UserID: p.UserID, Roles: p.Roles}
}

// IsUUID reports whether s is a UUID.
func IsUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// Canonical is an ID as the database spells it, "" for anything that is none: what somebody sends with capital letters is the same ID, also as the key of a map or of a lock.
func Canonical(s string) string {
	id, err := uuid.Parse(s)
	if err != nil {
		return ""
	}
	return id.String()
}

// Invalid, Refused, Denied, Missing and Stale are the answers of PROTO-CONTRACTS §4.
func Invalid(field string) error { return status.Error(codes.InvalidArgument, field) }

// Refused is a hard rule.
func Refused(why string) error { return status.Error(codes.FailedPrecondition, why) }

// Denied is a refusal of authz.
func Denied(what string) error { return status.Error(codes.PermissionDenied, what) }

// Missing is an ID that names nothing.
func Missing(what string) error { return status.Error(codes.NotFound, what) }

// Stale is a form opened before somebody else saved.
func Stale() error { return status.Error(codes.Aborted, "stale") }

// Woken starts the job runner after a commit outside the runner.
func (r *Runner) Woken() {
	if r.Wake != nil {
		r.Wake()
	}
}

// Done maps the error of a transaction outside the runner to the answer.
func (r *Runner) Done(what string, err error) error { return r.done(what, err) }

// done maps an error to the answer: a status error as it is, anything else INTERNAL, logged without detail.
func (r *Runner) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(r.Log, r.Feature, what, err)
}

// Read runs do on one snapshot.
func (r *Runner) Read(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	return r.done(what, pgx.BeginTxFunc(ctx, r.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return do(tx, r.Clock.Now())
	}))
}

// retries is how often a change runs again after PostgreSQL aborted it for a deadlock.
const retries = 3

// Recall is how a change answers a repeated request when its answer holds what must stand in no other table (a reason, a note): Keep is
// what is stored of the answer, IDs and flags alone, and Again builds the answer from the rows as they are now, with what Keep stored in out.
type Recall struct {
	Keep  func() proto.Message
	Again func(tx pgx.Tx, now time.Time) error
}

// Change runs a change once per idempotency key: the answer is stored in the change's own transaction, so a repeated request gets the
// first answer.
func (r *Runner) Change(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error) error {
	return r.ChangeWith(ctx, p, key, method, out, Recall{}, do)
}

// ChangeWith is Change with a Recall.
func (r *Runner) ChangeWith(ctx context.Context, p session.Principal, key, method string, out proto.Message, recall Recall, do func(tx pgx.Tx, now time.Time) error) error {
	if !IsUUID(key) {
		return Invalid("idempotency_key")
	}
	method = r.Feature + "." + method
	var err error
	for range retries {
		proto.Reset(out)
		err = r.once(ctx, p, key, method, out, recall, do)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || (pg.Code != "40P01" && pg.Code != "40001") {
			break
		}
	}
	if errors.Is(err, ErrNothing) {
		return nil
	}
	if err == nil {
		r.Woken()
	}
	return r.done(method, err)
}

func (r *Runner) once(ctx context.Context, p session.Principal, key, method string, out proto.Message, recall Recall, do func(tx pgx.Tx, now time.Time) error) error {
	now := r.Clock.Now()
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return Invalid("idempotency_key")
			}
			if err := proto.Unmarshal(stored, out); err != nil || recall.Again == nil {
				return err
			}
			return recall.Again(tx, now)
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
		answer := out
		if recall.Keep != nil {
			answer = recall.Keep()
		}
		response, err := proto.Marshal(answer)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// Text reads a text of a request: trimmed, at most limit characters.
func Text(field, value string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > limit {
		return "", Invalid(field)
	}
	return value, nil
}

// Name is a Text that must not be empty.
func Name(field, value string, limit int) (string, error) {
	value, err := Text(field, value, limit)
	if err == nil && value == "" {
		err = Invalid(field)
	}
	return value, err
}

// Clock reads a time of day "HH:MM"; "" is none.
func Clock(field, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if t, err := time.Parse("15:04", value); err != nil || t.Format("15:04") != value {
		return "", Invalid(field)
	}
	return value, nil
}

// Today is the date of an instant in Zurich, at midnight UTC like every date read from the database.
func Today(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

// Day reads a date of a request; ok is false for none or one that does not exist.
func Day(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay()) && t.Year() >= 1900 && t.Year() <= 9999
}

// WireDay is the date of an answer; nil for the zero time.
func WireDay(t time.Time) *commonv1.LocalDate {
	if t.IsZero() {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// ISO is a date as SQL and the notices store it.
func ISO(t time.Time) string { return t.Format(time.DateOnly) }

// Weekdays is a set of school weekdays: bit 0 Monday to bit 4 Friday.
type Weekdays int16

// ParseWeekdays reads the weekdays 1 (Monday) to 5 (Friday); ok is false for another number or one named twice.
func ParseWeekdays(list []int32) (w Weekdays, ok bool) {
	for _, d := range list {
		if d < 1 || d > 5 || w.Has(int(d)) {
			return 0, false
		}
		w |= 1 << (d - 1)
	}
	return w, true
}

// Has reports whether the weekday (1 Monday) is in the set.
func (w Weekdays) Has(weekday int) bool {
	return weekday >= 1 && weekday <= 5 && w&(1<<(weekday-1)) != 0
}

// List are the weekdays in order.
func (w Weekdays) List() []int32 {
	var out []int32
	for d := range 5 {
		if w.Has(d + 1) {
			out = append(out, int32(d+1))
		}
	}
	return out
}
