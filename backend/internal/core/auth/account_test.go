package auth_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	iPadUA   = "Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1"
	iPhoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1"
	chromeUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

func TestParseUserAgent(t *testing.T) {
	for ua, want := range map[string]auth.Device{
		iPadUA:   {Device: "IPAD", Browser: "SAFARI"},
		iPhoneUA: {Device: "IPHONE", Browser: "SAFARI"},
		chromeUA: {Device: "WINDOWS", Browser: "CHROME"},
		"Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36": {Device: "ANDROID_PHONE", Browser: "CHROME"},
		"Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36":        {Device: "ANDROID_TABLET", Browser: "CHROME"},
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:125.0) Gecko/20100101 Firefox/125.0":                                  {Device: "MAC", Browser: "FIREFOX"},
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 Edg/124.0.0.0":   {Device: "LINUX", Browser: "EDGE"},
		"curl/8.0": {},
		"":         {},
	} {
		if got := auth.ParseUserAgent(ua); got != want {
			t.Errorf("%q: %+v, want %+v", ua, got, want)
		}
	}
}

// signInOn signs a person in on a device: the session records its device and browser.
func (f *fixture) signInOn(t *testing.T, p seed.Person, userAgent string) (auth.Identity, auth.Tokens) {
	t.Helper()
	ctx := auth.WithUserAgent(context.Background(), userAgent)
	_, tokens, err := f.svc.ConfirmLink(ctx, f.link(t, p))
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.svc.Authenticate(context.Background(), tokens.Session)
	if err != nil {
		t.Fatal(err)
	}
	return id, tokens
}

// ended records the sessions whose sockets the engine asked to close.
type ended struct {
	mu  sync.Mutex
	ids []string
}

func (e *ended) hook(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ids = append(e.ids, id)
}

func (e *ended) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := slices.Clone(e.ids)
	slices.Sort(out)
	return out
}

const (
	key1 = "0194a000-0000-7000-8000-000000000001"
	key2 = "0194a000-0000-7000-8000-000000000002"
	key3 = "0194a000-0000-7000-8000-000000000003"
)

