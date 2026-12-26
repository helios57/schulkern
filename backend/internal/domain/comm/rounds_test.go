package comm_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

const (
	ryser = "daniel.ryser@example.ch"

	primar = "Primarschule"
	upper  = "Orientierungsschule"

	booked        = commv1.ConferenceStatus_CONFERENCE_STATUS_BOOKED
	assigned      = commv1.ConferenceStatus_CONFERENCE_STATUS_ASSIGNED
	wantsOther    = commv1.ConferenceStatus_CONFERENCE_STATUS_OTHER
	wantsNone     = commv1.ConferenceStatus_CONFERENCE_STATUS_NONE
	stillOpen     = commv1.ConferenceStatus_CONFERENCE_STATUS_OPEN
	notRegistered = commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_REGISTERED
	notInvited    = commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_INVITED
)

// morning are the slots of 20 minutes of the tests.
var morning = []string{"08:00", "08:25", "08:50", "09:15", "09:50", "10:15", "10:40", "11:05", "11:35", "12:00", "12:25", "12:50", "13:15"}

func (s *site) level(name string) string {
	return get[string](s, `SELECT level_id::text FROM school_levels WHERE name = $1`, name)
}

func (s *site) date(title, day string) string {
	return get[string](s, `
		INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day)
		SELECT (SELECT academic_year_id FROM academic_years WHERE period @> $2::date), kind_id, $1, $2::date, $2::date FROM date_kinds WHERE name = 'Elterngespräche' RETURNING date_id::text`, title, day)
}

// newRound is a round on Wednesday 4 November 2026 with the deadline of 28 October: for all in the primary school, voluntary above.
func (s *site) newRound() *commv1.ConferenceRound {
	date := s.date("Elterngespräche", "2026-11-04")
	return &commv1.ConferenceRound{Name: "1. Elterngespräch", Groups: []*commv1.ConferenceGroup{
		{DateId: date, Deadline: day(2026, 10, 28), Settings: &commv1.ConferenceSettings{LevelId: s.level(primar), Minutes: 20, Starts: morning, ForAll: true, Remind: true, RemindDays: 3, Assign: true}},
		{DateId: date, Deadline: day(2026, 10, 28), Settings: &commv1.ConferenceSettings{LevelId: s.level(upper), Minutes: 35, Starts: []string{"08:00", "08:40", "09:20", "10:00", "10:40", "11:20", "12:00"},
			Remind: true, RemindDays: 3}},
	}}
}

func (s *site) saveRound(email string, r *commv1.ConferenceRound) (string, error) {
	out, err := s.rounds.SaveConferenceRound(s.as(email), &commv1.SaveConferenceRoundRequest{IdempotencyKey: key(), Round: r})
	return out.GetRoundId(), err
}

