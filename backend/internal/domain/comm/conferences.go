package comm

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// ConferenceService implements the service of the same name (slice 8A.6).
type ConferenceService struct {
	commv1.UnimplementedConferenceServiceServer
	*Service
}

// The notices of the conferences (PROFILES §3). After is the time "2026-10-07 16:00", Subject the teacher.
const (
	// KindConferencesOpen tells the guardians that they can book (After the day, Message).
	KindConferencesOpen = "comm.conferences_open"
	// KindConferenceBooked and KindConferenceJoined tell the teacher, a joining also the guardian booked already.
	KindConferenceBooked = "comm.conference_booked"
	KindConferenceJoined = "comm.conference_joined"
	// KindConferenceLeft: one of two parents does not come any more (she signed off, or her right ended), the conference stays.
	KindConferenceLeft = "comm.conference_left"
	// KindConferenceOff: a conference is cancelled, told to the other side.
	KindConferenceOff = "comm.conference_off"
	// KindConferenceDayOff: several conferences of one person went with a cancelled day (Subject the teacher, After the day, Before which:
	// the child and the time of each).
	KindConferenceDayOff = "comm.conference_day_off"
	// KindConferenceMoved: a guardian moved the conference (From the old time, After the new one).
	KindConferenceMoved = "comm.conference_moved"
	// KindConferenceEntered: the teacher or the office entered the family.
	KindConferenceEntered = "comm.conference_entered"

	// The notices of a round (slice 9B.40). Before says how it is held: "all", "assign" (for all, and the program assigns a slot) or "free".
	// KindConferenceInvited invites a family (Subject the round, After its day, Until the last day to choose); KindConferenceReminder reminds it (Until, Message
	// the school's text).
	KindConferenceInvited  = "comm.conference_invited"
	KindConferenceReminder = "comm.conference_reminder"
	// KindConferenceAssigned: the program assigned a slot; KindConferenceConfirmed: when a conference is and with whom, also after another team; KindConferenceWithout: somebody does
	// not come to it any more.
	KindConferenceAssigned  = "comm.conference_assigned"
	KindConferenceConfirmed = "comm.conference_confirmed"
	KindConferenceWithout   = "comm.conference_without"
	// KindConferenceAgain and KindConferenceDeclined ask a family once more (Until): its slot is gone (After), or there is no other date.
	KindConferenceAgain    = "comm.conference_again"
	KindConferenceDeclined = "comm.conference_declined"
	// KindConferenceOther and KindConferenceNone tell the coach what a family answered.
	KindConferenceOther = "comm.conference_other"
	KindConferenceNone  = "comm.conference_none"
	// KindConferenceUnplaced tells the school admins that there was no free time (Subject the round, After for how many); KindConferenceRound tells the teams of a
	// round (Subject, After its day, Before "" when it is made, "open" and "settled").
	KindConferenceUnplaced = "comm.conference_unplaced"
	KindConferenceRound    = "comm.conference_round"
	// KindConferenceUnstaffed tells the school admins that nobody of a team is left (Subject the round, Before who it was, After for how many children).
	KindConferenceUnstaffed = "comm.conference_unstaffed"
	// KindConferenceGone tells whoever comes from the school that a conference is off because the child has left (After the time): staff read nothing about
	// a child who is not at the school any more, so it names none.
	KindConferenceGone = "comm.conference_gone"
)

// The limits of a series and of a note.
const (
	maxSlots = 40
	maxNote  = 200
)

// stamp and readStamp are a time in a notice.
const stampLayout = "2006-01-02 15:04"

func stamp(t time.Time) string { return t.In(clock.Zurich).Format(stampLayout) }

func hourOf(t time.Time) string { return t.In(clock.Zurich).Format("15:04") }

// slot is a slot with its series and its booking, if any.
type slot struct {
	id, series, teacher string
	// teacherName are the names of all who come from the school, people their accounts, the teacher first.
	teacherName string
	people      []string
	// round is the round the slot counts for, grouped whether it is one of the round itself; busy: somebody of its team is taken at that time.
	round             string
	grouped, busy     bool
	from, to          time.Time
	removed, separate bool
	gone              bool // the teacher left or teaches no more, of a round nobody of the team is left
	room              string
	booking           string // the confirmed one
}

// teamTaken is whether somebody of the team of a slot (w.ids) is somewhere else at that time: in another conference or blocked, or in one as a parent.
const teamTaken = `(EXISTS (SELECT 1 FROM conference_busy y WHERE y.user_id = ANY(w.ids::uuid[]) AND y.period && s.period AND y.slot_id IS DISTINCT FROM s.slot_id)
	OR EXISTS (SELECT 1 FROM conference_booking_attendees ba JOIN conference_bookings bo USING (booking_id) JOIN conference_slots bs ON bs.slot_id = bo.slot_id
	           WHERE ba.user_id = ANY(w.ids::uuid[]) AND bo.status = 'CONFIRMED' AND bo.slot_id <> s.slot_id AND bs.period && s.period))`

func (x slot) begun(now time.Time) bool { return !x.from.After(now) }

