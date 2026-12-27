// Package letters writes the letters and confirmations of the school (Briefe und Bestätigungen; REQ-CUST-COMM-031 to -034; slice 9B.49): from a template of the school
// (settings.go) and what the school knows about a child (draft.go, words.go) it makes an A4 letter (paper.go) that is kept as it was written (letters.go) and sent to a household
// or printed. A child who only comes for a trial has a record of its own (trial.go), so she stands in no list of the school.
//
// Who gets a letter about whom is package households; what stands in for a placeholder about a child comes from the directory of her data (package childdata).
package letters

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/households"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Sealed are the sealed columns (`schulkern rotate-keys`): a signature is bound to the person, a letter to itself.
var Sealed = []sealed.Column{
	{Table: "letter_signatures", ID: "user_id", Column: "signature_sealed", Field: "signature", Label: "letter_signature"},
	{Table: "letters", ID: "letter_id", Column: "pdf_sealed", Field: "pdf", Label: "letter"},
}

// EventType is the type of the live event (payload LettersChanged).
var EventType = string((&corev1.LettersChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements LetterService.
type Service struct {
	corev1.UnimplementedLetterServiceServer
	run   command.Runner
	clock clock.Clock
	keys  *crypto.Keys
	data  *childdata.Directory
	mail  notify.Mailer // to the communes; nil while this server sends them nothing
}

var (
	errDenied     = command.Denied("student")
	errKeys       = command.Refused("no_field_keys")
	errUnreadable = command.Refused("unreadable")
)

// changed tells the open pages of the office, and those of the people of the scopes; it names nobody.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, users ...string) error {
	payload, err := proto.Marshal(&corev1.LettersChanged{})
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, id := range users {
		scopes = append(scopes, events.UserScope(id))
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: audit.SchoolID, RowVersion: 1, Payload: payload})
}

// about is whom a letter is about: a child of the school or one who comes for a trial.
type about struct{ student, trial string }

// aboutOf reads the two IDs of a request, of which exactly one is given.
func aboutOf(student, trial string) (about, error) {
	a := about{command.Canonical(student), command.Canonical(trial)}
	if (student == "") == (trial == "") || a == (about{}) {
		return a, command.Invalid("person")
	}
	return a, nil
}

// keeps refuses a letter about a child to somebody of the staff who reads about her only as a guardian, also before she enters the school, and about one whom a pickup
// restriction keeps from her.
func keeps(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a about) error {
	if a.student == "" {
		return nil
	}
	kept, err := people.KeptFromAhead(ctx, tx, command.Today(now), []string{a.student})
	if err == nil && kept[a.student][p.UserID] {
		return errDenied
	}
	return err
}

// logs writes the entry of the audit trail: the template by its name, never the text.
func (a about) logs(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, field, name string) error {
	e := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.LetterChanged, SubjectKind: audit.KindStudent, SubjectID: a.student, Field: field, After: name}
	if a.student == "" {
		e.SubjectKind, e.SubjectID, e.RelatedID = audit.KindSchool, audit.SchoolID, a.trial
	}
	return audit.Append(ctx, tx, now, e)
}

// nameOf is the name of the child; NOT_FOUND for nobody, also for a trial child who is enrolled by now.
func nameOf(ctx context.Context, tx pgx.Tx, a about) (first, last string, err error) {
	what, sql, id := "student", `SELECT first_name, last_name FROM students WHERE student_id = $1::uuid`, a.student
	if a.student == "" {
		what, sql, id = "trial_child", `SELECT first_name, last_name FROM trial_children WHERE trial_child_id = $1::uuid AND student_id IS NULL`, a.trial
	}
	if err = tx.QueryRow(ctx, sql, id).Scan(&first, &last); errors.Is(err, pgx.ErrNoRows) {
		err = command.Missing(what)
	}
	return first, last, err
}

// letter is a row of letters with its recipients.
type letter struct {
	id string
	about
	name, title, addressed string
	dated, written         time.Time
	by                     string
	commune                bool // the letter of a confirmation to a commune
	to                     []recipient
}

type recipient struct {
	guardian, user, name string
	active               bool
	sent                 time.Time
}

