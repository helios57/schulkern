package auth_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const baseURL = "https://schule.example.ch"

var linkInMail = regexp.MustCompile(`https://schule\.example\.ch/login/(?:confirm|recovery)#([A-Za-z0-9_-]{43})(\s|$)`)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type fixture struct {
	pool   *pgxpool.Pool
	clock  *clocktest.FakeClock
	box    *testfx.Mailbox
	svc    *auth.Service
	runner *jobs.Runner
	keys   *crypto.Keys
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart()), keys: fieldKeys(t)}
	// The open invitations of the seed go: the tests count their own.
	if _, err := f.pool.Exec(context.Background(), `DELETE FROM invitations`); err != nil {
		t.Fatal(err)
	}
	f.box = testfx.NewMailbox(t, f.clock)
	f.use(f.box)
	return f
}

// use builds the service with a mailer (a fixture has one job runner per mailer).
func (f *fixture) use(mailer notify.Mailer) {
	f.runner = jobs.NewRunner(f.pool, f.clock, quiet())
	f.svc = auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: quiet(), Mailer: mailer, BaseURL: baseURL + "/", FieldKeys: f.keys})
	f.svc.Register(f.runner)
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// request asks for a link and runs the job that sends it.
func (f *fixture) request(t *testing.T, email string) {
	t.Helper()
	if err := f.svc.RequestLink(context.Background(), email); err != nil {
		t.Fatalf("RequestLink(%s): %v", email, err)
	}
	if _, err := f.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// link asks for a link for an active person and returns the token of the mail.
func (f *fixture) link(t *testing.T, p seed.Person) string {
	t.Helper()
	before := len(f.box.To(t, p.Email))
	f.request(t, p.Email)
	mails := f.box.To(t, p.Email)
	if len(mails) != before+1 {
		t.Fatalf("%d mails to %s, want %d", len(mails), p.Email, before+1)
	}
	m := linkInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("the mail holds no sign-in link:\n%s", mails[0].Text)
	}
	return m[1]
}

// signIn opens a session for an active person.
func (f *fixture) signIn(t *testing.T, p seed.Person) auth.Tokens {
	t.Helper()
	_, tokens, err := f.svc.ConfirmLink(context.Background(), f.link(t, p))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func sha(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func TestLink_isMailedToAnActiveAccountAndStoredHashed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.link(t, seed.Mirjam)

	mail := f.box.To(t, seed.Mirjam.Email)[0]
	if mail.Subject != "Dein Anmeldelink für "+seed.SchoolName || mail.From != testfx.Sender {
		t.Errorf("subject %q from %q", mail.Subject, mail.From)
	}
	for _, want := range []string{"Hallo " + seed.Mirjam.FirstName, baseURL + "/login/confirm#" + token, "10 Minuten gültig und funktioniert einmal"} {
		if !strings.Contains(mail.Text, want) {
			t.Errorf("the mail lacks %q:\n%s", want, mail.Text)
		}
	}
	if !mail.Date.Equal(testfx.FixtureStart()) {
		t.Errorf("Date %s, want the clock's instant", mail.Date)
	}

	// Only the SHA-256 of the token is stored, with the expiry 10 minutes after sending.
	var hash []byte
	var kind string
	var created, expires time.Time
	if err := f.pool.QueryRow(ctx, `SELECT token_hash, kind, created_at, expires_at FROM auth_email_tokens`).Scan(&hash, &kind, &created, &expires); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, sha(token)) || kind != "MAGIC_LINK" || !created.Equal(testfx.FixtureStart()) || !expires.Equal(testfx.FixtureStart().Add(10*time.Minute)) {
		t.Fatalf("stored token: hash matches %t, kind %s, created %s, expires %s", bytes.Equal(hash, sha(token)), kind, created, expires)
	}
	// The finished job holds nothing: no address, and never the token.
	var payload []byte
	var status string
	if err := f.pool.QueryRow(ctx, `SELECT payload, status FROM background_jobs`).Scan(&payload, &status); err != nil {
		t.Fatal(err)
	}
	if status != "DONE" || len(payload) != 0 {
		t.Fatalf("the job is %s with a payload of %d bytes", status, len(payload))
	}
}

