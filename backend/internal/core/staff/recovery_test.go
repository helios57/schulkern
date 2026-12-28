package staff_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const baseURL = "https://schule.example.ch"

var (
	signInLink   = regexp.MustCompile(`/login/confirm#([A-Za-z0-9_-]{43})(\s|$)`)
	recoveryLink = regexp.MustCompile(`https://schule\.example\.ch/login/recovery#([A-Za-z0-9_-]{43})(\s|$)`)
)

type fixture struct {
	pool   *pgxpool.Pool
	clock  *clocktest.FakeClock
	box    *testfx.Mailbox
	auth   *auth.Service
	runner *jobs.Runner
	svc    *staff.Service
	people *people.Service

	mu    sync.Mutex
	ended []string
	facts []string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart())}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	f.box = testfx.NewMailbox(t, f.clock)
	f.runner = jobs.NewRunner(f.pool, f.clock, log)
	f.auth = auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: log, Mailer: f.box, BaseURL: baseURL, FieldKeys: keys})
	f.auth.Register(f.runner)
	notify.NewSender(f.pool, f.box, baseURL, log).Register(f.runner)
	end := func(ids []string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ended = append(f.ended, ids...)
	}
	f.people = people.NewService(f.pool, f.clock, log, "").Attach(f.box, f.runner, end).OnFactsChanged(func(ids []string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.facts = append(f.facts, ids...)
	})
	f.svc = staff.NewService(f.pool, f.clock, log, "", func() {}, end).WithPeople(f.people).Register(f.runner)
	f.people.OnLastRole(f.svc.EndLastRole)
	return f
}

func (f *fixture) run(t *testing.T) {
	t.Helper()
	if _, err := f.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) id(t *testing.T, email string) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// signIn opens a real session with a sign-in link and returns the context of a call on its socket.
func (f *fixture) signIn(t *testing.T, email string) (context.Context, auth.Identity, auth.Tokens) {
	t.Helper()
	ctx := context.Background()
	if err := f.auth.RequestLink(ctx, email); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	m := signInLink.FindStringSubmatch(f.box.To(t, email)[0].Text)
	if m == nil {
		t.Fatalf("no link in the newest mail to %s", email)
	}
	id, tokens, err := f.auth.ConfirmLink(ctx, m[1])
	if err != nil {
		t.Fatal(err)
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id.UserID, SessionID: id.SessionID, Roles: id.Roles}), id, tokens
}

// secondAdmin makes the secretary's colleague Petra Lang a school admin too.
func (f *fixture) secondAdmin(t *testing.T) string {
	t.Helper()
	email := "petra.lang@example.ch"
	f.exec(t, `UPDATE users SET roles = roles | $2, status = 'ACTIVE' WHERE email = $1`, email, int32(authz.RoleSchoolAdmin))
	return email
}

