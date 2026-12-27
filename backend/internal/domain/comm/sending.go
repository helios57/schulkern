package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// A sending tells many people one thing (slice 8A.1; PROFILES §3, *Changes and who is informed*): a published announcement, a
// reminder, a change. Who is told is fixed in the transaction of the change; the notices are written by a background job, a few people
// per transaction. The job marks each recipient in the transaction that writes her notice, so a restart goes on where it stopped and
// nobody is told twice.

// JobSend is the job of one sending; its payload is the ID as a protobuf StringValue.
const JobSend = "comm.send"

// sendStep is how many people one transaction of the job tells.
const sendStep = 25

// recipient is a person told, with the student the notice is about: she reads it only while she may see that student.
type recipient struct{ user, student string }

// send fixes the recipients and queues the job, in the transaction of the change. The person who made the change is left out by the
// notice itself (notify.Batch).
func send(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, related string, params notify.Params, to []recipient) error {
	if len(to) == 0 {
		return nil
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO comm_sendings (kind, related_id, actor_user_id, params, created_at) VALUES ($1, $2::uuid, NULLIF($3, '')::uuid, $4, $5)
		RETURNING sending_id::text`, kind, related, actor, params.Marshal(), now).Scan(&id); err != nil {
		return err
	}
	users, students := make([]string, len(to)), make([]string, len(to))
	for i, r := range to {
		users[i], students[i] = r.user, r.student
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO comm_sending_recipients (sending_id, user_id, student_id)
		SELECT $1::uuid, u, s FROM unnest($2::uuid[], $3::uuid[]) r(u, s) ON CONFLICT DO NOTHING`, id, users, students); err != nil {
		return err
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobSend, Payload: stringPayload(id), IdempotencyKey: JobSend + ":" + id})
}

// sendJob tells the recipients that are still open, step by step.
func (s *Service) sendJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		// Trying again cannot help; the job ends here.
		s.Log.Error("comm: a sending job cannot be read", "class", "payload")
		return nil
	}
	for {
		n, err := s.sendSome(ctx, id.GetValue())
		if err != nil {
			return jobs.Classify("database", err)
		}
		if n == 0 {
			return nil
		}
	}
}

// sendSome tells the next people of a sending in one transaction and returns how many there were. All rows of a person are in one
// step, so she gets one email however many of her children it is about.
func (s *Service) sendSome(ctx context.Context, id string) (n int, err error) {
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		// The sending is locked, so two runs of the job (one that was given up as lost) never tell the same people.
		var kind, related, actor string
		var raw []byte
		if err := tx.QueryRow(ctx, `
			SELECT kind, related_id::text, coalesce(actor_user_id::text, ''), params FROM comm_sendings WHERE sending_id = $1::uuid FOR UPDATE`, id).
			Scan(&kind, &related, &actor, &raw); err != nil {
			return err
		}
		params, err := notify.ParseParams(raw)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT user_id::text, student_id::text FROM comm_sending_recipients
			WHERE sending_id = $1::uuid AND sent_at IS NULL AND user_id IN (
				SELECT DISTINCT user_id FROM comm_sending_recipients WHERE sending_id = $1::uuid AND sent_at IS NULL ORDER BY user_id LIMIT $2)
			ORDER BY student_id, user_id`, id, sendStep)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x recipient, err error) {
			err = r.Scan(&x.user, &x.student)
			return x, err
		})
		if err != nil || len(list) == 0 {
			return err
		}
		n = len(list)
		now := s.Clock.Now()
		taken := make([]string, n)
		for i, r := range list {
			taken[i] = r.user
		}
		if list, err = stillTold(ctx, tx, now, kind, related, list); err != nil {
			return err
		}
		batch := notify.NewBatch(actor, now)
		users := make([]string, 0, len(list))
		for i := 0; i < len(list); {
			from, student := i, list[i].student
			for ; i < len(list) && list[i].student == student; i++ {
				users = append(users, list[i].user)
			}
			if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: related, Params: params},
				users[from:i]...); err != nil {
				return err
			}
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE comm_sending_recipients SET sent_at = $2 WHERE sending_id = $1::uuid AND user_id = ANY($3::uuid[]) AND sent_at IS NULL`, id, now, taken)
		return err
	})
	return n, err
}

