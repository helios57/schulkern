package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const (
	// KindMessage: a message arrived (the related record is the conversation); KindUrgent: one for a duty, which nobody mutes.
	KindMessage = "comm.message"
	KindUrgent  = "comm.message_urgent"
	// KindUndelivered is told to the family's author: when the teacher's quiet hours ended, she did not teach the child any more (Subject the
	// teacher's name, After the names of the colleagues who still read the conversation).
	KindUndelivered = "comm.message_undelivered"
	// KindMessageFor: a message arrived for a colleague who is away (Subject her name).
	KindMessageFor = "comm.message_for"
)

// CategoryMessages is the topic of the messages, which a person chooses a way for beside that of the announcements (REQ-CUST-COMM-011).
const CategoryMessages = Name + ".messages"

// messagePath is the page of a conversation.
func messagePath(thread string) string { return "/post/messages/" + thread }

// messageRenderers are the texts of the notices about messages: who wrote stands beside them, never the topic or the text.
func messageRenderers() map[string]notify.Renderer {
	about := func(key, plain i18n.Key) func(l i18n.Locale, v notify.View) notify.Text {
		return func(l i18n.Locale, v notify.View) notify.Text {
			key, plain := key, plain
			if v.Params.After != "" {
				key, plain = i18n.NoticeMessageTaken, i18n.NoticeMessageTakenOwn
			}
			text := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMessage, nil), Link: messagePath(v.RelatedID)}
			if v.Student == nil || v.Student.Sight.Own {
				text.What = i18n.T(l, plain, map[string]string{"teacher": v.Params.Subject, "names": v.Params.After})
				return text
			}
			text.What = i18n.T(l, key, map[string]string{"teacher": v.Params.Subject, "student": v.Student.FirstName, "names": v.Params.After})
			return text
		}
	}
	return map[string]notify.Renderer{
		KindMessage: {Render: about(i18n.NoticeMessageAbout, i18n.NoticeMessage)},
		KindUrgent:  {Render: about(i18n.NoticeMessageUrgent, i18n.NoticeMessageUrgent)},
		KindMessageFor: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMessage, nil), Link: "/post/messages"}
			if v.Student != nil {
				text.What = i18n.T(l, i18n.NoticeMessageFor, map[string]string{"teacher": v.Params.Subject, "student": v.Student.FirstName})
			}
			return text
		}},
		KindUndelivered: {AboutStudent: true, Render: about(i18n.NoticeMessageUndelivered, i18n.NoticeMessageUndeliveredOwn)},
		KindQuietHours: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicQuietHours, nil), Link: "/account",
				What: i18n.T(l, i18n.NoticeQuietHours, map[string]string{"before": readQuiet(l, v.Params.Before), "after": readQuiet(l, v.Params.After)})}
		}},
	}
}

// registerMessageTopics puts the messages under a topic of their own, beside that of the announcements.
func registerMessageTopics() {
	for kind, topic := range map[string]i18n.Key{KindMessage: i18n.NoticeTopicMessage, KindUndelivered: i18n.NoticeTopicMessage, KindMessageFor: i18n.NoticeTopicMessage, KindQuietHours: i18n.NoticeTopicQuietHours} {
		notify.RegisterTopic(kind, topic)
		notify.RegisterCategory(kind, CategoryMessages)
	}
	for kind := range absenceRenderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicAbsence)
		notify.RegisterCategory(kind, CategoryMessages)
	}
	// Whoever is on duty is told at once, whatever she chose.
	notify.RegisterTopic(KindUrgent, i18n.NoticeTopicUrgent)
	notify.RegisterCategory(KindUrgent, notify.CategoryPeople)
}

