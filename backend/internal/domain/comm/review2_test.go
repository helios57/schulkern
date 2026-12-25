package comm_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The findings of the second review (slices 8A.1, 8A.2).

// deputy makes a teacher stand in for a coach for the autumn.
func (s *site) deputy(coach, deputy string) {
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-09-01,2026-12-01)', $3)`, s.user(coach), s.user(deputy), s.clock.Now())
}

// "My coachees" are the author's own, never those of a colleague she stands in for, in every audience and in the morning's look; those she names one by one,
// and what is sent to them she reads.
func TestAudience_mineAreTheOwnCoachees(t *testing.T) {
	s := newSite(t)
	norah := s.norah() // Lukas is her coach, Petra her class teacher
	s.deputy(lukas, hofer)
	own := get[int32](s, `SELECT count(*)::int FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.active_period @> '2026-09-21'::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid`, s.user(hofer))
	n, err := s.announcements.CountAudience(s.as(hofer), &commv1.CountAudienceRequest{Audience: &commv1.Audience{Kind: coaches}})
	if err != nil || n.Students != own {
		t.Fatalf("her coachees: %v %v, want %d", n, err, own)
	}
	// One by one she writes to them during her days, as he may (issue #519).
	if n, err = s.announcements.CountAudience(s.as(hofer), &commv1.CountAudienceRequest{Audience: groupOf(norah)}); err != nil || n.Students != 1 {
		t.Errorf("a group with a coachee of Lukas: %v %v", n, err)
	}
	s.exec(`UPDATE coach_deputies SET selected = true`)
	_, err = s.announcements.CountAudience(s.as(hofer), &commv1.CountAudienceRequest{Audience: groupOf(norah)})
	s.want("one she does not stand in at", err, codes.PermissionDenied, "audience")
	s.exec(`UPDATE coach_deputies SET selected = false`)
	form, err := s.announcements.GetAnnouncementForm(s.as(hofer), &commv1.GetAnnouncementFormRequest{})
	if err != nil || !slices.ContainsFunc(form.Students, func(x *commv1.AudienceStudent) bool { return x.Id == norah }) {
		t.Errorf("the form does not offer her: %v", err)
	}
	c := s.excursion()
	c.Audience = &commv1.Audience{Kind: coaches}
	e := s.publish(hofer, c)
	s.morning(9, 22)
	if got, err := s.read(mirjam, e.Id); err == nil {
		t.Errorf("Nora's family has the event of the deputy: %v", got)
	}
	x := s.offer(hofer, afternoon(&commv1.Audience{Kind: coaches}))
	s.morning(9, 23)
	if slices.ContainsFunc(x.Students, func(k *commv1.ConferenceStudent) bool { return k.StudentId == norah }) || len(s.family(mirjam).Conferences) != 0 {
		t.Error("Nora's family has the slots of the deputy")
	}
	// What Lukas writes to his coachees his deputy reads.
	if _, err := s.read(hofer, s.publish(lukas, letter("Coachees", &commv1.Audience{Kind: coaches})).Id); err != nil {
		t.Errorf("the deputy reads: %v", err)
	}
}

