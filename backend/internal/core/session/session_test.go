package session_test

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var linkInMail = regexp.MustCompile(`/login/confirm#([A-Za-z0-9_-]{43})(\s|$)`)

// signIn opens a real session with a sign-in link and returns its identity.
func signIn(t *testing.T, svc *auth.Service, runner *jobs.Runner, box *testfx.Mailbox, p seed.Person) auth.Identity {
	t.Helper()
	ctx := context.Background()
	if err := svc.RequestLink(ctx, p.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mails := box.To(t, p.Email)
	if len(mails) == 0 {
		t.Fatal("no mail")
	}
	m := linkInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("no link in the mail:\n%s", mails[0].Text)
	}
	id, _, err := svc.ConfirmLink(ctx, m[1])
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWhoAmI_answersFromTheSessionWithTodayOfTheServer(t *testing.T) {
	pool := testfx.NewPool(t)
	// Late in the evening in Zurich, already the next day in UTC: today is Zurich's.
	clk := clocktest.NewFakeClock(time.Date(2027, 1, 11, 23, 30, 0, 0, time.UTC))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(pool, clk, log)
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: log, Mailer: box, BaseURL: "https://schule.example.ch"})
	svc.Register(runner)
	id := signIn(t, svc, runner, box, seed.Mirjam)

	who := session.New(svc, clk, nil)
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: id.UserID, SessionID: id.SessionID, Roles: id.Roles})
	got, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.UserId != id.UserID || got.FirstName != "Mirjam" || got.LastName != "Keller" || got.Email != seed.Mirjam.Email ||
		got.Locale != "de-CH" || !slices.Equal(got.Roles, []corev1.Role{corev1.Role_ROLE_GUARDIAN}) || len(got.Features) != 0 {
		t.Fatalf("WhoAmI = %+v", got)
	}
	if d := got.Today; d.Year != 2027 || d.Month != 1 || d.Day != 12 {
		t.Fatalf("today = %v, want 2027-01-12 (Zurich)", d)
	}
	if a := got.Appearance; a.Scheme != corev1.Scheme_SCHEME_DEVICE || a.Contrast != corev1.Contrast_CONTRAST_NORMAL || a.TextSize != 100 {
		t.Fatalf("appearance = %v", a)
	}
	withFeatures := session.New(svc, clk, func() []string { return []string{"epochs"} }).Installation("test", "3f2a91c")
	if got, err := withFeatures.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || !slices.Equal(got.Features, []string{"epochs"}) ||
		got.Env != "test" || got.Build != "3f2a91c" {
		t.Fatalf("features, env and build: %v, %v", got, err)
	}

	// A database that fails is INTERNAL, not a signed-out session.
	broken, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := who.WhoAmI(broken, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("without the database: %v", err)
	}

	// No principal, or a session that has ended since the socket opened: UNAUTHENTICATED.
	if _, err := who.WhoAmI(context.Background(), &corev1.WhoAmIRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("without a principal: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM auth_sessions`); err != nil {
		t.Fatal(err)
	}
	if _, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("after the session ended: %v", err)
	}
}

func TestRoles_inBitOrder(t *testing.T) {
	got := session.Roles(authz.RoleSchoolAdmin | authz.RoleTeacher | authz.RoleGuardian)
	want := []corev1.Role{corev1.Role_ROLE_GUARDIAN, corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SCHOOL_ADMIN}
	if !slices.Equal(got, want) {
		t.Fatalf("Roles = %v, want %v", got, want)
	}
	// Every role of authz has its enum value with the same name.
	for _, r := range authz.Role(1<<10 - 1).Each() {
		if v := session.Roles(r); len(v) != 1 || v[0].String() != "ROLE_"+r.String() {
			t.Errorf("%s maps to %v", r, v)
		}
	}
	if _, ok := session.PrincipalFrom(session.WithPrincipal(context.Background(), session.Principal{UserID: "u"})); ok {
		t.Fatal("a principal without a session is none")
	}
}

