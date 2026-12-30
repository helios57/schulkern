package comm

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The appointments for one child as the teacher and the office keep them (slice 8A.6; board Conferences, states *Lehrperson*).

// ListTeacherConferences lists the appointments from today on with who comes.
func (s ConferenceService) ListTeacherConferences(ctx context.Context, req *commv1.ListTeacherConferencesRequest) (*commv1.ListTeacherConferencesResponse, error) {
	out := &commv1.ListTeacherConferencesResponse{}
	return out, s.read(ctx, "listing the appointments", func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		p = p.InView(req.GetView())
		out.Conferences, err = kept(ctx, tx, now, `c.group_id IS NULL AND c.day >= $1::date AND ($2 OR c.teacher_user_id = $3::uuid)`, isOffice(p), p.UserID)
		return err
	})
}

// kept reads appointments with who comes and who may.
func kept(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) ([]*commv1.TeacherConference, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.series_id::text, (SELECT string_agg(m.first_name || ' ' || m.last_name, ', ' ORDER BY w.place, m.user_id) FROM conference_people(c.series_id) w JOIN users m ON m.user_id = w.user_id),
		       c.day, coalesce(r.name, ''), s.slot_id::text, lower(s.period), upper(s.period), coalesce(b.booking_id::text, ''), coalesce(b.note, ''),
		       ARRAY(SELECT g.first_name || ' ' || g.last_name FROM conference_booking_attendees a JOIN users g USING (user_id)
		             WHERE a.booking_id = b.booking_id AND may_confer(a.user_id, b.student_id, $1::date) ORDER BY g.last_name, g.first_name)
		FROM conference_series c JOIN conference_slots s USING (series_id) JOIN users u ON u.user_id = c.teacher_user_id LEFT JOIN rooms r ON r.room_id = c.room_id
		LEFT JOIN conference_bookings b ON b.slot_id = s.slot_id AND b.status = 'CONFIRMED'
		WHERE NOT s.removed AND `+where+` ORDER BY lower(s.period), u.last_name, u.first_name, c.series_id`, append([]any{iso(dayOf(now))}, args...)...)
	if err != nil {
		return nil, err
	}
	var ids []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.TeacherConference, error) {
		c := &commv1.TeacherConference{Slot: &commv1.TeacherSlot{}}
		var day, from, to time.Time
		if err := r.Scan(&c.SeriesId, &c.TeacherName, &day, &c.RoomName, &c.Slot.SlotId, &from, &to, &c.Slot.BookingId, &c.Slot.Note, &c.Slot.GuardianNames); err != nil {
			return nil, err
		}
		c.Day, c.Slot.StartsAt, c.Slot.EndsAt, c.Slot.Begun = wireDay(&day), hourOf(from), hourOf(to), !from.After(now)
		ids = append(ids, c.SeriesId)
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	families, err := mayCome(ctx, tx, now, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if of := families[c.SeriesId]; len(of) > 0 {
			c.Student = of[0]
		}
	}
	// Whoever has left the school takes the appointment along in the morning (followSeries).
	return slices.DeleteFunc(list, func(c *commv1.TeacherConference) bool { return c.Student == nil }), nil
}

// mayCome reads the children of the series with the guardians who book for them, by series.
func mayCome(ctx context.Context, tx pgx.Tx, now time.Time, series []string) (map[string][]*commv1.ConferenceStudent, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.series_id::text, s.student_id::text, s.first_name || ' ' || s.last_name FROM conference_series_students x JOIN students s USING (student_id)
		WHERE x.series_id = ANY($1::uuid[]) AND x.left_on IS NULL ORDER BY s.last_name, s.first_name, s.student_id`, series)
	if err != nil {
		return nil, err
	}
	out := map[string][]*commv1.ConferenceStudent{}
	var id, student, name string
	var ids []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &student, &name}, func() error {
		out[id] = append(out[id], &commv1.ConferenceStudent{StudentId: student, Name: name})
		ids = append(ids, student)
		return nil
	}); err != nil {
		return nil, err
	}
	list, err := conferring(ctx, tx, dayOf(now), ids)
	if err != nil {
		return nil, err
	}
	for _, students := range out {
		for _, x := range students {
			// Together: one guardian alone, or all with the same household record.
			x.Together = true
			record := ""
			for _, g := range list {
				if g.student == x.StudentId {
					x.Together = x.Together && (len(x.Guardians) == 0 || (g.household != "" && g.household == record))
					record = g.household
					x.Guardians = append(x.Guardians, &commv1.ConferenceGuardian{UserId: g.user, Name: g.name})
				}
			}
		}
	}
	return out, nil
}

