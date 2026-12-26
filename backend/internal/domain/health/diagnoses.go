package health

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Diagnoses implements DiagnosisService (slice 9B.17; REQ-CUST-GOV-072): the text about the diagnoses of a child, its documents on a shelf of core
// (package documents), the consent of the guardians that the team of her level reads the text, and the list. sightsOf is the one place that says who
// reads and does what about which child; every call, the upload and the list ask it.
type Diagnoses struct {
	healthv1.UnimplementedDiagnosisServiceServer
	*Service
	// people says who teaches whom; blobs keeps the sealed files; person says whose session an upload comes with.
	people *people.Hooks
	blobs  *blob.Store
	person func(r *http.Request) (session.Principal, bool)
}

// Diagnoses returns the service of the diagnoses; the refusals of all services are counted together.
func (s *Service) Diagnoses(hooks *people.Hooks, blobs *blob.Store, person func(r *http.Request) (session.Principal, bool)) *Diagnoses {
	return &Diagnoses{Service: s, people: hooks, blobs: blobs, person: person}
}

// EventDiagnosis is the type of the live event of a changed text, document or consent.
var EventDiagnosis = string((&healthv1.DiagnosisChanged{}).ProtoReflect().Descriptor().FullName())

// FieldDiagnosis is the name of the text: the AAD of the sealed value (student_id ":" name) and what an entry of the access log says.
const FieldDiagnosis = "diagnosis"

// ShelfDiagnoses is where the documents lie.
const ShelfDiagnoses documents.Shelf = "DIAGNOSES"

// MaxDiagnosis is the longest text, in characters.
const MaxDiagnosis = 2000

// The other names and purposes of the entries of the access log.
const (
	fieldDocuments        = "diagnosis_documents"
	fieldHandedIn         = "diagnosis_documents_handed_in"
	fieldDiagnosisConsent = "diagnosis_consent"
	purposeDiagnosis      = "DIAGNOSIS"
	purposeDiagnoses      = "DIAGNOSIS_LIST"
	purposeSent           = "DOCUMENT_SENT"
	purposeOpened         = "DOCUMENT_OPENED"
	purposeChecked        = "DOCUMENT_CHECKED"
	purposeRemoved        = "DOCUMENT_REMOVED"
)

// sight is what somebody reads and does about the diagnoses of a child; the zero value is nobody. Whoever is somebody reads the text.
type sight struct {
	role string
	// documents: she reads which documents there are, not only how many; open: she opens them.
	documents, open bool
	// change: she writes the text, checks and deletes documents; family: she sends documents, takes back her own and decides about the team.
	change, family bool
}

// pupil is a child as this feature needs her.
type pupil struct {
	people.ListedStudent
	// left is her last day at the school once she has gone (people.WhoIsHere), zero before.
	left time.Time
}

func (x pupil) proto() *healthv1.HealthStudent {
	return &healthv1.HealthStudent{Id: x.ID, FirstName: x.FirstName, LastName: x.LastName, ClassName: x.ClassName}
}

// school is the school at an instant, for the questions of one call.
type school struct {
	here   []people.Pupil
	pupils map[string]pupil
}

// schoolOf reads the children of the IDs, and everybody who is at the school.
func schoolOf(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) (school, error) {
	c := school{pupils: map[string]pupil{}}
	here, left, err := people.WhoIsHere(ctx, tx, duty.DayOf(now))
	if err != nil {
		return c, err
	}
	c.here = here
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name, last_name FROM students WHERE student_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return c, err
	}
	var x people.ListedStudent
	if _, err := pgx.ForEachRow(rows, []any{&x.ID, &x.FirstName, &x.LastName}, func() error {
		c.pupils[x.ID] = pupil{ListedStudent: x, left: left[x.ID].Last}
		return nil
	}); err != nil {
		return c, err
	}
	for _, x := range here {
		if _, asked := c.pupils[x.ID]; asked {
			c.pupils[x.ID] = pupil{ListedStudent: x.ListedStudent}
		}
	}
	return c, nil
}

// place is a site and a level.
type place struct{ site, level string }