// UJ-11.S1 (Go): the list shows device, browser and last activity, the current session first; signing
// the iPad out ends its session (its socket hook runs), the other two stay, and she gets the email
// "Ein Gerät wurde abgemeldet". The same key again changes nothing; another person's session is not
// found.
func TestSessions_listAndSignOneDeviceOut(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)

	ipad, _ := f.signInOn(t, seed.Mirjam, iPadUA)
	f.clock.Advance(72 * time.Hour)
	_, _ = f.signInOn(t, seed.Mirjam, chromeUA)
	iphone, iphoneTokens := f.signInOn(t, seed.Mirjam, iPhoneUA)
	lukas, _ := f.identity(t, seed.Lukas)

	list, hasFactor, err := f.svc.Sessions(ctx, iphone.UserID, iphone.SessionID)
	if err != nil || hasFactor {
		t.Fatalf("sessions: %v, factor %v", err, hasFactor)
	}
	var got []string
	for _, s := range list {
		got = append(got, s.Device+"/"+s.Browser+"/"+s.LastSeen.In(clock.Zurich).Format("02.01. 15:04")+"/"+map[bool]string{true: "current", false: ""}[s.Current])
	}
	want := []string{"IPHONE/SAFARI/14.01. 08:00/current", "WINDOWS/CHROME/14.01. 08:00/", "IPAD/SAFARI/11.01. 08:00/"}
	if !slices.Equal(got, want) {
		t.Fatalf("list %v, want %v", got, want)
	}
	if err := f.svc.EndSession(ctx, iphone.UserID, iphone.SessionID, key1, lukas.SessionID); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Fatalf("another person's session: %v", err)
	}
	if err := f.svc.EndSession(ctx, iphone.UserID, iphone.SessionID, key2, ipad.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.EndSession(ctx, iphone.UserID, iphone.SessionID, key2, ipad.SessionID); err != nil {
		t.Fatalf("the same key again: %v", err)
	}
	if got := closed.list(); !slices.Equal(got, []string{ipad.SessionID}) {
		t.Fatalf("closed sockets %v", got)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, iphone.UserID); n != 2 {
		t.Fatalf("%d sessions left, want 2", n)
	}
	if _, err := f.svc.Authenticate(ctx, iphoneTokens.Session); err != nil {
		t.Fatalf("the current device keeps working: %v", err)
	}
	before := len(f.box.To(t, seed.Mirjam.Email))
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mails := f.box.To(t, seed.Mirjam.Email)
	if len(mails) != before+1 || mails[0].Subject != "Ein Gerät wurde abgemeldet" || !strings.Contains(mails[0].Text, "Hallo Mirjam") {
		t.Fatalf("mails: %d (before %d), newest %+v", len(mails), before, mails[0])
	}
	// Signing out the current device itself sends no email.
	if err := f.svc.EndSession(ctx, iphone.UserID, iphone.SessionID, key3, iphone.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(f.box.To(t, seed.Mirjam.Email)); n != before+1 {
		t.Fatalf("%d mails after signing out this device", n)
	}
}

// Step-up expiry through the clock (REQ-TECH-SEC-010, UJ-11.S2): a staff session may act for 10
// minutes after its second factor, then StepUp asks again; the code of a full session renews it.
// A guardian without a second factor is never asked; an ended session is no session.
func TestStepUp_expiresAfterTenMinutesAndTheCodeRenewsIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)
	mirjam, mirjamTokens := f.identity(t, seed.Mirjam)

	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now()); err != nil {
		t.Fatalf("right after the second factor: %v", err)
	}
	f.clock.Advance(auth.StepUpWindow)
	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now()); err != nil {
		t.Fatalf("exactly 10 minutes later: %v", err)
	}
	f.clock.Advance(time.Second)
	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now()); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Fatalf("10 minutes and a second later: %v", err)
	}
	// The step-up: the code of the full session.
	f.clock.Advance(15 * time.Minute)
	if err := f.svc.VerifyTOTP(ctx, lukas.id, f.code(t, lukas.secret)); err != nil {
		t.Fatalf("the step-up code: %v", err)
	}
	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now()); err != nil {
		t.Fatalf("after the step-up: %v", err)
	}
	f.clock.Advance(9 * time.Minute)
	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now()); err != nil {
		t.Fatalf("no further prompt for 10 minutes: %v", err)
	}

	// The clock was set back: a factor that lies in the future is not fresh, however near it is.
	if err := auth.StepUp(ctx, f.pool, lukas.id.SessionID, f.clock.Now().Add(-9*time.Minute-time.Second)); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Fatalf("a second factor a second after now: %v", err)
	}

	f.clock.Advance(5 * time.Hour)
	if err := auth.StepUp(ctx, f.pool, mirjam.SessionID, f.clock.Now()); err != nil {
		t.Fatalf("a guardian without a second factor is never asked: %v", err)
	}
	if err := f.svc.SignOut(ctx, mirjamTokens.Session, mirjamTokens.Refresh); err != nil {
		t.Fatal(err)
	}
	if err := auth.StepUp(ctx, f.pool, mirjam.SessionID, f.clock.Now()); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an ended session: %v", err)
	}
}

// Uncovering a child's login (Confirmed): staff confirm with the second factor, a guardian without one with a sign-in of the last ten minutes, and a demo
// visitor, whose sign-in proves nothing, is not asked.
func TestConfirmed_secondFactorOrARecentSignIn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)
	mirjam, _ := f.identity(t, seed.Mirjam)
	demo, _, err := f.demo().DemoSignIn(ctx, seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(when string, want map[string]error) {
		t.Helper()
		for name, session := range map[string]string{"Lukas": lukas.id.SessionID, "Mirjam": mirjam.SessionID, "demo": demo.SessionID} {
			if err := auth.Confirmed(ctx, f.pool, session, f.clock.Now()); !errors.Is(err, want[name]) {
				t.Errorf("%s, %s: %v, want %v", name, when, err, want[name])
			}
		}
	}
	ask("at once", nil)
	f.clock.Advance(auth.RecentSignIn)
	ask("ten minutes later", nil)
	f.clock.Advance(time.Second)
	ask("a second later", map[string]error{"Lukas": auth.ErrStepUpRequired, "Mirjam": auth.ErrSignInAgain})
	if err := f.svc.VerifyTOTP(ctx, lukas.id, f.code(t, lukas.secret)); err != nil {
		t.Fatal(err)
	}
	ask("after his code", map[string]error{"Mirjam": auth.ErrSignInAgain})
	if err := auth.Confirmed(ctx, f.pool, "", f.clock.Now()); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Errorf("without a session: %v", err)
	}
}

