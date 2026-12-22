package account_test

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var linkInMail = regexp.MustCompile(`/login/confirm#([A-Za-z0-9_-]{43})(\s|$)`)

type fixture struct {
	pool   *pgxpool.Pool
	clock  *clocktest.FakeClock
	auth   *auth.Service
	runner *jobs.Runner
	box    *testfx.Mailbox
	svc    *account.Service
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(pool, clk, log)
	a := auth.New(auth.Options{Pool: pool, Clock: clk, Log: log, Mailer: box, BaseURL: "https://schule.example.ch"})
	a.Register(runner)
	return &fixture{pool: pool, clock: clk, auth: a, runner: runner, box: box, svc: account.NewService(pool, clk, log).WithSessions(a)}
}

// signIn opens a real session with a sign-in link and returns the context of a call on its socket.
func (f *fixture) signIn(t *testing.T, p seed.Person) (context.Context, auth.Identity) {
	t.Helper()
	ctx := context.Background()
	before := len(f.box.To(t, p.Email))
	if err := f.auth.RequestLink(ctx, p.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mails := f.box.To(t, p.Email)
	if len(mails) != before+1 {
		t.Fatalf("%d mails, want %d", len(mails), before+1)
	}
	m := linkInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("no link in the mail:\n%s", mails[0].Text)
	}
	id, _, err := f.auth.ConfirmLink(ctx, m[1])
	if err != nil {
		t.Fatal(err)
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id.UserID, SessionID: id.SessionID, Roles: id.Roles}), id
}

func dark() *corev1.Appearance {
	return &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_HIGH, TextSize: 125}
}

// event is one row of the outbox.
type event struct {
	scopes     []string
	entity     string
	rowVersion int64
	payload    *accountv1.AppearanceChanged
}

