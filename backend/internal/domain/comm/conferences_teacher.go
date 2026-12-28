package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The slots as the teacher and the office keep them (slice 8A.6; board Conferences, states *Lehrperson*).

// ListTeacherConferences lists the slots from today on with their bookings.
func (s ConferenceService) ListTeacherConferences(ctx context.Context, req *commv1.ListTeacherConferencesRequest) (*commv1.ListTeacherConferencesResponse, error) {
	out := &commv1.ListTeacherConferencesResponse{}
	return out, s.read(ctx, "listing the slots", func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		p = p.InView(req.GetView())
		out.Conferences, err = kept(ctx, tx, now, `WHERE c.group_id IS NULL AND c.day >= $1::date AND ($2 OR c.teacher_user_id = $3::uuid)`, iso(dayOf(now)), isOffice(p), p.UserID)
		return err
	})
}

// kept reads series with their slots, bookings and the families who may book.
func kept(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) ([]*commv1.TeacherConference, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.series_id::text, c.teacher_user_id::text, (SELECT string_agg(m.first_name || ' ' || m.last_name, ', ' ORDER BY w.place, m.user_id) FROM conference_people(c.series_id) w JOIN users m ON m.user_id = w.user_id), c.audience_kind, c.audience_name, c.day, coalesce(r.name, ''), c.minutes, c.separate_parents
		FROM conference_series c JOIN users u ON u.user_id = c.teacher_user_id LEFT JOIN rooms r ON r.room_id = c.room_id
		`+where+` ORDER BY c.day, u.last_name, u.first_name, c.created_at, c.series_id`, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.TeacherConference, error) {
		c := &commv1.TeacherConference{}
		var kind string
		var day time.Time
		if err := r.Scan(&c.SeriesId, &c.TeacherId, &c.TeacherName, &kind, &c.AudienceName, &day, &c.RoomName, &c.Minutes, &c.Separate); err != nil {
			return nil, err
		}
		c.Audience, c.Day = &commv1.Audience{Kind: audienceOf(kind)}, wireDay(&day)
		ids = append(ids, c.SeriesId)
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	all, err := slots(ctx, tx, ` WHERE s.series_id = ANY($1::uuid[]) AND NOT s.removed ORDER BY lower(s.period)`, ids)
	if err != nil {
		return nil, err
	}
	type entry struct {
		student, name, note string
		guardians           []string
	}
	booked := map[string]entry{}
	if rows, err = tx.Query(ctx, `
		SELECT b.booking_id::text, b.student_id::text, st.first_name || ' ' || st.last_name, coalesce(b.note, ''),
		       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_booking_attendees a JOIN users u USING (user_id)
		             WHERE a.booking_id = b.booking_id AND may_confer(a.user_id, b.student_id, $2::date) ORDER BY u.last_name, u.first_name)
		FROM conference_bookings b JOIN conference_slots s USING (slot_id) JOIN students st USING (student_id)
		WHERE s.series_id = ANY($1::uuid[]) AND b.status = 'CONFIRMED'`, ids, iso(dayOf(now))); err != nil {
		return nil, err
	}
	var id string
	var e entry
	if _, err := pgx.ForEachRow(rows, []any{&id, &e.student, &e.name, &e.note, &e.guardians}, func() error {
		booked[id] = entry{student: e.student, name: e.name, note: e.note, guardians: slices.Clone(e.guardians)}
		return nil
	}); err != nil {
		return nil, err
	}
	families, err := mayCome(ctx, tx, now, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		c.Students = families[c.SeriesId]
		for _, x := range all {
			if x.series == c.SeriesId {
				b := booked[x.booking]
				c.Slots = append(c.Slots, &commv1.TeacherSlot{SlotId: x.id, StartsAt: hourOf(x.from), EndsAt: hourOf(x.to), Begun: x.begun(now), BookingId: x.booking,
					StudentId: b.student, StudentName: b.name, GuardianNames: b.guardians, Note: b.note})
			}
		}
	}
	return slices.DeleteFunc(list, func(c *commv1.TeacherConference) bool { return len(c.Slots) == 0 }), nil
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

// offering is the teacher slots are offered for: the caller herself, or for the office the teacher it names. The audiences are those
// of the teacher.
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

// GetConferenceForm is what the form for new slots offers.
func (s ConferenceService) GetConferenceForm(ctx context.Context, req *commv1.GetConferenceFormRequest) (*commv1.GetConferenceFormResponse, error) {
	out := &commv1.GetConferenceFormResponse{}
	return out, s.read(ctx, "reading the form", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		p = p.InView(req.GetView())
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		out.SeparateParents = r.separate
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
		form := &commv1.GetAnnouncementFormResponse{}
		if err := s.choices(ctx, tx, teacher, now, form); err != nil {
			return err
		}
		if out.Rounds, err = options(ctx, tx, `
			SELECT r.round_id::text, r.name FROM conference_rounds r JOIN conference_round_groups g USING (round_id) WHERE r.opened_at IS NOT NULL
			GROUP BY r.round_id, r.name HAVING max(g.day) >= $1::date ORDER BY min(g.day), r.name`, iso(dayOf(now))); err != nil {
			return err
		}
		out.Kinds, out.Classes, out.Students = form.Kinds, form.Classes, form.Students
		// Whom she teaches beyond them: a subject teacher without a class offers slots to these families.
		groups, err := s.taught(ctx, tx, now, teacher.UserID)
		out.Offerings = offeringOptions(groups)
		if len(groups) > 0 {
			out.Kinds = append(out.Kinds, toOffering)
		}
		return err
	})
}

func offeringOptions(groups []people.TaughtGroup) []*commv1.AudienceOption {
	var out []*commv1.AudienceOption
	for _, g := range groups {
		out = append(out, &commv1.AudienceOption{Id: g.ID, Name: g.Name})
	}
	return out
}

// taught are the groups a feature with lessons knows of the teacher on the school day.
func (s *Service) taught(ctx context.Context, tx pgx.Tx, now time.Time, teacher string) ([]people.TaughtGroup, error) {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	return s.People.Taught(ctx, tx, day, teacher)
}

// chosen are the groups of the teacher ("" for any teacher) that an audience names, with the name of the audience and the students; ok is false when one of
// them is not hers. seen are the students but for those who take part in none of them for their family yet: what the program sends by itself goes to them.
func (s *Service) chosen(ctx context.Context, tx pgx.Tx, now time.Time, teacher string, ids []string) (name string, students, seen []string, ok bool, err error) {
	groups, err := s.taught(ctx, tx, now, teacher)
	if err != nil {
		return "", nil, nil, false, err
	}
	var names []string
	for _, g := range groups {
		if slices.Contains(ids, g.ID) {
			names, students, seen = append(names, g.Name), append(students, g.Students...), append(seen, seenIn(g)...)
		}
	}
	slices.Sort(students)
	return strings.Join(names, ", "), slices.Compact(students), seen, len(names) == len(ids), nil
}

// seenIn are the students of a group whose families know that they take part.
func seenIn(g people.TaughtGroup) []string {
	return slices.DeleteFunc(slices.Clone(g.Students), func(id string) bool { return slices.Contains(g.Unseen, id) })
}

// times computes the slots of a series; the last one ends on the same day.
func times(day time.Time, req *commv1.PublishConferencesRequest, now time.Time) ([][2]time.Time, error) {
	count, minutes, pause := int(req.GetCount()), int(req.GetMinutes()), int(req.GetPause())
	switch {
	case !isClock(req.GetFirst()):
		return nil, invalid("times")
	case count < 1 || count > maxSlots:
		return nil, invalid("count")
	case minutes < 5 || minutes > 240:
		return nil, invalid("minutes")
	case pause < 0 || pause > 120:
		return nil, invalid("pause")
	}
	first, _ := time.Parse("15:04", req.GetFirst())
	begin := first.Hour()*60 + first.Minute()
	if begin+count*minutes+(count-1)*pause >= 24*60 {
		return nil, invalid("count")
	}
	at := func(m int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), m/60, m%60, 0, 0, clock.Zurich)
	}
	if !at(begin).After(now) {
		return nil, invalid("times")
	}
	out := make([][2]time.Time, count)
	for i := range out {
		from := begin + i*(minutes+pause)
		out[i] = [2]time.Time{at(from), at(from + minutes)}
	}
	return out, nil
}

// PublishConferences offers slots and tells the guardians who may book.
func (s ConferenceService) PublishConferences(ctx context.Context, req *commv1.PublishConferencesRequest) (*commv1.PublishConferencesResponse, error) {
	out := &commv1.PublishConferencesResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "PublishConferences", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		teacher, name, err := offering(ctx, tx, p, req.GetTeacherId())
		if err != nil {
			return err
		}
		a, err := parseAudience(req.GetAudience())
		if err != nil {
			return err
		}
		students, err := s.reach(ctx, tx, teacher, now, &a, teacher.UserID)
		if err != nil {
			return err
		}
		day, ok := parseDay(req.GetDay())
		if !ok || day.Before(dayOf(now)) {
			return invalid("day")
		}
		list, err := times(day, req, now)
		if err != nil {
			return err
		}
		id, err := offer(ctx, tx, p, now, teacher.UserID, day, a, req)
		if err != nil {
			return err
		}
		if err := countsFor(ctx, tx, req.GetRoundId(), id, students); err != nil {
			return err
		}
		if a.kind == toOffering {
			_, err = s.participants(ctx, tx, now, id, teacher.UserID, a.ids, true)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO conference_series_students (series_id, student_id) SELECT $1::uuid, unnest($2::uuid[])`, id, students)
		}
		if err != nil {
			return err
		}
		begins, ends := make([]time.Time, len(list)), make([]time.Time, len(list))
		for i, x := range list {
			begins[i], ends[i] = x[0], x[1]
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO conference_slots (series_id, teacher_user_id, period)
			SELECT $1::uuid, $2::uuid, tstzrange(f, t) FROM unnest($3::timestamptz[], $4::timestamptz[]) x(f, t)`, id, teacher.UserID, begins, ends)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == noOverlap {
			return refused("overlap")
		}
		if err != nil {
			return err
		}
		guardians, err := told(ctx, tx, dayOf(now), students)
		if err != nil {
			return err
		}
		// The teacher hears of slots the office offers for her.
		to := []recipient{{user: teacher.UserID, student: students[0]}}
		if req.GetRoundId() != "" && len(students) == 1 {
			team, err := column(ctx, tx, `SELECT user_id::text FROM conference_series_team WHERE series_id = $1::uuid`, id)
			if err != nil {
				return err
			}
			for _, u := range team {
				to = append(to, recipient{user: u, student: students[0]})
			}
		}
		for _, g := range guardians {
			to = append(to, recipient{user: g.user, student: g.student})
		}
		if err := send(ctx, tx, now, p.UserID, KindConferencesOpen, id, notify.Params{Subject: name, After: iso(day), Message: text}, oncePerPerson(to)); err != nil {
			return err
		}
		done, err := kept(ctx, tx, now, `WHERE c.series_id = $1::uuid`, id)
		if err != nil {
			return err
		}
		out.Conference = done[0]
		if err := followSeriesLater(ctx, tx, now, id, day); err != nil {
			return err
		}
		return conferencesLive(ctx, tx, now, id, teacher.UserID)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		done, err := kept(ctx, tx, now, `WHERE c.series_id = $1::uuid`, out.GetConference().GetSeriesId())
		if err == nil && len(done) > 0 {
			out.Conference = done[0]
		}
		return err
	})
}

// countsFor makes a series count for a round. For one child the team she has in the round comes too; for several the teacher is alone, because each has another.
func countsFor(ctx context.Context, tx pgx.Tx, round, id string, students []string) error {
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
	if len(students) != 1 {
		_, err := tx.Exec(ctx, `UPDATE conference_series SET round_id = $2::uuid WHERE series_id = $1::uuid`, id, round)
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE conference_series c SET round_id = $2::uuid, separate_parents = coalesce((SELECT x.separate FROM conference_round_students x WHERE x.round_id = $2::uuid AND x.student_id = $3::uuid), c.separate_parents)
		WHERE c.series_id = $1::uuid`, id, round, students[0]); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO conference_series_team (series_id, user_id, position) SELECT $1::uuid, t.user_id, t.position + 1 FROM conference_round_team t JOIN conference_series c ON c.series_id = $1::uuid
		WHERE t.round_id = $2::uuid AND t.student_id = $3::uuid AND t.user_id <> c.teacher_user_id`, id, round, students[0])
	return err
}

// offer stores the series; its audience is named as it reads today.
func offer(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, teacher string, day time.Time, a audience, req *commv1.PublishConferencesRequest) (id string, err error) {
	name := a.group
	if a.kind == toClasses {
		names, err := column(ctx, tx, `SELECT name FROM classes WHERE class_id = ANY($1::uuid[]) ORDER BY name`, a.ids)
		if err != nil {
			return "", err
		}
		name = strings.Join(names, ", ")
	}
	if long := []rune(name); len(long) > 200 {
		name = string(long[:200])
	}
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
	err = tx.QueryRow(ctx, `
		INSERT INTO conference_series (teacher_user_id, audience_kind, audience_name, day, room_id, minutes, separate_parents, created_by, created_at, audience_ids)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8::uuid, $9, $10::uuid[]) RETURNING series_id::text`,
		teacher, audienceNames[a.kind], name, day, room, req.GetMinutes(), req.GetSeparateParents(), p.UserID, now, append([]string{}, a.ids...)).Scan(&id)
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
// parent, by name alone; or that the child has one in this series or round already. but is the booking that is moved away and does not count.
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

// CancelConferenceDay cancels what a teacher has left on a day: her slots go, and every family booked is told once with one message.
func (s ConferenceService) CancelConferenceDay(ctx context.Context, req *commv1.CancelConferenceDayRequest) (*commv1.CancelConferenceDayResponse, error) {
	out := &commv1.CancelConferenceDayResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "CancelConferenceDay", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		teacher := req.GetTeacherId()
		if teacher == "" {
			teacher = p.UserID
		}
		if !isUUID(teacher) {
			return invalid("teacher_id")
		}
		if teacher != p.UserID && !isOffice(p) {
			return denied("teacher_id")
		}
		day, ok := parseDay(req.GetDay())
		if !ok {
			return invalid("day")
		}
		ids, err := column(ctx, tx, `
			SELECT slot_id::text FROM conference_slots s WHERE teacher_user_id = $1::uuid AND NOT EXISTS (SELECT 1 FROM conference_series c WHERE c.series_id = s.series_id AND c.group_id IS NOT NULL) AND NOT removed AND lower(period) > $2 AND (lower(period) AT TIME ZONE 'Europe/Zurich')::date = $3::date
			ORDER BY slot_id FOR UPDATE`, teacher, now, iso(day))
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return refused("no_slots")
		}
		n, err := endSlots(ctx, tx, now, p.UserID, ids, text)
		out.Cancelled = int32(n)
		return err
	})
}

// endSlots takes slots back with what is booked on them and tells the guardians and the teacher; the caller holds the slots.
func endSlots(ctx context.Context, tx pgx.Tx, now time.Time, actor string, ids []string, text string) (int, error) {
	list, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND b.slot_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE conference_slots SET removed = true WHERE slot_id = ANY($1::uuid[])`, ids); err != nil {
		return 0, err
	}
	for _, b := range list { // confirmed, and the caller holds their slots
		if _, err := cancel(ctx, tx, now, b, actor, true, text); err != nil {
			return 0, err
		}
	}
	if err := tellDay(ctx, tx, now, actor, list, text); err != nil {
		return 0, err
	}
	series, err := slots(ctx, tx, ` WHERE s.slot_id = ANY($1::uuid[]) ORDER BY s.series_id`, ids)
	if err != nil {
		return 0, err
	}
	for i, x := range series {
		if i == 0 || series[i-1].series != x.series {
			if err := conferencesLive(ctx, tx, now, x.series, x.teacher); err != nil {
				return 0, err
			}
		}
	}
	return len(list), nil
}