// read reads letters by a condition on l, the latest first.
func read(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]*letter, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.letter_id::text, coalesce(l.student_id::text, ''), coalesce(l.trial_child_id::text, ''), l.name, l.title, l.addressed_to, l.dated_on, l.written_at,
		       coalesce(u.first_name || ' ' || u.last_name, ''), l.for_commune
		FROM letters l LEFT JOIN users u ON u.user_id = l.written_by WHERE `+where+` ORDER BY l.written_at DESC, l.letter_id DESC`, args...)
	if err != nil {
		return nil, err
	}
	of := map[string]*letter{}
	var ids []string
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*letter, error) {
		l := &letter{}
		err := r.Scan(&l.id, &l.student, &l.trial, &l.name, &l.title, &l.addressed, &l.dated, &l.written, &l.by, &l.commune)
		of[l.id], ids = l, append(ids, l.id)
		return l, err
	})
	if err != nil || len(all) == 0 {
		return nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT r.letter_id::text, r.guardian_id::text, u.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE', r.sent_at
		FROM letter_recipients r JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id WHERE r.letter_id = ANY($1::uuid[]) ORDER BY u.first_name, u.last_name, r.guardian_id`, ids)
	if err != nil {
		return nil, err
	}
	var id string
	var r recipient
	var sent *time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &r.guardian, &r.user, &r.name, &r.active, &sent}, func() error {
		x := r
		if sent != nil {
			x.sent = *sent
		}
		of[id].to = append(of[id].to, x)
		return nil
	})
	return all, err
}

