package people_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Invitations from the people list (slice 1A.6; UJ-01.S1, UJ-01.E8 (Go); REQ-CUST-GOV-001,
// REQ-CUST-GOV-025).

func (s *site) status(email string) string {
	s.t.Helper()
	return s.id(`SELECT status FROM users WHERE email = $1`, email)
}

func TestInvitePeople(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-12"), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	s.svc.Attach(box, runner, nil)
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: clk, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"})
	sessions.Register(runner)

	helene, _ := s.guardian("helene.favre@example.ch")
	carla, _ := s.guardian("carla.bianchi@example.ch")
	mirjam, _ := s.guardian("mirjam@example.ch")
	luca := s.student("Luca", "Bianchi")
	ben := s.student("Ben", "Aeschlimann")
	class := s.class("OS 8/9")
	add := func(n int, first, email string) string {
		t.Helper()
		out, err := s.svc.CreateStudent(s.as("UP-09"), &corev1.CreateStudentRequest{IdempotencyKey: key(40 + n), FirstName: first, LastName: "Kovac",
			Locale: "fr-CH", Grade: 11, ClassId: class, Email: email})
		if err != nil {
			t.Fatal(err)
		}
		return out.GetId()
	}
	// Milan has an address of his own, Lea her mother's (a guardian's account has it), Ivo none.
	milan := add(1, "Milan", "milan.kovac@example.ch")
	lea := add(2, "Lea", "carla.bianchi@example.ch")
	ivo := add(3, "Ivo", "")
	// A locked guardian.
	reto, _ := s.guardian("reto@example.ch")
	if _, err := s.svc.LockAccount(s.as("UP-09"), &corev1.LockAccountRequest{IdempotencyKey: key(50), Id: reto}); err != nil {
		t.Fatal(err)
	}
	events := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, people.EventType)

	req := &corev1.InvitePeopleRequest{IdempotencyKey: key(51), Ids: []string{helene, carla, mirjam, luca, ben, milan, lea, ivo, reto, helene}}
	out, err := s.svc.InvitePeople(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	skipped := map[string]string{}
	for _, k := range out.GetSkipped() {
		skipped[k.GetId()] = k.GetReason()
	}
	want := map[string]string{mirjam: people.SkipActive, ben: people.SkipNoLogin, lea: people.SkipSharedEmail, ivo: people.SkipNoEmail, reto: people.SkipLocked}
	if out.GetSent() != 4 || len(skipped) != len(want) {
		t.Fatalf("sent %d, skipped %v", out.GetSent(), skipped)
	}
	for id, reason := range want {
		if skipped[id] != reason {
			t.Errorf("%s skipped as %q, want %q", id, skipped[id], reason)
		}
	}
	// Hélène is invited now; Milan has his own account, invited, in his language.
	if got := s.status("helene.favre@example.ch"); got != "INVITED" {
		t.Errorf("Hélène: %s", got)
	}
	if got := s.id(`SELECT u.status || ' ' || u.preferred_locale || ' ' || u.roles FROM students s JOIN users u USING (user_id) WHERE s.student_id = $1::uuid`, milan); got != "INVITED fr-CH 2" {
		t.Errorf("Milan's account: %s", got)
	}
	if n := s.count(`SELECT count(*) FROM students WHERE student_id = ANY($1::uuid[]) AND user_id IS NOT NULL`, []string{lea, ivo, ben}); n != 0 {
		t.Errorf("%d skipped students got an account", n)
	}
	// One audit row and one live event per invitation; the office alone is told.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'INVITATION_SENT' AND after_value = 'INVITED'`); n != 4 {
		t.Errorf("%d audit rows", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'INVITATION_SENT' AND subject_id = $1::uuid AND before_value = 'NOT_INVITED'`, helene); n != 1 {
		t.Errorf("%d audit rows of Hélène's invitation", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, people.EventType) - events; n != 4 {
		t.Errorf("%d live events", n)
	}

	// The job runner mails each of the four one link.
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"helene.favre@example.ch", "carla.bianchi@example.ch", "luca.bianchi@example.ch", "milan.kovac@example.ch"} {
		if got := len(box.To(t, email)); got != 1 {
			t.Errorf("%d mails to %s", got, email)
		}
	}
	if got := box.To(t, "milan.kovac@example.ch")[0].Subject; got != "Invitation à Spiel-Schule" {
		t.Errorf("Milan's mail: %q", got)
	}
	if n := s.count(`SELECT count(*) FROM invitations`); n != 4 {
		t.Errorf("%d invitations", n)
	}

	// The same request again changes nothing and gets the same answer.
	again, err := s.svc.InvitePeople(ctx, req)
	if err != nil || again.GetSent() != 4 || len(again.GetSkipped()) != len(want) {
		t.Fatalf("repeated: %v, %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, auth.JobInvitation); n != 4 {
		t.Errorf("%d invitation jobs after a repeated request", n)
	}
}

func TestInvitePeople_refusals(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	for _, tc := range []struct {
		name string
		ids  []string
		want codes.Code
	}{
		{"none", nil, codes.InvalidArgument},
		{"too many", slices.Repeat([]string{"x"}, people.MaxInvite+1), codes.InvalidArgument},
		{"no ID", []string{"x"}, codes.NotFound},
		{"unknown", []string{"00000000-0000-7000-8000-000000000000"}, codes.NotFound},
	} {
		if _, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(60), Ids: tc.ids}); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", tc.name, err, tc.want)
		}
	}
	if _, err := s.svc.InvitePeople(context.Background(), &corev1.InvitePeopleRequest{IdempotencyKey: key(61), Ids: []string{"x"}}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	if _, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: "x", Ids: []string{"x"}}); code(err) != codes.InvalidArgument {
		t.Errorf("without a key: %v", err)
	}
	// Nothing was written.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'INVITATION_SENT'`); n != 0 {
		t.Errorf("%d audit rows", n)
	}
}

func TestInvitationAccepted_tellsTheOffice(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	_, carla := s.guardian("carla.bianchi@example.ch")
	if err := people.InvitationAccepted(bg, s.pool, s.clock.Now(), carla); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes = '{office}' AND entity_id = $2::uuid`, people.EventType, carla); n != 1 {
		t.Errorf("%d events", n)
	}
}

// A lock ends the account's open invitation: after unlocking, the old link stays dead.
func TestLock_endsTheOpenInvitation(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	carla, carlaUser := s.guardian("carla.bianchi@example.ch")
	if _, err := s.pool.Exec(bg, `INSERT INTO invitations (user_id, token_hash, created_at, expires_at) VALUES ($1::uuid, '\x01', $2, $3)`,
		carlaUser, s.clock.Now(), s.clock.Now().Add(auth.InvitationTTL)); err != nil {
		t.Fatal(err)
	}
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	s.svc.Attach(testfx.NewMailbox(t, clk), jobs.NewRunner(s.pool, clk, quietLog()), nil)
	if _, err := s.svc.LockAccount(s.as("UP-09"), &corev1.LockAccountRequest{IdempotencyKey: key(70), Id: carla}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, carlaUser); n != 0 {
		t.Fatalf("%d invitations after the lock", n)
	}
	if _, err := s.svc.UnlockAccount(s.as("UP-09"), &corev1.UnlockAccountRequest{IdempotencyKey: key(71), Id: carla}); err != nil {
		t.Fatal(err)
	}
	if got := s.status("carla.bianchi@example.ch"); got != "INVITED" || s.count(`SELECT count(*) FROM invitations`) != 0 {
		t.Fatalf("after unlocking: %s with %d invitations", got, s.count(`SELECT count(*) FROM invitations`))
	}
}
