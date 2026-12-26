package seed

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The rounds of conferences of the public demo (feature comm, #516, REQ-CUST-COMM-025): the templates a school of this kind begins with, one round that is
// open, so a family chooses a slot, and one that is prepared, so the teams are set and the slots opened. The dates lie ahead whenever the demo is restored.

// demoTimes are the beginnings of the slots of a level for a length in minutes.
type demoTimes struct {
	level   string
	minutes int32
	starts  []string
	forAll  bool
}

var (
	middleTimes = demoTimes{"Mittelstufe", 20, []string{"08:00", "08:25", "08:50", "09:15", "09:50", "10:15", "10:40", "11:05", "11:30", "12:05", "12:30", "13:00"}, true}
	basisTimes  = demoTimes{"Basisstufe", 25, []string{"08:00", "08:40", "09:20", "10:00", "10:40", "11:20", "12:00"}, true}
)

// demoPlans are the two templates.
var demoPlans = []struct {
	name   string
	levels []demoTimes
	ahead  int // how many days from now its round is
	open   bool
}{
	{"1. Elterngespräch", []demoTimes{{"Oberstufe", 20, []string{"08:00", "08:25", "08:50", "09:15", "09:50", "10:15", "10:40", "11:05", "11:35", "12:00", "12:25", "12:50", "13:15"}, true}, middleTimes, basisTimes}, 28, true},
	{"2. Elterngespräch", []demoTimes{{"Oberstufe", 35, []string{"08:00", "08:40", "09:20", "10:00", "10:40", "11:20", "12:00", "12:40", "13:20"}, false}, middleTimes, basisTimes}, 70, false},
}

// demoDeadline is how many days before the round the families choose, demoRemind how many days before that they are reminded.
const demoDeadline, demoRemind = 14, 3

func (d *daily) conferences() error {
	svc, office := comm.NewRoundsIn(d.tx, feature.Deps{Clock: instant{d.now}, Log: d.run(comm.Name).Log}), d.as(Karin)
	for _, p := range demoPlans {
		var groups []*commv1.ConferenceSettings
		for _, x := range p.levels {
			var level string
			err := d.tx.QueryRow(d.ctx, `SELECT level_id::text FROM school_levels WHERE name = $1`, x.level).Scan(&level)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // a school without the levels of the demo
			}
			if err != nil {
				return err
			}
			groups = append(groups, &commv1.ConferenceSettings{LevelId: level, Minutes: x.minutes, Starts: x.starts, ForAll: x.forAll, Assign: x.forAll, DeadlineDays: demoDeadline, Remind: true, RemindDays: demoRemind})
		}
		if len(groups) == 0 {
			return nil
		}
		if _, err := svc.SaveConferencePlan(office, &commv1.SaveConferencePlanRequest{IdempotencyKey: d.key(), Plan: &commv1.ConferencePlan{Name: p.name, Groups: groups}}); err != nil {
			return err
		}
		date, day, err := d.conferenceDate(p.name, p.ahead)
		if err != nil || date == "" {
			return err // in the last weeks of a school year there is no round to come
		}
		round := &commv1.ConferenceRound{Name: p.name}
		for _, g := range groups {
			round.Groups = append(round.Groups, &commv1.ConferenceGroup{Settings: g, DateId: date, Deadline: localDate(day.AddDate(0, 0, -demoDeadline))})
		}
		out, err := svc.SaveConferenceRound(office, &commv1.SaveConferenceRoundRequest{IdempotencyKey: d.key(), Round: round})
		if err != nil {
			return err
		}
		if p.open {
			if _, err := svc.OpenConferenceRound(office, &commv1.OpenConferenceRoundRequest{IdempotencyKey: d.key(), RoundId: out.RoundId, Version: 1}); err != nil {
				return err
			}
		}
	}
	return nil
}

// conferenceDate writes a date for a round on the first Wednesday so many days ahead that is a school day; "" when the school year is over by then.
func (d *daily) conferenceDate(title string, ahead int) (id string, day time.Time, err error) {
	z := d.now.In(clock.Zurich)
	from := time.Date(z.Year(), z.Month(), z.Day()+ahead, 0, 0, 0, 0, time.UTC)
	err = d.tx.QueryRow(d.ctx, `SELECT s FROM school_days($1::date, $1::date + 60) s WHERE extract(isodow FROM s) = 3 ORDER BY s LIMIT 1`, from.Format(time.DateOnly)).Scan(&day)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		return "", day, err
	}
	err = d.tx.QueryRow(d.ctx, `
		INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, starts_at, ends_at)
		SELECT y.academic_year_id, k.kind_id, $1, $2::date, $2::date, '08:00', '14:00' FROM released_years y, date_kinds k WHERE y.period @> $2::date AND k.name = 'Elterngespräche' RETURNING date_id::text`,
		title, day.Format(time.DateOnly)).Scan(&id)
	return id, day, err
}