func (s *site) readRound(email, id string) *commv1.GetConferenceRoundResponse {
	s.t.Helper()
	out, err := s.rounds.GetConferenceRound(s.as(email), &commv1.GetConferenceRoundRequest{RoundId: id})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// opened makes a round and opens it.
func (s *site) opened(before ...func(id string)) string {
	s.t.Helper()
	id, err := s.saveRound(andrea, s.newRound())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, do := range before {
		do(id)
	}
	s.openRound(id)
	return id
}

func (s *site) openRound(id string) int32 {
	s.t.Helper()
	out, err := s.rounds.OpenConferenceRound(s.as(andrea), &commv1.OpenConferenceRoundRequest{IdempotencyKey: key(), RoundId: id, Version: s.readRound(andrea, id).Round.Version})
	if err != nil {
		s.t.Fatal(err)
	}
	s.run()
	return out.Invited
}

// row is the conference of a child, of the guardian with the first name when there are two; nil without one.
func (s *site) row(email, id, child string, guardian ...string) *commv1.ConferenceRow {
	s.t.Helper()
	for _, r := range s.readRound(email, id).Rows {
		if r.StudentName == child && (len(guardian) == 0 || slices.Contains(r.GuardianNames, guardian[0])) {
			return r
		}
	}
	return nil
}

// child sets how the conference of a child is held.
func (s *site) child(email, id, name string, change func(*commv1.SaveConferenceChildRequest)) error {
	s.t.Helper()
	r := s.row(andrea, id, name)
	if r == nil {
		return errors.New("not in the round")
	}
	req := &commv1.SaveConferenceChildRequest{IdempotencyKey: key(), RoundId: id, StudentId: r.StudentId, Version: r.Version, Separate: r.Separate}
	for _, m := range r.RoundTeam {
		req.Team = append(req.Team, m.UserId)
	}
	change(req)
	_, err := s.rounds.SaveConferenceChild(s.as(email), req)
	return err
}

func (s *site) block(email, id, user, from, to string, accept bool) (*commv1.BlockConferenceTimeResponse, error) {
	return s.rounds.BlockConferenceTime(s.as(email), &commv1.BlockConferenceTimeRequest{IdempotencyKey: key(), RoundId: id, UserId: user, Day: day(2026, 11, 4), StartsAt: from, EndsAt: to, Accept: accept})
}

// blocked is the error of block.
func (s *site) blocked(email, id, user, from, to string) error {
	_, err := s.block(email, id, user, from, to, false)
	return err
}

// offers are the slots of a round that a guardian finds for a child.
func (s *site) offers(email, first string) *commv1.FamilyConference {
	s.t.Helper()
	for _, c := range s.family(email).Conferences {
		if c.StudentName == first && c.Round != nil {
			return c
		}
	}
	return nil
}

func startsOf(c *commv1.FamilyConference) string {
	var out []string
	for _, x := range c.GetSlots() {
		out = append(out, strings.TrimSpace(x.StartsAt+" "+x.Beside))
	}
	return strings.Join(out, ", ")
}

func (s *site) slotAt(email, first, start string) string {
	s.t.Helper()
	for _, x := range s.offers(email, first).GetSlots() {
		if x.StartsAt == start {
			return x.SlotId
		}
	}
	s.t.Fatalf("%s finds no slot at %s for %s", email, start, first)
	return ""
}

func (s *site) answerRound(email, first string, a commv1.ConferenceAnswer, note string) error {
	c := s.offers(email, first)
	_, err := s.conferences.AnswerConference(s.as(email), &commv1.AnswerConferenceRequest{IdempotencyKey: key(), SeriesId: c.GetSeriesId(), StudentId: c.GetStudentId(), Answer: a, Note: note})
	return err
}

func (s *site) bookWith(email, slot, student, note string) error {
	_, err := s.conferences.BookConference(s.as(email), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: student, Note: note, AcceptOverlap: true})
	return err
}

// morningOf goes from morning to morning, 05:30, up to a day and runs what is due.
func (s *site) morningOf(month time.Month, d int) {
	s.t.Helper()
	for now := s.clock.Now().In(clock.Zurich); ; now = now.AddDate(0, 0, 1) {
		at := time.Date(now.Year(), now.Month(), now.Day(), 5, 30, 0, 0, clock.Zurich)
		if at.After(s.clock.Now()) {
			s.clock.Set(at)
			s.run()
		}
		if at.Month() == month && at.Day() == d {
			return
		}
	}
}

// overlaps counts the pairs of conferences and blocked times of one person at the same time, worked out from the bookings themselves.
func (s *site) overlaps() int {
	const all = `SELECT p.user_id, s.period, s.slot_id::text AS id FROM conference_slots s JOIN conference_bookings b ON b.slot_id = s.slot_id AND b.status = 'CONFIRMED'
			CROSS JOIN LATERAL conference_people(s.series_id) p
		UNION ALL SELECT user_id, period, busy_id::text FROM conference_busy WHERE slot_id IS NULL`
	return get[int](s, `SELECT count(*) FROM (`+all+`) a JOIN (`+all+`) b ON a.user_id = b.user_id AND a.id < b.id AND a.period && b.period`)
}