const selectSlot = `
	SELECT s.slot_id::text, s.series_id::text, s.teacher_user_id::text, w.names, w.ids, lower(s.period), upper(s.period), s.removed,
	       c.separate_parents, coalesce(r.name, ''), coalesce(b.booking_id::text, ''), coalesce(c.round_id::text, ''), c.group_id IS NOT NULL,
	       c.group_id IS NOT NULL AND ` + teamTaken + `,
	       CASE WHEN c.group_id IS NULL THEN u.status = 'LOCKED' OR u.roles & 4 = 0 ELSE NOT w.works END
	FROM conference_slots s JOIN conference_series c USING (series_id) JOIN users u ON u.user_id = s.teacher_user_id
	CROSS JOIN LATERAL (SELECT coalesce(string_agg(m.first_name || ' ' || m.last_name, ', ' ORDER BY p.place, m.user_id), '') AS names,
	                           coalesce(array_agg(m.user_id::text ORDER BY p.place, m.user_id), '{}') AS ids, coalesce(bool_or(m.status <> 'LOCKED'), false) AS works
	                    FROM conference_people(c.series_id) p JOIN users m ON m.user_id = p.user_id) w
	LEFT JOIN rooms r ON r.room_id = c.room_id LEFT JOIN conference_bookings b ON b.slot_id = s.slot_id AND b.status = 'CONFIRMED'`

func slots(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]slot, error) {
	rows, err := tx.Query(ctx, selectSlot+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x slot, err error) {
		err = r.Scan(&x.id, &x.series, &x.teacher, &x.teacherName, &x.people, &x.from, &x.to, &x.removed, &x.separate, &x.room, &x.booking, &x.round, &x.grouped, &x.busy, &x.gone)
		return x, err
	})
}

// lockSlot reads a slot for a change; lock is FOR SHARE for a booking, FOR UPDATE for taking it back.
func lockSlot(ctx context.Context, tx pgx.Tx, id, lock string) (slot, error) {
	if !isUUID(id) {
		return slot{}, missing("slot")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_slots WHERE slot_id = $1::uuid `+lock, id); err != nil {
		return slot{}, err
	}
	list, err := slots(ctx, tx, ` WHERE s.slot_id = $1::uuid`, id)
	if err != nil {
		return slot{}, err
	}
	if len(list) == 0 {
		return slot{}, missing("slot")
	}
	return list[0], nil
}

// bookable checks that a slot can take a booking.
func (x slot) bookable(now time.Time) error {
	switch {
	case x.removed:
		return refused("removed")
	case x.gone:
		return refused("teacher_gone")
	case x.begun(now):
		return refused("begun")
	}
	return nil
}

// ownChildren are the children a guardian books for: with custody or academic view, never information-only.
func ownChildren(ctx context.Context, tx pgx.Tx, today time.Time, userID string) (map[string]bool, error) {
	list, err := column(ctx, tx, `
		SELECT sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only`, userID, iso(today))
	out := map[string]bool{}
	for _, id := range list {
		out[id] = true
	}
	return out, err
}

// booking is a confirmed or cancelled booking with who comes: users and names are those who may come today, all also whoever may no
// longer (her attendance ends the next morning, followSeries).
type booking struct {
	id, student, studentName, status, note string
	assigned                               bool
	users, names, all                      []string
	// kept are those of them whom a pickup restriction names for the child: they learn of nobody else who comes (REQ-CUST-SAFE-012).
	kept []string
	slot slot
}

func (b booking) wire(now time.Time, userID string) *commv1.FamilyBooking {
	day := dayOf(b.slot.from)
	out := &commv1.FamilyBooking{BookingId: b.id, StudentName: b.studentName, TeacherName: b.slot.teacherName, Day: wireDay(&day),
		StartsAt: hourOf(b.slot.from), EndsAt: hourOf(b.slot.to), RoomName: b.slot.room, Note: b.note, Begun: b.slot.begun(now), SeriesId: b.slot.series, StudentId: b.student, SlotId: b.slot.id}
	if slices.Contains(b.kept, userID) {
		out.Note = "" // the other parent may have written it
	}
	for i, u := range b.users {
		if u != userID && !slices.Contains(b.kept, userID) {
			out.WithNames = append(out.WithNames, b.names[i])
		}
	}
	return out
}

// bookings reads bookings with a condition on b (the booking) and s (its slot). {today} in it is the day.
func bookings(ctx context.Context, tx pgx.Tx, today time.Time, where string, args ...any) ([]booking, error) {
	args = append(args, iso(today))
	sql := strings.ReplaceAll(`
		SELECT b.booking_id::text, b.student_id::text, st.first_name, b.status, coalesce(b.note, ''), b.assigned, b.slot_id::text,
		       ARRAY(SELECT a.user_id::text FROM conference_booking_attendees a JOIN users u USING (user_id)
		             WHERE a.booking_id = b.booking_id AND may_confer(a.user_id, b.student_id, {today}) ORDER BY u.last_name, u.first_name, a.user_id),
		       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_booking_attendees a JOIN users u USING (user_id)
		             WHERE a.booking_id = b.booking_id AND may_confer(a.user_id, b.student_id, {today}) ORDER BY u.last_name, u.first_name, a.user_id),
		       ARRAY(SELECT a.user_id::text FROM conference_booking_attendees a WHERE a.booking_id = b.booking_id ORDER BY a.user_id),
		       ARRAY(SELECT a.user_id::text FROM conference_booking_attendees a WHERE a.booking_id = b.booking_id AND pickup_restricted(b.student_id, a.user_id, daterange({today}, NULL)))
		FROM conference_bookings b JOIN students st USING (student_id) JOIN conference_slots s USING (slot_id) JOIN conference_series c USING (series_id) `+where+` ORDER BY lower(s.period), b.booking_id`,
		"{today}", "$"+strconv.Itoa(len(args))+"::date")
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (b booking, err error) {
		err = r.Scan(&b.id, &b.student, &b.studentName, &b.status, &b.note, &b.assigned, &b.slot.id, &b.users, &b.names, &b.all, &b.kept)
		ids = append(ids, b.slot.id)
		return b, err
	})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	of, err := slots(ctx, tx, ` WHERE s.slot_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].slot = of[slices.IndexFunc(of, func(x slot) bool { return x.id == list[i].slot.id })]
	}
	return list, nil
}

