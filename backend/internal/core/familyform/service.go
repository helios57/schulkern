// Package familyform is the form of the families (Organisatorisches; REQ-CUST-GOV-074 to -076; slice 9B.18). The school puts it together from blocks for each
// level (settings.go), a guardian with custody corrects what has changed and confirms (form.go), the office takes over each change or declines it
// (changes.go). What a block holds stands where it always stood and is read and written through package childdata; the form keeps only the answers to the
// school's own fields (values.go) and what waits for the office, sealed, because nobody knows what a school asks.
package familyform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Sealed are the sealed columns (`schulkern rotate-keys`): the AAD names the child and the row.
var Sealed = []sealed.Column{
	{Table: "child_field_values", ID: "student_id", Column: "value_sealed", FieldColumn: "field_id", Label: "family_form", Health: true},
	{Table: "family_form_answers", ID: "student_id", Column: "payload_sealed", FieldColumn: "answer_id", Label: "family_form", Health: true},
	{Table: "family_form_changes", ID: "student_id", Column: "payload_sealed", FieldColumn: "change_id", Label: "family_form", Health: true},
	{Table: "family_form_changes", ID: "student_id", Column: "reason_sealed", FieldColumn: "change_id", Label: "family_form", Health: true},
}

// EventType is the type of the live event (payload FamilyFormChanged).
var EventType = string((&corev1.FamilyFormChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements FamilyFormService.
type Service struct {
	corev1.UnimplementedFamilyFormServiceServer
	pool  *pgxpool.Pool
	run   command.Runner
	clock clock.Clock
	keys  *crypto.Keys
	data  *childdata.Directory
	hooks *people.Hooks
}

// NewService returns the service and registers the fields of the school in the directory; wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, data *childdata.Directory, hooks *people.Hooks, wake func()) *Service {
	s := &Service{pool: pool, clock: c, keys: keys, data: data, hooks: hooks, run: command.Runner{Feature: "familyform", Pool: pool, Clock: c, Log: log, Wake: wake}}
	data.AddSource(s.ownFields)
	return s
}

var errDenied = command.Denied("student")

// fresh asks for the second factor of the last ten minutes.
func fresh(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) error {
	err := auth.StepUp(ctx, tx, p.SessionID, now)
	if errors.Is(err, auth.ErrStepUpRequired) {
		return command.Refused(auth.StepUpRequired)
	}
	return err
}

// logged runs a read that keeps in the access log what was seen, so its transaction writes and commits.
func (s *Service) logged(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	return s.run.Done(what, pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, func(tx pgx.Tx) error { return do(tx, s.clock.Now()) })))
}

// canonical is an ID as the database spells it; the sealed values are bound to it.
func canonical(id, field string) (string, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return "", command.Invalid(field)
	}
	return u.String(), nil
}

// custodyOf are the children the account has custody of today, not for information only, and whom no pickup restriction keeps from it.
func custodyOf(ctx context.Context, tx pgx.Tx, now time.Time, user string) (map[string]bool, error) {
	rel, err := people.GuardianRelations(ctx, tx, command.Today(now), user)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, g := range rel.Guardian {
		if g.Custody && !g.InfoOnly && !rel.WhereaboutsWithheld(id) {
			out[id] = true
		}
	}
	return out, nil
}

// family lets a guardian with custody go on, for a child who has not left the school.
func family(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) error {
	if !p.Roles.Has(authz.RoleGuardian) {
		return errDenied
	}
	return custody(ctx, tx, now, p.UserID, student)
}

// custody refuses for a guardian without custody of the child, and for a child who has left the school.
func custody(ctx context.Context, tx pgx.Tx, now time.Time, user, student string) error {
	of, err := custodyOf(ctx, tx, now, user)
	if err != nil {
		return err
	}
	_, left, err := attending.At(ctx, tx, command.Today(now), student)
	if err != nil {
		return err
	}
	if _, gone := left[student]; gone || !of[student] {
		return errDenied
	}
	return nil
}