// StartThread begins a conversation with its first message.
func (s MessageService) StartThread(ctx context.Context, req *commv1.StartThreadRequest) (*commv1.StartThreadResponse, error) {
	out := &commv1.StartThreadResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "StartThread", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		topic := line(req.GetTopic())
		if topic == "" || tooLong(topic, maxTopic) {
			return invalid("topic")
		}
		text, err := messageText(req.GetText())
		if err != nil {
			return err
		}
		b, err := s.inboxOf(ctx, tx, p.InView(req.GetView()), now)
		if err != nil {
			return err
		}
		about, err := s.writesAbout(ctx, tx, b)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(about, func(x *commv1.AudienceStudent) bool { return x.Id == req.GetStudentId() }) {
			return denied("student")
		}
		t, err := s.addressed(ctx, tx, b, req)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO threads (student_id, family_user_id, kind, duty, duty_name, with_admin, topic, created_at)
			VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7, $8) RETURNING thread_id::text`,
			t.student, t.familyUser, t.kind, t.duty, t.dutyName, t.withAdmin, topic, now).Scan(&t.id); err != nil {
			return err
		}
		if t.kind == withTeacher {
			if _, err := tx.Exec(ctx, `
				INSERT INTO thread_participants (thread_id, user_id, leads)
				SELECT $1::uuid, u, u = $2::uuid FROM unnest(ARRAY[$2::uuid, NULLIF($3, '')::uuid]) u WHERE u IS NOT NULL`, t.id, t.lead, req.GetCoTeacherId()); err != nil {
				return err
			}
		}
		out.ThreadId = t.id
		_, err = s.say(ctx, tx, b, t, text, req.GetAttachmentIds())
		return err
	})
}

// addressed checks whom a new conversation goes to.
func (s *Service) addressed(ctx context.Context, tx pgx.Tx, b inbox, req *commv1.StartThreadRequest) (thread, error) {
	t := thread{student: req.GetStudentId(), withAdmin: req.GetWithAdmin()}
	list, _, err := s.recipients(ctx, tx, b, t.student)
	if err != nil {
		return t, err
	}
	to, asFamily := req.GetRecipient(), slices.Contains(b.kids, t.student) || slices.Contains(b.pays, t.student)
	i := slices.IndexFunc(list, func(x *commv1.Recipient) bool {
		return x.GetKind() == to.GetKind() && x.GetUserId() == to.GetUserId() && x.GetDuty() == to.GetDuty()
	})
	switch {
	case i < 0 && asFamily && to.GetKind() == commv1.RecipientKind_RECIPIENT_KIND_DUTY:
		return t, refused("duty_over")
	case i < 0, !asFamily && to.GetKind() != commv1.RecipientKind_RECIPIENT_KIND_FAMILY:
		return t, denied("recipient")
	case asFamily:
		t.familyUser, t.lead, t.duty = b.p.UserID, to.GetUserId(), to.GetDuty()
		for kind, wire := range recipientKinds {
			if wire == to.GetKind() {
				t.kind = kind
			}
		}
		if t.kind == withDuty {
			t.dutyName = list[i].GetName()
		}
	default:
		t.familyUser, t.kind = to.GetUserId(), b.as(t.student)
		if t.kind == withTeacher {
			t.lead = b.p.UserID
		}
	}
	co := req.GetCoTeacherId()
	if (co != "" || t.withAdmin) && t.kind != withTeacher {
		return t, invalid("recipient")
	}
	if co != "" && (co == t.lead || !slices.ContainsFunc(list, func(x *commv1.Recipient) bool {
		return x.GetKind() == commv1.RecipientKind_RECIPIENT_KIND_TEACHER && x.GetUserId() == co
	})) {
		return t, invalid("co_teacher_id")
	}
	return t, nil
}

// SendMessage writes in a conversation.
func (s MessageService) SendMessage(ctx context.Context, req *commv1.SendMessageRequest) (*commv1.SendMessageResponse, error) {
	out := &commv1.SendMessageResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SendMessage", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := messageText(req.GetText())
		if err != nil {
			return err
		}
		b, t, err := s.open(ctx, tx, p.InView(req.GetView()), now, req.GetThreadId())
		if err != nil {
			return err
		}
		out.MessageId, err = s.say(ctx, tx, b, t, text, req.GetAttachmentIds())
		return err
	})
}

var closedReasons = map[commv1.ThreadClosed]string{
	commv1.ThreadClosed_THREAD_CLOSED_TEACHER: "teacher_gone", commv1.ThreadClosed_THREAD_CLOSED_DUTY: "duty_over", commv1.ThreadClosed_THREAD_CLOSED_FAMILY: "family_gone",
}

// MarkThreadRead notes how far the caller has read.
func (s MessageService) MarkThreadRead(ctx context.Context, req *commv1.MarkThreadReadRequest) (*commv1.MarkThreadReadResponse, error) {
	out := &commv1.MarkThreadReadResponse{}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	return out, s.done("marking a conversation read", pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		b, t, err := s.open(ctx, tx, p.InView(req.GetView()), now, req.GetThreadId())
		if err != nil {
			return err
		}
		if !isUUID(req.GetMessageId()) {
			return invalid("message_id")
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO thread_reads (thread_id, user_id, read_to, message)
			SELECT t.thread_id, $1::uuid, x.at, x.message_id FROM threads t CROSS JOIN LATERAL `+arrived+` x
			WHERE t.thread_id = $13::uuid AND x.message_id = $14::uuid AND `+readable+`
			ON CONFLICT (thread_id, user_id) DO UPDATE SET read_to = EXCLUDED.read_to, message = EXCLUDED.message
			WHERE (thread_reads.read_to, thread_reads.message) < (EXCLUDED.read_to, EXCLUDED.message)`, append(b.args(), t.id, req.GetMessageId())...)
		if err != nil {
			return err
		}
		// Whoever opens it has seen its notices, also one about a message that is read already.
		if err := notify.MarkSeen(ctx, tx, now, p.UserID, t.id, KindMessage, KindMessageFor, KindUrgent, KindUndelivered); err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return announce(ctx, tx, now, t.id, &commv1.MessagesChanged{ThreadId: t.id}, []string{p.UserID})
	}))
}

