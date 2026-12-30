//go:build e2e

package server

import (
	"net/http"
	"testing"
	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-10.E3 (slice 9B.2; REQ-TECH-SEC-003, REQ-CUST-GOV-010): a guardian holds a ticket she has not used while the school admin removes her
// from the child, and another one while her rights change: the ticket is gone in the same transaction and opens no socket; she stays signed
// in, and a ticket she asks for afterwards works.

// @UJ-10.E3
func TestFamily_aRemovedGuardiansTicketOpensNothing(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	const people = "/schulkern.core.v1.MasterDataService/"
	karin := h.rpcAs(seed.Karin)
	cookies := h.signIn(seed.Mirjam)
	leo := h.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	guardian := h.text(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = $1`, seed.Mirjam.Email)
	held := func() int {
		return h.count(`SELECT count(*) FROM auth_ws_tickets t JOIN auth_sessions s USING (session_id) JOIN users u ON u.user_id = s.user_id WHERE u.email = $1`, seed.Mirjam.Email)
	}
	for _, c := range []struct {
		name string
		do   func()
	}{
		{"her rights change", func() {
			unary(t, karin, people+"SetGuardianFlags", &corev1.SetGuardianFlagsRequest{IdempotencyKey: uuid.New().String(), StudentId: leo, GuardianId: guardian,
				Flags: &corev1.GuardianFlags{InfoOnly: true}, Reason: "Vereinbarung"}, &corev1.SetGuardianFlagsResponse{})
		}},
		{"her link is removed", func() {
			unary(t, karin, people+"UnlinkGuardian", &corev1.UnlinkGuardianRequest{IdempotencyKey: uuid.New().String(), StudentId: leo, GuardianId: guardian},
				&corev1.UnlinkGuardianResponse{})
		}},
	} {
		code, ticket := h.ticket(cookies)
		if code != http.StatusOK || held() != 1 {
			t.Fatalf("%s: the ticket: %d, %d stored", c.name, code, held())
		}
		c.do()
		if n := held(); n != 0 {
			t.Errorf("%s: %d tickets left", c.name, n)
		}
		if got := h.upgrade(h.ready.URL, ticket); got.Status != http.StatusUnauthorized {
			t.Errorf("%s: the ticket from before: %d, want 401", c.name, got.Status)
		}
		// She is still signed in: a new ticket opens the socket.
		_, fresh := h.ticket(cookies)
		again := h.upgrade(h.ready.URL, fresh)
		if again.Status != http.StatusSwitchingProtocols {
			t.Errorf("%s: a new ticket: %d", c.name, again.Status)
		}
		again.Close()
	}
}
