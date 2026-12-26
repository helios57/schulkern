package comm

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The photo consent and the consent forms (slice 8A.8). A decision holds for the text the guardian read, the no of one guardian who may consent is enough and
// holds until she changes it, and everybody concerned is told. The photo consent is one of the permissions of core (core/permissions, migration 0601): what a
// guardian says about it waits for the office, and the child answers too where the school wants it.

// ConsentService implements the service of the same name.
type ConsentService struct {
	commv1.UnimplementedConsentServiceServer
	*Service
}

// The notices of the consents (PROFILES §3, *Changes and who is informed*; Subject the audience or the title of the form, Message a note).
const (
	// KindPhotoConsentOff and KindPhotoConsent stand in lists from before the permissions of core, which tell it themselves now.
	// KindPhotoConsentOff confirms a refused or revoked photo consent to whoever decided it: what is hidden (Before the reach, After "class"
	// when photos in letters to the class still show the child).
	KindPhotoConsentOff = "comm.photo_consent_revoked"
	// KindPhotoConsent tells the other guardians who may consent that one of them decided (Before the name, After "yes" or "no").
	KindPhotoConsent = "comm.photo_consent_decided"
	// KindPhotoAsk asks for a photo consent again, because the school changed what it means.
	KindPhotoAsk = "comm.photo_consent_again"
	// KindFormConsent tells the other guardians that one of them answered a consent form (as KindPhotoConsent).
	KindFormConsent = "comm.form_decided"
	// KindFormAgain asks for an answer again, because the author changed the form (From the deadline).
	KindFormAgain = "comm.form_again"
	// KindFormLate tells the author that a consent does not hold any more after the last day for an answer.
	KindFormLate = "comm.form_withdrawn_late"
	// KindTakedown tells the office to take a photo down outside Schulkern.
	KindTakedown = "comm.photo_takedown"
)

// The reaches of a photo as the tables store them.
const (
	reachClass  = "CLASS"
	reachSchool = "SCHOOL"
	reachPublic = "PUBLIC"
)

var reaches = map[string]commv1.PhotoReach{
	reachClass: commv1.PhotoReach_PHOTO_REACH_CLASS, reachSchool: commv1.PhotoReach_PHOTO_REACH_SCHOOL, reachPublic: commv1.PhotoReach_PHOTO_REACH_PUBLIC,
}

func reachName(r commv1.PhotoReach) string {
	for name, x := range reaches {
		if x == r {
			return name
		}
	}
	return ""
}

// ListConsents lists the consents of the caller's children, or of a student for the office.
func (s ConsentService) ListConsents(ctx context.Context, req *commv1.ListConsentsRequest) (*commv1.ListConsentsResponse, error) {
	out := &commv1.ListConsentsResponse{}
	return out, s.read(ctx, "listing the consents", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		kids, err := family(ctx, tx, dayOf(now), p.UserID)
		if err != nil {
			return err
		}
		ids := keys(kids)
		if one := canonical(req.GetStudentId()); one != "" {
			if !isUUID(one) {
				return invalid("student_id")
			}
			if _, mine := kids[one]; !mine && !isOffice(p) {
				return denied("student")
			}
			ids = []string{one}
		}
		// A student does not read here what her parents decided about her (PROFILES §3).
		ids = slices.DeleteFunc(ids, func(id string) bool { return kids[id].self })
		out.Children, err = consents(ctx, tx, p, now, ids, kids)
		return err
	})
}

// decision is one decision as the pages show it; the note about a paper is the office's alone.
func decision(p session.Principal, user, name string, yes bool, at time.Time, office, note string, holds bool) *commv1.ConsentDecision {
	if !isOffice(p) {
		note = ""
	}
	return &commv1.ConsentDecision{UserId: user, Name: name, Own: user == p.UserID, Agrees: yes, At: timestamppb.New(at), EnteredBy: office, Note: note, Holds: holds}
}

