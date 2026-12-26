// Package papers is the documents that the school keeps of its people (Dokumente; REQ-CUST-GOV-086 to -089; slices 9B.47 and 9B.48): the school says which kinds it needs and
// from whom (kinds.go), of the children or of the team (side.go), a family, a member of the team or the office sends a file, the office checks it (files.go, upload.go), and the list says what is missing (list.go). The files lie in the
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
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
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
	{Table: "staff_document_marks", ID: "user_id", Column: "note_sealed", FieldColumn: "mark_id", Label: "staff_document"},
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
	// refused are the refusals that were written down a moment ago.
	refused refusals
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

// hidden is the answer about a document that is there and that the caller may not read: from outside it is errNoDocument, but the refusal is written down.
type hidden struct{}

func (hidden) Error() string              { return errNoDocument.Error() }
func (hidden) GRPCStatus() *status.Status { return status.Convert(errNoDocument) }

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
	// roles are the functions of a member of the team, sites where she works; none is everywhere.
	roles authz.Role
	sites []string
	// here: she is at the school; from is the first day of a member of the team who only comes; since is the day on which she was not there any more, zero for one who is
	// there or comes.
	here        bool
	from, since time.Time
}

func (x person) left() bool   { return !x.since.IsZero() }
func (x person) coming() bool { return !x.from.IsZero() }

// reads says whether she, or her family, can read what stands there now.
func (x person) reads() bool { return !x.left() && !x.coming() }

// school is what the questions of one call are asked of.
type school struct {
	side       *side
	now, today time.Time
	years      years
	kinds      []kind
	people     map[string]person
	here       []people.Pupil
}

