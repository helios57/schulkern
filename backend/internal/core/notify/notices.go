package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Notices (slice 1A.8; REQ-CUST-COMM-005, ADR-23 "always communicated"): a change that affects other
// people writes one row of notifications per person concerned, in the change's own transaction, and
// one neutral email job per person (the topic and a link, never a child's name or a detail). Who is
// concerned is the table *Changes and who is informed* of PROFILES §3; the caller names them. The
// person who made the change never gets one, nor does an account that has not been invited yet; the
// email goes only to an active account. The list itself (texts rendered from the kind and its
// parameters, read state, authz on the subject) is slice 1A.9 (list.go, render.go).

// The kinds of notices of the core.
const (
	// KindCoachChanged: a student's coach (subject the student; before and after the coaches' names).
	KindCoachChanged = "core.coach_changed"
	// KindContactRoleGone: the office took the role away from an emergency contact (subject the student; before the name of the role).
	KindContactRoleGone = "core.contact_role_gone"
	// KindGuardianLinked, KindGuardianFlags and KindGuardianUnlinked: a guardian's own link to a child
	// (subject her account, related the child; before and after the granted flags' names).
	KindGuardianLinked   = "core.guardian_linked"
	KindGuardianFlags    = "core.guardian_flags"
	KindGuardianUnlinked = "core.guardian_unlinked"
	// KindRolesChanged: a staff member's roles (subject her account; before and after the roles'
	// names). Its email is the one of the role change itself, so it has no neutral email.
	KindRolesChanged = "core.roles_changed"
	// KindChoreAssigned: a student was given a chore (UJ-19.S1; subject the student; after the chore's name, from the one whose place it takes; before for how
	// long: its school weeks as "<first>-<last>", ISO week numbers, the number of the epoch with the subject ChoreEpoch, or the date with ChoreDay).
	// KindChoreRemoved: she was taken off one, with the same parameters.
	KindChoreAssigned = "core.chore_assigned"
	KindChoreRemoved  = "core.chore_removed"
	ChoreEpoch        = "epoch"
	ChoreDay          = "day"
	// KindClassTeacherChanged: the class teacher of a class was set, changed or cleared in the settings
	// (slice 1D.17; the notice is about the reader's own account; before and after are the teachers' names, Params.Subject
	// the class's name; sent to the old and the new class teacher).
	KindClassTeacherChanged = "core.class_teacher_changed"
	// KindStudentLevel: a student's level set by hand or reset (slice 2D.15; subject the student; Before and After the level
	// names, Params.Subject the school year it holds for, empty after a reset).
	KindStudentLevel = "core.student_level"
	// KindStudentClass: a student's grade and class changed by hand (REQ-CUST-GOV-069; subject the student; Before and After the class names, Params.Subject
	// and Params.From the grades before and after as settings.GradeSubject writes them).
	KindStudentClass = "core.student_class"
	// KindAPIKeyRevoked: the school admin revoked a person's API key (slice 1D.20; the notice is about the reader's own
	// account; Params.Subject the key's name). Its email is the revocation's own, so it has no neutral email.
	KindAPIKeyRevoked = "core.api_key_revoked"
	// KindAPIAccessNarrowed: the school switched the API access off or to the staff, so the reader's keys stop working
	// (slice 1D.20; the reader's own account; Params.After the new setting, "off" or "staff").
	KindAPIAccessNarrowed = "core.api_access_narrowed"
	// KindCoachDeputy and KindCoachDeputyFamily: a coach's deputy appointed, its dates changed or removed (slice 2D.19;
	// REQ-CUST-GOV-030). KindCoachDeputy goes to the deputy and the coach and is about the reader's own account;
	// KindCoachDeputyFamily goes to the family of each coachee, subject the student. Params.Subject is the deputy's name,
	// Params.Message the coach's, Params.After the new first and last day ("2026-11-02|2026-11-13", empty once removed),
	// Params.Before the old ones after a change (empty when appointed), Params.From the number of coachees it holds for (empty: all).
	KindCoachDeputy       = "core.coach_deputy"
	KindCoachDeputyFamily = "core.coach_deputy_family"
	// KindCoachDeputyOffice is KindCoachDeputy for the school admins, when the coach entered, changed or ended her deputy herself (issue #519).
	KindCoachDeputyOffice = "core.coach_deputy_office"
	// KindLanguageOff: the school no longer offers the reader's language, so she has its default one now (slice 5A.3; the
	// reader's own account; Before and After are the locales).
	KindLanguageOff = "core.language_off"
	// KindProviderOff: the school switched off the sign-in with a provider account the reader connected (slice 5A.3; the
	// reader's own account; Params.Subject the provider's name). Its email is its own (auth.JobProviderOff).
	KindProviderOff = "core.provider_off"
	// KindCalendarRenewed and KindStudentCalendarRenewed: the office renewed the subscription link of a person's calendar, so
	// the old one no longer works (slice 5A.4). The first goes to the teacher and is about her own account, the second to a
	// student and her family, subject the student.
	KindCalendarRenewed        = "core.calendar_renewed"
	KindStudentCalendarRenewed = "core.student_calendar_renewed"
	// KindRecoveryOpened: a recovery of a staff member was opened and waits for the reader, a school admin (slice 5C.2).
	// KindRecoveryDecided: the opener's recovery was approved, declined (Params.Message the reason) or opened again by
	// somebody else (Params.After "APPROVED", "DECLINED", "REPLACED"), or ended without a decision ("EXPIRED",
	// "CLOSED"). Both are about the reader's own account; related the
	// staff member, Params.Subject her name.
	KindRecoveryOpened  = "core.recovery_opened"
	KindRecoveryDecided = "core.recovery_decided"
	// KindRecoveryOwn tells the person herself that a recovery of her account was opened (Params.After empty) or ended
	// without an approval ("ENDED"; "ENDED_LOCKED" while her account is locked); it comes with an email of its own.
	KindRecoveryOwn = "core.recovery_own"
)