// one reads and locks a letter; NOT_FOUND "letter".
func one(ctx context.Context, tx pgx.Tx, id string, lock bool) (*letter, error) {
	if id = command.Canonical(id); id == "" {
		return nil, command.Missing("letter")
	}
	if lock {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM letters WHERE letter_id = $1::uuid FOR UPDATE`, id); err != nil {
			return nil, err
		}
	}
	list, err := read(ctx, tx, `l.letter_id = $1::uuid`, id)
	if err == nil && len(list) == 0 {
		err = command.Missing("letter")
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// readers says of the children which accounts may read a letter about each of them now (package households).
func readers(ctx context.Context, tx pgx.Tx, now time.Time, students ...string) (map[string]map[string]bool, error) {
	students = slices.DeleteFunc(students, func(id string) bool { return id == "" }) // a trial child has no guardians
	list, err := households.Of(ctx, tx, command.Today(now), students...)
	out := map[string]map[string]bool{}
	for _, id := range students {
		out[id] = map[string]bool{}
		for _, h := range list {
			for _, g := range h.Guardians {
				if h.Reads(id) {
					out[id][g.UserID] = true
				}
			}
		}
	}
	return out, err
}

// opens reports whether a recipient has the letter in Schulkern.
func (l *letter) opens(user string, may map[string]bool) bool {
	return may[user] && slices.ContainsFunc(l.to, func(r recipient) bool { return r.user == user && !r.sent.IsZero() })
}

// open are the recipients whom SendLetter sends it to.
func (l *letter) open(may map[string]bool) []recipient {
	return slices.DeleteFunc(slices.Clone(l.to), func(r recipient) bool { return !r.sent.IsZero() || !r.active || !may[r.user] })
}

// ListLetters lists the letters of a child for the office.
func (s *Service) ListLetters(ctx context.Context, req *corev1.ListLettersRequest) (*corev1.ListLettersResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	a, err := aboutOf(req.GetStudentId(), req.GetTrialChildId())
	if err != nil {
		return nil, err
	}
	out := &corev1.ListLettersResponse{}
	return out, s.run.Read(ctx, "listing the letters", func(tx pgx.Tx, now time.Time) error {
		if err := keeps(ctx, tx, now, p, a); err != nil {
			return err
		}
		first, last, err := nameOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out.ChildName = first + " " + last
		list, err := read(ctx, tx, `coalesce(l.student_id, l.trial_child_id) = $1::uuid`, cmp.Or(a.student, a.trial))
		if err != nil {
			return err
		}
		may, err := readers(ctx, tx, now, a.student)
		if err != nil {
			return err
		}
		for _, l := range list {
			x := l.proto()
			x.WrittenBy, x.ForCommune, x.MaySend = l.by, l.commune, len(l.open(may[a.student])) > 0
			for _, r := range l.to {
				to := &corev1.LetterRecipient{Name: r.name, ByPost: r.sent.IsZero() && (!r.active || !may[a.student][r.user])}
				if !r.sent.IsZero() {
					to.SentAt = timestamppb.New(r.sent)
				}
				x.Recipients = append(x.Recipients, to)
			}
			out.Letters = append(out.Letters, x)
		}
		return nil
	})
}

func (l *letter) proto() *corev1.Letter {
	return &corev1.Letter{Id: l.id, Name: l.name, Title: l.title, AddressedTo: l.addressed, DatedOn: command.WireDay(l.dated), WrittenAt: timestamppb.New(l.written)}
}

// ListMyLetters lists what was sent to a guardian, about the children she may read about now.
func (s *Service) ListMyLetters(ctx context.Context, _ *corev1.ListMyLettersRequest) (*corev1.ListMyLettersResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListMyLettersResponse{}
	return out, s.run.Read(ctx, "listing the letters of a guardian", func(tx pgx.Tx, now time.Time) error {
		list, err := read(ctx, tx, `l.student_id IS NOT NULL AND EXISTS (SELECT 1 FROM letter_recipients r JOIN guardians g USING (guardian_id)
			WHERE r.letter_id = l.letter_id AND g.user_id = $1::uuid AND r.sent_at IS NOT NULL)`, p.UserID)
		if err != nil || len(list) == 0 {
			return err
		}
		var students []string
		for _, l := range list {
			students = append(students, l.student)
		}
		slices.Sort(students)
		students = slices.Compact(students)
		may, err := readers(ctx, tx, now, students...)
		if err != nil {
			return err
		}
		names := map[string]string{}
		for _, id := range students {
			if names[id], _, err = nameOf(ctx, tx, about{student: id}); err != nil {
				return err
			}
		}
		for _, l := range list {
			if l.opens(p.UserID, may[l.student]) {
				x := l.proto()
				x.ChildName = names[l.student]
				out.Letters = append(out.Letters, x)
			}
		}
		return nil
	})
}

// OpenLetter streams the PDF: to the office, but not about a child of one's own, and to whom it was sent while she may read about the child. For anybody else it is not there.
func (s *Service) OpenLetter(req *corev1.OpenLetterRequest, stream grpc.ServerStreamingServer[corev1.OpenLetterResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	var name string
	var file []byte
	if err := s.run.Read(ctx, "opening a letter", func(tx pgx.Tx, now time.Time) error {
		l, err := one(ctx, tx, req.GetId(), false)
		if err != nil {
			return err
		}
		may := map[string]map[string]bool{}
		if l.student != "" && p.Roles.Has(authz.RoleGuardian) {
			if may, err = readers(ctx, tx, now, l.student); err != nil {
				return err
			}
		}
		if !l.opens(p.UserID, may[l.student]) {
			if p.Roles&authz.Office == 0 {
				return command.Missing("letter")
			}
			if err := keeps(ctx, tx, now, p, l.about); err != nil {
				return err
			}
		}
		var stored []byte
		if err := tx.QueryRow(ctx, `SELECT pdf_sealed FROM letters WHERE letter_id = $1::uuid`, l.id).Scan(&stored); err != nil {
			return err
		}
		if file, err = s.unseal(stored, l.id, "pdf"); err != nil {
			return err
		}
		name = fileName(l.name, l.dated)
		return nil
	}); err != nil {
		return err
	}
	return lists.Pieces(file, func(b []byte) error {
		return stream.Send(&corev1.OpenLetterResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// fileName is the name of a file: the template and the day, without the child.
func fileName(name string, dated time.Time) string {
	return plainName(name) + "-" + command.ISO(dated) + ".pdf"
}

// plainName is a name without what a file cannot have in its own.
func plainName(name string) string {
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(` /\:*?"<>|.`, r) || r < ' ' }), "-")
}

// unseal opens a sealed value; FAILED_PRECONDITION "unreadable" when it does not open now.
func (s *Service) unseal(stored []byte, id, field string) ([]byte, error) {
	if s.keys != nil {
		if plain, err := s.keys.Open(stored, crypto.AAD(id, field)); err == nil {
			return plain, nil
		}
	}
	return nil, errUnreadable
}

// Kept says on the page with the documents of a child how many letters there are for the reader (childdata.Files): the office all of them, a guardian those that were sent to her.
func (s *Service) Kept(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (childdata.Kept, error) {
	k := childdata.Kept{About: "LETTERS"}
	if p.Roles&(authz.Office|authz.RoleGuardian) == 0 {
		return k, nil
	}
	list, err := read(ctx, tx, `l.student_id = $1::uuid`, student)
	if err != nil || len(list) == 0 {
		return k, err
	}
	may, err := readers(ctx, tx, now, student)
	if err != nil {
		return k, err
	}
	kept, err := people.KeptFromAhead(ctx, tx, command.Today(now), []string{student})
	office := p.Roles&authz.Office != 0 && !kept[student][p.UserID]
	for _, l := range list { // the latest first
		if office || l.opens(p.UserID, may[student]) {
			if k.Count++; k.Count == 1 {
				k.Newest = l.dated
			}
		}
	}
	return k, err
}

// SendLetter gives a letter to its recipients who sign in, each once.
func (s *Service) SendLetter(ctx context.Context, req *corev1.SendLetterRequest) (*corev1.SendLetterResponse, error) {
	out := &corev1.SendLetterResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SendLetter", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		l, err := one(ctx, tx, req.GetId(), true)
		if err != nil {
			return err
		}
		if err := keeps(ctx, tx, now, p, l.about); err != nil {
			return err
		}
		if l.student == "" {
			return command.Refused("by_post")
		}
		may, err := readers(ctx, tx, now, l.student)
		if err != nil {
			return err
		}
		n, err := deliver(ctx, tx, now, p, may, l)
		if err == nil && n == 0 {
			err = command.Refused("by_post")
		}
		out.Sent = n
		return err
	})
}