// consents reads the consents of the students, the youngest first: what holds and, for whoever may consent and for the office, who decided
// what.
func consents(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, students []string, kids map[string]kid) ([]*commv1.ChildConsents, error) {
	today := iso(dayOf(now))
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.first_name || ' ' || s.last_name, array_remove(array_agg(g.user_id::text ORDER BY u.last_name, u.first_name), NULL),
		       array_remove(array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name), NULL)
		FROM students s LEFT JOIN student_guardians sg ON sg.student_id = s.student_id AND sg.valid_period @> $2::date
		LEFT JOIN guardians g ON g.guardian_id = sg.guardian_id AND may_consent(g.user_id, s.student_id, $2::date) LEFT JOIN users u ON u.user_id = g.user_id
		WHERE s.student_id = ANY($1::uuid[]) GROUP BY s.student_id, s.first_name, s.last_name, s.birth_date ORDER BY s.birth_date DESC NULLS LAST, s.first_name, s.student_id`, students, today)
	if err != nil {
		return nil, err
	}
	of := map[string]*commv1.ChildConsents{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.ChildConsents, error) {
		x := &commv1.ChildConsents{}
		var ids, names []string
		err := r.Scan(&x.StudentId, &x.FirstName, &x.Name, &ids, &names)
		x.MayChange = kids[x.StudentId].consents
		for i, id := range ids {
			x.Guardians = append(x.Guardians, &commv1.ConsentGuardian{UserId: id, Name: names[i]})
		}
		if !x.MayChange && !isOffice(p) {
			x.Guardians = nil
		}
		of[x.StudentId] = x
		return x, err
	})
	if err != nil {
		return nil, err
	}
	_, left, err := attending.At(ctx, tx, dayOf(now), students...)
	if err != nil {
		return nil, err
	}
	for id := range left {
		if x := of[id]; x != nil {
			x.Left = true
		}
	}
	reads := func(student string) bool { return of[student].MayChange || isOffice(p) }
	if err := photoConsents(ctx, tx, p, today, students, of, reads); err != nil {
		return nil, err
	}
	return list, consentForms(ctx, tx, p, today, students, of, reads)
}

func photoConsents(ctx context.Context, tx pgx.Tx, p session.Principal, today string, students []string, of map[string]*commv1.ChildConsents, reads func(string) bool) error {
	rows, err := tx.Query(ctx, `
		SELECT s::text, a.reach, a.name, a.description, a.text_version, photo_consent(s, a.reach, $2::date)
		FROM unnest($1::uuid[]) s CROSS JOIN photo_audiences a JOIN permission_topics t ON t.reach = a.reach
		WHERE permission_asked(t.topic_id, s, $2::date) AND (a.offered OR photo_consent(s, a.reach, $2::date)) ORDER BY a.position`, students, today)
	if err != nil {
		return err
	}
	var student, reach, name, description string
	var version int32
	var holds *bool
	at := map[string]*commv1.PhotoConsent{}
	if _, err := pgx.ForEachRow(rows, []any{&student, &reach, &name, &description, &version, &holds}, func() error {
		x := &commv1.PhotoConsent{Reach: reaches[reach], Name: name, Description: description, TextVersion: version, State: recorded(holds)}
		at[student+reach] = x
		of[student].Photos = append(of[student].Photos, x)
		return nil
	}); err != nil {
		return err
	}
	if rows, err = tx.Query(ctx, `
		SELECT c.student_id::text, a.reach, c.user_id::text, u.first_name || ' ' || u.last_name, c.choice > 0, c.at, coalesce(o.first_name || ' ' || o.last_name, ''),
		       coalesce(c.note, ''), NOT c.waiting AND (c.choice = 0 OR c.text_version = a.text_version), c.waiting
		FROM (SELECT topic_id, student_id, user_id, choice, text_version, decided_at AS at, entered_by, note, false AS waiting FROM permission_held WHERE student_id = ANY($1::uuid[])
		      UNION ALL SELECT topic_id, student_id, user_id, choice, text_version, asked_at, entered_by, note, true FROM permission_waiting($2::date) WHERE student_id = ANY($1::uuid[])) c
		JOIN permission_topics t USING (topic_id) JOIN photo_audiences a ON a.reach = t.reach JOIN users u ON u.user_id = c.user_id LEFT JOIN users o ON o.user_id = c.entered_by
		WHERE may_consent(c.user_id, c.student_id, $2::date) ORDER BY u.last_name, u.first_name, c.user_id, c.waiting`, students, today); err != nil {
		return err
	}
	var user, who, office, note string
	var yes, current, waiting bool
	var when time.Time
	_, err = pgx.ForEachRow(rows, []any{&student, &reach, &user, &who, &yes, &when, &office, &note, &current, &waiting}, func() error {
		if x := at[student+reach]; x != nil && reads(student) {
			d := decision(p, user, who, yes, when, office, note, current)
			d.Waiting = waiting
			x.Decisions = append(x.Decisions, d)
		}
		return nil
	})
	return err
}

func consentForms(ctx context.Context, tx pgx.Tx, p session.Principal, today string, students []string, of map[string]*commv1.ChildConsents, reads func(string) bool) error {
	rows, err := tx.Query(ctx, `
		SELECT x.student_id::text, a.announcement_id::text, a.title, a.consent_question, coalesce(w.first_name || ' ' || w.last_name, ''), a.answer_until, a.consent_version,
		       form_consent(a.announcement_id, x.student_id, $2::date), a.state = 'CANCELLED'
		FROM announcement_students x JOIN announcements a USING (announcement_id) LEFT JOIN users w ON w.user_id = a.author_user_id
		WHERE x.student_id = ANY($1::uuid[]) AND a.kind = 'CONSENT' AND a.state <> 'DRAFT'
		  AND (x.left_on IS NULL OR EXISTS (SELECT 1 FROM consent_answers c WHERE c.announcement_id = a.announcement_id AND c.student_id = x.student_id))
		ORDER BY a.published_at DESC, a.announcement_id`, students, today)
	if err != nil {
		return err
	}
	var student, id, title, question, author string
	var until time.Time
	var version int32
	var holds *bool
	var off bool
	at := map[string]*commv1.ConsentForm{}
	if _, err := pgx.ForEachRow(rows, []any{&student, &id, &title, &question, &author, &until, &version, &holds, &off}, func() error {
		x := &commv1.ConsentForm{AnnouncementId: id, Title: title, Question: question, AuthorName: author, AnswerUntil: wireDay(&until), Version: version, State: recorded(holds), Cancelled: off}
		at[student+id] = x
		of[student].Forms = append(of[student].Forms, x)
		return nil
	}); err != nil {
		return err
	}
	list, err := answersTo(ctx, tx, p, today, `c.student_id = ANY($1::uuid[])`, students)
	for _, a := range list {
		if x := at[a.student+a.form]; x != nil && reads(a.student) {
			x.Decisions = append(x.Decisions, a.decision)
		}
	}
	return err
}

// answerTo is the answer of one guardian to a form for a child.
type answerTo struct {
	form, student string
	decision      *commv1.ConsentDecision
}

// answersTo reads the answers of the guardians who may still consent; the condition is on c, a consent_answers row, with $1.
func answersTo(ctx context.Context, tx pgx.Tx, p session.Principal, today, where string, arg any) ([]answerTo, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.announcement_id::text, c.student_id::text, c.user_id::text, u.first_name || ' ' || u.last_name, c.agrees, c.answered_at,
		       coalesce(o.first_name || ' ' || o.last_name, ''), coalesce(c.note, ''), c.version = a.consent_version
		FROM consent_answers c JOIN announcements a USING (announcement_id) JOIN users u ON u.user_id = c.user_id LEFT JOIN users o ON o.user_id = c.entered_by
		WHERE `+where+` AND may_consent(c.user_id, c.student_id, $2::date) ORDER BY u.last_name, u.first_name, c.user_id`, arg, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x answerTo, err error) {
		var user, who, office, note string
		var yes, current bool
		var when time.Time
		err = r.Scan(&x.form, &x.student, &user, &who, &yes, &when, &office, &note, &current)
		x.decision = decision(p, user, who, yes, when, office, note, current)
		return x, err
	})
}

