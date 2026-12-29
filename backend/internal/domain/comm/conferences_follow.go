package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The slots of a teacher follow the people, every morning until their day (REQ-CUST-COMM-006, -007), as an event does (later.go). A child
// who joins the class, the coachees or the offering can book, and its family is told. A child who left frees its slot. A guardian whose
// right ended reads nothing from that moment on (may_confer) and is taken off the conference; the other guardian and the teacher read
// that one parent does not come any more, not why. The slots of a teacher who left are taken back.

// JobFollowSeries looks at one series in the morning; its payload is the ID as a protobuf StringValue.
const JobFollowSeries = "comm.follow_conferences"

func followSeriesLater(ctx context.Context, tx pgx.Tx, now time.Time, id string, day time.Time) error {
	z := now.In(clock.Zurich)
	next := time.Date(z.Year(), z.Month(), z.Day()+1, followHour, 0, 0, 0, clock.Zurich)
	if dayOf(next).After(day) {
		return nil
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobFollowSeries, Payload: stringPayload(id), RunAt: next,
		IdempotencyKey: JobFollowSeries + ":" + id + ":" + iso(dayOf(next))})
}

func (s *Service) followSeriesJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		s.Log.Error("comm: a job cannot be read", "class", "payload")
		return nil
	}
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return s.followSeries(ctx, tx, s.Clock.Now(), id.GetValue()) }); err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

func (s *Service) followSeries(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	today := dayOf(now)
	// The slots first, in the order of every other command.
	ids, err := column(ctx, tx, `SELECT slot_id::text FROM conference_slots WHERE series_id = $1::uuid AND NOT removed AND lower(period) > $2 ORDER BY slot_id FOR UPDATE`, id, now)
	if err != nil || len(ids) == 0 {
		return err
	}
	all, err := slots(ctx, tx, ` WHERE s.slot_id = ANY($1::uuid[]) ORDER BY lower(s.period)`, ids)
	if err != nil {
		return err
	}
	if all[0].gone {
		_, err := endSlots(ctx, tx, now, "", ids, "")
		return err
	}
	var kind string
	var named []string
	if err := tx.QueryRow(ctx, `SELECT audience_kind, audience_ids::text[] FROM conference_series WHERE series_id = $1::uuid`, id).Scan(&kind, &named); err != nil {
		return err
	}
	joined, err := s.regroup(ctx, tx, now, id, all[0].teacher, audience{kind: audienceOf(kind), ids: named})
	if err != nil {
		return err
	}
	moved := len(joined) > 0
	if guardians, err := told(ctx, tx, today, joined); err != nil {
		return err
	} else if len(guardians) > 0 {
		var to []recipient
		for _, g := range guardians {
			to = append(to, recipient{user: g.user, student: g.student})
		}
		if err := send(ctx, tx, now, "", KindConferencesOpen, id, notify.Params{Subject: all[0].teacherName, After: iso(dayOf(all[0].from))}, oncePerPerson(to)); err != nil {
			return err
		}
	}
	booked, err := bookings(ctx, tx, today, `WHERE b.status = 'CONFIRMED' AND b.slot_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	left, err := column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid AND left_on IS NOT NULL`, id)
	if err != nil {
		return err
	}
	ended, err := followBooked(ctx, tx, now, booked, left)
	if err != nil {
		return err
	}
	if moved = moved || ended; moved {
		if err := conferencesLive(ctx, tx, now, id, all[0].teacher); err != nil {
			return err
		}
	}
	return followSeriesLater(ctx, tx, now, id, dayOf(all[0].from))
}

// followBooked ends the conferences about the children who left and takes the guardians whose right ended off the others. It returns whether anything changed.
func followBooked(ctx context.Context, tx pgx.Tx, now time.Time, booked []booking, left []string) (moved bool, err error) {
	stay, _, err := atSchool(ctx, tx, dayOf(now), left)
	if err != nil {
		return false, err
	}
	for _, b := range booked {
		switch {
		case slices.Contains(left, b.student) && !slices.Contains(stay, b.student):
			// The family reads that it is cancelled; the team reads the notice without a name, the only one of the two it could open. Who is both reads the first.
			var done bool
			if done, err = cancel(ctx, tx, now, b, "", false, ""); err != nil || !done {
				break
			}
			if err = tell(ctx, tx, now, "", KindConferenceOff, b.student, b.slot, "", b.users...); err == nil {
				err = tellStaff(ctx, tx, now, "", KindConferenceGone, b.slot.series, notify.Params{After: stamp(b.slot.from)},
					slices.DeleteFunc(slices.Clone(b.slot.people), func(u string) bool { return slices.Contains(b.users, u) })...)
			}
		case slices.Contains(left, b.student) || len(b.users) == 0:
			err = end(ctx, tx, now, b, "", false, "")
		case len(b.users) < len(b.all):
			if _, err = tx.Exec(ctx, `DELETE FROM conference_booking_attendees WHERE booking_id = $1::uuid AND NOT (user_id = ANY($2::uuid[]))`, b.id, b.users); err == nil {
				err = tell(ctx, tx, now, "", KindConferenceLeft, b.student, b.slot, "", append(slices.Clone(b.slot.people), b.users...)...)
			}
		default:
			continue
		}
		if err != nil {
			return moved, err
		}
		moved = true
	}
	return moved, nil
}