// UJ-04.S90 to S94: a round from the preparation to the assignment.
func TestRounds_theWholeWay(t *testing.T) {
	s := newSite(t)
	id, err := s.saveRound(andrea, s.newRound())
	if err != nil {
		t.Fatal(err)
	}
	s.run()
	// Her coach is the team of a child without an earlier conference, and he hears of the round.
	if r := s.row(lukas, id, "Keller Leo"); r == nil || len(r.Team) != 1 || r.Team[0].Name != "Lukas Meier" || r.Status != 0 || !r.Manage {
		t.Fatalf("before the opening: %v", r)
	}
	s.last(lukas, "1. Elterngespräch am 04.11.2026: Bitte Gesprächsteams prüfen und Zeiten sperren, in denen du nicht da bist.")
	if c := s.family(mirjam).Conferences; len(c) != 0 {
		t.Errorf("a family finds the slots before they are open: %v", c)
	}
	// The coach takes a colleague of the care along, and she blocks two hours in two steps.
	if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][2]string{{"08:00", "09:00"}, {"09:00", "10:00"}} {
		if _, err := s.block(claudia, id, "", x[0], x[1], false); err != nil {
			t.Fatal(err)
		}
	}
	if b := s.readRound(claudia, id).Blocks; len(b) != 1 || b[0].StartsAt != "08:00" || b[0].EndsAt != "10:00" {
		t.Errorf("two times that touch are one: %v", b)
	}
	if s.row(andrea, id, "Aeschlimann Ben") != nil {
		t.Error("Ben is in the kindergarten: he is not in the round")
	}
	if err := s.child(andrea, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Excluded, r.Reason = true, "Schon viele Gespräche" }); err != nil {
		t.Fatal(err)
	}
	if n := s.openRound(id); n < 40 {
		t.Errorf("%d families are invited", n)
	}
	got := s.told(mirjam)
	for _, want := range []string{"1. Elterngespräch für Norah am 04.11.2026: Falls Sie ein Gespräch wünschen, tragen Sie sich bitte bis am 28.10.2026 ein. Ohne Anmeldung findet kein Gespräch statt.",
		"1. Elterngespräch für Leo am 04.11.2026: Bitte tragen Sie sich bis am 28.10.2026 ein. Sonst teilen wir Ihnen einen Termin zu."} {
		if !slices.Contains(got, want) {
			t.Errorf("Mirjam was told %q, not %q", got, want)
		}
	}
	if got := s.told(sandra); len(got) != 0 {
		t.Errorf("the family of a child who is not invited was told %q", got)
	}
	s.want("her own block now", s.blocked(claudia, id, "", "12:00", "13:00"), codes.FailedPrecondition, "opened")

	// Only the times at which both are free; nothing says why the others are not there.
	leo, norah := s.student("Leo", "Keller"), s.norah()
	s.eq("Leo", startsOf(s.offers(mirjam, "Leo")), "10:15, 10:40, 11:05, 11:35, 12:00, 12:25, 12:50, 13:15")
	if n := len(s.family(mirjam).Together); n == 0 {
		t.Error("no times that follow each other are suggested for the two")
	}
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "10:15"), leo, false); err != nil {
		t.Fatal(err)
	}
	s.eq("Norah", startsOf(s.offers(mirjam, "Norah")), "08:00, 08:40, 09:20 Leo 10:15, 10:40 Leo 10:15, 11:20, 12:00")
	if r := s.row(lukas, id, "Keller Leo"); r.Status != booked || r.StartsAt != "10:15" {
		t.Errorf("Leo is booked: %v", r)
	}

	// Three days before the deadline whoever has not answered is reminded, once.
	s.morningOf(time.October, 25)
	s.last(mirjam, "Falls Sie ein Elterngespräch für Norah wünschen, tragen Sie sich bitte bis am 28.10.2026 ein. Ohne Anmeldung findet kein Gespräch statt.")
	n := len(s.told(mirjam))
	s.morningOf(time.October, 28)
	if got := s.told(mirjam); len(got) != n {
		t.Errorf("she was reminded again: %q", got[n:])
	}
	// The morning after it everybody of the primary school has a time, nobody two at once, and nobody above was assigned one.
	s.morningOf(time.October, 29)
	below := s.row(andrea, id, "Keller Leo").GroupId
	for _, r := range s.readRound(andrea, id).Rows {
		want := assigned
		switch {
		case r.StudentName == "Wyss Mael":
			want = notInvited
		case r.StudentName == "Keller Leo":
			want = booked
		case r.GroupId != below:
			want = notRegistered
		}
		if r.Status != want {
			t.Errorf("%s: %s, want %s", r.StudentName, r.Status, want)
		}
	}
	if n := s.overlaps(); n != 0 {
		t.Errorf("%d times two conferences at once", n)
	}
	s.last(mirjam, "Gespräch zu Leo am 04.11.2026, 10:15 mit Lukas Meier, Claudia Schmid: Der Termin steht fest.")
	if got := s.told(lukas); !slices.Contains(got, "1. Elterngespräch am 04.11.2026: Die Frist ist vorbei, die Termine stehen fest.") {
		t.Errorf("the team hears %q", got)
	}
	// Now only the school changes it.
	b := s.family(mirjam).Bookings[0]
	if !b.Fixed {
		t.Error("the page still offers a change")
	}
	s.want("a cancellation after the deadline", s.off(mirjam, b.BookingId, ""), codes.FailedPrecondition, "deadline")
	s.want("an answer after the deadline", s.answerRound(mirjam, "Norah", commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER, ""), codes.FailedPrecondition, "deadline")
	times := func(student string) []*commv1.ConferenceTime {
		free, err := s.rounds.ListConferenceTimes(s.as(lukas), &commv1.ListConferenceTimesRequest{RoundId: id, StudentId: student})
		if err != nil || len(free.Times) == 0 {
			t.Fatalf("the coach finds no time: %v", err)
		}
		return free.Times
	}
	to := times(leo)[0]
	if _, err := s.conferences.MoveConference(s.as(lukas), &commv1.MoveConferenceRequest{IdempotencyKey: key(), BookingId: b.BookingId, SlotId: to.SlotId}); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier, Claudia Schmid: neu am 04.11.2026, "+to.StartsAt+" statt am 04.11.2026, 10:15.")
	// A voluntary conference can still be entered by the school.
	if err := s.enter(lukas, times(norah)[0].SlotId, norah, s.user(mirjam)); err != nil {
		t.Error(err)
	}
	if n := s.overlaps(); n != 0 {
		t.Errorf("%d times two conferences at once", n)
	}
}