// filler is who fills in a form: user is the guardian whose form it is, by the account of the office that enters it from paper, "" for herself.
type filler struct {
	p        session.Principal
	user, by string
}

// filler lets a guardian fill in the form of her child, or the office that of a guardian with custody (forUser), with its second factor and never for a child
// of its own.
func (s *Service) filler(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, forUser string) (filler, error) {
	if forUser == "" {
		return filler{p: p, user: p.UserID}, family(ctx, tx, now, p, student)
	}
	user, err := canonical(forUser, "for_user_id")
	if err != nil {
		return filler{}, err
	}
	if err := office(ctx, tx, now, p, student); err != nil {
		return filler{}, err
	}
	if err := fresh(ctx, tx, now, p); err != nil {
		return filler{}, err
	}
	return filler{p: p, user: user, by: p.UserID}, custody(ctx, tx, now, user, student)
}

// office lets the office go on for a child who is there and not one of its own (people.OwnChildren).
func office(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) error {
	own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
	if err != nil {
		return err
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, student).Scan(&there); err != nil {
		return err
	}
	if p.Roles&authz.Office == 0 || own[student] || !there {
		return errDenied
	}
	return nil
}

// payload is what an answer or a change holds; terms are those of the field that she agreed to (childdata.Field.Terms).
type payload struct {
	before, after *corev1.ChildValue
	terms         string
}

// lapsed reports whether the value was meant for other readers than the field has now.
func (p payload) lapsed(f childdata.Field) bool { return p.terms != f.Terms }

// seal keeps both values as one, bound to the child and the row.
func (s *Service) seal(student, id string, p payload) ([]byte, error) {
	return s.sealed(student, id, &corev1.FamilyFormChange{Before: p.before, After: p.after, Seen: p.terms})
}

func (s *Service) sealed(student, id string, m proto.Message) ([]byte, error) {
	plain, err := proto.Marshal(m)
	if err != nil {
		return nil, err
	}
	if s.keys == nil {
		return nil, people.ErrNoFieldKeys
	}
	return s.keys.Seal(plain, crypto.AAD(student, id))
}

func (s *Service) open(student, id string, sealed []byte) (payload, error) {
	both := &corev1.FamilyFormChange{}
	err := s.unseal(student, id, sealed, both)
	return payload{both.Before, both.After, both.Seen}, err
}

func (s *Service) unseal(student, id string, sealed []byte, into proto.Message) error {
	if s.keys == nil {
		return childdata.ErrUnreadable
	}
	plain, err := s.keys.Open(sealed, crypto.AAD(student, id))
	if err != nil || proto.Unmarshal(plain, into) != nil {
		return childdata.ErrUnreadable
	}
	return nil
}

