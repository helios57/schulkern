package comm_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"google.golang.org/grpc/codes"
)

// meanwhile runs second while first has done its work and has not committed: neither can tell anybody before both have come as far as they can.
func (s *site) meanwhile(first, second func() error) (error, error) {
	s.t.Helper()
	ctx := context.Background()
	hold, err := s.pool.Begin(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `LOCK TABLE notifications, domain_events IN SHARE MODE`); err != nil {
		s.t.Fatal(err)
	}
	waiting := func(n int) func() bool {
		return func() bool {
			return get[int](s, `SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == n
		}
	}
	one, two := make(chan error, 1), make(chan error, 1)
	go func() { one <- first() }()
	testfx.Eventually(s.t, "the first one waits", waiting(1))
	go func() { two <- second() }()
	testfx.Eventually(s.t, "both wait", waiting(2))
	if err := hold.Rollback(ctx); err != nil {
		s.t.Fatal(err)
	}
	return <-one, <-two
}

// taken is whether somebody of the school is taken by a slot.
func (s *site) takenBy(slot, email string) bool {
	return get[bool](s, `SELECT EXISTS (SELECT 1 FROM conference_busy WHERE slot_id = $1::uuid AND user_id = $2::uuid)`, slot, s.user(email))
}

// Her team changes while her family books or moves: whoever is new is taken then and hears of it (UJ-04.E90).
func TestRounds_theTeamChangesBesideABooking(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	join := func(child, email string) func() error {
		return func() error {
			return s.child(lukas, id, child, func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(email)) })
		}
	}
	slot := s.slotAt(mirjam, "Leo", "08:50")
	if a, b := s.meanwhile(func() error { return s.bookWith(mirjam, slot, leo, "") }, join("Keller Leo", hofer)); a != nil || b != nil {
		t.Fatal(a, b)
	}
	if !s.takenBy(slot, hofer) || !s.takenBy(slot, lukas) {
		t.Error("the new person of the team is free at the time of the conference")
	}
	s.last(hofer, "Gespräch zu Leo mit Lukas Meier, Miriam Hofer am 04.11.2026, 08:50: für dich eingetragen.")

	// The same beside a move.
	b, to := s.family(mirjam).Bookings[0], s.slotAt(mirjam, "Leo", "09:15")
	move := func() error { _, err := s.moveTo(mirjam, b.BookingId, to, true); return err }
	if a, b := s.meanwhile(move, join("Keller Leo", ryser)); a != nil || b != nil {
		t.Fatal(a, b)
	}
	if !s.takenBy(to, ryser) || s.takenBy(slot, ryser) {
		t.Error("the new person is not taken at the new time")
	}
	s.last(ryser, "Gespräch zu Leo mit Lukas Meier, Miriam Hofer, Daniel Ryser am 04.11.2026, 09:15: für dich eingetragen.")
	// Separate conferences while one is booked are refused, also when the booking is a moment old.
	first, second := s.meanwhile(func() error { return s.bookWith(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, "") }, func() error {
		return s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = true })
	})
	if first != nil {
		t.Fatal(first)
	}
	s.want("beside a booking", second, codes.FailedPrecondition, "booked")
}

// The nightly maintenance runs before the look of the morning: a conference to come of a child who has left is ended by the morning, which tells everybody (REQ-CUST-COMM-027).
func TestRounds_retentionLeavesTheMorningItsWork(t *testing.T) {
	s := newSite(t)
	s.opened()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	own := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	if _, err := s.book(sandra, own.Slots[0].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-17', '2026-09-22') WHERE student_id = ANY($1::uuid[])`, []string{leo, mael})
	night := func(d int) {
		s.clock.Set(time.Date(2026, 9, d, 3, 30, 0, 0, clock.Zurich))
		if err := comm.Retention(context.Background(), s.pool, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	night(22)
	s.morningOf(time.September, 22)
	got := s.told(lukas)
	for _, want := range []string{"Dein Gespräch am 04.11.2026, 08:00 findet nicht statt: Das Kind hat die Schule verlassen.", "Dein Gespräch am 07.10.2026, 16:00 findet nicht statt: Das Kind hat die Schule verlassen."} {
		if !slices.Contains(got, want) {
			t.Errorf("nobody told him %q, only %q", want, got)
		}
	}
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 04.11.2026, 08:00: abgesagt.")
	s.last(sandra, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 16:00: abgesagt.")
	// Once they are told nothing of it stays.
	night(23)
	if n := get[int](s, `SELECT count(*)::int FROM conference_bookings`); n != 0 {
		t.Errorf("%d conferences of children who left", n)
	}
}

// A child who is taken into a round after its deadline chooses for two days, and is assigned a slot afterwards (REQ-CUST-COMM-026).
func TestRounds_takenInAfterTheDeadline(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.apart()
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-17', '2026-10-01') WHERE student_id = $1::uuid`, leo)
	id := s.opened()
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-17', '2027-07-03') WHERE student_id = $1::uuid`, leo)
	s.morningOf(time.October, 30)
	if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Excluded = false }); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "1. Elterngespräch für Leo am 04.11.2026: Bitte tragen Sie sich bis am 01.11.2026 ein. Sonst teilen wir Ihnen einen Termin zu.")
	if c := s.offers(mirjam, "Leo"); c.Round.Over || len(c.Slots) == 0 {
		t.Errorf("she cannot choose: %v", c)
	}
	// Mael's parents come apart from now on: each of them is asked once more.
	if err := s.off(lukas, s.family(sandra).Bookings[0].BookingId, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = true }); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{sandra, reto} {
		s.last(email, "1. Elterngespräch für Mael am 04.11.2026: Bitte tragen Sie sich bis am 01.11.2026 ein. Sonst teilen wir Ihnen einen Termin zu.")
	}
	s.morningOf(time.November, 1)
	if r := s.row(lukas, id, "Keller Leo"); r.Status != stillOpen {
		t.Errorf("on her last day: %s", r.Status)
	}
	s.morningOf(time.November, 2)
	for _, r := range []*commv1.ConferenceRow{s.row(lukas, id, "Keller Leo"), s.row(lukas, id, "Wyss Mael", "Reto"), s.row(lukas, id, "Wyss Mael", "Sandra")} {
		if r.Status != assigned {
			t.Errorf("%s after the two days: %s", r.StudentName, r.Status)
		}
	}
}

// father makes a member of the staff the only guardian of a child.
func (s *site) father(email, student string) {
	s.t.Helper()
	s.exec(`DELETE FROM student_guardians WHERE student_id = $1::uuid`, student)
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2) ON CONFLICT DO NOTHING`, s.user(email), monday)
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, valid_period, custody, academic_view, billing, pickup, consent_authority, info_only)
		SELECT $1::uuid, guardian_id, daterange('2026-08-17', NULL), true, true, false, true, true, false FROM guardians WHERE user_id = $2::uuid`, student, s.user(email))
}