// decider is who decides: the guardian herself, or the one whose paper the office enters.
type decider struct {
	user, office, note string
	kids               map[string]kid
}

// holdGuardian locks the row of the guardian who decides before her right is read, as PeopleChanged does: a right that ends at this moment is seen, or
// the decision is seen there. It comes before the lock of a form.
func holdGuardian(ctx context.Context, tx pgx.Tx, p session.Principal, guardian string) error {
	if guardian == "" {
		guardian = p.UserID
	}
	if !isUUID(guardian) {
		return invalid("guardian_user_id")
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM guardians WHERE user_id = $1::uuid FOR NO KEY UPDATE`, guardian)
	return err
}

// decides checks who decides for a child: a guardian who may consent for herself, or the office for such a guardian with a note. It
// serialises the decisions for the child.
func decides(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, guardian, note string) (d decider, err error) {
	d.note = line(note)
	if d.kids, err = family(ctx, tx, dayOf(now), p.UserID); err != nil {
		return d, err
	}
	if !isUUID(student) {
		return d, invalid("student_id")
	}
	switch {
	case guardian == "":
		if !d.kids[student].consents {
			return d, denied("student")
		}
		d.user, d.note = p.UserID, ""
	case !isOffice(p) || guardian == p.UserID:
		return d, denied("guardian_user_id")
	case d.note == "" || tooLong(d.note, maxConsent):
		return d, invalid("note")
	default:
		d.user, d.office = guardian, p.UserID
		var may bool
		if err := tx.QueryRow(ctx, `SELECT may_consent($1::uuid, $2::uuid, $3::date)`, guardian, student, iso(dayOf(now))).Scan(&may); err != nil {
			return d, err
		}
		if !may {
			return d, invalid("guardian_user_id")
		}
		// Nobody of the office enters a paper for a child of her own: one rule for every consent (core/permissions).
		if err := permissions.MayEnter(ctx, tx, now, p, student, d.user, d.note); err != nil {
			return d, err
		}
	}
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('comm.consent:' || $1))`, student)
	return d, err
}