// deliver gives letters to their recipients who sign in and do not have them yet, with one email for each person, and says to how many; the others get them by post.
func deliver(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, may map[string]map[string]bool, list ...*letter) (n int32, err error) {
	batch := notify.NewBatch(p.UserID, now)
	var told []string
	for _, l := range list {
		var guardians, users []string
		for _, r := range l.open(may[l.student]) {
			guardians, users = append(guardians, r.guardian), append(users, r.user)
		}
		if len(guardians) == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE letter_recipients SET sent_at = $3 WHERE letter_id = $1::uuid AND guardian_id = ANY($2::uuid[])`, l.id, guardians, now); err != nil {
			return 0, err
		}
		if err := l.logs(ctx, tx, now, p, "letter_sent", l.name); err != nil {
			return 0, err
		}
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindSent, SubjectKind: notify.SubjectStudent, SubjectID: l.student}, users...); err != nil {
			return 0, err
		}
		n, told = n+int32(len(guardians)), append(told, users...)
	}
	if err := batch.Close(ctx, tx); err != nil {
		return 0, err
	}
	slices.Sort(told)
	return n, changed(ctx, tx, now, slices.Compact(told)...)
}

// RemoveLetter deletes a letter, also for whom it was sent to.
func (s *Service) RemoveLetter(ctx context.Context, req *corev1.RemoveLetterRequest) (*corev1.RemoveLetterResponse, error) {
	out := &corev1.RemoveLetterResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveLetter", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		l, err := one(ctx, tx, req.GetId(), true)
		if err != nil {
			return err
		}
		if err := keeps(ctx, tx, now, p, l.about); err != nil {
			return err
		}
		if l.commune {
			return command.Refused("commune")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM letters WHERE letter_id = $1::uuid`, l.id); err != nil {
			return err
		}
		if err := l.logs(ctx, tx, now, p, "letter_removed", l.name); err != nil {
			return err
		}
		var users []string
		for _, r := range l.to {
			if !r.sent.IsZero() {
				users = append(users, r.user)
			}
		}
		return changed(ctx, tx, now, users...)
	})
}

// change runs a command of the caller.
func (s *Service) change(ctx context.Context, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time, p session.Principal) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error { return do(tx, now, p) })
}
