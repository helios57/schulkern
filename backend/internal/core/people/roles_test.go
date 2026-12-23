package people_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-01.S11 (Go): the school admin adds Sekretariat to Petra Lang. Her sessions and their WebSocket
// tickets are deleted in the change's transaction, her sockets are closed after the commit, her
// live streams are revised (AuthzFactsChanged), one audit row holds before and after, and she gets
// the email "Rollen geändert" with before → after and who changed them. Nobody else's session ends.
func TestSetRoles(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	var ended []string
	var revised [][]string
	hub := events.NewHub()
	streams := events.NewService(s.pool, hub)
	s.svc.Attach(box, runner, func(ids []string) { ended = append(ended, ids...) }).OnFactsChanged(func(ids []string) {
		revised = append(revised, ids)
		streams.FactsChanged(bg, ids)
	})
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: clk, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"})
	sessions.Register(runner)
	run := func() {
		t.Helper()
		if _, err := runner.RunDue(bg); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func(email string) string {
		t.Helper()
		if err := sessions.RequestLink(bg, email); err != nil {
			t.Fatal(err)
		}
		run()
		link := box.To(t, email)[0].Text
		token := link[strings.Index(link, "#")+1:][:43]
		id, _, err := sessions.ConfirmLink(bg, token)
		if err != nil {
			t.Fatal(err)
		}
		// A ticket of the session, as POST /auth/ws-ticket stores it.
		if _, err := s.pool.Exec(bg, `INSERT INTO auth_ws_tickets (ticket_hash, session_id, roles, created_at, expires_at)
			VALUES (sha256(gen_random_uuid()::text::bytea), $1::uuid, 4, $2, $3)`, id.SessionID, clk.Now(), clk.Now().Add(auth.TicketTTL)); err != nil {
			t.Fatal(err)
		}
		return id.SessionID
	}
	const petraEmail = "petra.lang@example.ch"
	petra := s.id(`SELECT user_id::text FROM users WHERE email = $1`, petraEmail)
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	// Petra has two tabs' worth of sessions (two devices), Lukas one; each holds a live stream.
	tabs := []string{signIn(petraEmail), signIn(petraEmail)}
	other := signIn("lukas.meier@example.ch")
	petraStream, _ := hub.SubscribeAs(events.Owner{UserID: petra, SessionID: tabs[0]}, []string{events.UserScope(petra)})
	lukasStream, _ := hub.SubscribeAs(events.Owner{UserID: lukas, SessionID: other}, []string{events.UserScope(lukas)})
	defer hub.Unsubscribe(lukasStream)

	req := &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}}
	if _, err := s.setRoles(ctx, req); err != nil {
		t.Fatal(err)
	}
	slices.Sort(ended)
	slices.Sort(tabs)
	if !slices.Equal(ended, tabs) {
		t.Fatalf("ended sessions %v, want %v", ended, tabs)
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, petra); n != 0 {
		t.Fatalf("%d sessions of Petra left", n)
	}
	if n := s.count(`SELECT count(*) FROM auth_ws_tickets t JOIN auth_sessions a USING (session_id) WHERE a.user_id = $1::uuid`, lukas); n != 1 {
		t.Fatalf("Lukas's ticket: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM auth_ws_tickets`); n != 1 {
		t.Fatalf("%d tickets left, want Lukas's only", n)
	}
	if len(revised) != 1 || !slices.Equal(revised[0], []string{petra}) || !hub.Revoked(petraStream) || hub.Revoked(lukasStream) {
		t.Fatalf("revised %v; Petra's stream revoked %v, Lukas's %v", revised, hub.Revoked(petraStream), hub.Revoked(lukasStream))
	}
	if got := s.person(petra).GetRoles(); !slices.Equal(got, []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}) {
		t.Fatalf("roles %v", got)
	}
	var before, after string
	if err := s.pool.QueryRow(bg, `SELECT before_value, after_value FROM admin_audit_log WHERE action = 'ROLES_CHANGED' AND subject_id = $1::uuid`,
		petra).Scan(&before, &after); err != nil || before != "TEACHER" || after != "TEACHER,SECRETARY" {
		t.Fatalf("audit %q → %q: %v", before, after, err)
	}
	run()
	mails := box.To(t, petraEmail)
	if len(mails) != 3 || mails[0].Subject != "Rollen geändert" {
		t.Fatalf("mails %v", mails)
	}
	for _, want := range []string{"Hallo Petra", "Rollen: Lehrperson → Lehrperson, Sekretariat", "Geändert von Karin Tobler.", "Melde dich neu an"} {
		if !strings.Contains(mails[0].Text, want) {
			t.Errorf("the mail lacks %q:\n%s", want, mails[0].Text)
		}
	}

	// The same request again, and the same roles again: nothing more happens.
	if _, err := s.setRoles(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.IdempotencyKey = key(2)
	if _, err := s.setRoles(ctx, req); err != nil {
		t.Fatal(err)
	}
	run()
	if n := len(box.To(t, petraEmail)); n != 3 || len(revised) != 1 || s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ROLES_CHANGED'`) != 1 {
		t.Fatalf("a repeated change: %d mails, %d revisions", n, len(revised))
	}

	// The whole set counts: the kitchen, which is not named, goes. In French.
	if _, err := s.pool.Exec(bg, `UPDATE users SET roles = roles | $2, preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, petra,
		int32(authz.RoleKitchenStaff)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(3), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_SCHOOL_ADMIN}}); err != nil {
		t.Fatal(err)
	}
	run()
	if got := s.person(petra).GetRoles(); !slices.Equal(got, []corev1.Role{corev1.Role_ROLE_SCHOOL_ADMIN}) {
		t.Fatalf("roles %v", got)
	}
	if fr := box.To(t, petraEmail)[0]; fr.Subject != "Rôles modifiés" || !strings.Contains(fr.Text, "Rôles : Enseignant·e, Secrétariat, Cuisine → Direction") {
		t.Fatalf("French mail: %s\n%s", fr.Subject, fr.Text)
	}

	// Refusals: no role, another role, the own roles, a student, a guardian, an unknown ID, the secretary.
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	guardian, _ := s.guardian("mirjam@example.ch")
	teacher := []corev1.Role{corev1.Role_ROLE_TEACHER}
	n := 10
	for name, c := range map[string]struct {
		ctx   context.Context
		id    string
		roles []corev1.Role
		want  codes.Code
		msg   string
	}{
		"no role":     {ctx, lukas, nil, codes.InvalidArgument, "roles"},
		"guardian":    {ctx, lukas, []corev1.Role{corev1.Role_ROLE_GUARDIAN}, codes.InvalidArgument, "roles"},
		"unknown":     {ctx, lukas, []corev1.Role{corev1.Role(99)}, codes.InvalidArgument, "roles"},
		"own":         {ctx, karin, teacher, codes.FailedPrecondition, "self"},
		"student":     {ctx, s.nora(), teacher, codes.NotFound, ""},
		"guardian ID": {ctx, guardian, teacher, codes.NotFound, ""},
		"no person":   {ctx, key(77), teacher, codes.NotFound, ""},
		"a teacher":   {s.as("UP-04"), s.user("Andrea", "Brunner"), teacher, codes.PermissionDenied, ""},
		"no session":  {bg, lukas, teacher, codes.Unauthenticated, ""},
	} {
		n++
		_, err := s.setRoles(c.ctx, &corev1.SetRolesRequest{IdempotencyKey: key(n), Id: c.id, Roles: c.roles})
		if code(err) != c.want || (c.msg != "" && status.Convert(err).Message() != c.msg) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, lukas); n != 2 { // his, and the one the refused change was asked with
		t.Fatalf("Lukas's session after the refusals: %d", n)
	}
}

// A roles notice job that cannot be read, or whose account or actor is gone, ends without an error.
func TestRolesNotice_unreadableAndGone(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	s.svc.Attach(box, runner, nil)
	gone, lukas := key(40), s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	job := func(user, actor string, before, after byte) []byte {
		p := append([]byte{0x0a, byte(len(user))}, user...)
		p = append(p, 0x10, before, 0x18, after, 0x22, byte(len(actor)))
		return append(append(p, actor...), 0x2a, 0x00) // a field a later version added
	}
	for i, payload := range [][]byte{{0xff}, {0x0a, 0x03, 'a', 'b', 'c'}, {0x10, 0x04}, job(lukas, gone, 4, 0), {0x0a, 0x05, 'a'}, {0x10}, {0x22, 0x05},
		job(gone, lukas, 4, 12), job(lukas, gone, 4, 12)} {
		if err := jobs.Enqueue(bg, s.pool, clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: people.JobRolesNotice, Payload: payload,
			IdempotencyKey: key(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status <> 'DONE'`, people.JobRolesNotice); n != 0 {
		t.Fatalf("%d notice jobs not done", n)
	}
	// Only the last job mails: an actor who is gone is named by the school's name.
	mails := box.To(t, "lukas.meier@example.ch")
	if len(mails) != 1 || !strings.Contains(mails[0].Text, "Geändert von Spiel-Schule.") ||
		!strings.Contains(mails[0].Text, "Rollen: Lehrperson → Lehrperson, Sekretariat") {
		t.Fatalf("mails %v", mails)
	}
}