// tell tells the other guardians who may consent what one of them decided, and the one whose paper the office entered.
func (d decider) tell(ctx context.Context, tx pgx.Tx, now time.Time, kind, student, related, subject string, yes bool) error {
	var name string
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, d.user).Scan(&name); err != nil {
		return err
	}
	others, err := column(ctx, tx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND may_consent(g.user_id, $1::uuid, $2::date) AND (g.user_id <> $3::uuid OR $4)`,
		student, iso(dayOf(now)), d.user, d.office != "")
	if err != nil {
		return err
	}
	after := "no"
	if yes {
		after = "yes"
	}
	actor := d.user
	if d.office != "" {
		actor = d.office
	}
	return one(ctx, tx, now, actor, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: related,
		Params: notify.Params{Before: name, After: after, Subject: subject}}, others...)
}

// one writes one notice to the people.
func one(ctx context.Context, tx pgx.Tx, now time.Time, actor string, n notify.Notice, to ...string) error {
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, n, to...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// SetPhotoConsent gives, refuses or revokes the photo consent of a child for an audience; what a guardian says holds once the office has taken it over
// (REQ-CUST-GOV-083).
func (s ConsentService) SetPhotoConsent(ctx context.Context, req *commv1.SetPhotoConsentRequest) (*commv1.SetPhotoConsentResponse, error) {
	out := &commv1.SetPhotoConsentResponse{}
	student, guardian := canonical(req.GetStudentId()), canonical(req.GetGuardianUserId())
	return out, s.command(ctx, req.GetIdempotencyKey(), "SetPhotoConsent", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if err := holdGuardian(ctx, tx, p, guardian); err != nil {
			return err
		}
		d, err := decides(ctx, tx, p, now, student, guardian, req.GetNote())
		if err != nil {
			return err
		}
		reach := reachName(req.GetReach())
		if reach == "" {
			return invalid("reach")
		}
		// What is stored, what waits for the office and who is told is one rule for every permission (core/permissions).
		topic, err := permissions.PhotoTopic(ctx, tx, reach)
		if err != nil {
			return err
		}
		if topic == "" {
			return invalid("reach")
		}
		choice := map[bool]int32{true: 1}[req.GetGranted()]
		if err := s.permissions.Say(ctx, tx, now, p, permissions.Answer{Student: student, Topic: topic, User: d.user, Note: d.note, Choice: choice, TextVersion: req.GetTextVersion()}); status.Code(err) == codes.InvalidArgument {
			return invalid("reach") // not asked, for her level or any more
		} else if err != nil {
			return err
		}
		list, err := consents(ctx, tx, p, now, []string{student}, d.kids)
		if err != nil {
			return err
		}
		out.Child = list[0]
		return nil
	}, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		kids, err := family(ctx, tx, dayOf(now), p.UserID)
		if err != nil {
			return err
		}
		if _, hers := kids[student]; !hers && !isOffice(p) {
			return denied("student")
		}
		list, err := consents(ctx, tx, p, now, []string{student}, kids)
		if err == nil {
			out.Child = list[0]
		}
		return err
	})
}

// publicPhotos keeps which children may stand outside Schulkern: while the consent for the public holds, photos may be out there, and when it ends,
// by a no, another text or a lost right, the office gets the task to look, once per child, until it is done or the consent holds again.
func publicPhotos(ctx context.Context, tx pgx.Tx, now time.Time, students []string) error {
	today := iso(dayOf(now))
	if _, err := tx.Exec(ctx, `
		INSERT INTO photo_takedowns (student_id) SELECT s FROM unnest($1::uuid[]) s WHERE photo_consent(s, 'PUBLIC', $2::date) ORDER BY s
		ON CONFLICT (student_id) WHERE done_at IS NULL DO UPDATE SET asked_at = NULL`, students, today); err != nil {
		return err
	}
	ended, err := column(ctx, tx, `
		UPDATE photo_takedowns SET asked_at = $3 WHERE student_id = ANY($1::uuid[]) AND done_at IS NULL AND asked_at IS NULL AND photo_consent(student_id, 'PUBLIC', $2::date) IS NOT TRUE
		RETURNING student_id::text`, students, today, now)
	if err != nil || len(ended) == 0 {
		return err
	}
	office, err := column(ctx, tx, `SELECT user_id::text FROM users WHERE status = 'ACTIVE' AND roles_at(user_id, roles, $2) & $1 <> 0`, int32(authz.Office), now)
	if err != nil {
		return err
	}
	for _, student := range ended {
		if err := one(ctx, tx, now, "", notify.Notice{Kind: KindTakedown, SubjectKind: notify.SubjectStudent, SubjectID: student}, office...); err != nil {
			return err
		}
	}
	return nil
}

// decided is a consent as the audit trail stores it.
var decided = map[bool]string{true: "given", false: "refused"}

// audit writes who gave or refused which consent of the child, before what she decided before; related is the form, the reason the note of
// a paper the office entered.
func (d decider) audit(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, related, field string, own *bool, granted bool) error {
	before := ""
	if own != nil {
		before = decided[*own]
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ConsentChanged, SubjectKind: audit.KindStudent, SubjectID: student,
		RelatedID: related, Field: field, Before: before, After: decided[granted], Reason: d.note})
}

func consentsLive(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	accounts, err := column(ctx, tx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date`, student, iso(dayOf(now)))
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, student, &commv1.ConsentsChanged{StudentId: student}, accounts, scopeOffice)
}