// CategoryPeople is the topic of the core's notices about people (the choice per topic, slice 2E.3).
const CategoryPeople = "people"

// The subjects of a notice.
const (
	SubjectStudent = "STUDENT"
	SubjectAccount = "ACCOUNT"
)

// JobNoticeEmail is the job that mails one person the neutral email of a change.
const JobNoticeEmail = "notify.notice_email"

// NotificationsPath is the page of the notification list (slice 1A.9), which the email links to.
const NotificationsPath = "/notifications"

// Params are the parameters of a notice: before → after and the optional message of the person
// who made the change. Stored in Protobuf wire format:
// message NoticeParams { string before = 1; string after = 2; string message = 3; string subject = 4; string from = 5; }.
// Subject names what the notice is about where the subject record is no student (a class, slice 1D.17). From is the first
// day of a change that holds from a day on, as DD.MM.YYYY (issue #361).
type Params struct {
	Before, After, Message, Subject, From, Until string
}

const (
	paramBefore  protowire.Number = 1
	paramAfter   protowire.Number = 2
	paramMessage protowire.Number = 3
	paramSubject protowire.Number = 4
	paramFrom    protowire.Number = 5
	paramUntil   protowire.Number = 6
)

// Marshal returns the parameters in wire format.
func (p Params) Marshal() []byte {
	var b []byte
	for _, f := range []struct {
		n protowire.Number
		v string
	}{{paramBefore, p.Before}, {paramAfter, p.After}, {paramMessage, p.Message}, {paramSubject, p.Subject}, {paramFrom, p.From}, {paramUntil, p.Until}} {
		if f.v != "" {
			b = protowire.AppendString(protowire.AppendTag(b, f.n, protowire.BytesType), f.v)
		}
	}
	if b == nil {
		b = []byte{}
	}
	return b
}

// ParseParams reads parameters written by Marshal; a field a later version added is skipped.
func ParseParams(b []byte) (Params, error) {
	var p Params
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return p, protowire.ParseError(n)
		}
		b = b[n:]
		if kind == protowire.BytesType && number >= paramBefore && number <= paramUntil {
			v, n := protowire.ConsumeString(b)
			if n < 0 {
				return p, protowire.ParseError(n)
			}
			switch number {
			case paramBefore:
				p.Before = v
			case paramAfter:
				p.After = v
			case paramMessage:
				p.Message = v
			case paramSubject:
				p.Subject = v
			case paramFrom:
				p.From = v
			default:
				p.Until = v
			}
			b = b[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(number, kind, b)
		if n < 0 {
			return p, protowire.ParseError(n)
		}
		b = b[n:]
	}
	return p, nil
}

// Notice is one change as the people concerned are told about it.
type Notice struct {
	Kind string
	// SubjectKind is SubjectStudent or SubjectAccount; SubjectID the student or the account, "" with SubjectAccount for each reader's own.
	SubjectKind string
	SubjectID   string
	// RelatedID is the other record ("" for none): the child of a guardian's link.
	RelatedID string
	Params    Params
	// Quiet: the change sends its own email to the person, so the notice has no neutral email.
	Quiet bool
}

