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

// An appointment follows the people, every morning until its day (REQ-CUST-COMM-006, -007), as an event does (later.go). A child who left
// the school frees it. A guardian whose right ended reads nothing from that moment on (may_confer) and is taken off the conference; the
// other guardian and the teacher read that one parent does not come any more, not why. That of a teacher who left is taken back.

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
	// The slot first, in the order of every other command.
	ids, err := column(ctx, tx, `SELECT slot_id::text FROM conference_slots WHERE series_id = $1::uuid AND NOT removed AND lower(period) > $2 FOR UPDATE`, id, now)
	if err != nil || len(ids) == 0 {
		return err
	}
	all, err := slots(ctx, tx, ` WHERE s.slot_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	x := all[0]
	booked, err := bookings(ctx, tx, today, `WHERE b.status = 'CONFIRMED' AND b.slot_id = $1::uuid`, x.id)
	if err != nil {
		return err
	}
	if x.gone {
		if _, err := tx.Exec(ctx, `UPDATE conference_slots SET removed = true WHERE slot_id = $1::uuid`, x.id); err != nil {
			return err
		}
		for _, b := range booked {
			if err := end(ctx, tx, now, b, "", true, ""); err != nil {
				return err
			}
		}
		return conferencesLive(ctx, tx, now, id, x.teacher)
	}
	of, err := column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid`, id)
	if err != nil {
		return err
	}
	stay, _, err := atSchool(ctx, tx, today, of)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(of, func(student string) bool { return slices.Contains(stay, student) })
	tag, err := tx.Exec(ctx, `
		UPDATE conference_series_students SET left_on = CASE WHEN student_id = ANY($2::uuid[]) THEN $3::date END
		WHERE series_id = $1::uuid AND (left_on IS NOT NULL) <> (student_id = ANY($2::uuid[]))`, id, append([]string{}, left...), iso(today))
	if err != nil {
		return err
	}
	ended, err := followBooked(ctx, tx, now, booked, left)
	if err != nil {
		return err
	}
	if ended || tag.RowsAffected() > 0 {
		if err := conferencesLive(ctx, tx, now, id, x.teacher); err != nil {
			return err
		}
	}
	return followSeriesLater(ctx, tx, now, id, dayOf(x.from))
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
