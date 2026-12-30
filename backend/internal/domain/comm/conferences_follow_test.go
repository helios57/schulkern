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

// UJ-04.S51: in a round a guardian moves her conference in one step; the new slot is hers before the old one is free, and whoever was faster keeps it.
func TestConferences_move(t *testing.T) {
	s := newSite(t)
	s.opened()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	mine, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false)
	if err != nil {
		t.Fatal(err)
	}
	id := mine.Booking.BookingId
	at := map[string]string{}
	for _, x := range s.offers(mirjam, "Leo").GetSlots() {
		at[x.StartsAt] = x.SlotId
	}
	other := s.offer(petra, func() *commv1.OfferConferenceRequest {
		req := appointment(s.norah(), "08:50")
		req.Day = day(2026, 11, 4)
		return req
	}())
	if _, err := s.book(reto, s.slotAt(reto, "Mael", "08:25"), mael, false); err != nil {
		t.Fatal(err)
	}
	_, err = s.moveTo(mirjam, id, at["08:25"], false)
	s.want("a taken slot", err, codes.AlreadyExists, "taken")
	s.eq("she keeps hers", s.mine(mirjam), "Leo bei Lukas Meier 08:00-08:20")
	_, err = s.moveTo(reto, id, at["09:15"], false)
	s.want("another family's", err, codes.PermissionDenied, "booking")
	_, err = s.moveTo(mirjam, id, other.Slot.SlotId, false)
	s.want("another appointment", err, codes.InvalidArgument, "slot_id")
	_, err = s.moveTo(mirjam, id, "x", false)
	s.want("no slot", err, codes.NotFound, "slot")
	_, err = s.moveTo(mirjam, "x", at["09:15"], false)
	s.want("no booking", err, codes.PermissionDenied, "booking")

	// Her other child has a conference at 08:50: the move warns as a booking does.
	if _, err := s.book(mirjam, other.Slot.SlotId, s.norah(), false); err != nil {
		t.Fatal(err)
	}
	out, err := s.moveTo(mirjam, id, at["08:50"], false)
	if err != nil || out.Warning != overlap || out.Other.GetTeacherName() != "Petra Lang" || out.Next.GetStartsAt() != "09:50" || out.Booking != nil {
		t.Fatalf("the overlap: %v %v", out, err)
	}
	if out, err = s.moveTo(mirjam, id, at["08:50"], true); err != nil || out.Booking.StartsAt != "08:50" {
		t.Fatalf("moved: %v %v", out, err)
	}
	s.last(lukas, "Gespräch zu Leo mit Lukas Meier: neu am 04.11.2026, 08:50 statt am 04.11.2026, 08:00.")
	if err := s.off(mirjam, id, ""); err != nil {
		t.Fatal(err)
	}
	_, err = s.moveTo(mirjam, id, at["09:15"], false)
	s.want("a cancelled one", err, codes.FailedPrecondition, "cancelled")
}

// The teacher cancels the conference she saw; when the family moved it meanwhile, nothing is cancelled.
func TestConferences_cancelledAfterAMove(t *testing.T) {
	s := newSite(t)
	s.opened()
	leo := s.student("Leo", "Keller")
	b, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false)
	if err != nil {
		t.Fatal(err)
	}
	to := s.slotAt(mirjam, "Leo", "08:50")
	if _, err := s.moveTo(mirjam, b.Booking.BookingId, to, false); err != nil {
		t.Fatal(err)
	}
	cancel := func(slot string) error {
		_, err := s.conferences.CancelConference(s.as(lukas), &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: b.Booking.BookingId, SlotId: slot})
		return err
	}
	s.want("the old slot", cancel(b.Booking.SlotId), codes.Aborted, "stale")
	s.want("no slot", cancel(""), codes.Aborted, "stale")
	s.eq("it stands", s.mine(mirjam), "Leo bei Lukas Meier 08:50-09:10")
	if err := cancel(to); err != nil {
		t.Fatal(err)
	}
}

