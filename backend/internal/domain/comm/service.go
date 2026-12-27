package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// Service holds what the services of the feature share: the parts of core.
type Service struct {
	feature.Deps
	permissions *permissions.Service
	// tx is the one transaction everything runs in, for the seed of the demo; nil otherwise.
	tx pgx.Tx
}

// NewService returns the shared part of the feature's services.
func NewService(d feature.Deps) *Service {
	return &Service{Deps: d, permissions: permissions.NewService(d.Pool, d.Clock, d.Log, d.People, d.Wake)}
}

// NewRoundsIn returns the rounds of conferences for a writer that holds a transaction of its own (the seed of the demo).
func NewRoundsIn(tx pgx.Tx, d feature.Deps) RoundService {
	return RoundService{Service: &Service{Deps: d, tx: tx}}
}

// begin runs do in a transaction.
func (s *Service) begin(ctx context.Context, options pgx.TxOptions, do func(tx pgx.Tx) error) error {
	if s.tx != nil {
		return pgx.BeginFunc(ctx, s.tx, do)
	}
	return pgx.BeginTxFunc(ctx, s.Pool, options, do)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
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

// canonical is an ID that was sent, as the database spells it; what is none stays as it is, for the check that refuses it.
func canonical(s string) string {
	if id, err := uuid.Parse(s); err == nil {
		return id.String()
	}
	return s
}

func invalid(field string) error { return status.Error(codes.InvalidArgument, field) }

func refused(why string) error { return status.Error(codes.FailedPrecondition, why) }

func denied(what string) error { return status.Error(codes.PermissionDenied, what) }

func missing(what string) error { return status.Error(codes.NotFound, what) }

// errStale: someone else saved since the form was opened (DATA-MODEL §1.6).
func errStale() error { return status.Error(codes.Aborted, "stale") }

func isAdmin(p session.Principal) bool { return p.Roles.Has(authz.RoleSchoolAdmin) }

func isOffice(p session.Principal) bool { return p.Roles&authz.Office != 0 }

// done maps an error to the answer: a status error as it is, anything else INTERNAL, logged without detail.
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.Log, "comm", what, err)
}

// read runs do on one snapshot as the caller.
func (s *Service) read(ctx context.Context, what string, do func(tx pgx.Tx, p session.Principal, now time.Time) error) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	return s.done(what, s.begin(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return do(tx, p, s.Clock.Now())
	}))
}

// opened runs do as the caller like read, in a transaction that commits: what do opens stands in a log.
func (s *Service) opened(ctx context.Context, what string, do func(tx pgx.Tx, p session.Principal, now time.Time) error) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	return s.done(what, s.begin(ctx, pgx.TxOptions{}, people.Asking(ctx, func(tx pgx.Tx) error { return do(tx, p, s.Clock.Now()) })))
}

// retries is how often a command runs again after PostgreSQL aborted it for a deadlock.
const retries = 3