// bothAtOnce counts the conferences somebody attends as a parent while she holds another one for the school.
func (s *site) bothAtOnce() int {
	return get[int](s, `SELECT count(*)::int FROM conference_booking_attendees a JOIN conference_bookings b USING (booking_id) JOIN conference_slots s USING (slot_id)
		JOIN conference_busy y ON y.user_id = a.user_id AND y.period && s.period AND y.slot_id <> s.slot_id WHERE b.status = 'CONFIRMED'`)
}

// A parent who works at the school is in one place: the assignment leaves the time free, and whoever books or enters is asked (UJ-04.E90).
func TestRounds_aParentOfTheStaff(t *testing.T) {
	const child = "Nussbaum Anna"
	t.Run("assigned", func(t *testing.T) {
		s := newSite(t)
		s.father(lukas, s.student("Anna", "Nussbaum"))
		id := s.opened()
		s.morningOf(time.October, 29)
		if a, b := s.row(andrea, id, child), s.row(andrea, id, "Keller Leo"); a.Status != assigned || b.Status != assigned {
			t.Fatalf("%v, %v", a, b)
		}
		if n := s.bothAtOnce(); n != 0 {
			t.Errorf("%d times he is in two places", n)
		}
	})
	s := newSite(t)
	anna, leo, mael := s.student("Anna", "Nussbaum"), s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.father(lukas, anna)
	id := s.opened()
	if _, err := s.book(lukas, s.slotAt(lukas, "Anna", "08:00"), anna, false); err != nil {
		t.Fatal(err)
	}
	early := func(c *commv1.FamilyConference) bool { return strings.Contains(startsOf(c), "08:00") }
	if early(s.offers(mirjam, "Leo")) {
		t.Error("a family is offered the time at which he is a father")
	}
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:25"), leo, false); err != nil {
		t.Fatal(err)
	}
	// The other way round he is asked, with the conference he holds then.
	b := s.family(lukas).Bookings[0]
	to := s.slotAt(lukas, "Anna", "08:25")
	asked, err := s.moveTo(lukas, b.BookingId, to, false)
	if err != nil || asked.Warning != commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP || asked.Other.GetStudentName() != "Leo" || asked.Other.StartsAt != "08:25" || asked.Next.GetStartsAt() != "08:50" {
		t.Errorf("he is not asked: %v %v", asked, err)
	}
	// So is the office, by name alone, on both sides.
	enter := func(slot, student string, guardians ...string) *commv1.EnterConferenceResponse {
		out, err := s.conferences.EnterConference(s.as(andrea), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: student, Guardians: guardians})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	at := func(student, start string) string {
		return get[string](s, `SELECT s.slot_id::text FROM conference_slots s JOIN conference_series c USING (series_id) JOIN conference_series_students x USING (series_id)
			WHERE c.group_id IS NOT NULL AND x.student_id = $1::uuid AND to_char(lower(s.period) AT TIME ZONE 'Europe/Zurich', 'HH24:MI') = $2`, student, start)
	}
	if out := enter(at(anna, "08:25"), anna, s.user(lukas)); !slices.Equal(out.Names, []string{"Lukas Meier"}) {
		t.Errorf("he holds a conference then: %v", out)
	}
	if out := enter(at(mael, "08:00"), mael, s.user(sandra)); !slices.Equal(out.Names, []string{"Lukas Meier"}) {
		t.Errorf("he is a father then: %v", out)
	}
	s.morningOf(time.October, 29)
	if r := s.row(andrea, id, "Wyss Mael"); r.Status != assigned {
		t.Errorf("Mael: %v", r)
	}
	if n := s.bothAtOnce(); n != 0 {
		t.Errorf("%d times he is in two places", n)
	}
}

