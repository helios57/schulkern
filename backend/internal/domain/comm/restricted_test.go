package comm_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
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