// teams says to whose team somebody belongs: that of every site and level where she teaches, coaches, leads a class or stands in for somebody, and
// where the staff plan has her this week (REQ-CUST-GOV-055), which alone ties the care staff to a level.
func (s *Diagnoses) teams(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, c school) (func(pupil) bool, error) {
	if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) == 0 {
		return func(pupil) bool { return false }, nil
	}
	own := map[place]bool{}
	if p.Roles.Has(authz.RoleTeacher) {
		stood, err := s.duty.StandsInFor(ctx, tx, now, p.UserID)
		if err != nil {
			return nil, err
		}
		// Whom she teaches and coaches is asked for the day whose class a child has here.
		hers := map[time.Time]map[string]bool{}
		for _, x := range c.here {
			if hers[x.Day] == nil {
				if hers[x.Day], err = s.taughtOn(ctx, tx, now, x.Day, p.UserID); err != nil {
					return nil, err
				}
			}
			if hers[x.Day][x.ID] || slices.Contains(stood, x.ID) {
				own[place{x.SiteID, x.LevelID}] = true
			}
		}
	}
	planned, err := onsite.PlacesOf(ctx, tx, duty.DayOf(now), p.UserID)
	if err != nil {
		return nil, err
	}
	return func(x pupil) bool {
		return own[place{x.SiteID, x.LevelID}] || slices.ContainsFunc(planned, func(w onsite.PlannedAt) bool {
			return w.SiteID == x.SiteID && (w.LevelID == "" || w.LevelID == x.LevelID)
		})
	}, nil
}

// taughtOn are the children somebody teaches, coaches herself or leads the class of on a day. Whoever stands in for a coach belongs to no team by it: the
// children she stands in for are hers by themselves (sightsOf), the others of their level are not.
func (s *Diagnoses) taughtOn(ctx context.Context, tx pgx.Tx, now, day time.Time, userID string) (map[string]bool, error) {
	relations, err := people.CoachRelationsAt(ctx, tx, day, duty.DayOf(now), userID)
	if err != nil {
		return nil, err
	}
	taught, err := s.people.Teaching(ctx, tx, day, userID, "")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, t := range taught {
		out[t.Student] = true
	}
	coached, err := people.OwnCoachees(ctx, tx, day, userID)
	if err != nil {
		return nil, err
	}
	for _, id := range coached {
		out[id] = true
	}
	for id, is := range relations.ClassMembers {
		out[id] = out[id] || is
	}
	return out, nil
}

// sightsOf decides for every call. Whoever is a guardian of the child, or is kept from her by a restriction, is nothing more than that, whatever she
// is at the school (people.OwnChildren); then the office; then the coach, and her deputy during her days
// (PROFILES §3); then the team of the child's site and level while the guardians agree. After the child has left, the school admin alone is
// somebody, and also she nobody for a child of her own.
func (s *Diagnoses) sightsOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, c school) (map[string]sight, error) {
	out := map[string]sight{}
	own, err := people.OwnChildren(ctx, tx, duty.DayOf(now), p.UserID)
	if err != nil {
		return nil, err
	}
	team, err := s.teams(ctx, tx, now, p, c)
	if err != nil {
		return nil, err
	}
	deputy, err := people.StandsInFor(ctx, tx, duty.DayOf(now), p.UserID)
	if err != nil {
		return nil, err
	}
	agreed := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT student_id::text FROM consents WHERE purpose = $1 AND revoked_at IS NULL`, string(consent.DiagnosisTeam))
	if err != nil {
		return nil, err
	}
	var id string
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { agreed[id] = true; return nil }); err != nil {
		return nil, err
	}
	for id, x := range c.pupils {
		switch left := !x.left.IsZero(); {
		case own[id]:
			if left {
				continue
			}
			role, err := familyOf(ctx, tx, now, p, id)
			if err != nil {
				return nil, err
			}
			if role == asGuardian {
				out[id] = sight{role: asGuardian, documents: true, family: true}
			}
		case p.Roles.Has(authz.RoleSchoolAdmin), p.Roles.Has(authz.RoleSecretary) && !left:
			out[id] = sight{role: officeRole(p), documents: true, open: true, change: true}
		case left:
		case p.Roles.Has(authz.RoleTeacher) && (x.CoachID == p.UserID || deputy.Covers(x.CoachID, id)):
			out[id] = sight{role: asTeacher, documents: true, open: true}
		case agreed[id] && team(x):
			out[id] = sight{role: listed(p)}
		}
	}
	return out, nil
}

// sightOf is sightsOf for one child; errDenied for nobody, also for a child who is not there.
func (s *Diagnoses) sightOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, id string) (sight, pupil, error) {
	c, err := schoolOf(ctx, tx, now, []string{id})
	if err != nil {
		return sight{}, pupil{}, err
	}
	all, err := s.sightsOf(ctx, tx, now, p, c)
	if err != nil {
		return sight{}, pupil{}, err
	}
	if all[id].role == "" {
		return sight{}, pupil{}, errDenied
	}
	return all[id], c.pupils[id], nil
}

// confirmed asks staff for the second factor; a guardian is not asked.
func confirmed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight) error {
	if st.family {
		return nil
	}
	return auth.StepUp(ctx, tx, p.SessionID, now)
}

// diagnosis is what stands about a child.
type diagnosis struct {
	text     importantinfo.Text
	handedIn bool
	version  int64
	at       time.Time
	by       string
}

// readDiagnoses reads the texts of the children, by child.
func (s *Diagnoses) readDiagnoses(ctx context.Context, tx pgx.Tx, ids []string) (map[string]diagnosis, error) {
	rows, err := tx.Query(ctx, `
		SELECT d.student_id::text, d.text_sealed, d.documents_handed_in, d.row_version, d.updated_at, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM student_diagnoses d LEFT JOIN users u ON u.user_id = d.updated_by WHERE d.student_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]diagnosis{}
	var id string
	var sealed []byte
	var x diagnosis
	_, err = pgx.ForEachRow(rows, []any{&id, &sealed, &x.handedIn, &x.version, &x.at, &x.by}, func() error {
		o := s.open(sealed, id, FieldDiagnosis)
		x.text = importantinfo.Text{Value: o.text, Stored: o.stored, Failure: o.failure}
		out[id] = x
		return nil
	})
	return out, err
}

