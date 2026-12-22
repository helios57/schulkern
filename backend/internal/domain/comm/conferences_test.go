package comm_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

const (
	offering    = commv1.AudienceKind_AUDIENCE_KIND_OFFERING
	petra       = "petra.lang@example.ch"
	overlap     = commv1.ConferenceWarning_CONFERENCE_WARNING_OVERLAP
	childBooked = commv1.ConferenceWarning_CONFERENCE_WARNING_CHILD_BOOKED
	noWarning   = commv1.ConferenceWarning_CONFERENCE_WARNING_UNSPECIFIED
)

// afternoon is the series of UJ-04: six slots of 30 minutes from 16:00 on Wednesday 7 October 2026.
func afternoon(to *commv1.Audience) *commv1.PublishConferencesRequest {
	return &commv1.PublishConferencesRequest{IdempotencyKey: key(), Audience: to, Day: day(2026, 10, 7), First: "16:00", Count: 6, Minutes: 30, SeparateParents: true}
}

func (s *site) klasse(name string) *commv1.Audience {
	return &commv1.Audience{Kind: classes, Ids: []string{s.class(name)}}
}

func (s *site) offer(email string, req *commv1.PublishConferencesRequest) *commv1.TeacherConference {
	s.t.Helper()
	out, err := s.conferences.PublishConferences(s.as(email), req)
	if err != nil {
		s.t.Fatal(err)
	}
	s.run()
	return out.Conference
}

func (s *site) book(email, slot, student string, anyway bool) (*commv1.BookConferenceResponse, error) {
	return s.conferences.BookConference(s.as(email), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: student, AcceptOverlap: anyway})
}

func (s *site) join(email, booking string) error {
	_, err := s.conferences.JoinConference(s.as(email), &commv1.JoinConferenceRequest{IdempotencyKey: key(), BookingId: booking})
	return err
}

// slotOf is where a booking is now.
func (s *site) slotOf(booking string) string {
	s.t.Helper()
	return get[string](s, `SELECT coalesce((SELECT slot_id::text FROM conference_bookings WHERE booking_id::text = $1), '')`, booking)
}

// off cancels a booking; the slot goes too when the school cancels.
func (s *site) off(email, booking, message string) error {
	_, err := s.conferences.CancelConference(s.as(email), &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: booking, Message: message, RemoveSlot: true, SlotId: s.slotOf(booking)})
	return err
}

func (s *site) remove(email, slot string) error {
	_, err := s.conferences.RemoveConferenceSlot(s.as(email), &commv1.RemoveConferenceSlotRequest{IdempotencyKey: key(), SlotId: slot})
	return err
}

func (s *site) enter(email, slot, student string, guardians ...string) error {
	_, err := s.conferences.EnterConference(s.as(email), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: student, Guardians: guardians, Message: "Wie besprochen.", AcceptOverlap: true})
	return err
}