// attends is the condition that the person $1 comes to a confirmed booking and may still.
const attends = `WHERE b.status = 'CONFIRMED' AND may_confer($1::uuid, b.student_id, {today})
	AND EXISTS (SELECT 1 FROM conference_booking_attendees a WHERE a.booking_id = b.booking_id AND a.user_id = $1::uuid)`

// holds is the condition that the person $1 comes to a confirmed booking for the school.
const holds = `WHERE b.status = 'CONFIRMED' AND EXISTS (SELECT 1 FROM conference_busy y WHERE y.slot_id = b.slot_id AND y.user_id = $1::uuid)`

// ListFamilyConferences lists the slots offered to the caller's children and her own bookings.
func (s ConferenceService) ListFamilyConferences(ctx context.Context, _ *commv1.ListFamilyConferencesRequest) (*commv1.ListFamilyConferencesResponse, error) {
	out := &commv1.ListFamilyConferencesResponse{}
	return out, s.read(ctx, "listing the conferences", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		today := dayOf(now)
		mine, err := bookings(ctx, tx, today, attends+` AND (upper(s.period) AT TIME ZONE 'Europe/Zurich')::date >= {today}`, p.UserID)
		if err != nil {
			return err
		}
		booked := map[string]bool{} // by series, and by round when it is one
		for _, b := range mine {
			booked[b.slot.series+b.student] = true
			if b.slot.round != "" {
				booked[b.slot.round+b.student] = true
			}
			out.Bookings = append(out.Bookings, b.wire(now, p.UserID))
		}
		kids, err := ownChildren(ctx, tx, today, p.UserID)
		if err != nil {
			return err
		}
		list, times, err := offered(ctx, tx, now, p.UserID, keys(kids))
		if err != nil {
			return err
		}
		for _, c := range list {
			if c.Booked = booked[c.SeriesId+c.StudentId] || c.round != "" && booked[c.round+c.StudentId]; c.Booked {
				c.Cancelled, c.Theirs = nil, nil
			}
		}
		return familyRounds(ctx, tx, now, p.UserID, list, times, mine, out)
	})
}

// familyOffer is what a family reads of a series, with the round it counts for and whether it is one of the round itself.
type familyOffer struct {
	*commv1.FamilyConference
	round   string
	grouped bool
}