// GetDiagnosis reads what stands about a child. See the contract in diagnoses.proto.
func (s *Diagnoses) GetDiagnosis(ctx context.Context, req *healthv1.GetDiagnosisRequest) (*healthv1.GetDiagnosisResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, ok := canonical(req.GetStudentId())
	if !ok {
		return nil, invalid("student_id")
	}
	now := s.clock.Now()
	out := &healthv1.GetDiagnosisResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		st, child, err := s.sightOf(ctx, tx, now, p, id)
		if err != nil {
			return err
		}
		if err := confirmed(ctx, tx, now, p, st); err != nil {
			return err
		}
		all, err := s.readDiagnoses(ctx, tx, []string{id})
		if err != nil {
			return err
		}
		k, err := consent.Read(ctx, tx, id, consent.DiagnosisTeam)
		if err != nil {
			return err
		}
		files, err := documents.Children.OfEach(ctx, tx, s.keys, ShelfDiagnoses, []string{id})
		if err != nil {
			return err
		}
		d := all[id]
		out.Student, out.LeftOn = child.proto(), lastDay(child)
		out.Text, out.RowVersion, out.ChangedAt, out.ChangedByName, out.DocumentsHandedIn = sealedText(d.text), d.version, stamp(&d.at), d.by, d.handedIn
		out.TeamReads, out.ConsentAt, out.ConsentByName = k.Stands(), stamp(&k.GivenAt), k.GivenBy
		if !k.RevokedAt.IsZero() {
			out.ConsentAt, out.ConsentByName = stamp(&k.RevokedAt), k.RevokedBy
		}
		out.CanChange, out.CanUpload, out.CanAgree, out.DocumentCount = st.change, st.change || st.family, st.family, int32(len(files[id]))
		// Whom a pickup restriction names reads the text and what she sent, but not who else wrote, sent or agreed (authz.OpenToNamed).
		hideOthers := false
		if st.family {
			banned, err := people.RestrictedFor(ctx, tx, people.Days{From: duty.DayOf(now)}, p.UserID)
			if err != nil {
				return err
			}
			if hideOthers = banned[id]; hideOthers {
				out.ChangedByName, out.ConsentByName = "", ""
			}
		}
		if st.documents {
			for _, f := range files[id] {
				out.Documents = append(out.Documents, st.document(f, p.UserID, hideOthers))
			}
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Read, Purpose: purposeDiagnosis}
		if err := importantinfo.Record(ctx, tx, s.log, e, FieldDiagnosis, map[string]importantinfo.Text{id: d.text}); err != nil || !st.documents {
			return err
		}
		return importantinfo.Record(ctx, tx, s.log, e, fieldDocuments, map[string]importantinfo.Text{id: named(files[id])})
	})
	if err = s.refused(ctx, p, id, FieldDiagnosis, err); err != nil {
		return nil, s.done("reading the diagnoses", err)
	}
	return out, nil
}

// named is what the access log hears of the names of the documents: there are some, and one that did not open.
func named(files []documents.Document) importantinfo.Text {
	t := importantinfo.Text{Stored: len(files) > 0}
	for _, f := range files {
		// One that the operator gave up raises no alarm, so any other failure comes first.
		if f.Failure != nil && (t.Failure == nil || errors.Is(t.Failure, crypto.ErrGivenUp)) {
			t.Failure = f.Failure
		}
	}
	return t
}