// AnswerConsent answers a consent form for a child.
func (s ConsentService) AnswerConsent(ctx context.Context, req *commv1.AnswerConsentRequest) (*commv1.AnswerConsentResponse, error) {
	out := &commv1.AnswerConsentResponse{}
	student, guardian, announcement := canonical(req.GetStudentId()), canonical(req.GetGuardianUserId()), canonical(req.GetAnnouncementId())
	return out, s.command(ctx, req.GetIdempotencyKey(), "AnswerConsent", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if err := holdGuardian(ctx, tx, p, guardian); err != nil {
			return err
		}
		r, err := s.readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		// One answer to a form at a time: what the answers of all children come to is written as a whole.
		a, err := r.readable(ctx, tx, announcement, " FOR UPDATE OF a")
		if err != nil {
			return err
		}
		if a.kind != consent || a.state != published {
			return refused("no_consent")
		}
		d, err := decides(ctx, tx, p, now, student, guardian, req.GetNote())
		if err != nil {
			return err
		}
		var own *bool
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT agrees FROM consent_answers c WHERE c.announcement_id = s.announcement_id AND c.student_id = s.student_id AND c.user_id = $3::uuid AND c.version = $4)
			FROM announcement_students s WHERE s.announcement_id = $1::uuid AND s.student_id = $2::uuid AND s.left_on IS NULL`, a.id, student, d.user, a.edition).Scan(&own); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				err = denied("student")
			}
			return err
		}
		if req.GetVersion() != a.edition {
			// She read another text than the one that holds now.
			return errStale()
		}
		if own == nil || *own != req.GetAgrees() {
			if err := s.answerForm(ctx, tx, p, now, d, a, student, own, req.GetAgrees()); err != nil {
				return err
			}
		}
		if d.office == "" {
			out.Child, err = r.child(ctx, tx, a, student)
		}
		return err
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		if guardian == "" {
			out.Child, err = s.childAgain(ctx, tx, p, now, announcement, student)
		}
		return err
	})
}

func (s *Service) answerForm(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, d decider, a record, student string, own *bool, agrees bool) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO consent_answers (announcement_id, student_id, user_id, agrees, version, answered_at, entered_by, note)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, NULLIF($7, '')::uuid, NULLIF($8, ''))
		ON CONFLICT (announcement_id, student_id, user_id) DO UPDATE SET agrees = EXCLUDED.agrees, version = EXCLUDED.version, answered_at = EXCLUDED.answered_at,
		       entered_by = EXCLUDED.entered_by, note = EXCLUDED.note`, a.id, student, d.user, agrees, a.edition, now, d.office, d.note); err != nil {
		return err
	}
	if err := settleForm(ctx, tx, now, a, true); err != nil {
		return err
	}
	if err := d.audit(ctx, tx, p, now, student, a.id, a.title, own, agrees); err != nil {
		return err
	}
	if err := d.tell(ctx, tx, now, KindFormConsent, student, a.id, a.title, agrees); err != nil {
		return err
	}
	if err := consentsLive(ctx, tx, now, student); err != nil {
		return err
	}
	return answeredLive(ctx, tx, now, a, student)
}