// UJ-11.S9 and S12 (Go): signing out everywhere ends every session, the current one included; with
// a second factor older than 10 minutes it is refused first and writes nothing, and the retry with
// the same key after the code goes through.
func TestEndAllSessions_stepUpThenEverySessionEnds(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)

	// A guardian without a second factor: no prompt.
	a, _ := f.identity(t, seed.Mirjam)
	b, bTokens := f.identity(t, seed.Mirjam)
	if err := f.svc.EndAllSessions(ctx, a.UserID, a.SessionID, key1); err != nil {
		t.Fatal(err)
	}
	if got, want := closed.list(), sortedOf(a.SessionID, b.SessionID); !slices.Equal(got, want) {
		t.Fatalf("closed %v, want %v", got, want)
	}
	if _, _, err := f.svc.Refresh(ctx, bTokens.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("a refresh cookie after signing out everywhere: %v", err)
	}

	// Lukas, second factor 11 minutes old.
	closed = ended{}
	f.svc.OnSessionEnd(closed.hook)
	lukas := f.fullStaff(t, seed.Lukas)
	f.clock.Advance(11 * time.Minute)
	if err := f.svc.EndAllSessions(ctx, lukas.id.UserID, lukas.id.SessionID, key2); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Fatalf("a stale second factor: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM processed_commands WHERE idempotency_key = $1::uuid`, key2); n != 0 {
		t.Fatal("a refused command was recorded")
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, lukas.id.UserID); n != 1 {
		t.Fatalf("%d sessions after the refusal", n)
	}
	if err := f.svc.VerifyTOTP(ctx, lukas.id, f.code(t, lukas.secret)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.EndAllSessions(ctx, lukas.id.UserID, lukas.id.SessionID, key2); err != nil {
		t.Fatalf("the retry with the same key: %v", err)
	}
	if got := closed.list(); !slices.Equal(got, []string{lukas.id.SessionID}) {
		t.Fatalf("closed %v", got)
	}
	// A key of another command is refused.
	m, _ := f.identity(t, seed.Mirjam)
	if err := f.svc.EndSession(ctx, m.UserID, m.SessionID, key1, m.SessionID); !errors.Is(err, auth.ErrKeyReused) {
		t.Fatalf("a key of EndAllSessions for EndSession: %v", err)
	}
}

func sortedOf(ids ...string) []string {
	slices.Sort(ids)
	return ids
}