func key(n int) string {
	return "0194a000-0000-7000-8000-" + strings.Repeat("0", 10) + string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func (f *fixture) open(ctx context.Context, n int, userID, reason string) (*corev1.StaffRecovery, error) {
	res, err := f.svc.OpenStaffRecovery(ctx, &corev1.OpenStaffRecoveryRequest{IdempotencyKey: key(n), UserId: userID, CheckedInPerson: true, Reason: reason})
	return res.GetRecovery(), err
}

func (f *fixture) approve(ctx context.Context, n int, id string) error {
	_, err := f.svc.ApproveStaffRecovery(ctx, &corev1.ApproveStaffRecoveryRequest{IdempotencyKey: key(n), RecoveryId: id})
	return err
}

func (f *fixture) decline(ctx context.Context, n int, id, reason string) error {
	_, err := f.svc.DeclineStaffRecovery(ctx, &corev1.DeclineStaffRecoveryRequest{IdempotencyKey: key(n), RecoveryId: id, Reason: reason})
	return err
}

func (f *fixture) withdraw(ctx context.Context, n int, id string) error {
	_, err := f.svc.WithdrawStaffRecovery(ctx, &corev1.WithdrawStaffRecoveryRequest{IdempotencyKey: key(n), RecoveryId: id})
	return err
}

func want(t *testing.T, name string, err error, code codes.Code, message string) {
	t.Helper()
	if got := status.Convert(err); got.Code() != code || got.Message() != message {
		t.Errorf("%s: %v, want %s %q", name, err, code, message)
	}
}

// notices renders the newest notice of a person as her list shows it.
func (f *fixture) newest(t *testing.T, userID string, roles authz.Role) notify.Entry {
	t.Helper()
	list, _, err := notify.NewReader(notify.NewRegistry()).List(context.Background(), f.pool, authz.Subject{UserID: userID, Roles: roles}, f.clock.Now(), i18n.DeCH, 1)
	if err != nil || len(list) != 1 {
		t.Fatalf("the list of %s: %v, %v", userID, list, err)
	}
	return list[0]
}

const lost = "Telefon verloren, im Büro mit Ausweis geprüft"

// UJ-11.S3 (Go): opened, it changes nothing; approved by another person, every way in ends, the sockets close and the
// link, single use and valid 15 minutes, opens a session that can only set up a new second factor.
func TestRecovery_twoPeople(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	_, lukasID, lukasTokens := f.signIn(t, seed.Lukas.Email)
	lukas := lukasID.UserID
	begun, err := f.auth.BeginTOTP(ctx, lukasID, "")
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTPCode(begun.Secret, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.ActivateTOTP(ctx, lukasID, code, ""); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO auth_passwords (user_id, hash, set_at) VALUES ($1::uuid, '$argon2id$x', $2)`, lukas, f.clock.Now())
	f.exec(t, `INSERT INTO auth_passkeys (user_id, credential_id, public_key, sign_count, backup_eligible, backup_state, label, created_at)
		VALUES ($1::uuid, '\x01', '\x02', 0, false, false, 'Laptop', $2)`, lukas, f.clock.Now())

	f.exec(t, `INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at) VALUES ('GOOGLE', 'g-1', $1::uuid, $2)`, lukas, f.clock.Now())
	f.exec(t, `INSERT INTO ical_feeds (user_id, kind, token_hash, created_at) VALUES ($1::uuid, 'TEACHER', decode(repeat('01', 32), 'hex'), $2)`, lukas, f.clock.Now())
	f.exec(t, `INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		VALUES ($1::uuid, 'Werkzeug', decode(repeat('02', 32), 'hex'), 'READ', 8, $2::timestamptz, $2::timestamptz + interval '30 days')`, lukas, f.clock.Now())
	if err := f.auth.RequestLink(ctx, seed.Lukas.Email); err != nil { // an older link still in his mailbox
		t.Fatal(err)
	}
	f.run(t)
	older := signInLink.FindStringSubmatch(f.box.To(t, seed.Lukas.Email)[0].Text)

	r, err := f.open(andrea, 1, lukas, "  "+lost+" ")
	if err != nil || r.GetState() != corev1.StaffRecoveryState_STAFF_RECOVERY_STATE_OPEN || r.GetName() != "Lukas Meier" || r.GetReason() != lost ||
		r.GetOpenedByName() != "Andrea Brunner" || !r.GetOpenedByMe() {
		t.Fatalf("opened: %v, %v", r, err)
	}
	if again, err := f.open(andrea, 2, lukas, "nochmals"); err != nil || again.GetId() != r.GetId() || again.GetReason() != lost {
		t.Fatalf("the own one again: %v, %v", again, err)
	}
	if _, err := f.auth.Authenticate(ctx, lukasTokens.Session); err != nil {
		t.Fatalf("an open recovery ends his session: %v", err)
	}
	// He is told at once, in his list and by an email of its own: he can object when it was not he.
	f.run(t)
	if n := f.newest(t, lukas, lukasID.Roles); !strings.Contains(n.What, "Warst du das nicht? Melde es sofort dem Sekretariat.") || n.Topic != "Wiederherstellung" {
		t.Fatalf("Lukas' notice: %+v", n)
	}
	if m := f.box.To(t, seed.Lukas.Email)[0]; m.Subject != "Wiederherstellung deines Kontos bei "+seed.SchoolName+" eröffnet" ||
		!strings.Contains(m.Text, "Warst du das nicht? Melde es sofort dem Sekretariat.") || strings.Contains(m.Text, "/login/") || strings.Contains(m.Text, lost) {
		t.Fatalf("Lukas' email: %s\n%s", m.Subject, m.Text)
	}
	if n := f.newest(t, karinID.UserID, karinID.Roles); n.What != "Für Lukas Meier eröffnet, wartet auf deine Bewilligung" || n.Topic != "Wiederherstellung" ||
		n.Link != "/people/"+lukas || n.By != "Andrea Brunner (Sekretariat)" {
		t.Fatalf("Karin's notice: %+v", n)
	}
	todo, err := staff.OpenRecoveries(ctx, f.pool, karinID.UserID)
	if err != nil || len(todo) != 1 || todo[0].GetId() != r.GetId() {
		t.Fatalf("Karin's to-do: %v, %v", todo, err)
	}
	standing, err := f.svc.GetStaffStanding(karin, &corev1.GetStaffStandingRequest{UserId: lukas})
	if err != nil || standing.GetRecovery().GetId() != r.GetId() || standing.GetRecovery().GetOpenedByMe() {
		t.Fatalf("the standing: %v, %v", standing, err)
	}

	// Her second factor is stale: nothing happens until she confirms it.
	f.exec(t, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, karinID.UserID, f.clock.Now())
	want(t, "a stale factor", f.approve(karin, 3, r.GetId()), codes.FailedPrecondition, auth.StepUpRequired)
	if n := f.count(t, `SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid`, lukas); n != 1 {
		t.Fatal("the refused approval revoked something")
	}
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, karinID.SessionID, f.clock.Now())
	if err := f.approve(karin, 3, r.GetId()); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(karin, 3, r.GetId()); err != nil {
		t.Fatalf("the same key again: %v", err)
	}
	if !slices.Equal(f.ended, []string{lukasID.SessionID}) {
		t.Fatalf("closed sockets %v", f.ended)
	}
	for _, table := range []string{"auth_totp", "auth_passkeys", "auth_passwords", "auth_recovery_codes", "auth_oauth_links", "ical_feeds",
		"auth_email_tokens", "auth_sessions"} {
		if n := f.count(t, `SELECT count(*) FROM `+table+` WHERE user_id = $1::uuid`, lukas); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE user_id = $1::uuid AND revoked_at IS NULL`, lukas); n != 0 {
		t.Errorf("%d API keys still work", n)
	}
	if _, _, err := f.auth.ConfirmLink(ctx, older[1]); !errors.Is(err, auth.ErrLinkInvalid) {
		t.Errorf("the older sign-in link: %v", err)
	}
	if _, _, err := f.auth.Refresh(ctx, lukasTokens.Refresh); err == nil {
		t.Error("his refresh token still works")
	}
	f.run(t)
	if n := f.newest(t, andreaID.UserID, andreaID.Roles); n.What != "Für Lukas Meier: offen → bewilligt, der Link ist unterwegs" {
		t.Fatalf("Andrea's notice: %+v", n)
	}
	mail := f.box.To(t, seed.Lukas.Email)[0]
	link := recoveryLink.FindStringSubmatch(mail.Text)
	if link == nil || !strings.Contains(mail.Text, "15 Minuten") || !strings.Contains(mail.Text, "Warst du das nicht? Melde es sofort dem Sekretariat.") {
		t.Fatalf("the link mail:\n%s", mail.Text)
	}
	back, _, err := f.auth.ConfirmLink(ctx, link[1])
	if err != nil || back.UserID != lukas || back.State != auth.StateSetupRequired || !back.Recovered {
		t.Fatalf("after the link: %+v, %v", back, err)
	}
	if _, err := f.auth.IssueTicket(ctx, back); err == nil {
		t.Error("a ticket before the new factor")
	}
	if _, _, err := f.auth.ConfirmLink(ctx, link[1]); err == nil {
		t.Error("the link works twice")
	}
	// The trail names both people and the reason; nothing of it is a plain change.
	var entries []string
	rows, err := f.pool.Query(ctx, `
		SELECT action || '|' || a.first_name || '|' || coalesce(before_value, '') || '|' || reason
		FROM admin_audit_log l JOIN users a ON a.user_id = l.actor_user_id WHERE subject_id = $1::uuid ORDER BY at, entry_id`, lukas)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	if !slices.Equal(entries, []string{"RECOVERY_OPENED|Andrea||" + lost, "RECOVERY_APPROVED|Karin|Andrea Brunner|" + lost}) {
		t.Fatalf("the trail: %v", entries)
	}
	// Shown for a week, then the page is as before.
	if s, err := f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas}); err != nil || s.GetRecovery().GetDecidedByName() != "Karin Tobler" {
		t.Fatalf("decided: %v, %v", s, err)
	}
	f.clock.Advance(staff.RecoveryShown)
	if s, err := f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas}); err != nil || s.GetRecovery() != nil {
		t.Fatalf("a week later: %v, %v", s, err)
	}
}

