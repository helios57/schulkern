package people_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Who has no account yet (UJ-17.S14, S15, S16, E11; REQ-CUST-GOV-009, REQ-CUST-COMM-010, REQ-TECH-DB-007).

// withMail gives the service the job runner and the auth jobs that mail the invitations, through box.
func (s *site) withMail(box *testfx.Mailbox) *jobs.Runner {
	runner := jobs.NewRunner(s.pool, s.clock, quietLog())
	s.svc.Attach(box, runner, nil)
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"})
	sessions.Register(runner)
	sessions.OnInvitationDelivery(people.InvitationDelivery)
	sessions.OnInvitationAccepted(people.InvitationAccepted)
	return runner
}

// withoutAccount reads the page by name.
func (s *site) withoutAccount() map[string]*corev1.PersonWithoutAccount {
	s.t.Helper()
	out, err := s.svc.GetInvitations(s.as("UP-12"), &corev1.GetInvitationsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	byName := map[string]*corev1.PersonWithoutAccount{}
	for _, p := range out.GetPeople() {
		if byName[p.GetName()] != nil {
			s.t.Errorf("%s stands there twice", p.GetName())
		}
		byName[p.GetName()] = p
	}
	return byName
}

// UJ-17.S14, S15 (Go): everybody who has no account, once and in her group, with the day her invitation left; whoever is invited changes her state, and
// whoever accepted is gone.
func TestGetInvitations(t *testing.T) {
	s := newSite(t)
	runner := s.withMail(testfx.NewMailbox(t, s.clock))
	ctx, bg := s.as("UP-09"), context.Background()
	count := func(ok func(*corev1.PersonWithoutAccount) bool) (n int) {
		for _, p := range s.withoutAccount() {
			if ok(p) {
				n++
			}
		}
		return n
	}
	// The seed: Hélène is not invited; 16 invitations are open since 15 September, and two addresses were refused.
	all := s.withoutAccount()
	if p := all["Hélène Favre"]; p == nil || p.Invited || p.InvitedAt != nil || p.Group != corev1.InvitationGroup_INVITATION_GROUP_GUARDIANS {
		t.Fatalf("Hélène: %v", p)
	}
	if p := all["Carla Bianchi"]; !p.GetInvited() || p.GetInvitedAt().AsTime().Format("2006-01-02") != "2026-09-15" || p.Undeliverable {
		t.Errorf("Carla: %v", p)
	}
	if p := all["Thomas Zaugg"]; !p.GetUndeliverable() || p.InvitedAt != nil {
		t.Errorf("Thomas: %v", p)
	}
	open := count(func(p *corev1.PersonWithoutAccount) bool { return p.Invited && !p.Undeliverable && p.InvitedAt != nil })
	if refused := count(func(p *corev1.PersonWithoutAccount) bool { return p.Undeliverable }); open != 16 || refused != 2 || len(all) != 19 {
		t.Errorf("%d open, %d refused, %d in all", open, refused, len(all))
	}

	// A guardian added by hand waits too; a student whose address a guardian's account has is listed without an address of her own; the staff
	// have groups of their own, and a mother who is on the staff stands there once.
	if _, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(80), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: s.class("OS 8/9"), Email: "mirjam@example.ch",
		Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"}}}); err != nil {
		t.Fatal(err)
	}
	for i, role := range []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY} {
		if _, err := s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(81 + i), FirstName: "Nadia", LastName: role.String(),
			Email: strings.ToLower(role.String()) + "@example.ch", Locale: "it-CH", Roles: []corev1.Role{role}}); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(`UPDATE users SET roles = roles | $2 WHERE email = $1`, "jana.kovac@example.ch", int32(seed.Andrea.Roles))
	all = s.withoutAccount()
	if p := all["Milan Kovac"]; !p.GetNoOwnAddress() || p.Group != corev1.InvitationGroup_INVITATION_GROUP_STUDENTS {
		t.Errorf("Milan: %v", p)
	}
	for name, group := range map[string]corev1.InvitationGroup{"Nadia ROLE_TEACHER": corev1.InvitationGroup_INVITATION_GROUP_TEACHERS,
		"Nadia ROLE_SECRETARY": corev1.InvitationGroup_INVITATION_GROUP_STAFF, "Jana Kovac": corev1.InvitationGroup_INVITATION_GROUP_STAFF} {
		if p := all[name]; p.GetGroup() != group || p.NoOwnAddress || p.Invited {
			t.Errorf("%s: %v", name, p)
		}
	}
	// The dashboard counts the same people.
	dashboard, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
	if n := count(func(p *corev1.PersonWithoutAccount) bool { return !p.Invited }); err != nil || int(dashboard.GetNotInvited()) != n || n != 5 {
		t.Errorf("not invited: %d, the dashboard says %d, %v", n, dashboard.GetNotInvited(), err)
	}

	helene, heleneUser := s.guardian("helene.favre@example.ch")
	invite := func(n int, want int32) {
		t.Helper()
		got, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(n), Ids: []string{helene}})
		if err != nil || got.GetSent() != want {
			t.Fatalf("sent %v, %v", got, err)
		}
		if _, err := runner.RunDue(bg); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 2 { // invited, and once more
		s.clock.Advance(auth.InvitationTTL)
		invite(90+n, 1)
		if p := s.withoutAccount()["Hélène Favre"]; !p.GetInvited() || !p.GetInvitedAt().AsTime().Equal(s.clock.Now()) || !s.person(helene).GetAccount().GetInvitedAt().AsTime().Equal(s.clock.Now()) {
			t.Errorf("Hélène after %d: %v", n+1, p)
		}
	}
	if n := s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, heleneUser); n != 1 {
		t.Errorf("%d links, the old one stops working", n)
	}
	s.exec(`DELETE FROM invitations WHERE user_id = $1::uuid`, heleneUser)
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, heleneUser)
	if p := s.withoutAccount()["Hélène Favre"]; p != nil || s.person(helene).GetAccount().GetInvitedAt() != nil {
		t.Errorf("Hélène has an account: %v", p)
	}
	invite(92, 0)
	if a := s.person(s.student("Ben", "Aeschlimann")).GetAccount(); a.GetInvitedAt() != nil {
		t.Errorf("Ben's account: %v", a)
	}
}