// WhoAmI reports the appearance, the locale and their version from where WithPreferences says
// (internal/core/account in the installation); a failing read is INTERNAL.
func TestWhoAmI_reportsThePreferences(t *testing.T) {
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(pool, clk, log)
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: log, Mailer: box, BaseURL: "https://schule.example.ch"})
	svc.Register(runner)
	id := signIn(t, svc, runner, box, seed.Mirjam)
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: id.UserID, SessionID: id.SessionID, Roles: id.Roles})

	dark := &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_HIGH, TextSize: 125}
	var asked [2]string
	who := session.New(svc, clk, nil).WithPreferences(func(_ context.Context, userID, sessionID string) (*corev1.Appearance, string, int64, error) {
		asked = [2]string{userID, sessionID}
		return dark, "it-CH", 4, nil
	})
	got, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{})
	if err != nil || got.Appearance != dark || got.Locale != "it-CH" || got.AppearanceVersion != 4 || asked != [2]string{id.UserID, id.SessionID} {
		t.Fatalf("WhoAmI = %v, %v (asked %v)", got, err, asked)
	}
	failing := session.New(svc, clk, nil).WithPreferences(func(context.Context, string, string) (*corev1.Appearance, string, int64, error) {
		return nil, "", 0, context.Canceled
	})
	if _, err := failing.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("a failing read: %v", err)
	}
	// The own grade labels of the school (slice 1D.16) come from where WithGradeLabels says.
	labelled := session.New(svc, clk, nil).WithGradeLabels(func(context.Context) ([]*corev1.GradeLabel, error) {
		return []*corev1.GradeLabel{{Grade: 9, Label: "7. Klasse"}}, nil
	})
	if got, err := labelled.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || len(got.GradeLabels) != 1 || got.GradeLabels[0].Label != "7. Klasse" {
		t.Fatalf("grade labels: %v, %v", got, err)
	}
	// So do its own names of the roles (slice 9B.9).
	named := session.New(svc, clk, nil).WithRoleNames(func(context.Context) ([]*corev1.RoleName, error) {
		return []*corev1.RoleName{{Role: "CARE_STAFF", Name: "Hort-Team"}}, nil
	})
	if got, err := named.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || len(got.RoleNames) != 1 || got.RoleNames[0].Name != "Hort-Team" {
		t.Fatalf("role names: %v, %v", got, err)
	}
	nameless := session.New(svc, clk, nil).WithRoleNames(func(context.Context) ([]*corev1.RoleName, error) { return nil, context.Canceled })
	if _, err := nameless.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("failing role names: %v", err)
	}
	broken := session.New(svc, clk, nil).WithGradeLabels(func(context.Context) ([]*corev1.GradeLabel, error) { return nil, context.Canceled })
	if _, err := broken.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("failing grade labels: %v", err)
	}
}