// offering is the teacher an appointment is offered with: the caller herself, or for the office the teacher it names. The children are
// those of the teacher.
func offering(ctx context.Context, tx pgx.Tx, p session.Principal, teacher string) (session.Principal, string, error) {
	if teacher == "" {
		teacher = p.UserID
	}
	if teacher != p.UserID && !isOffice(p) {
		return p, "", denied("teacher_id")
	}
	if !isUUID(teacher) {
		return p, "", invalid("teacher_id")
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0 AND status <> 'LOCKED'`, teacher, int32(authz.RoleTeacher)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = invalid("teacher_id")
	}
	return session.Principal{UserID: teacher, SessionID: p.SessionID, Roles: authz.RoleTeacher}, name, err
}

// GetConferenceForm is what the form for a new appointment offers.
func (s ConferenceService) GetConferenceForm(ctx context.Context, req *commv1.GetConferenceFormRequest) (*commv1.GetConferenceFormResponse, error) {
	out := &commv1.GetConferenceFormResponse{}
	return out, s.read(ctx, "reading the form", func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		p = p.InView(req.GetView())
		if out.Rooms, err = options(ctx, tx, `SELECT room_id::text, name FROM rooms ORDER BY name`); err != nil {
			return err
		}
		if isOffice(p) {
			if out.Teachers, err = options(ctx, tx, `
				SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles & $1 <> 0 AND status <> 'LOCKED' ORDER BY last_name, first_name`,
				int32(authz.RoleTeacher)); err != nil {
				return err
			}
			if req.GetTeacherId() == "" {
				return nil // the office chooses the teacher first
			}
		}
		teacher, _, err := offering(ctx, tx, p, req.GetTeacherId())
		if err != nil {
			return err
		}
		day, err := schoolDay(ctx, tx, dayOf(now))
		if err != nil {
			return err
		}
		mine, err := s.ownStudents(ctx, tx, day, teacher.UserID)
		if err != nil {
			return err
		}
		if out.Students, err = named(ctx, tx, day, false, mine); err != nil {
			return err
		}
		out.Rounds, err = options(ctx, tx, `
			SELECT r.round_id::text, r.name FROM conference_rounds r JOIN conference_round_groups g USING (round_id) WHERE r.opened_at IS NOT NULL
			GROUP BY r.round_id, r.name HAVING max(g.day) >= $1::date ORDER BY min(g.day), r.name`, iso(dayOf(now)))
		return err
	})
}

// period is the time of an appointment; it begins in the future and ends on the same day.
func period(day time.Time, req *commv1.OfferConferenceRequest, now time.Time) (from, to time.Time, err error) {
	minutes := int(req.GetMinutes())
	switch {
	case !isClock(req.GetStartsAt()):
		return from, to, invalid("starts_at")
	case minutes < 5 || minutes > 240:
		return from, to, invalid("minutes")
	}
	first, _ := time.Parse("15:04", req.GetStartsAt())
	begin := first.Hour()*60 + first.Minute()
	if begin+minutes >= 24*60 {
		return from, to, invalid("minutes")
	}
	at := func(m int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), m/60, m%60, 0, 0, clock.Zurich)
	}
	if from = at(begin); !from.After(now) {
		return from, to, invalid("starts_at")
	}
	return from, at(begin + minutes), nil
}

// OfferConference offers the family of one child an appointment and tells the guardians, who take it.
func (s ConferenceService) OfferConference(ctx context.Context, req *commv1.OfferConferenceRequest) (*commv1.OfferConferenceResponse, error) {
	out := &commv1.OfferConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "OfferConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		teacher, name, err := offering(ctx, tx, p, req.GetTeacherId())
		if err != nil {
			return err
		}
		student := req.GetStudentId()
		if !isUUID(student) {
			return invalid("student_id")
		}
		today, err := schoolDay(ctx, tx, dayOf(now))
		if err != nil {
			return err
		}
		if mine, err := s.ownStudents(ctx, tx, today, teacher.UserID); err != nil {
			return err
		} else if !slices.Contains(mine, student) {
			return denied("student_id")
		}
		day, ok := parseDay(req.GetDay())
		if !ok || day.Before(dayOf(now)) {
			return invalid("day")
		}
		from, to, err := period(day, req, now)
		if err != nil {
			return err
		}
		id, err := offer(ctx, tx, p, now, teacher.UserID, day, req)
		if err != nil {
			return err
		}
		if err := countsFor(ctx, tx, req.GetRoundId(), id, student); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO conference_slots (series_id, teacher_user_id, period) VALUES ($1::uuid, $2::uuid, tstzrange($3, $4))`, id, teacher.UserID, from, to)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == noOverlap {
			return refused("overlap")
		}
		if err != nil {
			return err
		}
		guardians, err := told(ctx, tx, dayOf(now), []string{student})
		if err != nil {
			return err
		}
		// Whoever comes from the school hears of what the office or a colleague offers for her.
		team, err := column(ctx, tx, `SELECT user_id::text FROM conference_people($1::uuid)`, id)
		if err != nil {
			return err
		}
		var list []recipient
		for _, u := range team {
			list = append(list, recipient{user: u, student: student})
		}
		for _, g := range guardians {
			list = append(list, recipient{user: g.user, student: student})
		}
		if err := send(ctx, tx, now, p.UserID, KindConferencesOpen, id, notify.Params{Subject: name, After: stamp(from), Message: text}, oncePerPerson(list)); err != nil {
			return err
		}
		done, err := kept(ctx, tx, now, `c.series_id = $2::uuid`, id)
		if err != nil {
			return err
		}
		out.Conference = done[0]
		if err := followSeriesLater(ctx, tx, now, id, day); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, id, teacher.UserID)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		done, err := kept(ctx, tx, now, `c.series_id = $2::uuid`, out.GetConference().GetSeriesId())
		if err == nil && len(done) > 0 {
			out.Conference = done[0]
		}
		return err
	})
}