// UJ-04.S93: another date, no conference, and asking again; the assignment after the two days.
func TestRounds_insteadOfASlot(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	if err := s.answerRound(mirjam, "Leo", commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER, "Lieber am Abend"); err != nil {
		t.Fatal(err)
	}
	s.last(lukas, "Elterngespräch von Leo: Die Familie möchte wenn möglich einen anderen Termin.")
	if err := s.answerRound(sandra, "Mael", commv1.ConferenceAnswer_CONFERENCE_ANSWER_NONE, ""); err != nil {
		t.Fatal(err)
	}
	if r := s.row(lukas, id, "Keller Leo"); r.Status != wantsOther || r.Note != "Lieber am Abend" {
		t.Errorf("Leo: %v", r)
	}
	if r := s.offers(reto, "Mael").Round; r.Answer != commv1.ConferenceAnswer_CONFERENCE_ANSWER_NONE {
		t.Errorf("the other parent does not read the answer: %v", r)
	}
	leo := s.student("Leo", "Keller")
	decline := func(email string) error {
		_, err := s.rounds.DeclineOtherDate(s.as(email), &commv1.DeclineOtherDateRequest{IdempotencyKey: key(), RoundId: id, StudentId: leo, Guardians: []string{s.user(mirjam)}, Message: "Leider sind wir ausgebucht."})
		return err
	}
	s.want("another teacher", decline(ryser), codes.PermissionDenied, "student")
	// Neither is assigned a slot at the deadline.
	s.morningOf(time.October, 29)
	if a, b := s.row(lukas, id, "Keller Leo").Status, s.row(lukas, id, "Wyss Mael").Status; a != wantsOther || b != wantsNone {
		t.Fatalf("after the deadline: %s, %s", a, b)
	}
	if err := decline(lukas); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Elterngespräch von Leo: Ein anderer Termin ist leider nicht möglich. Bitte wählen Sie bis am 31.10.2026 einen freien Zeitslot. Sonst teilen wir Ihnen einen Termin zu. [Leider sind wir ausgebucht.]")
	s.want("twice", decline(lukas), codes.FailedPrecondition, "answer")
	if c := s.offers(mirjam, "Leo"); c.Round.Over || len(c.Slots) == 0 {
		t.Errorf("she cannot choose any more: %v", c)
	}
	s.morningOf(time.October, 31)
	if r := s.row(lukas, id, "Keller Leo"); r.Status != stillOpen {
		t.Errorf("on her last day: %s", r.Status)
	}
	s.morningOf(time.November, 1)
	r := s.row(lukas, id, "Keller Leo")
	if r.Status != assigned {
		t.Fatalf("after the two days: %s", r.Status)
	}
	s.last(mirjam, "Gespräch zu Leo am 04.11.2026, "+r.StartsAt+" mit Lukas Meier: Schulkern hat diesen Termin zugeteilt.")
}

