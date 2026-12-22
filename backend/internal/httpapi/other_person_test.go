package httpapi

import (
	"net/http"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// Two people on one computer: whoever signs in ends the session of the one before her, whose tabs would share the connection with hers.
// The same person signing in again keeps what is open in her other tabs, and another browser of hers stays signed in.
func TestAuth_aSignInEndsTheSessionOfAnotherPersonInThisBrowser(t *testing.T) {
	s := newSite(t)
	phone := s.signIn(seed.Mirjam)
	first := s.signIn(seed.Mirjam)
	again := s.signInWith(seed.Mirjam, first)
	if status, _ := s.ticket(first); status != http.StatusOK {
		t.Fatalf("the same person: a ticket for her other tab %d, want 200", status)
	}
	lukas := s.signInWith(seed.Lukas, again)
	if status, _ := s.ticket(again); status != http.StatusUnauthorized {
		t.Errorf("the one before him: a ticket %d, want 401", status)
	}
	if res := s.do("POST", "/auth/refresh", "", again); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the one before him: a refresh %d, want 401", res.StatusCode)
	}
	if res := s.do("GET", "/auth/session", "", lukas); res.StatusCode != http.StatusOK {
		t.Errorf("he himself: %d", res.StatusCode)
	}
	if status, _ := s.ticket(phone); status != http.StatusOK {
		t.Errorf("her phone: a ticket %d, want 200", status)
	}
}
