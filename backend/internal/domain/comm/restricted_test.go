package comm_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// banReto names Reto for the child in a pickup restriction from the day of the tests on.
func (s *site) banReto(student string) {
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-114', daterange('2026-08-17', NULL), '2026-08-17' FROM guardians WHERE user_id = $2::uuid`, student, s.user(reto))
}

// REQ-CUST-SAFE-012: with one conference for both parents neither meets the other while a pickup restriction names one of them; his own he keeps,
// and hears when the school cancels it.
func TestConferences_aRestrictionNamesHim(t *testing.T) {
	s := newSite(t)
	s.apart()
	mael := s.student("Mael", "Wyss")
	req := afternoon(s.klasse("3./4. Klasse"))
	req.SeparateParents = false
	x := s.offer(lukas, req)
	both, err := s.book(sandra, x.Slots[0].SlotId, mael, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.join(reto, both.Booking.BookingId); err != nil {
		t.Fatal(err)
	}
	s.eq("before", s.mine(reto), "Mael bei Lukas Meier 16:00-16:30 mit Sandra Wyss")
	s.banReto(mael)
	// A conference they had agreed on stays his; who else comes it no longer says.
	s.eq("with it", s.mine(reto), "Mael bei Lukas Meier 16:00-16:30")
	if err := s.off(reto, both.Booking.BookingId, ""); err != nil {
		t.Fatal(err)
	}
	// Hers he neither finds nor may join, and she books without a word about him.
	if c := s.family(reto).Conferences; len(c) != 1 || c[0].Theirs != nil {
		t.Errorf("he finds hers: %v", c)
	}
	s.want("he joins hers", s.join(reto, both.Booking.BookingId), codes.PermissionDenied, "booking")
	own, err := s.book(reto, x.Slots[3].SlotId, mael, false)
	if err != nil || own.Warning != noWarning || own.Booking == nil {
		t.Fatalf("his own: %v %v", own, err)
	}
	if c := s.family(sandra).Conferences; len(c) != 1 || c[0].Theirs != nil {
		t.Errorf("she finds his: %v", c)
	}
	s.want("she joins his", s.join(sandra, own.Booking.BookingId), codes.PermissionDenied, "booking")
	told := len(s.told(sandra))
	if err := s.off(lukas, own.Booking.BookingId, "Ich bin krank."); err != nil {
		t.Fatal(err)
	}
	if got := s.told(reto); len(got) == 0 || !strings.Contains(got[len(got)-1], "17:30: abgesagt.") {
		t.Errorf("he hears of the end of his own conference: %q", got)
	}
	if got := s.told(sandra); len(got) != told {
		t.Errorf("she hears of his: %q", got)
	}
}

// REQ-CUST-SAFE-012: a reminder counts the families the teacher sees; that only the family of a child kept from her has not read it, nothing tells her.
func TestRemindUnread_leavesOutAKeptChild(t *testing.T) {
	s := newSite(t)
	a := s.publish(lukas, s.excursion())
	ctx := s.as(lukas)
	mael := s.student("Mael", "Wyss")
	_, guard := namedfx.Named(t, ctx, s.pool, s.clock, mael)
	others := get[[]string](s, `SELECT array_agg(DISTINCT u.email::text) FROM student_enrollments e JOIN student_guardians x USING (student_id) JOIN guardians g USING (guardian_id) JOIN users u USING (user_id)
		WHERE e.class_id = $1::uuid AND e.student_id <> $2::uuid`, s.class("3./4. Klasse"), mael)
	remind := func() (*commv1.RemindUnreadResponse, error) {
		req := &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id}
		return s.announcements.RemindUnread(guard(ctx, "/schulkern.comm.v1.AnnouncementService/RemindUnread", req), req)
	}
	if out, err := remind(); err != nil || out.Reminded != 8 {
		t.Fatalf("the eight families she sees, not the ninth: %v %v", out, err)
	}
	for _, email := range others {
		if _, err := s.announcements.MarkAnnouncementRead(s.as(email), &commv1.MarkAnnouncementReadRequest{AnnouncementId: a.Id}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := remind()
	s.want("everybody she sees has read it", err, codes.FailedPrecondition, "all_read")
}

// REQ-CUST-SAFE-012: whoever a pickup restriction names reads the conversations about the other children, on a connection where the people are a view.
func TestGetThread_ofSomebodyNamed(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller")
	id := s.begin(lukas, leo, s.to(toFamily, mirjam), "Hallo")
	ctx := s.as(lukas)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, mael)
	req := &commv1.GetThreadRequest{ThreadId: id}
	if out, err := wire(t, pool, s.clock).messages.GetThread(guard(ctx, "/schulkern.comm.v1.MessageService/GetThread", req), req); err != nil || len(out.Messages) != 1 {
		t.Errorf("%v %v", out, err)
	}
}