// conferenceNotes are the examples of the notes (slice 9B.45; REQ-CUST-COMM-028, -029): a conference about Leo that took place with an internal note and one that
// is shared with his mother, and two short talks, one of them not shared.
func (d *daily) conferenceNotes() error {
	if d.keys == nil {
		return nil
	}
	var student, guardian, booking string
	err := d.tx.QueryRow(d.ctx, `
		SELECT s.student_id::text, g.guardian_id::text FROM students s JOIN student_guardians sg USING (student_id) JOIN guardians g USING (guardian_id)
		WHERE s.external_id = 'S-1011' AND g.user_id = $1::uuid AND sg.valid_period @> $2::date AND EXISTS (SELECT 1 FROM attending_stays($2::date) a WHERE a.student_id = s.student_id)`, d.users["UP-01"], d.today).Scan(&student, &guardian)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var day time.Time
	err = d.tx.QueryRow(d.ctx, `SELECT s FROM school_days($1::date - 30, $1::date - 7) s ORDER BY s DESC LIMIT 1`, d.today).Scan(&day)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), 16, 0, 0, 0, clock.Zurich)
	lukas := d.users[Lukas.Persona]
	if err := d.tx.QueryRow(d.ctx, `
		WITH c AS (INSERT INTO conference_series (teacher_user_id, audience_kind, day, minutes, separate_parents, created_by, created_at) VALUES ($1::uuid, 'COACHEES', $2::date, 30, false, $1::uuid, $3::timestamptz - interval '20 days') RETURNING series_id),
		     k AS (INSERT INTO conference_series_students (series_id, student_id) SELECT series_id, $4::uuid FROM c),
		     s AS (INSERT INTO conference_slots (series_id, teacher_user_id, period) SELECT series_id, $1::uuid, tstzrange($3, $3::timestamptz + interval '30 minutes') FROM c RETURNING slot_id)
		INSERT INTO conference_bookings (slot_id, student_id, booked_by, booked_at) SELECT slot_id, $4::uuid, $5::uuid, $3::timestamptz - interval '10 days' FROM s RETURNING booking_id::text`,
		lukas, day.Format(time.DateOnly), at, student, d.users["UP-01"]).Scan(&booking); err != nil {
		return err
	}
	if _, err := d.tx.Exec(d.ctx, `INSERT INTO conference_booking_attendees (booking_id, user_id) VALUES ($1::uuid, $2::uuid)`, booking, d.users["UP-01"]); err != nil {
		return err
	}
	svc := comm.NoteService{Service: comm.NewRoundsIn(d.tx, feature.Deps{Clock: instant{d.now}, Log: d.run(comm.Name).Log, FieldKeys: d.keys}).Service}
	who := d.as(Lukas)
	for kind, text := range map[commv1.ConferenceNoteKind]string{
		commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_INTERNAL: "Leo wirkt zufrieden. Beim Rechnen braucht er mehr Zeit, wir schauen es im Team an.",
		commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS:  "Leo hat sich gut eingelebt und liest viel.\n\nAbgemacht: Er übt zweimal pro Woche das Einmaleins. Wir schauen im Frühling zusammen, wie es läuft.",
	} {
		if _, err := svc.SaveConferenceNote(who, &commv1.SaveConferenceNoteRequest{IdempotencyKey: d.key(), BookingId: booking, Kind: kind, Text: text}); err != nil {
			return err
		}
	}
	list, err := svc.ListConferenceNotes(who, &commv1.ListConferenceNotesRequest{StudentId: student})
	if err != nil {
		return err
	}
	for _, e := range list.GetEntries() {
		if e.GetBookingId() != booking {
			continue
		}
		req := &commv1.ShareConferenceNoteRequest{IdempotencyKey: d.key(), NoteId: e.GetDraft().GetNoteId(), RowVersion: e.GetDraft().GetRowVersion()}
		for _, r := range e.GetReaders() {
			req.ReaderIds = append(req.ReaderIds, r.GetId())
		}
		if _, err := svc.ShareConferenceNote(who, req); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		kind       commv1.ShortTalkKind
		days       int
		time, text string
	}{
		{commv1.ShortTalkKind_SHORT_TALK_KIND_PHONE, 3, "16:40", "Leo hat zu Hause vom neuen Werkraum erzählt. Die Mutter fragt nach dem Material, ich schicke ihr die Liste."},
		{commv1.ShortTalkKind_SHORT_TALK_KIND_IN_PERSON, 1, "12:05", "Kurz beim Abholen: Leo hat das Lesebuch wieder gefunden."},
	} {
		z := d.now.In(clock.Zurich)
		if _, err := svc.SaveShortTalk(who, &commv1.SaveShortTalkRequest{IdempotencyKey: d.key(), TalkId: d.key(), StudentId: student, Kind: x.kind, Day: localDate(time.Date(z.Year(), z.Month(), z.Day()-x.days, 0, 0, 0, 0, time.UTC)),
			StartsAt: x.time, GuardianId: guardian, Text: x.text}); err != nil {
			return err
		}
	}
	return nil
}