// offered reads the series from today on for the children, with the slots to come and the last conference the school cancelled, and the slots by ID. A slot of
// a round is there only while the whole team is free: a family never reads that somebody is taken.
func offered(ctx context.Context, tx pgx.Tx, now time.Time, userID string, kids []string) ([]familyOffer, map[string]slot, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.series_id::text, x.student_id::text, st.first_name, coalesce(cl.name, ''), (SELECT string_agg(m.first_name || ' ' || m.last_name, ', ' ORDER BY w.place, m.user_id) FROM conference_people(c.series_id) w JOIN users m ON m.user_id = w.user_id),
		       c.day, coalesce(r.name, ''), c.minutes, c.separate_parents, off.at, coalesce(off.by_name, ''), coalesce(off.message, ''), coalesce(c.round_id::text, ''), c.group_id IS NOT NULL
		FROM conference_series c JOIN conference_series_students x USING (series_id) JOIN students st USING (student_id) JOIN users u ON u.user_id = c.teacher_user_id
		LEFT JOIN rooms r ON r.room_id = c.room_id
		LEFT JOIN student_enrollments e ON e.student_id = x.student_id AND e.active_period @> $2::date LEFT JOIN classes cl ON cl.class_id = e.class_id
		LEFT JOIN LATERAL (
			SELECT lower(s.period) AS at, cu.first_name || ' ' || cu.last_name AS by_name, b.cancel_message AS message
			FROM conference_bookings b JOIN conference_slots s USING (slot_id) JOIN conference_booking_attendees a USING (booking_id) LEFT JOIN users cu ON cu.user_id = b.cancelled_by
			WHERE s.series_id = c.series_id AND b.student_id = x.student_id AND a.user_id = $3::uuid AND b.by_school
			  -- A conference she booked since answers it, also when she gave that one up again.
			  -- With the same teacher on any day.
			  AND NOT EXISTS (SELECT 1 FROM conference_bookings n JOIN conference_slots ns USING (slot_id) JOIN conference_booking_attendees na USING (booking_id)
			                  WHERE ns.teacher_user_id = c.teacher_user_id AND n.student_id = x.student_id AND na.user_id = a.user_id AND n.booked_at > b.cancelled_at)
			ORDER BY b.cancelled_at DESC LIMIT 1) off ON true
		WHERE x.student_id = ANY($1::uuid[]) AND x.left_on IS NULL AND c.day >= $2::date AND (c.group_id IS NOT NULL OR u.status <> 'LOCKED' AND u.roles & $4 <> 0)
		ORDER BY c.day, st.first_name, x.student_id, u.last_name, c.series_id`, kids, iso(dayOf(now)), userID, int32(authz.RoleTeacher))
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (familyOffer, error) {
		c := familyOffer{FamilyConference: &commv1.FamilyConference{}}
		var day time.Time
		var off *time.Time
		var by, message string
		if err := r.Scan(&c.SeriesId, &c.StudentId, &c.StudentName, &c.ClassName, &c.TeacherName, &day, &c.RoomName, &c.Minutes, &c.Separate, &off, &by, &message, &c.round, &c.grouped); err != nil {
			return c, err
		}
		c.Day = wireDay(&day)
		if off != nil {
			d := dayOf(*off)
			c.Cancelled = &commv1.CancelledConference{Day: wireDay(&d), StartsAt: hourOf(*off), ByName: by, Message: message}
		}
		ids = append(ids, c.SeriesId)
		return c, nil
	})
	if err != nil {
		return nil, nil, err
	}
	free, err := slots(ctx, tx, ` WHERE s.series_id = ANY($1::uuid[]) AND NOT s.removed AND lower(s.period) > $2 ORDER BY lower(s.period)`, ids, now)
	if err != nil {
		return nil, nil, err
	}
	free = slices.DeleteFunc(free, func(x slot) bool { return x.grouped && (x.busy || x.booking != "" || x.gone) })
	// The note about two slots is for a child with another guardian who does not share the caller's household.
	others, err := column(ctx, tx, `
		SELECT sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = ANY($1::uuid[]) AND g.user_id <> $2::uuid AND may_confer(g.user_id, sg.student_id, $3::date) AND sg.valid_period @> $3::date
		  AND NOT EXISTS (SELECT 1 FROM guardians me WHERE me.user_id = $2::uuid AND me.household_id = g.household_id)`, kids, userID, iso(dayOf(now)))
	if err != nil {
		return nil, nil, err
	}
	theirs, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND s.series_id = ANY($1::uuid[]) AND b.student_id = ANY($2::uuid[]) AND lower(s.period) > $3`, ids, kids, now)
	if err != nil {
		return nil, nil, err
	}
	out, times := list[:0], map[string]slot{}
	for _, c := range list {
		for _, b := range theirs {
			if c.Theirs != nil || b.slot.series != c.SeriesId || b.student != c.StudentId || len(b.users) == 0 {
				continue
			}
			if meet, err := b.mayMeet(ctx, tx, dayOf(now), userID); err != nil {
				return nil, nil, err
			} else if meet {
				c.Theirs = b.wire(now, userID)
			}
		}
		c.Separate = c.Separate && slices.Contains(others, c.StudentId)
		for _, x := range free {
			if x.series == c.SeriesId {
				c.Slots, times[x.id] = append(c.Slots, x.wire()), x
			}
		}
		// A series without a slot to come has nothing to show but a cancellation that asks for a new date; a round says how it stands.
		if len(c.Slots) > 0 || c.Cancelled != nil || c.grouped {
			out = append(out, c)
		}
	}
	return out, times, nil
}

func (x slot) wire() *commv1.FamilySlot {
	return &commv1.FamilySlot{SlotId: x.id, StartsAt: hourOf(x.from), EndsAt: hourOf(x.to), Free: x.booking == ""}
}

// mayMeet reports whether a guardian and those who booked come to one conference: they share it with everyone in a series without separate
// slots, else only a household record makes two guardians a couple. Without records nobody assumes it, so neither learns of the other. Whoever a
// pickup restriction names for the child meets nobody (REQ-CUST-SAFE-012).
func (b booking) mayMeet(ctx context.Context, tx pgx.Tx, today time.Time, person string) (ok bool, err error) {
	if len(b.kept) > 0 {
		return false, nil
	}
	var kept bool
	if err := tx.QueryRow(ctx, `SELECT pickup_restricted($1::uuid, $2::uuid, daterange($3::date, NULL))`, b.student, person, iso(today)).Scan(&kept); err != nil || kept {
		return false, err
	}
	if !b.slot.separate {
		return true, nil
	}
	err = tx.QueryRow(ctx, `
		SELECT NOT EXISTS (SELECT 1 FROM unnest($2::uuid[]) o WHERE o <> $1::uuid AND NOT EXISTS (
			SELECT 1 FROM guardians me JOIN guardians g ON g.household_id = me.household_id WHERE me.user_id = $1::uuid AND g.user_id = o))`, person, b.users).Scan(&ok)
	return ok, err
}

// errAsk ends a command whose answer asks the caller first: nothing is stored, and the same key runs again (PROTO-CONTRACTS §4).
var errAsk = errors.New("comm: the caller is asked first")