// UJ-17.S16 (Go): the mail server refuses an address; the office corrects it and invites again.
func TestUndeliverableAddress(t *testing.T) {
	s := newSite(t)
	box := testfx.NewMailbox(t, s.clock)
	runner := s.withMail(box)
	ctx, bg := s.as("UP-09"), context.Background()
	besim, besimUser := s.guardian("besim.berisha@example.ch")
	dashboard := func() int32 {
		t.Helper()
		d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return d.GetUndeliverable()
	}
	if got := dashboard(); got != 2 {
		t.Fatalf("dashboard: %d undeliverable", got)
	}
	events := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, people.EventType, besimUser)

	// His invitation is sent again; the server answers 550.
	if _, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(100), Ids: []string{besim}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	// The mail server refuses the address (the job's side of a hard bounce is tested in
	// internal/core/auth against a local SMTP server that answers 550): what the job records.
	if err := people.MarkUndeliverable(bg, s.pool, s.clock.Now(), besimUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `DELETE FROM invitations WHERE user_id = $1::uuid`, besimUser); err != nil {
		t.Fatal(err)
	}
	if err := people.InvitationDelivery(bg, s.pool, s.clock.Now(), besimUser); err != nil {
		t.Fatal(err)
	}
	if got := s.person(besim).GetAccount().GetStatus(); got != corev1.PersonStatus_PERSON_STATUS_UNDELIVERABLE {
		t.Fatalf("Besim: %s", got)
	}
	if n := s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, besimUser); n != 0 {
		t.Errorf("%d links of an unsent invitation", n)
	}
	if got := dashboard(); got != 3 {
		t.Errorf("dashboard: %d undeliverable", got)
	}
	if p := s.withoutAccount()["Besim Berisha"]; !p.GetInvited() || !p.GetUndeliverable() || p.GetInvitedAt() != nil {
		t.Errorf("Besim in the list: %v", p)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, people.EventType, besimUser) - events; n != 2 {
		t.Errorf("%d live events (the invitation and the bounce)", n)
	}
	// The people list shows him under E-Mail unzustellbar.
	list, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_GUARDIAN,
		Status: corev1.PersonStatus_PERSON_STATUS_UNDELIVERABLE, Limit: 10})
	if err != nil || strings.Join(names(list.GetRows()), ",") != "Besim Berisha,Agim Ramadani,Thomas Zaugg" {
		t.Fatalf("undeliverable: %v, %v", names(list.GetRows()), err)
	}
	// Nobody invites him until the address is corrected.
	skipped, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(101), Ids: []string{besim}})
	if err != nil || skipped.GetSent() != 0 || skipped.GetSkipped()[0].GetReason() != people.SkipUndeliverable {
		t.Fatalf("invited: %v, %v", skipped, err)
	}

	carla, _ := s.guardian("carla.bianchi@example.ch")
	// An active account whose address was refused once is not corrected here (its owner signs in).
	mirjam, mirjamUser := s.guardian("mirjam@example.ch")
	if err := people.MarkUndeliverable(bg, s.pool, s.clock.Now(), mirjamUser); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, id, email string
		want            codes.Code
		message         string
	}{
		{"an address that was not refused", carla, "carla.b@example.ch", codes.FailedPrecondition, "deliverable"},
		{"an active account", mirjam, "mirjam.k@example.ch", codes.FailedPrecondition, "deliverable"},
		{"another account's address", besim, "mirjam@example.ch", codes.AlreadyExists, "email"},
		{"no address", besim, "besim", codes.InvalidArgument, "email"},
		{"no person", "x", "b@example.ch", codes.NotFound, ""},
		{"no account", s.student("Ben", "Aeschlimann"), "b@example.ch", codes.FailedPrecondition, "no_account"},
	} {
		_, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(102), Id: tc.id, Email: tc.email})
		if code(err) != tc.want || (tc.message != "" && status.Convert(err).Message() != tc.message) {
			t.Errorf("%s: %v, want %s %s", tc.name, err, tc.want, tc.message)
		}
	}

	// Corrected: not invited again, counted no more.
	if _, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(104), Id: besim, Email: " B.Berisha@example.ch "}); err != nil {
		t.Fatal(err)
	}
	if got := s.person(besim).GetAccount(); got.GetStatus() != corev1.PersonStatus_PERSON_STATUS_NOT_INVITED || got.GetInvitedAt() != nil {
		t.Fatalf("Besim after the correction: %v", got)
	}
	if got := dashboard(); got != 2 {
		t.Errorf("dashboard after the correction: %d", got)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'EMAIL_CORRECTED' AND subject_id = $1::uuid
		AND before_value = 'besim.berisha@example.ch' AND after_value = 'b.berisha@example.ch'`, besim); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	if p := s.withoutAccount()["Besim Berisha"]; p == nil || p.Invited || p.Undeliverable || p.Email != "b.berisha@example.ch" {
		t.Errorf("Besim corrected in the list: %v", p)
	}
	// The next invitation reaches him at the new address.
	again, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(105), Ids: []string{besim}})
	if err != nil || again.GetSent() != 1 {
		t.Fatalf("invited again: %v, %v", again, err)
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if got := len(box.To(t, "b.berisha@example.ch")); got != 1 {
		t.Errorf("%d mails to the corrected address", got)
	}
	if got := s.person(besim).GetAccount().GetStatus(); got != corev1.PersonStatus_PERSON_STATUS_INVITED {
		t.Errorf("Besim invited again: %s", got)
	}
	// He accepts: a refusal recorded for his account is over.
	if err := people.MarkUndeliverable(bg, s.pool, s.clock.Now(), besimUser); err != nil {
		t.Fatal(err)
	}
	if err := people.InvitationAccepted(bg, s.pool, s.clock.Now(), besimUser); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM email_delivery_status WHERE user_id = $1::uuid AND status = 'REJECTED'`, besimUser); n != 0 {
		t.Errorf("%d refusals after the acceptance", n)
	}

}

