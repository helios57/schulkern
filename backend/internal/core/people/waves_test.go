package people_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Invitation waves (slice 1A.7; UJ-17.S14, S15, S16, E11; REQ-CUST-GOV-009, REQ-CUST-COMM-010,
// REQ-TECH-DB-007).

// withMail gives the service the job runner and the auth jobs that mail the invitations, through box.
func (s *site) withMail(box *testfx.Mailbox) (*jobs.Runner, *auth.Service) {
	runner := jobs.NewRunner(s.pool, s.clock, quietLog())
	s.svc.Attach(box, runner, nil)
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"})
	sessions.Register(runner)
	sessions.OnInvitationUndeliverable(people.InvitationUndeliverable)
	sessions.OnInvitationAccepted(people.InvitationAccepted)
	s.svc.OnInvitationPreview(sessions.InvitationPreview)
	return runner, sessions
}

func (s *site) invitations() *corev1.GetInvitationsResponse {
	s.t.Helper()
	out, err := s.svc.GetInvitations(s.as("UP-12"), &corev1.GetInvitationsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func waveByNumber(out *corev1.GetInvitationsResponse, n int32) *corev1.InvitationWave {
	for _, w := range out.GetWaves() {
		if w.GetNumber() == n {
			return w
		}
	}
	return nil
}

// UJ-17.S14 (Go): who waits, the preview per language, a new wave and its row.
func TestInvitationWaves(t *testing.T) {
	s := newSite(t)
	runner, _ := s.withMail(testfx.NewMailbox(t, s.clock))
	bg := context.Background()

	out := s.invitations()
	// The seed: Hélène waits; waves 2 and 1 as the UJ-17 preconditions have them.
	if len(out.GetWaiting()) != 1 || out.GetWaiting()[0].GetName() != "Hélène Favre" ||
		out.GetWaiting()[0].GetGroup() != corev1.InvitationGroup_INVITATION_GROUP_GUARDIANS || out.GetWaiting()[0].GetLocale() != "fr-CH" {
		t.Fatalf("waiting: %v", out.GetWaiting())
	}
	if out.GetNextWave() != 3 || len(out.GetWaves()) != 2 || out.GetWaves()[0].GetNumber() != 2 {
		t.Fatalf("waves: next %d, %v", out.GetNextWave(), out.GetWaves())
	}
	first := waveByNumber(out, 1)
	if first.GetSent() != 117 || first.GetAccepted() != 100 || first.GetOpen() != 15 || first.GetUndeliverable() != 2 || first.GetResent() {
		t.Errorf("wave 1: %v", first)
	}
	if g := first.GetGroups(); len(g) != 3 || g[0] != corev1.InvitationGroup_INVITATION_GROUP_STUDENTS {
		t.Errorf("wave 1 groups: %v", g)
	}
	if second := waveByNumber(out, 2); second.GetSent() != 1 || second.GetAccepted() != 1 ||
		second.GetGroups()[0] != corev1.InvitationGroup_INVITATION_GROUP_STAFF {
		t.Errorf("wave 2: %v", second)
	}
	if len(out.GetPreviews()) != 1 || out.GetPreviews()[0].GetLocale() != "fr-CH" ||
		out.GetPreviews()[0].GetSubject() != "Invitation à Spiel-Schule" || !strings.HasPrefix(out.GetPreviews()[0].GetText(), "Bonjour Hélène") ||
		!strings.Contains(out.GetPreviews()[0].GetText(), "https://schule.example.ch/invite#…") {
		t.Errorf("previews: %v", out.GetPreviews())
	}

	// A guardian added by hand waits too, in German; a student whose address a guardian's account
	// has is listed without an address of her own.
	class := s.class("OS 8/9")
	created, err := s.svc.CreateStudent(s.as("UP-09"), &corev1.CreateStudentRequest{IdempotencyKey: key(80), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: class, Email: "mirjam@example.ch",
		Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"}}})
	if err != nil {
		t.Fatal(err)
	}
	out = s.invitations()
	var milan, jana *corev1.WaitingPerson
	for _, w := range out.GetWaiting() {
		switch w.GetName() {
		case "Milan Kovac":
			milan = w
		case "Jana Kovac":
			jana = w
		}
	}
	if milan == nil || !milan.GetNoOwnAddress() || milan.GetGroup() != corev1.InvitationGroup_INVITATION_GROUP_STUDENTS || milan.GetId() != created.GetId() {
		t.Fatalf("Milan: %v", milan)
	}
	if jana == nil || jana.GetNoOwnAddress() || jana.GetEmail() != "jana.kovac@example.ch" {
		t.Fatalf("Jana: %v", jana)
	}
	if len(out.GetPreviews()) != 2 || out.GetPreviews()[0].GetLocale() != "de-CH" || !strings.HasPrefix(out.GetPreviews()[0].GetText(), "Hallo Jana") {
		t.Errorf("previews: %v", out.GetPreviews())
	}

	// Wave 3: Jana and Hélène; Milan is left out and nothing fails.
	helene, _ := s.guardian("helene.favre@example.ch")
	sent, err := s.svc.InvitePeople(s.as("UP-09"), &corev1.InvitePeopleRequest{IdempotencyKey: key(81), Ids: []string{jana.GetId(), helene, milan.GetId()}})
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetSent() != 2 || sent.GetWave() != 3 || len(sent.GetSkipped()) != 1 || sent.GetSkipped()[0].GetReason() != people.SkipSharedEmail {
		t.Fatalf("sent: %v", sent)
	}
	out = s.invitations()
	third := waveByNumber(out, 3)
	if third.GetSent() != 2 || third.GetOpen() != 2 || third.GetAccepted() != 0 ||
		len(third.GetGroups()) != 1 || third.GetGroups()[0] != corev1.InvitationGroup_INVITATION_GROUP_GUARDIANS ||
		!third.GetSentAt().AsTime().Equal(s.clock.Now()) {
		t.Errorf("wave 3: %v", third)
	}
	if out.GetNextWave() != 4 || len(out.GetWaiting()) != 1 || out.GetWaiting()[0].GetName() != "Milan Kovac" {
		t.Errorf("after the wave: next %d, waiting %v", out.GetNextWave(), out.GetWaiting())
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM email_delivery_status WHERE status = 'SENT'`); n != 2 {
		t.Errorf("%d deliveries recorded", n)
	}
	// A wave of nobody is no wave.
	none, err := s.svc.InvitePeople(s.as("UP-09"), &corev1.InvitePeopleRequest{IdempotencyKey: key(82), Ids: []string{milan.GetId()}})
	if err != nil || none.GetSent() != 0 || none.GetWave() != 0 {
		t.Fatalf("nobody: %v, %v", none, err)
	}
	if n := s.count(`SELECT count(*) FROM invitation_waves`); n != 3 {
		t.Errorf("%d waves", n)
	}

	// Hélène accepts: her wave counts her as accepted, and her person page names the dates.
	_, heleneUser := s.guardian("helene.favre@example.ch")
	if err := people.InvitationAccepted(bg, s.pool, s.clock.Now(), heleneUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, heleneUser); err != nil {
		t.Fatal(err)
	}
	if third := waveByNumber(s.invitations(), 3); third.GetAccepted() != 1 || third.GetOpen() != 1 {
		t.Errorf("wave 3 after an acceptance: %v", third)
	}
	account := s.person(helene).GetAccount()
	if account.GetWave() != 3 || !account.GetInvitedAt().AsTime().Equal(s.clock.Now()) || !account.GetAcceptedAt().AsTime().Equal(s.clock.Now()) {
		t.Errorf("Hélène's account: %v", account)
	}
	// Mirjam accepted wave 1 two days after it left; Ben has no account and no wave.
	mirjam, _ := s.guardian("mirjam@example.ch")
	if a := s.person(mirjam).GetAccount(); a.GetWave() != 1 || a.GetAcceptedAt().AsTime().Sub(a.GetInvitedAt().AsTime()).Hours() != 48 {
		t.Errorf("Mirjam's account: %v", a)
	}
	if a := s.person(s.student("Ben", "Aeschlimann")).GetAccount(); a.GetWave() != 0 || a.GetInvitedAt() != nil {
		t.Errorf("Ben's account: %v", a)
	}
}

// UJ-17.S15 (Go): the open invitations of a wave are sent again; the refused addresses are left out.
func TestResendInvitations(t *testing.T) {
	s := newSite(t)
	box := testfx.NewMailbox(t, s.clock)
	runner, _ := s.withMail(box)
	ctx, bg := s.as("UP-09"), context.Background()
	first := waveByNumber(s.invitations(), 1)
	carla, carlaUser := s.guardian("carla.bianchi@example.ch")
	if _, err := s.pool.Exec(bg, `INSERT INTO invitations (user_id, token_hash, created_at, expires_at) VALUES ($1::uuid, '\x01', $2, $3)`,
		carlaUser, s.clock.Now(), s.clock.Now().Add(auth.InvitationTTL)); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(auth.InvitationTTL)

	out, err := s.svc.ResendInvitations(ctx, &corev1.ResendInvitationsRequest{IdempotencyKey: key(90), WaveId: first.GetId()})
	if err != nil {
		t.Fatal(err)
	}
	if out.GetSent() != 15 || out.GetUndeliverable() != 2 {
		t.Fatalf("resent: %v", out)
	}
	if w := waveByNumber(s.invitations(), 1); !w.GetResent() || w.GetOpen() != 15 || w.GetAccepted() != 100 {
		t.Errorf("wave 1 after the resend: %v", w)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'INVITATION_SENT' AND before_value = 'INVITED'`); n != 15 {
		t.Errorf("%d audit rows", n)
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	// Carla's old link is gone; her new one works 7 days from now.
	mails := box.To(t, "carla.bianchi@example.ch")
	if len(mails) != 1 || s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid AND token_hash = '\x01'`, carlaUser) != 0 ||
		s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid AND expires_at = $2`, carlaUser, s.clock.Now().Add(auth.InvitationTTL)) != 1 {
		t.Fatalf("Carla: %d mails, invitations %d", len(mails), s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, carlaUser))
	}
	// Nothing to the refused addresses and nothing to who accepted.
	for _, email := range []string{"thomas.zaugg@example.ch", "agim.ramadani@example.ch", "mirjam@example.ch"} {
		if got := len(box.To(t, email)); got != 0 {
			t.Errorf("%d mails to %s", got, email)
		}
	}
	// "Erneut gesendet" lasts as long as the new links.
	s.clock.Advance(auth.InvitationTTL)
	if w := waveByNumber(s.invitations(), 1); w.GetResent() {
		t.Errorf("wave 1 a week after the resend: %v", w)
	}

	// One person: Carla again (she keeps her wave); Mirjam has nothing open.
	one, err := s.svc.ResendInvitations(ctx, &corev1.ResendInvitationsRequest{IdempotencyKey: key(91), PersonId: carla})
	if err != nil || one.GetSent() != 1 {
		t.Fatalf("Carla: %v, %v", one, err)
	}
	if a := s.person(carla).GetAccount(); a.GetWave() != 1 || !a.GetInvitedAt().AsTime().Equal(s.clock.Now()) {
		t.Errorf("Carla's account: %v", a)
	}
	mirjam, _ := s.guardian("mirjam@example.ch")
	thomas, _ := s.guardian("thomas.zaugg@example.ch")
	for _, tc := range []struct {
		name string
		req  *corev1.ResendInvitationsRequest
		want codes.Code
	}{
		{"accepted", &corev1.ResendInvitationsRequest{PersonId: mirjam}, codes.FailedPrecondition},
		{"refused", &corev1.ResendInvitationsRequest{PersonId: thomas}, codes.FailedPrecondition},
		{"no account", &corev1.ResendInvitationsRequest{PersonId: s.student("Ben", "Aeschlimann")}, codes.FailedPrecondition},
		{"unknown person", &corev1.ResendInvitationsRequest{PersonId: "x"}, codes.NotFound},
		{"unknown wave", &corev1.ResendInvitationsRequest{WaveId: "00000000-0000-7000-8000-000000000000"}, codes.NotFound},
		{"no wave ID", &corev1.ResendInvitationsRequest{WaveId: "x"}, codes.NotFound},
		{"neither", &corev1.ResendInvitationsRequest{}, codes.InvalidArgument},
		{"both", &corev1.ResendInvitationsRequest{WaveId: first.GetId(), PersonId: carla}, codes.InvalidArgument},
	} {
		tc.req.IdempotencyKey = key(92)
		if _, err := s.svc.ResendInvitations(ctx, tc.req); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", tc.name, err, tc.want)
		}
	}
	if _, err := s.svc.ResendInvitations(bg, &corev1.ResendInvitationsRequest{IdempotencyKey: key(93), PersonId: carla}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// UJ-17.S16 (Go): the mail server refuses an address; the office corrects it and invites again.
func TestUndeliverableAddress(t *testing.T) {
	s := newSite(t)
	box := testfx.NewMailbox(t, s.clock)
	runner, _ := s.withMail(box)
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
	if _, err := s.svc.ResendInvitations(ctx, &corev1.ResendInvitationsRequest{IdempotencyKey: key(100), PersonId: besim}); err != nil {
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
	if err := people.InvitationUndeliverable(bg, s.pool, s.clock.Now(), besimUser); err != nil {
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
	if w := waveByNumber(s.invitations(), 1); w.GetUndeliverable() != 3 || w.GetOpen() != 14 {
		t.Errorf("wave 1: %v", w)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, people.EventType, besimUser) - events; n != 2 {
		t.Errorf("%d live events (the resend and the bounce)", n)
	}
	// The people list shows him under E-Mail unzustellbar; the list of who waits does not.
	list, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_GUARDIAN,
		Status: corev1.PersonStatus_PERSON_STATUS_UNDELIVERABLE, Limit: 10})
	if err != nil || strings.Join(names(list.GetRows()), ",") != "Besim Berisha,Agim Ramadani,Thomas Zaugg" {
		t.Fatalf("undeliverable: %v, %v", names(list.GetRows()), err)
	}
	// A wave from the people list leaves him out until the address is corrected.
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

	// Corrected: not invited again, out of wave 1, counted no more.
	if _, err := s.svc.CorrectEmail(ctx, &corev1.CorrectEmailRequest{IdempotencyKey: key(104), Id: besim, Email: " B.Berisha@example.ch "}); err != nil {
		t.Fatal(err)
	}
	if got := s.person(besim).GetAccount(); got.GetStatus() != corev1.PersonStatus_PERSON_STATUS_NOT_INVITED || got.GetWave() != 0 {
		t.Fatalf("Besim after the correction: %v", got)
	}
	if got := dashboard(); got != 2 {
		t.Errorf("dashboard after the correction: %d", got)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'EMAIL_CORRECTED' AND subject_id = $1::uuid
		AND before_value = 'besim.berisha@example.ch' AND after_value = 'b.berisha@example.ch'`, besim); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// The next wave reaches him at the new address.
	again, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(105), Ids: []string{besim}})
	if err != nil || again.GetSent() != 1 || again.GetWave() != 3 {
		t.Fatalf("invited again: %v, %v", again, err)
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if got := len(box.To(t, "b.berisha@example.ch")); got != 1 {
		t.Errorf("%d mails to the corrected address", got)
	}
	if got := s.person(besim).GetAccount().GetStatus(); got != corev1.PersonStatus_PERSON_STATUS_INVITED {
		t.Errorf("Besim after wave 3: %s", got)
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
		"ResendInvitations": func() error {
			_, err := s.svc.ResendInvitations(ctx, &corev1.ResendInvitationsRequest{IdempotencyKey: key(130), PersonId: carla})
			return err
		},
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

// Teachers and the other staff wait in groups of their own; a wave names the groups it reached.
func TestInvitationWaves_staffGroups(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	var ids []string
	for i, role := range []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY} {
		out, err := s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(140 + i), FirstName: "Nadia", LastName: role.String(),
			Email: strings.ToLower(role.String()) + "@example.ch", Locale: "it-CH", Roles: []corev1.Role{role}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.GetId())
	}
	out := s.invitations()
	groups := map[string]corev1.InvitationGroup{}
	for _, w := range out.GetWaiting() {
		groups[w.GetId()] = w.GetGroup()
	}
	if groups[ids[0]] != corev1.InvitationGroup_INVITATION_GROUP_TEACHERS || groups[ids[1]] != corev1.InvitationGroup_INVITATION_GROUP_STAFF {
		t.Fatalf("groups: %v", groups)
	}
	// Without a preview renderer the page shows none.
	if len(out.GetPreviews()) != 0 {
		t.Errorf("previews: %v", out.GetPreviews())
	}
	sent, err := s.svc.InvitePeople(ctx, &corev1.InvitePeopleRequest{IdempotencyKey: key(150), Ids: ids})
	if err != nil || sent.GetSent() != 2 {
		t.Fatalf("sent: %v, %v", sent, err)
	}
	third := waveByNumber(s.invitations(), 3)
	if g := third.GetGroups(); len(g) != 2 || g[0] != corev1.InvitationGroup_INVITATION_GROUP_TEACHERS || g[1] != corev1.InvitationGroup_INVITATION_GROUP_STAFF {
		t.Errorf("wave 3 groups: %v", g)
	}
}

// SeedWave writes a past wave: who is active accepted it.
func TestSeedWave(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	_, carla := s.guardian("carla.bianchi@example.ch")
	_, mirjam := s.guardian("mirjam@example.ch")
	sent, accepted := s.clock.Now().Add(-72*time.Hour), s.clock.Now().Add(-24*time.Hour)
	n, err := people.SeedWave(bg, s.pool, sent, accepted, "", []people.Group{people.GroupGuardians}, []string{carla, mirjam})
	if err != nil || n != 3 {
		t.Fatalf("wave %d, %v", n, err)
	}
	w := waveByNumber(s.invitations(), 3)
	if w.GetSent() != 2 || w.GetAccepted() != 1 || w.GetOpen() != 1 || !w.GetSentAt().AsTime().Equal(sent) {
		t.Errorf("wave 3: %v", w)
	}
}

// Without a database every read and write of the waves fails with an error, never a panic.
func TestWaves_databaseDown(t *testing.T) {
	s := newSite(t)
	bg, now := context.Background(), s.clock.Now()
	actor := people.Actor{}
	s.pool.Close()
	for name, call := range map[string]func() error{
		"ListWaiting": func() error { _, err := people.ListWaiting(bg, s.pool, today); return err },
		"ListWaves":   func() error { _, err := people.ListWaves(bg, s.pool, now); return err },
		"NextWave":    func() error { _, err := people.NextWave(bg, s.pool); return err },
		"ResendWave": func() error {
			_, err := people.ResendWave(bg, s.pool, now, actor, "00000000-0000-7000-8000-000000000000")
			return err
		},
		"SeedWave": func() error {
			_, err := people.SeedWave(bg, s.pool, now, now, "", nil, nil)
			return err
		},
		"MarkUndeliverable": func() error {
			return people.MarkUndeliverable(bg, s.pool, now, "00000000-0000-7000-8000-000000000000")
		},
		"InvitationAccepted": func() error {
			return people.InvitationAccepted(bg, s.pool, now, "00000000-0000-7000-8000-000000000000")
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s without a database", name)
		}
	}
}

// A record added by hand and a staff member keep no correction of a refused address: the roster
// sync never matches them by address.
func TestCorrectEmail_manualAndStaffKeepNoCorrection(t *testing.T) {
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
	if n := s.count(`SELECT count(*) FROM field_overrides WHERE field = 'email'`); n != 0 {
		t.Errorf("%d corrections stored", n)
	}
}
