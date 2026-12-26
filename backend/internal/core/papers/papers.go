// Package papers is the documents that the school keeps of its people (Dokumente; REQ-CUST-GOV-086 to -089; slice 9B.47): the school says which kinds it needs and
// from whom (kinds.go), a family or the office sends a file, the office checks it (files.go, upload.go), and the list says what is missing (list.go). The files lie in the
// sealed store of package documents. How somebody stands with a kind is computed at every read (state.go) and stored nowhere, and sight.of is the one place that
// says who reads and does what with which kind of whose documents.
package papers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Shelf is where the documents of the school's kinds lie.
const Shelf documents.Shelf = "SCHOOL"

// BinDays is how long a deleted document waits in the bin.
const BinDays = 30

// Sealed are the sealed columns beside those of the store (`schulkern rotate-keys`): the AAD names the person and the note.
var Sealed = []sealed.Column{
	{Table: "student_document_marks", ID: "student_id", Column: "note_sealed", FieldColumn: "mark_id", Label: "student_document", Health: true},
}

// EventType is the type of the live event (payload DocumentsChanged).
var EventType = string((&corev1.DocumentsChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements DocumentService and takes the uploads.
type Service struct {
	corev1.UnimplementedDocumentServiceServer
	pool  *pgxpool.Pool
	run   command.Runner
	clock clock.Clock
	log   *slog.Logger
	keys  *crypto.Keys
	blobs *blob.Store
	data  *childdata.Directory
	// Person says whose session an upload comes with.
	person func(r *http.Request) (session.Principal, bool)
}

// NewService returns the service; data knows the documents that a feature keeps itself, wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, blobs *blob.Store, data *childdata.Directory, wake func()) *Service {
	return &Service{pool: pool, clock: c, log: log, keys: keys, blobs: blobs, data: data, run: command.Runner{Feature: "papers", Pool: pool, Clock: c, Log: log, Wake: wake}}
}

// WithPerson says who sends an upload.
func (s *Service) WithPerson(person func(r *http.Request) (session.Principal, bool)) *Service {
	s.person = person
	return s
}

var (
	errDenied     = command.Denied("student")
	errNoDocument = command.Missing("document")
)

// canonical is an ID as the database spells it; the sealed values are bound to it.
func canonical(id, field string) (string, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return "", command.Invalid(field)
	}
	return u.String(), nil
}

// person is somebody whose documents the school keeps, as the kinds and the rights ask about her.
type person struct {
	people.ListedStudent
	// grade is -1 without one.
	grade int
	// here: she is at the school; since is the day on which she was not any more, zero for one who is there or comes with the next school year.
	here  bool
	since time.Time
}

func (x person) left() bool { return !x.since.IsZero() }

// school is what the questions of one call are asked of.
type school struct {
	now, today time.Time
	years      years
	kinds      []kind
	people     map[string]person
	here       []people.Pupil
}