// Joining checks the time as booking does.
func TestConferences_joiningOverlaps(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.link(sandra, leo)
	s.couple()
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, leo, s.user(hofer))
	x, y := s.offer(lukas, appointment(mael, "16:00")), s.offer(hofer, appointment(leo, "16:00"))
	his, err := s.book(reto, x.Slot.SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(sandra, y.Slot.SlotId, leo, false); err != nil {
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
	s.couple()
	x, y := s.offer(lukas, appointment(mael, "16:00")), s.offer(lukas, appointment(leo, "16:30"))
	his, err := s.book(reto, x.Slot.SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.join(sandra, his.Booking.BookingId); err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(mirjam, y.Slot.SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	s.infoOnly(reto, mael)
	s.infoOnly(mirjam, leo)
	s.eq("Reto reads nothing", s.mine(reto), "")
	s.eq("Sandra comes alone", s.mine(sandra), "Mael bei Lukas Meier 16:00-16:30")
	s.eq("the teacher's list", s.kept(lukas), "16:00 Mael Wyss (Sandra Wyss) | 16:30 Leo Keller ()")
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
	s.eq("the appointment is free", s.kept(lukas), "16:00 Mael Wyss (Sandra Wyss) | 16:30 Leo Keller -")
	n := len(s.told(sandra))
	s.morning(9, 23)
	if got := s.told(sandra); len(got) != n {
		t.Errorf("the next morning tells again: %q", got[n:])
	}
}

// REQ-CUST-COMM-006: the appointment of a child who left the school is over, and so are those of a teacher who left.
func TestConferences_whoLeaves(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x, y, free := s.offer(lukas, appointment(leo, "16:00")), s.offer(lukas, appointment(mael, "17:00")), s.offer(lukas, appointment(mael, "18:00"))
	if _, err := s.book(mirjam, x.Slot.SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(sandra, y.Slot.SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-22') WHERE student_id = $1::uuid`, leo)
	s.morning(9, 22)
	s.last(mirjam, "Gespräch zu Leo mit Lukas Meier am 07.10.2026, 16:00: abgesagt.")
	s.last(lukas, "Dein Gespräch am 07.10.2026, 16:00 findet nicht statt: Das Kind hat die Schule verlassen.")
	if n := len(s.family(mirjam).Conferences); n != 0 {
		t.Errorf("Mirjam sees %d appointments", n)
	}
	_, err := s.book(mirjam, x.Slot.SlotId, leo, false)
	s.want("Leo's family books", err, codes.PermissionDenied, "student")
	s.eq("Lukas's list", s.kept(lukas), "17:00 Mael Wyss (Sandra Wyss) | 18:00 Mael Wyss -")
	// Lukas leaves the school: nobody books with him any more, and in the morning his appointments are gone.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(lukas))
	if n := len(s.family(reto).Conferences); n != 0 {
		t.Errorf("%d appointments with a teacher who left", n)
	}
	_, err = s.book(reto, free.Slot.SlotId, mael, false)
	s.want("with a teacher who left", err, codes.FailedPrecondition, "teacher_gone")
	s.morning(9, 23)
	s.last(sandra, "Gespräch zu Mael mit Lukas Meier am 07.10.2026, 17:00: abgesagt.")
	if n := get[int](s, `SELECT count(*)::int FROM conference_slots x JOIN conference_series_students USING (series_id) WHERE NOT removed AND left_on IS NULL`); n != 0 {
		t.Errorf("%d appointments are left", n)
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

// REQ-CUST-COMM-006: a subject teacher without a class offers an appointment for a child who takes part in her offerings.
func TestConferences_ofASubjectTeacher(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	const daniel = "daniel.ryser@example.ch"
	s.groups = map[string][]people.TaughtGroup{s.user(daniel): {{ID: key(), Name: "Holzwerkstatt II, E1", Students: []string{leo}}}}
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.user(daniel))
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, s.user(daniel), s.user(petra))
	f, err := s.conferences.GetConferenceForm(s.as(daniel), &commv1.GetConferenceFormRequest{})
	if err != nil || len(f.Students) != 1 || f.Students[0].Id != leo {
		t.Fatalf("his form: %v %v", f, err)
	}
	_, err = s.conferences.OfferConference(s.as(daniel), appointment(mael, "16:00"))
	s.want("a child he does not teach", err, codes.PermissionDenied, "student_id")
	x := s.offer(daniel, appointment(leo, "16:00"))
	if _, err := s.book(mirjam, x.Slot.SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	// After the epoch the appointment stands.
	s.groups = nil
	s.morning(9, 22)
	s.eq("it stands", s.kept(daniel), "16:00 Leo Keller (Mirjam Keller)")
}

// Whoever has two roles keeps the appointments of the view she chose; a cancellation is answered by the next booking, also one given up again;
// and the staff are asked before they enter somebody who has a conference at that time.
func TestConferences_viewsAndWarnings(t *testing.T) {
	s := newSite(t)
	s.apart()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x, y := s.offer(lukas, appointment(leo, "16:00")), s.offer(lukas, appointment(leo, "16:30"))
	s.exec(`UPDATE users SET roles = roles | 4 WHERE user_id = $1::uuid`, s.user(andrea))
	count := func(view corev1.Role) int {
		t.Helper()
		out, err := s.conferences.ListTeacherConferences(s.as(andrea), &commv1.ListTeacherConferencesRequest{View: view})
		if err != nil {
			t.Fatal(err)
		}
		return len(out.Conferences)
	}
	if count(corev1.Role_ROLE_SECRETARY) != 2 || count(corev1.Role_ROLE_TEACHER) != 0 {
		t.Error("the appointments follow the view")
	}
	f, err := s.conferences.GetConferenceForm(s.as(andrea), &commv1.GetConferenceFormRequest{View: corev1.Role_ROLE_TEACHER})
	if err != nil || len(f.Teachers) != 0 {
		t.Errorf("the form of a teacher: %v %v", f, err)
	}

	banner := func() bool {
		t.Helper()
		return slices.ContainsFunc(s.family(mirjam).Conferences, func(c *commv1.FamilyConference) bool { return c.Cancelled != nil })
	}
	one, err := s.book(mirjam, x.Slot.SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Minute)
	if err := s.off(lukas, one.Booking.BookingId, ""); err != nil || !banner() {
		t.Fatalf("no banner: %v", err)
	}
	s.clock.Advance(time.Minute)
	two, err := s.book(mirjam, y.Slot.SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.off(mirjam, two.Booking.BookingId, ""); err != nil || banner() {
		t.Errorf("the old banner is back: %v", err)
	}

	enter := func(email, slot string, guardians ...string) (*commv1.EnterConferenceResponse, error) {
		return s.conferences.EnterConference(s.as(email), &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: mael, Guardians: guardians})
	}
	z := s.offer(lukas, appointment(mael, "17:00"))
	if out, err := enter(lukas, z.Slot.SlotId, s.user(reto)); err != nil || out.Warning != noWarning {
		t.Fatalf("%v %v", out, err)
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, mael, s.user(petra))
	out, err := enter(petra, s.offer(petra, appointment(mael, "17:00")).Slot.SlotId, s.user(reto), s.user(sandra))
	if err != nil || out.Warning != overlap || !slices.Equal(out.Names, []string{"Reto Wyss"}) {
		t.Errorf("Reto has another one at 17:00: %v %v", out, err)
	}
}

// Without household records nobody assumes a couple: neither learns of the other, whatever the hour.
func TestConferences_withoutRecords(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	x, y := s.offer(lukas, appointment(mael, "16:00")), s.offer(lukas, appointment(mael, "18:00"))
	his, err := s.book(reto, x.Slot.SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.family(sandra).Conferences[0].Separate {
		t.Error("Sandra reads that the appointment is for one of them")
	}
	s.want("she learns of his", s.join(sandra, his.Booking.BookingId), codes.PermissionDenied, "booking")
	// The teacher puts them together knowingly: then both read who comes.
	if err := s.enter(lukas, y.Slot.SlotId, mael, s.user(reto), s.user(sandra)); err != nil {
		t.Fatal(err)
	}
	s.eq("together", s.mine(sandra), "Mael bei Lukas Meier 18:00-18:30 mit Reto Wyss")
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
