package comm

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// How a message reaches the people it is for (REQ-CUST-COMM-003, -004, -014). Everyone has a row with who reads it on her place and when; for a
// teacher both come from arrivalOf. They are looked at again when the message arrives, and when an absence or an account changes meanwhile, so
// a message goes to whoever reads then and is never lost between two.

// say stores a message, plans where it arrives, and tells those it reaches now.
func (s *Service) say(ctx context.Context, tx pgx.Tx, b inbox, t thread, text string, files []string) (string, error) {
	o, err := s.otherSide(ctx, tx, b, t)
	if err != nil {
		return "", err
	}
	if o.closed != commv1.ThreadClosed_THREAD_CLOSED_UNSPECIFIED {
		return "", refused(closedReasons[o.closed])
	}
	var id string
	asFamily := b.asFamily(t)
	if err := tx.QueryRow(ctx, `
		INSERT INTO messages (thread_id, author_user_id, from_family, body, urgent, sent_at, for_user_id) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, NULLIF($7, '')::uuid)
		RETURNING message_id::text`, t.id, b.p.UserID, asFamily, text, asFamily && t.kind == withDuty, b.now, t.cover).Scan(&id); err != nil {
		return "", err
	}
	if err := messageFiles.give(ctx, tx, b.p, id, files); err != nil {
		return "", err
	}
	for _, p := range o.places {
		if p.teacher == b.p.UserID || p.reader == b.p.UserID {
			continue // she wrote it, or it was written on her place
		}
		if _, err := tx.Exec(ctx, `INSERT INTO message_deliveries (message_id, seat_user_id, user_id, deliver_at, waits) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5)`, id, p.teacher, p.reader, p.at, p.waits != nil); err != nil {
			return "", err
		}
		if err := s.planned(ctx, tx, b.now, t, id, asFamily, p.arrival); err != nil {
			return "", err
		}
	}
	for _, user := range o.others {
		if _, err := tx.Exec(ctx, `INSERT INTO message_deliveries (message_id, seat_user_id, user_id, deliver_at) VALUES ($1::uuid, $2::uuid, $2::uuid, $3) ON CONFLICT DO NOTHING`, id, user, b.now); err != nil {
			return "", err
		}
	}
	if err := s.deliver(ctx, tx, b.now, id, false); err != nil || !asFamily {
		return id, err
	}
	for _, p := range o.places {
		if p.standsIn() {
			if err := s.autoReply(ctx, tx, b.now, t, id, p.seat); err != nil {
				return "", err
			}
		}
	}
	return id, nil
}

// planned sees to it that a message that arrives later is looked at then, and that a teacher who is away learns that it waits for her because
// her stand-in cannot read it, once in an absence.
func (s *Service) planned(ctx context.Context, tx pgx.Tx, now time.Time, t thread, id string, fromFamily bool, a arrival) error {
	if a.at.After(now) {
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobDeliver, Payload: stringPayload(id), RunAt: a.at,
			IdempotencyKey: JobDeliver + ":" + id + ":" + strconv.FormatInt(a.at.Unix(), 10)}); err != nil {
			return err
		}
	}
	if a.waits == nil || a.standsIn() || !fromFamily {
		return nil // nobody waits for her: her stand-in reads it, now or when she is back herself
	}
	tag, err := tx.Exec(ctx, `UPDATE out_of_office SET waits_told_at = $2 WHERE absence_id = $1::uuid AND waits_told_at IS NULL`, a.waits.id, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return tellOne(ctx, tx, now, "", KindWaits, a.teacher, notify.Params{After: a.waits.days()})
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
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return s.deliver(ctx, tx, s.Clock.Now(), id.GetValue(), false) }); err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

// replan looks again at every message that has not arrived yet with these teachers, or with those for whom they stand in.
func (s *Service) replan(ctx context.Context, tx pgx.Tx, now time.Time, teachers ...string) error {
	ids, err := column(ctx, tx, `
		SELECT DISTINCT d.message_id::text FROM message_deliveries d WHERE d.told_at IS NULL AND (d.user_id = ANY($1::uuid[]) OR d.seat_user_id = ANY($1::uuid[])
		   OR d.seat_user_id IN (SELECT o.user_id FROM out_of_office o WHERE o.delegate_user_id = ANY($1::uuid[]) AND upper(o.period) > $2::date)) ORDER BY 1`, teachers, iso(dayOf(now)))
	for _, id := range ids {
		if err := s.deliver(ctx, tx, now, id, true); err != nil {
			return err
		}
	}
	return err
}

// row is a message on the place of a person.
type row struct {
	seat, user string
	at         time.Time
}