// A link that is not opened within 15 minutes is refused.
func TestRecovery_theLinkRunsOut(t *testing.T) {
	f := setup(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	r, err := f.open(andrea, 1, f.id(t, seed.Lukas.Email), lost)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.approve(karin, 2, r.GetId()); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	link := recoveryLink.FindStringSubmatch(f.box.To(t, seed.Lukas.Email)[0].Text)
	f.clock.Advance(auth.RecoveryTTL)
	if _, _, err := f.auth.ConfirmLink(context.Background(), link[1]); err == nil {
		t.Fatal("the link works after 15 minutes")
	}
}

// UJ-11.E2, E41 (Go): the opener never decides, whatever roles she holds, nor the person herself; a check that was not
// confirmed, a missing reason, an account that cannot use a link and the only school admin open nothing.
func TestRecovery_refusals(t *testing.T) {
	f := setup(t)
	petra := f.secondAdmin(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	petraCtx, petraID, _ := f.signIn(t, petra)
	lukas := f.id(t, seed.Lukas.Email)

	_, err := f.svc.OpenStaffRecovery(andrea, &corev1.OpenStaffRecoveryRequest{IdempotencyKey: key(1), UserId: lukas, Reason: lost})
	want(t, "not checked in person", err, codes.InvalidArgument, "checked")
	_, err = f.open(andrea, 1, lukas, "  ")
	want(t, "no reason", err, codes.InvalidArgument, "reason")
	_, err = f.open(andrea, 1, lukas, strings.Repeat("x", staff.MaxReason+1))
	want(t, "a long reason", err, codes.InvalidArgument, "reason")
	_, err = f.open(andrea, 1, "Lukas", lost)
	want(t, "no ID", err, codes.NotFound, "not found")
	_, err = f.open(andrea, 1, f.id(t, seed.Mirjam.Email), lost)
	want(t, "a guardian", err, codes.NotFound, "not found")
	_, err = f.open(karin, 1, karinID.UserID, lost)
	want(t, "her own account", err, codes.FailedPrecondition, "self")
	_, err = f.open(context.Background(), 1, lukas, lost)
	want(t, "without a session", err, codes.Unauthenticated, "no session")
	res, err := f.svc.OpenStaffRecovery(andrea, &corev1.OpenStaffRecoveryRequest{UserId: lukas, CheckedInPerson: true, Reason: lost})
	if res == nil || status.Convert(err).Message() != "idempotency_key" {
		t.Errorf("without a key: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM recovery_requests`); n != 0 {
		t.Fatalf("%d recoveries opened", n)
	}
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, lukas)
	_, err = f.open(andrea, 1, lukas, lost)
	want(t, "a locked account", err, codes.FailedPrecondition, "not_active")
	f.exec(t, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, lukas)

	// Karin opens it herself: she cannot decide it, also not with a second role.
	r, err := f.open(karin, 2, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, karinID.UserID, int32(authz.RoleSecretary))
	want(t, "the opener approves", f.approve(karin, 3, r.GetId()), codes.FailedPrecondition, "opener")
	want(t, "the opener declines", f.decline(karin, 3, r.GetId(), "doch nicht"), codes.FailedPrecondition, "opener")
	if todo, err := staff.OpenRecoveries(context.Background(), f.pool, karinID.UserID); err != nil || len(todo) != 0 {
		t.Errorf("her own opening is a to-do for her: %v, %v", todo, err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE recovery_requests SET state = 'APPROVED', decided_by = opened_by, decided_at = $1`, f.clock.Now()); err == nil {
		t.Error("the database lets one person open and approve")
	}
	want(t, "no such recovery", f.approve(petraCtx, 4, key(99)), codes.NotFound, "not found")
	want(t, "no ID", f.approve(petraCtx, 4, "x"), codes.NotFound, "not found")
	want(t, "declined without a reason", f.decline(petraCtx, 4, r.GetId(), ""), codes.InvalidArgument, "reason")

	// The secretary opens it again: Karin is told and may decide this one.
	again, err := f.open(andrea, 5, lukas, "neu geprüft")
	if err != nil || again.GetId() == r.GetId() {
		t.Fatalf("opened again: %v, %v", again, err)
	}
	if n := f.newest(t, karinID.UserID, karinID.Roles); n.What != "Für Lukas Meier eröffnet, wartet auf deine Bewilligung" {
		t.Errorf("Karin's newest notice: %s", n.What)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2`, karinID.UserID, notify.KindRecoveryDecided); n != 1 {
		t.Errorf("%d notices that hers was replaced", n)
	}
	want(t, "the replaced one", f.approve(petraCtx, 6, r.GetId()), codes.FailedPrecondition, "not_open")

	// A person never decides about herself; an admin whose role is gone decides nothing.
	own, err := f.open(andrea, 7, petraID.UserID, lost)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "about herself", f.approve(petraCtx, 8, own.GetId()), codes.FailedPrecondition, "self")
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, petraID.UserID, int32(authz.RoleTeacher))
	want(t, "without the role", f.approve(petraCtx, 9, again.GetId()), codes.PermissionDenied, "not_admin")
	// Karin is the only school admin now: nobody could approve hers.
	_, err = f.open(andrea, 10, karinID.UserID, lost)
	want(t, "the only school admin", err, codes.FailedPrecondition, "sole_admin")
	// Locked meanwhile: a link would lead nowhere.
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, lukas)
	want(t, "locked meanwhile", f.approve(karin, 11, again.GetId()), codes.FailedPrecondition, "not_active")
	want(t, "a key of another command", f.decline(andrea, 5, again.GetId(), "x"), codes.InvalidArgument, "idempotency_key")
}