// countsFor makes an appointment count for a round: the team the child has in it comes too.
func countsFor(ctx context.Context, tx pgx.Tx, round, id, student string) error {
	if round == "" {
		return nil
	}
	if !isUUID(round) {
		return invalid("round_id")
	}
	var open bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_rounds WHERE round_id = $1::uuid AND opened_at IS NOT NULL)`, round).Scan(&open); err != nil {
		return err
	}
	if !open {
		return invalid("round_id")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE conference_series c SET round_id = $2::uuid, separate_parents = coalesce((SELECT x.separate FROM conference_round_students x WHERE x.round_id = $2::uuid AND x.student_id = $3::uuid), c.separate_parents)
		WHERE c.series_id = $1::uuid`, id, round, student); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO conference_series_team (series_id, user_id, position) SELECT $1::uuid, t.user_id, t.position + 1 FROM conference_round_team t JOIN conference_series c ON c.series_id = $1::uuid
		WHERE t.round_id = $2::uuid AND t.student_id = $3::uuid AND t.user_id <> c.teacher_user_id`, id, round, student)
	return err
}

// offer stores the appointment and its child. It is for one household: separated parents get one each.
func offer(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, teacher string, day time.Time, req *commv1.OfferConferenceRequest) (id string, err error) {
	room := req.GetRoomId()
	if room != "" {
		var ok bool
		if isUUID(room) {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rooms WHERE room_id = $1::uuid)`, room).Scan(&ok); err != nil {
				return "", err
			}
		}
		if !ok {
			return "", invalid("room_id")
		}
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO conference_series (teacher_user_id, day, room_id, minutes, separate_parents, created_by, created_at)
		VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4, true, $5::uuid, $6) RETURNING series_id::text`,
		teacher, day, room, req.GetMinutes(), p.UserID, now).Scan(&id); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO conference_series_students (series_id, student_id) VALUES ($1::uuid, $2::uuid)`, id, req.GetStudentId())
	return id, err
}