// code is a short code of what somebody saw: another one when any of it is another.
func code(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		sum := sha256.Sum256(p)
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func wire(v *corev1.ChildValue) []byte {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(v) // a message of plain values always marshals
	return b
}

// row is a change that waits.
type row struct {
	id, student, key, asker, askerName, enteredBy string
	at                                            time.Time
	payload
	unreadable, passedOn bool
}

// waiting reads the changes of a child that wait, the oldest first.
func (s *Service) waiting(ctx context.Context, tx pgx.Tx, student string) ([]row, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.change_id::text, c.student_id::text, c.field_key, c.asked_by::text, u.first_name || ' ' || u.last_name, c.asked_at, c.payload_sealed, c.passed_on_at IS NOT NULL,
		       coalesce(e.first_name || ' ' || e.last_name, '')
		FROM family_form_changes c JOIN users u ON u.user_id = c.asked_by LEFT JOIN users e ON e.user_id = c.entered_by WHERE c.state = 'WAITING' AND c.student_id = $1::uuid
		ORDER BY c.asked_at, c.change_id`, student)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) {
		var sealed []byte
		if err := r.Scan(&x.id, &x.student, &x.key, &x.asker, &x.askerName, &x.at, &sealed, &x.passedOn, &x.enteredBy); err != nil {
			return x, err
		}
		x.payload, err = s.open(x.student, x.id, sealed)
		x.unreadable = errors.Is(err, childdata.ErrUnreadable)
		return x, nil
	})
}

// is reports whether the change is about the field, as the reader sees it: of a personal field only her own.
func (x row) is(f childdata.Field, reader string) bool {
	return x.key == f.Key && (!f.Personal || x.asker == reader)
}

// announce tells the open pages of the office and of the guardians with custody that something about the form of the child changed; "" is a setting, which
// everybody's pages follow. It names no field.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	scopes, entity := []string{events.ScopeSchool}, audit.SchoolID
	if student != "" {
		scopes, entity = []string{events.ScopeOffice}, student
		guardians, err := custodians(ctx, tx, now, student)
		if err != nil {
			return err
		}
		for _, g := range guardians {
			scopes = append(scopes, events.UserScope(g.UserID))
		}
	}
	b, err := proto.Marshal(&corev1.FamilyFormChanged{StudentId: student})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entity, Payload: b})
}

// custodians are the guardians with custody who may hear of the child: never one whom a pickup restriction names from today on.
func custodians(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]people.Informed, error) {
	today := command.Today(now)
	all, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, student)
	return people.WithCustody(all), err
}

// closeLeft closes the changes that still wait for a child who has left: nobody works on her data any more, and her family cannot open the form. The values go,
// as with every decision.
func closeLeft(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	var askers []string
	var shared bool
	if err := tx.QueryRow(ctx, `
		WITH c AS (UPDATE family_form_changes SET state = 'CLOSED', payload_sealed = NULL, decided_at = $2 WHERE student_id = $1::uuid AND state = 'WAITING' RETURNING asked_by, owner)
		SELECT coalesce(array_agg(DISTINCT asked_by::text), '{}'), coalesce(bool_or(owner IS NULL), false) FROM c`, student, now).Scan(&askers, &shared); err != nil || len(askers) == 0 {
		return err
	}
	if err := tellClosed(ctx, tx, now, student, askers, shared); err != nil {
		return err
	}
	return announce(ctx, tx, now, student)
}

// Maintain closes what waits for children who have left, and deletes what is over (DATA-MODEL §5): an answer nobody touched for a year, a change a year after its
// decision, and everything about a child a year after she left.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, left, err := attending.At(ctx, tx, command.Today(now))
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(left))
		for id := range left {
			ids = append(ids, id)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT student_id::text FROM family_form_changes WHERE state = 'WAITING' AND student_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		waiting, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		// Whoever comes back is new: her family is asked again (askNew).
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_asks WHERE student_id = ANY($1::uuid[])`, ids); err != nil {
			return err
		}
		gone := []string{}
		for id, l := range left {
			if !l.Since.AddDate(1, 0, 0).After(command.Today(now)) {
				gone = append(gone, id)
			}
		}
		if err := people.LockStudents(ctx, tx, slices.Concat(gone, waiting)); err != nil {
			return err
		}
		slices.Sort(waiting)
		for _, id := range waiting {
			if err := closeLeft(ctx, tx, now, id); err != nil {
				return err
			}
		}
		for _, sql := range []string{
			`DELETE FROM family_form_answers WHERE saved_at < $1 OR student_id = ANY($2::uuid[])`,
			`DELETE FROM family_form_changes WHERE decided_at < $1 OR student_id = ANY($2::uuid[])`,
			`DELETE FROM child_field_values WHERE $1::timestamptz IS NOT NULL AND student_id = ANY($2::uuid[])`,
			`DELETE FROM family_form_confirmations WHERE $1::timestamptz IS NOT NULL AND student_id = ANY($2::uuid[])`,
		} {
			if _, err := tx.Exec(ctx, sql, now.AddDate(-1, 0, 0), gone); err != nil {
				return err
			}
		}
		return nil
	})
}