// UJ-11.S12 (Go): a guardian sets up the optional second factor from a full session and keeps it;
// her next sign-in asks for the code; a demo session never sets one up.
func TestSecondFactor_optionalForAGuardian(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, tokens := f.identity(t, seed.Mirjam)
	setup, err := f.svc.BeginTOTP(ctx, mirjam, "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := f.svc.ActivateTOTP(ctx, mirjam, f.code(t, setup.Secret), "")
	if err != nil || len(codes) != auth.RecoveryCodes {
		t.Fatalf("activate: %d codes, %v", len(codes), err)
	}
	same, err := f.svc.Authenticate(ctx, tokens.Session)
	if err != nil || same.State != auth.StateFull || !same.HasFactor {
		t.Fatalf("her session after the set-up: %+v, %v", same, err)
	}
	if _, err := f.svc.BeginTOTP(ctx, same, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a second set-up: %v", err)
	}
	// An email tells her about the new sign-in method.
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if mails := f.box.To(t, seed.Mirjam.Email); mails[0].Subject != "Neue Anmeldemethode: zweiter Faktor" {
		t.Fatalf("her newest email: %q", mails[0].Subject)
	}
	next, _ := f.identity(t, seed.Mirjam)
	if next.State != auth.StateRequired {
		t.Fatalf("her next sign-in: %q, want MFA_REQUIRED", next.State)
	}

	demo, _, err := f.demo().DemoSignIn(ctx, seed.Andrea.Email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BeginTOTP(ctx, demo, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a demo session sets up a second factor: %v", err)
	}
	if err := auth.StepUp(ctx, f.pool, demo.SessionID, f.clock.Now().Add(time.Hour)); err != nil {
		t.Fatalf("a demo session without a factor is never asked: %v", err)
	}
}

// UJ-11.S12 (Go): a full session opened more than 10 minutes ago sets up the optional second factor
// only with the current password (a stolen older session cannot lock her out); the activation
// queues the email "Neue Anmeldemethode: zweiter Faktor". A staff member's mandatory set-up needs no
// proof and queues no such email.
func TestSecondFactor_anOlderSessionNeedsThePassword(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	const choice, wrongChoice = "Waldweg-Sieben-14", "Waldweg-Acht-15"
	mirjam, _ := f.identity(t, seed.Mirjam)
	f.clock.Advance(auth.RecentSignIn + time.Minute)
	// Without a password, an older session has nothing to prove it with: she signs in again.
	if _, err := f.svc.BeginTOTP(ctx, mirjam, wrongChoice); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("an older session of an account without a password: %v", err)
	}
	// Nor can it give itself a password to prove it with.
	if err := f.svc.SetPassword(ctx, mirjam, choice, ""); !errors.Is(err, auth.ErrSignInAgain) {
		t.Fatalf("a first password from an older session: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passwords WHERE user_id = $1::uuid`, mirjam.UserID); n != 0 {
		t.Fatal("the refused first password was stored")
	}
	// She sets it from a fresh session; a session opened after it may later use it.
	fresh, freshTokens := f.identity(t, seed.Mirjam)
	if err := f.svc.SetPassword(ctx, fresh, choice, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil { // the password notice
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	later, _ := f.identity(t, seed.Mirjam)
	f.clock.Advance(auth.RecentSignIn + time.Minute)
	// A password set after a session opened proves nothing for that session, right or not.
	for name, old := range map[string]auth.Identity{"opened before it": mirjam, "that set it": fresh} {
		if _, err := f.svc.BeginTOTP(ctx, old, choice); !errors.Is(err, auth.ErrWrongState) {
			t.Fatalf("the session %s: %v", name, err)
		}
	}
	if err := f.svc.SignOut(ctx, freshTokens.Session, freshTokens.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BeginTOTP(ctx, fresh, choice); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an ended session: %v", err)
	}

	mirjam = later
	if _, err := f.svc.BeginTOTP(ctx, mirjam, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("an 11 minutes old session without the password begins: %v", err)
	}
	if _, err := f.svc.BeginTOTP(ctx, mirjam, wrongChoice); !errors.Is(err, auth.ErrPasswordInvalid) {
		t.Fatalf("a wrong password: %v", err)
	}
	setup, err := f.svc.BeginTOTP(ctx, mirjam, choice)
	if err != nil {
		t.Fatalf("with the password: %v", err)
	}
	if _, err := f.svc.PendingSetup(ctx, mirjam); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("the QR code for an older session: %v", err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, mirjam, f.code(t, setup.Secret), ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("an older session without the password activates: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid AND confirmed_at IS NOT NULL`, mirjam.UserID); n != 0 {
		t.Fatal("a refused activation left an active factor")
	}
	codes, err := f.svc.ActivateTOTP(ctx, mirjam, f.code(t, setup.Secret), choice)
	if err != nil || len(codes) != auth.RecoveryCodes {
		t.Fatalf("with the password: %d codes, %v", len(codes), err)
	}
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1`, auth.JobFactorNotice); n != 1 {
		t.Fatalf("%d factor notices queued, want 1", n)
	}
	f.fullStaff(t, seed.Lukas)
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1`, auth.JobFactorNotice); n != 1 {
		t.Fatalf("the mandatory staff set-up queued a notice: %d", n)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	var notice *testfx.Mail
	for _, m := range f.box.To(t, seed.Mirjam.Email) {
		if m.Subject == "Neue Anmeldemethode: zweiter Faktor" {
			notice = &m
		}
	}
	if notice == nil || !strings.Contains(notice.Text, "Hallo Mirjam") || strings.Contains(notice.Text, strings.ReplaceAll(setup.Secret, " ", "")) {
		t.Fatalf("the factor notice: %+v", notice)
	}
}

// UJ-11.S12 (Go): wrong guesses at the same time lock the address after a right password was
// verified and before the set-up answers: the set-up is refused with the lock and hands out no
// secret, and so is the activation.
func TestSecondFactor_aLockBetweenThePasswordAndTheAnswerRefuses(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	const choice = "Waldweg-Sieben-14"
	fresh, _ := f.identity(t, seed.Mirjam)
	if err := f.svc.SetPassword(ctx, fresh, choice, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil { // the password notice
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	mirjam, _ := f.identity(t, seed.Mirjam)
	f.clock.Advance(auth.RecentSignIn + time.Minute)
	guesses := func() {
		for range 5 {
			if err := f.svc.RecordFailureStep(ctx, mirjam.Email, f.clock.Now()); err != nil {
				t.Error(err)
			}
		}
	}

	f.svc.AfterPresenceCheck(guesses)
	setup, err := f.svc.BeginTOTP(ctx, mirjam, choice)
	var locked *auth.LockedError
	if !errors.As(err, &locked) || setup.Secret != "" {
		t.Fatalf("the set-up after a lock in between: %v, secret %q", err, setup.Secret)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid`, mirjam.UserID); n != 0 {
		t.Fatalf("%d secrets stored", n)
	}

	// After the lock, the set-up goes through; a lock before the activation answers refuses it.
	f.svc.AfterPresenceCheck(nil)
	f.clock.Advance(locked.Until.Sub(f.clock.Now()) + time.Second)
	setup, err = f.svc.BeginTOTP(ctx, mirjam, choice)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.AfterPresenceCheck(guesses)
	codes, err := f.svc.ActivateTOTP(ctx, mirjam, f.code(t, setup.Secret), choice)
	if !errors.As(err, &locked) || codes != nil {
		t.Fatalf("the activation after a lock in between: %v, %d codes", err, len(codes))
	}
	if n := f.count(t, `SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid AND confirmed_at IS NOT NULL`, mirjam.UserID); n != 0 {
		t.Fatal("the refused activation left an active factor")
	}
}

// UJ-11.S16 (Go): the operator's recovery of a locked school admin: sessions, second factor and
// recovery codes revoked, the account active, one audit row without an actor, the recovery link to
// her and the email to the DPO. The link signs her in to MFA_SETUP_REQUIRED, once; the sockets of her
// ended sessions close when the installation runs the job. Another address changes nothing.
func TestRecoverAdmin_revokesAndMailsTheLinkAndTheDPO(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)
	karin := f.fullStaff(t, seed.Karin)
	f.addPasskey(t, karin.id, device(t), "Laptop")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED', status_before_lock = 'INVITED' WHERE user_id = $1::uuid`, karin.id.UserID); err != nil {
		t.Fatal(err)
	}

	recoverAdmin := func(email string) ([]string, error) {
		var sessions []string
		err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			var err error
			sessions, err = auth.RecoverAdmin(ctx, tx, f.clock.Now(), email)
			return err
		})
		return sessions, err
	}
	for _, email := range []string{seed.Lukas.Email, "niemand@example.ch", "kein Name"} {
		if _, err := recoverAdmin(email); !errors.Is(err, auth.ErrNoAdmin) {
			t.Fatalf("%q: %v", email, err)
		}
	}
	sessions, err := recoverAdmin(strings.ToUpper(seed.Karin.Email))
	if err != nil || !slices.Equal(sessions, []string{karin.id.SessionID}) {
		t.Fatalf("recover: %v, %v", sessions, err)
	}
	for sql, want := range map[string]int{
		`SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`:                                              0,
		`SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid`:                                                  0,
		`SELECT count(*) FROM auth_recovery_codes WHERE user_id = $1::uuid`:                                        0,
		`SELECT count(*) FROM auth_passkeys WHERE user_id = $1::uuid`:                                              0,
		`SELECT count(*) FROM users WHERE user_id = $1::uuid AND status = 'ACTIVE' AND status_before_lock IS NULL`: 1,
		`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND action = 'ADMIN_RECOVERED'
		   AND actor_user_id IS NULL AND actor_roles = 0 AND before_value = 'LOCKED' AND after_value = 'ACTIVE'`: 1,
	} {
		if n := f.count(t, sql, karin.id.UserID); n != want {
			t.Errorf("%s: %d, want %d", sql, n, want)
		}
	}
	if len(closed.list()) != 0 {
		t.Fatal("sockets closed before the installation ran the job")
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := closed.list(); !slices.Equal(got, []string{karin.id.SessionID}) {
		t.Fatalf("closed %v", got)
	}
	mails := f.box.To(t, seed.Karin.Email)
	if len(mails) == 0 || mails[0].Subject != "Dein Konto bei "+seed.SchoolName+" wiederherstellen" ||
		!strings.Contains(mails[0].Text, "15 Minuten gültig") {
		t.Fatalf("her mail: %+v", mails)
	}
	dpo := f.box.To(t, seed.Marc.Email)
	if len(dpo) != 1 || dpo[0].Subject != "Konto der Schulleitung wiederhergestellt" ||
		!strings.Contains(dpo[0].Text, "das Konto von Karin Tobler") || strings.Contains(dpo[0].Text, "/login/") {
		t.Fatalf("the DPO's mail: %+v", dpo)
	}
	m := linkInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("no link:\n%s", mails[0].Text)
	}
	id, _, err := f.svc.ConfirmLink(ctx, m[1])
	if err != nil || id.State != auth.StateSetupRequired {
		t.Fatalf("the recovery link: %q, %v", id.State, err)
	}
	if _, _, err := f.svc.ConfirmLink(ctx, m[1]); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Fatalf("the link a second time: %v", err)
	}

	// A second recovery 16 minutes later: the old link is gone, a new one works only 15 minutes.
	if _, err := recoverAdmin(seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	m = linkInMail.FindStringSubmatch(f.box.To(t, seed.Karin.Email)[0].Text)
	f.clock.Advance(auth.RecoveryTTL + time.Second)
	if _, _, err := f.svc.ConfirmLink(ctx, m[1]); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Fatalf("a recovery link after 15 minutes: %v", err)
	}
}

// downMailer is a mail server that refuses every message.
type downMailer struct{}

func (downMailer) Send(context.Context, notify.Message) error { return errors.New("smtp: refused") }

// The account jobs end on a payload they cannot read and on an account that is gone; a recovery
// link that could not be mailed leaves no valid token behind.
func TestAccountJobs_badPayloadsGoneAccountsAndRefusedMail(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	gone := "0194a000-0000-7000-8000-0000000000ff"
	for _, kind := range []string{auth.JobSessionEnded, auth.JobRecoveryLink, auth.JobAdminRecovered} {
		for _, payload := range [][]byte{{0xff}, {}, {0x0a, 0x24}, append([]byte{0x18, 0x01, 0x0a, 0x24}, gone...)} {
			if err := jobs.Enqueue(ctx, f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: kind, Payload: payload}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE status <> 'DONE'`); n != 0 {
		t.Fatalf("%d jobs left to retry", n)
	}

	f.use(downMailer{})
	karin := f.userID(t, seed.Karin.Email)
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), seed.Karin.Email)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_email_tokens WHERE user_id = $1::uuid`, karin); n != 0 {
		t.Fatalf("%d tokens of an unsent recovery link", n)
	}
}

// Two demo visitors share a persona's account: each sees only her own session and can end only it;
// signing out everywhere ends only her own (REQ-TECH-QA-012).
func TestSessions_demoVisitorsSeeAndEndOnlyTheirOwn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	demo := f.demo()
	var closed ended
	demo.OnSessionEnd(closed.hook)
	one, _, err := demo.DemoSignIn(ctx, seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	other, otherTokens, err := demo.DemoSignIn(ctx, seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	list, _, err := demo.Sessions(ctx, one.UserID, one.SessionID)
	if err != nil || len(list) != 1 || list[0].ID != one.SessionID || !list[0].Current {
		t.Fatalf("a visitor's list: %+v, %v", list, err)
	}
	if err := demo.EndSession(ctx, one.UserID, one.SessionID, key1, other.SessionID); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Fatalf("ending another visitor's session: %v", err)
	}
	if err := demo.EndAllSessions(ctx, one.UserID, one.SessionID, key2); err != nil {
		t.Fatal(err)
	}
	if got := closed.list(); !slices.Equal(got, []string{one.SessionID}) {
		t.Fatalf("closed %v, want only her own", got)
	}
	if _, err := demo.Authenticate(ctx, otherTokens.Session); err != nil {
		t.Fatalf("the other visitor was signed out: %v", err)
	}
}

// With another active school admin the operator does not recover: the school uses its four-eyes
// recovery (UJ-11.S3), and nothing changes; a locked second admin does not count.
func TestRecoverAdmin_refusedWhileAnotherAdminIsActive(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	andrea := f.userID(t, seed.Andrea.Email)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, andrea, int32(authz.RoleSchoolAdmin)); err != nil {
		t.Fatal(err)
	}
	recoverKarin := func() error {
		return pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			_, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), seed.Karin.Email)
			return err
		})
	}
	if err := recoverKarin(); !errors.Is(err, auth.ErrOtherAdmin) {
		t.Fatalf("with another active admin: %v", err)
	}
	for sql, want := range map[string]int{
		`SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`:                                     1,
		`SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid`:                                         1,
		`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid`:                                0,
		`SELECT count(*) FROM background_jobs WHERE kind = 'auth.recovery_link' AND $1::uuid IS NOT NULL`: 0,
	} {
		if n := f.count(t, sql, karin.id.UserID); n != want {
			t.Errorf("%s: %d, want %d", sql, n, want)
		}
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, andrea); err != nil {
		t.Fatal(err)
	}
	if err := recoverKarin(); err != nil {
		t.Fatalf("with the other admin locked: %v", err)
	}
}