// Who was there stays as it was: the team does not change after the conference (REQ-CUST-COMM-027).
func TestRounds_theTeamAfterTheConference(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	leo := s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	s.want("a colleague afterwards", s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }), codes.FailedPrecondition, "held")
	list, err := s.rounds.ListChildConferences(s.as(lukas), &commv1.ListChildConferencesRequest{StudentId: leo})
	if err != nil || len(list.Conferences) != 1 || !slices.Equal(list.Conferences[0].Team, []string{"Lukas Meier"}) {
		t.Errorf("who was there: %v %v", list, err)
	}
}

// REQ-CUST-COMM-027: about her own child somebody of the staff reads what a parent reads, a conference or an answer, and nothing of how the school plans it.
func TestRounds_herOwnChildInTheList(t *testing.T) {
	s := newSite(t)
	anna := s.student("Anna", "Nussbaum")
	s.father(lukas, anna)
	id := s.opened(func(id string) {
		if err := s.child(andrea, id, "Nussbaum Anna", func(r *commv1.SaveConferenceChildRequest) { r.Excluded, r.Reason, r.Separate = true, "Grund", true }); err != nil {
			t.Fatal(err)
		}
	})
	if r := s.row(lukas, id, "Nussbaum Anna"); r != nil {
		t.Errorf("he reads that she is not invited: %v", r)
	}
	if err := s.child(andrea, id, "Nussbaum Anna", func(r *commv1.SaveConferenceChildRequest) { r.Excluded = false }); err != nil {
		t.Fatal(err)
	}
	if r := s.row(lukas, id, "Nussbaum Anna"); r != nil {
		t.Errorf("without a conference and an answer: %v", r)
	}
	if err := s.answerRound(lukas, "Anna", commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER, "abends"); err != nil {
		t.Fatal(err)
	}
	if r := s.row(lukas, id, "Nussbaum Anna"); r == nil || r.Status != wantsOther || r.Separate {
		t.Errorf("his answer: %v", r)
	}
}

