// Package override is the request to the owner of a soft rule (ADR-23, REQ-CUST-GOV-021; slice 2D.4, UJ-15.E2,
// UJ-16.S24, UJ-17.S45, S46, E21). A command that someone may not override herself is stored in override_requests
// and goes to the owner of the rule, who approves it (the stored command runs again with her reason, in the same
// transaction) or declines it; the school admin decides every request. Core knows no command: a feature registers
// the kinds of request it owns (ADR-24), with who owns the rule, what the request changes and how it is replayed.
package override

import (
	"bytes"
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
	// Lapsed are the warnings of the request that do not hold for whoever reads it while it is open.
	Lapsed []string
	// Facts are what the owner has to know to decide, in the kind's own order; the list alone shows them, never a notice.
	Facts []string
	// Answers are the answers the request changes, as they hold now and as they would be; none for a request without questions.
	Answers []Answer
}

// Answer is the answer to one question of the record; nil is no answer.
type Answer struct {
	Question      string
	Before, After *bool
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
	// Apart: two open requests about the same student and record may ask for different things and are decided one by one (two guardians
	// who disagree). Otherwise an approval answers every other open one about the same thing too: it has happened.
	Apart bool
	// Requested and Decided are the kinds of the notices: the owners are told of a new request (Params.Before the
	// student's name, After the title, Message the requester), the requester of the decision (Params.Before "approved"
	// or "declined", After the title, Message the decider, Subject the reason). The feature registers their renderers.
	Requested, Decided string
	// Silent reports whether an account that asked is not told that it is decided, not even live (a guardian whom a pickup restriction names
	// for the child). Optional.
	Silent func(ctx context.Context, db Querier, now time.Time, r Request, account string) (bool, error)
}

// listeners are the accounts that asked and are told of the decision.
func (k Kind) listeners(ctx context.Context, db Querier, now time.Time, r Request) ([]string, error) {
	asked := append([]string{r.RequestedBy}, r.Also...)
	if k.Silent == nil {
		return asked, nil
	}
	var out []string
	for _, id := range asked {
		silent, err := k.Silent(ctx, db, now, r, id)
		if err != nil {
			return nil, err
		}
		if !silent {
			out = append(out, id)
		}
	}
	return out, nil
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

// opened is an open request while a person joins or leaves it, with the message of everyone who asked.
type opened struct {
	Request
	alsoReasons []string // one for each of Also, "" for none
}

// people are the accounts that asked, the requester first; asks tells whether a person is one of them.
func (o opened) people() []string        { return append([]string{o.RequestedBy}, o.Also...) }
func (o opened) asks(person string) bool { return slices.Contains(o.people(), person) }
func (o opened) messages() []string      { return append([]string{o.Reason}, o.alsoReasons...) }

// open reads and locks the open requests of a kind about a student and a record, the oldest first.
func (r *Registry) open(ctx context.Context, tx pgx.Tx, kind, student, target string) ([]opened, error) {
	rows, err := tx.Query(ctx, `
		SELECT request_id::text, payload, requested_by::text, also_requested_by::text[], coalesce(request_reason, ''), also_reasons, requested_at FROM override_requests
		WHERE status = 'PENDING' AND kind = $1 AND student_id IS NOT DISTINCT FROM NULLIF($2, '')::uuid AND target_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		ORDER BY requested_at, request_id FOR UPDATE`, kind, student, target)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (o opened, err error) {
		o.Request = Request{Kind: kind, Status: Pending, StudentID: student, TargetID: target}
		err = x.Scan(&o.ID, &o.Payload, &o.RequestedBy, &o.Also, &o.Reason, &o.alsoReasons, &o.RequestedAt)
		o.alsoReasons = append(o.alsoReasons, make([]string, max(0, len(o.Also)-len(o.alsoReasons)))...)
		return o, err
	})
}

// write stores who asks and with which message, and tells the live lists. people is never empty.
func (r *Registry) write(ctx context.Context, tx pgx.Tx, now time.Time, k Kind, o opened, people, messages []string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE override_requests SET requested_by = $2::uuid, also_requested_by = $3::uuid[], request_reason = NULLIF($4, ''), also_reasons = $5, row_version = row_version + 1
		WHERE request_id = $1::uuid`, o.ID, people[0], people[1:], messages[0], messages[1:]); err != nil {
		return err
	}
	return r.moved(ctx, tx, now, k, o, people)
}

// moved tells the owners and the people of an open request that it changed or is gone.
func (r *Registry) moved(ctx context.Context, tx pgx.Tx, now time.Time, k Kind, o opened, people []string) error {
	owners, err := k.Owners(ctx, tx, now, o.Request)
	if err != nil {
		return err
	}
	return changed(ctx, tx, now, o.ID, append(append(owners, people...), o.people()...)...)
}

// leave takes a person out of an open request: the others keep it, the last one takes it along.
func (r *Registry) leave(ctx context.Context, tx pgx.Tx, now time.Time, k Kind, o opened, person string) error {
	i := slices.Index(o.people(), person)
	people, messages := slices.Delete(o.people(), i, i+1), slices.Delete(o.messages(), i, i+1)
	if len(people) > 0 {
		return r.write(ctx, tx, now, k, o, people, messages)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM override_requests WHERE request_id = $1::uuid`, o.ID); err != nil {
		return err
	}
	return r.moved(ctx, tx, now, k, o, nil)
}

