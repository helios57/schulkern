package comm_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The calendar of a child in the portal (slice 8A.7; UJ-04.S4; REQ-CUST-COMM-008).

func (s *site) calendar(who, student string, from, until *commonv1.LocalDate) (*commv1.GetChildCalendarResponse, error) {
	return s.childCalendar.GetChildCalendar(s.as(who), &commv1.GetChildCalendarRequest{StudentId: student, From: from, Until: until})
}

// october are the entries of a child from the 5th to the 16th of October 2026 as one person reads them, a line each.
func (s *site) october(who, student string) string {
	s.t.Helper()
	got, err := s.calendar(who, student, day(2026, 10, 5), day(2026, 10, 16))
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, e := range got.Entries {
		at := fmt.Sprintf("%d.%d.", e.FirstDay.Day, e.FirstDay.Month)
		if e.LastDay.Day != e.FirstDay.Day {
			at += fmt.Sprintf("-%d.%d.", e.LastDay.Day, e.LastDay.Month)
		}
		if e.StartsAt != "" {
			at += " " + e.StartsAt + "-" + e.EndsAt
		}
		out = append(out, at+" "+e.Kind+" "+e.Title)
	}
	return strings.Join(out, " | ")
}

func TestChildCalendar_whoReads(t *testing.T) {
	s := newSite(t)
	leo, mael, norah := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.norah()
	ben := s.student("Ben", "Aeschlimann")
	s.graf(ben)
	first, last := day(2026, 10, 5), day(2026, 10, 11)

	got, err := s.calendar(mirjam, "", first, last)
	if err != nil || len(got.Children) != 2 || got.Children[0].FirstName != "Leo" || got.StudentId != leo {
		t.Errorf("a mother of two begins with the first: %v %v", got, err)
	}
	if got, err := s.calendar(mirjam, norah, first, last); err != nil || got.StudentId != norah {
		t.Errorf("her other child: %v %v", got, err)
	}
	_, err = s.calendar(mirjam, mael, first, last)
	s.want("another family's child", err, codes.PermissionDenied, "student")
	if _, err := s.calendar(daniel, ben, first, last); err != nil {
		t.Errorf("a father for information only: %v", err)
	}
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, billing = true, pickup = true, consent_authority = false, info_only = false WHERE student_id = $1::uuid`, ben)
	_, err = s.calendar(daniel, ben, first, last)
	s.want("a link for bills and pickups alone", err, codes.PermissionDenied, "student")
	if got, err := s.calendar(daniel, "", first, last); err != nil || len(got.Children) != 0 || got.StudentId != "" {
		t.Errorf("nobody to show: %v %v", got, err)
	}
	if got, err := s.calendar(nora, "", first, last); err != nil || len(got.Children) != 1 || got.StudentId != norah {
		t.Errorf("a student reads her own: %v %v", got, err)
	}
	_, err = s.calendar(nora, leo, first, last)
	s.want("her brother's", err, codes.PermissionDenied, "student")
	_, err = s.calendar(lukas, leo, first, last)
	s.want("his teacher has the timetable, not this page", err, codes.PermissionDenied, "student")

	// The link ends: from then on she reads nothing, also not on days before.
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-09-01') WHERE student_id = $1::uuid`, leo)
	_, err = s.calendar(mirjam, leo, day(2026, 8, 24), day(2026, 8, 30))
	s.want("after the link ended", err, codes.PermissionDenied, "student")

	for what, days := range map[string][2]*commonv1.LocalDate{
		"no days":     {nil, nil},
		"backwards":   {last, first},
		"no such day": {day(2026, 2, 30), day(2026, 3, 2)},
		"a year":      {day(2026, 8, 1), day(2027, 7, 31)},
	} {
		_, err := s.calendar(nora, "", days[0], days[1])
		s.want(what, err, codes.InvalidArgument, "days")
	}
}

// A teacher who is a mother too reads her children in the view of a guardian, and nobody in the view of the teacher.
func TestChildCalendar_followsTheView(t *testing.T) {
	s := newSite(t)
	s.parent(ruth, "Leo", "Keller")
	s.exec(`UPDATE users SET roles = roles | (SELECT roles FROM users WHERE user_id = $2::uuid) WHERE user_id = $1::uuid`, s.user(ruth), s.user(mirjam))
	for view, want := range map[corev1.Role]int{corev1.Role_ROLE_GUARDIAN: 1, corev1.Role_ROLE_TEACHER: 0} {
		got, err := s.childCalendar.GetChildCalendar(s.as(ruth), &commv1.GetChildCalendarRequest{From: day(2026, 10, 5), Until: day(2026, 10, 9), View: view})
		if err != nil || len(got.Children) != want {
			t.Errorf("%v: %v %v", view, got, err)
		}
	}
}