// The only person of a team leaves the school: the conference ends, the school admins hear that a team is missing, and with a new one the family chooses again.
func TestRounds_nobodyLeftInTheTeam(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	leo := s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false); err != nil {
		t.Fatal(err)
	}
	before := len(s.told(karin))
	s.morningOf(time.October, 27)
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(lukas))
	s.morningOf(time.October, 28)
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 04.11.2026, 08:00: abgesagt.")
	got := s.told(karin)[before:]
	if len(got) != 1 || !strings.HasPrefix(got[0], "1. Elterngespräch: Lukas Meier ist nicht mehr da. Für ") || !strings.HasSuffix(got[0], " Gespräche braucht es ein neues Gesprächsteam.") {
		t.Fatalf("the school admin hears %q", got)
	}
	s.morningOf(time.October, 30)
	if again := s.told(karin)[before:]; len(again) != 1 {
		t.Errorf("she hears it every morning: %q", again)
	}
	if r := s.row(andrea, id, "Keller Leo"); r.Status != stillOpen || r.Unplaced {
		t.Errorf("without a team: %v", r)
	}
	if err := s.child(karin, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = []string{s.user(hofer)} }); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "1. Elterngespräch für Leo am 04.11.2026: Bitte tragen Sie sich bis am 01.11.2026 ein. Sonst teilen wir Ihnen einen Termin zu.")
	if c := s.offers(mirjam, "Leo"); c.Round.Over || len(c.Slots) == 0 || c.TeacherName != "Miriam Hofer" {
		t.Errorf("she cannot choose: %v", c)
	}
	s.morningOf(time.November, 2)
	if r := s.row(andrea, id, "Keller Leo"); r.Status != assigned {
		t.Errorf("after the two days: %v", r)
	}
}

// A date of his own has the people who offered it; the team of the round is another thing, and is what the sheet of the child changes.
func TestRounds_aDateOfHisOwnKeepsTheTeam(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	leo := s.student("Leo", "Keller")
	own := s.offer(lukas, &commv1.PublishConferencesRequest{IdempotencyKey: key(), Day: day(2026, 11, 5), First: "17:00", Count: 1, Minutes: 20, RoundId: id,
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, GroupName: "Leo", Ids: []string{leo}}})
	if _, err := s.book(mirjam, own.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }); err != nil {
		t.Fatal(err)
	}
	names := func(list []*commv1.ConferencePerson) (out []string) {
		for _, p := range list {
			out = append(out, p.Name)
		}
		return out
	}
	r := s.row(lukas, id, "Keller Leo")
	if !slices.Equal(names(r.Team), []string{"Lukas Meier"}) || !slices.Equal(names(r.RoundTeam), []string{"Lukas Meier", "Claudia Schmid"}) {
		t.Errorf("who comes: %v, the team: %v", names(r.Team), names(r.RoundTeam))
	}
	if r := s.row(claudia, id, "Wyss Mael"); r == nil || len(r.RoundTeam) != 0 {
		t.Errorf("a colleague of the level reads the settings: %v", r)
	}
}
