package comm_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// REQ-CUST-COMM-001: a teacher writes to the participants of her offerings, also as a co-teacher and without a class of her own; an event that is
// still to come follows them, and an offering that is over takes nobody away.
func TestAnnouncements_toAnOffering(t *testing.T) {
	s := newSite(t)
	const daniel = "daniel.ryser@example.ch"
	leo, anna, mael := s.student("Leo", "Keller"), s.student("Anna", "Nussbaum"), s.student("Mael", "Wyss")
	holz, chor, foreign := key(), key(), key()
	wood := people.TaughtGroup{ID: holz, Name: "Holzwerkstatt, E1", Students: []string{leo, anna}}
	choir := people.TaughtGroup{ID: chor, Name: "Chor, E1", Students: []string{leo}}
	s.groups = map[string][]people.TaughtGroup{s.user(daniel): {wood, choir}, s.user(hofer): {wood}, s.user(petra): {{ID: foreign, Name: "Deutsch, E1", Students: []string{mael}}}}
	to := func(ids ...string) *commv1.Audience { return &commv1.Audience{Kind: offering, Ids: ids} }

	form, err := s.announcements.GetAnnouncementForm(s.as(daniel), &commv1.GetAnnouncementFormRequest{})
	if err != nil || len(form.Offerings) != 2 || form.Offerings[0].Name != "Holzwerkstatt, E1" || !slices.Contains(form.Kinds, offering) || form.Kinds[len(form.Kinds)-1] != inGroup {
		t.Fatalf("the form of a teacher: %v %v", form, err)
	}
	if !slices.ContainsFunc(form.Students, func(x *commv1.AudienceStudent) bool { return x.Id == anna }) {
		t.Error("a group of her own holds the participants too")
	}
	if form, err = s.announcements.GetAnnouncementForm(s.as(daniel), &commv1.GetAnnouncementFormRequest{View: corev1.Role_ROLE_GUARDIAN}); err != nil || len(form.Offerings) != 2 {
		t.Errorf("a view that is not his changes nothing: %v %v", form, err)
	}
	if form, err = s.announcements.GetAnnouncementForm(s.as(andrea), &commv1.GetAnnouncementFormRequest{}); err != nil || slices.Contains(form.Kinds, offering) {
		t.Errorf("the office teaches nothing: %v %v", form.GetKinds(), err)
	}
	for what, c := range map[string]struct {
		who string
		to  *commv1.Audience
	}{"an offering of a colleague": {daniel, to(foreign)}, "one of his and one of a colleague": {daniel, to(holz, foreign)}, "the secretary": {andrea, to(holz)}, "the school admin herself": {karin, to(holz)}} {
		_, err := s.save(s.as(c.who), "", 0, letter("Holz", c.to), true, "")
		s.want(what, err, codes.PermissionDenied, "audience")
	}
	count, err := s.announcements.CountAudience(s.as(daniel), &commv1.CountAudienceRequest{Audience: to(holz, chor)})
	if err != nil || count.Students != 2 || count.Households != 2 {
		t.Errorf("Leo is in both and counts once: %v %v", count, err)
	}

	e := s.excursion()
	e.Audience = to(holz)
	a := s.publish(daniel, e)
	s.run()
	if !slices.Equal(a.AudienceNames, []string{"Holzwerkstatt, E1"}) || a.Content.Audience.Kind != offering || !slices.Equal(a.Content.Audience.Ids, []string{holz}) {
		t.Errorf("what he reads: %v", a)
	}
	if len(s.told(mirjam)) != 1 || len(s.told(sandra)) != 0 {
		t.Error("the families of the participants are told, and no other")
	}
	// Whoever teaches the offering with him reads it, a colleague does not; nobody else manages it.
	reads := func(who string) error {
		_, err := s.announcements.GetAnnouncement(s.as(who), &commv1.GetAnnouncementRequest{AnnouncementId: a.Id})
		return err
	}
	if err := reads(hofer); err != nil {
		t.Errorf("the co-teacher: %v", err)
	}
	s.want("a colleague", reads(petra), codes.NotFound, "announcement")
	// The co-teacher writes to it as well.
	s.publish(hofer, letter("Material", to(holz)))

	// A child joins the offering and another leaves it: the event follows in the morning.
	reached := func() string {
		return get[string](s, `SELECT string_agg(s.first_name, ', ' ORDER BY s.first_name) FROM announcement_students x JOIN students s USING (student_id) WHERE x.announcement_id = $1::uuid AND x.left_on IS NULL`, a.Id)
	}
	wood.Students = []string{leo, mael}
	s.groups[s.user(daniel)], s.groups[s.user(hofer)] = []people.TaughtGroup{wood}, []people.TaughtGroup{wood}
	s.morning(9, 22)
	if got := reached(); got != "Leo, Mael" {
		t.Errorf("after a change of the participants: %s", got)
	}
	// He gives the lesson to his colleague: the event is still the offering's.
	wood.Students = []string{leo, anna}
	s.groups = map[string][]people.TaughtGroup{s.user(hofer): {wood}}
	s.morning(9, 23)
	if got := reached(); got != "Anna, Leo" {
		t.Errorf("after he gave the lesson away: %s", got)
	}
	// The offering is over before the event: it stays with the children it has.
	s.groups = nil
	s.morning(9, 24)
	if got := reached(); got != "Anna, Leo" {
		t.Errorf("after the end of the offering: %s", got)
	}
	s.want("the co-teacher, after the end", reads(hofer), codes.NotFound, "announcement")

	// One of two is over: nobody can tell who left it, so nobody has, and the other one still brings new children.
	s.groups = map[string][]people.TaughtGroup{s.user(daniel): {{ID: holz, Name: "Holz", Students: []string{anna}}, choir}}
	two := s.excursion()
	two.Audience = to(holz, chor)
	a = s.publish(daniel, two)
	choir.Students = []string{leo, mael}
	s.groups = map[string][]people.TaughtGroup{s.user(daniel): {choir}}
	s.morning(9, 25)
	if got := reached(); got != "Anna, Leo, Mael" {
		t.Errorf("one of two is over: %s", got)
	}
	if n := s.count(`announcement_audiences WHERE offering_id IS NOT NULL`); n != 4 {
		t.Errorf("%d offerings stored", n)
	}
}