// Two school admins demote (or lock) each other at the same time: their transactions lock both
// rows in user_id order, so the second sees that it is no longer an admin and is refused. The
// school keeps an active school admin either way.
func TestSetRoles_twoAdminsDemoteEachOtherAtOnce(t *testing.T) {
	for _, lock := range []bool{false, true} {
		s := newSite(t)
		bg := context.Background()
		karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
		petra := s.id(`SELECT user_id::text FROM users WHERE email = 'petra.lang@example.ch'`)
		if _, err := s.pool.Exec(bg, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, petra, int32(authz.RoleSchoolAdmin)); err != nil {
			t.Fatal(err)
		}
		as := func(id string) context.Context {
			return session.WithPrincipal(bg, session.Principal{UserID: id, SessionID: openSession(t, s.pool, s.clock.Now(), id), Roles: authz.RoleTeacher | authz.RoleSchoolAdmin})
		}
		start := make(chan struct{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, pair := range [][2]string{{karin, petra}, {petra, karin}} {
			wg.Go(func() {
				<-start
				if lock {
					_, errs[i] = s.svc.LockAccount(as(pair[0]), &corev1.LockAccountRequest{IdempotencyKey: key(i + 1), Id: pair[1]})
				} else {
					_, errs[i] = s.setRoles(as(pair[0]), &corev1.SetRolesRequest{IdempotencyKey: key(i + 1), Id: pair[1],
						Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}})
				}
			})
		}
		close(start)
		wg.Wait()
		ok, denied := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case code(err) == codes.PermissionDenied && status.Convert(err).Message() == "not_admin",
				code(err) == codes.Unauthenticated && status.Convert(err).Message() == "no session":
				// The other change took her role before hers looked, or was through already and had ended her session.
				denied++
			default:
				t.Fatalf("lock %v: %v", lock, err)
			}
		}
		admins := s.count(`SELECT count(*) FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin))
		if ok != 1 || denied != 1 || admins != 1 {
			t.Fatalf("lock %v: %d changed, %d refused, %d active admins left", lock, ok, denied, admins)
		}
	}
}

// The last active school admin is never taken out (the guard under both commands).
func TestKeepAnAdmin_theLastOneStays(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if err := people.KeepAnAdmin(bg, tx, karin, s.clock.Now().AddDate(0, 0, -1)); !errors.Is(err, people.ErrLastAdmin) {
		t.Fatalf("the only admin: %v", err)
	}
	if err := people.KeepAnAdmin(bg, tx, lukas, s.clock.Now().AddDate(0, 0, -1)); err != nil {
		t.Fatalf("not an admin: %v", err)
	}
	if err := tx.Rollback(bg); err != nil {
		t.Fatal(err)
	}
	if err := people.KeepAnAdmin(bg, tx, lukas, s.clock.Now().AddDate(0, 0, -1)); err == nil {
		t.Fatal("a closed transaction answered")
	}
}

// An invitation job takes the invited account FOR SHARE and then, for invitations.invited_by, the
// inviter FOR KEY SHARE. A command that holds the inviting admin's row must not make the job wait:
// otherwise the job (holding the target) and the command (wanting the target) deadlock (40P01).
// Deterministic: the command's lock on the actor is open while the job runs and must finish.
func TestLockActorAnd_doesNotBlockAnInvitationJob(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	s.svc.Attach(box, runner, nil)
	auth.New(auth.Options{Pool: s.pool, Clock: clk, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"}).Register(runner)
	helene, _ := s.guardian("helene.favre@example.ch")
	if _, err := s.svc.InvitePeople(s.as("UP-09"), &corev1.InvitePeopleRequest{IdempotencyKey: key(60), Ids: []string{helene}}); err != nil {
		t.Fatal(err)
	}
	actor := s.id(`SELECT user_id::text FROM users WHERE email = $1`, "karin.tobler@example.ch")
	target := s.id(`SELECT user_id::text FROM users WHERE email = $1`, "helene.favre@example.ch")

	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg) //nolint:errcheck // already committed on the success path
	// The command holds the actor's row, and a bystander's, but not the invited person's yet.
	other := s.id(`SELECT user_id::text FROM users WHERE status = 'ACTIVE' AND user_id NOT IN ($1::uuid, $2::uuid) LIMIT 1`, actor, target)
	if err := people.LockActorAnd(bg, tx, clk.Now(), actor, other); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := runner.RunDue(bg); done <- err }()
	var jobErr error
	var finished bool
	testfx.Eventually(t, "the invitation job finishes while the command holds the admin's row", func() bool {
		select {
		case jobErr = <-done:
			finished = true
		default:
		}
		return finished
	})
	if jobErr != nil {
		t.Fatal(jobErr)
	}
	// The command goes on to the target and commits: no deadlock, the job's invitation is there.
	if err := people.LockActorAnd(bg, tx, clk.Now(), actor, target); err != nil {
		t.Fatalf("locking the target after the job: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM invitations WHERE user_id = $1::uuid AND invited_by = $2::uuid`, target, actor); n != 1 {
		t.Errorf("%d invitations", n)
	}
	if got := len(box.To(t, "helene.favre@example.ch")); got != 1 {
		t.Errorf("%d mails", got)
	}
}