// consentsFollow brings what the consents of these students or guardians come to up to date, after a link, its rights, an account or a class
// changed: a guardian who may not consent any more decides nothing any more.
func (s *Service) consentsFollow(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) error {
	students, err := column(ctx, tx, `
		SELECT unnest($1::uuid[])::text UNION SELECT student_id::text FROM student_guardians JOIN guardians USING (guardian_id)
		WHERE guardian_id = ANY($1::uuid[]) OR user_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, selectRecord+` WHERE a.state = 'PUBLISHED' AND a.announcement_id IN (SELECT announcement_id FROM consent_answers WHERE student_id = ANY($1::uuid[]))
		ORDER BY a.announcement_id FOR UPDATE OF a`, students)
	if err != nil {
		return err
	}
	forms, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		return err
	}
	for _, a := range forms {
		if err := settleForm(ctx, tx, now, a, true); err != nil {
			return err
		}
		if err := s.changed(ctx, tx, now, a); err != nil {
			return err
		}
	}
	if err := publicPhotos(ctx, tx, now, students); err != nil {
		return err
	}
	return s.photosLive(ctx, tx, now, students)
}

// settleForm writes what the answers to a form come to into the registrations, which every list and counter reads: a yes when nobody who may
// consent said no, a no with whoever said it, no row while nobody answered this version. The caller holds the lock of the form. After the last
// day the author planned with the answers: with late she is told of every consent that ends.
func settleForm(ctx context.Context, tx pgx.Tx, now time.Time, a record, late bool) error {
	today := iso(dayOf(now))
	had, err := column(ctx, tx, `SELECT student_id::text FROM announcement_responses WHERE announcement_id = $1::uuid AND coming ORDER BY student_id`, a.id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM announcement_responses r WHERE r.announcement_id = $1::uuid AND form_consent(r.announcement_id, r.student_id, $2::date) IS NULL`, a.id, today); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO announcement_responses (announcement_id, student_id, coming, answers, answered_by, answered_at)
		SELECT DISTINCT ON (c.student_id) c.announcement_id, c.student_id, c.agrees, '{}', c.user_id, c.answered_at
		FROM consent_answers c JOIN announcements a USING (announcement_id)
		WHERE c.announcement_id = $1::uuid AND c.version = a.consent_version AND may_consent(c.user_id, c.student_id, $2::date)
		ORDER BY c.student_id, c.agrees, c.answered_at
		ON CONFLICT (announcement_id, student_id) DO UPDATE SET coming = EXCLUDED.coming, answered_by = EXCLUDED.answered_by, answered_at = EXCLUDED.answered_at`, a.id, today); err != nil {
		return err
	}
	if !late || !a.answerUntil.Before(dayOf(now)) {
		return nil
	}
	ended, err := column(ctx, tx, `SELECT s::text FROM unnest($2::uuid[]) s WHERE form_consent($1::uuid, s, $3::date) IS NOT TRUE`, a.id, had, today)
	if err != nil {
		return err
	}
	for _, student := range ended {
		if err := one(ctx, tx, now, "", notify.Notice{Kind: KindFormLate, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: a.id,
			Params: notify.Params{Subject: a.title}}, a.author); err != nil {
			return err
		}
	}
	return nil
}

// consenting are the guardians who may consent for the students and get notices.
func consenting(ctx context.Context, tx pgx.Tx, now time.Time, students []string) ([]recipient, error) {
	rows, err := tx.Query(ctx, `
		SELECT g.user_id::text, sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND may_consent(g.user_id, sg.student_id, $2::date) AND u.status <> 'NOT_INVITED'
		ORDER BY sg.student_id, g.user_id`, students, iso(dayOf(now)))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x recipient, err error) {
		return x, r.Scan(&x.user, &x.student)
	})
}

// unanswered are the guardians who may consent for a child whose form nobody answered yet.
func unanswered(ctx context.Context, tx pgx.Tx, now time.Time, id string) ([]recipient, error) {
	open, err := column(ctx, tx, `
		SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid AND left_on IS NULL AND form_consent(announcement_id, student_id, $2::date) IS NULL`,
		id, iso(dayOf(now)))
	if err != nil {
		return nil, err
	}
	return consenting(ctx, tx, now, open)
}

// ListTakedowns lists the photos the office takes down outside Schulkern, the open ones first.
func (s ConsentService) ListTakedowns(ctx context.Context, _ *commv1.ListTakedownsRequest) (*commv1.ListTakedownsResponse, error) {
	out := &commv1.ListTakedownsResponse{}
	return out, s.read(ctx, "listing the photos to take down", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isOffice(p) {
			return denied("takedowns")
		}
		rows, err := tx.Query(ctx, `
			SELECT t.takedown_id::text, s.first_name || ' ' || s.last_name, coalesce(c.name, ''), t.asked_at, t.done_at, coalesce(u.first_name || ' ' || u.last_name, '')
			FROM photo_takedowns t JOIN students s USING (student_id) LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $1::date
			LEFT JOIN classes c ON c.class_id = e.class_id LEFT JOIN users u ON u.user_id = t.done_by
			WHERE t.asked_at IS NOT NULL ORDER BY t.done_at IS NOT NULL, t.asked_at DESC, t.takedown_id LIMIT 100`, iso(dayOf(now)))
		if err != nil {
			return err
		}
		out.Takedowns, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.PhotoTakedown, error) {
			x := &commv1.PhotoTakedown{}
			var asked time.Time
			var done *time.Time
			err := r.Scan(&x.TakedownId, &x.StudentName, &x.ClassName, &asked, &done, &x.DoneByName)
			x.AskedAt = timestamppb.New(asked)
			if done != nil {
				x.DoneAt = timestamppb.New(*done)
			}
			return x, err
		})
		return err
	})
}

// SettleTakedown notes that the office looked and took down what it could.
func (s ConsentService) SettleTakedown(ctx context.Context, req *commv1.SettleTakedownRequest) (*commv1.SettleTakedownResponse, error) {
	out := &commv1.SettleTakedownResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SettleTakedown", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isOffice(p) {
			return denied("takedowns")
		}
		if !isUUID(req.GetTakedownId()) {
			return invalid("takedown_id")
		}
		var student string
		err := tx.QueryRow(ctx, `UPDATE photo_takedowns SET done_at = $2, done_by = $3::uuid WHERE takedown_id = $1::uuid AND done_at IS NULL AND asked_at IS NOT NULL RETURNING student_id::text`,
			req.GetTakedownId(), now, p.UserID).Scan(&student)
		if errors.Is(err, pgx.ErrNoRows) {
			// A colleague was faster, or the consent holds again.
			return refused("done")
		}
		if err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.PhotosTakenDown, SubjectKind: audit.KindStudent, SubjectID: student,
			Field: "photos", Before: "open", After: "done"}); err != nil {
			return err
		}
		return consentsLive(ctx, tx, now, student)
	})
}