// A student's refused address is her contact address too: the correction changes both.
func TestCorrectEmail_student(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-12"), context.Background()
	luca := s.student("Luca", "Bianchi")
	lucaUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, luca)
	if err := people.MarkUndeliverable(bg, s.pool, s.clock.Now(), lucaUser); err != nil {
		t.Fatal(err)
	}
	if got := s.person(luca).GetAccount().GetStatus(); got != corev1.PersonStatus_PERSON_STATUS_UNDELIVERABLE {
		t.Fatalf("Luca: %s", got)
	}
	if _, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(110), Id: luca, Email: "luca.b@example.ch"}); err != nil {
		t.Fatal(err)
	}
	p := s.person(luca)
	if p.GetEmail() != "luca.b@example.ch" || p.GetSignInEmail() != "luca.b@example.ch" || p.GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_NOT_INVITED {
		t.Errorf("Luca: %s, %s, %s", p.GetEmail(), p.GetSignInEmail(), p.GetAccount().GetStatus())
	}
	if a := s.withoutAccount()["Luca Bianchi"]; a == nil || a.Invited || a.NoOwnAddress || a.Email != "luca.b@example.ch" {
		t.Errorf("Luca waits for an invitation: %v", a)
	}
	if _, err := s.svc.CorrectEmail(bg, &corev1.CorrectEmailRequest{IdempotencyKey: key(111), Id: luca, Email: "x@example.ch"}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// On the public demo the corrected address must be on its mail domain too.
func TestCorrectEmail_demoDomain(t *testing.T) {
	s := newSiteOn(t, "demo.example.org")
	thomas, _ := s.guardian("thomas.zaugg@example.ch")
	_, err := s.svc.CorrectEmail(s.as("UP-09"), &corev1.CorrectEmailRequest{IdempotencyKey: key(120), Id: thomas, Email: "thomas@example.ch"})
	if code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "mail_domain:demo.example.org" {
		t.Errorf("another domain: %v", err)
	}
}

func TestInvitations_databaseDown(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	carla, _ := s.guardian("carla.bianchi@example.ch")
	s.pool.Close()
	for name, call := range map[string]func() error{
		"GetInvitations": func() error { _, err := s.svc.GetInvitations(ctx, &corev1.GetInvitationsRequest{}); return err },
		"CorrectEmail": func() error {
			_, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(131), Id: carla, Email: "c@example.ch"})
			return err
		},
	} {
		if err := call(); code(err) != codes.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The refused address of a guardian and of a staff member is corrected.
func TestCorrectEmail_guardianAndStaff(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	helene, heleneUser := s.guardian("helene.favre@example.ch")
	staff, err := s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(160), FirstName: "Nadia", LastName: "Roethlisberger",
		Email: "nadia.r@example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_SECRETARY}})
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct{ id, user, email string }{
		{helene, heleneUser, "h.favre@example.ch"},
		{staff.GetId(), staff.GetId(), "n.r@example.ch"},
	} {
		if err := people.MarkUndeliverable(bg, s.pool, s.clock.Now(), c.user); err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(161 + i), Id: c.id, Email: c.email}); err != nil {
			t.Fatal(err)
		}
		if got := s.id(`SELECT email::text FROM users WHERE user_id = $1::uuid`, c.user); got != c.email {
			t.Errorf("address: %s", got)
		}
	}
}