// UJ-11.S2 (Go): a role change by a school admin whose second factor is 25 minutes old answers
// FAILED_PRECONDITION "STEP_UP_REQUIRED" and writes nothing (no change, no processed_commands row);
// after the step-up the same command with the same key commits; for 10 minutes no further step-up.
func TestSetRoles_stepUpWithTheSameKey(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	p, _ := session.PrincipalFrom(ctx)
	if _, err := s.pool.Exec(bg, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`,
		p.UserID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	petra := s.id(`SELECT user_id::text FROM users WHERE email = 'petra.lang@example.ch'`)
	req := &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}}
	s.clock.Advance(25 * time.Minute)
	_, err := s.setRoles(ctx, req)
	if code(err) != codes.FailedPrecondition || status.Convert(err).Message() != auth.StepUpRequired {
		t.Fatalf("a second factor 25 minutes old: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM processed_commands`); n != 0 {
		t.Fatalf("%d commands recorded", n)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, petra, int32(authz.RoleSecretary)); n != 0 {
		t.Fatal("the role was granted without the step-up")
	}
	// The code of her session (what POST /auth/totp/verify stores).
	if _, err := s.pool.Exec(bg, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, p.SessionID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setRoles(ctx, req); err != nil {
		t.Fatalf("the same command after the step-up: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, petra, int32(authz.RoleSecretary)); n != 1 {
		t.Fatal("the role was not granted")
	}
	s.clock.Advance(9 * time.Minute)
	if _, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(2), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); err != nil {
		t.Fatalf("no further step-up for 10 minutes: %v", err)
	}
	// An ended session is no session.
	if _, err := s.pool.Exec(bg, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, p.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(3), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); code(err) != codes.Unauthenticated {
		t.Fatalf("an ended session: %v", err)
	}
}

// A new staff account with roles (here the school-admin role) is a role grant too: with a second
// factor 25 minutes old it answers STEP_UP_REQUIRED and creates nobody; after the step-up the same
// command with the same key creates her.
func TestCreateStaff_stepUpWithTheSameKey(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	p, _ := session.PrincipalFrom(ctx)
	if _, err := s.pool.Exec(bg, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`,
		p.UserID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	req := &corev1.CreateStaffRequest{IdempotencyKey: key(1), FirstName: "Nadia", LastName: "Röthlisberger",
		Email: "nadia.roethlisberger@example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_SCHOOL_ADMIN}}
	s.clock.Advance(25 * time.Minute)
	_, err := s.svc.CreateStaff(ctx, req)
	if code(err) != codes.FailedPrecondition || status.Convert(err).Message() != auth.StepUpRequired {
		t.Fatalf("a second factor 25 minutes old: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE email = $1`, req.Email); n != 0 {
		t.Fatal("the account was created without the step-up")
	}
	if n := s.count(`SELECT count(*) FROM processed_commands`); n != 0 {
		t.Fatalf("%d commands recorded", n)
	}
	if _, err := s.pool.Exec(bg, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, p.SessionID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CreateStaff(ctx, req); err != nil {
		t.Fatalf("the same command after the step-up: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE email = $1 AND roles & $2 <> 0`, req.Email, int32(authz.RoleSchoolAdmin)); n != 1 {
		t.Fatal("she was not created as a school admin")
	}
}

// SetRoles checks the actor's session again in its own transaction, after the accounts are locked: a
// session that ended between the first check and the lock writes nothing (UNAUTHENTICATED, no role
// granted, no command recorded). The gap is held open: another transaction holds the actor's row and
// ends her session before it lets go.
func TestSetRoles_theActorsSessionEndingBeforeTheLockWritesNothing(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	p, _ := session.PrincipalFrom(ctx)
	petra := s.id(`SELECT user_id::text FROM users WHERE email = 'petra.lang@example.ch'`)
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg) //nolint:errcheck // committed below
	if _, err := tx.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, p.UserID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(7), Id: petra,
			Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}})
		done <- err
	}()
	testfx.Eventually(t, "SetRoles waits for the actor's row", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
	})
	if _, err := tx.Exec(bg, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, p.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.Unauthenticated {
		t.Fatalf("SetRoles by a session that ended meanwhile: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, petra, int32(authz.RoleSecretary)); n != 0 {
		t.Fatal("the role was granted by an ended session")
	}
	if n := s.count(`SELECT count(*) FROM processed_commands`); n != 0 {
		t.Fatalf("%d commands recorded", n)
	}
}

// setRoles is SetRoles from a form opened just now: it says which roles it showed. A test of another state calls the service itself.
func (s *site) setRoles(ctx context.Context, req *corev1.SetRolesRequest) (*corev1.SetRolesResponse, error) {
	req.Seen = s.rolesState(req.GetId())
	return s.svc.SetRoles(ctx, req)
}

// rolesState is what the form of a staff member shows now; "" for nobody of the staff.
func (s *site) rolesState(id string) string {
	reader := session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "a reader", Roles: authz.RoleSchoolAdmin})
	out, err := s.svc.GetPerson(reader, &corev1.GetPersonRequest{Id: id})
	if err != nil {
		return ""
	}
	return out.GetPerson().GetRolesState()
}