// BookConference books a slot for a child.
func (s ConferenceService) BookConference(ctx context.Context, req *commv1.BookConferenceRequest) (*commv1.BookConferenceResponse, error) {
	out := &commv1.BookConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "BookConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		note := line(req.GetNote())
		if tooLong(note, maxNote) {
			return invalid("note")
		}
		x, err := lockSlot(ctx, tx, req.GetSlotId(), "FOR SHARE")
		if err != nil {
			return err
		}
		if err := s.ownFamily(ctx, tx, p, now, x.series, req.GetStudentId()); err != nil {
			return err
		}
		if err := x.bookable(now); err != nil {
			return err
		}
		if x.grouped {
			if err := inTime(ctx, tx, now, x.round, req.GetStudentId(), p.UserID); err != nil {
				return err
			}
		}
		theirs, err := bookings(ctx, tx, dayOf(now), inFamily, x.series, req.GetStudentId(), x.round)
		if err != nil {
			return err
		}
		for _, b := range theirs {
			if slices.Contains(b.users, p.UserID) {
				return refused("booked")
			}
		}
		for _, b := range theirs {
			if len(b.users) == 0 {
				continue // nobody who may come any more: the slot is free tomorrow
			}
			meet, err := b.mayMeet(ctx, tx, dayOf(now), p.UserID)
			if err != nil {
				return err
			}
			if meet {
				out.Warning, out.Other = commv1.ConferenceWarning_CONFERENCE_WARNING_CHILD_BOOKED, b.wire(now, p.UserID)
				return errAsk
			}
		}
		if !req.GetAcceptOverlap() {
			if out.Other, out.Next, err = overlapping(ctx, tx, now, p.UserID, x, ""); err != nil {
				return err
			}
			if out.Other != nil {
				out.Warning = commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP
				return errAsk
			}
		}
		come := party{users: []string{p.UserID}}
		if x.round != "" {
			// In a round both parents come and see it, or those of her household when they have a conference each.
			if come, err = partyOf(ctx, tx, dayOf(now), req.GetStudentId(), p.UserID, x.separate); err != nil {
				return err
			}
		}
		if x.grouped && x.busy {
			return errTaken // somebody of the team by now: the list she chose from is old, and she reads no reason
		}
		id, err := store(ctx, tx, now, x, req.GetStudentId(), note, p.UserID, come.users)
		if err != nil {
			return err
		}
		if err := tell(ctx, tx, now, p.UserID, KindConferenceBooked, req.GetStudentId(), x, "", append(come.users, x.people...)...); err != nil {
			return err
		}
		if out.Booking, err = s.shown(ctx, tx, now, p.UserID, id); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, x.series, x.teacher)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Booking, err = s.shown(ctx, tx, now, p.UserID, out.GetBooking().GetBookingId())
		return err
	})
}

// overlapping is another conference of a guardian at the time of a slot, also one she holds for the school, with the next free slot of the series; but is the booking that is
// moved away and does not count.
func overlapping(ctx context.Context, tx pgx.Tx, now time.Time, person string, x slot, but string) (*commv1.FamilyBooking, *commv1.FamilySlot, error) {
	same, err := bookings(ctx, tx, dayOf(now), attends+` AND s.period && tstzrange($2, $3) AND b.booking_id IS DISTINCT FROM NULLIF($4, '')::uuid`, person, x.from, x.to, but)
	if err != nil {
		return nil, nil, err
	}
	var other *commv1.FamilyBooking
	if len(same) > 0 {
		other = same[0].wire(now, person)
	} else {
		held, err := bookings(ctx, tx, dayOf(now), holds+` AND s.period && tstzrange($2, $3) AND s.slot_id <> $4::uuid AND b.booking_id IS DISTINCT FROM NULLIF($5, '')::uuid`, person, x.from, x.to, x.id, but)
		if err != nil || len(held) == 0 {
			return nil, nil, err
		}
		h := held[0].wire(now, person)
		other = &commv1.FamilyBooking{StudentName: h.StudentName, TeacherName: h.TeacherName, Day: h.Day, StartsAt: h.StartsAt, EndsAt: h.EndsAt}
	}
	next, err := nextFree(ctx, tx, now, person, x)
	return other, next, err
}

