package comm_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The findings of the joint review (slices 8A.1, 8A.2, 8A.6).

// A series for the participants of two offerings: when one of them is over or handed to a colleague, its children keep their conferences;
// who joins the other one still comes to the series.
func TestConferences_oneOfTwoOfferingsEnds(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	first, second := key(), key()
	s.groups = map[string][]people.TaughtGroup{s.user(lukas): {{ID: first, Name: "Holz, E1", Students: []string{leo}}, {ID: second, Name: "Holz, E2", Students: []string{mael}}}}
	x := s.offer(lukas, afternoon(&commv1.Audience{Kind: offering, Ids: []string{first, second}}))
	if _, err := s.book(mirjam, x.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	s.groups[s.user(lukas)] = []people.TaughtGroup{{ID: second, Name: "Holz, E2", Students: []string{mael, ben}}}
	s.morning(9, 22)
	if got := s.family(mirjam); len(got.Bookings) != 1 || len(got.Conferences) != 1 {
		t.Errorf("Leo lost his conference: %v", got)
	}
	if got := s.family("marco.aeschlimann@example.ch"); len(got.Conferences) != 1 {
		t.Errorf("Ben, who joined the other offering: %v", got)
	}
	// Mael leaves the offering that goes on, and Leo the school: both free their slots, whatever happened to the first offering.
	if _, err := s.book(sandra, x.Slots[1].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	s.groups[s.user(lukas)] = []people.TaughtGroup{{ID: second, Name: "Holz, E2", Students: []string{ben}}}
	s.morning(9, 23)
	if got := s.family(sandra); len(got.Bookings) != 0 || len(got.Conferences) != 0 {
		t.Errorf("Mael left the running offering: %v", got)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-24') WHERE student_id = $1::uuid`, leo)
	s.morning(9, 24)
	if got := s.family(mirjam); len(got.Bookings) != 0 {
		t.Errorf("Leo left the school: %v", got)
	}
	s.eq("the slots", s.kept(lukas), "16:00 - | 16:30 - | 17:00 - | 17:30 - | 18:00 - | 18:30 -")
}

// Between two school years nobody has left (attending.At): the conferences after the holidays stand, whatever the audience, and an event keeps its
// children: in July, when the office has entered one newcomer alone, whom Lukas will coach, and in the new year without a class or with that one child in
// it. A month after school began Leo has left: his conferences are free, and the event goes on without him.
func TestFollow_betweenTwoYears(t *testing.T) {
	for name, imported := range map[string]bool{"without classes": false, "half imported": true} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			leo, ben, mael := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann"), s.student("Mael", "Wyss")
			id := key()
			s.groups = map[string][]people.TaughtGroup{s.user(lukas): {{ID: id, Name: "Holz, E1", Students: []string{leo}}}}
			booked := 0
			for i, to := range []*commv1.Audience{{Kind: offering, Ids: []string{id}}, {Kind: commv1.AudienceKind_AUDIENCE_KIND_COACHEES}, s.klasse("3./4. Klasse"),
				{Kind: commv1.AudienceKind_AUDIENCE_KIND_GROUP, Ids: []string{leo}, GroupName: "Chor"}} {
				req := afternoon(to)
				req.Day = day(2027, 9, 20+i)
				if _, err := s.book(mirjam, s.offer(lukas, req).Slots[0].SlotId, leo, false); err != nil {
					t.Fatal(err)
				}
				booked++
			}
			event := func(to *commv1.Audience) string {
				e := s.excursion()
				e.Audience, e.Event.Day, e.Event.RegisterUntil = to, day(2027, 9, 24), day(2027, 9, 23)
				return s.publish(karin, e).Id
			}
			all, class := event(&commv1.Audience{Kind: school}), event(s.klasse("3./4. Klasse"))
			left := func(event string) string {
				return get[string](s, `SELECT coalesce(string_agg(first_name, ' ' ORDER BY first_name), '') FROM announcement_students x JOIN students USING (student_id)
					WHERE announcement_id = $1::uuid AND left_on IS NOT NULL AND student_id = ANY($2::uuid[])`, event, []string{leo, ben, mael})
			}
			// Mael changes the class during the year.
			s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM classes WHERE name = 'Basisstufe') WHERE student_id = $1::uuid`, mael)
			s.clock.Set(time.Date(2026, 9, 23, 6, 0, 0, 0, clock.Zurich))
			s.run()
			s.eq("who left the class", left(class), "Mael")
			s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
			next := get[string](s, `INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Mittelstufe', $1::uuid FROM academic_years WHERE name = '2027/28' RETURNING class_id::text`, s.user(lukas))
			if imported {
				s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 6, $2::uuid)`, ben, next)
			}
			for _, at := range []time.Time{time.Date(2027, 7, 20, 6, 0, 0, 0, clock.Zurich), time.Date(2027, 8, 17, 6, 0, 0, 0, clock.Zurich), time.Date(2027, 9, 14, 6, 0, 0, 0, clock.Zurich)} {
				s.clock.Set(at)
				s.run()
				if got := s.family(mirjam); len(got.Bookings) != booked {
					t.Errorf("%s: Leo keeps %d of %d conferences", at.Format(time.DateOnly), len(got.Bookings), booked)
				}
				s.eq(at.Format(time.DateOnly)+": who left the event of the school", left(all), "")
				s.eq(at.Format(time.DateOnly)+": who left the event of the class", left(class), "Mael")
			}
			if !imported {
				return
			}
			s.clock.Set(time.Date(2027, 9, 15, 6, 0, 0, 0, clock.Zurich))
			s.run()
			if got := s.family(mirjam); len(got.Bookings) != 0 {
				t.Errorf("Leo has left and keeps %d conferences", len(got.Bookings))
			}
			s.eq("who has left", left(all), "Leo Mael")
		})
	}
}

// The teacher cancels the conference she saw; when the family moved it meanwhile, nothing is cancelled.
func TestConferences_cancelledAfterAMove(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	b, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.moveTo(mirjam, b.Booking.BookingId, x.Slots[2].SlotId, false); err != nil {
		t.Fatal(err)
	}
	cancel := func(slot string) error {
		_, err := s.conferences.CancelConference(s.as(lukas), &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: b.Booking.BookingId, SlotId: slot, RemoveSlot: true})
		return err
	}
	s.want("the old slot", cancel(b.Booking.SlotId), codes.Aborted, "stale")
	s.want("no slot", cancel(""), codes.Aborted, "stale")
	s.eq("it stands", s.mine(mirjam), "Leo bei Lukas Meier 17:00-17:30")
	if err := cancel(x.Slots[2].SlotId); err != nil {
		t.Fatal(err)
	}
}

// UJ-04.E9: in a series without a free slot the other parent still finds the conference she can join; with separate slots she never reads
// that there is one.
func TestConferences_joiningAFullSeries(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller")
	req := afternoon(s.klasse("3./4. Klasse"))
	req.Count, req.SeparateParents = 2, false
	x := s.offer(lukas, req)
	his, err := s.book(reto, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.book(mirjam, x.Slots[1].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	got := s.family(sandra).Conferences[0]
	if got.Theirs.GetBookingId() != his.Booking.BookingId || got.Theirs.StartsAt != "16:00" {
		t.Fatalf("what she reads: %v", got)
	}
	if err := s.join(sandra, got.Theirs.BookingId); err != nil {
		t.Fatal(err)
	}
	if got = s.family(sandra).Conferences[0]; !got.Booked || got.Theirs != nil {
		t.Errorf("after joining: %v", got)
	}
	s.apart()
	apart := afternoon(s.klasse("3./4. Klasse"))
	apart.Day = day(2026, 10, 8)
	y := s.offer(lukas, apart)
	if _, err := s.book(reto, y.Slots[0].SlotId, mael, false); err != nil {
		t.Fatal(err)
	}
	if got = s.family(sandra).Conferences[1]; got.Theirs != nil {
		t.Errorf("with separate slots: %v", got.Theirs)
	}
}

// UJ-04.S50: a cancelled day tells everybody once, also the mother of two children; a conference with the teacher on another day answers it.
func TestConferences_oneNoticeForADay(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.link(mirjam, mael)
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	next := afternoon(s.klasse("3./4. Klasse"))
	next.Day = day(2026, 10, 8)
	y := s.offer(lukas, next)
	for i, student := range []string{leo, mael} {
		if _, err := s.book(mirjam, x.Slots[i].SlotId, student, false); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]int{mirjam: len(s.told(mirjam)), lukas: len(s.told(lukas))}
	if _, err := s.conferences.CancelConferenceDay(s.as(andrea), &commv1.CancelConferenceDayRequest{IdempotencyKey: key(), TeacherId: s.user(lukas), Day: day(2026, 10, 7), Message: "Krank."}); err != nil {
		t.Fatal(err)
	}
	for who, n := range before {
		if got := s.told(who); len(got) != n+1 || got[n] != "Gespräche mit Lukas Meier am 07.10.2026: abgesagt (Leo 16:00, Mael 16:30). [Krank.]" {
			t.Errorf("%s was told %v", who, got[n:])
		}
	}
	banner := func(student string) bool {
		i := slices.IndexFunc(s.family(mirjam).Conferences, func(c *commv1.FamilyConference) bool { return c.StudentId == student && c.SeriesId == x.SeriesId })
		return i >= 0 && s.family(mirjam).Conferences[i].Cancelled != nil
	}
	s.clock.Advance(time.Minute)
	if !banner(leo) || !banner(mael) {
		t.Fatal("both read the cancellation")
	}
	if _, err := s.book(mirjam, y.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if banner(leo) || !banner(mael) {
		t.Errorf("after the new date for Leo: Leo %v, Mael %v", banner(leo), banner(mael))
	}
}

// Two families swap their slots, and two others want the same free one, all at once: nobody deadlocks, nobody loses what she had.
func TestConferences_movingAtOnce(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	hers, err := s.book(mirjam, x.Slots[0].SlotId, leo, false)
	if err != nil {
		t.Fatal(err)
	}
	his, err := s.book(reto, x.Slots[1].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	atOnce := func(a, b string) [2]error {
		var errs [2]error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Go(func() { <-start; _, errs[0] = s.moveTo(mirjam, hers.Booking.BookingId, a, false) })
		wg.Go(func() { <-start; _, errs[1] = s.moveTo(reto, his.Booking.BookingId, b, false) })
		close(start)
		wg.Wait()
		return errs
	}
	for round := range 6 {
		// Each wants the slot the other one holds: whoever comes first finds it taken.
		for _, err := range atOnce(s.slotOf(his.Booking.BookingId), s.slotOf(hers.Booking.BookingId)) {
			if status.Code(err) != codes.AlreadyExists {
				t.Fatalf("round %d, the swap: %v", round, err)
			}
		}
		// Both want the same free slot: one gets it.
		errs := atOnce(x.Slots[2+round%4].SlotId, x.Slots[2+round%4].SlotId)
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("round %d, one slot: %v", round, errs)
		}
		if n := get[int](s, `SELECT count(DISTINCT slot_id)::int FROM conference_bookings WHERE status = 'CONFIRMED'`); n != 2 {
			t.Fatalf("round %d: %d conferences", round, n)
		}
	}
}

// UJ-04.E52: whoever asked after the deadline is told when her request closes by itself, with the reason, and the open pages follow.
func TestLateRegistration_closedTellsWhoAsked(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	for _, x := range []struct{ who, student string }{{mirjam, leo}, {sandra, mael}} {
		if _, err := s.register(x.who, a.Id, x.student, true, "", true); err != nil {
			t.Fatal(err)
		}
	}
	s.run()
	live := func() int {
		return get[int](s, `SELECT count(*)::int FROM domain_events WHERE type = 'schulkern.comm.v1.AnnouncementChanged'`)
	}
	before := live()
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, s.class("Basisstufe"), leo)
	s.infoOnly(sandra, mael)
	s.morning(10, 4)
	s.last(mirjam, "Deine Anfrage zu «Herbstwaldausflug» ist geschlossen: Leo gehört nicht mehr zu den Empfängern.")
	s.last(sandra, "Deine Anfrage zu «Herbstwaldausflug» ist geschlossen: Du kannst Mael nicht mehr anmelden oder abmelden.")
	if live() == before {
		t.Error("no live event")
	}
	told := len(s.told(mirjam))
	s.morning(10, 5)
	if len(s.told(mirjam)) != told {
		t.Error("the next morning tells her again")
	}
}

// Whoever has no link to the child any more is not told: she may not read anything about it.
func TestLateRegistration_closedWithoutALink(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.register(sandra, a.Id, mael, true, "", true); err != nil {
		t.Fatal(err)
	}
	s.run()
	count := func() int {
		return get[int](s, `SELECT count(*)::int FROM notifications WHERE user_id = $1::uuid`, s.user(sandra))
	}
	before := count()
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-10-03') WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`,
		mael, s.user(sandra))
	s.morning(10, 4)
	if len(s.asked(lukas)) != 0 || count() != before {
		t.Errorf("%d requests are open, she has %d notices more", len(s.asked(lukas)), count()-before)
	}
}

// After a lost answer the author changed the recipients and publishes again: the letter went out to the first ones, and she reads so.
func TestSave_anotherAudienceAfterALostAnswer(t *testing.T) {
	s := newSite(t)
	id := key()
	if _, err := s.save(s.as(karin), id, 0, letter("Brief", s.klasse("3./4. Klasse")), true, ""); err != nil {
		t.Fatal(err)
	}
	for what, to := range map[string]*commv1.Audience{
		"another class": s.klasse("Basisstufe"), "the school": {Kind: school}, "a group": groupOf(s.student("Leo", "Keller")), "nobody": {Kind: classes},
	} {
		_, err := s.save(s.as(karin), id, 0, letter("Brief", to), true, "")
		s.want(what, err, codes.Aborted, "stale")
	}
	if a, err := s.save(s.as(karin), id, 0, letter("Brief 2", s.klasse("3./4. Klasse")), true, ""); err != nil || a.Content.Title != "Brief 2" {
		t.Errorf("the same recipients: %v %v", a, err)
	}
	// A draft takes the new recipients.
	draft := key()
	if _, err := s.save(s.as(karin), draft, 0, letter("Entwurf", s.klasse("3./4. Klasse")), false, ""); err != nil {
		t.Fatal(err)
	}
	if a, err := s.save(s.as(karin), draft, 0, letter("Entwurf", s.klasse("Basisstufe")), true, ""); err != nil || a.AudienceNames[0] != "Basisstufe" {
		t.Errorf("a draft: %v %v", a, err)
	}
}

// A command that is sent again gives the first answer again, and what is kept for that names nobody.
func TestCommands_whatIsKeptForARetry(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo := s.student("Leo", "Keller")
	twice := func(what string, call func(id string) (proto.Message, error)) proto.Message {
		t.Helper()
		id := key()
		first, err := call(id)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		again, err := call(id)
		if err != nil || !proto.Equal(first, again) {
			t.Errorf("%s again: %v\n%v\nfirst\n%v", what, err, again, first)
		}
		return first
	}
	event := s.excursion()
	saved := twice("publishing", func(id string) (proto.Message, error) {
		return s.announcements.SaveAnnouncement(s.as(lukas), &commv1.SaveAnnouncementRequest{IdempotencyKey: id, Content: event, Publish: true})
	}).(*commv1.SaveAnnouncementResponse).Announcement
	twice("registering", func(id string) (proto.Message, error) {
		return s.announcements.RegisterChild(s.as(mirjam), &commv1.RegisterChildRequest{IdempotencyKey: id, AnnouncementId: saved.Id, StudentId: leo, Coming: true, Answers: []bool{true}, Questions: event.Event.Questions})
	})
	twice("reminding", func(id string) (proto.Message, error) {
		return s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: id, AnnouncementId: saved.Id})
	})
	twice("the consent", func(id string) (proto.Message, error) {
		return s.consents.SetPhotoConsent(s.as(mirjam), &commv1.SetPhotoConsentRequest{IdempotencyKey: id, StudentId: leo, Reach: forClass, Granted: true, TextVersion: 1})
	})
	trip := s.theatre()
	trip.Audience = s.klasse("3./4. Klasse")
	form := s.publish(lukas, trip)
	twice("the answer to a form", func(id string) (proto.Message, error) {
		return s.consents.AnswerConsent(s.as(mirjam), &commv1.AnswerConsentRequest{IdempotencyKey: id, AnnouncementId: form.Id, StudentId: leo, Agrees: true, Version: 1})
	})
	slots := twice("the slots", func(id string) (proto.Message, error) {
		req := afternoon(s.klasse("3./4. Klasse"))
		req.IdempotencyKey = id
		return s.conferences.PublishConferences(s.as(lukas), req)
	}).(*commv1.PublishConferencesResponse).Conference.Slots
	booked := twice("booking", func(id string) (proto.Message, error) {
		return s.conferences.BookConference(s.as(mirjam), &commv1.BookConferenceRequest{IdempotencyKey: id, SlotId: slots[0].SlotId, StudentId: leo, Note: "Lesen zu Hause"})
	}).(*commv1.BookConferenceResponse).Booking
	twice("moving", func(id string) (proto.Message, error) {
		return s.conferences.MoveConference(s.as(mirjam), &commv1.MoveConferenceRequest{IdempotencyKey: id, BookingId: booked.BookingId, SlotId: slots[1].SlotId})
	})
	twice("the settings", func(id string) (proto.Message, error) {
		got, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
		if err != nil {
			return nil, err
		}
		got.Settings.AttachmentMaxMb = 7
		return s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: id, Settings: got.Settings})
	})
	twice("the cancellation", func(id string) (proto.Message, error) {
		return s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: id, AnnouncementId: saved.Id, Version: saved.Version, Message: "Sturm"})
	})
	for _, word := range []string{"Leo", "Keller", "Mirjam", "Lukas", "Herbst", "Theater", "Lesen", "Klasse", "Sturm", "2026", "16:"} {
		// Without the IDs: one of them can hold the digits 2026 by chance.
		if n := get[int](s, `SELECT count(*)::int FROM processed_commands
			WHERE position($1 in regexp_replace(encode(response, 'escape'), '[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}', '', 'g')) > 0`, word); n != 0 {
			t.Errorf("%d kept answers hold %q", n, word)
		}
	}
}