// A call with a personal API key (slice 1D.20) has no session: WhoAmI reads the person as she is now, with the roles
// the key acts with; a locked account is UNAUTHENTICATED.
func TestWhoAmI_ofAPersonalAPIKey(t *testing.T) {
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: log})
	var userID string
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	p := session.Principal{UserID: userID, Roles: authz.RoleSchoolAdmin, APIKeyID: "key", APIKeyName: "Claude Datenübernahme"}
	if got, ok := session.PrincipalFrom(session.WithPrincipal(context.Background(), p)); !ok || !got.ViaAPIKey() {
		t.Fatal("a principal of a key is one")
	}
	who := session.New(svc, clk, nil)
	got, err := who.WhoAmI(session.WithPrincipal(context.Background(), p), &corev1.WhoAmIRequest{})
	if err != nil || got.Email != seed.Karin.Email || !slices.Equal(got.Roles, []corev1.Role{corev1.Role_ROLE_SCHOOL_ADMIN}) {
		t.Fatalf("WhoAmI of a key: %v %v", got, err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := who.WhoAmI(session.WithPrincipal(context.Background(), p), &corev1.WhoAmIRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a locked account: %v", err)
	}
}

// UJ-11.S5: a chosen view narrows the roles; it never gives one.
func TestPrincipal_inView(t *testing.T) {
	both := session.Principal{UserID: "a", Roles: authz.RoleTeacher | authz.RoleGuardian}
	for view, want := range map[corev1.Role]authz.Role{
		corev1.Role_ROLE_TEACHER: authz.RoleTeacher, corev1.Role_ROLE_GUARDIAN: authz.RoleGuardian,
		corev1.Role_ROLE_UNSPECIFIED: both.Roles, corev1.Role_ROLE_SCHOOL_ADMIN: both.Roles, 99: both.Roles,
	} {
		if got := both.InView(view); got.Roles != want || got.UserID != "a" {
			t.Errorf("%v: %v, want %v", view, got.Roles, want)
		}
	}
	if both.Roles != authz.RoleTeacher|authz.RoleGuardian {
		t.Error("the person herself changed")
	}
}

type inView corev1.Role

func (v inView) GetView() corev1.Role { return corev1.Role(v) }

// UJ-11.S5: the request of a call names the view, one that names none keeps every role, and a view she does not hold is refused.
func TestWithView(t *testing.T) {
	bg := context.Background()
	both := authz.RoleTeacher | authz.RoleGuardian
	ctx := session.WithPrincipal(bg, session.Principal{UserID: "a", SessionID: "s", Roles: both})
	for name, c := range map[string]struct {
		req  any
		want authz.Role
	}{"the guardian's": {inView(corev1.Role_ROLE_GUARDIAN), authz.RoleGuardian}, "none": {inView(0), both}, "no field": {&corev1.WhoAmIRequest{}, both}} {
		got, err := session.WithView(ctx, c.req)
		if p, _ := session.PrincipalFrom(got); err != nil || p.Roles != c.want || p.SessionID != "s" {
			t.Errorf("%s: %v, %v", name, p, err)
		}
		// Her account stays what it is in every view.
		if roles := session.AccountRoles(got); roles != both {
			t.Errorf("%s: the account has the roles %d", name, roles)
		}
	}
	for name, view := range map[string]corev1.Role{"a role she has not": corev1.Role_ROLE_SCHOOL_ADMIN, "no role": 99} {
		if _, err := session.WithView(ctx, inView(view)); status.Code(err) != codes.PermissionDenied || status.Convert(err).Message() != session.ErrView {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := session.WithView(bg, inView(corev1.Role_ROLE_GUARDIAN))
	if _, ok := session.PrincipalFrom(got); ok || err != nil {
		t.Errorf("a view made a principal: %v", err)
	}
}

// A paired tablet (slice 3A.5) is no person: WhoAmI answers with its name and its view, without an account, and nobody asks whether it writes in year
// reports; one that is no longer paired is UNAUTHENTICATED.
func TestWhoAmI_ofAPairedTablet(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: slog.New(slog.DiscardHandler)})
	var id string
	if err := pool.QueryRow(ctx, `
		INSERT INTO device_pairings (name, scope, locale, paired_at, session_hash, session_expires_at, refresh_hash, last_seen_at)
		VALUES ('Tablet Küche', 'kitchen', 'fr-CH', $1, decode(repeat('01', 32), 'hex'), $1::timestamptz + interval '15 minutes', decode(repeat('02', 32), 'hex'), $1)
		RETURNING device_id::text`, clk.Now()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	asked := false
	who := session.New(svc, clk, nil).WithYearReports(func(context.Context, string, authz.Role) (bool, error) { asked = true; return true, nil })
	tablet := session.WithPrincipal(ctx, session.Principal{SessionID: id, Device: "kitchen"})
	got, err := who.WhoAmI(tablet, &corev1.WhoAmIRequest{})
	if err != nil || got.FirstName != "Tablet Küche" || got.Locale != "fr-CH" || got.Device != "kitchen" || got.UserId+got.Email != "" || len(got.Roles) != 0 || got.YearReports || asked {
		t.Fatalf("WhoAmI of a tablet: %v, %v (asked %t)", got, err, asked)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM device_pairings`); err != nil {
		t.Fatal(err)
	}
	if _, err := who.WhoAmI(tablet, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a tablet that is not paired any more: %v", err)
	}
}

// Whether she writes in year reports is asked for the person and the roles of the call; a read that fails is INTERNAL, never a page without the menu.
func TestWhoAmI_whoWritesInYearReports(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: slog.New(slog.DiscardHandler)})
	var userID string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	ctx = session.WithPrincipal(ctx, session.Principal{UserID: userID, Roles: authz.RoleSchoolAdmin, APIKeyID: "key"})
	var fail error
	who := session.New(svc, clk, nil).WithYearReports(func(_ context.Context, user string, roles authz.Role) (bool, error) {
		return user == userID && roles == authz.RoleSchoolAdmin, fail
	})
	if got, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || !got.YearReports {
		t.Fatalf("WhoAmI = %v, %v", got, err)
	}
	fail = context.Canceled
	if _, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("a failing read: %v", err)
	}
}

// Who has the chores of a family in her menu is asked in the same way (issue #520).
func TestWhoAmI_whoHasChores(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: slog.New(slog.DiscardHandler)})
	var userID string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Mirjam.Email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	ctx = session.WithPrincipal(ctx, session.Principal{UserID: userID, Roles: authz.RoleGuardian, APIKeyID: "key"})
	var fail error
	who := session.New(svc, clk, nil).WithChores(func(_ context.Context, user string, _ authz.Role) (bool, error) { return user == userID, fail })
	if got, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || !got.Chores {
		t.Fatalf("WhoAmI = %v, %v", got, err)
	}
	fail = context.Canceled
	if _, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("a failing read: %v", err)
	}
}

// Who has the week plans in her menu is asked in the same way (issue #518).
func TestWhoAmI_whoHasWeekPlans(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	svc := auth.New(auth.Options{Pool: pool, Clock: clk, Log: slog.New(slog.DiscardHandler)})
	var userID string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	ctx = session.WithPrincipal(ctx, session.Principal{UserID: userID, Roles: authz.RoleSchoolAdmin, APIKeyID: "key"})
	var fail error
	who := session.New(svc, clk, nil).WithWeekPlans(func(_ context.Context, user string, roles authz.Role) (bool, error) {
		return user == userID && roles == authz.RoleSchoolAdmin, fail
	})
	if got, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); err != nil || !got.WeekPlans {
		t.Fatalf("WhoAmI = %v, %v", got, err)
	}
	fail = context.Canceled
	if _, err := who.WhoAmI(ctx, &corev1.WhoAmIRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("a failing read: %v", err)
	}
}