// UJ-01.E1 (Go clause): known and unknown addresses take the same path. The request does the same
// for both (one job, nothing else); only the job, later, finds out whether an active account exists.
func TestLink_knownAndUnknownAddressesTakeTheSamePath(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	type state struct{ jobs, tokens, sessions int }
	read := func() state {
		return state{
			jobs:     f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = 'auth.magic_link' AND status = 'QUEUED' AND feature = 'core'`),
			tokens:   f.count(t, `SELECT count(*) FROM auth_email_tokens`),
			sessions: f.count(t, `SELECT count(*) FROM auth_sessions`),
		}
	}
	addresses := []string{seed.Mirjam.Email, seed.UnknownEmail, seed.Nora.Email /* invited */, seed.Karin.Email /* locked */, "  " + strings.ToUpper(seed.Mirjam.Email)}
	for i, address := range addresses {
		if err := f.svc.RequestLink(ctx, address); err != nil {
			t.Fatalf("RequestLink(%q) = %v; every address gets the same answer", address, err)
		}
		if got, want := read(), (state{jobs: i + 1}); got != want {
			t.Fatalf("after the request for %q: %+v, want %+v (one more job and nothing else)", address, got, want)
		}
	}
	// A queued job holds the address and nothing else: no token waits in the queue.
	for _, address := range addresses {
		normal := strings.ToLower(strings.TrimSpace(address))
		want := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), normal)
		if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE payload = $1`, want); got < 1 {
			t.Errorf("no job whose payload is exactly the address %s", normal)
		}
	}

	if ran, err := f.runner.RunDue(ctx); err != nil || ran != len(addresses) {
		t.Fatalf("ran %d jobs, %v", ran, err)
	}
	// Mirjam got her two links (the last address is hers too, in another spelling); nobody else got anything.
	if got := len(f.box.To(t, seed.Mirjam.Email)); got != 2 {
		t.Errorf("%d mails to the active account, want 2", got)
	}
	for _, address := range []string{seed.UnknownEmail, seed.Nora.Email, seed.Karin.Email} {
		if got := f.box.To(t, address); len(got) != 0 {
			t.Errorf("%d mails to %s, want none", len(got), address)
		}
	}
	if got := f.count(t, `SELECT count(*) FROM auth_email_tokens t JOIN users u USING (user_id) WHERE u.email <> $1`, seed.Mirjam.Email); got != 0 {
		t.Errorf("%d tokens for accounts that cannot sign in", got)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'DONE' AND payload = ''`); got != len(addresses) {
		t.Errorf("%d of %d jobs are done without a payload", got, len(addresses))
	}

	// What is no address at all is refused, and nothing is queued for it.
	for _, bad := range []string{"", "mirjam", "mirjam@", "@example.ch", "mirjam@example", "a b@example.ch", "mirjam@example.ch\r\nBcc: x@example.ch", "Mirjam <mirjam@example.ch>", "a@b@example.ch", "mirjam@.ch", "mirjam@example.", strings.Repeat("a", 250) + "@example.ch"} {
		if err := f.svc.RequestLink(ctx, bad); !errors.Is(err, auth.ErrInvalidEmail) {
			t.Errorf("RequestLink(%q) = %v, want ErrInvalidEmail", bad, err)
		}
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs`); got != len(addresses) {
		t.Errorf("%d jobs, want %d: an invalid address queues nothing", got, len(addresses))
	}
}

