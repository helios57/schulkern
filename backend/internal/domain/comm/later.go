package comm

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
)

// An event that is still to come follows its audience (REQ-CUST-COMM-001): a child who joins the class, the level, the school or the
// coachees gets it with a notice and the normal deadline. A letter stays with the children it reached. Whoever left is told nothing any
// more, of a letter once she left the school, of an event also once she left the group, unless she is registered. The group can change on
// many ways (an import, a move, a new coach, a new school year), so the event looks itself: every morning, and before each change.

// JobFollow looks at one event in the morning; its payload is the ID as a protobuf StringValue.
const JobFollow = "comm.follow"

// followHour is when the job runs, in Zurich: before the families read their emails.
const followHour = 5

// stringPayload is the payload of the jobs that name one thing.
func stringPayload(text string) []byte {
	b, _ := proto.Marshal(wrapperspb.String(text)) // a string always marshals
	return b
}

// followLater queues the next look at an event, once per morning, until its day.
func followLater(ctx context.Context, tx pgx.Tx, now time.Time, a record) error {
	z := now.In(clock.Zurich)
	next := time.Date(z.Year(), z.Month(), z.Day()+1, followHour, 0, 0, 0, clock.Zurich)
	if !a.follows(dayOf(next)) || a.state != published {
		return nil
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobFollow, Payload: stringPayload(a.id), RunAt: next,
		IdempotencyKey: JobFollow + ":" + a.id + ":" + iso(dayOf(next))})
}

// follows reports whether an announcement still takes children who join its audience: an event until its day, a consent form until its last
// day for an answer.
func (a record) follows(today time.Time) bool {
	return (a.kind == event && !a.overOn(today)) || (a.kind == consent && !a.answerUntil.Before(today))
}

// tellNew tells the families of an announcement they did not have before. For a consent form only whoever may consent reads that an answer is
// needed; everybody else reads that there is something new.
func (a record) tellNew(ctx context.Context, tx pgx.Tx, now time.Time, actor string, to []recipient) error {
	if a.kind != consent {
		return send(ctx, tx, now, actor, KindPublished, a.id, a.news(dayOf(now)), oncePerPerson(to))
	}
	answer, err := unanswered(ctx, tx, now, a.id)
	if err != nil {
		return err
	}
	asked := slices.DeleteFunc(slices.Clone(answer), func(r recipient) bool {
		return !slices.ContainsFunc(to, func(x recipient) bool { return x.student == r.student })
	})
	others := slices.DeleteFunc(slices.Clone(to), func(r recipient) bool {
		return slices.ContainsFunc(asked, func(x recipient) bool { return x.user == r.user })
	})
	if err := send(ctx, tx, now, actor, KindPublished, a.id, a.news(dayOf(now)), oncePerPerson(asked)); err != nil {
		return err
	}
	return send(ctx, tx, now, actor, KindPublished, a.id, notify.Params{Subject: a.title}, oncePerPerson(others))
}

// followJob is the look in the morning.
func (s *Service) followJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		s.Log.Error("comm: a job cannot be read", "class", "payload")
		return nil
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		rows, err := tx.Query(ctx, selectRecord+` WHERE a.announcement_id = $1::uuid AND a.state = 'PUBLISHED' FOR UPDATE OF a`, id.GetValue())
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanRecord)
		if err != nil || len(list) == 0 {
			return err
		}
		if err := s.follow(ctx, tx, now, list[0], true); err != nil {
			return err
		}
		return followLater(ctx, tx, now, list[0])
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

// atSchool are those of the students who have not left the school. undecided are the ones who are not in the new school year yet, so that nobody can tell
// whether they are still in a class, a level or among somebody's coachees (attending.At).
func atSchool(ctx context.Context, tx pgx.Tx, today time.Time, students []string) (stay, undecided []string, err error) {
	if len(students) == 0 {
		return nil, nil, nil
	}
	here, left, err := attending.At(ctx, tx, today, students...)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range students {
		if _, gone := left[id]; gone {
			continue
		}
		stay = append(stay, id)
		if on, ok := here[id]; ok && !on.Equal(today) {
			undecided = append(undecided, id)
		}
	}
	return stay, undecided, nil
}