func TestChildCalendar_entries(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.apart()
	s.eq("nothing yet", s.october(mirjam, leo), "")
	a := s.publish(lukas, s.excursion())
	const event = "6.10. 08:30-15:30 event Herbstwaldausflug"
	s.eq("an event waits for her answer", s.october(mirjam, leo), event)

	// Each of the separated parents reads his own conference, and the child none.
	x := s.offer(lukas, afternoon(s.klasse("3./4. Klasse")))
	his, err := s.book(reto, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	const talk = "7.10. 16:00-16:30 conference Elterngespräch"
	s.eq("Reto has a conference", s.october(reto, mael), event+" | "+talk)
	s.eq("Sandra learns nothing of it", s.october(sandra, mael), event)
	s.eq("nor does another family", s.october(mirjam, leo), event)
	if err := s.off(reto, his.Booking.BookingId, ""); err != nil {
		t.Fatal(err)
	}
	s.eq("a cancelled one is none", s.october(reto, mael), event)

	// Leo is registered, Mael's parents never answer: after the last day to answer, and on the days after the event too, it is not in his calendar.
	if _, err := s.register(mirjam, a.Id, leo, true, "", false); err != nil {
		t.Fatal(err)
	}
	for _, now := range []time.Time{time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich), time.Date(2026, 10, 9, 9, 0, 0, 0, clock.Zurich)} {
		s.clock.Set(now)
		s.eq("registered", s.october(mirjam, leo), event)
		s.eq("never answered", s.october(sandra, mael), "")
	}
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user(mirjam))
	y := s.offer(lukas, &commv1.PublishConferencesRequest{IdempotencyKey: key(), Audience: s.klasse("3./4. Klasse"), Day: day(2026, 10, 14), First: "17:00", Count: 1, Minutes: 15, SeparateParents: true})
	if _, err := s.book(mirjam, y.Slots[0].SlotId, leo, false); err != nil {
		t.Fatal(err)
	}
	if got := s.october(mirjam, leo); !strings.Contains(got, "14.10. 17:00-17:15 conference Entretien avec les parents") {
		t.Errorf("in her language: %s", got)
	}
}

// REQ-CUST-SAFE-012: whom a pickup restriction names reads nothing about the child, also when it begins later, and the page says so. The other
// guardian and the holidays of another child are as before.
func TestChildCalendar_aRestrictionGivesNothing(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.publish(lukas, s.excursion())
	const event = "6.10. 08:30-15:30 event Herbstwaldausflug"
	s.eq("before", s.october(reto, mael), event)
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT $1::uuid, guardian_id, 'KESB 1', '[2026-12-01,)', $3 FROM guardians WHERE user_id = $2::uuid`,
		mael, s.user(reto), s.clock.Now())
	got, err := s.calendar(reto, mael, day(2026, 10, 5), day(2026, 10, 16))
	if err != nil || !got.Withheld || len(got.Entries) != 0 || got.Children[0].FirstName != "Mael" {
		t.Errorf("he reads %v %v", got, err)
	}
	s.eq("the mother", s.october(sandra, mael), event)
}

// An entry keeps its time of the day on the days on which the clocks change.
func TestChildCalendar_theClocksChange(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	for _, d := range []*commonv1.LocalDate{day(2026, 10, 25), day(2027, 3, 28)} {
		x := s.excursion()
		x.Event.Day, x.Event.Registration, x.Event.RegisterUntil, x.Event.Questions, x.Event.StartsAt, x.Event.EndsAt = d, false, nil, nil, "01:30", "08:15"
		s.publish(lukas, x)
		got, err := s.calendar(mirjam, leo, d, d)
		if err != nil || len(got.Entries) != 1 || got.Entries[0].StartsAt != "01:30" || got.Entries[0].EndsAt != "08:15" || got.Entries[0].FirstDay.Day != d.Day || got.Entries[0].LastDay.Day != d.Day {
			t.Errorf("%d.%d.: %v %v", d.Day, d.Month, got.GetEntries(), err)
		}
	}
}