// deliver tells everyone a message has reached by now and who was not told yet; with again it also looks again at the places it has not reached.
// The rows are locked, so two runs tell nobody twice. Who reads on the place of a teacher is asked now: she herself, her stand-in, or nobody
// because she does not teach the child any more, and then the family learns it at once.
func (s *Service) deliver(ctx context.Context, tx pgx.Tx, now time.Time, id string, again bool) error {
	rows, err := tx.Query(ctx, `
		SELECT seat_user_id::text, user_id::text, deliver_at FROM message_deliveries WHERE message_id = $1::uuid AND told_at IS NULL AND ($3 OR deliver_at <= $2)
		ORDER BY seat_user_id FOR UPDATE`, id, now, again)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) { return x, r.Scan(&x.seat, &x.user, &x.at) })
	if err != nil || len(due) == 0 {
		return err
	}
	var t thread
	var author string
	var urgent, fromFamily, automatic bool
	if err := tx.QueryRow(ctx, `
		SELECT t.thread_id::text, t.student_id::text, t.kind, t.family_user_id::text, coalesce(l.user_id::text, ''), coalesce(lu.first_name || ' ' || lu.last_name, ''),
		       coalesce(m.author_user_id::text, ''), m.urgent, m.from_family, m.automatic
		FROM messages m JOIN threads t USING (thread_id) LEFT JOIN thread_participants l ON l.thread_id = t.thread_id AND l.leads LEFT JOIN users lu ON lu.user_id = l.user_id
		WHERE m.message_id = $1::uuid`, id).Scan(&t.id, &t.student, &t.kind, &t.familyUser, &t.lead, &t.leadName, &author, &urgent, &fromFamily, &automatic); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the child or the guardian was deleted, and the conversation with her
		}
		return err
	}
	in, err := column(ctx, tx, `SELECT user_id::text FROM thread_participants WHERE thread_id = $1::uuid`, t.id)
	if err != nil {
		return err
	}
	places, err := s.placesOf(ctx, tx, now, t)
	if err != nil {
		return err
	}
	there, err := familyThere(ctx, tx, dayOf(now), t)
	if err != nil {
		return err
	}
	// told are the people who get the notice now, each with the teacher she reads for; settled are the places that need no other look.
	told, settled := map[string]string{}, []string{}
	var changed []string
	var answers []seat
	missed := false
	for _, x := range due {
		i := slices.IndexFunc(places, func(p place) bool { return p.teacher == x.seat })
		switch {
		case i < 0 && slices.Contains(in, x.seat):
			missed = missed || x.seat == t.lead
		case i < 0:
			if x.user != t.familyUser || there {
				told[x.user] = ""
			}
		default:
			p := places[i]
			if p.reader == x.user && p.waits == nil && !x.at.After(now) {
				p.at = x.at // the time she was promised, also when she has changed her quiet hours since
			}
			if p.reader != x.user || !p.at.Equal(x.at) {
				if _, err := tx.Exec(ctx, `UPDATE message_deliveries SET user_id = $3::uuid, deliver_at = $4, waits = $5 WHERE message_id = $1::uuid AND seat_user_id = $2::uuid`, id, x.seat, p.reader, p.at, p.waits != nil); err != nil {
					return err
				}
				// The automatic answer to it goes with it: nobody reads the one without the other.
				if _, err := tx.Exec(ctx, `
					UPDATE message_deliveries d SET user_id = $3::uuid, deliver_at = $4 FROM messages m
					WHERE m.message_id = d.message_id AND m.thread_id = $1::uuid AND m.automatic AND d.seat_user_id = $2::uuid AND d.deliver_at = $5`, t.id, x.seat, p.reader, p.at, x.at); err != nil {
					return err
				}
				if err := s.planned(ctx, tx, now, t, id, fromFamily, p.arrival); err != nil {
					return err
				}
				changed = append(changed, x.user)
			}
			if p.standsIn() && fromFamily {
				answers = append(answers, p.seat)
			}
			if p.at.After(now) {
				continue
			}
			if p.reader != author {
				if _, has := told[p.reader]; !has || p.reader == p.teacher {
					told[p.reader] = ""
					if p.standsIn() {
						told[p.reader] = p.teacherName
					}
				}
			}
		}
		settled = append(settled, x.seat)
		changed = append(changed, x.user)
	}
	// Whoever has it on another place already was told.
	before, err := column(ctx, tx, `SELECT DISTINCT user_id::text FROM message_deliveries WHERE message_id = $1::uuid AND told_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	for _, user := range before {
		delete(told, user)
	}
	if err := s.tell(ctx, tx, now, t, author, urgent, told); err != nil {
		return err
	}
	if fromFamily && missed {
		var still []string
		for _, p := range places {
			still = append(still, p.teacherName)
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
	if _, err := tx.Exec(ctx, `UPDATE message_deliveries SET told_at = $2 WHERE message_id = $1::uuid AND seat_user_id = ANY($3::uuid[])`, id, now, settled); err != nil {
		return err
	}
	for _, x := range answers {
		if err := s.autoReply(ctx, tx, now, t, id, x); err != nil {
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
	return announce(ctx, tx, now, t.id, &commv1.MessagesChanged{ThreadId: t.id}, slices.Concat(changed, keys(told), []string{author}), scopes...)
}

// tell writes the notices of a message that has arrived; told says for whom a person reads it, "" for herself.
func (s *Service) tell(ctx context.Context, tx pgx.Tx, now time.Time, t thread, author string, urgent bool, told map[string]string) error {
	batch := notify.NewBatch(author, now)
	for _, user := range keys(told) {
		n := notify.Notice{Kind: KindMessage, SubjectKind: notify.SubjectStudent, SubjectID: t.student, RelatedID: t.id}
		switch {
		case urgent:
			n.Kind = KindUrgent
		case told[user] != "":
			// Her right ends with the absence, so this one leads to her messages and not to the conversation.
			n.Kind, n.Params.Subject = KindMessageFor, told[user]
		}
		if user != t.familyUser && (t.kind == withFinance || t.kind == withDuty) {
			// Finance and whoever is on duty see no student in their notices (authz.SeesStudent), so theirs name none.
			n.SubjectKind, n.SubjectID = notify.SubjectAccount, user
		}
		if _, err := batch.Add(ctx, tx, n, user); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}