// DB is what a batch writes with: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Batch collects the notices of one change: rows are written as they are added, and Close queues one
// neutral email per person, however many notices she got (two coachees moved: one email).
type Batch struct {
	actor  string
	now    time.Time
	mailed []mailTo
	// daily are the people whose notices wait for the summary of 18:00 (their choice of the notice's topic, slice 2E.3).
	daily []string
	// tellActor: the actor is told like anybody else (TellActor).
	tellActor bool
	// pushed are the devices that hear of the change at once, each with the first notice of its person (push.go).
	pushed []pushTo
}

type mailTo struct{ userID, kind, id string }

// page is the end of the address the email leads to: the page of the notice, or the list when it is about several.
func (m mailTo) page() string {
	if m.id == "" {
		return ""
	}
	return "/" + m.id
}

// NewBatch starts the notices of a change made by actorUserID ("" for the school: an import, a job)
// at now (the injected clock).
func NewBatch(actorUserID string, now time.Time) *Batch {
	return &Batch{actor: actorUserID, now: now}
}

// TellActor tells the actor like anybody else: the change is made in her name, but not by her hand (a job she planned days
// before).
func (b *Batch) TellActor() *Batch {
	b.tellActor = true
	return b
}

// Mark remembers which emails are due; the returned function forgets those added since. A change that runs in a savepoint
// calls it when the savepoint, and with it the rows of its notices, is undone.
func (b *Batch) Mark() func() {
	mailed, daily := slices.Clone(b.mailed), slices.Clone(b.daily)
	return func() { b.mailed, b.daily = mailed, daily }
}