func (f *fixture) events(t *testing.T) []event {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT scopes, entity_id::text, row_version, payload FROM domain_events WHERE type = $1 ORDER BY created_at, row_version`,
		account.EventType)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []event
	for rows.Next() {
		var e event
		var payload []byte
		if err := rows.Scan(&e.scopes, &e.entity, &e.rowVersion, &payload); err != nil {
			t.Fatal(err)
		}
		e.payload = &accountv1.AppearanceChanged{}
		if err := proto.Unmarshal(payload, e.payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// UJ-11.S8, S13: the choice is stored with the person, so every device and the next email follow it,
// and the person's other devices hear of it live; other people keep theirs.
func TestSetAppearance_storesForThePersonAndTellsHerDevices(t *testing.T) {
	f := setup(t)
	ctx, mirjam := f.signIn(t, seed.Mirjam)
	_, lukas := f.signIn(t, seed.Lukas)

	// Never chosen: the defaults and the account's locale, version 0.
	a, locale, version, err := f.svc.Preferences(context.Background(), mirjam.UserID, mirjam.SessionID)
	if err != nil || !proto.Equal(a, account.Default()) || locale != "de-CH" || version != 0 {
		t.Fatalf("before: %v %q %d %v", a, locale, version, err)
	}

	resp, err := f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "it-CH"})
	if err != nil {
		t.Fatal(err)
	}
	if want := (&accountv1.AppearanceChanged{Appearance: dark(), Locale: "it-CH", Version: 1}); !proto.Equal(resp.GetSaved(), want) {
		t.Fatalf("saved = %v", resp.GetSaved())
	}
	// A second session of hers (another device, signed in later) reads the same.
	_, laptop := f.signIn(t, seed.Mirjam)
	a, locale, version, err = f.svc.Preferences(context.Background(), mirjam.UserID, laptop.SessionID)
	if err != nil || !proto.Equal(a, dark()) || locale != "it-CH" || version != 1 {
		t.Fatalf("on another device: %v %q %d %v", a, locale, version, err)
	}

	// The next email is Italian.
	if err := f.auth.RequestLink(context.Background(), seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if mails := f.box.To(t, seed.Mirjam.Email); !strings.Contains(mails[0].Subject, "accesso") {
		t.Fatalf("the next mail is not Italian: %q", mails[0].Subject)
	}

	// One event for her scope only, with the version.
	evs := f.events(t)
	if len(evs) != 1 || len(evs[0].scopes) != 1 || evs[0].scopes[0] != "user:"+mirjam.UserID ||
		evs[0].entity != mirjam.UserID || evs[0].rowVersion != 1 || !proto.Equal(evs[0].payload, resp.GetSaved()) {
		t.Fatalf("events = %+v", evs)
	}

	// Lukas is unaffected.
	a, locale, version, err = f.svc.Preferences(context.Background(), lukas.UserID, lukas.SessionID)
	if err != nil || !proto.Equal(a, account.Default()) || locale != "de-CH" || version != 0 {
		t.Fatalf("Lukas: %v %q %d %v", a, locale, version, err)
	}

	// A further change counts on.
	light := &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_LIGHT, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 112}
	resp, err = f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: light, Locale: "en"})
	if err != nil || resp.GetSaved().GetVersion() != 2 || resp.GetSaved().GetLocale() != "en" {
		t.Fatalf("second change: %v %v", resp, err)
	}
}

// A choice outside the board's, or no principal, or a session that has ended, changes nothing.
func TestSetAppearance_refusesUnknownValuesAndEndedSessions(t *testing.T) {
	f := setup(t)
	ctx, mirjam := f.signIn(t, seed.Mirjam)
	bad := []*accountv1.SetAppearanceRequest{
		{Appearance: nil, Locale: "de-CH"},
		{Appearance: &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_UNSPECIFIED, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 100}, Locale: "de-CH"},
		{Appearance: &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast(7), TextSize: 100}, Locale: "de-CH"},
		{Appearance: &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_HIGH, TextSize: 150}, Locale: "de-CH"},
		{Appearance: dark(), Locale: "rm"},
		{Appearance: dark(), Locale: ""},
	}
	for _, req := range bad {
		if _, err := f.svc.SetAppearance(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%v: %v", req, err)
		}
	}
	if _, err := f.svc.SetAppearance(context.Background(), &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "en"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("without a principal: %v", err)
	}
	if _, err := f.pool.Exec(context.Background(), `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, mirjam.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "en"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("after the session ended: %v", err)
	}
	// A database that fails is INTERNAL.
	broken, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.svc.SetAppearance(broken, &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "en"}); status.Code(err) != codes.Internal {
		t.Fatalf("without the database: %v", err)
	}
	if _, _, _, err := f.svc.Preferences(broken, mirjam.UserID, mirjam.SessionID); err == nil {
		t.Fatal("Preferences without the database")
	}
	a, locale, version, err := f.svc.Preferences(context.Background(), mirjam.UserID, "")
	if err != nil || !proto.Equal(a, account.Default()) || locale != "de-CH" || version != 0 || len(f.events(t)) != 0 {
		t.Fatalf("after refused calls: %v %q %d %v", a, locale, version, err)
	}
}