// MoveConference moves the caller's conference to another slot of the series.
func (s ConferenceService) MoveConference(ctx context.Context, req *commv1.MoveConferenceRequest) (*commv1.MoveConferenceResponse, error) {
	out := &commv1.MoveConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "MoveConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isUUID(req.GetSlotId()) {
			return missing("slot")
		}
		// Both slots, always in the same order, so that two families who swap follow each other.
		if isUUID(req.GetBookingId()) {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_slots WHERE slot_id = $2::uuid OR slot_id = (SELECT slot_id FROM conference_bookings WHERE booking_id = $1::uuid)
				ORDER BY slot_id FOR UPDATE`, req.GetBookingId(), req.GetSlotId()); err != nil {
				return err
			}
		}
		b, found, err := lockBooking(ctx, tx, dayOf(now), req.GetBookingId())
		if err != nil {
			return err
		}
		if !found {
			return denied("booking")
		}
		comes := slices.Contains(b.users, p.UserID)
		if !comes {
			if err := s.mayKeep(ctx, tx, p, now, b.slot, "booking"); err != nil {
				return err
			}
		}
		x, err := lockSlot(ctx, tx, req.GetSlotId(), "FOR UPDATE")
		if err != nil {
			return err
		}
		switch {
		case b.status != "CONFIRMED":
			return refused("cancelled")
		case x.series != b.slot.series && (x.round == "" || x.round != b.slot.round || x.separate != b.slot.separate):
			return invalid("slot_id")
		case b.slot.begun(now):
			return refused("begun")
		}
		if err := x.bookable(now); err != nil {
			return err
		}
		if x.series != b.slot.series {
			var hers bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_series_students WHERE series_id = $1::uuid AND student_id = $2::uuid AND left_on IS NULL)`, x.series, b.student).Scan(&hers); err != nil {
				return err
			}
			if !hers {
				return invalid("slot_id")
			}
		}
		if comes && b.slot.round != "" {
			if err := inTime(ctx, tx, now, b.slot.round, b.student, p.UserID); err != nil {
				return err
			}
		}
		if !comes && !req.GetAcceptOverlap() {
			// The school hears that a parent is taken, not by which conference.
			if out.Warning, _, err = busy(ctx, tx, now, x, b.student, b.users, b.id); err != nil {
				return err
			}
			if out.Warning != commv1.ConferenceWarning_CONFERENCE_WARNING_UNSPECIFIED {
				return errAsk
			}
		}
		if comes && !req.GetAcceptOverlap() {
			if out.Other, out.Next, err = overlapping(ctx, tx, now, p.UserID, x, b.id); err != nil {
				return err
			}
			if out.Other != nil {
				out.Warning = commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP
				return errAsk
			}
		}
		if comes && x.grouped && x.busy {
			// The slot she gives up does not count.
			var elsewhere bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM conference_busy WHERE user_id = ANY($1::uuid[]) AND period && tstzrange($2, $3) AND slot_id IS DISTINCT FROM $4::uuid AND slot_id IS DISTINCT FROM $5::uuid)
				    OR EXISTS (SELECT 1 FROM conference_booking_attendees a JOIN conference_bookings o USING (booking_id) JOIN conference_slots t ON t.slot_id = o.slot_id
				               WHERE a.user_id = ANY($1::uuid[]) AND o.status = 'CONFIRMED' AND o.booking_id <> $6::uuid AND t.period && tstzrange($2, $3))`,
				x.people, x.from, x.to, x.id, b.slot.id, b.id).Scan(&elsewhere); err != nil {
				return err
			}
			if elsewhere {
				return errTaken
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_bookings SET slot_id = $2::uuid WHERE booking_id = $1::uuid`, b.id, x.id); err != nil {
			return taken(err)
		}
		if err := tellMoved(ctx, tx, now, p.UserID, KindConferenceMoved, b.student, x, stamp(b.slot.from), "", append(slices.Clone(x.people), b.users...)...); err != nil {
			return err
		}
		if out.Booking, err = s.shown(ctx, tx, now, p.UserID, b.id); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, x.series, x.teacher)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Booking, err = s.shown(ctx, tx, now, p.UserID, out.GetBooking().GetBookingId())
		return err
	})
}

var errTaken = status.Error(codes.AlreadyExists, "taken")

// taken maps the constraint of one booking per slot to the answer for the slower one (UJ-04.E1).
func taken(err error) error {
	var pg *pgconn.PgError
	// Somebody else has the slot, or somebody of the team another conference at that time.
	if errors.As(err, &pg) && (pg.ConstraintName == "conference_bookings_one_per_slot" || pg.ConstraintName == noOverlap) {
		return errTaken
	}
	return err
}

// noOverlap is the constraint that nobody of the school is in two places.
const noOverlap = "conference_busy_no_overlap"

// inFamily are the conferences there are for a child in a series, or in all series of its round.
const inFamily = `WHERE b.status = 'CONFIRMED' AND (s.series_id = $1::uuid OR c.round_id = NULLIF($3, '')::uuid) AND b.student_id = $2::uuid`

// inTime refuses what a family changes in a round after its last day (REQ-CUST-COMM-026).
func inTime(ctx context.Context, tx pgx.Tx, now time.Time, round, student, person string) error {
	var open bool
	err := tx.QueryRow(ctx, `
		SELECT $4::date <= greatest(g.deadline, (SELECT max(a.until) FROM conference_answers a JOIN conference_series c USING (series_id) JOIN conference_series_students y USING (series_id)
			WHERE c.round_id = x.round_id AND y.student_id = x.student_id AND (a.user_id = $3::uuid OR NOT c.separate_parents)))
		FROM conference_round_students x JOIN conference_round_groups g USING (group_id) WHERE x.round_id = $1::uuid AND x.student_id = $2::uuid`,
		round, student, person, iso(dayOf(now))).Scan(&open)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // she is in no group of the round: nothing asks for a deadline
	}
	if err == nil && !open {
		err = refused("deadline")
	}
	return err
}

// ownFamily checks that the caller books for the child and that the series is offered to her, and serialises the bookings for the child.
func (s *Service) ownFamily(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, series, student string) error {
	kids, err := ownChildren(ctx, tx, dayOf(now), p.UserID)
	if err != nil {
		return err
	}
	if !kids[student] {
		return denied("student")
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_series_students WHERE series_id = $1::uuid AND student_id = $2::uuid AND left_on IS NULL)`, series, student).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return denied("student")
	}
	return lockFamily(ctx, tx, series, student)
}

// lockFamily serialises what is booked for a child in a series, or in all series of its round.
func lockFamily(ctx context.Context, tx pgx.Tx, series, student string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('comm.conference:' || (SELECT coalesce(round_id, series_id)::text FROM conference_series WHERE series_id = $1::uuid) || $2))`, series, student)
	return err
}