// UJ-11.S40 (Go): declined with a reason, it changes nothing for the person, the opener reads why, and a new one can
// be opened.
func TestRecovery_declined(t *testing.T) {
	f := setup(t)
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	_, lukasID, lukasTokens := f.signIn(t, seed.Lukas.Email)
	r, err := f.open(andrea, 1, lukasID.UserID, lost)
	if err != nil {
		t.Fatal(err)
	}
	const why = "Bitte zuerst die Codes im Safe prüfen."
	res, err := f.svc.DeclineStaffRecovery(karin, &corev1.DeclineStaffRecoveryRequest{IdempotencyKey: key(2), RecoveryId: r.GetId(), Reason: why})
	if err != nil || res.GetRecovery().GetDeclineReason() != why || res.GetRecovery().GetDecidedByName() != "Karin Tobler" {
		t.Fatalf("declined: %v, %v", res, err)
	}
	if n := f.newest(t, andreaID.UserID, andreaID.Roles); n.What != "Für Lukas Meier: offen → abgelehnt" || n.Message != why {
		t.Fatalf("Andrea's notice: %+v", n)
	}
	if _, err := f.auth.Authenticate(context.Background(), lukasTokens.Session); err != nil || len(f.ended) != 0 {
		t.Fatalf("his session: %v, ended %v", err, f.ended)
	}
	want(t, "approved after all", f.approve(karin, 3, r.GetId()), codes.FailedPrecondition, "not_open")
	if again, err := f.open(andrea, 4, lukasID.UserID, "Codes sind weg"); err != nil || again.GetId() == r.GetId() {
		t.Fatalf("a new one: %v, %v", again, err)
	}
}

