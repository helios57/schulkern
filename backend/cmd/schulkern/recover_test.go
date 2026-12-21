package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// wsTicket asks for a WebSocket ticket with the cookies: the ticket and the status.
func wsTicket(t *testing.T, s *server, cookies []*http.Cookie) (string, int) {
	t.Helper()
	res := s.client.Post("/auth/ws-ticket", "", cookies)
	defer res.Body.Close()
	var answer struct{ Ticket string }
	_ = json.NewDecoder(res.Body).Decode(&answer)
	return answer.Ticket, res.StatusCode
}

// @UJ-11.S16
// The locked-out sole admin: the operator runs `schulkern recover-admin --email …` as a one-off Job.
// Her sessions and second factor are revoked (her open socket closes with 1008 once the
// installation runs the job), a single-use link goes to her email, and she must set up a new second
// factor before anything works. One admin_audit_log row with the operator as actor, an email to the
// DPO; the Job output shows no personal data and the operator gets no session. It works also when
// the school has no active admin at all (her account was locked), which no last-admin guard stops.
func TestRecoverAdmin_theOperatorRecoversTheLockedOutSoleAdmin(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	retag(t, pool, mine)
	operator := tagged("betrieb@demo.schulkern.test", mine)
	admin := tagged(seed.Karin.Email, mine)
	dpo := tagged(seed.Marc.Email, mine)
	env := devEnv(t, dsn(t, pool), operator)
	if n := count(t, pool, `SELECT count(*) FROM users WHERE roles & 256 <> 0`); n != 1 {
		t.Fatalf("%d school admins in the seed, want her alone", n)
	}
	s := runServer(t, bin, env)

	// She is signed in with her second factor and has the app open; then she loses the phone, and
	// her account is locked: the school has no active admin.
	cookies := s.client.FullSession(admin)
	// She has a password too: it must not outlive the recovery.
	const oldChoice, newChoice = "Waldweg-Sieben-14", "Seeweg-Neun-2027"
	if res := s.client.Post("/auth/password", `{"password":"`+oldChoice+`"}`, cookies); res.StatusCode != http.StatusNoContent {
		res.Body.Close()
		t.Fatalf("her password: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}
	testfx.EventuallyWithin(t, 30*time.Second, "the password notice is sent", func() bool {
		for _, m := range s.client.MailTo(admin) {
			if m.Subject == "Neue Anmeldemethode: Passwort" {
				return true
			}
		}
		return false
	})
	ticket, code := wsTicket(t, s, cookies)
	if code != http.StatusOK {
		t.Fatalf("ticket: %d", code)
	}
	socket := testfx.Handshake(t, s.client.Base+"/rpc", s.client.Origin, "nggorpc.v1", "nggorpc.ticket."+ticket)
	t.Cleanup(socket.Close)
	if socket.Status != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %d", socket.Status)
	}
	// A connected Google account: it is a credential too, so the recovery revokes it.
	if _, err := pool.Exec(t.Context(), `INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at)
		SELECT 'GOOGLE', 'google-admin-' || user_id::text, user_id, $2 FROM users WHERE email = $1`, admin, testfx.FixtureStart()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE users SET status = 'LOCKED' WHERE email = $1`, admin); err != nil {
		t.Fatal(err)
	}
	usersBefore := count(t, pool, `SELECT count(*) FROM users`)

	// The Job, with nothing but the database address.
	job := map[string]string{"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"]}
	wrong := schulkern(t, bin, job, "recover-admin", "--email", tagged(seed.Lukas.Email, mine))
	if wrong.code != 1 || !strings.Contains(wrong.stderr, "no school admin has this address; nothing was changed") {
		t.Fatalf("recover-admin for a teacher: %d\n%s", wrong.code, wrong.output())
	}
	// While another school admin is active, the school recovers her itself (four-eyes, UJ-11.S3).
	lukas := tagged(seed.Lukas.Email, mine)
	if _, err := pool.Exec(t.Context(), `UPDATE users SET roles = roles | 256, status = 'ACTIVE' WHERE email = $1`, lukas); err != nil {
		t.Fatal(err)
	}
	other := schulkern(t, bin, job, "recover-admin", "--email", admin)
	if other.code != 1 || !strings.Contains(other.stderr, "another school admin is active") || !strings.Contains(other.stderr, "UJ-11.S3") {
		t.Fatalf("recover-admin beside another active admin: %d\n%s", other.code, other.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM auth_sessions s JOIN users u USING (user_id) WHERE u.email = $1`, admin); n != 1 {
		t.Fatalf("the refused command left %d sessions, want 1", n)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE users SET roles = roles & ~256 WHERE email = $1`, lukas); err != nil {
		t.Fatal(err)
	}
	r := schulkern(t, bin, job, "recover-admin", "--email", admin)
	if r.code != 0 || !strings.Contains(r.stdout, "schulkern recover-admin: the second factor revoked, sessions ended: 1; the account is active") {
		t.Fatalf("recover-admin: %d\n%s", r.code, r.output())
	}
	noPersonalData(t, r, wrong, other)
	for _, out := range []result{r, wrong, other} {
		if strings.Contains(out.output(), mine) {
			t.Fatalf("the output names an address:\n%s", out.output())
		}
	}

	for sql, want := range map[string]int{
		`SELECT count(*) FROM auth_sessions s JOIN users u USING (user_id) WHERE u.email = $1`:       0,
		`SELECT count(*) FROM auth_totp t JOIN users u USING (user_id) WHERE u.email = $1`:           0,
		`SELECT count(*) FROM auth_recovery_codes c JOIN users u USING (user_id) WHERE u.email = $1`: 0,
		`SELECT count(*) FROM auth_passwords p JOIN users u USING (user_id) WHERE u.email = $1`:      0,
		`SELECT count(*) FROM auth_oauth_links l JOIN users u USING (user_id) WHERE u.email = $1`:    0,
		`SELECT count(*) FROM users WHERE email = $1 AND status = 'ACTIVE'`:                          1,
		`SELECT count(*) FROM admin_audit_log a JOIN users u ON u.user_id = a.subject_id
		   WHERE u.email = $1 AND a.action = 'ADMIN_RECOVERED' AND a.actor_user_id IS NULL AND a.actor_roles = 0`: 1,
	} {
		if n := count(t, pool, sql, admin); n != want {
			t.Errorf("%s: %d, want %d", sql, n, want)
		}
	}
	// The operator has no account and no session.
	if n := count(t, pool, `SELECT count(*) FROM users`); n != usersBefore {
		t.Fatalf("%d accounts, before %d", n, usersBefore)
	}
	if _, code := wsTicket(t, s, cookies); code != http.StatusUnauthorized {
		t.Fatalf("her old cookies: %d", code)
	}
	// Her old password signs in no more: else it alone would open a session that sets up a factor.
	signIn := `{"email":"` + admin + `","password":"` + oldChoice + `"}`
	if res := s.client.Post("/auth/password/sign-in", signIn, nil); res.StatusCode != http.StatusUnauthorized {
		res.Body.Close()
		t.Fatalf("a password sign-in after the recovery: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}

	// The running installation mails her the link and the DPO the notice, and closes her socket.
	var mails, notice []testfx.MailpitMessage
	testfx.EventuallyWithin(t, 30*time.Second, "both emails are sent", func() bool {
		mails, notice = s.client.MailTo(admin), s.client.MailTo(dpo)
		var recovery bool
		for _, m := range mails {
			recovery = recovery || strings.HasPrefix(m.Subject, "Dein Konto bei ")
		}
		return recovery && len(notice) == 1
	})
	if code := socket.CloseCode(t); code != 1008 {
		t.Fatalf("her open socket closed with %d, want 1008", code)
	}
	text := s.client.MailText(notice[0].ID)
	if notice[0].Subject != "Konto der Schulleitung wiederhergestellt" || !strings.Contains(text, "das Konto von Karin Tobler") ||
		strings.Contains(text, "/login/confirm") {
		t.Fatalf("the DPO's email: %s\n%s", notice[0].Subject, text)
	}
	link := s.client.MailText(mails[0].ID)
	if mails[0].Subject != "Dein Konto bei Spiel-Schule wiederherstellen" || !strings.Contains(link, "15 Minuten gültig und funktioniert einmal") {
		t.Fatalf("her email: %s\n%s", mails[0].Subject, link)
	}

	// The link signs her in, once, to the set-up of a new second factor: no socket before it.
	fresh := s.client.Confirm(link)
	if state := s.client.SessionState(fresh); state != "MFA_SETUP_REQUIRED" {
		t.Fatalf("after the recovery link: %q", state)
	}
	if _, code := wsTicket(t, s, fresh); code != http.StatusForbidden {
		t.Fatalf("a ticket before the new second factor: %d", code)
	}
	if res := s.client.Post("/auth/magic-link/confirm", `{"token":"`+regexp.MustCompile(`#([A-Za-z0-9_-]{43})`).FindStringSubmatch(link)[1]+`"}`, nil); res.StatusCode != http.StatusGone {
		res.Body.Close()
		t.Fatalf("the link a second time: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}
	// On the way she sets a new password (the set-up session may, AUTH-AND-SECURITY §4), and it signs in.
	if res := s.client.Post("/auth/password", `{"password":"`+newChoice+`"}`, fresh); res.StatusCode != http.StatusNoContent {
		res.Body.Close()
		t.Fatalf("a new password after the recovery: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}
	s.client.SetUpSecondFactor(fresh)
	if state := s.client.SessionState(fresh); state != "FULL" {
		t.Fatalf("after the new second factor: %q", state)
	}
	if res := s.client.Post("/auth/password/sign-in", `{"email":"`+admin+`","password":"`+newChoice+`"}`, nil); res.StatusCode != http.StatusOK {
		res.Body.Close()
		t.Fatalf("a sign-in with the new password: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}
	noPersonalData(t, s.stop())
}