// UJ-04.S93: a coach opens a date of his own for one child; it counts for the round.
func TestRounds_aDateOfHisOwn(t *testing.T) {
	s := newSite(t)
	id := s.opened(func(id string) {
		if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }); err != nil {
			t.Fatal(err)
		}
	})
	leo := s.student("Leo", "Keller")
	if err := s.answerRound(mirjam, "Leo", commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER, ""); err != nil {
		t.Fatal(err)
	}
	own := s.offer(lukas, &commv1.PublishConferencesRequest{IdempotencyKey: key(), Day: day(2026, 11, 5), First: "17:00", Count: 1, Minutes: 20, RoundId: id,
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, GroupName: "Leo", Ids: []string{leo}}})
	if own.TeacherName != "Lukas Meier, Claudia Schmid" {
		t.Errorf("who comes: %s", own.TeacherName)
	}
	s.last(claudia, "Elterngespräche mit Lukas Meier am 05.11.2026: Die Termine sind aufgeschaltet.")
	s.morningOf(time.October, 30) // it stays hers to take after the deadline
	if _, err := s.book(mirjam, own.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if r := s.row(claudia, id, "Keller Leo"); r.Status != booked || r.Day.Day != 5 || r.StartsAt != "17:00" || len(r.Team) != 2 {
		t.Errorf("in the list of the round: %v", r)
	}
	s.want("a second one", s.bookWith(mirjam, own.Slots[0].SlotId, leo, ""), codes.FailedPrecondition, "booked")
}

// UJ-04.E92: after the opening only the office blocks a time, and the family that had it chooses again.
func TestRounds_theOfficeBlocks(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	leo := s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:50"), leo, false); err != nil {
		t.Fatal(err)
	}
	him := s.user(lukas)
	s.want("another person", s.blocked(ryser, id, him, "08:00", "12:00"), codes.PermissionDenied, "user_id")
	s.want("himself", s.blocked(lukas, id, "", "08:00", "12:00"), codes.FailedPrecondition, "opened")
	s.want("somebody of no team", s.blocked(andrea, id, s.user(claudia), "08:00", "12:00"), codes.PermissionDenied, "user_id")
	s.want("the wrong way round", s.blocked(andrea, id, him, "12:00", "08:00"), codes.InvalidArgument, "times")
	s.morningOf(time.October, 30)
	asked, err := s.block(andrea, id, him, "08:00", "11:00", false)
	if err != nil || !slices.Contains(asked.Names, "Leo") {
		t.Fatalf("she is not asked: %v %v", asked, err)
	}
	if r := s.row(andrea, id, "Keller Leo"); r.Status != booked {
		t.Fatalf("asking changed something: %s", r.Status)
	}
	if _, err := s.block(andrea, id, him, "08:00", "11:00", true); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Gespräch zu Leo am 04.11.2026, 08:50: Das Gesprächsteam ist dann nicht da. Bitte wählen Sie bis am 01.11.2026 einen neuen Termin. Sonst teilen wir Ihnen einen Termin zu.")
	if got := s.told(lukas); !strings.HasSuffix(got[len(got)-1], "abgesagt.") {
		t.Errorf("he hears %q", got[len(got)-1])
	}
	if got := startsOf(s.offers(mirjam, "Leo")); got == "" || strings.Contains(got, "08:") || strings.Contains(got, "10:") {
		t.Errorf("she is offered a blocked time: %s", got)
	}
	blocks := s.readRound(andrea, id).Blocks
	if len(blocks) != 1 || len(s.readRound(ryser, id).Blocks) != 0 {
		t.Errorf("the blocks: %v", blocks)
	}
	unblock := func(email string) error {
		_, err := s.rounds.UnblockConferenceTime(s.as(email), &commv1.UnblockConferenceTimeRequest{IdempotencyKey: key(), BlockId: blocks[0].BlockId})
		return err
	}
	s.want("a colleague frees it", unblock(ryser), codes.PermissionDenied, "user_id")
	s.want("he frees it", unblock(lukas), codes.FailedPrecondition, "opened")
	if err := unblock(andrea); err != nil {
		t.Error(err)
	}
	s.want("twice", unblock(andrea), codes.NotFound, "block")
}