// stillTold checks the recipients again before they are told, because the job may run late (a restart, a long queue): nobody hears of an
// announcement that was cancelled meanwhile, a guardian whose link ended or whose child left is not told, and a household that has read
// an announcement since is not reminded.
func stillTold(ctx context.Context, tx pgx.Tx, now time.Time, kind, related string, list []recipient) ([]recipient, error) {
	students := make([]string, len(list))
	for i, r := range list {
		students[i] = r.student
	}
	family, err := familyOf(ctx, tx, dayOf(now), students)
	if err != nil {
		return nil, err
	}
	if kind == KindConferencesOpen {
		// Who comes from the school is told too.
		teachers, err := column(ctx, tx, `SELECT user_id::text FROM conference_people($1::uuid)`, related)
		return slices.DeleteFunc(list, func(r recipient) bool { return !slices.Contains(family, r) && !slices.Contains(teachers, r.user) }), err
	}
	if kind == KindPhotoAsk {
		may, err := consenting(ctx, tx, now, students)
		return slices.DeleteFunc(list, func(r recipient) bool { return !slices.Contains(may, r) }), err
	}
	if kind == KindPhoneEntry {
		return slices.DeleteFunc(list, func(r recipient) bool { return !slices.Contains(family, r) }), nil
	}
	var off, form, questions bool
	if err := tx.QueryRow(ctx, `SELECT state = 'CANCELLED', kind = 'CONSENT', kind = 'REQUEST' FROM announcements WHERE announcement_id = $1::uuid`, related).Scan(&off, &form, &questions); err != nil {
		return nil, err
	}
	if off && kind != KindCancelled {
		return nil, nil
	}
	if questions {
		// Whoever has answered meanwhile is asked nothing any more; that it is taken back, and that the school entered an answer, every family of it hears.
		families, err := missingFamilies(ctx, tx, now, related, nil)
		if kind == KindCancelled || kind == KindRequestFilled {
			families, err = askedFamilies(ctx, tx, now, related, nil)
		}
		may := reachable(families)
		return slices.DeleteFunc(list, func(r recipient) bool {
			return !slices.ContainsFunc(may, func(x recipient) bool { return x.user == r.user })
		}), err
	}
	here, err := column(ctx, tx, `SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid AND left_on IS NULL`, related)
	if err != nil {
		return nil, err
	}
	if form && kind != KindCancelled {
		// Whoever may consent is asked while there is no answer, also when she has neither custody nor the academic view.
		open, err := unanswered(ctx, tx, now, related)
		if err != nil || kind != KindPublished {
			return slices.DeleteFunc(list, func(r recipient) bool { return !slices.Contains(open, r) }), err
		}
		family = append(family, open...)
	}
	var read []recipient
	if kind == KindReminder {
		all, err := households(ctx, tx, dayOf(now), []string{related}, nil)
		if err != nil {
			return nil, err
		}
		for _, h := range all[related] {
			if h.read != nil {
				read = append(read, h.to...)
			}
		}
	}
	return slices.DeleteFunc(list, func(r recipient) bool {
		return !slices.Contains(family, r) || !slices.Contains(here, r.student) || slices.Contains(read, r)
	}), nil
}

// familyOf are the recipients of a notice about students: their guardians who are told (custody or academic view, never
// information-only) and the students with a login, once per child.
func familyOf(ctx context.Context, tx pgx.Tx, today time.Time, students []string) ([]recipient, error) {
	guardians, err := told(ctx, tx, today, students)
	if err != nil {
		return nil, err
	}
	own, err := logins(ctx, tx, students)
	if err != nil {
		return nil, err
	}
	out := make([]recipient, 0, len(guardians)+len(own))
	for _, g := range guardians {
		out = append(out, recipient{user: g.user, student: g.student})
	}
	for _, student := range keys(own) {
		out = append(out, recipient{user: own[student], student: student})
	}
	return out, nil
}

// oncePerPerson keeps the first row of each person: a notice that names no child goes once per person.
func oncePerPerson(list []recipient) []recipient {
	seen := map[string]bool{}
	out := list[:0]
	for _, r := range list {
		if !seen[r.user] {
			seen[r.user] = true
			out = append(out, r)
		}
	}
	return out
}