// The demo visitors share a persona's account: a visitor's choice stays with her session. The
// account, its next email and the other visitors on the same persona keep theirs.
func TestSetAppearance_demoSessionKeepsItsChoiceToItself(t *testing.T) {
	f := setup(t)
	demo := auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Mailer: f.box, BaseURL: "https://schule.example.ch", Demo: true})
	visitor, _, err := demo.DemoSignIn(context.Background(), seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := demo.DemoSignIn(context.Background(), seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: visitor.UserID, SessionID: visitor.SessionID, Roles: visitor.Roles})
	resp, err := f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "fr-CH"})
	if err != nil || resp.GetSaved().GetVersion() != 1 {
		t.Fatalf("demo: %v %v", resp, err)
	}
	a, locale, _, err := f.svc.Preferences(context.Background(), visitor.UserID, visitor.SessionID)
	if err != nil || !proto.Equal(a, dark()) || locale != "fr-CH" {
		t.Fatalf("the visitor's session: %v %q %v", a, locale, err)
	}
	a, locale, _, err = f.svc.Preferences(context.Background(), other.UserID, other.SessionID)
	if err != nil || !proto.Equal(a, account.Default()) || locale != "de-CH" {
		t.Fatalf("the other visitor: %v %q %v", a, locale, err)
	}
	var stored []byte
	var preferred string
	if err := f.pool.QueryRow(context.Background(), `SELECT appearance, preferred_locale FROM users WHERE user_id = $1::uuid`, visitor.UserID).Scan(&stored, &preferred); err != nil || stored != nil || preferred != "de-CH" {
		t.Fatalf("the account changed: %v %q %v", stored, preferred, err)
	}
	if evs := f.events(t); len(evs) != 1 || len(evs[0].scopes) != 1 || evs[0].scopes[0] != "session:"+visitor.SessionID {
		t.Fatalf("events = %+v", evs)
	}
	// A stored value that does not decode is an error, not the defaults.
	if _, err := f.pool.Exec(context.Background(), `UPDATE auth_sessions SET demo_appearance = '\xff'::bytea WHERE session_id = $1::uuid`, visitor.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.svc.Preferences(context.Background(), visitor.UserID, visitor.SessionID); err == nil {
		t.Fatal("a broken demo appearance decoded")
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET appearance = '\xff'::bytea WHERE user_id = $1::uuid`, visitor.UserID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.svc.Preferences(context.Background(), other.UserID, other.SessionID); err == nil {
		t.Fatal("a broken appearance decoded")
	}
}

// The account page's sign-in methods (UJ-11.S14): the link's address, and the password once set,
// with its date; a demo session cannot set one; an ended session gets UNAUTHENTICATED.
func TestGetSignInMethods_listsThePasswordOnceSet(t *testing.T) {
	f := setup(t)
	ctx, id := f.signIn(t, seed.Mirjam)
	res, err := f.svc.GetSignInMethods(ctx, &accountv1.GetSignInMethodsRequest{})
	if err != nil || res.GetEmail() != seed.Mirjam.Email || res.GetPassword() || res.GetPasswordSetAt() != nil || !res.GetCanSetPassword() {
		t.Fatalf("before: %v %v", res, err)
	}
	f.clock.Advance(time.Hour)
	// A first password needs a fresh sign-in (AUTH-AND-SECURITY §1): she signs in again on another tab.
	_, fresh := f.signIn(t, seed.Mirjam)
	if err := f.auth.SetPassword(context.Background(), fresh, "Sonnenblume-2027", ""); err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.GetSignInMethods(ctx, &accountv1.GetSignInMethodsRequest{})
	if err != nil || !res.GetPassword() || !res.GetPasswordSetAt().AsTime().Equal(testfx.FixtureStart().Add(time.Hour)) {
		t.Fatalf("after: %v %v", res, err)
	}

	demo := auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Mailer: f.box, BaseURL: "https://schule.example.ch", Demo: true})
	visitor, _, err := demo.DemoSignIn(context.Background(), seed.Lukas.Email)
	if err != nil {
		t.Fatal(err)
	}
	vctx := session.WithPrincipal(context.Background(), session.Principal{UserID: visitor.UserID, SessionID: visitor.SessionID, Roles: visitor.Roles})
	if res, err := f.svc.GetSignInMethods(vctx, &accountv1.GetSignInMethodsRequest{}); err != nil || res.GetCanSetPassword() || res.GetPassword() {
		t.Fatalf("demo: %v %v", res, err)
	}

	if _, err := f.pool.Exec(context.Background(), `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GetSignInMethods(ctx, &accountv1.GetSignInMethodsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("ended session: %v", err)
	}
	if _, err := f.svc.GetSignInMethods(context.Background(), &accountv1.GetSignInMethodsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no principal: %v", err)
	}
}

// SetAppearance takes the account's row before it reads or updates its session (the lock order of the
// auth tables, auth.lockAccount): while the account's row is held, it waits there and has locked no
// session row yet (the holder's NOWAIT probe of the session succeeds).
func TestSetAppearance_locksTheAccountBeforeTheSession(t *testing.T) {
	f := setup(t)
	ctx, id := f.signIn(t, seed.Mirjam)
	bg := context.Background()
	tx, err := f.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, id.UserID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.SetAppearance(ctx, &accountv1.SetAppearanceRequest{Appearance: dark(), Locale: "en"})
		done <- err
	}()
	testfx.Eventually(t, "SetAppearance waits for the account's row", func() bool {
		var waiting int
		if err := f.pool.QueryRow(bg, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		return waiting > 0
	})
	if _, err := tx.Exec(bg, `SELECT 1 FROM auth_sessions WHERE session_id = $1::uuid FOR UPDATE NOWAIT`, id.SessionID); err != nil {
		t.Fatalf("SetAppearance locked its session before the account's row: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