func (s *site) family(email string) *commv1.ListFamilyConferencesResponse {
	s.t.Helper()
	out, err := s.conferences.ListFamilyConferences(s.as(email), &commv1.ListFamilyConferencesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// kept is the list of a teacher as "16:00 Leo Keller (Mirjam Keller) | 16:30 -".
func (s *site) kept(email string) string {
	s.t.Helper()
	out, err := s.conferences.ListTeacherConferences(s.as(email), &commv1.ListTeacherConferencesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	var rows []string
	for _, c := range out.Conferences {
		for _, x := range c.Slots {
			row := x.StartsAt + " -"
			if x.BookingId != "" {
				row = fmt.Sprintf("%s %s (%s)", x.StartsAt, x.StudentName, strings.Join(x.GuardianNames, "+"))
			}
			rows = append(rows, row)
		}
	}
	return strings.Join(rows, " | ")
}

// mine is the list of a guardian's own conferences.
func (s *site) mine(email string) string {
	s.t.Helper()
	var rows []string
	for _, b := range s.family(email).Bookings {
		row := fmt.Sprintf("%s bei %s %s-%s", b.StudentName, b.TeacherName, b.StartsAt, b.EndsAt)
		if len(b.WithNames) > 0 {
			row += " mit " + strings.Join(b.WithNames, "+")
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, " | ")
}

// last checks the newest notice of a person.
func (s *site) last(email, want string) {
	s.t.Helper()
	if got := s.told(email); len(got) == 0 || got[len(got)-1] != want {
		s.t.Errorf("%s was told %q, want %q last", email, got, want)
	}
}

func (s *site) eq(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
	}
}

// norah is the student with the account nora.keller@example.ch, Mirjam's second child.
func (s *site) norah() string {
	return get[string](s, `SELECT s.student_id::text FROM students s JOIN users u USING (user_id) WHERE u.email = $1`, nora)
}

// UJ-04.S3: the siblings' conferences at the same time warn, with the next free slot; booking anyway is allowed.
func TestConferences_siblings(t *testing.T) {
	s := newSite(t)
	leo, norah := s.student("Leo", "Keller"), s.norah()
	req := afternoon(s.klasse("3./4. Klasse"))
	req.Message = "Bitte meldet euch bis Freitag."
	a, b := s.offer(lukas, req), s.offer(petra, afternoon(s.klasse("OS 7/8")))
	s.wantTold(mirjam, "Elterngespräche mit Lukas Meier am 07.10.2026: Die Termine sind aufgeschaltet. [Bitte meldet euch bis Freitag.]",
		"Elterngespräche mit Petra Lang am 07.10.2026: Die Termine sind aufgeschaltet.")
	s.wantTold(lukas)

	out, err := s.conferences.BookConference(s.as(mirjam), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: a.Slots[0].SlotId, StudentId: leo, Note: " Lesen  zu Hause "})
	if err != nil || out.Warning != noWarning || out.Booking.StartsAt != "16:00" || out.Booking.StudentName != "Leo" {
		t.Fatalf("Leo's: %v %v", out, err)
	}
	s.wantTold(lukas, "Gespräch zu Leo am 07.10.2026, 16:00: gebucht.")
	if got, _ := s.conferences.ListTeacherConferences(s.as(lukas), &commv1.ListTeacherConferencesRequest{}); got.Conferences[0].Slots[0].Note != "Lesen zu Hause" {
		t.Errorf("the note: %v", got.Conferences[0].Slots[0])
	}

	// The second one overlaps: nothing is stored, and the same key books it anyway.
	again := &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: b.Slots[0].SlotId, StudentId: norah}
	out, err = s.conferences.BookConference(s.as(mirjam), again)
	if err != nil || out.Warning != overlap || out.Other.GetStudentName() != "Leo" || out.Next.GetStartsAt() != "16:30" || out.Booking != nil {
		t.Fatalf("the overlap: %v %v", out, err)
	}
	s.eq("nothing is stored", s.mine(mirjam), "Leo bei Lukas Meier 16:00-16:30")
	next := out.Next.SlotId
	again.AcceptOverlap = true
	if out, err = s.conferences.BookConference(s.as(mirjam), again); err != nil || out.Warning != noWarning {
		t.Fatalf("anyway: %v %v", out, err)
	}
	if err := s.off(mirjam, out.Booking.BookingId, ""); err != nil {
		t.Fatal(err)
	}
	if out, err = s.book(mirjam, next, norah, false); err != nil || out.Warning != noWarning {
		t.Fatalf("the next one: %v %v", out, err)
	}
	// Her own cancellation never takes the slot away.
	if list := s.family(mirjam); len(list.Bookings) != 2 || len(list.Conferences) != 2 || !list.Conferences[0].Booked || !list.Conferences[1].Booked || len(list.Conferences[1].Slots) != 6 {
		t.Errorf("her page: %v", list)
	}
	_, err = s.book(mirjam, a.Slots[2].SlotId, leo, false)
	s.want("a second one for Leo", err, codes.FailedPrecondition, "booked")
}

// UJ-04.S10: with separate slots each parent has her own and never learns of the other's.
func TestConferences_separatedParents(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	s.graf(mael)
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	hers, err := s.book(reto, x.Slots[2].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	seen := s.family(sandra)
	if len(seen.Bookings) != 0 || len(seen.Conferences) != 1 || seen.Conferences[0].Booked || !seen.Conferences[0].Separate || seen.Conferences[0].Slots[2].Free {
		t.Errorf("Sandra sees: %v", seen)
	}
	if out, err := s.book(sandra, x.Slots[4].SlotId, mael, false); err != nil || out.Warning != noWarning {
		t.Fatalf("Sandra's own: %v %v", out, err)
	}
	s.eq("Lukas's list", s.kept(lukas), "16:00 - | 16:30 - | 17:00 Mael Wyss (Reto Wyss) | 17:30 - | 18:00 Mael Wyss (Sandra Wyss) | 18:30 -")
	const offered = "Elterngespräche mit Lukas Meier am 07.10.2026: Die Termine sind aufgeschaltet."
	s.wantTold(reto, offered)
	s.wantTold(sandra, offered)
	s.want("she joins what she may not know", s.join(sandra, hers.Booking.BookingId), codes.PermissionDenied, "booking")

	// The information-only father has nothing here, while the others were told.
	s.wantTold(daniel)
	if d := s.family(daniel); len(d.Conferences)+len(d.Bookings) != 0 {
		t.Errorf("Daniel sees %v", d)
	}
	_, err = s.book(daniel, x.Slots[0].SlotId, mael, false)
	s.want("Daniel books", err, codes.PermissionDenied, "student")
	s.want("Daniel joins", s.join(daniel, hers.Booking.BookingId), codes.PermissionDenied, "booking")
}

// UJ-04.E9: without separate slots the second parent is asked to join; one signs off, the conference stays; the last one frees it.
func TestConferences_together(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	req := afternoon(s.klasse("3./4. Klasse"))
	req.SeparateParents = false
	x := s.offer(lukas, req)
	if _, err := s.book(reto, x.Slots[2].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	out, err := s.book(sandra, x.Slots[3].SlotId, mael, false)
	if err != nil || out.Warning != childBooked || out.Other.GetStartsAt() != "17:00" || !slices.Equal(out.Other.WithNames, []string{"Reto Wyss"}) || out.Booking != nil {
		t.Fatalf("the child has one: %v %v", out, err)
	}
	id := out.Other.BookingId
	if err := s.join(sandra, id); err != nil {
		t.Fatal(err)
	}
	s.want("she joins twice", s.join(sandra, id), codes.FailedPrecondition, "booked")
	s.want("another family joins", s.join(mirjam, id), codes.PermissionDenied, "booking")
	s.want("nobody's booking", s.join(mirjam, key()), codes.PermissionDenied, "booking")
	s.want("no booking", s.join(mirjam, "x"), codes.PermissionDenied, "booking")
	const both = "Gespräch zu Mael am 07.10.2026, 17:00: Der andere Elternteil kommt auch."
	s.last(reto, both)
	s.last(lukas, both)
	s.eq("Sandra's own", s.mine(sandra), "Mael bei Lukas Meier 17:00-17:30 mit Reto Wyss")

	if err := s.off(reto, id, ""); err != nil {
		t.Fatal(err)
	}
	s.last(sandra, "Gespräch zu Mael am 07.10.2026, 17:00: Ein Elternteil kommt nicht mehr, das Gespräch bleibt.")
	s.eq("Sandra comes alone", s.kept(lukas), "16:00 - | 16:30 - | 17:00 Mael Wyss (Sandra Wyss) | 17:30 - | 18:00 - | 18:30 -")
	s.want("he has none any more", s.off(reto, id, ""), codes.PermissionDenied, "booking")
	if err := s.off(sandra, id, ""); err != nil {
		t.Fatal(err)
	}
	s.last(lukas, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 17:00: abgesagt.")
	s.want("it is cancelled", s.off(sandra, id, ""), codes.FailedPrecondition, "cancelled")
	s.want("he joins a cancelled one", s.join(reto, id), codes.FailedPrecondition, "cancelled")
	if c := s.family(sandra).Conferences[0]; !c.Slots[2].Free || c.Cancelled != nil {
		t.Errorf("the slot is free again, and she cancelled it herself: %v", c)
	}
}

// couple gives Reto and Sandra one household record.
func (s *site) couple() {
	s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('3000', 'Bern', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = ANY($1::uuid[])`, []string{s.user(reto), s.user(sandra)})
}

// Guardians with one household record have one conference, also with separate slots.
func TestConferences_oneHousehold(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.couple()
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	if _, err := s.book(reto, x.Slots[0].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	if s.family(sandra).Conferences[0].Separate {
		t.Error("a couple reads that each of them books a slot")
	}
	out, err := s.book(sandra, x.Slots[1].SlotId, mael, false)
	if err != nil || out.Warning != childBooked {
		t.Fatalf("%v %v", out, err)
	}
	if err := s.join(sandra, out.Other.BookingId); err != nil {
		t.Fatal(err)
	}
	s.eq("one conference", s.kept(lukas), "16:00 Mael Wyss (Reto Wyss+Sandra Wyss) | 16:30 - | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
}

// UJ-04.E1: two book the last slot at once, one wins; two parents of a household who book at once end up with one conference.
func TestConferences_race(t *testing.T) {
	s := newSite(t)
	req := afternoon(s.klasse("3./4. Klasse"))
	req.Count = 1
	x := s.offer(lukas, req)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.couple()
	atOnce := func(calls ...func() error) []error {
		errs := make([]error, len(calls))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, call := range calls {
			wg.Go(func() { <-start; errs[i] = call() })
		}
		close(start)
		wg.Wait()
		return errs
	}
	booking := func(email, slot, student string) func() error {
		return func() error { _, err := s.book(email, slot, student, false); return err }
	}
	errs := atOnce(booking(mirjam, x.Slots[0].SlotId, leo), booking(reto, x.Slots[0].SlotId, mael))
	slices.SortFunc(errs, func(a, b error) int { return int(status.Code(a)) - int(status.Code(b)) })
	if errs[0] != nil {
		t.Fatal(errs)
	}
	s.want("the slower one", errs[1], codes.AlreadyExists, "taken")

	req = afternoon(s.klasse("3./4. Klasse"))
	req.Day = day(2026, 10, 8)
	y := s.offer(lukas, req)
	for _, err := range atOnce(booking(reto, y.Slots[0].SlotId, mael), booking(sandra, y.Slots[1].SlotId, mael)) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := get[int](s, `SELECT count(*)::int FROM conference_bookings JOIN conference_slots USING (slot_id) WHERE series_id = $1::uuid`, y.SeriesId); n != 1 {
		t.Errorf("%d conferences for Mael", n)
	}

	// The teacher takes a slot back while a family books it: one of the two goes through.
	errs = atOnce(booking(mirjam, y.Slots[3].SlotId, leo), func() error { return s.remove(lukas, y.Slots[3].SlotId) })
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("both or none went through: %v", errs)
	}
}

// UJ-04.S42: the teacher cancels with a message and takes the slot back; the family is told and asked for a new date.
func TestConferences_theTeacherCancels(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	req := afternoon(s.klasse("3./4. Klasse"))
	req.RoomId, req.Pause = get[string](s, `SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`), 5
	x := s.offer(lukas, req)
	if x.RoomName == "" || x.AudienceName != "3./4. Klasse" || x.Slots[1].StartsAt != "16:35" || len(x.Students) != 9 {
		t.Errorf("the series: %v", x)
	}
	out, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	id := out.Booking.BookingId
	s.want("another teacher", s.off(hofer, id, ""), codes.PermissionDenied, "booking")
	s.want("another family", s.off(reto, id, ""), codes.PermissionDenied, "booking")
	s.want("nothing", s.off(lukas, "x", ""), codes.PermissionDenied, "booking")
	s.want("a long message", s.off(lukas, id, strings.Repeat("a", 501)), codes.InvalidArgument, "message")
	s.want("a booked slot is not taken back", s.remove(lukas, x.Slots[0].SlotId), codes.FailedPrecondition, "booked")
	if err := s.off(lukas, id, "Ich bin an einer Weiterbildung."); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:00: abgesagt. [Ich bin an einer Weiterbildung.]")
	c := s.family(mirjam).Conferences[0]
	if c.Cancelled.GetByName() != "Lukas Meier" || c.Cancelled.GetStartsAt() != "16:00" || c.Cancelled.GetMessage() != "Ich bin an einer Weiterbildung." || len(c.Slots) != 5 || c.Booked {
		t.Errorf("her page: %v", c)
	}
	_, err = s.book(mirjam, x.Slots[0].SlotId, leo, false)
	s.want("the removed slot", err, codes.FailedPrecondition, "removed")
	if _, err := s.book(mirjam, x.Slots[1].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if c := s.family(mirjam).Conferences[0]; c.Cancelled != nil || !c.Booked {
		t.Errorf("with a new one the message goes: %v", c)
	}
	// The freed time can be offered again.
	one := afternoon(s.klasse("3./4. Klasse"))
	one.Count = 1
	s.offer(lukas, one)
	s.want("another teacher removes", s.remove(hofer, x.Slots[5].SlotId), codes.PermissionDenied, "slot")
	s.want("no slot", s.remove(lukas, "x"), codes.NotFound, "slot")
	s.want("nobody's slot", s.remove(lukas, key()), codes.NotFound, "slot")
	if err := s.remove(andrea, x.Slots[5].SlotId); err != nil {
		t.Fatal(err)
	}
	s.eq("Lukas's list", s.kept(lukas), "16:35 Leo Keller (Mirjam Keller) | 17:10 - | 17:45 - | 18:20 - | 16:00 -")
}

// The office offers slots for a teacher; it and the teacher enter a family, also a second time for the child.
func TestConferences_theOffice(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	form := func(email, teacher string) (*commv1.GetConferenceFormResponse, error) {
		return s.conferences.GetConferenceForm(s.as(email), &commv1.GetConferenceFormRequest{TeacherId: teacher})
	}
	f, err := form(andrea, "")
	if err != nil || len(f.Teachers) == 0 || len(f.Kinds) != 0 || !f.SeparateParents || len(f.Rooms) == 0 {
		t.Fatalf("the office chooses first: %v %v", f, err)
	}
	if f, err = form(andrea, s.user(lukas)); err != nil || !slices.Equal(f.Kinds, []commv1.AudienceKind{classes, coaches, inGroup}) || len(f.Classes) != 1 {
		t.Fatalf("Lukas's audiences: %v %v", f, err)
	}
	if f, err = form(lukas, ""); err != nil || len(f.Teachers) != 0 || len(f.Kinds) != 3 {
		t.Fatalf("his own: %v %v", f, err)
	}
	_, err = form(lukas, s.user(petra))
	s.want("a teacher for another one", err, codes.PermissionDenied, "teacher_id")
	for _, id := range []string{"x", key(), s.user(mirjam)} {
		_, err = form(andrea, id)
		s.want("no teacher", err, codes.InvalidArgument, "teacher_id")
	}

	req := afternoon(&commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{mael}})
	req.TeacherId = s.user(lukas)
	x := s.offer(andrea, req)
	s.wantTold(lukas, "Elterngespräche mit Lukas Meier am 07.10.2026: Die Termine sind aufgeschaltet.")
	if x.AudienceName != "Waldgruppe" || len(x.Students) != 1 || len(x.Students[0].Guardians) != 2 {
		t.Errorf("the series: %v", x)
	}
	if err := s.enter(lukas, x.Slots[0].SlotId, mael, s.user(sandra)); err != nil {
		t.Fatal(err)
	}
	if err := s.enter(andrea, x.Slots[1].SlotId, mael, s.user(sandra), s.user(reto), s.user(reto)); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{reto, lukas, sandra} {
		s.last(who, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 16:30: für dich eingetragen. [Wie besprochen.]")
	}
	s.want("a taken one", s.enter(lukas, x.Slots[0].SlotId, mael, s.user(reto)), codes.AlreadyExists, "taken")
	s.want("another teacher", s.enter(petra, x.Slots[2].SlotId, mael, s.user(reto)), codes.PermissionDenied, "slot")
	s.want("nobody", s.enter(lukas, x.Slots[2].SlotId, mael), codes.InvalidArgument, "guardians")
	s.want("a stranger", s.enter(lukas, x.Slots[2].SlotId, mael, s.user(mirjam)), codes.InvalidArgument, "guardians")
	s.want("another child", s.enter(lukas, x.Slots[2].SlotId, s.student("Leo", "Keller"), s.user(mirjam)), codes.InvalidArgument, "student_id")
	s.want("no slot", s.enter(lukas, key(), mael, s.user(reto)), codes.NotFound, "slot")
	_, err = s.conferences.EnterConference(s.as(lukas), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: x.Slots[2].SlotId, StudentId: mael, Message: strings.Repeat("a", 501)})
	s.want("a long message", err, codes.InvalidArgument, "message")
	s.eq("the office's list", s.kept(andrea), "16:00 Mael Wyss (Sandra Wyss) | 16:30 Mael Wyss (Reto Wyss+Sandra Wyss) | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
	s.eq("another teacher's", s.kept(petra), "")
}

// A slot that has begun takes nothing any more; after the day the pages are empty.
func TestConferences_begun(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	out, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 10, 7, 16, 0, 0, 0, clock.Zurich))
	_, err = s.book(reto, x.Slots[0].SlotId, mael, false)
	s.want("it has begun", err, codes.FailedPrecondition, "begun")
	s.want("cancelling it", s.off(mirjam, out.Booking.BookingId, ""), codes.FailedPrecondition, "begun")
	s.want("joining it", s.join(mirjam, out.Booking.BookingId), codes.FailedPrecondition, "begun")
	s.want("entering it", s.enter(lukas, x.Slots[0].SlotId, mael, s.user(reto)), codes.FailedPrecondition, "begun")
	list := s.family(mirjam)
	if len(list.Conferences[0].Slots) != 5 || !list.Bookings[0].Begun {
		t.Errorf("at 16:00: %v", list)
	}
	s.clock.Set(time.Date(2026, 10, 7, 23, 0, 0, 0, clock.Zurich))
	if list := s.family(mirjam); len(list.Conferences) != 0 || len(list.Bookings) != 1 {
		t.Errorf("in the evening: %v", list)
	}
	s.clock.Set(time.Date(2026, 10, 8, 0, 0, 0, 0, clock.Zurich))
	if list := s.family(mirjam); len(list.Conferences)+len(list.Bookings) != 0 || s.kept(lukas) != "" {
		t.Errorf("the next day: %v", list)
	}
}

// What the form refuses, field by field.
func TestConferences_refused(t *testing.T) {
	s := newSite(t)
	type request = commv1.PublishConferencesRequest
	for name, x := range map[string]struct {
		change func(r *request)
		code   codes.Code
		want   string
	}{
		"no audience":       {func(r *request) { r.Audience = nil }, codes.InvalidArgument, "audience"},
		"another class":     {func(r *request) { r.Audience = s.klasse("Basisstufe") }, codes.PermissionDenied, "audience"},
		"the whole school":  {func(r *request) { r.Audience = &commv1.Audience{Kind: school} }, codes.PermissionDenied, "audience"},
		"yesterday":         {func(r *request) { r.Day = day(2026, 9, 20) }, codes.InvalidArgument, "day"},
		"no day":            {func(r *request) { r.Day = nil }, codes.InvalidArgument, "day"},
		"already begun":     {func(r *request) { r.Day, r.First = day(2026, 9, 21), "10:12" }, codes.InvalidArgument, "times"},
		"no time":           {func(r *request) { r.First = "16" }, codes.InvalidArgument, "times"},
		"none":              {func(r *request) { r.Count = 0 }, codes.InvalidArgument, "count"},
		"too many":          {func(r *request) { r.Count = 41 }, codes.InvalidArgument, "count"},
		"past midnight":     {func(r *request) { r.Count = 16 }, codes.InvalidArgument, "count"},
		"too short":         {func(r *request) { r.Minutes = 4 }, codes.InvalidArgument, "minutes"},
		"a long pause":      {func(r *request) { r.Pause = 121 }, codes.InvalidArgument, "pause"},
		"no such room":      {func(r *request) { r.RoomId = key() }, codes.InvalidArgument, "room_id"},
		"no room":           {func(r *request) { r.RoomId = "x" }, codes.InvalidArgument, "room_id"},
		"a long message":    {func(r *request) { r.Message = strings.Repeat("a", 501) }, codes.InvalidArgument, "message"},
		"for somebody else": {func(r *request) { r.TeacherId = s.user(petra) }, codes.PermissionDenied, "teacher_id"},
	} {
		req := afternoon(s.klasse("3./4. Klasse"))
		x.change(req)
		_, err := s.conferences.PublishConferences(s.as(lukas), req)
		s.want(name, err, x.code, x.want)
	}
	// 15 slots of 30 minutes from 16:00 end at 23:30; the coachees are an audience too.
	leo := s.student("Leo", "Keller")
	req := afternoon(&commv1.Audience{Kind: coaches})
	req.Count = 15
	x := s.offer(lukas, req)
	_, err := s.conferences.PublishConferences(s.as(lukas), afternoon(s.klasse("3./4. Klasse")))
	s.want("at the same time", err, codes.FailedPrecondition, "overlap")
	_, err = s.conferences.BookConference(s.as(mirjam), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: x.Slots[0].SlotId, StudentId: leo, Note: strings.Repeat("a", 201)})
	s.want("a long note", err, codes.InvalidArgument, "note")
	_, err = s.book(mirjam, x.Slots[0].SlotId, s.student("Mael", "Wyss"), false)
	s.want("another family's child", err, codes.PermissionDenied, "student")
	_, err = s.book(mirjam, "x", leo, false)
	s.want("no slot", err, codes.NotFound, "slot")
	other := s.offer(petra, afternoon(s.klasse("OS 7/8")))
	_, err = s.book(mirjam, other.Slots[0].SlotId, leo, false)
	s.want("a series that is not for Leo", err, codes.PermissionDenied, "student")
	// Full: there is no next one to suggest.
	one, two := afternoon(s.klasse("OS 7/8")), afternoon(s.klasse("3./4. Klasse"))
	one.Day, one.Count, two.Day, two.Count = day(2026, 10, 9), 1, day(2026, 10, 9), 1
	y, z := s.offer(petra, one), s.offer(lukas, two)
	if _, err := s.book(mirjam, z.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if out, err := s.book(mirjam, y.Slots[0].SlotId, s.norah(), false); err != nil || out.Warning != overlap || out.Next != nil {
		t.Errorf("%v %v", out, err)
	}
}