func TestLink_peekShowsWhoAndConfirmWorksOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.link(t, seed.Mirjam)

	// Opening the link (a mail scanner, the confirm page) uses nothing up and opens no session.
	for range 3 {
		who, err := f.svc.PeekLink(ctx, token)
		if err != nil || who.DisplayName() != seed.Mirjam.Name() || who.Email != seed.Mirjam.Email {
			t.Fatalf("PeekLink = %+v, %v", who, err)
		}
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 0 {
		t.Fatalf("%d sessions before the click", got)
	}

	who, tokens, err := f.svc.ConfirmLink(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if who.DisplayName() != seed.Mirjam.Name() || who.Roles != authz.RoleGuardian || who.Locale != "de-CH" || who.UserID == "" ||
		who.Subject() != (authz.Subject{UserID: who.UserID, Roles: authz.RoleGuardian}) {
		t.Errorf("identity %+v", who)
	}
	start := testfx.FixtureStart()
	if !tokens.SessionExpires.Equal(start.Add(15*time.Minute)) || !tokens.RefreshExpires.Equal(start.Add(7*24*time.Hour)) ||
		len(tokens.Session) != 43 || len(tokens.Refresh) != 43 || tokens.Session == tokens.Refresh {
		t.Errorf("tokens %+v", tokens)
	}
	// Only hashes are stored.
	var sessionHash, refreshHash []byte
	var method string
	if err := f.pool.QueryRow(ctx, `SELECT session_hash, refresh_hash, method FROM auth_sessions`).Scan(&sessionHash, &refreshHash, &method); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sessionHash, sha(tokens.Session)) || !bytes.Equal(refreshHash, sha(tokens.Refresh)) || method != "MAGIC_LINK" {
		t.Error("the session row does not hold the SHA-256 of the two tokens")
	}

	// A second time after use: not valid, and it says no more than that.
	if _, _, err := f.svc.ConfirmLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Fatalf("second ConfirmLink = %v, want ErrLinkInvalid", err)
	}
	if _, err := f.svc.PeekLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Fatalf("PeekLink after use = %v, want ErrLinkInvalid", err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 1 {
		t.Fatalf("%d sessions, want 1", got)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_email_tokens`); got != 0 {
		t.Fatalf("%d tokens left after the link was used", got)
	}
}

func TestLink_isValidForTenMinutesFromSending(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.link(t, seed.Mirjam)
	start := testfx.FixtureStart()

	f.clock.Set(start.Add(10*time.Minute - time.Second))
	if _, err := f.svc.PeekLink(ctx, token); err != nil {
		t.Fatalf("one second before the ten minutes are over: %v", err)
	}
	for _, later := range []time.Duration{10 * time.Minute, 11 * time.Minute, 24 * time.Hour} {
		f.clock.Set(start.Add(later))
		if _, err := f.svc.PeekLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
			t.Errorf("PeekLink %s after sending = %v, want ErrLinkInvalid", later, err)
		}
		if _, _, err := f.svc.ConfirmLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
			t.Errorf("ConfirmLink %s after sending = %v, want ErrLinkInvalid", later, err)
		}
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 0 {
		t.Fatalf("%d sessions from an expired link", got)
	}
	// The clock set back: the link is still there and works (it was refused, not used up).
	f.clock.Set(start.Add(9 * time.Minute))
	if _, _, err := f.svc.ConfirmLink(ctx, token); err != nil {
		t.Fatalf("ConfirmLink inside the ten minutes: %v", err)
	}

	// The next link that is sent sweeps out the expired ones.
	f.clock.Set(start.Add(time.Hour))
	old := f.link(t, seed.Mirjam)
	f.clock.Set(start.Add(2 * time.Hour))
	if got := f.count(t, `SELECT count(*) FROM auth_email_tokens`); got != 1 {
		t.Fatalf("%d tokens, want the expired one still stored", got)
	}
	fresh := f.link(t, seed.Mirjam)
	if got := f.count(t, `SELECT count(*) FROM auth_email_tokens`); got != 1 || old == fresh {
		t.Fatalf("%d tokens after the next link was sent, want only the new one", got)
	}
}

func TestLink_clicksAtOnceOpenOneSession(t *testing.T) {
	f := setup(t)
	token := f.link(t, seed.Mirjam)
	const clicks = 8
	var wg sync.WaitGroup
	results := make([]error, clicks)
	for i := range clicks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, results[i] = f.svc.ConfirmLink(context.Background(), token)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range results {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, auth.ErrLinkInvalid):
			t.Errorf("a click failed with %v, want ErrLinkInvalid", err)
		}
	}
	if sessions := f.count(t, `SELECT count(*) FROM auth_sessions`); ok != 1 || sessions != 1 {
		t.Fatalf("%d of %d clicks signed in and %d sessions exist; want exactly one of each", ok, clicks, sessions)
	}
}

func TestLink_refusesWhatIsNoToken(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.link(t, seed.Mirjam)
	for _, bad := range []string{"", "x", token[:42], token + "A", strings.Repeat("A", 43)} {
		if _, err := f.svc.PeekLink(ctx, bad); !errors.Is(err, auth.ErrLinkInvalid) {
			t.Errorf("PeekLink(%q) = %v", bad, err)
		}
		if _, _, err := f.svc.ConfirmLink(ctx, bad); !errors.Is(err, auth.ErrLinkInvalid) {
			t.Errorf("ConfirmLink(%q) = %v", bad, err)
		}
	}
	// The real one still works: nothing above used it up.
	if _, _, err := f.svc.ConfirmLink(ctx, token); err != nil {
		t.Fatal(err)
	}
}

func TestLink_ofAnAccountLockedMeanwhileOpensNoSession(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.link(t, seed.Mirjam)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PeekLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Errorf("PeekLink = %v", err)
	}
	if _, _, err := f.svc.ConfirmLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Errorf("ConfirmLink = %v", err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 0 {
		t.Fatalf("%d sessions for a locked account", got)
	}
}

// The mail server is down: the job is queued again, and the token of the link that never left is
// gone. When the server is back, the retry sends a new link.
func TestLink_isRetriedWhenTheMailServerIsDown(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.use(&notify.SMTP{Addr: "127.0.0.1:1", From: testfx.Sender, Clock: f.clock, Log: quiet(), DeliverReserved: true})
	f.request(t, seed.Mirjam.Email)

	var status, class string
	var runAt time.Time
	if err := f.pool.QueryRow(ctx, `SELECT status, last_error, run_at FROM background_jobs`).Scan(&status, &class, &runAt); err != nil {
		t.Fatal(err)
	}
	if status != "QUEUED" || class != notify.ClassUnavailable || !runAt.Equal(testfx.FixtureStart().Add(time.Minute)) {
		t.Fatalf("job: %s, %s, due %s; want queued again in a minute as %s", status, class, runAt, notify.ClassUnavailable)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_email_tokens`); got != 0 {
		t.Fatalf("%d tokens of a link that was never sent", got)
	}

	f.use(f.box)
	f.clock.Advance(time.Minute)
	if ran, err := f.runner.RunDue(ctx); err != nil || ran != 1 {
		t.Fatalf("retry: ran %d, %v", ran, err)
	}
	mails := f.box.To(t, seed.Mirjam.Email)
	if len(mails) != 1 {
		t.Fatalf("%d mails after the retry", len(mails))
	}
	token := linkInMail.FindStringSubmatch(mails[0].Text)[1]
	// Valid for ten minutes from the moment it was sent, not from the request.
	f.clock.Advance(10*time.Minute - time.Second)
	if _, _, err := f.svc.ConfirmLink(ctx, token); err != nil {
		t.Fatal(err)
	}
}