// action is what a command does in its transaction, or how it reads its answer again for a retry.
type action = func(tx pgx.Tx, p session.Principal, now time.Time) error

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in the change's own transaction, so a
// repeated request gets the first answer. An answer that asks the caller first (errAsk) stores nothing. The job runner looks at once
// after the commit.
func (s *Service) command(ctx context.Context, key, method string, out proto.Message, do action, again ...action) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	if !isUUID(key) {
		return invalid("idempotency_key")
	}
	now := s.Clock.Now()
	for attempt := 0; ; attempt++ {
		proto.Reset(out)
		err = s.once(ctx, p, key, method, out, now, do, again)
		var pg *pgconn.PgError
		if attempt < retries && errors.As(err, &pg) && pg.Code == "40P01" {
			continue
		}
		break
	}
	if errors.Is(err, errAsk) {
		return nil
	}
	if err != nil {
		return s.done(method, err)
	}
	s.WakeJobs()
	// Whoever a pickup restriction names gets the lists of the answer without the child (REQ-CUST-SAFE-012).
	if kept, named := people.Again(ctx); named && len(again) > 0 {
		// Not read-only: an answer that opens a list writes its log (childlists).
		return s.done(method, pgx.BeginTxFunc(kept, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
			for _, read := range again {
				if err := read(tx, p, now); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	return nil
}

func (s *Service) once(ctx context.Context, p session.Principal, key, method string, out proto.Message, now time.Time, do action, again []action) error {
	return s.begin(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return invalid("idempotency_key")
			}
			if err := proto.Unmarshal(stored, out); err != nil {
				return err
			}
			for _, read := range again {
				if err := read(tx, p, now); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, p, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		kept := proto.Clone(out)
		bare(kept.ProtoReflect())
		response, err := proto.Marshal(kept)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// bare leaves in an answer what a retry needs to find the thing again, its IDs, and what says nothing about anybody: numbers, states,
// yes and no. Names, texts and times go; processed_commands holds nothing personal.
func bare(m protoreflect.Message) {
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		name := string(f.Name())
		switch {
		case f.IsList() || f.IsMap():
			m.Clear(f)
		case f.Kind() == protoreflect.MessageKind:
			bare(v.Message())
		case f.Kind() == protoreflect.StringKind && name != "id" && !strings.HasSuffix(name, "_id"):
			m.Clear(f)
		}
		return true
	})
}

// dayOf is the date of an instant in Zurich, as UTC midnight.
func dayOf(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

func iso(d time.Time) string { return d.Format(time.DateOnly) }

func wireDay(d *time.Time) *commonv1.LocalDate {
	if d == nil {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

// parseDay reads a day; ok is false for an unset or impossible one.
func parseDay(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, t.Year() == int(d.GetYear()) && int32(t.Month()) == d.GetMonth() && int32(t.Day()) == d.GetDay() && t.Year() >= 2000 && t.Year() < 2200
}

// isClock reports whether s is a time of day such as "08:30".
func isClock(s string) bool {
	t, err := time.Parse("15:04", s)
	return err == nil && t.Format("15:04") == s
}

// schoolDay is the day whose classes the staff write to: today within a school year. Between two school years, in the summer, that is
// the first day of the year that comes, and before the office has entered it the last day of the last one, so a letter can always be sent.
func schoolDay(ctx context.Context, db querier, today time.Time) (d time.Time, err error) {
	err = db.QueryRow(ctx, `SELECT school_day($1::date)`, iso(today)).Scan(&d)
	return d, err
}

// holidays reports whether today lies between two school years, on whose schoolDay the lists of the coming one hold. Until it begins nobody has
// left: the office enters the new year step by step.
func holidays(ctx context.Context, db querier, today time.Time) (free bool, err error) {
	err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM released_years WHERE period @> $1::date)`, iso(today)).Scan(&free)
	return free, err
}

// kid is a student a person has as a guardian, or herself.
type kid struct {
	// custody: she registers the child for an event, never while a pickup restriction names her.
	custody bool
	// consents: the guardian may answer a consent for her (consent_authority).
	consents bool
	self     bool
	// withheld: a pickup restriction names the guardian, so she learns nothing about where the child is or will be: no event of hers.
	withheld bool
}

// family reads the students whose family the person belongs to today: the children of a guardian, information-only links included,
// and the student herself.
func family(ctx context.Context, db querier, today time.Time, userID string) (map[string]kid, error) {
	out := map[string]kid{}
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, sg.custody AND NOT sg.info_only AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)), sg.consent_authority AND NOT sg.info_only, false, pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date
		UNION ALL SELECT student_id::text, false, false, true, false FROM students WHERE user_id = $1::uuid`, userID, iso(today))
	if err != nil {
		return nil, err
	}
	var id string
	var k kid
	_, err = pgx.ForEachRow(rows, []any{&id, &k.custody, &k.consents, &k.self, &k.withheld}, func() error { out[id] = k; return nil })
	return out, err
}

// looksAfter reads the students a teacher is responsible for on the day: her coachees, those of a coach she stands in for, and the
// students of the classes she teaches as class teacher.
func looksAfter(ctx context.Context, db querier, day time.Time, userID string) (map[string]bool, error) {
	rel, err := people.CoachRelations(ctx, db, day, userID)
	if err != nil {
		return nil, err
	}
	for id := range rel.ClassMembers {
		rel.Coachees[id] = true
	}
	return rel.Coachees, nil
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func column(ctx context.Context, db querier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// announce appends a live event about a record of the feature to the accounts and the further scopes; its payload holds IDs only.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, id string, payload proto.Message, accounts []string, scopes ...string) error {
	b, err := proto.Marshal(payload)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if sc := events.UserScope(a); a != "" && !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: string(payload.ProtoReflect().Descriptor().FullName()), EntityID: id, RowVersion: 1, Payload: b})
}