// regroup marks the children who left the audience and adds those who came; it returns the new ones.
func (s *Service) regroup(ctx context.Context, tx pgx.Tx, now time.Time, id, teacher string, a audience) ([]string, error) {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	of, err := column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	stay, undecided, err := atSchool(ctx, tx, dayOf(now), of)
	if err != nil {
		return nil, err
	}
	var here, joined []string
	if a.kind == toOffering {
		if joined, err = s.participants(ctx, tx, now, id, teacher, a.ids, false); err != nil {
			return nil, err
		}
		// An offering that is over keeps its children, so only who has left the school goes.
		here, err = column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid AND offerings <> '{}' AND student_id = ANY($2::uuid[])`,
			id, append([]string{}, append(stay, joined...)...))
	} else if here, err = a.students(ctx, tx, day, teacher); err == nil && len(here) == 0 {
		// Nobody at all: the new school year is not set up yet, and the slots stay with the children they have, but for who has left the school.
		undecided = stay
	}
	if err != nil {
		return nil, err
	}
	free, err := holidays(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	// In the holidays nobody has left, and in the new year nobody whose new class is not entered yet: she stays as she is.
	if !free {
		_, err = tx.Exec(ctx, `
			UPDATE conference_series_students SET left_on = CASE WHEN student_id = ANY($2::uuid[]) THEN NULL ELSE $3::date END
			WHERE series_id = $1::uuid AND (left_on IS NULL) <> (student_id = ANY($2::uuid[])) AND NOT (student_id = ANY($4::uuid[]) AND NOT student_id = ANY($2::uuid[]))`,
			id, append([]string{}, here...), iso(dayOf(now)), append([]string{}, undecided...))
		if err != nil {
			return nil, err
		}
	}
	if a.kind == toGroup || a.kind == toOffering {
		return joined, nil
	}
	return column(ctx, tx, `
		INSERT INTO conference_series_students (series_id, student_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING RETURNING student_id::text`, id, here)
}

// participants brings the children of the offerings of a series up to date: each knows which of them it is in. An offering that is over, or
// that the teacher handed over, has no participants to ask any more: its children keep it, so they keep their slots. It returns the new
// children. When a person offers the conferences everybody taking part comes (all); in the morning whoever does not take part for her family
// yet waits until it sees that (REQ-CUST-ACAD-104).
func (s *Service) participants(ctx context.Context, tx pgx.Tx, now time.Time, id, teacher string, offerings []string, all bool) ([]string, error) {
	groups, err := s.taught(ctx, tx, now, teacher)
	if err != nil {
		return nil, err
	}
	running, students, of, come := []string{}, []string{}, []string{}, []string{}
	for _, g := range groups {
		if slices.Contains(offerings, g.ID) {
			running = append(running, g.ID)
			for _, x := range g.Students {
				students, of = append(students, x), append(of, g.ID)
			}
			if all {
				come = append(come, g.Students...)
			} else {
				come = append(come, toldOf(g)...)
			}
		}
	}
	joined, err := column(ctx, tx, `
		INSERT INTO conference_series_students (series_id, student_id) SELECT DISTINCT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING RETURNING student_id::text`, id, come)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE conference_series_students x SET offerings = ARRAY(SELECT o FROM unnest(x.offerings) o WHERE NOT o = ANY($2::uuid[]))
			|| ARRAY(SELECT m.offering FROM unnest($3::uuid[], $4::uuid[]) m(student, offering) WHERE m.student = x.student_id)
		WHERE x.series_id = $1::uuid`, id, running, students, of)
	return joined, err
}