// Activating a second factor drops the account's other sessions to MFA_REQUIRED, so their open
// sockets close with 1008 and their tickets go; the session that activated it keeps both.
func TestSecondFactor_activationClosesTheOtherSessionsSockets(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)
	other, _ := f.signInOn(t, seed.Mirjam, iPadUA)
	mine, _ := f.signInOn(t, seed.Mirjam, chromeUA)
	for _, id := range []auth.Identity{other, mine} {
		if _, err := f.svc.IssueTicket(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	setup, err := f.svc.BeginTOTP(ctx, mine, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, mine, f.code(t, setup.Secret), ""); err != nil {
		t.Fatal(err)
	}
	if got := closed.list(); !slices.Equal(got, []string{other.SessionID}) {
		t.Fatalf("closed sockets %v, want only %s", got, other.SessionID)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE session_id = $1::uuid`, other.SessionID); n != 0 {
		t.Fatalf("%d tickets of the other session", n)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE session_id = $1::uuid`, mine.SessionID); n != 1 {
		t.Fatalf("%d tickets of the session that activated it, want 1", n)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, mine.UserID); n != 2 {
		t.Fatalf("%d sessions, want 2: they sign in again, they are not ended", n)
	}
}

// A session that has ended, or run out, lists and ends nothing: its socket may stay open until the
// job that closes it runs, and until then it acts on nothing.
func TestSessions_anEndedSessionActsOnNothing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	old, _ := f.signInOn(t, seed.Mirjam, iPadUA)
	keep, _ := f.signInOn(t, seed.Mirjam, chromeUA)
	if _, err := f.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, old.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Sessions(ctx, old.UserID, old.SessionID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Sessions of an ended session: %v", err)
	}
	if err := f.svc.EndSession(ctx, old.UserID, old.SessionID, key1, keep.SessionID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("EndSession by an ended session: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid`, keep.SessionID); n != 1 {
		t.Fatal("an ended session ended another one")
	}
	// One that has run out is no session either.
	f.clock.Advance(auth.RefreshTTL + time.Minute)
	if _, _, err := f.svc.Sessions(ctx, keep.UserID, keep.SessionID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Sessions of an expired session: %v", err)
	}
	if err := f.svc.EndSession(ctx, keep.UserID, keep.SessionID, key2, keep.SessionID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("EndSession of an expired session: %v", err)
	}
}

// A retried recovery-link job (the first run may have mailed before it failed) leaves one valid
// link: the first mailed one stops working.
func TestRecoverAdmin_aRetriedLinkJobLeavesOneValidLink(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), seed.Karin.Email)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	first := linkInMail.FindStringSubmatch(f.box.To(t, seed.Karin.Email)[0].Text)
	if err := f.svc.SendRecoveryLinkStep(ctx, auth.EncodeUserJob(karin.id.UserID)); err != nil {
		t.Fatal(err)
	}
	mails := f.box.To(t, seed.Karin.Email)
	second := linkInMail.FindStringSubmatch(mails[0].Text)
	if first == nil || second == nil || first[1] == second[1] {
		t.Fatalf("links %v and %v", first, second)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_email_tokens WHERE user_id = $1::uuid AND kind = 'RECOVERY'`, karin.id.UserID); n != 1 {
		t.Fatalf("%d recovery tokens, want 1", n)
	}
	if _, _, err := f.svc.ConfirmLink(ctx, first[1]); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Fatalf("the first link after the retry: %v", err)
	}
	if _, _, err := f.svc.ConfirmLink(ctx, second[1]); err != nil {
		t.Fatalf("the newest link: %v", err)
	}
}