// Ask stores what a person asks for and returns the ID of her request and whether this call made it. Nothing is dropped:
//   - the same command as an open request about the same student and record joins it: she gets its decision too, and her message stands
//     next to the first one;
//   - another command is a request of its own, so each decision answers the one it belongs to;
//   - whoever has an open request already and asks for something else replaces hers.
//
// The commands of a feature use it, so that asking twice is one request.
func (r *Registry) Ask(ctx context.Context, tx pgx.Tx, now time.Time, n New) (id string, created bool, err error) {
	k, ok := r.kind(n.Kind)
	if !ok {
		return "", false, fmt.Errorf("override: no kind %q is registered", n.Kind)
	}
	list, err := r.open(ctx, tx, n.Kind, n.StudentID, n.TargetID)
	if err != nil {
		return "", false, err
	}
	for _, o := range list {
		if !bytes.Equal(o.Payload, n.Payload) && o.asks(n.Requester) {
			if err := r.leave(ctx, tx, now, k, o, n.Requester); err != nil {
				return "", false, err
			}
		}
	}
	for _, o := range list {
		if !bytes.Equal(o.Payload, n.Payload) {
			continue
		}
		people, messages := o.people(), o.messages()
		i := slices.Index(people, n.Requester)
		switch {
		case i < 0:
			people, messages = append(people, n.Requester), append(messages, n.Reason)
		case n.Reason == "" || messages[i] == n.Reason:
			return o.ID, false, nil
		default:
			messages[i] = n.Reason
		}
		return o.ID, false, r.write(ctx, tx, now, k, o, people, messages)
	}
	id, err = r.Create(ctx, tx, now, n)
	return id, err == nil, err
}

// TakeBack takes the account's own open request back: it is gone from the owners' lists. ok is false when the account has no open request with
// the ID, or when somebody else has asked for the same with it (Ask): then it is not hers alone to take away.
func (r *Registry) TakeBack(ctx context.Context, tx pgx.Tx, now time.Time, id, account string) (ok bool, err error) {
	var x Request
	err = tx.QueryRow(ctx, `
		SELECT request_id::text, kind, payload, coalesce(student_id::text, ''), coalesce(target_id::text, ''), requested_by::text, requested_at
		FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING' AND requested_by = $2::uuid AND also_requested_by = '{}' FOR UPDATE`, id, account).
		Scan(&x.ID, &x.Kind, &x.Payload, &x.StudentID, &x.TargetID, &x.RequestedBy, &x.RequestedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var owners []string
	if k, known := r.kind(x.Kind); known {
		if owners, err = k.Owners(ctx, tx, now, x); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM override_requests WHERE request_id = $1::uuid`, id); err != nil {
		return false, err
	}
	return true, changed(ctx, tx, now, id, append(owners, account)...)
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

// Asked is a person who asked for something about a student.
type Asked struct{ Person, Student string }

// CloseWithout takes the people out of the open requests about a record who may not ask for it any more (a guardian without custody, the
// family of a child who left), as Withdraw does for each: a request nobody is left on is gone. may tells whether a person still may ask
// for a student; the caller tells those it returns.
func (r *Registry) CloseWithout(ctx context.Context, tx pgx.Tx, now time.Time, kind, target string, may func(person, student string) (bool, error)) (out []Asked, err error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT p::text, q.student_id::text FROM override_requests q, unnest(ARRAY[q.requested_by] || q.also_requested_by) p
		WHERE q.status = 'PENDING' AND q.kind = $1 AND q.target_id = $2::uuid AND q.student_id IS NOT NULL ORDER BY 1, 2`, kind, target)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Asked])
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		ok, err := may(x.Person, x.Student)
		if err == nil && !ok {
			_, err = r.Withdraw(ctx, tx, now, kind, x.Student, target, x.Person)
			out = append(out, x)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Askers are the people of the open requests of a kind about a record.
func (r *Registry) Askers(ctx context.Context, tx pgx.Tx, kind, target string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT p::text FROM override_requests q, unnest(ARRAY[q.requested_by] || q.also_requested_by) p
		WHERE q.status = 'PENDING' AND q.kind = $1 AND q.target_id = $2::uuid ORDER BY 1`, kind, target)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Withdraw takes back the open request of a kind about a student and a record for a person who asked for it. When others asked for
// the same, theirs stays open with their messages; otherwise the request is gone. ok is false when she has none open. The owners'
// lists follow live; the caller holds the locks of the command (Kind.Lock).
func (r *Registry) Withdraw(ctx context.Context, tx pgx.Tx, now time.Time, kind, student, target, person string) (ok bool, err error) {
	k, known := r.kind(kind)
	if !known {
		return false, fmt.Errorf("override: no kind %q is registered", kind)
	}
	list, err := r.open(ctx, tx, kind, student, target)
	if err != nil {
		return false, err
	}
	for _, o := range list {
		if o.asks(person) {
			if err := r.leave(ctx, tx, now, k, o, person); err != nil {
				return false, err
			}
			ok = true
		}
	}
	return ok, nil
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