// UJ-04.S92, E93: one conference for both parents, or one each, and then neither learns of the other's.
func TestRounds_separatedParents(t *testing.T) {
	s := newSite(t)
	s.apart()
	id := s.opened()
	mael := s.student("Mael", "Wyss")
	if _, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, false); err != nil {
		t.Fatal(err)
	}
	s.eq("he sees it", s.mine(reto), "Mael bei Lukas Meier 08:00-08:20 mit Sandra Wyss")
	s.last(reto, "Gespräch zu Mael am 04.11.2026, 08:00: gebucht.")
	apart := func(yes bool) error {
		return s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = yes })
	}
	s.want("while one is booked", apart(true), codes.FailedPrecondition, "booked")
	for _, email := range []string{sandra, reto} {
		if err := s.off(email, s.family(email).Bookings[0].BookingId, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := apart(true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:25"), mael, false); err != nil {
		t.Fatal(err)
	}
	c := s.offers(reto, "Mael")
	if c.Booked || c.Theirs != nil || strings.Contains(startsOf(c), "08:25") {
		t.Errorf("he learns of hers: %v", c)
	}
	if _, err := s.book(reto, s.slotAt(reto, "Mael", "08:50"), mael, false); err != nil {
		t.Fatal(err)
	}
	s.eq("his", s.mine(reto), "Mael bei Lukas Meier 08:50-09:10")
	s.eq("hers", s.mine(sandra), "Mael bei Lukas Meier 08:25-08:45")
	if a, b := s.row(lukas, id, "Wyss Mael", "Reto"), s.row(lukas, id, "Wyss Mael", "Sandra"); a.StartsAt != "08:50" || b.StartsAt != "08:25" || len(a.GuardianNames) != 1 {
		t.Errorf("the list: %v, %v", a, b)
	}
}

// REQ-CUST-SAFE-012: whoever a pickup restriction names is in no conference of the others, is assigned none, and may still ask for one of his own.
func TestRounds_aRestrictionNamesHim(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.banReto(mael)
	id := s.opened()
	if got := s.told(reto); len(got) != 0 {
		t.Errorf("he was told %q", got)
	}
	if _, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, false); err != nil {
		t.Fatal(err)
	}
	s.eq("his page", s.mine(reto), "")
	if c := s.offers(reto, "Mael"); c.Theirs != nil || c.Booked {
		t.Errorf("he learns of hers: %v", c)
	}
	if _, err := s.book(reto, s.slotAt(reto, "Mael", "09:15"), mael, false); err != nil {
		t.Fatal(err)
	}
	s.eq("hers", s.mine(sandra), "Mael bei Lukas Meier 08:00-08:20")
	if r := s.row(lukas, id, "Wyss Mael", "Reto"); r == nil || r.StartsAt != "09:15" || len(r.GuardianNames) != 1 {
		t.Errorf("the coach sees both: %v", r)
	}
}