// nextFree is the free slot of the series that follows x, else the first one, at which the guardian has no other conference and in a round the whole team is free.
func nextFree(ctx context.Context, tx pgx.Tx, now time.Time, userID string, x slot) (*commv1.FamilySlot, error) {
	list, err := slots(ctx, tx, ` WHERE s.series_id = $1::uuid AND NOT s.removed AND lower(s.period) > $2 AND b.booking_id IS NULL
		AND (c.group_id IS NULL OR NOT `+teamTaken+`)
		AND NOT EXISTS (SELECT 1 FROM conference_busy y JOIN conference_bookings o USING (slot_id) WHERE y.user_id = $3::uuid AND o.status = 'CONFIRMED' AND y.slot_id <> s.slot_id AND y.period && s.period)
		AND NOT EXISTS (
			SELECT 1 FROM conference_booking_attendees a JOIN conference_bookings o USING (booking_id) JOIN conference_slots t ON t.slot_id = o.slot_id
			WHERE a.user_id = $3::uuid AND o.status = 'CONFIRMED' AND t.period && s.period)
		ORDER BY lower(s.period) < $4, lower(s.period) LIMIT 1`, x.series, now, userID, x.from)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0].wire(), nil
}

// store writes a booking; the slot takes one, whoever comes first (UJ-04.E1).
func store(ctx context.Context, tx pgx.Tx, now time.Time, x slot, student, note, by string, guardians []string) (id string, err error) {
	err = tx.QueryRow(ctx, `
		INSERT INTO conference_bookings (slot_id, student_id, note, booked_by, booked_at) VALUES ($1::uuid, $2::uuid, NULLIF($3, ''), NULLIF($4, '')::uuid, $5) RETURNING booking_id::text`,
		x.id, student, note, by, now).Scan(&id)
	if err != nil {
		return "", taken(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO conference_booking_attendees (booking_id, user_id) SELECT $1::uuid, unnest($2::uuid[])`, id, guardians); err != nil || x.round == "" {
		return id, err
	}
	if _, err = tx.Exec(ctx, `UPDATE conference_round_students SET unplaced_at = NULL WHERE round_id = $1::uuid AND student_id = $2::uuid AND unplaced_at IS NOT NULL`, x.round, student); err != nil {
		return id, err
	}
	return id, forget(ctx, tx, x.round, student, guardians)
}

// shown is a booking as the guardian sees it after her command.
func (s *Service) shown(ctx context.Context, tx pgx.Tx, now time.Time, userID, id string) (*commv1.FamilyBooking, error) {
	list, err := bookings(ctx, tx, dayOf(now), `WHERE b.booking_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	return list[0].wire(now, userID), nil
}

// tell writes a notice about a conference of a child to the people; the one who acts gets none.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, student string, x slot, message string, to ...string) error {
	return tellMoved(ctx, tx, now, actor, kind, student, x, "", message, to...)
}

// tellMoved is tell with the time before.
func tellMoved(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, student string, x slot, before, message string, to ...string) error {
	batch := notify.NewBatch(actor, now)
	if err := addToBatch(ctx, tx, now, batch, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: x.series,
		Params: notify.Params{Before: before, After: stamp(x.from), Subject: x.teacherName, Message: message}}, to...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// addToBatch adds a notice about a conference of a child. A guardian whom a pickup restriction names for the child gets no notice about her, but
// hers is the conference she booked: she is told about it with her own account as the subject.
func addToBatch(ctx context.Context, tx pgx.Tx, now time.Time, batch *notify.Batch, n notify.Notice, to ...string) error {
	if _, err := batch.Add(ctx, tx, n, to...); err != nil {
		return err
	}
	own, err := column(ctx, tx, `
		SELECT DISTINCT g.user_id::text FROM guardians g WHERE g.user_id::text = ANY($1) AND pickup_restricted($2::uuid, g.user_id, daterange($3::date, NULL)) ORDER BY 1`,
		to, n.SubjectID, iso(dayOf(now)))
	if err != nil {
		return err
	}
	for _, u := range own {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: n.Kind, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: n.SubjectID, Params: n.Params}, u); err != nil {
			return err
		}
	}
	return nil
}

// conferencesLive tells every open page of the series: the families who may book, the teacher and the office. In a round it is every page of the round.
func conferencesLive(ctx context.Context, tx pgx.Tx, now time.Time, series, teacher string) error {
	var round string
	if err := tx.QueryRow(ctx, `SELECT coalesce(round_id::text, '') FROM conference_series WHERE series_id = $1::uuid`, series).Scan(&round); err != nil {
		return err
	}
	if round != "" {
		if err := roundLive(ctx, tx, now, round); err != nil {
			return err
		}
	}
	students, err := column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid`, series)
	if err != nil {
		return err
	}
	accounts, err := readers(ctx, tx, dayOf(now), students)
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, series, &commv1.ConferencesChanged{SeriesId: series}, append(accounts, teacher), scopeOffice)
}

// lockBooking reads a booking for a change, with its slot locked first, the order of a new booking.
func lockBooking(ctx context.Context, tx pgx.Tx, today time.Time, id string) (booking, bool, error) {
	if !isUUID(id) {
		return booking{}, false, nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_slots WHERE slot_id = (SELECT slot_id FROM conference_bookings WHERE booking_id = $1::uuid) FOR UPDATE`, id); err != nil {
		return booking{}, false, err
	}
	list, err := bookings(ctx, tx, today, `WHERE b.booking_id = $1::uuid`, id)
	if err != nil || len(list) == 0 {
		return booking{}, false, err
	}
	return list[0], true, nil
}

