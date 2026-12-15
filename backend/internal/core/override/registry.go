// Package override is the request to the owner of a soft rule (ADR-23, REQ-CUST-GOV-021; slice 2D.4, UJ-15.E2,
// UJ-16.S24, UJ-17.S45, S46, E21). A command that someone may not override herself is stored in override_requests
// and goes to the owner of the rule, who approves it (the stored command runs again with her reason, in the same
// transaction) or declines it; the school admin decides every request. Core knows no command: a feature registers
// the kinds of request it owns (ADR-24), with who owns the rule, what the request changes and how it is replayed.
package override

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The longest reason of a request and of a decision (DATA-MODEL, override_requests).
const MaxReason = 500

// The states of a request.
const (
	Pending  = "PENDING"
	Approved = "APPROVED"
	Declined = "DECLINED"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Request is a stored request as a kind sees it.
type Request struct {
	ID      string
	Kind    string
	Payload []byte
	// Warnings are the soft rules the command ran into.
	Warnings []string
	Status   string
	// StudentID is the student whose rule it is; TargetID the record the request names (the offering), "" for none.
	StudentID, TargetID string
	RequestedBy         string
	// Also are the further people who asked for the same while it was open.
	Also        []string
	RequestedAt time.Time
	Reason      string
}

// Detail is what a request changes, for the list.
type Detail struct {
	// Subject is the title of the record the request names.
	Subject string
	// Before and After count what the request changes (the confirmed participants of an offering).
	Before, After int32
}

// Kind is one command a feature stores as a request and replays when it is approved.
type Kind struct {
	// Name is "<feature>.<command>", stored with the request.
	Name string
	// Owner is who owns the rule: the role the list names.
	Owner corev1.OwnerRole
	// Owners returns the accounts that own the rule now, read when the list is read (a coach move takes the request
	// along); the school admin always decides, whether she is among them or not.
	Owners func(ctx context.Context, db Querier, now time.Time, r Request) ([]string, error)
	// Describe reads what the request changes.
	Describe func(ctx context.Context, db Querier, now time.Time, r Request) (Detail, error)
	// Lock takes the locks the command itself takes before it touches the request (the student's plan), in the same order, so
	// that a decision and a second person who asks for the same wait for each other instead of deadlocking. Optional; it
	// runs before the request is locked.
	Lock func(ctx context.Context, tx pgx.Tx, now time.Time, r Request) error
	// Replay runs the stored command as the decider with her reason, in the decision's transaction. An error stops
	// the decision: nothing changes and the request stays open. The notices of the command leave out `skip`, the
	// people who asked (the requester and those who asked for the same), who get the notice of the decision instead.
	Replay func(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r Request, reason string, skip []string) error
	// Settled runs in the transaction of every decision, approved or declined, after the request is settled: the feature tells the
	// live views of the people concerned that the request is no more (a student's page that shows *Anfrage gesendet*). Optional.
	// RequestedSelf is the notice kind of a request that the student made herself (her own account asks), "" to use Requested.
	RequestedSelf string
	Settled       func(ctx context.Context, tx pgx.Tx, now time.Time, r Request) error
	// Requested and Decided are the kinds of the notices: the owners are told of a new request (Params.Before the
	// student's name, After the title, Message the requester), the requester of the decision (Params.Before "approved"
	// or "declined", After the title, Message the decider, Subject the reason). The feature registers their renderers.
	Requested, Decided string
}

// Registry holds the kinds the enabled features registered, once at start, read-only afterwards. A nil Registry
// and the zero value know no kind.
type Registry struct {
	kinds map[string]Kind
	// log is where a request that cannot be read is reported; set by NewService.
	log *slog.Logger
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{kinds: map[string]Kind{}} }

// Register adds a kind; a second one of the same name replaces the first.
func (r *Registry) Register(k Kind) { r.kinds[k.Name] = k }

func (r *Registry) kind(name string) (Kind, bool) {
	if r == nil {
		return Kind{}, false
	}
	k, ok := r.kinds[name]
	return k, ok
}

// New is a request a command stores.
type New struct {
	Kind      string
	Payload   []byte
	Warnings  []string
	StudentID string
	TargetID  string
	// Requester is the account that asks; Reason her reason ("" for none).
	Requester string
	Reason    string
}

// EventType is the type of the live event of a request made or decided.
var EventType = string((&corev1.OverrideRequestsChanged{}).ProtoReflect().Descriptor().FullName())

// Pending finds the open request of a kind about a student and a record: the same ask is not stored twice.
func (r *Registry) Pending(ctx context.Context, db Querier, kind, student, target string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT request_id::text FROM override_requests
		WHERE status = 'PENDING' AND kind = $1 AND student_id IS NOT DISTINCT FROM NULLIF($2, '')::uuid AND target_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		ORDER BY requested_at LIMIT 1`, kind, student, target).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// Ask stores a request unless the same one is open already (the same kind about the same student and record): it returns the
// request's ID and whether this call made it. The commands of a feature use it, so that asking twice is one request.
func (r *Registry) Ask(ctx context.Context, tx pgx.Tx, now time.Time, n New) (id string, created bool, err error) {
	if id, err = r.Pending(ctx, tx, n.Kind, n.StudentID, n.TargetID); err != nil || id != "" {
		if err == nil {
			// Another person asks for the same: she is recorded and gets the decision as well.
			_, err = tx.Exec(ctx, `
				UPDATE override_requests SET also_requested_by = array_append(also_requested_by, $2::uuid)
				WHERE request_id = $1::uuid AND requested_by <> $2::uuid AND NOT ($2::uuid = ANY(also_requested_by))`, id, n.Requester)
		}
		return id, false, err
	}
	id, err = r.Create(ctx, tx, now, n)
	return id, err == nil, err
}

// Create stores a request in the command's transaction, tells its owners (a notice each, the to-do lists and the
// office live) and returns its ID. The requester is never told of her own request.
func (r *Registry) Create(ctx context.Context, tx pgx.Tx, now time.Time, n New) (string, error) {
	k, ok := r.kind(n.Kind)
	if !ok {
		return "", fmt.Errorf("override: no kind %q is registered", n.Kind)
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO override_requests (kind, payload, warnings, student_id, target_id, requested_by, requested_at, request_reason)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6::uuid, $7, NULLIF($8, ''))
		RETURNING request_id::text`, n.Kind, n.Payload, append([]string{}, n.Warnings...), n.StudentID, n.TargetID, n.Requester, now, n.Reason).Scan(&id); err != nil {
		return "", err
	}
	req := Request{ID: id, Kind: n.Kind, Payload: n.Payload, Warnings: n.Warnings, Status: Pending, StudentID: n.StudentID, TargetID: n.TargetID,
		RequestedBy: n.Requester, RequestedAt: now, Reason: n.Reason}
	owners, err := k.Owners(ctx, tx, now, req)
	if err != nil {
		return "", err
	}
	if k.Requested != "" {
		var student, who string
		var own bool
		if n.StudentID != "" {
			if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name, user_id IS NOT DISTINCT FROM $2::uuid FROM students WHERE student_id = $1::uuid`,
				n.StudentID, n.Requester).Scan(&student, &own); err != nil {
				return "", err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, n.Requester).Scan(&who); err != nil {
			return "", err
		}
		d, err := k.Describe(ctx, tx, now, req)
		if err != nil {
			return "", err
		}
		kind := k.Requested
		if own && k.RequestedSelf != "" {
			kind = k.RequestedSelf
		}
		if err := tell(ctx, tx, now, n.Requester, kind, n.StudentID, n.TargetID,
			notify.Params{Before: student, After: d.Subject, Message: who, Subject: n.Reason}, owners); err != nil {
			return "", err
		}
	}
	return id, changed(ctx, tx, now, id, append(owners, n.Requester)...)
}

// ReasonSuperseded is the decision text of a request that closed itself because what it asked for happened some other way
// (an offering a teacher asked to cancel was cancelled by the school admin directly); the list shows it in the reader's language.
const ReasonSuperseded = "superseded"

// Supersede settles the open requests of a kind about a record as approved, in the transaction of the change that made them
// pointless, and tells the live lists of everyone concerned. The people who asked are told by that change itself.
//
// `actor` is the school admin who cancelled it, or "" when someone else did (a teacher): the closure then has no decider.
func (r *Registry) Supersede(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, target string) error {
	rows, err := tx.Query(ctx, `
		UPDATE override_requests SET status = $4, decided_by = NULLIF($2, '')::uuid, decided_at = $5, decision_reason = $6, row_version = row_version + 1
		WHERE kind = $1 AND target_id = $3::uuid AND status = 'PENDING'
		RETURNING request_id::text, requested_by::text, also_requested_by::text[]`, kind, actor, target, Approved, now, ReasonSuperseded)
	if err != nil {
		return err
	}
	type closed struct {
		id, by string
		also   []string
	}
	list, err := pgx.CollectRows(rows, func(x pgx.CollectableRow) (c closed, err error) {
		err = x.Scan(&c.id, &c.by, &c.also)
		return c, err
	})
	if err != nil {
		return err
	}
	for _, c := range list {
		if err := changed(ctx, tx, now, c.id, append([]string{c.by, actor}, c.also...)...); err != nil {
			return err
		}
	}
	return nil
}

// changed sends the live event of a request: to the office, the owners and the requester. The payload is the
// request's ID alone, safe for all of them.
func changed(ctx context.Context, tx events.DB, now time.Time, id string, accounts ...string) error {
	payload, err := proto.Marshal(&corev1.OverrideRequestsChanged{RequestId: id})
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, a := range accounts {
		if sc := events.UserScope(a); a != "" && !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: id, RowVersion: 1, Payload: payload})
}

// retryable tells a deadlock or serialization failure PostgreSQL aborted: the transaction runs again.
func retryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001")
}

// retries is how often a decision runs again after an abort.
const retries = 3

func retried(run func() error) error {
	for attempt := 0; ; attempt++ {
		err := run()
		if attempt < retries && retryable(err) {
			continue
		}
		return err
	}
}

// tell writes a notice to the people: about the student when the request names one, else about each person's own account (the
// request concerns a record, such as an offering, and no single student).
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, student, target string, params notify.Params, people []string) error {
	b := notify.NewBatch(actor, now)
	if student != "" {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: target, Params: params}, people...); err != nil {
			return err
		}
	} else {
		for _, person := range people {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: person, RelatedID: target, Params: params}, person); err != nil {
				return err
			}
		}
	}
	return b.Close(ctx, tx)
}