// RemoveConferenceSlot takes back a free slot.
func (s ConferenceService) RemoveConferenceSlot(ctx context.Context, req *commv1.RemoveConferenceSlotRequest) (*commv1.RemoveConferenceSlotResponse, error) {
	out := &commv1.RemoveConferenceSlotResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemoveConferenceSlot", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		x, err := lockSlot(ctx, tx, req.GetSlotId(), "FOR UPDATE")
		if err != nil {
			return err
		}
		if x.grouped {
			return denied("slot") // the times of a round are those of its group
		}
		if err := s.mayKeep(ctx, tx, p, now, x, "slot"); err != nil {
			return err
		}
		if x.booking != "" {
			return refused("booked")
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_slots SET removed = true WHERE slot_id = $1::uuid`, x.id); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, x.series, x.teacher)
	})
}

// EnterConference enters a family in a free slot, also as a second conference for the child: the teacher owns the rule.
func (s ConferenceService) EnterConference(ctx context.Context, req *commv1.EnterConferenceRequest) (*commv1.EnterConferenceResponse, error) {
	out := &commv1.EnterConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "EnterConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		x, err := lockSlot(ctx, tx, req.GetSlotId(), "FOR SHARE")
		if err != nil {
			return err
		}
		if err := s.mayKeep(ctx, tx, p, now, x, "slot"); err != nil {
			return err
		}
		if err := x.bookable(now); err != nil {
			return err
		}
		families, err := mayCome(ctx, tx, now, []string{x.series})
		if err != nil {
			return err
		}
		i := slices.IndexFunc(families[x.series], func(c *commv1.ConferenceStudent) bool { return c.StudentId == req.GetStudentId() })
		if i < 0 {
			return invalid("student_id")
		}
		guardians := slices.Compact(slices.Sorted(slices.Values(req.GetGuardians())))
		for _, id := range guardians {
			if !slices.ContainsFunc(families[x.series][i].Guardians, func(g *commv1.ConferenceGuardian) bool { return g.UserId == id }) {
				return invalid("guardians")
			}
		}
		if len(guardians) == 0 {
			return invalid("guardians")
		}
		if x.grouped {
			// In a round who comes together is settled for the child, whatever the page still shows.
			come, err := partyOf(ctx, tx, dayOf(now), req.GetStudentId(), guardians[0], x.separate)
			if err != nil {
				return err
			}
			if !come.holds(guardians) {
				return invalid("guardians")
			}
		}
		if err := lockFamily(ctx, tx, x.series, req.GetStudentId()); err != nil {
			return err
		}
		if !req.GetAcceptOverlap() {
			if out.Warning, out.Names, err = busy(ctx, tx, now, x, req.GetStudentId(), guardians, ""); err != nil {
				return err
			}
			if out.Warning != commv1.ConferenceWarning_CONFERENCE_WARNING_UNSPECIFIED {
				return errAsk
			}
		}
		if _, err := store(ctx, tx, now, x, req.GetStudentId(), "", p.UserID, guardians); err != nil {
			return err
		}
		if err := tell(ctx, tx, now, p.UserID, KindConferenceEntered, req.GetStudentId(), x, text, append(slices.Clone(guardians), x.people...)...); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, x.series, x.teacher)
	})
}

// busy tells the staff before a family is entered: who of the guardians has another conference at this time, also one she holds for the school, or who of the team one as a
// parent, by name alone; or that the child has one in this round already. but is the booking that is moved away and does not count.
func busy(ctx context.Context, tx pgx.Tx, now time.Time, x slot, student string, guardians []string, but string) (commv1.ConferenceWarning, []string, error) {
	names, err := column(ctx, tx, `
		SELECT DISTINCT u.first_name || ' ' || u.last_name FROM conference_booking_attendees a JOIN conference_bookings b USING (booking_id) JOIN conference_slots s USING (slot_id)
		JOIN users u ON u.user_id = a.user_id
		WHERE a.user_id = ANY($1::uuid[]) AND b.status = 'CONFIRMED' AND s.period && tstzrange($2, $3) AND may_confer(a.user_id, b.student_id, $4::date) AND b.booking_id IS DISTINCT FROM NULLIF($5, '')::uuid
		UNION SELECT u.first_name || ' ' || u.last_name FROM conference_busy y JOIN conference_bookings b USING (slot_id) JOIN users u ON u.user_id = y.user_id
		WHERE y.user_id = ANY($1::uuid[]) AND b.status = 'CONFIRMED' AND y.period && tstzrange($2, $3) AND y.slot_id <> $6::uuid AND b.booking_id IS DISTINCT FROM NULLIF($5, '')::uuid ORDER BY 1`,
		append(slices.Clone(guardians), x.people...), x.from, x.to, iso(dayOf(now)), but, x.id)
	if err != nil {
		return 0, nil, err
	}
	if len(names) > 0 {
		return commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP, names, nil
	}
	if but != "" {
		return 0, nil, nil
	}
	has, err := bookings(ctx, tx, dayOf(now), inFamily, x.series, student, x.round)
	if x.round != "" && x.separate {
		// The other household has a conference of its own.
		has = slices.DeleteFunc(has, func(b booking) bool { return !party{users: guardians}.meets(b.users) })
	}
	if err != nil || len(has) == 0 {
		return 0, nil, err
	}
	return commv1.ConferenceWarning_CONFERENCE_WARNING_CHILD_BOOKED, nil, nil
}

// end cancels one conference and tells everybody but the one who did it; actor is "" when it ended by itself.
func end(ctx context.Context, tx pgx.Tx, now time.Time, b booking, actor string, bySchool bool, text string) error {
	if done, err := cancel(ctx, tx, now, b, actor, bySchool, text); err != nil || !done {
		return err
	}
	return tell(ctx, tx, now, actor, KindConferenceOff, b.student, b.slot, text, append(slices.Clone(b.slot.people), b.users...)...)
}

// cancel marks one conference as cancelled; done is false when it was over already, and then nobody is told again.
func cancel(ctx context.Context, tx pgx.Tx, now time.Time, b booking, actor string, bySchool bool, text string) (done bool, err error) {
	tag, err := tx.Exec(ctx, `
		UPDATE conference_bookings SET status = 'CANCELLED', cancelled_by = NULLIF($2, '')::uuid, cancelled_at = $3, by_school = $4, cancel_message = NULLIF($5, '') WHERE booking_id = $1::uuid AND status = 'CONFIRMED'`,
		b.id, actor, now, bySchool, text)
	return tag.RowsAffected() > 0, err
}