func TestLink_mailIsInThePersonsLanguage(t *testing.T) {
	f := setup(t)
	for locale, subject := range map[i18n.Locale]string{
		i18n.FrCH: "Ton lien de connexion pour " + seed.SchoolName,
		i18n.ItCH: "Il tuo link di accesso per " + seed.SchoolName,
		i18n.En:   "Your sign-in link for " + seed.SchoolName,
	} {
		carla := seed.Person{Email: string(locale[:2]) + ".carla.bianchi@example.ch", FirstName: "Carla", LastName: "Bianchi"}
		if _, err := auth.AddUser(context.Background(), f.pool, f.clock.Now(), auth.NewUser{
			Email: carla.Email, FirstName: carla.FirstName, LastName: carla.LastName, Roles: authz.RoleGuardian, Status: auth.StatusActive, Locale: locale,
		}); err != nil {
			t.Fatal(err)
		}
		f.link(t, carla)
		if got := f.box.To(t, carla.Email)[0]; got.Subject != subject || !strings.Contains(got.Text, "Carla") {
			t.Errorf("%s: subject %q", locale, got.Subject)
		}
	}
}

func TestLinkJob_payloads(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	enqueue := func(payload []byte) {
		t.Helper()
		if err := jobs.Enqueue(ctx, f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: auth.JobMagicLink, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	address := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), seed.Mirjam.Email)
	// A field of a later version, before and after the address: skipped.
	later := protowire.AppendVarint(protowire.AppendTag(nil, 7, protowire.VarintType), 42)
	enqueue(append(append(bytes.Clone(later), address...), later...))
	// What cannot be read ends without a retry: a truncated tag, a truncated string, a truncated
	// unknown field, and payloads that name no address.
	enqueue([]byte{0x80})
	enqueue(address[:len(address)-3])
	enqueue(protowire.AppendTag(nil, 7, protowire.Fixed64Type))
	enqueue(later)
	enqueue(nil)

	if ran, err := f.runner.RunDue(ctx); err != nil || ran != 6 {
		t.Fatalf("ran %d jobs, %v", ran, err)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'DONE'`); got != 6 {
		t.Fatalf("%d of 6 jobs are done; a payload that cannot be read must not be retried", got)
	}
	if got := len(f.box.To(t, seed.Mirjam.Email)); got != 1 {
		t.Fatalf("%d mails, want the one of the readable job", got)
	}
}

func TestSession_livesFifteenMinutesAndIsRenewedByARefresh(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	start := testfx.FixtureStart()
	first := f.signIn(t, seed.Mirjam)

	who, err := f.svc.Authenticate(ctx, first.Session)
	if err != nil || who.Email != seed.Mirjam.Email {
		t.Fatalf("Authenticate = %+v, %v", who, err)
	}
	// The refresh token is no session token, and the other way round.
	if _, err := f.svc.Authenticate(ctx, first.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Authenticate with the refresh token = %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, first.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Refresh with the session token = %v", err)
	}

	f.clock.Set(start.Add(15*time.Minute - time.Second))
	if _, err := f.svc.Authenticate(ctx, first.Session); err != nil {
		t.Fatalf("one second before the 15 minutes are over: %v", err)
	}
	f.clock.Set(start.Add(15 * time.Minute))
	if _, err := f.svc.Authenticate(ctx, first.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("after 15 minutes: %v, want ErrNoSession", err)
	}

	// The refresh hands out a new session token for 15 more minutes; the refresh token stays.
	who, second, err := f.svc.Refresh(ctx, first.Refresh)
	if err != nil || who.Email != seed.Mirjam.Email {
		t.Fatalf("Refresh = %+v, %v", who, err)
	}
	if second.Session == first.Session || second.Refresh != first.Refresh ||
		!second.SessionExpires.Equal(start.Add(30*time.Minute)) || !second.RefreshExpires.Equal(first.RefreshExpires) {
		t.Fatalf("refreshed tokens: %+v after %+v", second, first)
	}
	if _, err := f.svc.Authenticate(ctx, second.Session); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, first.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("the old session token still works: %v", err)
	}
	var hash []byte
	var generation int
	var seen time.Time
	if err := f.pool.QueryRow(ctx, `SELECT session_hash, generation, last_seen_at FROM auth_sessions`).Scan(&hash, &generation, &seen); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, sha(second.Session)) || generation != 2 || !seen.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("session row: generation %d, last seen %s", generation, seen)
	}

	// A refresh while the token is young extends it and hands out the same token again.
	f.clock.Set(start.Add(16 * time.Minute))
	_, third, err := f.svc.Refresh(ctx, first.Refresh)
	if err != nil || third.Session != second.Session || !third.SessionExpires.Equal(start.Add(31*time.Minute)) {
		t.Fatalf("early refresh: %+v, %v; want the same token until 08:31", third, err)
	}
	// Past half of its life the token is replaced.
	f.clock.Set(start.Add(16*time.Minute + auth.SessionTTL/2 + time.Second))
	_, fourth, err := f.svc.Refresh(ctx, first.Refresh)
	if err != nil || fourth.Session == third.Session {
		t.Fatalf("refresh past half of the token's life: %+v, %v; want a new token", fourth, err)
	}
}

func TestSession_endsAfterSevenDaysWhateverTheRefreshes(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	start := testfx.FixtureStart()
	tokens := f.signIn(t, seed.Mirjam)
	end := start.Add(7 * 24 * time.Hour)

	// Five minutes before the end a refresh cannot reach beyond it.
	f.clock.Set(end.Add(-5 * time.Minute))
	_, last, err := f.svc.Refresh(ctx, tokens.Refresh)
	if err != nil || !last.SessionExpires.Equal(end) {
		t.Fatalf("refresh near the end: %+v, %v; want the session to end with its refresh token", last, err)
	}
	f.clock.Set(end.Add(-time.Second))
	if _, err := f.svc.Authenticate(ctx, last.Session); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(end)
	if _, err := f.svc.Authenticate(ctx, last.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Authenticate after seven days = %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, tokens.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Refresh after seven days = %v", err)
	}

	// The next sign-in clears the expired session away.
	f.signIn(t, seed.Mirjam)
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 1 {
		t.Fatalf("%d sessions, want only the new one", got)
	}
}

// Two tabs refresh at the same moment (and fourteen more): every one gets the same session token,
// and it is the one the server knows. Runs under -race.
func TestSession_refreshesAtOnceGetTheSameToken(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	tokens := f.signIn(t, seed.Mirjam)
	f.clock.Advance(20 * time.Minute) // the session token has expired

	const tabs = 16
	var wg sync.WaitGroup
	got := make([]auth.Tokens, tabs)
	errs := make([]error, tabs)
	for i := range tabs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, got[i], errs[i] = f.svc.Refresh(ctx, tokens.Refresh)
		}()
	}
	wg.Wait()
	for i := range tabs {
		if errs[i] != nil {
			t.Fatalf("refresh %d: %v", i, errs[i])
		}
		if got[i].Session != got[0].Session || got[i].Session == tokens.Session {
			t.Fatalf("refresh %d got another session token than refresh 0, or the expired one", i)
		}
	}
	if _, err := f.svc.Authenticate(ctx, got[0].Session); err != nil {
		t.Fatalf("the token every tab holds is not the one the server knows: %v", err)
	}
	if generation := f.count(t, `SELECT generation FROM auth_sessions`); generation != 2 {
		t.Fatalf("generation %d after %d refreshes at once, want 2", generation, tabs)
	}
}

func TestSession_signOutEndsItByEitherToken(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	one := f.signIn(t, seed.Mirjam)
	two := f.signIn(t, seed.Mirjam) // a second device
	other := f.signIn(t, seed.Karin)

	// Unknown tokens end nothing.
	if err := f.svc.SignOut(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SignOut(ctx, strings.Repeat("A", 43), strings.Repeat("B", 43)); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 3 {
		t.Fatalf("%d sessions, want 3", got)
	}

	if err := f.svc.SignOut(ctx, one.Session, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, one.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("after sign-out: %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, one.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("refresh after sign-out: %v", err)
	}
	// The browser's session cookie has expired; the refresh cookie alone ends the session.
	if err := f.svc.SignOut(ctx, "", two.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, two.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("after sign-out by the refresh token: %v", err)
	}
	// The other person's session is untouched.
	if who, err := f.svc.Authenticate(ctx, other.Session); err != nil || who.Email != seed.Karin.Email {
		t.Fatalf("the other session: %+v, %v", who, err)
	}
}

func TestSession_ofALockedAccountIsDead(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	tokens := f.signIn(t, seed.Mirjam)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, tokens.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Authenticate = %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, tokens.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Refresh = %v", err)
	}
	for _, bad := range []string{"", "x", strings.Repeat("A", 43)} {
		if _, err := f.svc.Authenticate(ctx, bad); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("Authenticate(%q) = %v", bad, err)
		}
		if _, _, err := f.svc.Refresh(ctx, bad); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("Refresh(%q) = %v", bad, err)
		}
	}
}

func TestAddUser(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	now := f.clock.Now()
	valid := auth.NewUser{Email: " Ruedi.Keller@Example.ch ", FirstName: " Reto ", LastName: "Keller", Roles: authz.RoleGuardian | authz.RoleTeacher, Status: auth.StatusInvited, Locale: i18n.FrCH}
	id, err := auth.AddUser(ctx, f.pool, now, valid)
	if err != nil || len(id) != 36 {
		t.Fatalf("AddUser = %q, %v", id, err)
	}
	var email, first, status, locale string
	var roles int32
	if err := f.pool.QueryRow(ctx, `SELECT email::text, first_name, status, preferred_locale, roles FROM users WHERE user_id = $1::uuid`, id).
		Scan(&email, &first, &status, &locale, &roles); err != nil {
		t.Fatal(err)
	}
	if email != "ruedi.keller@example.ch" || first != "Reto" || status != "INVITED" || locale != "fr-CH" || roles != 5 {
		t.Fatalf("stored: %s, %s, %s, %s, roles %d", email, first, status, locale, roles)
	}

	// One account per address, whatever the case.
	again := valid
	again.Email = "RUEDI.KELLER@example.ch"
	if _, err := auth.AddUser(ctx, f.pool, now, again); !errors.Is(err, auth.ErrEmailTaken) {
		t.Fatalf("a second account for the address: %v, want ErrEmailTaken", err)
	}
	for name, change := range map[string]func(*auth.NewUser){
		"no address":     func(u *auth.NewUser) { u.Email = "reto" },
		"no first name":  func(u *auth.NewUser) { u.FirstName = " " },
		"no last name":   func(u *auth.NewUser) { u.LastName = "" },
		"no role":        func(u *auth.NewUser) { u.Roles = 0 },
		"unknown role":   func(u *auth.NewUser) { u.Roles = 1 << 20 },
		"unknown status": func(u *auth.NewUser) { u.Status = "DELETED" },
		"unknown locale": func(u *auth.NewUser) { u.Locale = "rm" },
	} {
		u := valid
		u.Email = "other@example.ch"
		change(&u)
		if _, err := auth.AddUser(ctx, f.pool, now, u); err == nil {
			t.Errorf("AddUser with %s must be refused", name)
		}
	}
	if got := f.count(t, `SELECT count(*) FROM users WHERE last_name = 'Keller'`); got != 3 {
		t.Fatalf("%d users named Keller, want Mirjam, Nora and Reto", got)
	}
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		"mirjam@example.ch":         "mirjam@example.ch",
		"  Mirjam@Example.CH\n":     "mirjam@example.ch",
		"nora.keller+tag@schule.ch": "nora.keller+tag@schule.ch",
		"o'neil_a-b@sub.example.ch": "o'neil_a-b@sub.example.ch",
	} {
		if got, err := auth.NormalizeEmail(in); err != nil || got != want {
			t.Errorf("NormalizeEmail(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", " ", "x", "a@b", "a@b@c.ch", "a b@example.ch", "ä@example.ch", "a@exa mple.ch", "a,b@example.ch", "a@example.ch;b@example.ch", "\"a\"@example.ch", "a\x00@example.ch"} {
		if got, err := auth.NormalizeEmail(bad); !errors.Is(err, auth.ErrInvalidEmail) {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want ErrInvalidEmail", bad, got, err)
		}
	}
}

// Without the database every call reports an error of its own kind, never "invalid link" or "no
// session": a broken database must not look like a wrong token.
func TestService_databaseErrorsAreNotMistakenForRefusals(t *testing.T) {
	f := setup(t)
	tokens := f.signIn(t, seed.Mirjam)
	spare := f.link(t, seed.Mirjam)
	background := context.Background()

	ctx, cancel := context.WithCancel(background)
	cancel()
	if err := f.svc.RequestLink(ctx, seed.Mirjam.Email); err == nil {
		t.Error("RequestLink must fail")
	}
	if _, err := f.svc.PeekLink(ctx, spare); err == nil || errors.Is(err, auth.ErrLinkInvalid) {
		t.Errorf("PeekLink = %v", err)
	}
	if _, _, err := f.svc.ConfirmLink(ctx, spare); err == nil || errors.Is(err, auth.ErrLinkInvalid) {
		t.Errorf("ConfirmLink = %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, tokens.Session); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("Authenticate = %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, tokens.Refresh); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("Refresh = %v", err)
	}
	if err := f.svc.SignOut(ctx, tokens.Session, ""); err == nil {
		t.Error("SignOut must fail")
	}
	if _, err := auth.AddUser(ctx, f.pool, f.clock.Now(), auth.NewUser{Email: "x@example.ch", FirstName: "X", LastName: "Y", Roles: authz.RoleGuardian, Status: auth.StatusActive, Locale: i18n.DeCH}); err == nil || errors.Is(err, auth.ErrEmailTaken) {
		t.Errorf("AddUser = %v", err)
	}
	// The link survived all of it.
	if _, err := f.svc.PeekLink(background, spare); err != nil {
		t.Fatal(err)
	}

	// The job: a database that fails is a reason to try again, with its class, at every step.
	rename := func(sql string) {
		t.Helper()
		if _, err := f.pool.Exec(background, sql); err != nil {
			t.Fatal(err)
		}
	}
	attempts := func() int { return f.count(t, `SELECT attempts FROM background_jobs WHERE status = 'QUEUED'`) }
	rename(`ALTER TABLE auth_email_tokens RENAME TO auth_email_tokens_gone`)
	f.request(t, seed.Mirjam.Email)
	var class string
	if err := f.pool.QueryRow(background, `SELECT last_error FROM background_jobs WHERE status = 'QUEUED'`).Scan(&class); err != nil || class != "database" {
		t.Fatalf("the job's class: %q, %v", class, err)
	}
	rename(`ALTER TABLE auth_email_tokens_gone RENAME TO auth_email_tokens`)
	rename(`ALTER TABLE school_settings RENAME TO school_settings_gone`)
	f.clock.Advance(time.Minute)
	if _, err := f.runner.RunDue(background); err != nil {
		t.Fatal(err)
	}
	if got := attempts(); got != 2 {
		t.Fatalf("attempts %d, want 2: without the school's name the mail cannot be written yet", got)
	}
	rename(`ALTER TABLE school_settings_gone RENAME TO school_settings`)
	rename(`ALTER TABLE users RENAME TO users_gone`)
	f.clock.Advance(5 * time.Minute)
	if _, err := f.runner.RunDue(background); err != nil {
		t.Fatal(err)
	}
	if got := attempts(); got != 3 {
		t.Fatalf("attempts %d, want 3", got)
	}
}