// read reads the school for the people of the IDs, nil for everybody who is there, and of the team also for who comes.
func (s *Service) read(ctx context.Context, tx pgx.Tx, now time.Time, sd *side, ids []string) (c school, err error) {
	c = school{side: sd, now: now, today: command.Today(now), people: map[string]person{}}
	if c.years, err = readYears(ctx, tx, c.today); err != nil {
		return c, err
	}
	if c.kinds, err = readKinds(ctx, tx, sd.about, ""); err != nil {
		return c, err
	}
	if sd == team {
		c.people, err = readTeam(ctx, tx, now, ids)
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
	asSelf      = "SELF"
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
	// self: the documents are her own.
	self bool
}

func (st sight) admin() bool { return st.role == asAdmin }

// own: she is her guardian, or the member of the team herself.
func (st sight) own() bool  { return st.role == asGuardian || st.role == asSelf }
func (st sight) desk() bool { return st.admin() || st.role == asSecretary }

// reads: a guardian and the member of the team herself everything that is not internal, the school leadership everything, the others what the kind opens to them. After the person has left, what is
// archived is for the leadership alone.
func (st sight) reads(k kind) bool {
	switch st.role {
	case "":
		return false
	case asGuardian, asSelf:
		return !k.internal
	case asAdmin:
		return true
	case asSecretary:
		return k.office != officeNone && (!st.left || !k.archive)
	}
	return st.coach && k.coachReads || st.team && k.teamReads
}

// any: she is somebody to the person: her own and the school leadership always, the secretariat to a child, everybody else when a kind is open to them.
func (st sight) any(c school) bool {
	return st.own() || st.admin() || st.desk() && c.side == children || slices.ContainsFunc(c.kinds, st.reads)
}

// checks: she files, checks and notes.
func (st sight) checks(k kind) bool {
	return st.admin() || st.role == asSecretary && k.office == officeChecks && st.reads(k)
}

// sights is the one place that says who somebody is to the people of c. Whoever is a guardian of a child, or is kept from her by a pickup restriction, is nothing more
// than that, whatever she is at the school (people.OwnChildren); and only with custody, not for information only, and while the child is not gone. A member of the team
// is to herself no secretary: somebody else checks what she sends. A school admin files her own, which counts at once.
func (s *Service) sights(ctx context.Context, tx pgx.Tx, p session.Principal, c school) (map[string]sight, error) {
	if c.side == team {
		out := map[string]sight{}
		for id, x := range c.people {
			switch {
			case id == p.UserID:
				if p.Roles.Has(authz.RoleSchoolAdmin) {
					out[id] = sight{role: asAdmin, self: true}
				} else if x.here && p.Roles.Staff() {
					out[id] = sight{role: asSelf, self: true}
				}
			case p.Roles.Has(authz.RoleSchoolAdmin):
				out[id] = sight{role: asAdmin, left: x.left()}
			case p.Roles.Has(authz.RoleSecretary):
				out[id] = sight{role: asSecretary, left: x.left()}
			}
		}
		return out, nil
	}
	own, err := people.OwnChildren(ctx, tx, c.today, p.UserID)
	if err != nil {
		return nil, err
	}
	relations, err := people.GuardianRelations(ctx, tx, c.today, p.UserID)
	if err != nil {
		return nil, err
	}
	at, err := dates.TeamOf(ctx, tx, c.today, p.UserID, p.Roles, c.here)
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
			st := sight{role: asTeacher, coach: at.ActsAsCoach(id), team: at.Has(x.ListedStudent)}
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
func (s *Service) of(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, w who) (v view, err error) {
	if v.school, err = s.read(ctx, tx, now, w.side, []string{w.id}); err != nil {
		return v, err
	}
	sights, err := s.sights(ctx, tx, p, v.school)
	if err != nil {
		return v, err
	}
	if v.sight = sights[w.id]; !v.sight.any(v.school) {
		return v, w.denied()
	}
	v.person = v.people[w.id]
	records, err := s.records(ctx, tx, w.side, []string{w.id})
	v.record = records[w.id]
	return v, err
}

// who is the person of the view.
func (v view) who() who { return who{v.side, v.person.ID} }

// document finds a document the caller may read, with its kind; hidden for one that she may not. What lies in the bin or is blocked exists for the school leadership alone.
func (v view) document(id string) (documents.Document, kind, error) {
	i := slices.IndexFunc(v.record.files, func(d documents.Document) bool { return d.ID == id })
	if i < 0 {
		return documents.Document{}, kind{}, errNoDocument
	}
	d := v.record.files[i]
	if k, ok := v.kind(d.KindID); ok && v.sight.reads(k) && (v.sight.admin() || d.RemovedAt.IsZero() && !d.Blocked) {
		return d, k, nil
	}
	return documents.Document{}, kind{}, hidden{}
}

func (c school) kind(id string) (kind, bool) {
	i := slices.IndexFunc(c.kinds, func(k kind) bool { return k.id == id })
	if i < 0 {
		return kind{}, false
	}
	return c.kinds[i], true
}

// fresh asks the staff for the second factor of the last ten minutes; nobody is asked about her own.
func fresh(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight) error {
	if st.own() || st.self {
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
	purposeDenied    = "DENIED"
)

// change runs a command about a person: her row is held, the rights are asked under it, and the second factor after them.
func (s *Service) change(ctx context.Context, key, method string, req owned, out proto.Message, do func(tx pgx.Tx, p session.Principal, v view) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	w, err := whose(req)
	if err != nil {
		return err
	}
	unseen := false
	err = s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if err := w.side.lock(ctx, tx, w.id); err != nil {
			return err
		}
		v, err := s.of(ctx, tx, now, p, w)
		if err != nil {
			return err
		}
		if err := fresh(ctx, tx, now, p, v.sight); err != nil {
			return err
		}
		err = do(tx, p, v)
		unseen = errors.Is(err, hidden{}) // the runner keeps only the status
		return err
	})
	return s.noted(ctx, p, w, purposes[method], err, unseen)
}

// announce tells the open pages of a setting, which everybody's pages follow.
func announce(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return emit(ctx, tx, now, audit.SchoolID, &corev1.DocumentsChanged{}, events.ScopeSchool)
}

// announce tells the open pages of whoever reads the kind that something about somebody's documents changed: the school admins, the secretariat, the guardians with custody
// and the coach of a child, a member of the team herself. It names no kind.
func (v view) announce(ctx context.Context, tx pgx.Tx, k kind) error {
	role := authz.RoleSchoolAdmin
	if (sight{role: asSecretary, left: v.person.left()}).reads(k) {
		role = authz.Office
	}
	told, err := officers(ctx, tx, v.now, v.who(), role)
	if err != nil {
		return err
	}
	if v.person.reads() && !k.internal {
		own, err := v.who().circle(ctx, tx, v.now)
		if err != nil {
			return err
		}
		told = append(told, own...)
	}
	if v.sight.self {
		told = append(told, v.person.ID)
	}
	if coach := v.person.CoachID; coach != "" && k.coachReads {
		told = append(told, coach)
	}
	slices.Sort(told)
	var scopes []string
	for _, id := range slices.Compact(told) {
		scopes = append(scopes, events.UserScope(id))
	}
	if len(scopes) == 0 {
		return nil
	}
	changed := &corev1.DocumentsChanged{StudentId: v.person.ID}
	if v.side == team {
		changed = &corev1.DocumentsChanged{UserId: v.person.ID}
	}
	return emit(ctx, tx, v.now, v.person.ID, changed, scopes...)
}

func emit(ctx context.Context, tx pgx.Tx, now time.Time, entity string, changed *corev1.DocumentsChanged, scopes ...string) error {
	b, err := proto.Marshal(changed)
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entity, Payload: b})
}

// circle are the accounts that hear of the documents of a person as her own: the guardians of a child with custody who may hear of her, never one whom a pickup restriction
// names from today on; or the member of the team herself.
func (w who) circle(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	if w.side == team {
		return []string{w.id}, nil
	}
	today := command.Today(now)
	all, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, w.id)
	return people.UserIDs(people.WithCustody(all)), err
}