// tellDay tells everybody of the cancelled conferences once: whoever had several, a teacher or the parent of two children, reads them in
// one notice.
func tellDay(ctx context.Context, tx pgx.Tx, now time.Time, actor string, list []booking, text string) error {
	of := map[string][]booking{}
	for _, b := range list {
		for _, u := range append(slices.Clone(b.slot.people), b.users...) {
			of[u] = append(of[u], b)
		}
	}
	for _, u := range slices.Sorted(slices.Values(keys(of))) {
		b := of[u][0]
		if len(of[u]) == 1 {
			if err := tell(ctx, tx, now, actor, KindConferenceOff, b.student, b.slot, text, u); err != nil {
				return err
			}
			continue
		}
		which := make([]string, len(of[u]))
		for i, x := range of[u] {
			which[i] = x.studentName + " " + hourOf(x.slot.from)
		}
		batch := notify.NewBatch(actor, now)
		if err := addToBatch(ctx, tx, now, batch, notify.Notice{Kind: KindConferenceDayOff, SubjectKind: notify.SubjectStudent, SubjectID: b.student, RelatedID: b.slot.series,
			Params: notify.Params{Before: strings.Join(which, ", "), After: iso(dayOf(b.slot.from)), Subject: b.slot.teacherName, Message: text}}, u); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
	}
	return nil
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