// messagesFollow tells the open pages of everyone who has a conversation about these students or with these guardians or accounts that what she
// may read can be another thing now: a link, a right, an account, a class or a coach changed (people.ContactObserver), or a teacher is away or
// back. Whoever stands in for somebody follows every such change, and the families of a teacher follow what
// happens to her stand-in. also are further accounts.
func messagesFollow(ctx context.Context, tx pgx.Tx, now time.Time, ids []string, also ...string) error {
	accounts, err := column(ctx, tx, `
		WITH changed AS (SELECT unnest($1::uuid[]) AS id UNION SELECT user_id FROM guardians WHERE guardian_id = ANY($1::uuid[])),
		     who AS (SELECT id FROM changed UNION SELECT user_id FROM out_of_office WHERE delegate_user_id IN (SELECT id FROM changed) AND upper(period) > $2::date),
		     mine AS (SELECT thread_id, family_user_id FROM threads WHERE student_id IN (SELECT id FROM who) OR family_user_id IN (SELECT id FROM who)
		              UNION SELECT thread_id, family_user_id FROM threads JOIN thread_participants USING (thread_id) WHERE user_id IN (SELECT id FROM who))
		SELECT family_user_id::text FROM mine UNION SELECT x.user_id::text FROM thread_participants x JOIN mine USING (thread_id)
		UNION SELECT delegate_user_id::text FROM out_of_office WHERE delegate_user_id IS NOT NULL AND upper(period) > $2::date ORDER BY 1`, ids, iso(dayOf(now)))
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, audit.SchoolID, &commv1.MessagesChanged{}, append(accounts, also...))
}

// readersFollow looks again at what waits when people changed: a stand-in lost her account or her role, or became the family of a child, and a
// message goes to whoever reads now.
func (s *Service) readersFollow(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) error {
	if err := s.delegatesGone(ctx, tx, now); err != nil {
		return err
	}
	accounts, err := column(ctx, tx, `SELECT user_id::text FROM guardians WHERE guardian_id = ANY($1::uuid[]) UNION SELECT user_id::text FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY 1`, ids)
	if err != nil {
		return err
	}
	if err := s.replan(ctx, tx, now, accounts...); err != nil {
		return err
	}
	return messagesFollow(ctx, tx, now, ids)
}