// Two school admins decide at the same moment: one decision counts, and an approval sends one link.
func TestRecovery_decidedOnce(t *testing.T) {
	f := setup(t)
	petra := f.secondAdmin(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	petraCtx, _, _ := f.signIn(t, petra)
	r, err := f.open(andrea, 1, f.id(t, seed.Lukas.Email), lost)
	if err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i, decide := range []func() error{
		func() error { return f.approve(karin, 2, r.GetId()) }, func() error { return f.approve(petraCtx, 3, r.GetId()) },
		func() error { return f.decline(karin, 4, r.GetId(), "nein") }, func() error { return f.decline(petraCtx, 5, r.GetId(), "nein") },
	} {
		wg.Go(func() { errs[i] = decide() })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if status.Convert(err).Message() != "not_open" {
			t.Errorf("a second decision: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d decisions", won)
	}
	links := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1`, auth.JobRecoveryLink)
	if approved := f.count(t, `SELECT count(*) FROM recovery_requests WHERE state = 'APPROVED'`); links != approved {
		t.Fatalf("%d links for %d approvals", links, approved)
	}
}

// A database that fails is INTERNAL and says nothing more.
func TestRecovery_databaseErrors(t *testing.T) {
	f := setup(t)
	f.secondAdmin(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas := f.id(t, seed.Lukas.Email)
	r, err := f.open(andrea, 1, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", key(99), f.id(t, seed.Mirjam.Email)} {
		_, err := f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: id})
		want(t, "the standing of "+id, err, codes.NotFound, "not found")
	}
	_, err = f.svc.GetStaffStanding(context.Background(), &corev1.GetStaffStandingRequest{UserId: lukas})
	want(t, "the standing without a session", err, codes.Unauthenticated, "no session")
	want(t, "approving without a session", f.approve(context.Background(), 2, r.GetId()), codes.Unauthenticated, "no session")
	want(t, "declining without a session", f.decline(context.Background(), 2, r.GetId(), "x"), codes.Unauthenticated, "no session")
	want(t, "withdrawing without a session", f.withdraw(context.Background(), 2, r.GetId()), codes.Unauthenticated, "no session")
	f.exec(t, `ALTER TABLE admin_audit_log RENAME TO gone`)
	for name, err := range map[string]error{
		"open":    func() error { _, err := f.open(karin, 3, lukas, lost); return err }(),
		"approve": f.approve(karin, 4, r.GetId()),
		"decline": f.decline(karin, 5, r.GetId(), "nein"),
	} {
		want(t, name+" without the trail", err, codes.Internal, "internal")
	}
	f.exec(t, `ALTER TABLE recovery_requests RENAME TO gone_too`)
	_, err = f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas})
	want(t, "the standing without its table", err, codes.Internal, "internal")
	if _, err := staff.OpenRecoveries(context.Background(), f.pool, karinID.UserID); err == nil {
		t.Error("the to-do without its table")
	}
	f.pool.Close()
	want(t, "a closed pool", f.approve(karin, 6, r.GetId()), codes.Internal, "internal")
	_, err = f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas})
	want(t, "the standing on a closed pool", err, codes.Internal, "internal")
}