// follow brings the children of a published announcement up to date. With join a child who came to the audience of an event that is
// still to come gets it, with a notice, once its family sees that it takes part (REQ-CUST-ACAD-104); the caller holds the lock of the announcement.
func (s *Service) follow(ctx context.Context, tx pgx.Tx, now time.Time, a record, join bool) error {
	today := dayOf(now)
	reached, err := column(ctx, tx, `SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid`, a.id)
	if err != nil {
		return err
	}
	stay, undecided, err := atSchool(ctx, tx, today, reached)
	if err != nil {
		return err
	}
	moves := a.follows(today) && a.audience != audienceNames[toGroup]
	// running: every offering it was sent to is still held. When one is over nobody can tell who left it, so nobody has.
	running := true
	var here, coming []string // who is in it, and whose family can get it now
	if moves {
		day, err := schoolDay(ctx, tx, today)
		if err != nil {
			return err
		}
		if a.audience != audienceNames[toOffering] {
			here, err = (audience{kind: audienceOf(a.audience), ids: a.ids}).students(ctx, tx, day, a.author)
			coming = here
		} else {
			// Whoever teaches it: the event is the offering's until the offering is over, also when its author gave the lesson to a colleague.
			_, here, coming, running, err = s.chosen(ctx, tx, now, "", a.ids)
		}
		if err != nil {
			return err
		}
	}
	// Nobody at all means that the new school year is not set up yet, or that a class lost its author: the event stays with the children it has. In the
	// holidays nobody has left the group, and in the new year nobody whose new class is not entered yet.
	free, err := holidays(ctx, tx, today)
	if err != nil {
		return err
	}
	if len(here) > 0 && !free && running {
		registered, err := column(ctx, tx, `
			SELECT student_id::text FROM announcement_responses WHERE announcement_id = $1::uuid AND coming`, a.id)
		if err != nil {
			return err
		}
		stay = slices.DeleteFunc(stay, func(id string) bool {
			return !slices.Contains(here, id) && !slices.Contains(registered, id) && !slices.Contains(undecided, id)
		})
	}
	if moves {
		// Whoever left it before stays away until she is in it again.
		gone, err := column(ctx, tx, `SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid AND left_on IS NOT NULL`, a.id)
		if err != nil {
			return err
		}
		stay = slices.DeleteFunc(stay, func(id string) bool { return slices.Contains(gone, id) && !slices.Contains(here, id) })
	}
	if _, err := tx.Exec(ctx, `
		UPDATE announcement_students SET left_on = CASE WHEN student_id = ANY($2::uuid[]) THEN NULL ELSE $3::date END
		WHERE announcement_id = $1::uuid AND (left_on IS NULL) <> (student_id = ANY($2::uuid[]))`, a.id, append([]string{}, stay...), iso(today)); err != nil {
		return err
	}
	if a.kind == consent {
		// A guardian who may not consent any more decides nothing any more.
		if err := settleForm(ctx, tx, now, a, true); err != nil {
			return err
		}
	}
	// A request after the deadline whose child left, or whose guardian lost custody, has nobody to answer for any more.
	if s.overrides() != nil {
		closed, err := s.overrides().CloseWithout(ctx, tx, now, KindLate, a.id, func(person, student string) (ok bool, err error) {
			if !slices.Contains(stay, student) {
				return false, nil
			}
			kids, err := family(ctx, tx, today, person)
			return kids[student].custody, err
		})
		if err != nil {
			return err
		}
		if err := s.tellClosed(ctx, tx, now, a, closed, stay); err != nil {
			return err
		}
	}
	if !join || len(coming) == 0 {
		return nil
	}
	joined, err := column(ctx, tx, `
		INSERT INTO announcement_students (announcement_id, student_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING RETURNING student_id::text`, a.id, coming)
	if err != nil || len(joined) == 0 {
		return err
	}
	to, err := familyOf(ctx, tx, today, joined)
	if err != nil {
		return err
	}
	if err := a.tellNew(ctx, tx, now, "", to); err != nil {
		return err
	}
	return s.changed(ctx, tx, now, a)
}

// tellClosed tells whoever asked after the deadline that her request closed by itself, and why; the open pages of the announcement follow.
func (s *Service) tellClosed(ctx context.Context, tx pgx.Tx, now time.Time, a record, closed []override.Asked, stay []string) error {
	if len(closed) == 0 {
		return nil
	}
	batch := notify.NewBatch("", now)
	for _, x := range closed {
		if kids, err := family(ctx, tx, dayOf(now), x.Person); err != nil {
			return err
		} else if _, hers := kids[x.Student]; !hers {
			// She has no link to the child any more, and nobody is told about something she may not see.
			continue
		}
		why := "right"
		if !slices.Contains(stay, x.Student) {
			why = "left"
		}
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindLateClosed, SubjectKind: notify.SubjectStudent, SubjectID: x.Student, RelatedID: a.id,
			Params: notify.Params{Before: why, After: a.title}}, x.Person); err != nil {
			return err
		}
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	return s.changed(ctx, tx, now, a)
}

// news are the parameters of the notice of an announcement: its title, the day and, while it runs, the deadline.
func (a record) news(today time.Time) notify.Params {
	x := notify.Params{Subject: a.title, After: dayText(a.day)}
	if !a.lateOn(today) {
		x.From = dayText(cmp.Or(a.until, a.answerUntil))
	}
	return x
}