// document is a document as she may see it: a guardian reads the names of the files she sent herself.
func (st sight) document(f documents.Document, userID string, hideOthers bool) *healthv1.DiagnosisDocument {
	own := f.UploadedByID != "" && f.UploadedByID == userID
	x := &healthv1.DiagnosisDocument{Id: f.ID, ContentType: f.ContentType, Size: f.Size, UploadedAt: stamp(&f.UploadedAt), Own: own, CheckedAt: stamp(&f.CheckedAt),
		CanOpen: st.open && f.Failure == nil, CanDelete: st.change || st.takesBack(f, userID), Unreadable: f.Failure != nil}
	if own || st.open {
		x.Name = f.Name
	}
	if own || !hideOthers {
		x.UploadedByName = f.UploadedBy
	}
	return x
}

// takesBack: a guardian deletes what she sent until the office has checked it.
func (st sight) takesBack(f documents.Document, userID string) bool {
	return st.family && f.ByFamily && f.UploadedByID == userID && f.Waiting()
}

// keepDiagnosis runs a change about a child once per key: the rights, for staff the second factor, then the child's row and the rights again.
func (s *Diagnoses) keepDiagnosis(ctx context.Context, key, method, student string, out proto.Message, may func(sight) bool,
	do func(tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil) error) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	id, ok := canonical(student)
	if !ok {
		return invalid("student_id")
	}
	rights := func(tx pgx.Tx, now time.Time) (sight, pupil, error) {
		st, child, err := s.sightOf(ctx, tx, now, p, id)
		if err == nil && !may(st) {
			err = errDenied
		}
		return st, child, err
	}
	err = s.command(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		st, _, err := rights(tx, now)
		if err != nil {
			return err
		}
		return confirmed(ctx, tx, now, p, st)
	}, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
			return err
		}
		// Under the lock: a restriction, a change of her rights or the child's last day may have come first.
		st, child, err := rights(tx, now)
		if err != nil {
			return err
		}
		return do(tx, now, p, st, child)
	})
	return s.done(method, s.refused(ctx, p, id, FieldDiagnosis, err))
}

// SaveDiagnosis changes the text and whether the documents have been handed in. See the contract in diagnoses.proto.
func (s *Diagnoses) SaveDiagnosis(ctx context.Context, req *healthv1.SaveDiagnosisRequest) (*healthv1.SaveDiagnosisResponse, error) {
	text := strings.TrimSpace(strings.ReplaceAll(req.GetText(), "\r\n", "\n"))
	if utf8.RuneCountInString(text) > MaxDiagnosis {
		return nil, invalid("text")
	}
	out := &healthv1.SaveDiagnosisResponse{}
	return out, s.keepDiagnosis(ctx, req.GetIdempotencyKey(), "SaveDiagnosis", req.GetStudentId(), out, func(st sight) bool { return st.change },
		func(tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil) error {
			return s.saveDiagnosis(ctx, tx, now, p, st, child, req.GetRowVersion(), text, req.GetDocumentsHandedIn(), out)
		})
}

// saveDiagnosis changes the text and whether the documents have been handed in over the version somebody saw. The caller holds the child's row.
func (s *Diagnoses) saveDiagnosis(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil, version int64, text string, handedIn bool,
	out *healthv1.SaveDiagnosisResponse) error {
	all, err := s.readDiagnoses(ctx, tx, []string{child.ID})
	if err != nil {
		return err
	}
	was := all[child.ID]
	if was.version != version {
		return status.Error(codes.Aborted, "stale")
	}
	if was.text.Unreadable() {
		return status.Error(codes.FailedPrecondition, "unreadable")
	}
	out.RowVersion, out.TextChanged = was.version, was.text.Failure != nil || was.text.Value != text
	var fields []string
	if out.TextChanged {
		fields = append(fields, FieldDiagnosis)
	}
	if was.handedIn != handedIn {
		fields = append(fields, fieldHandedIn)
	}
	if len(fields) == 0 {
		return nil
	}
	if out.RowVersion, err = s.writeDiagnosis(ctx, tx, now, child.ID, p.UserID, text, handedIn); err != nil {
		return err
	}
	// Of a child who has left no guardian reads anything here any more.
	if out.TextChanged && child.left.IsZero() {
		if out.GuardiansTold, err = tellCustodians(ctx, tx, now, p.UserID, child.ID); err != nil {
			return err
		}
	}
	if err := diagnosisChanged(ctx, tx, now, child); err != nil {
		return err
	}
	action := accesslog.Update
	switch {
	case out.TextChanged && text == "":
		action = accesslog.Delete
	case out.TextChanged && !was.text.Stored:
		action = accesslog.Create
	}
	_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: child.ID, Fields: fields, Purpose: purposeDiagnosis})
	return err
}