// What the program sends by itself leaves out a child whose family does not see yet that she takes part (REQ-CUST-ACAD-104): the event, the consent form
// and the conferences reach it on the first morning after the coach confirmed the plan. What the teacher sends to everybody taking part reaches it.
func TestOffering_whatTheProgramSendsByItself(t *testing.T) {
	s := newSite(t)
	const daniel = "daniel.ryser@example.ch"
	leo, mael, anna := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Anna", "Nussbaum")
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.user(daniel))
	holz, chor := key(), key()
	teaches := func(wood, choir, unseen []string) {
		s.groups = map[string][]people.TaughtGroup{s.user(daniel): {{ID: holz, Name: "Holzwerkstatt, E1", Students: wood, Unseen: unseen}, {ID: chor, Name: "Chor, E1", Students: choir}}}
	}
	teaches([]string{leo}, []string{anna}, nil)
	to := &commv1.Audience{Kind: offering, Ids: []string{holz, chor}}
	trip, form := s.excursion(), s.theatre()
	trip.Audience, form.Audience = to, to
	s.publish(daniel, trip)
	s.publish(daniel, form)
	s.offer(daniel, afternoon(to))

	// Mael came with a copy: on no morning does anything say so to his family.
	teaches([]string{leo, mael}, []string{anna}, []string{mael})
	s.morning(9, 22)
	s.morning(9, 23)
	if got := s.told(reto); len(got) != 0 {
		t.Errorf("before the plan is confirmed: %q", got)
	}
	if got := s.family(reto).Conferences; len(got) != 0 {
		t.Errorf("his family can book: %v", got)
	}
	// What the teacher sends herself reaches everybody taking part.
	s.publish(daniel, letter("Material", to))
	s.run()
	if got := s.told(reto); len(got) != 1 || !strings.Contains(got[0], "Material") {
		t.Errorf("the letter to all: %q", got)
	}
	// The plan is confirmed.
	teaches([]string{leo, mael}, []string{anna}, nil)
	s.morning(9, 24)
	got := strings.Join(s.told(reto), "\n")
	for _, title := range []string{trip.Title, form.Title, "Daniel Ryser"} {
		if !strings.Contains(got, title) {
			t.Errorf("the morning after the plan was confirmed he reads nothing of %s: %s", title, got)
		}
	}
	if got := s.family(reto).Conferences; len(got) != 1 {
		t.Errorf("his family cannot book: %v", got)
	}
	// Whoever takes part openly in one of the offerings gets it, whatever came with a copy beside it.
	ben := s.student("Ben", "Aeschlimann")
	teaches([]string{leo, mael, ben}, []string{anna, ben}, []string{ben})
	s.morning(9, 25)
	if n := get[int](s, `SELECT count(*)::int FROM announcement_students WHERE student_id = $1::uuid`, ben); n != 2 {
		t.Errorf("Ben has %d of the two", n)
	}
	if n := get[int](s, `SELECT count(*)::int FROM conference_series_students WHERE student_id = $1::uuid`, ben); n != 1 {
		t.Errorf("Ben is in %d series", n)
	}
}

// UJ-04.S5: a co-teacher, whose class none of the children is in, tags the participants on a photo. They are of two classes, so it goes further
// than either class and needs the consent for the school.
func TestPhotos_ofAnOffering(t *testing.T) {
	s := newSite(t)
	s.authority()
	leo, ben, mael := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann"), s.student("Mael", "Wyss")
	wood := people.TaughtGroup{ID: key(), Name: "Holzwerkstatt, E1", Students: []string{leo, ben}}
	s.groups = map[string][]people.TaughtGroup{s.user("daniel.ryser@example.ch"): {wood}, s.user(petra): {wood}}
	s.mustConsent(mirjam, leo, forClass, true)
	s.mustConsent(marco, ben, forSchool, true)
	c := letter("Unsere Stühle", &commv1.Audience{Kind: offering, Ids: []string{wood.ID}})
	c.Photos = []*commv1.Photo{s.taken(petra, leo, ben)}
	if _, missing := s.try(petra, "", 0, c); !slices.Equal(missing, []string{"Leo Keller 1 Schule"}) {
		t.Fatalf("missing: %v", missing)
	}
	s.mustConsent(mirjam, leo, forSchool, true)
	a, missing := s.try(petra, "", 0, c)
	if a == nil {
		t.Fatalf("both families agree: %v", missing)
	}
	for who, want := range map[string]int{mirjam: http.StatusOK, marco: http.StatusOK, sandra: http.StatusNotFound} {
		if got := s.fetch(who, c.Photos[0].AttachmentId); got != want {
			t.Errorf("%s fetches the photo: %d", who, got)
		}
	}
	c.Photos = []*commv1.Photo{s.taken(petra, mael)}
	_, err := s.save(s.as(petra), "", 0, c, true, "")
	s.want("a child who is not in the offering", err, codes.PermissionDenied, "photos")
}
