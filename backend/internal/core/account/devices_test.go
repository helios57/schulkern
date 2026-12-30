package account_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The shared tablets (slice 3A.5; UJ-11.S6, S8, E26, E27).

func refused(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if s, _ := status.FromError(err); s.Code() != code || s.Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func TestDevices_pairListAndRevoke(t *testing.T) {
	f := setup(t)
	bg := context.Background()
	karin, id := f.signIn(t, seed.Karin)
	svc := account.NewDeviceService(f.pool, f.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), f.auth, func() []string { return []string{"kitchen"} })
	var closed []string
	f.auth.OnSessionEnd(func(id string) { closed = append(closed, id) })
	step := func() {
		t.Helper()
		if _, err := f.pool.Exec(bg, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, id.SessionID, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(code, name, scope string) (*accountv1.ListDevicesResponse, error) {
		out, err := svc.PairDevice(karin, &accountv1.PairDeviceRequest{Code: code, Name: name, Scope: scope})
		return out.GetList(), err
	}
	one := func(sql string) (v string) {
		t.Helper()
		if err := f.pool.QueryRow(bg, sql).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	// Her account has a second factor, which she entered 25 minutes ago.
	if _, err := f.pool.Exec(bg, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, id.UserID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	step()
	f.clock.Advance(25 * time.Minute)
	if list, err := svc.ListDevices(karin, nil); err != nil || len(list.Devices) != 0 || list.Days != 90 || len(list.Scopes) != 1 {
		t.Fatalf("no device yet: %v, %v", list, err)
	}
	code, token, _, err := f.auth.NewDeviceCode(bg, "")
	if err != nil {
		t.Fatal(err)
	}
	// Without a fresh second factor nothing is said about the code, and it stays valid.
	for _, c := range []string{code, "AAA-AAAA"} {
		_, err = pair(c, "Küchentablet", "kitchen")
		refused(t, "without the second factor", err, codes.FailedPrecondition, auth.StepUpRequired)
	}
	step()
	_, err = pair(code, " ", "kitchen")
	refused(t, "no name", err, codes.InvalidArgument, "name")
	_, err = pair(code, "Aufnahme", "check_in")
	refused(t, "a view that is not on offer", err, codes.InvalidArgument, "scope")
	_, err = pair("K7Q-4MXB", "Küchentablet", "kitchen")
	refused(t, "a wrong code", err, codes.InvalidArgument, "code")
	list, err := pair(code, " Küchentablet ", "kitchen")
	if err != nil || len(list.Devices) != 1 || list.Devices[0].Name != "Küchentablet" || list.Devices[0].PairedByName != "Karin Tobler" {
		t.Fatalf("paired: %v, %v", list, err)
	}
	_, err = pair(code, "Küchentablet", "kitchen")
	refused(t, "a used code", err, codes.InvalidArgument, "code")

	// The tablet's own appearance: nobody else's changes, and only its own stream hears of it.
	d, _, _, err := f.auth.RefreshDevice(bg, token)
	if err != nil {
		t.Fatal(err)
	}
	tablet := session.WithPrincipal(bg, session.Principal{SessionID: d.DeviceID, Device: d.Scope})
	dark := &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 125}
	if a, locale, _, err := f.svc.Preferences(bg, "", d.DeviceID); err != nil || a.Scheme != corev1.Scheme_SCHEME_DEVICE || locale != "de-CH" {
		t.Errorf("the tablet's defaults: %v %s, %v", a, locale, err)
	}
	if saved, err := f.svc.SetAppearance(tablet, &accountv1.SetAppearanceRequest{Appearance: dark, Locale: "fr-CH"}); err != nil || saved.Saved.Version != 1 {
		t.Errorf("the tablet turns dark: %v, %v", saved, err)
	}
	if a, locale, version, err := f.svc.Preferences(bg, "", d.DeviceID); err != nil || a.Scheme != corev1.Scheme_SCHEME_DARK || a.TextSize != 125 || locale != "fr-CH" || version != 1 {
		t.Errorf("the tablet's own: %v %s %d, %v", a, locale, version, err)
	}
	if n := one(`SELECT count(*)::text FROM users WHERE appearance IS NOT NULL`); n != "0" {
		t.Errorf("%s people have the tablet's appearance", n)
	}
	if e := f.events(t); len(e) != 1 || len(e[0].scopes) != 1 || e[0].scopes[0] != events.SessionScope(d.DeviceID) {
		t.Errorf("who hears of it: %+v", e)
	}

	// Revoking ends the pairing, its tickets and its sockets at once.
	ticket, err := f.auth.IssueDeviceTicket(bg, d)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.RevokeDevice(karin, &accountv1.RevokeDeviceRequest{Id: "x"})
	refused(t, "no ID", err, codes.NotFound, "device")
	revoked, err := svc.RevokeDevice(karin, &accountv1.RevokeDeviceRequest{Id: d.DeviceID})
	if err != nil || len(revoked.List.Devices) != 0 || len(closed) != 1 || closed[0] != d.DeviceID {
		t.Errorf("revoked: %v, %v, sockets closed %v", revoked, err, closed)
	}
	if _, err := f.auth.Tickets().Redeem(bg, ticket); err == nil {
		t.Error("a ticket outlives the revocation")
	}
	if _, _, waiting, err := f.auth.RefreshDevice(bg, token); !errors.Is(err, auth.ErrNoSession) || waiting {
		t.Errorf("the tablet after the revocation: waiting %v, %v", waiting, err)
	}
	_, err = svc.RevokeDevice(karin, &accountv1.RevokeDeviceRequest{Id: d.DeviceID})
	refused(t, "revoked twice", err, codes.NotFound, "device")
	_, err = f.svc.SetAppearance(tablet, &accountv1.SetAppearanceRequest{Appearance: dark, Locale: "fr-CH"})
	refused(t, "its appearance after the revocation", err, codes.Unauthenticated, "no session")
	if _, _, _, err := f.svc.Preferences(bg, "", d.DeviceID); err == nil {
		t.Error("the appearance of a device that is gone")
	}
	if got := one(`SELECT string_agg(action || ' ' || coalesce(before_value, '') || '>' || coalesce(after_value, ''), ' / ' ORDER BY entry_id) FROM admin_audit_log WHERE action LIKE 'DEVICE%'`); got !=
		"DEVICE_PAIRED >Küchentablet; kitchen / DEVICE_REVOKED Küchentablet; kitchen>" {
		t.Errorf("the audit trail: %s", got)
	}

	// Ten wrong codes in ten minutes are enough; the next right one waits.
	code, _, _, err = f.auth.NewDeviceCode(bg, "")
	if err != nil {
		t.Fatal(err)
	}
	step()
	for err = error(nil); status.Code(err) != codes.ResourceExhausted; {
		if _, err = pair("AAA-AAAA", "x", "kitchen"); status.Code(err) != codes.InvalidArgument && status.Code(err) != codes.ResourceExhausted {
			t.Fatal(err)
		}
	}
	_, err = pair(code, "x", "kitchen")
	refused(t, "after ten wrong codes", err, codes.ResourceExhausted, "too_many_codes")
	f.clock.Advance(10 * time.Minute)
	step()
	if code, _, _, err = f.auth.NewDeviceCode(bg, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = pair(code, "x", "kitchen"); err != nil {
		t.Errorf("ten minutes later: %v", err)
	}
}

func TestDevices_daysWithoutUse(t *testing.T) {
	f := setup(t)
	bg := context.Background()
	karin, id := f.signIn(t, seed.Karin)
	svc := account.NewDeviceService(f.pool, f.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), f.auth, func() []string { return []string{"kitchen"} })
	tokens := map[string]string{}
	for _, name := range []string{"Küche", "Reserve"} {
		code, token, _, err := f.auth.NewDeviceCode(bg, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(bg, `UPDATE auth_sessions SET second_factor_at = $2::timestamptz, refresh_expires_at = $2::timestamptz + interval '1 year' WHERE session_id = $1::uuid`, id.SessionID, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.PairDevice(karin, &accountv1.PairDeviceRequest{Code: code, Name: name, Scope: "kitchen"}); err != nil {
			t.Fatal(err)
		}
		tokens[name] = token
	}
	for _, days := range []int32{0, 366} {
		_, err := svc.SetDeviceDays(karin, &accountv1.SetDeviceDaysRequest{Days: days, PersonMinutes: 15})
		refused(t, "the days", err, codes.InvalidArgument, "days")
	}
	for _, minutes := range []int32{0, 4, 241} {
		_, err := svc.SetDeviceDays(karin, &accountv1.SetDeviceDaysRequest{Days: 30, PersonMinutes: minutes})
		refused(t, "the minutes", err, codes.InvalidArgument, "person_minutes")
	}
	runner := jobs.NewRunner(f.pool, f.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.Register(bg, runner); err != nil {
		t.Fatal(err)
	}
	var closed []string
	f.auth.OnSessionEnd(func(id string) { closed = append(closed, id) })
	for range 2 {
		if out, err := svc.SetDeviceDays(karin, &accountv1.SetDeviceDaysRequest{Days: 30, PersonMinutes: 20}); err != nil || out.List.Days != 30 || out.List.PersonMinutes != 20 || len(out.List.Devices) != 2 {
			t.Fatalf("30 days: %v, %v", out, err)
		}
	}
	// One is used every day, the other is switched off for 31 days.
	for range 31 {
		f.clock.Advance(24 * time.Hour)
		if _, _, _, err := f.auth.RefreshDevice(bg, tokens["Küche"]); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := f.auth.RefreshDevice(bg, tokens["Reserve"]); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("the tablet that was off: %v", err)
	}
	if list, err := svc.ListDevices(karin, nil); err != nil || len(list.Devices) != 1 || list.Devices[0].Name != "Küche" {
		t.Errorf("the list after 31 days: %v, %v", list, err)
	}
	// The night ends the unused one: its socket, and a row of the trail. Nobody has to look at the list for it.
	for range 2 {
		if _, err := runner.RunDue(bg); err != nil {
			t.Fatal(err)
		}
	}
	if len(closed) != 1 {
		t.Errorf("sockets closed: %v", closed)
	}
	var expired string
	if err := f.pool.QueryRow(bg, `SELECT string_agg(coalesce(actor_user_id::text, 'nobody') || ' ' || before_value, ' / ') FROM admin_audit_log WHERE action = 'DEVICE_EXPIRED'`).Scan(&expired); err != nil || expired != "nobody Reserve; kitchen" {
		t.Errorf("the trail of the night: %q, %v", expired, err)
	}
	var next string
	if err := f.pool.QueryRow(bg, `SELECT count(*)::text FROM background_jobs WHERE kind = 'devices.end_unused' AND run_at > $1`, f.clock.Now()).Scan(&next); err != nil || next != "1" {
		t.Errorf("the coming nights: %s, %v", next, err)
	}
	var trail string
	if err := f.pool.QueryRow(bg, `SELECT string_agg(field || ' ' || before_value || '>' || after_value, ' / ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'DEVICE_DAYS_CHANGED'`).Scan(&trail); err != nil || trail != "device_days 90>30 / device_person_minutes 15>20" {
		t.Errorf("the audit trail: %s, %v", trail, err)
	}
}

func TestDevices_nobodyAndDatabaseGone(t *testing.T) {
	f := setup(t)
	karin, _ := f.signIn(t, seed.Karin)
	svc := account.NewDeviceService(f.pool, f.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), f.auth, func() []string { return nil })
	_, err := svc.ListDevices(context.Background(), nil)
	refused(t, "nobody", err, codes.Unauthenticated, "no session")
	ctx, cancel := context.WithCancel(karin)
	cancel()
	_, err = svc.ListDevices(ctx, nil)
	refused(t, "no database", err, codes.Internal, "internal")
	_, err = svc.SetDeviceDays(ctx, &accountv1.SetDeviceDaysRequest{Days: 5, PersonMinutes: 15})
	refused(t, "no database for the days", err, codes.Internal, "internal")
	gone := jobs.NewRunner(f.pool, f.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.Register(ctx, gone); err == nil {
		t.Error("the job was queued without a database")
	}
	_, err = svc.RevokeDevice(ctx, &accountv1.RevokeDeviceRequest{Id: keyA})
	refused(t, "no database for a revocation", err, codes.Internal, "internal")
	tablet := session.WithPrincipal(ctx, session.Principal{SessionID: keyA, Device: "kitchen"})
	_, err = f.svc.SetAppearance(tablet, &accountv1.SetAppearanceRequest{Appearance: account.Default(), Locale: "de-CH"})
	refused(t, "no database for the appearance", err, codes.Internal, "internal")
}

// The school's languages hold for its tablets too (slice 5A.3): a new one starts in the default language, one nobody offers is refused,
// and a tablet moves, live, when its language goes.
func TestDevices_theLanguagesOfTheSchool(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.offer(i18n.FrCH, i18n.DeCH, i18n.FrCH); err != nil {
		t.Fatal(err)
	}
	_, id := f.signIn(t, seed.Karin)
	pair := func() (string, context.Context) {
		t.Helper()
		code, token, _, err := f.auth.NewDeviceCode(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			_, err := auth.PairDevice(ctx, tx, f.clock.Now(), code, "Küche", "kitchen", id.UserID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		d, _, _, err := f.auth.RefreshDevice(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		return d.DeviceID, session.WithPrincipal(ctx, session.Principal{SessionID: d.DeviceID, Device: d.Scope})
	}
	language := func(device string) string {
		t.Helper()
		_, locale, _, err := f.svc.Preferences(ctx, "", device)
		if err != nil {
			t.Fatal(err)
		}
		return locale
	}
	kept, _ := pair()
	moved, tablet := pair()
	if got := language(moved); got != "fr-CH" {
		t.Errorf("a new tablet speaks %s", got)
	}
	dark := &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 125}
	_, err := f.svc.SetAppearance(tablet, &accountv1.SetAppearanceRequest{Appearance: dark, Locale: "it-CH"})
	refused(t, "a language the school does not offer", err, codes.InvalidArgument, "locale")
	if _, err := f.svc.SetAppearance(tablet, &accountv1.SetAppearanceRequest{Appearance: dark, Locale: "de-CH"}); err != nil {
		t.Fatal(err)
	}
	before := len(f.events(t))
	if err := f.offer(i18n.FrCH, i18n.FrCH, i18n.En); err != nil {
		t.Fatal(err)
	}
	if a, locale, version, err := f.svc.Preferences(ctx, "", moved); err != nil || locale != "fr-CH" || version != 2 || a.Scheme != corev1.Scheme_SCHEME_DARK {
		t.Errorf("the tablet after its language went: %v %s %d, %v", a, locale, version, err)
	}
	told := 0
	for _, e := range f.events(t)[before:] {
		if slices.Contains(e.scopes, events.SessionScope(moved)) {
			told++
		}
		if slices.Contains(e.scopes, events.SessionScope(kept)) {
			t.Error("the tablet that keeps its language is told")
		}
	}
	if told != 1 {
		t.Errorf("the tablet hears of it %d times", told)
	}
}