// read reads the school for the children of the IDs, nil for everybody who is there.
func (s *Service) read(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) (c school, err error) {
	c = school{now: now, today: command.Today(now), people: map[string]person{}}
	if c.years, err = readYears(ctx, tx, c.today); err != nil {
		return c, err
	}
	if c.kinds, err = readKinds(ctx, tx, ""); err != nil {
		return c, err
	}
	var left map[string]attending.Left
	if c.here, left, err = people.WhoIsHere(ctx, tx, c.today); err != nil {
		return c, err
	}
	var on []time.Time
	var who []string
	for _, x := range c.here {
		if ids == nil || slices.Contains(ids, x.ID) {
			c.people[x.ID] = person{ListedStudent: x.ListedStudent, grade: -1, here: true}
			who, on = append(who, x.ID), append(on, x.Day)
		}
	}
	rows, err := tx.Query(ctx, `SELECT e.student_id::text, e.grade FROM unnest($1::uuid[], $2::date[]) AS d (id, day) JOIN student_enrollments e ON e.student_id = d.id AND e.active_period @> d.day`, who, on)
	if err != nil {
		return c, err
	}
	var id string
	var grade int
	if _, err := pgx.ForEachRow(rows, []any{&id, &grade}, func() error {
		x := c.people[id]
		x.grade = grade
		c.people[id] = x
		return nil
	}); err != nil {
		return c, err
	}
	if len(ids) == len(c.people) || ids == nil {
		return c, nil
	}
	rows, err = tx.Query(ctx, `SELECT student_id::text, first_name, last_name FROM students WHERE student_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return c, err
	}
	var x people.ListedStudent
	_, err = pgx.ForEachRow(rows, []any{&x.ID, &x.FirstName, &x.LastName}, func() error {
		if _, known := c.people[x.ID]; !known {
			c.people[x.ID] = person{ListedStudent: x, grade: -1, since: left[x.ID].Since}
		}
		return nil
	})
	return c, err
}

// The roles that the access log names.
const (
	asGuardian  = "GUARDIAN"
	asAdmin     = "SCHOOL_ADMIN"
	asSecretary = "SECRETARY"
	asTeacher   = "TEACHER"
	asCare      = "CARE_STAFF"
)

// sight is what somebody is to a person; the zero sight is nobody. reads, checks and sends are its rights with a kind.
type sight struct {
	role string
	// left: the person has left the school.
	left bool
	// coach: she is the coach or stands in for her; team: she works at the site and level.
	coach, team bool
}

func (st sight) admin() bool    { return st.role == asAdmin }
func (st sight) guardian() bool { return st.role == asGuardian }
func (st sight) desk() bool     { return st.admin() || st.role == asSecretary }

// reads: a guardian everything that is not internal, the school leadership everything, the others what the kind opens to them. After the person has left, what is
// archived is for the leadership alone.
func (st sight) reads(k kind) bool {
	switch st.role {
	case "":
		return false
	case asGuardian:
		return !k.internal
	case asAdmin:
		return true
	case asSecretary:
		return k.office != officeNone && (!st.left || !k.archive)
	}
	return st.coach && k.coachReads || st.team && k.teamReads
}

// any: she is somebody to the person: the office and a guardian always, the coach and the team when a kind is open to them.
func (st sight) any(kinds []kind) bool {
	return st.guardian() || st.desk() || slices.ContainsFunc(kinds, st.reads)
}

// checks: she files, checks and notes.
func (st sight) checks(k kind) bool {
	return st.admin() || st.role == asSecretary && k.office == officeChecks && st.reads(k)
}

// sights is the one place that says who somebody is to the people of c. Whoever is a guardian of a child, or is kept from her by a pickup restriction, is nothing more
// than that, whatever she is at the school (people.OwnChildren); and only with custody, not for information only, and while the child is not gone.
func (s *Service) sights(ctx context.Context, tx pgx.Tx, p session.Principal, c school) (map[string]sight, error) {
	own, err := people.OwnChildren(ctx, tx, c.today, p.UserID)
	if err != nil {
		return nil, err
	}
	relations, err := people.GuardianRelations(ctx, tx, c.today, p.UserID)
	if err != nil {
		return nil, err
	}
	team, err := dates.TeamOf(ctx, tx, c.today, p.UserID, p.Roles, c.here)
	if err != nil {
		return nil, err
	}
	out := map[string]sight{}
	for id, x := range c.people {
		switch {
		case own[id]:
			g := relations.Guardian[id]
			if p.Roles.Has(authz.RoleGuardian) && g.Custody && !g.InfoOnly && !relations.WhereaboutsWithheld(id) && !x.left() {
				out[id] = sight{role: asGuardian}
			}
		case p.Roles.Has(authz.RoleSchoolAdmin):
			out[id] = sight{role: asAdmin, left: x.left()}
		case p.Roles.Has(authz.RoleSecretary):
			out[id] = sight{role: asSecretary, left: x.left()}
		case !x.here:
		case p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0:
			st := sight{role: asTeacher, coach: team.ActsAsCoach(id), team: team.Has(x.ListedStudent)}
			if !p.Roles.Has(authz.RoleTeacher) {
				st.role = asCare
			}
			if st.coach || st.team {
				out[id] = st
			}
		}
	}
	return out, nil
}

// view is what a call works with: the person, who asks, and what stands about her.
type view struct {
	school
	person person
	sight  sight
	record record
}

// of reads one person for the caller; PERMISSION_DENIED for whoever is nobody to her, also for an ID that names nobody.
func (s *Service) of(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, id string) (v view, err error) {
	if v.school, err = s.read(ctx, tx, now, []string{id}); err != nil {
		return v, err
	}
	sights, err := s.sights(ctx, tx, p, v.school)
	if err != nil {
		return v, err
	}
	if v.sight = sights[id]; !v.sight.any(v.kinds) {
		return v, errDenied
	}
	v.person = v.people[id]
	records, err := s.records(ctx, tx, []string{id})
	v.record = records[id]
	return v, err
}

// document finds a document the caller may read, with its kind. What lies in the bin or is blocked exists for the school leadership alone.
func (v view) document(id string) (documents.Document, kind, error) {
	for _, d := range v.record.files {
		if d.ID != id || !v.sight.admin() && (!d.RemovedAt.IsZero() || d.Blocked) {
			continue
		}
		if k, ok := v.kind(d.KindID); ok && v.sight.reads(k) {
			return d, k, nil
		}
	}
	return documents.Document{}, kind{}, errNoDocument
}

func (c school) kind(id string) (kind, bool) {
	i := slices.IndexFunc(c.kinds, func(k kind) bool { return k.id == id })
	if i < 0 {
		return kind{}, false
	}
	return c.kinds[i], true
}

// fresh asks the staff for the second factor of the last ten minutes; a guardian is not asked.
func fresh(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight) error {
	if st.guardian() {
		return nil
	}
	err := auth.StepUp(ctx, tx, p.SessionID, now)
	if errors.Is(err, auth.ErrStepUpRequired) {
		return command.Refused(auth.StepUpRequired)
	}
	return err
}

// What the access log says: the field, and what happened.
const (
	field            = "school_documents"
	purposeSeen      = "SCHOOL_DOCUMENTS"
	purposeOpened    = "DOCUMENT_OPENED"
	purposeSent      = "DOCUMENT_SENT"
	purposeChecked   = "DOCUMENT_CHECKED"
	purposeReturned  = "DOCUMENT_RETURNED"
	purposeRemoved   = "DOCUMENT_REMOVED"
	purposeRestored  = "DOCUMENT_RESTORED"
	purposeCorrected = "DOCUMENT_CORRECTED"
	purposeNoted     = "DOCUMENT_NOTED"
	purposeRetention = "RETENTION"
)

// logs appends an entry to the access log; call it last. reason stands there only for a single case that the leadership corrects.
func logs(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight, student string, action accesslog.Action, purpose, reason string) error {
	_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: student, Fields: []string{field}, Purpose: purpose, Reason: reason})
	return err
}

// change runs a command about a person: her row is held, the rights are asked under it, and the second factor after them.
func (s *Service) change(ctx context.Context, key, method, student string, out proto.Message, do func(tx pgx.Tx, p session.Principal, v view) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	id, err := canonical(student, "student_id")
	if err != nil {
		return err
	}
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
			return err
		}
		v, err := s.of(ctx, tx, now, p, id)
		if err != nil {
			return err
		}
		if err := fresh(ctx, tx, now, p, v.sight); err != nil {
			return err
		}
		return do(tx, p, v)
	})
}

// announce tells the open pages that something about the documents of a child changed: the office, her guardians with custody and her coach. It names no kind. "" is a
// setting, which everybody's pages follow.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, student, coach string) error {
	scopes, entity := []string{events.ScopeSchool}, audit.SchoolID
	if student != "" {
		scopes, entity = []string{events.ScopeOffice}, student
		who, err := custodians(ctx, tx, now, student)
		if err != nil {
			return err
		}
		if coach != "" && !slices.Contains(who, coach) {
			who = append(who, coach)
		}
		for _, id := range who {
			scopes = append(scopes, events.UserScope(id))
		}
	}
	b, err := proto.Marshal(&corev1.DocumentsChanged{StudentId: student})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entity, Payload: b})
}

// custodians are the accounts of the guardians with custody who may hear of the child: never one whom a pickup restriction names from today on.
func custodians(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]string, error) {
	today := command.Today(now)
	all, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, student)
	return people.UserIDs(people.WithCustody(all)), err
}