// JoinConference adds the caller to the conference of the other parent.
func (s ConferenceService) JoinConference(ctx context.Context, req *commv1.JoinConferenceRequest) (*commv1.JoinConferenceResponse, error) {
	out := &commv1.JoinConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "JoinConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, found, err := lockBooking(ctx, tx, dayOf(now), req.GetBookingId())
		if err != nil {
			return err
		}
		kids, err := ownChildren(ctx, tx, dayOf(now), p.UserID)
		if err != nil {
			return err
		}
		// She may know about it only where both come to the same slot.
		if !found || !kids[b.student] {
			return denied("booking")
		}
		if meet, err := b.mayMeet(ctx, tx, dayOf(now), p.UserID); err != nil || !meet {
			if err == nil {
				err = denied("booking")
			}
			return err
		}
		if err := lockFamily(ctx, tx, b.slot.series, b.student); err != nil {
			return err
		}
		switch {
		case b.status != "CONFIRMED":
			return refused("cancelled")
		case b.slot.begun(now):
			return refused("begun")
		}
		if b.slot.round != "" {
			if err := inTime(ctx, tx, now, b.slot.round, b.student, p.UserID); err != nil {
				return err
			}
		}
		own, err := bookings(ctx, tx, dayOf(now), attends+` AND (s.series_id = $2::uuid OR c.round_id = NULLIF($4, '')::uuid) AND b.student_id = $3::uuid`, p.UserID, b.slot.series, b.student, b.slot.round)
		if err != nil {
			return err
		}
		if len(own) > 0 {
			return refused("booked")
		}
		if !req.GetAcceptOverlap() {
			if out.Other, _, err = overlapping(ctx, tx, now, p.UserID, b.slot, b.id); err != nil {
				return err
			}
			if out.Other != nil {
				out.Warning = commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP
				return errAsk
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conference_booking_attendees (booking_id, user_id) VALUES ($1::uuid, $2::uuid)`, b.id, p.UserID); err != nil {
			return err
		}
		if err := tell(ctx, tx, now, p.UserID, KindConferenceJoined, b.student, b.slot, "", append(slices.Clone(b.slot.people), b.users...)...); err != nil {
			return err
		}
		if out.Booking, err = s.shown(ctx, tx, now, p.UserID, b.id); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, b.slot.series, b.slot.teacher)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Booking, err = s.shown(ctx, tx, now, p.UserID, out.GetBooking().GetBookingId())
		return err
	})
}

// mayKeep checks that the caller keeps the slot: its teacher, or the office for every teacher; in a round the coach of the child and the office. what is what is
// denied otherwise.
func (s *Service) mayKeep(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, x slot, what string) error {
	if !x.grouped {
		if isOffice(p) || (x.teacher == p.UserID && p.Roles.Has(authz.RoleTeacher)) {
			return nil
		}
		return denied(what)
	}
	var student string
	if err := tx.QueryRow(ctx, `SELECT student_id::text FROM conference_series_students WHERE series_id = $1::uuid`, x.series).Scan(&student); err != nil {
		return err
	}
	in, err := s.insightOf(ctx, tx, p, now, student)
	if err == nil && !in.manages(student) {
		err = denied(what)
	}
	return err
}

// CancelConference signs a guardian off, or cancels the conference for the family.
func (s ConferenceService) CancelConference(ctx context.Context, req *commv1.CancelConferenceRequest) (*commv1.CancelConferenceResponse, error) {
	out := &commv1.CancelConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "CancelConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		b, found, err := lockBooking(ctx, tx, dayOf(now), req.GetBookingId())
		if err != nil {
			return err
		}
		if !found {
			return denied("booking")
		}
		comes := slices.Contains(b.users, p.UserID)
		if !comes {
			if err := s.mayKeep(ctx, tx, p, now, b.slot, "booking"); err != nil {
				return err
			}
		}
		switch {
		case b.status != "CONFIRMED":
			return refused("cancelled")
		case req.GetSlotId() != b.slot.id:
			// The family moved it since the caller looked: she means another time.
			return errStale()
		case b.slot.begun(now):
			return refused("begun")
		}
		if comes && b.slot.round != "" {
			if err := inTime(ctx, tx, now, b.slot.round, b.student, p.UserID); err != nil {
				return err
			}
		}
		if comes && len(b.users) > 1 {
			if _, err := tx.Exec(ctx, `DELETE FROM conference_booking_attendees WHERE booking_id = $1::uuid AND user_id = $2::uuid`, b.id, p.UserID); err != nil {
				return err
			}
			if err := tell(ctx, tx, now, p.UserID, KindConferenceLeft, b.student, b.slot, text, append(slices.Clone(b.slot.people), b.users...)...); err != nil {
				return err
			}
			return conferencesLive(ctx, tx, now, b.slot.series, b.slot.teacher)
		}
		if !comes && req.GetRemoveSlot() && !b.slot.grouped {
			if _, err := tx.Exec(ctx, `UPDATE conference_slots SET removed = true WHERE slot_id = $1::uuid`, b.slot.id); err != nil {
				return err
			}
		}
		if err := end(ctx, tx, now, b, p.UserID, !comes, text); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, b.slot.series, b.slot.teacher)
	})
}
