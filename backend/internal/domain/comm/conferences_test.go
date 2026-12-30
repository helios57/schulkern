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

// appointment is one of 30 minutes on Wednesday 7 October 2026 for a child.
func appointment(student, at string) *commv1.OfferConferenceRequest {
	return &commv1.OfferConferenceRequest{IdempotencyKey: key(), StudentId: student, Day: day(2026, 10, 7), StartsAt: at, Minutes: 30}
}

func (s *site) klasse(name string) *commv1.Audience {
	return &commv1.Audience{Kind: classes, Ids: []string{s.class(name)}}
}

func (s *site) offer(email string, req *commv1.OfferConferenceRequest) *commv1.TeacherConference {
	s.t.Helper()
	out, err := s.conferences.OfferConference(s.as(email), req)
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

// kept is the list of a teacher as "16:00 Leo Keller (Mirjam Keller) | 16:30 Mael Wyss -".
func (s *site) kept(email string) string {
	s.t.Helper()
	out, err := s.conferences.ListTeacherConferences(s.as(email), &commv1.ListTeacherConferencesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	var rows []string
	for _, c := range out.Conferences {
		row := c.Slot.StartsAt + " " + c.Student.Name + " -"
		if c.Slot.BookingId != "" {
			row = fmt.Sprintf("%s %s (%s)", c.Slot.StartsAt, c.Student.Name, strings.Join(c.Slot.GuardianNames, "+"))
		}
		rows = append(rows, row)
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

// UJ-04.S3: the siblings' conferences at the same time warn; booking anyway is allowed.
func TestConferences_siblings(t *testing.T) {
	s := newSite(t)
	leo, norah := s.student("Leo", "Keller"), s.norah()
	req := appointment(leo, "16:00")
	req.Message = "Bitte melden Sie sich bis Freitag."
	a, b := s.offer(lukas, req), s.offer(petra, appointment(norah, "16:00"))
	s.wantTold(mirjam, "Terminvorschlag für ein Gespräch zu Leo mit Lukas Meier: 07.10.2026, 16:00. [Bitte melden Sie sich bis Freitag.]",
		"Terminvorschlag für ein Gespräch zu Norah mit Petra Lang: 07.10.2026, 16:00.")
	s.wantTold(lukas)

	out, err := s.conferences.BookConference(s.as(mirjam), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: a.Slot.SlotId, StudentId: leo, Note: " Lesen  zu Hause "})
	if err != nil || out.Warning != noWarning || out.Booking.StartsAt != "16:00" || out.Booking.StudentName != "Leo" {
		t.Fatalf("Leo's: %v %v", out, err)
	}
	s.wantTold(lukas, "Gespräch zu Leo am 07.10.2026, 16:00: gebucht.")
	if got, _ := s.conferences.ListTeacherConferences(s.as(lukas), &commv1.ListTeacherConferencesRequest{}); got.Conferences[0].Slot.Note != "Lesen zu Hause" {
		t.Errorf("the note: %v", got.Conferences[0].Slot)
	}

	// The second one overlaps: nothing is stored, and the same key books it anyway.
	again := &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: b.Slot.SlotId, StudentId: norah}
	out, err = s.conferences.BookConference(s.as(mirjam), again)
	if err != nil || out.Warning != overlap || out.Other.GetStudentName() != "Leo" || out.Next != nil || out.Booking != nil {
		t.Fatalf("the overlap: %v %v", out, err)
	}
	s.eq("nothing is stored", s.mine(mirjam), "Leo bei Lukas Meier 16:00-16:30")
	again.AcceptOverlap = true
	if out, err = s.conferences.BookConference(s.as(mirjam), again); err != nil || out.Warning != noWarning {
		t.Fatalf("anyway: %v %v", out, err)
	}
	// Her own cancellation never takes the appointment away.
	if err := s.off(mirjam, out.Booking.BookingId, ""); err != nil {
		t.Fatal(err)
	}
	if list := s.family(mirjam); len(list.Bookings) != 1 || len(list.Conferences) != 2 || !list.Conferences[0].Booked || list.Conferences[1].Booked || !list.Conferences[1].Slots[0].Free {
		t.Errorf("her page: %v", list)
	}
	_, err = s.book(mirjam, a.Slot.SlotId, leo, false)
	s.want("a second one for Leo", err, codes.FailedPrecondition, "booked")
}

// UJ-04.S10: an appointment is for one household; the other parent sees that it is taken, not by whom, and gets one of her own.
func TestConferences_separatedParents(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	s.graf(mael)
	x := s.offer(lukas, appointment(mael, "17:00"))
	his, err := s.book(reto, x.Slot.SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	seen := s.family(sandra)
	if len(seen.Bookings) != 0 || len(seen.Conferences) != 1 || seen.Conferences[0].Booked || !seen.Conferences[0].Separate || seen.Conferences[0].Slots[0].Free || seen.Conferences[0].Theirs != nil {
		t.Errorf("Sandra sees: %v", seen)
	}
	_, err = s.book(sandra, x.Slot.SlotId, mael, false)
	s.want("his appointment", err, codes.AlreadyExists, "taken")
	y := s.offer(lukas, appointment(mael, "18:00"))
	if out, err := s.book(sandra, y.Slot.SlotId, mael, false); err != nil || out.Warning != noWarning {
		t.Fatalf("Sandra's own: %v %v", out, err)
	}
	s.eq("Lukas's list", s.kept(lukas), "17:00 Mael Wyss (Reto Wyss) | 18:00 Mael Wyss (Sandra Wyss)")
	s.want("she joins what she may not know", s.join(sandra, his.Booking.BookingId), codes.PermissionDenied, "booking")

	// The information-only father has nothing here, while the others were told.
	s.wantTold(daniel)
	if d := s.family(daniel); len(d.Conferences)+len(d.Bookings) != 0 {
		t.Errorf("Daniel sees %v", d)
	}
	_, err = s.book(daniel, x.Slot.SlotId, mael, false)
	s.want("Daniel books", err, codes.PermissionDenied, "student")
	s.want("Daniel joins", s.join(daniel, his.Booking.BookingId), codes.PermissionDenied, "booking")
}

// UJ-04.E9: in a round where both parents come together one signs off and the conference stays; she joins again; the last one frees it.
func TestConferences_together(t *testing.T) {
	s := newSite(t)
	s.opened()
	mael := s.student("Mael", "Wyss")
	booked, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, false)
	if err != nil {
		t.Fatal(err)
	}
	id := booked.Booking.BookingId
	if err := s.off(reto, id, ""); err != nil {
		t.Fatal(err)
	}
	s.last(sandra, "Gespräch zu Mael am 04.11.2026, 08:00: Ein Elternteil kommt nicht mehr, das Gespräch bleibt.")
	s.want("he has none any more", s.off(reto, id, ""), codes.PermissionDenied, "booking")
	if c := s.offers(reto, "Mael"); c.Theirs.GetBookingId() != id || c.Theirs.StartsAt != "08:00" || c.Booked {
		t.Errorf("what he reads: %v", c)
	}
	out, err := s.book(reto, s.slotAt(reto, "Mael", "08:25"), mael, false)
	if err != nil || out.Warning != childBooked || out.Other.GetStartsAt() != "08:00" || !slices.Equal(out.Other.WithNames, []string{"Sandra Wyss"}) || out.Booking != nil {
		t.Fatalf("the child has one: %v %v", out, err)
	}
	if err := s.join(reto, id); err != nil {
		t.Fatal(err)
	}
	if c := s.offers(reto, "Mael"); !c.Booked || c.Theirs != nil {
		t.Errorf("after joining: %v", c)
	}
	s.want("he joins twice", s.join(reto, id), codes.FailedPrecondition, "booked")
	s.want("another family joins", s.join(mirjam, id), codes.PermissionDenied, "booking")
	s.want("nobody's booking", s.join(mirjam, key()), codes.PermissionDenied, "booking")
	s.want("no booking", s.join(mirjam, "x"), codes.PermissionDenied, "booking")
	const both = "Gespräch zu Mael am 04.11.2026, 08:00: Der andere Elternteil kommt auch."
	s.last(sandra, both)
	s.last(lukas, both)
	for _, email := range []string{reto, sandra} {
		if err := s.off(email, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	s.last(lukas, "Gespräch zu Mael mit Lukas Meier am 04.11.2026, 08:00: abgesagt.")
	s.want("it is cancelled", s.off(sandra, id, ""), codes.FailedPrecondition, "cancelled")
	s.want("he joins a cancelled one", s.join(reto, id), codes.FailedPrecondition, "cancelled")
	if c := s.offers(sandra, "Mael"); c.Slots[0].StartsAt != "08:00" || c.Cancelled != nil {
		t.Errorf("the slot is free again, and she cancelled it herself: %v", c)
	}
}

// couple gives Reto and Sandra one household record.
func (s *site) couple() {
	s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('3000', 'Bern', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = ANY($1::uuid[])`, []string{s.user(reto), s.user(sandra)})
}

// Guardians with one household record come to one appointment: whoever is second joins.
func TestConferences_oneHousehold(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.couple()
	x := s.offer(lukas, appointment(mael, "16:00"))
	if _, err := s.book(reto, x.Slot.SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	c := s.family(sandra).Conferences[0]
	if c.Separate || c.Theirs == nil {
		t.Errorf("what she reads: %v", c)
	}
	out, err := s.book(sandra, x.Slot.SlotId, mael, false)
	if err != nil || out.Warning != childBooked {
		t.Fatalf("%v %v", out, err)
	}
	if err := s.join(sandra, out.Other.BookingId); err != nil {
		t.Fatal(err)
	}
	s.eq("one conference", s.kept(lukas), "16:00 Mael Wyss (Reto Wyss+Sandra Wyss)")
	s.eq("Sandra's own", s.mine(sandra), "Mael bei Lukas Meier 16:00-16:30 mit Reto Wyss")
}

// UJ-04.E1: two separated parents take the one appointment at once, one wins.
func TestConferences_race(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, appointment(mael, "16:00"))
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
	errs := atOnce(booking(sandra, x.Slot.SlotId, mael), booking(reto, x.Slot.SlotId, mael))
	slices.SortFunc(errs, func(a, b error) int { return int(status.Code(a)) - int(status.Code(b)) })
	if errs[0] != nil {
		t.Fatal(errs)
	}
	s.want("the slower one", errs[1], codes.AlreadyExists, "taken")

	// The teacher takes an appointment back while the family books it: one of the two goes through.
	y := s.offer(lukas, appointment(leo, "17:00"))
	errs = atOnce(booking(mirjam, y.Slot.SlotId, leo), func() error { return s.remove(lukas, y.Slot.SlotId) })
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("both or none went through: %v", errs)
	}
}

// UJ-04.S42: the teacher cancels with a message and takes the appointment back; the family is told and gets a new one.
func TestConferences_theTeacherCancels(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	req := appointment(leo, "16:00")
	req.RoomId = get[string](s, `SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`)
	x := s.offer(lukas, req)
	if x.RoomName == "" || x.TeacherName != "Lukas Meier" || x.Slot.EndsAt != "16:30" || x.Student.Name != "Leo Keller" || len(x.Student.Guardians) != 1 || !x.Student.Together {
		t.Errorf("the appointment: %v", x)
	}
	out, err := s.book(mirjam, x.Slot.SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	id := out.Booking.BookingId
	s.want("another teacher", s.off(hofer, id, ""), codes.PermissionDenied, "booking")
	s.want("another family", s.off(reto, id, ""), codes.PermissionDenied, "booking")
	s.want("nothing", s.off(lukas, "x", ""), codes.PermissionDenied, "booking")
	s.want("a long message", s.off(lukas, id, strings.Repeat("a", 501)), codes.InvalidArgument, "message")
	s.want("a booked one is not taken back", s.remove(lukas, x.Slot.SlotId), codes.FailedPrecondition, "booked")
	if err := s.off(lukas, id, "Ich bin an einer Weiterbildung."); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:00: abgesagt. [Ich bin an einer Weiterbildung.]")
	c := s.family(mirjam).Conferences[0]
	if c.Cancelled.GetByName() != "Lukas Meier" || c.Cancelled.GetStartsAt() != "16:00" || c.Cancelled.GetMessage() != "Ich bin an einer Weiterbildung." || len(c.Slots) != 0 || c.Booked {
		t.Errorf("her page: %v", c)
	}
	_, err = s.book(mirjam, x.Slot.SlotId, leo, false)
	s.want("the removed one", err, codes.FailedPrecondition, "removed")
	s.eq("it is off his list", s.kept(lukas), "")
	// The freed time can be offered again, and a new appointment answers the cancellation.
	s.clock.Advance(time.Minute)
	y := s.offer(lukas, appointment(leo, "16:00"))
	if _, err := s.book(mirjam, y.Slot.SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if list := s.family(mirjam).Conferences; len(list) != 1 || list[0].Cancelled != nil || !list[0].Booked {
		t.Errorf("with a new one the message goes: %v", list)
	}
	z := s.offer(lukas, appointment(leo, "17:00"))
	s.want("another teacher removes", s.remove(hofer, z.Slot.SlotId), codes.PermissionDenied, "slot")
	s.want("no slot", s.remove(lukas, "x"), codes.NotFound, "slot")
	s.want("nobody's slot", s.remove(lukas, key()), codes.NotFound, "slot")
	if err := s.remove(andrea, z.Slot.SlotId); err != nil {
		t.Fatal(err)
	}
	s.eq("Lukas's list", s.kept(lukas), "16:00 Leo Keller (Mirjam Keller)")
}

// UJ-04.S50: the office offers an appointment for a teacher; it and the teacher enter the family.
func TestConferences_theOffice(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	form := func(email, teacher string) (*commv1.GetConferenceFormResponse, error) {
		return s.conferences.GetConferenceForm(s.as(email), &commv1.GetConferenceFormRequest{TeacherId: teacher})
	}
	f, err := form(andrea, "")
	if err != nil || len(f.Teachers) == 0 || len(f.Students) != 0 || len(f.Rooms) == 0 {
		t.Fatalf("the office chooses first: %v %v", f, err)
	}
	if f, err = form(andrea, s.user(lukas)); err != nil || !slices.ContainsFunc(f.Students, func(x *commv1.AudienceStudent) bool { return x.Id == mael }) {
		t.Fatalf("the children of Lukas: %v %v", f, err)
	}
	if f, err = form(lukas, ""); err != nil || len(f.Teachers) != 0 || slices.ContainsFunc(f.Students, func(x *commv1.AudienceStudent) bool { return x.Id == s.student("Ben", "Aeschlimann") }) {
		t.Fatalf("his own: %v %v", f, err)
	}
	_, err = form(lukas, s.user(petra))
	s.want("a teacher for another one", err, codes.PermissionDenied, "teacher_id")
	for _, id := range []string{"x", key(), s.user(mirjam)} {
		_, err = form(andrea, id)
		s.want("no teacher", err, codes.InvalidArgument, "teacher_id")
	}

	offer := func(at string) *commv1.TeacherConference {
		req := appointment(mael, at)
		req.TeacherId = s.user(lukas)
		return s.offer(andrea, req)
	}
	x, y, z := offer("16:00"), offer("16:30"), offer("17:00")
	s.last(lukas, "Terminvorschlag für ein Gespräch zu Mael mit Lukas Meier: 07.10.2026, 17:00.")
	if len(x.Student.Guardians) != 2 || x.Student.Together {
		t.Errorf("the appointment: %v", x)
	}
	if err := s.enter(lukas, x.Slot.SlotId, mael, s.user(sandra)); err != nil {
		t.Fatal(err)
	}
	if err := s.enter(andrea, y.Slot.SlotId, mael, s.user(sandra), s.user(reto), s.user(reto)); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{reto, lukas, sandra} {
		s.last(who, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 16:30: für dich eingetragen. [Wie besprochen.]")
	}
	s.want("a taken one", s.enter(lukas, x.Slot.SlotId, mael, s.user(reto)), codes.AlreadyExists, "taken")
	s.want("another teacher", s.enter(petra, z.Slot.SlotId, mael, s.user(reto)), codes.PermissionDenied, "slot")
	s.want("nobody", s.enter(lukas, z.Slot.SlotId, mael), codes.InvalidArgument, "guardians")
	s.want("a stranger", s.enter(lukas, z.Slot.SlotId, mael, s.user(mirjam)), codes.InvalidArgument, "guardians")
	s.want("another child", s.enter(lukas, z.Slot.SlotId, s.student("Leo", "Keller"), s.user(mirjam)), codes.InvalidArgument, "student_id")
	s.want("no slot", s.enter(lukas, key(), mael, s.user(reto)), codes.NotFound, "slot")
	_, err = s.conferences.EnterConference(s.as(lukas), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: z.Slot.SlotId, StudentId: mael, Message: strings.Repeat("a", 501)})
	s.want("a long message", err, codes.InvalidArgument, "message")
	s.eq("the office's list", s.kept(andrea), "16:00 Mael Wyss (Sandra Wyss) | 16:30 Mael Wyss (Reto Wyss+Sandra Wyss) | 17:00 Mael Wyss -")
	s.eq("another teacher's", s.kept(petra), "")
}

// An appointment that has begun takes nothing any more; after the day the pages are empty.
func TestConferences_begun(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x, y := s.offer(lukas, appointment(leo, "16:00")), s.offer(lukas, appointment(mael, "15:30"))
	out, err := s.book(mirjam, x.Slot.SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 10, 7, 16, 0, 0, 0, clock.Zurich))
	_, err = s.book(reto, y.Slot.SlotId, mael, false)
	s.want("it has begun", err, codes.FailedPrecondition, "begun")
	s.want("cancelling it", s.off(mirjam, out.Booking.BookingId, ""), codes.FailedPrecondition, "begun")
	s.want("joining it", s.join(mirjam, out.Booking.BookingId), codes.FailedPrecondition, "begun")
	s.want("entering it", s.enter(lukas, y.Slot.SlotId, mael, s.user(reto)), codes.FailedPrecondition, "begun")
	if list := s.family(mirjam); len(list.Conferences) != 0 || len(list.Bookings) != 1 || !list.Bookings[0].Begun {
		t.Errorf("at 16:00: %v", list)
	}
	s.clock.Set(time.Date(2026, 10, 8, 0, 0, 0, 0, clock.Zurich))
	if list := s.family(mirjam); len(list.Conferences)+len(list.Bookings) != 0 || s.kept(lukas) != "" {
		t.Errorf("the next day: %v", list)
	}
}

// What the form refuses, field by field.
func TestConferences_refused(t *testing.T) {
	s := newSite(t)
	leo, ben := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann")
	type request = commv1.OfferConferenceRequest
	for name, x := range map[string]struct {
		change func(r *request)
		code   codes.Code
		want   string
	}{
		"no child":          {func(r *request) { r.StudentId = "" }, codes.InvalidArgument, "student_id"},
		"not one of his":    {func(r *request) { r.StudentId = ben }, codes.PermissionDenied, "student_id"},
		"yesterday":         {func(r *request) { r.Day = day(2026, 9, 20) }, codes.InvalidArgument, "day"},
		"no day":            {func(r *request) { r.Day = nil }, codes.InvalidArgument, "day"},
		"already begun":     {func(r *request) { r.Day, r.StartsAt = day(2026, 9, 21), "10:12" }, codes.InvalidArgument, "starts_at"},
		"no time":           {func(r *request) { r.StartsAt = "16" }, codes.InvalidArgument, "starts_at"},
		"past midnight":     {func(r *request) { r.StartsAt = "23:30" }, codes.InvalidArgument, "minutes"},
		"too short":         {func(r *request) { r.Minutes = 4 }, codes.InvalidArgument, "minutes"},
		"too long":          {func(r *request) { r.Minutes = 241 }, codes.InvalidArgument, "minutes"},
		"no such room":      {func(r *request) { r.RoomId = key() }, codes.InvalidArgument, "room_id"},
		"no room":           {func(r *request) { r.RoomId = "x" }, codes.InvalidArgument, "room_id"},
		"no such round":     {func(r *request) { r.RoundId = key() }, codes.InvalidArgument, "round_id"},
		"no round":          {func(r *request) { r.RoundId = "x" }, codes.InvalidArgument, "round_id"},
		"a long message":    {func(r *request) { r.Message = strings.Repeat("a", 501) }, codes.InvalidArgument, "message"},
		"for somebody else": {func(r *request) { r.TeacherId = s.user(petra) }, codes.PermissionDenied, "teacher_id"},
	} {
		req := appointment(leo, "16:00")
		x.change(req)
		_, err := s.conferences.OfferConference(s.as(lukas), req)
		s.want(name, err, x.code, x.want)
	}
	// The office offers for a teacher only what she could.
	req := appointment(ben, "16:00")
	req.TeacherId = s.user(lukas)
	_, err := s.conferences.OfferConference(s.as(andrea), req)
	s.want("the office, a child of somebody else", err, codes.PermissionDenied, "student_id")
	x := s.offer(lukas, appointment(leo, "16:00"))
	_, err = s.conferences.OfferConference(s.as(lukas), appointment(s.student("Mael", "Wyss"), "16:15"))
	s.want("at the same time", err, codes.FailedPrecondition, "overlap")
	_, err = s.conferences.BookConference(s.as(mirjam), &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: x.Slot.SlotId, StudentId: leo, Note: strings.Repeat("a", 201)})
	s.want("a long note", err, codes.InvalidArgument, "note")
	_, err = s.book(mirjam, x.Slot.SlotId, s.student("Mael", "Wyss"), false)
	s.want("another family's child", err, codes.PermissionDenied, "student")
	_, err = s.book(mirjam, "x", leo, false)
	s.want("no slot", err, codes.NotFound, "slot")
	other := s.offer(petra, appointment(s.norah(), "16:00"))
	_, err = s.book(mirjam, other.Slot.SlotId, leo, false)
	s.want("an appointment that is not for Leo", err, codes.PermissionDenied, "student")
}