// Add writes the notice for each recipient (an account's user ID) in the change's transaction: once
// per person, never for the actor (but TellActor) or an account not yet invited, and a notice about a student never for whoever a pickup
// restriction names for her, from today on or later (REQ-CUST-SAFE-012; what concerns the person's own rights has her account as subject). It returns the accounts that got it. The entry in the portal
// is always written; the email follows the person's choice for the topic of the notice (CategoryOf): at once, in the summary
// of 18:00 or not at all. A notice of core's topic CategoryPeople and a quiet one are never held back.
func (b *Batch) Add(ctx context.Context, db DB, n Notice, recipients ...string) ([]string, error) {
	own := n.SubjectKind == SubjectAccount && n.SubjectID == ""
	if n.Kind == "" || (n.SubjectKind != SubjectStudent && n.SubjectKind != SubjectAccount) || !own && !isUUID(n.SubjectID) {
		return nil, errors.New("notify: a notice needs a kind and a subject")
	}
	if n.RelatedID != "" && !isUUID(n.RelatedID) {
		return nil, errors.New("notify: the related record is not an ID")
	}
	ids := make([]string, 0, len(recipients))
	for _, r := range recipients {
		if isUUID(r) {
			ids = append(ids, r)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	category := CategoryOf(n.Kind)
	rows, err := db.Query(ctx, `
		INSERT INTO notifications (user_id, created_at, category, kind, subject_kind, subject_id, related_id, actor_user_id, payload, mail_state)
		SELECT u.user_id, $2, $3, $4, $5, coalesce(NULLIF($6, '')::uuid, u.user_id), NULLIF($7, '')::uuid, NULLIF($8, '')::uuid, $9,
		       CASE WHEN $10::boolean THEN 'IMMEDIATE' ELSE coalesce(p.choice, 'IMMEDIATE') END
		FROM users u LEFT JOIN notification_preferences p ON p.user_id = u.user_id AND p.category = $3
		WHERE u.user_id = ANY($1::uuid[]) AND u.status <> 'NOT_INVITED' AND ($11::boolean OR u.user_id IS DISTINCT FROM NULLIF($8, '')::uuid)
		  AND NOT ($5 = 'STUDENT' AND pickup_restricted($6::uuid, u.user_id, daterange($13::date, NULL)))
		ORDER BY u.user_id
		RETURNING user_id::text, mail_state, notification_id::text, ARRAY(SELECT s.subscription_id::text FROM push_subscriptions s JOIN auth_sessions a USING (session_id)
			WHERE a.user_id = notifications.user_id AND s.refused_at IS NULL AND s.seen_at > $12 ORDER BY s.subscription_id)`,
		ids, b.now, category, n.Kind, n.SubjectKind, n.SubjectID, n.RelatedID, b.actor, n.Params.Marshal(), category == CategoryPeople || n.Quiet, b.tellActor, b.now.Add(-PushVisit), b.now.In(clock.Zurich).Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("notify: writing notices: %w", err)
	}
	type written struct {
		user, state, id string
		devices         []string
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (w written, err error) {
		err = r.Scan(&w.user, &w.state, &w.id, &w.devices)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("notify: writing notices: %w", err)
	}
	told := make([]string, 0, len(got))
	for _, w := range got {
		told = append(told, w.user)
	}
	// The bells and lists of the open devices follow live (scope user:<id>, slice 1A.9).
	if err := changed(ctx, db, b.now, told...); err != nil {
		return nil, err
	}
	for _, w := range got {
		switch {
		case n.Quiet || w.state == string(ChoicePortal):
		case w.state == string(ChoiceDaily):
			if !slices.Contains(b.daily, w.user) {
				b.daily = append(b.daily, w.user)
			}
		case slices.ContainsFunc(b.mailed, func(m mailTo) bool { return m.userID == w.user }):
			// One email for all she is told: it leads to the list.
			b.mailed[slices.IndexFunc(b.mailed, func(m mailTo) bool { return m.userID == w.user })].id = ""
		default:
			b.mailed = append(b.mailed, mailTo{userID: w.user, kind: n.Kind, id: w.id})
			for _, d := range w.devices {
				b.pushed = append(b.pushed, pushTo{subscription: d, notice: w.id})
			}
		}
	}
	return told, nil
}

// Close queues the neutral email of every person told, and the push to her devices, in the change's transaction. Wake the job
// runner after the commit.
func (b *Batch) Close(ctx context.Context, db jobs.DB) error {
	mails := make([][]byte, 0, len(b.mailed))
	for _, m := range b.mailed {
		payload := protowire.AppendString(protowire.AppendTag(nil, mailUser, protowire.BytesType), m.userID)
		payload = protowire.AppendString(protowire.AppendTag(payload, mailKind, protowire.BytesType), m.kind)
		if m.id != "" {
			payload = protowire.AppendString(protowire.AppendTag(payload, mailID, protowire.BytesType), m.id)
		}
		mails = append(mails, payload)
	}
	if err := jobs.EnqueueAll(ctx, db, b.now, jobs.FeatureCore, JobNoticeEmail, mails); err != nil {
		return err
	}
	b.mailed = nil
	for _, d := range b.pushed {
		if err := d.enqueue(ctx, db, b.now); err != nil {
			return err
		}
	}
	b.pushed = nil
	// The summary of 18:00 for whoever chose it: one job per person and day, however many notices she got. The job of the day
	// after is queued too: a notice that commits after the summary job ran or claimed its rows is then caught by it.
	at := NextDigest(b.now)
	for _, id := range b.daily {
		for _, when := range []time.Time{at, NextDigest(at)} {
			if err := enqueueDigest(ctx, db, b.now, id, when); err != nil {
				return err
			}
		}
	}
	b.daily = nil
	return nil
}

// The payload of JobNoticeEmail: message NoticeEmailJob { string user_id = 1; string kind = 2; string notice_id = 3; }, the notice when the email is about one.
const (
	mailUser protowire.Number = 1
	mailKind protowire.Number = 2
	mailID   protowire.Number = 3
)

func decodeMail(b []byte) (mailTo, error) {
	var m mailTo
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return m, protowire.ParseError(n)
		}
		b = b[n:]
		if kind == protowire.BytesType && (number == mailUser || number == mailKind || number == mailID) {
			v, n := protowire.ConsumeString(b)
			if n < 0 {
				return m, protowire.ParseError(n)
			}
			switch number {
			case mailUser:
				m.userID = v
			case mailKind:
				m.kind = v
			case mailID:
				m.id = v
			}
			b = b[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(number, kind, b)
		if n < 0 {
			return m, protowire.ParseError(n)
		}
		b = b[n:]
	}
	if !isUUID(m.userID) {
		return m, errors.New("notify: the job names no account")
	}
	return m, nil
}

// topicsMu guards topics (RegisterTopic, topicOf).
var topicsMu sync.RWMutex

// topics are the names of the kinds in the neutral email: a topic, never who or which child.
var topics = map[string]i18n.Key{
	KindCoachChanged:           i18n.NoticeTopicCoach,
	KindContactRoleGone:        i18n.NoticeTopicContactRole,
	KindGuardianLinked:         i18n.NoticeTopicGuardian,
	KindGuardianFlags:          i18n.NoticeTopicGuardian,
	KindGuardianUnlinked:       i18n.NoticeTopicGuardian,
	KindRolesChanged:           i18n.NoticeTopicRoles,
	KindChoreAssigned:          i18n.NoticeTopicChores,
	KindChoreRemoved:           i18n.NoticeTopicChores,
	KindClassTeacherChanged:    i18n.NoticeTopicClassTeacher,
	KindStudentLevel:           i18n.NoticeTopicLevel,
	KindStudentClass:           i18n.NoticeTopicClass,
	KindAPIAccessNarrowed:      i18n.NoticeTopicAPI,
	KindAPIKeyRevoked:          i18n.NoticeTopicAPI,
	KindProviderOff:            i18n.NoticeTopicOther,
	KindCoachDeputy:            i18n.NoticeTopicDeputy,
	KindCoachDeputyFamily:      i18n.NoticeTopicDeputy,
	KindCoachDeputyOffice:      i18n.NoticeTopicDeputy,
	KindRecoveryOpened:         i18n.NoticeTopicRecovery,
	KindRecoveryDecided:        i18n.NoticeTopicRecovery,
	KindLanguageOff:            i18n.NoticeTopicLanguage,
	KindCalendarRenewed:        i18n.NoticeTopicCalendar,
	KindStudentCalendarRenewed: i18n.NoticeTopicCalendar,
	KindRecoveryOwn:            i18n.NoticeTopicRecovery,
	KindStaffExit:              i18n.NoticeTopicExitMail,
	KindRoleDays:               i18n.NoticeTopicRoles,
	KindStaffHandover:          i18n.NoticeTopicExitMail,
	KindStaffPlan:              i18n.NoticeTopicStaff,
	KindStaffDay:               i18n.NoticeTopicStaff,
	KindStaffAway:              i18n.NoticeTopicStaff,
	KindVisit:                  i18n.NoticeTopicVisit,
}

// Sender mails the neutral emails of notices (JobNoticeEmail).
type Sender struct {
	pool    *pgxpool.Pool
	mailer  Mailer
	baseURL string
	log     *slog.Logger
}

// NewSender returns the sender. baseURL is the installation's origin, which the link starts with.
func NewSender(pool *pgxpool.Pool, mailer Mailer, baseURL string, log *slog.Logger) *Sender {
	return &Sender{pool: pool, mailer: mailer, baseURL: baseURL, log: log}
}

// Register gives the job runner the handler of JobNoticeEmail.
func (s *Sender) Register(r *jobs.Runner) {
	r.Register(JobNoticeEmail, s.send)
	r.Register(JobDigestEmail, s.digest)
	r.Register(JobDigestSend, s.digestSend)
}

// send is the handler of JobNoticeEmail: the neutral email in the person's language, to an active
// account only (a locked or deleted one gets nothing).
func (s *Sender) send(ctx context.Context, job jobs.Job) error {
	m, err := decodeMail(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("notify: a notice email job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale, status string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale, status FROM users WHERE user_id = $1::uuid`, m.userID).
		Scan(&email, &firstName, &locale, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "ACTIVE") {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	topic, _ := NeutralTopic(l, m.kind)
	params := map[string]string{"first_name": firstName, "school": school.Name, "topic": topic,
		"link": s.baseURL + NotificationsPath + m.page()}
	return s.mailer.Send(ctx, Message{To: []string{email}, Subject: i18n.T(l, i18n.MailNoticeSubject, params),
		Text: i18n.T(l, i18n.MailNoticeBody, params)})
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// RegisterTopic sets the topic of the neutral email of a feature's notice kind (otherwise the email
// names "Änderung"). An enabled feature calls it at start, before the server serves.
func RegisterTopic(kind string, key i18n.Key) {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	topics[kind] = key
}

// NeutralTopic is what may be said about a kind of notice where anybody can read it, on a locked phone or in the subject of an email: never who or
// which child. known is false for a kind that has none of its own; it is then called by the general one.
func NeutralTopic(l i18n.Locale, kind string) (text string, known bool) {
	topic, known := topicOf(kind)
	if !known {
		topic = i18n.NoticeTopicOther
	}
	return i18n.T(l, topic, nil), known
}

// topicOf reads the topic of a kind. The lock matters where several servers start in one process (the Go tests of the
// test build), each registering the topics of its features.
func topicOf(kind string) (i18n.Key, bool) {
	topicsMu.RLock()
	defer topicsMu.RUnlock()
	key, ok := topics[kind]
	return key, ok
}
