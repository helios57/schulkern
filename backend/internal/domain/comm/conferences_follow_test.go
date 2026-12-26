package comm_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func (s *site) moveTo(email, booking, slot string, anyway bool) (*commv1.MoveConferenceResponse, error) {
	return s.conferences.MoveConference(s.as(email), &commv1.MoveConferenceRequest{IdempotencyKey: key(), BookingId: booking, SlotId: slot, AcceptOverlap: anyway})
}

// morning goes to the next look of the jobs.
func (s *site) morning(m time.Month, d int) {
	s.t.Helper()
	s.clock.Set(time.Date(2026, m, d, 5, 0, 0, 0, clock.Zurich))
	s.run()
}

// infoOnly leaves a guardian the information alone.
func (s *site) infoOnly(email, student string) {
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false, info_only = true
		WHERE student_id = $2::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, s.user(email), student)
}

// UJ-04.S51: a guardian moves her conference in one step; the new slot is hers before the old one is free, and whoever was faster keeps it.
func TestConferences_move(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	other := s.offer(petra, afternoon(s.klasse("OS 7/8")))
	mine, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	id := mine.Booking.BookingId
	if _, err := s.book(reto, x.Slots[1].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	_, err = s.moveTo(mirjam, id, x.Slots[1].SlotId, false)
	s.want("a taken slot", err, codes.AlreadyExists, "taken")
	s.eq("she keeps hers", s.mine(mirjam), "Leo bei Lukas Meier 16:00-16:30")
	_, err = s.moveTo(reto, id, x.Slots[2].SlotId, false)
	s.want("another family's", err, codes.PermissionDenied, "booking")
	_, err = s.moveTo(mirjam, id, other.Slots[2].SlotId, false)
	s.want("another series", err, codes.InvalidArgument, "slot_id")
	_, err = s.moveTo(mirjam, id, "x", false)
	s.want("no slot", err, codes.NotFound, "slot")
	_, err = s.moveTo(mirjam, "x", x.Slots[2].SlotId, false)
	s.want("no booking", err, codes.PermissionDenied, "booking")

	// Her other child has a conference at 17:00: the move warns as a booking does.
	if _, err := s.book(mirjam, other.Slots[2].SlotId, s.norah(), false); err != nil {
		t.Fatal(err)
	}
	out, err := s.moveTo(mirjam, id, x.Slots[2].SlotId, false)
	if err != nil || out.Warning != overlap || out.Other.GetTeacherName() != "Petra Lang" || out.Next.GetStartsAt() != "17:30" || out.Booking != nil {
		t.Fatalf("the overlap: %v %v", out, err)
	}
	if out, err = s.moveTo(mirjam, id, x.Slots[2].SlotId, true); err != nil || out.Booking.StartsAt != "17:00" {
		t.Fatalf("moved: %v %v", out, err)
	}
	s.last(lukas, "Gespräch zu Leo mit Lukas Meier: neu am 07.10.2026, 17:00 statt am 07.10.2026, 16:00.")
	s.eq("Lukas's list", s.kept(lukas), "16:00 - | 16:30 Mael Wyss (Reto Wyss) | 17:00 Leo Keller (Mirjam Keller) | 17:30 - | 18:00 - | 18:30 -")
	if err := s.off(mirjam, id, ""); err != nil {
		t.Fatal(err)
	}
	_, err = s.moveTo(mirjam, id, x.Slots[3].SlotId, false)
	s.want("a cancelled one", err, codes.FailedPrecondition, "cancelled")
	// The slot has begun, or the teacher took the new one back.
	again, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.remove(lukas, x.Slots[5].SlotId); err != nil {
		t.Fatal(err)
	}
	_, err = s.moveTo(mirjam, again.Booking.BookingId, x.Slots[5].SlotId, false)
	s.want("a removed one", err, codes.FailedPrecondition, "removed")
	s.clock.Set(time.Date(2026, 10, 7, 16, 0, 0, 0, clock.Zurich))
	_, err = s.moveTo(mirjam, again.Booking.BookingId, x.Slots[4].SlotId, false)
	s.want("hers has begun", err, codes.FailedPrecondition, "begun")
}

// Joining checks the time as booking does.
func TestConferences_joiningOverlaps(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.link(sandra, leo)
	req := afternoon(s.klasse("3./4. Klasse"))
	req.SeparateParents = false
	x := s.offer(lukas, req)
	basis := afternoon(groupOf(s.student("Ben", "Aeschlimann"), leo))
	basis.TeacherId = s.user(hofer)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, leo, s.user(hofer))
	y := s.offer(andrea, basis)
	his, err := s.book(reto, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(sandra, y.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	join := func(anyway bool) (*commv1.JoinConferenceResponse, error) {
		return s.conferences.JoinConference(s.as(sandra), &commv1.JoinConferenceRequest{IdempotencyKey: key(), BookingId: his.Booking.BookingId, AcceptOverlap: anyway})
	}
	out, err := join(false)
	if err != nil || out.Warning != overlap || out.Other.GetTeacherName() != "Miriam Hofer" || out.Booking != nil {
		t.Fatalf("%v %v", out, err)
	}
	if out, err = join(true); err != nil || out.Warning != noWarning || len(out.Booking.WithNames) != 1 {
		t.Fatalf("%v %v", out, err)
	}
}

// A guardian whose right ends reads nothing of the conference from that moment on; in the morning she is taken off it, and the others
// read that one parent does not come any more.
func TestConferences_aRightEnds(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller")
	req := afternoon(s.klasse("3./4. Klasse"))
	req.SeparateParents = false
	x := s.offer(lukas, req)
	his, err := s.book(reto, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.join(sandra, his.Booking.BookingId); err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(mirjam, x.Slots[1].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	s.infoOnly(reto, mael)
	s.infoOnly(mirjam, leo)
	s.eq("Reto reads nothing", s.mine(reto), "")
	s.eq("Sandra comes alone", s.mine(sandra), "Mael bei Lukas Meier 16:00-16:30")
	s.eq("the teacher's list", s.kept(lukas), "16:00 Mael Wyss (Sandra Wyss) | 16:30 Leo Keller () | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
	s.want("he cancels it", s.off(reto, his.Booking.BookingId, ""), codes.PermissionDenied, "booking")
	before := s.told(reto)
	s.morning(9, 22)
	const less = "Gespräch zu Mael am 07.10.2026, 16:00: Ein Elternteil kommt nicht mehr, das Gespräch bleibt."
	s.last(sandra, less)
	if got := s.told(lukas); !slices.Contains(got, less) || !slices.Contains(got, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:30: abgesagt.") {
		t.Errorf("Lukas was told %v", got)
	}
	if after := s.told(reto); len(after) > len(before) {
		t.Errorf("Reto was told %v", after[len(before):])
	}
	s.eq("the slot is free", s.kept(lukas), "16:00 Mael Wyss (Sandra Wyss) | 16:30 - | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
	s.morning(9, 23)
	if n := len(s.told(sandra)); n != 2 {
		t.Errorf("the next morning tells again: %d notices", n)
	}
}

// REQ-CUST-COMM-006: who joins the class later can book, who leaves frees the slot; a teacher who left has no slots any more.
func TestConferences_followTheClass(t *testing.T) {
	s := newSite(t)
	leo, ben := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann")
	const father = "marco.aeschlimann@example.ch"
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	if _, err := s.book(mirjam, x.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, ben, s.class("3./4. Klasse"))
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, leo, s.class("Basisstufe"))
	s.morning(9, 22)
	s.wantTold(father, "Elterngespräche mit Lukas Meier am 07.10.2026: Die Termine sind aufgeschaltet.")
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:00: abgesagt.")
	if n := len(s.family(mirjam).Conferences); n != 0 {
		t.Errorf("Mirjam sees %d series", n)
	}
	_, err := s.book(mirjam, x.Slots[1].SlotId, leo, false)
	s.want("Leo's family books", err, codes.PermissionDenied, "student")
	booked, err := s.book(father, x.Slots[0].SlotId, ben, false)
	if err != nil {
		t.Fatal(err)
	}
	// Lukas leaves the school: nobody books with him any more, and in the morning his slots are gone.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(lukas))
	if n := len(s.family(father).Conferences); n != 0 {
		t.Errorf("%d series of a teacher who left", n)
	}
	_, err = s.moveTo(father, booked.Booking.BookingId, x.Slots[1].SlotId, false)
	s.want("with a teacher who left", err, codes.FailedPrecondition, "teacher_gone")
	s.morning(9, 23)
	s.last(father, "Gespräch zu Ben mit Lukas Meier am 07.10.2026, 16:00: abgesagt.")
	if n := get[int](s, `SELECT count(*)::int FROM conference_slots WHERE NOT removed`); n != 0 {
		t.Errorf("%d slots are left", n)
	}
	s.morning(9, 24)
	if err := comm.FollowSeriesJob(s.pool, s.clock, []byte{0xff}); err != nil {
		t.Errorf("a payload that cannot be read ends the job: %v", err)
	}
	s.pool.Close()
	if err := comm.FollowSeriesJob(s.pool, s.clock, comm.StringPayload(x.SeriesId)); err == nil {
		t.Error("without a database the look runs again")
	}
}

// REQ-CUST-COMM-006: a subject teacher without a class offers slots to the participants of her offerings, the office for her.
func TestConferences_ofASubjectTeacher(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	const daniel = "daniel.ryser@example.ch"
	holz, chor := key(), key()
	s.groups = map[string][]people.TaughtGroup{s.user(daniel): {{ID: holz, Name: "Holzwerkstatt II, E1", Students: []string{leo, mael}}, {ID: chor, Name: "Chor, E1", Students: []string{ben, leo}}}}
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.user(daniel))
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, s.user(daniel), s.user(petra))
	form := func(email, teacher string) *commv1.GetConferenceFormResponse {
		t.Helper()
		out, err := s.conferences.GetConferenceForm(s.as(email), &commv1.GetConferenceFormRequest{TeacherId: teacher})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	f := form(daniel, "")
	if len(f.Offerings) != 2 || f.Offerings[0].Name != "Holzwerkstatt II, E1" || !slices.Equal(f.Kinds, []commv1.AudienceKind{inGroup, offering}) || len(f.Students) != 3 {
		t.Fatalf("his form: %v", f)
	}
	if got := form(lukas, "").Kinds; slices.Contains(got, offering) {
		t.Errorf("Lukas teaches none: %v", got)
	}
	req := afternoon(&commv1.Audience{Kind: offering, Ids: []string{holz, chor}})
	_, err := s.conferences.PublishConferences(s.as(lukas), req)
	s.want("an offering of somebody else", err, codes.PermissionDenied, "audience")
	req.TeacherId = s.user(daniel)
	x := s.offer(andrea, req)
	if x.AudienceName != "Holzwerkstatt II, E1, Chor, E1" || len(x.Students) != 3 {
		t.Errorf("the series: %v", x)
	}
	if _, err := s.book(mirjam, x.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	// Mael leaves the offering; when the epoch is over nobody is a participant, and the slots stay with whom they have.
	s.groups[s.user(daniel)][0].Students = []string{leo}
	s.morning(9, 22)
	if got := s.family(sandra).Conferences; len(got) != 0 {
		t.Errorf("Mael's family still books: %v", got)
	}
	s.groups = nil
	s.morning(9, 23)
	if got := s.family(mirjam); len(got.Bookings) != 1 || len(got.Conferences) != 1 {
		t.Errorf("after the epoch: %v", got)
	}
}

// UJ-04.S50: the teacher is ill, and the office cancels her day in one step with one message; other days and what has begun stay.
func TestConferences_aDayIsCancelled(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	later := afternoon(s.klasse("3./4. Klasse"))
	later.Day = day(2026, 10, 8)
	s.offer(lukas, later)
	for i, b := range []struct{ who, student string }{{mirjam, leo}, {reto, mael}} {
		if _, err := s.book(b.who, x.Slots[i+1].SlotId, b.student, false); err != nil {
			t.Fatal(err)
		}
	}
	cancel := func(email string, change func(r *commv1.CancelConferenceDayRequest)) (int32, error) {
		req := &commv1.CancelConferenceDayRequest{IdempotencyKey: key(), TeacherId: s.user(lukas), Day: day(2026, 10, 7), Message: "Lukas Meier ist krank."}
		if change != nil {
			change(req)
		}
		out, err := s.conferences.CancelConferenceDay(s.as(email), req)
		return out.GetCancelled(), err
	}
	_, err := cancel(petra, nil)
	s.want("another teacher", err, codes.PermissionDenied, "teacher_id")
	_, err = cancel(petra, func(r *commv1.CancelConferenceDayRequest) { r.TeacherId = "" })
	s.want("a teacher without slots", err, codes.FailedPrecondition, "no_slots")
	_, err = cancel(andrea, func(r *commv1.CancelConferenceDayRequest) { r.TeacherId = "x" })
	s.want("no teacher", err, codes.InvalidArgument, "teacher_id")
	_, err = cancel(andrea, func(r *commv1.CancelConferenceDayRequest) { r.Day = nil })
	s.want("no day", err, codes.InvalidArgument, "day")
	_, err = cancel(andrea, func(r *commv1.CancelConferenceDayRequest) { r.Message = strings.Repeat("a", 501) })
	s.want("a long message", err, codes.InvalidArgument, "message")
	s.clock.Set(time.Date(2026, 10, 7, 16, 10, 0, 0, clock.Zurich))
	n, err := cancel(andrea, nil)
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:30: abgesagt. [Lukas Meier ist krank.]")
	s.last(reto, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 17:00: abgesagt. [Lukas Meier ist krank.]")
	s.eq("what is left", s.kept(lukas), "16:00 - | 16:00 - | 16:30 - | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
	if c := s.family(mirjam).Conferences[0]; c.Cancelled.GetByName() != "Andrea Brunner" {
		t.Errorf("her page: %v", c)
	}
}

// Whoever has two roles keeps the slots of the view she chose; a cancellation is answered by the next booking, also one given up again;
// and the staff are asked before they enter a family that has a conference already.
func TestConferences_viewsAndWarnings(t *testing.T) {
	s := newSite(t)
	s.apart()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	s.exec(`UPDATE users SET roles = roles | 4 WHERE user_id = $1::uuid`, s.user(andrea))
	count := func(view corev1.Role) int {
		t.Helper()
		out, err := s.conferences.ListTeacherConferences(s.as(andrea), &commv1.ListTeacherConferencesRequest{View: view})
		if err != nil {
			t.Fatal(err)
		}
		return len(out.Conferences)
	}
	if count(corev1.Role_ROLE_SECRETARY) != 1 || count(corev1.Role_ROLE_TEACHER) != 0 {
		t.Error("the slots follow the view")
	}
	f, err := s.conferences.GetConferenceForm(s.as(andrea), &commv1.GetConferenceFormRequest{View: corev1.Role_ROLE_TEACHER})
	if err != nil || len(f.Teachers) != 0 {
		t.Errorf("the form of a teacher: %v %v", f, err)
	}

	banner := func() bool { t.Helper(); return s.family(mirjam).Conferences[0].Cancelled != nil }
	one, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Minute)
	if err := s.off(lukas, one.Booking.BookingId, ""); err != nil || !banner() {
		t.Fatalf("no banner: %v", err)
	}
	s.clock.Advance(time.Minute)
	two, err := s.book(mirjam, x.Slots[1].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.off(mirjam, two.Booking.BookingId, ""); err != nil || banner() {
		t.Errorf("the old banner is back: %v", err)
	}

	enter := func(slot string, anyway bool, guardians ...string) (*commv1.EnterConferenceResponse, error) {
		return s.conferences.EnterConference(s.as(lukas), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: mael, Guardians: guardians, AcceptOverlap: anyway})
	}
	if out, err := enter(x.Slots[2].SlotId, false, s.user(reto)); err != nil || out.Warning != noWarning {
		t.Fatalf("%v %v", out, err)
	}
	if out, err := enter(x.Slots[3].SlotId, false, s.user(sandra)); err != nil || out.Warning != childBooked {
		t.Errorf("a second one for the child: %v %v", out, err)
	}
	y := s.offer(petra, func() *commv1.PublishConferencesRequest {
		s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, mael, s.user(petra))
		return afternoon(groupOf(mael))
	}())
	out, err := s.conferences.EnterConference(s.as(petra), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: y.Slots[2].SlotId, StudentId: mael, Guardians: []string{s.user(reto), s.user(sandra)}})
	if err != nil || out.Warning != overlap || !slices.Equal(out.Names, []string{"Reto Wyss"}) {
		t.Errorf("Reto has another one at 17:00: %v %v", out, err)
	}
	// Two households: the form ticks nobody in advance; one guardian alone is ticked.
	list, _ := s.conferences.ListTeacherConferences(s.as(lukas), &commv1.ListTeacherConferencesRequest{})
	for _, k := range list.Conferences[0].Students {
		if want := len(k.Guardians) < 2; (k.StudentId == mael || k.StudentId == leo) && k.Together != want {
			t.Errorf("%s: together %v", k.Name, k.Together)
		}
	}
}

// Without household records nobody assumes a couple: each books a slot, and neither learns of the other, whatever the hour.
func TestConferences_withoutRecords(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	his, err := s.book(reto, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.family(sandra).Conferences[0].Separate {
		t.Error("Sandra reads that each of them may book")
	}
	s.want("she learns of his", s.join(sandra, his.Booking.BookingId), codes.PermissionDenied, "booking")
	if out, err := s.book(sandra, x.Slots[1].SlotId, mael, false); err != nil || out.Warning != noWarning {
		t.Fatalf("%v %v", out, err)
	}
	s.eq("hers", s.mine(sandra), "Mael bei Lukas Meier 16:30-17:00")
	// The teacher puts them together knowingly: then both read who comes.
	if err := s.off(reto, his.Booking.BookingId, ""); err != nil {
		t.Fatal(err)
	}
	if out, err := s.conferences.EnterConference(s.as(lukas), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: x.Slots[4].SlotId, StudentId: mael,
		Guardians: []string{s.user(reto), s.user(sandra)}, AcceptOverlap: true}); err != nil || out.Warning != noWarning {
		t.Fatalf("%v %v", out, err)
	}
	s.eq("together", s.mine(reto), "Mael bei Lukas Meier 18:00-18:30 mit Sandra Wyss")
}

// The office takes a photo down, also somebody of it whose own child is on the photo: the task opens in the office's view.
func TestRenderers_aTakedownIsTheOfficesTask(t *testing.T) {
	if got := comm.Renderers()[comm.KindTakedown].View; got != authz.Office {
		t.Errorf("view %v", got)
	}
}

// A notice about a child leads her guardian to the page of the family, also one who is a teacher at the school; the teacher whose
// conference it is goes to her own list.
func TestRenderers_aGuardianGoesToTheFamilysConferences(t *testing.T) {
	for kind, r := range comm.Renderers() {
		if !strings.HasPrefix(kind, "comm.conference") {
			continue
		}
		pages := map[bool]string{true: comm.ConferencesPath + "/children", false: comm.ConferencesPath}
		if slices.Contains([]string{comm.KindConferenceOther, comm.KindConferenceNone, comm.KindConferenceRound, comm.KindConferenceUnplaced, comm.KindConferenceUnstaffed}, kind) {
			// What only the school reads leads to the round.
			pages = map[bool]string{false: comm.ConferencesPath + "/rounds/"}
		}
		for keeps, want := range pages {
			v := notify.View{Kind: kind, Params: notify.Params{Before: "2026-10-07T16:00", After: "2026-10-07T16:30", Subject: "Lukas Meier"},
				Student: &notify.Student{FirstName: "Leo", Keeps: keeps}}
			if got := r.Render(i18n.DeCH, v).Link; got != want {
				t.Errorf("%s, keeps %v: %q, want %q", kind, keeps, got, want)
			}
		}
	}
}