// tellCustodians tells the guardians with custody that something about the child changed and says whether one of them reads it now: an account that
// never signed in holds the notice for later.
func tellCustodians(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID string) (reads bool, err error) {
	custodians, err := people.CustodiansOf(ctx, tx, duty.DayOf(now), studentID)
	if err != nil {
		return false, err
	}
	var guardians []string
	for _, c := range custodians {
		guardians = append(guardians, c.UserID)
	}
	told, err := tellImportant(ctx, tx, now, actor, studentID, KindDiagnosisChanged, guardians...)
	if err != nil {
		return false, err
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE')`, told).Scan(&reads)
	return reads, err
}

// writeDiagnosis writes the row of a child and returns its version.
func (s *Service) writeDiagnosis(ctx context.Context, tx pgx.Tx, now time.Time, studentID, userID, text string, handedIn bool) (version int64, err error) {
	sealed, err := s.seal(studentID, FieldDiagnosis, text)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO student_diagnoses (student_id, text_sealed, documents_handed_in, updated_by, updated_at) VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, $5)
		ON CONFLICT (student_id) DO UPDATE SET text_sealed = EXCLUDED.text_sealed, documents_handed_in = EXCLUDED.documents_handed_in,
			updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at, row_version = student_diagnoses.row_version + 1 RETURNING row_version`,
		studentID, sealed, handedIn, userID, now).Scan(&version)
	return version, err
}

// SetDiagnosisConsent keeps whether the team of the level reads the text. See the contract in diagnoses.proto.
func (s *Diagnoses) SetDiagnosisConsent(ctx context.Context, req *healthv1.SetDiagnosisConsentRequest) (*healthv1.SetDiagnosisConsentResponse, error) {
	out := &healthv1.SetDiagnosisConsentResponse{}
	return out, s.keepDiagnosis(ctx, req.GetIdempotencyKey(), "SetDiagnosisConsent", req.GetStudentId(), out, func(st sight) bool { return st.family },
		func(tx pgx.Tx, now time.Time, p session.Principal, st sight, child pupil) error {
			action, set := accesslog.Create, consent.Give
			if !req.GetAgree() {
				action, set = accesslog.Delete, consent.Revoke
			}
			err := set(ctx, tx, now, child.ID, consent.DiagnosisTeam, p.UserID)
			if errors.Is(err, consent.ErrGiven) || errors.Is(err, consent.ErrNotGiven) {
				return nil // it holds already
			}
			if err != nil {
				return err
			}
			if err := diagnosisChanged(ctx, tx, now, child); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: child.ID, Fields: []string{fieldDiagnosisConsent}, Purpose: purposeConsent})
			return err
		})
}

// diagnosisChanged tells the open pages: who of the office reads about the child (officeFor), the coach and the guardians with custody read which child it is
// about, the team only that something changed, because a name alone would tell that there is a diagnosis. After her last day only the school admins hear.
func diagnosisChanged(ctx context.Context, tx pgx.Tx, now time.Time, child pupil) error {
	send := func(id, entity string, scopes ...string) error {
		payload, err := proto.Marshal(&healthv1.DiagnosisChanged{StudentId: id})
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventDiagnosis, EntityID: entity, Payload: payload})
	}
	if err := send("", audit.SchoolID, events.ScopeTeachers, events.ScopeCare); err != nil {
		return err
	}
	roles := authz.Office
	if !child.left.IsZero() {
		roles = authz.RoleSchoolAdmin
	}
	who, err := officeFor(ctx, tx, now, child.ID, roles)
	if err != nil {
		return err
	}
	if child.left.IsZero() {
		today := duty.DayOf(now)
		guardians, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, child.ID)
		if err != nil {
			return err
		}
		for _, g := range people.WithCustody(guardians) {
			who = append(who, g.UserID)
		}
		coach, err := notKept(ctx, tx, now, child.ID, []string{child.CoachID})
		if err != nil {
			return err
		}
		who = append(who, coach...)
	}
	var scopes []string
	for _, id := range who {
		if scope := events.UserScope(id); !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	return send(child.ID, child.ID, scopes...)
}
