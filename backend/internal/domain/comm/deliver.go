package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// How a message reaches the people it is for (REQ-CUST-COMM-003, -004): everyone has a row with when. For a teacher that is the end of the quiet
// hours; whether she still reads the conversation is asked then.

// say stores a message, plans when it arrives, and tells those it reaches now.
func (s *Service) say(ctx context.Context, tx pgx.Tx, b inbox, t thread, text string, files []string) (string, error) {
	o, err := s.otherSide(ctx, tx, b, t)
	if err != nil {
		return "", err
	}
	if o.closed != commv1.ThreadClosed_THREAD_CLOSED_UNSPECIFIED {
		return "", refused(closedReasons[o.closed])
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO messages (thread_id, author_user_id, from_family, body, sent_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5) RETURNING message_id::text`,
		t.id, b.p.UserID, b.asFamily(t), text, b.now).Scan(&id); err != nil {
		return "", err
	}
	if err := messageFiles.give(ctx, tx, b.p, id, files); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO message_deliveries (message_id, user_id, deliver_at)
		SELECT $1::uuid, u, $3::timestamptz FROM unnest($2::uuid[]) u WHERE u <> $6::uuid UNION ALL SELECT $1::uuid, u, $5::timestamptz FROM unnest($4::uuid[]) u`,
		id, o.teachers(), o.at, append([]string{}, o.others...), b.now, b.p.UserID); err != nil {
		return "", err
	}
	if o.at.After(b.now) && len(o.places) > 0 {
		if err := jobs.Enqueue(ctx, tx, b.now, jobs.New{Feature: Name, Kind: JobDeliver, Payload: stringPayload(id), RunAt: o.at, IdempotencyKey: JobDeliver + ":" + id}); err != nil {
			return "", err
		}
	}
	return id, s.deliver(ctx, tx, b.now, id)
}

// JobDeliver looks at a message when it arrives; its payload is the ID of the message as a protobuf StringValue.
const JobDeliver = "comm.deliver"

func (s *Service) deliverJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		// Trying again cannot help; the job ends here.
		s.Log.Error("comm: a delivery job cannot be read", "class", "payload")
		return nil
	}
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return s.deliver(ctx, tx, s.Clock.Now(), id.GetValue()) }); err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

// deliver tells everyone a message has reached by now and who was not told yet, once. A teacher who does not teach the child any more is told
// nothing, and the family learns that the one it wrote to did not get it.
func (s *Service) deliver(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	due, err := column(ctx, tx, `UPDATE message_deliveries SET told_at = $2 WHERE message_id = $1::uuid AND told_at IS NULL AND deliver_at <= $2 RETURNING user_id::text`, id, now)
	if err != nil || len(due) == 0 {
		return err
	}
	var t thread
	var author string
	var fromFamily bool
	if err := tx.QueryRow(ctx, `
		SELECT t.thread_id::text, t.student_id::text, t.kind, t.family_user_id::text, coalesce(l.user_id::text, ''), coalesce(lu.first_name || ' ' || lu.last_name, ''),
		       coalesce(m.author_user_id::text, ''), m.from_family
		FROM messages m JOIN threads t USING (thread_id) LEFT JOIN thread_participants l ON l.thread_id = t.thread_id AND l.leads LEFT JOIN users lu ON lu.user_id = l.user_id
		WHERE m.message_id = $1::uuid`, id).Scan(&t.id, &t.student, &t.kind, &t.familyUser, &t.lead, &t.leadName, &author, &fromFamily); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the child or the guardian was deleted, and the conversation with her
		}
		return err
	}
	in, err := column(ctx, tx, `SELECT user_id::text FROM thread_participants WHERE thread_id = $1::uuid`, t.id)
	if err != nil {
		return err
	}
	all, err := s.takingPart(ctx, tx, now, t)
	if err != nil {
		return err
	}
	there, err := familyThere(ctx, tx, dayOf(now), t)
	if err != nil {
		return err
	}
	reads := func(user string) bool {
		if slices.Contains(in, user) {
			return slices.ContainsFunc(all[t.id], func(p place) bool { return p.teacher == user })
		}
		return user != t.familyUser || there
	}
	batch := notify.NewBatch(author, now)
	for _, user := range due {
		if !reads(user) {
			continue
		}
		n := notify.Notice{Kind: KindMessage, SubjectKind: notify.SubjectStudent, SubjectID: t.student, RelatedID: t.id}
		if user != t.familyUser && t.kind == withFinance {
			// Finance sees no student in its notices (authz.SeesStudent), so these name none.
			n.SubjectKind, n.SubjectID = notify.SubjectAccount, user
		}
		if _, err := batch.Add(ctx, tx, n, user); err != nil {
			return err
		}
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	if fromFamily && slices.Contains(due, t.lead) && !reads(t.lead) {
		var still []string
		for _, p := range all[t.id] {
			still = append(still, p.name)
		}
		school := notify.NewBatch("", now)
		if _, err := school.Add(ctx, tx, notify.Notice{Kind: KindUndelivered, SubjectKind: notify.SubjectStudent, SubjectID: t.student, RelatedID: t.id,
			Params: notify.Params{Subject: t.leadName, After: strings.Join(still, ", ")}}, author); err != nil {
			return err
		}
		if err := school.Close(ctx, tx); err != nil {
			return err
		}
	}
	// The pages of whoever it reached now and of its author, whose *waits until* goes; a colleague it has not reached yet hears nothing.
	var scopes []string
	switch t.kind {
	case withOffice:
		scopes = append(scopes, scopeOffice)
	case withFinance:
		scopes = append(scopes, scopeFinance)
	}
	return announce(ctx, tx, now, t.id, &commv1.MessagesChanged{ThreadId: t.id}, append(due, author), scopes...)
}