// The calendar follows the group: the event of a child who left goes, that of a registered one stays.
func TestCalendar_afterAMove(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	if _, err := s.register(mirjam, a.Id, leo, true, "", false); err != nil {
		t.Fatal(err)
	}
	if len(s.events(leo)) != 1 || len(s.events(mael)) != 1 {
		t.Fatal("both have it")
	}
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = ANY($2::uuid[])`, s.class("Basisstufe"), []string{leo, mael})
	s.morning(9, 22)
	if len(s.events(leo)) != 1 || len(s.events(mael)) != 0 {
		t.Errorf("after the move: Leo %v, Mael %v", s.events(leo), s.events(mael))
	}
	got, err := s.read(sandra, a.Id)
	if err != nil || !got.Children[0].Left || got.Children[0].MayAnswer {
		t.Errorf("her page: %v %v", got, err)
	}
}

// A request after the deadline closes itself when the child leaves or the guardian loses custody; a decision before the morning is
// refused.
func TestLateRegistration_closesItself(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	for _, x := range []struct{ who, student string }{{mirjam, leo}, {reto, mael}, {sandra, mael}} {
		if _, err := s.register(x.who, a.Id, x.student, true, "", true); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, s.class("Basisstufe"), leo)
	s.infoOnly(reto, mael)
	list := s.asked(lukas)
	i := slices.IndexFunc(list, func(r *corev1.OverrideRequest) bool { return r.StudentId == mael })
	_, err := s.requests.DecideOverrideRequest(s.as(lukas), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: list[i].Id, Approve: true, Reason: "Ja"})
	s.want("Reto may not ask any more", err, codes.FailedPrecondition, "gone")
	s.morning(10, 4)
	if list = s.asked(lukas); len(list) != 1 || list[0].RequesterName != "Sandra Wyss" || len(list[0].AlsoAsked) != 0 {
		t.Fatalf("what is left: %v", list)
	}
	s.decide(lukas, list[0].Id, true, "Ja.")
	if got, _ := s.read(mirjam, a.Id); got.Children[0].State != open || !got.Children[0].Left {
		t.Errorf("Leo: %v", got.Children)
	}
}

// The page gives a new announcement its ID: after a lost answer, what she sends next changes the first one, and nobody gets two letters.
func TestSave_aNewOneHasItsID(t *testing.T) {
	s := newSite(t)
	id := key()
	first, err := s.save(s.as(lukas), id, 0, letter("Herbstwalt", s.klasse("3./4. Klasse")), true, "")
	if err != nil || first.Id != id || first.Version != 1 {
		t.Fatalf("%v %v", first, err)
	}
	// The answer was lost; she corrects the typo and publishes again with a new key.
	second, err := s.save(s.as(lukas), id, 0, letter("Herbstwald", s.klasse("3./4. Klasse")), true, "")
	if err != nil || second.Id != id || second.Content.Title != "Herbstwald" {
		t.Fatalf("%v %v", second, err)
	}
	s.run()
	if n := get[int](s, `SELECT count(*)::int FROM announcements`); n != 1 || len(s.told(mirjam)) != 1 {
		t.Errorf("%d letters, Mirjam was told %v", n, s.told(mirjam))
	}
	// Somebody else changed it meanwhile: stale, as any other.
	if _, err := s.save(s.as(karin), id, second.Version, letter("Karin", s.klasse("3./4. Klasse")), false, ""); err != nil {
		t.Fatal(err)
	}
	_, err = s.save(s.as(lukas), id, 0, letter("Lukas", s.klasse("3./4. Klasse")), true, "")
	s.want("somebody else saved", err, codes.Aborted, "stale")
	_, err = s.save(s.as(hofer), id, 0, letter("Fremd", s.klasse("Basisstufe")), true, "")
	s.want("the ID of a colleague's", err, codes.PermissionDenied, "announcement")
	_, err = s.save(s.as(lukas), "x", 0, letter("Lukas", s.klasse("3./4. Klasse")), true, "")
	s.want("no ID", err, codes.InvalidArgument, "announcement_id")
	_, err = s.save(s.as(lukas), key(), 3, letter("Lukas", s.klasse("3./4. Klasse")), true, "")
	s.want("a version of none", err, codes.NotFound, "announcement")
}

// Whoever joined today gets the event in the click that reminds the others, and no reminder of it; the page of the own event follows the
// view, and only who is in the counter reads that the author sees her.
func TestReminder_notForWhoJustJoined(t *testing.T) {
	s := newSite(t)
	ben, mael := s.student("Ben", "Aeschlimann"), s.student("Mael", "Wyss")
	const father = "marco.aeschlimann@example.ch"
	c := s.excursion()
	c.Event.Registration, c.Event.RegisterUntil, c.Event.Questions = false, nil, nil
	a := s.publish(lukas, c)
	s.run()
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, s.class("3./4. Klasse"), ben)
	if _, err := s.remind(a.Id); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.wantTold(father, "Neuer Anlass am 06.10.2026: «Herbstwaldausflug»")
	s.last(mirjam, "Erinnerung: «Herbstwaldausflug» ist noch nicht gelesen.")

	s.graf(mael)
	counted := func(email string) bool {
		t.Helper()
		out, err := s.announcements.ListAnnouncements(s.as(email), &commv1.ListAnnouncementsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.Counted
	}
	if !counted(mirjam) || counted(daniel) || counted(nora) {
		t.Error("who is in the counter of the author")
	}
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, s.user(lukas), s.clock.Now())
	s.link(lukas, mael)
	s.exec(`UPDATE users SET roles = roles | 1 WHERE user_id = $1::uuid`, s.user(lukas))
	for view, children := range map[corev1.Role]int{corev1.Role_ROLE_TEACHER: 0, corev1.Role_ROLE_GUARDIAN: 1} {
		out, err := s.announcements.GetAnnouncement(s.as(lukas), &commv1.GetAnnouncementRequest{AnnouncementId: a.Id, View: view})
		if err != nil || len(out.Announcement.Children) != children || out.Announcement.Manages != (children == 0) {
			t.Errorf("%v: %v %v", view, out, err)
		}
	}
}

// A file waits some days after the last record that showed it, and one that is attached again stays.
func TestAttachments_waitBeforeTheyGo(t *testing.T) {
	s := newSite(t)
	const pdf = "%PDF-1.4 Packliste"
	c := letter("Eins", s.klasse("3./4. Klasse"))
	c.AttachmentIds = []string{s.uploaded(lukas, "Packliste.pdf", pdf)}
	a := s.publish(lukas, c)
	file := get[string](s, `SELECT sha256 FROM announcement_attachments`)
	stored := func() bool { _, err := s.blobs.Get(file); return err == nil }
	c.AttachmentIds = nil
	a, err := s.save(s.as(lukas), a.Id, a.Version, c, false, "")
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(blob.Grace - time.Minute)
	s.run()
	if !stored() {
		t.Fatal("it is gone before its time")
	}
	// Attached again on the last day: the clean-up leaves it alone.
	c.AttachmentIds = []string{s.uploaded(lukas, "Packliste.pdf", strings.Clone(pdf))}
	if _, err := s.save(s.as(lukas), a.Id, a.Version, c, false, ""); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Hour)
	s.run()
	if !stored() || get[int](s, `SELECT count(*)::int FROM unused_files`) != 0 {
		t.Error("a file that is shown again")
	}
}
