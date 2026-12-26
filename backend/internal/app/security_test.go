package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/crypto"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const healthRPC = "/schulkern.health.v1.HealthService/"

// The health feature through the whole wiring (slice 6A.1): off, every RPC is UNIMPLEMENTED and nothing is logged; on, a guardian who asks for a
// teacher's view is refused by authz before the service, and the refusal is an entry of the access log all the same.
func TestStart_healthOffAndARefusalOfAuthzIsLogged(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	entries := func() (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(action || ' ' || actor_role || ' ' || (student_id = $1::uuid)::text, ', ' ORDER BY entry_no), '') FROM audit.entries`, leo).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	off := startInstallation(t, pool, nil, nil)
	if code, _ := off.socket().Unary(healthRPC+"GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{}); code != int(codes.Unimplemented) {
		t.Fatalf("health is off and answers %d, want UNIMPLEMENTED", code)
	}
	off.stop()
	if got := entries(); got != "" {
		t.Fatalf("entries while it is off: %s", got)
	}
	on := startInstallation(t, pool, []string{"health"}, nil)
	rpc := on.socket()
	if code, msg := rpc.Unary(healthRPC+"GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{}); code != 0 {
		t.Fatalf("Mirjam opens her page: %d %s", code, msg)
	}
	before := entries()
	if code, _ := rpc.Unary(healthRPC+"OpenEmergencyCard", &healthv1.OpenEmergencyCardRequest{StudentId: leo}, &healthv1.OpenEmergencyCardResponse{}); code != int(codes.PermissionDenied) {
		t.Fatalf("a guardian opens the card: %d", code)
	}
	if got := strings.TrimPrefix(entries(), before); strings.TrimPrefix(got, ", ") != "DENIED GUARDIAN true" {
		t.Fatalf("the refusal: %q", got)
	}
	// Finance and the secretary have no right at all: authz refuses them, and the log names them too (Step UJ-06.E20).
	for _, p := range []seed.Person{seed.Thomas, seed.Andrea} {
		before = entries()
		if code, _ := on.staffSocket(p).Unary(healthRPC+"GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{}); code != int(codes.PermissionDenied) {
			t.Fatalf("%s opens the profile: %d", p.FirstName, code)
		}
		if got := strings.TrimPrefix(entries(), before); strings.TrimPrefix(got, ", ") != "DENIED "+p.Roles.String()+" true" {
			t.Errorf("the refusal of %s: %q", p.FirstName, got)
		}
	}
}

// A refusal through a personal key is an entry like one over the socket: the keys never reach the health data (browser_only), and somebody without the
// right is refused before that. A body that names no child leaves none.
func TestAPI_aRefusedHealthCallIsLogged(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	in := startInstallation(t, pool, []string{"health"}, nil)
	secret := personalKey(t, pool, "mirjam@example.ch")
	call := func(method, body string, reason string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, in.base+"/api/v1"+healthRPC+method, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusForbidden || !strings.Contains(string(text), `"`+reason+`"`) {
			t.Errorf("%s: %d %s", method, res.StatusCode, text)
		}
	}
	about := `{"studentId":"` + leo + `"}`
	call("GetHealthProfile", about, "browser_only")
	call("OpenEmergencyCard", about, "permission_denied")
	call("GetHealthProfile", `{"studentId":"leo"}`, "browser_only")
	call("GetHealthProfile", `{"x":`, "browser_only")
	var entries string
	if err := pool.QueryRow(ctx, `SELECT string_agg(action || ' ' || actor_role || ' ' || fields::text, ', ' ORDER BY entry_no) FROM audit.entries WHERE student_id = $1::uuid`, leo).Scan(&entries); err != nil ||
		entries != "DENIED GUARDIAN {health_profile}, DENIED GUARDIAN {emergency_card}" {
		t.Errorf("the entries: %q, %v", entries, err)
	}
	http.DefaultClient.CloseIdleConnections()
}

// The installation signs in to PostgreSQL as the role schulkern_app, which has no right on a table of the access log: the whole story of the health data
// works through the five functions alone, and nothing else of the schema is open to it.
func TestHealth_asTheAppRole(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return bootstrapRoles(ctx, tx, bootstrapTarget{database: pool.Config().ConnConfig.Database, appPassword: testAppPassword})
	}); err != nil {
		t.Fatal(err)
	}
	// The clone was migrated by the superuser; an installation's tables belong to the app.
	if _, err := pool.Exec(ctx, `GRANT ALL ON SCHEMA public TO schulkern_app; GRANT ALL ON ALL TABLES IN SCHEMA public TO schulkern_app;
		GRANT ALL ON ALL SEQUENCES IN SCHEMA public TO schulkern_app;
		DELETE FROM student_diet_tags; DELETE FROM consents -- the story begins without what the seed gives the kitchen`); err != nil {
		t.Fatal(err)
	}
	cfg := pool.Config().Copy()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = AppRole, testAppPassword
	asApp, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(asApp.Close)
	var leo, who string
	if err := asApp.QueryRow(ctx, `SELECT student_id::text, current_user FROM students WHERE first_name = 'Leo'`).Scan(&leo, &who); err != nil || who != AppRole {
		t.Fatalf("signed in as %q: %v", who, err)
	}

	in := startInstallation(t, asApp, []string{"health"}, nil)
	ok := func(rpc *testfx.RPC, method string, req, res proto.Message) {
		t.Helper()
		if code, msg := rpc.Unary(method, req, res); code != 0 {
			t.Fatalf("%s: %d %s", method, code, msg)
		}
	}
	mirjam, lukas, marc := in.socket(), in.staffSocket(seed.Lukas), in.staffSocket(seed.Marc)
	key := func() string { return uuid.New().String() }
	ok(mirjam, healthRPC+"GiveHealthConsent", &healthv1.GiveHealthConsentRequest{IdempotencyKey: key(), StudentId: leo}, &healthv1.GiveHealthConsentResponse{})
	ok(mirjam, healthRPC+"SaveHealthData", &healthv1.SaveHealthDataRequest{IdempotencyKey: key(), StudentId: leo, EmergencyHint: seed.Health.Hint,
		Allergies: []*healthv1.Allergy{{Allergen: healthv1.Allergen_ALLERGEN_PEANUTS, LifeThreatening: true}}}, &healthv1.SaveHealthDataResponse{})
	var card healthv1.OpenEmergencyCardResponse
	if ok(lukas, healthRPC+"OpenEmergencyCard", &healthv1.OpenEmergencyCardRequest{StudentId: leo}, &card); card.Card.EmergencyHint.Text != seed.Health.Hint {
		t.Errorf("the card: %+v", &card)
	}
	if code, _ := marc.Unary(healthRPC+"OpenEmergencyCard", &healthv1.OpenEmergencyCardRequest{StudentId: leo}, &card); code != int(codes.PermissionDenied) {
		t.Errorf("the data protection officer opens the card: %d", code)
	}
	ok(mirjam, healthRPC+"RevokeHealthConsent", &healthv1.RevokeHealthConsentRequest{IdempotencyKey: key(), StudentId: leo}, &healthv1.RevokeHealthConsentResponse{})
	const logRPC = "/schulkern.health.v1.HealthAccessLogService/"
	var log healthv1.ListHealthAccessResponse
	if ok(marc, logRPC+"ListHealthAccess", &healthv1.ListHealthAccessRequest{}, &log); len(log.Entries) != 6 {
		t.Errorf("%d entries, want consent, save, card, refusal, revocation and flag", len(log.Entries))
	}
	var check healthv1.CheckAccessLogResponse
	if ok(marc, logRPC+"CheckAccessLog", &healthv1.CheckAccessLogRequest{}, &check); check.Check.BrokenAt != 0 || check.Check.Entries != 7 {
		t.Errorf("the check: %+v", check.Check)
	}

	for _, sql := range []string{`SELECT audit.export_since(0)`, `SELECT audit.prune('2027-01-11', '2020-01-01')`} {
		if _, err := asApp.Exec(ctx, sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`SELECT count(*) FROM audit.entries`, `INSERT INTO audit.entries SELECT * FROM audit.entries`, `UPDATE audit.entries SET purpose = 'X'`, `DELETE FROM audit.entries`, `TRUNCATE audit.entries`,
		`SELECT * FROM audit.head`, `UPDATE audit.head SET last_no = 0`, `UPDATE audit.checkpoint SET last_no = 9`, `SELECT audit.part('x')`, `SELECT audit.hash_of('x', NULL)`, `SELECT audit.database_time()`, `SELECT audit.settle('2027-01-11', 'x', 'y', NULL, NULL, NULL)`, `SELECT * FROM audit.settled`,
		`CREATE TABLE audit.x (y integer)`, `CREATE OR REPLACE FUNCTION audit.database_time() RETURNS timestamptz LANGUAGE sql AS 'SELECT NULL::timestamptz'`,
		`ALTER FUNCTION audit.append SECURITY INVOKER`, `ALTER TABLE audit.entries DISABLE TRIGGER ALL`, `DROP SCHEMA audit CASCADE`, `SET ROLE schulkern_audit_owner`, `GRANT ALL ON audit.entries TO schulkern_app`,
	} {
		_, err := asApp.Exec(ctx, sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" { // insufficient_privilege
			t.Errorf("%s as %s: %v, want permission denied", sql, AppRole, err)
		}
	}
}

// staffSocket signs a member of staff in with a second factor and opens the app's socket.
func (in *installation) staffSocket(p seed.Person) *testfx.RPC {
	in.t.Helper()
	return in.socketOf(p, true)
}

// socketOf signs somebody in, with a second factor or without, and opens the app's socket.
func (in *installation) socketOf(p seed.Person, factor bool) *testfx.RPC {
	in.t.Helper()
	c := testfx.NewClient(in.t, in.base, in.base, "")
	c.Clock = in.app.clock
	if res := in.post("/auth/magic-link", `{"email":"`+p.Email+`"}`, nil); res.StatusCode != 200 {
		in.t.Fatalf("magic link: %d", res.StatusCode)
	}
	if err := in.app.Quiesce(context.Background()); err != nil {
		in.t.Fatal(err)
	}
	cookies := c.Confirm(in.box.To(in.t, p.Email)[0].Text)
	if factor {
		c.SetUpSecondFactor(cookies)
	}
	in.t.Cleanup(c.HTTP.CloseIdleConnections)
	return c.Socket(cookies)
}

// The retention of a feature that is switched off still runs, at 03:30 and once per night, also when the server was down at that hour (ADR-24,
// REQ-TECH-DB-008): what the school holds of a child who left more than a year ago goes.
func TestNight_theRetentionRunsWhileHealthIsOff(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	in := startInstallation(t, pool, nil, nil)
	fake := in.app.clock.(*clocktest.FakeClock)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return seed.WriteHealth(ctx, tx, keys, nil, fake.Now())
	}); err != nil {
		t.Fatal(err)
	}
	profiles := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM student_health_profiles`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	runs := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'DONE'`, JobMaintenance).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	quiesce := func() {
		t.Helper()
		if err := in.app.Quiesce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	quiesce()
	if profiles() != 1 || runs() != 1 {
		t.Fatalf("at the start: %d profiles, %d runs; the night before was missed and is made up", profiles(), runs())
	}
	if _, err := pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), $1::date)
		WHERE student_id = (SELECT student_id FROM student_health_profiles) AND active_period @> $1::date`, fake.Now().Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	fake.Set(time.Date(2027, 1, 12, 3, 29, 0, 0, clock.Zurich))
	quiesce()
	if runs() != 1 {
		t.Fatal("it ran before 03:30")
	}
	// An upload that the end of a server broke off (REQ-TECH-DB-006).
	broken, old := filepath.Join(in.files, ".tmp-broken"), fake.Now().AddDate(0, 0, -2)
	if err := errors.Join(os.WriteFile(broken, []byte("halb"), 0o600), os.Chtimes(broken, old, old)); err != nil {
		t.Fatal(err)
	}
	fake.Set(time.Date(2027, 1, 12, 3, 30, 0, 0, clock.Zurich))
	quiesce()
	if _, err := os.Stat(broken); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the broken upload is still there: %v", err)
	}
	if runs() != 2 || profiles() != 1 {
		t.Fatalf("the next night: %d runs, %d profiles; the child left yesterday", runs(), profiles())
	}
	fake.Set(time.Date(2028, 1, 12, 9, 0, 0, 0, clock.Zurich))
	quiesce()
	if profiles() != 0 {
		t.Fatal("a year later the profile is still there")
	}
}

// The daily check finds a changed entry and mails the operator and the data protection officer once each. An address that is refused keeps the mail from nobody
// else, and whoever did not get it is written to again every night, also after her job is dead (Step UJ-06.E2, Go).
func TestNight_theAlarmArrives(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	in := startInstallation(t, pool, nil, nil)
	fake := in.app.clock.(*clocktest.FakeClock)
	const marc = "marc.buehler@example.ch"
	night := func(day int) accesslog.Stored {
		t.Helper()
		fake.Set(time.Date(2027, 1, day, 3, 30, 0, 0, clock.Zurich))
		if err := in.app.Quiesce(ctx); err != nil {
			t.Fatal(err)
		}
		// The attempts of a mail that is refused end the same morning.
		fake.Set(time.Date(2027, 1, day, 9, 0, 0, 0, clock.Zurich))
		for range 6 {
			if err := in.app.Quiesce(ctx); err != nil {
				t.Fatal(err)
			}
			fake.Advance(2 * time.Hour)
		}
		check, ok, err := accesslog.LatestCheck(ctx, pool, fake.Now())
		if err != nil || !ok {
			t.Fatalf("the check of the night: %t, %v", ok, err)
		}
		return check
	}
	mails := func() (operator, dpo int) {
		for _, m := range in.box.To(t, operatorEmail) {
			if m.Subject == "Schulkern alert: AuditChainBroken" {
				operator++
			}
		}
		return operator, len(in.box.To(t, marc))
	}
	if _, err := pool.Exec(ctx, `SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL) FROM generate_series(1, 3)`, fake.Now()); err != nil {
		t.Fatal(err)
	}
	if check := night(12); !check.Valid() || check.Entries != 3 || !check.At.Equal(time.Date(2027, 1, 12, 3, 30, 0, 0, clock.Zurich)) {
		t.Fatalf("the check of the night: %+v", check)
	}
	if _, err := pool.Exec(ctx, `UPDATE audit.entries SET entry_hash = set_byte(entry_hash, 0, get_byte(entry_hash, 0) # 1) WHERE entry_no = 3`); err != nil {
		t.Fatal(err)
	}
	in.box.Refuse(operatorEmail)
	check := night(13)
	if o, d := mails(); o != 0 || d != 1 || !check.AlertedAt.IsZero() || len(check.AlertedTo) != 1 {
		t.Fatalf("the operator's address is refused: %d and %d mails, %+v", o, d, check)
	}
	var dead int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'DEAD'`, alerts.Mail).Scan(&dead); err != nil || dead != 1 {
		t.Fatalf("%d dead mails, %v; want the operator's", dead, err)
	}
	in.box.Refuse("")
	check = night(14)
	if o, d := mails(); o != 1 || d != 1 || check.AlertedAt.IsZero() {
		t.Fatalf("the next night: %d and %d mails, %+v", o, d, check)
	}
	night(15)
	if o, d := mails(); o != 1 || d != 1 {
		t.Errorf("everybody knows: %d and %d mails", o, d)
	}
}

// The retention removes nothing from a chain that somebody changed, also when she changed the entries that are due for it: the check comes right before it, in the
// same run. A whole chain loses what is too old.
func TestNight_nothingIsRemovedFromABrokenChain(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	now := testfx.FixtureStart()
	s := &security{pool: pool, clock: clocktest.NewFakeClock(now), log: quiet(), wake: func() {}}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	night := func() (out string) {
		t.Helper()
		if err := s.checkLog(ctx, jobs.Job{}); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT string_agg(entry_no || ' ' || purpose, ', ' ORDER BY entry_no) FROM audit.entries`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, at := range []time.Time{now.AddDate(-3, 0, 0), now.AddDate(-3, 0, 1), now} {
		exec(`SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL)`, at)
	}
	exec(`UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 1`)
	if got := night(); got != "1 PROFILE, 2 ACCESS_LOG, 3 ACCESS_LOG" {
		t.Fatalf("a chain with a changed oldest entry: %s", got)
	}
	exec(`UPDATE audit.entries SET purpose = 'ACCESS_LOG' WHERE entry_no = 1`)
	if got := night(); got != "3 ACCESS_LOG, 4 RETENTION" {
		t.Errorf("a whole chain: %s", got)
	}
	if c, err := accesslog.Verify(ctx, pool); err != nil || !c.Valid() {
		t.Errorf("after the retention: %+v, %v", c, err)
	}
}

// An incident the operator closed and a log that came back from a backup are told to the data protection officer and the operator, also when nobody was told of the
// break before; the second mail says who did it, which backup and which entries are lost.
func TestSettleAndRestored_everybodyIsTold(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	in := startInstallation(t, pool, nil, nil)
	now := in.app.clock.Now()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL) FROM generate_series(1, 3)`, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM audit.entries WHERE entry_no = 2`); err != nil {
			return err
		}
		if _, _, err := accesslog.Settle(ctx, tx, now, "Reto Keller", "Test"); err != nil {
			return err
		}
		return accesslog.Restored(ctx, tx, now, "Reto Keller", "20270111T070000", accesslog.End{No: 9})
	}); err != nil {
		t.Fatal(err)
	}
	if err := in.app.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	const lost = "Reto Keller · 20270111T070000 · 5–9"
	var closed, back int
	for _, m := range in.box.To(t, "marc.buehler@example.ch") {
		if strings.Contains(m.Text, "einen Vorfall am Zugriffsprotokoll abgeschlossen") && strings.Contains(m.Text, "Eintrag 4") {
			closed++
		}
		if strings.Contains(m.Text, "aus einer Sicherung zurückgeholt") && strings.Contains(m.Text, lost) && strings.Contains(m.Text, "Eintrag 10") {
			back++
		}
	}
	if closed != 1 || back != 1 {
		t.Errorf("Marc's mails: %d about the settlement, %d about the restore", closed, back)
	}
	var told int
	for _, m := range in.box.To(t, operatorEmail) {
		if m.Subject == "Schulkern alert: AuditChainSettled" || m.Subject == "Schulkern alert: AuditLogRestored" && strings.Contains(m.Text, lost) {
			told++
		}
	}
	if told != 2 {
		t.Errorf("%d mails to the operator, want 2", told)
	}
}

// A log that is gone is an alarm once health is on or a check was ever made; a check that stopped running or never ran is one too.
func TestNight_noLogAndNoCheck(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	in := startInstallation(t, pool, nil, nil)
	fake := in.app.clock.(*clocktest.FakeClock)
	s := &security{pool: pool, clock: fake, log: quiet(), wake: func() {}}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	overdue := func() (n int) {
		t.Helper()
		if err := in.app.Quiesce(ctx); err != nil {
			t.Fatal(err)
		}
		for _, m := range in.box.To(t, operatorEmail) {
			if strings.Contains(m.Subject, "the access log was not checked for more than 26 hours") {
				n++
			}
		}
		return n
	}
	if n := overdue(); n != 0 {
		t.Fatalf("%d mails at the start", n)
	}
	exec(`UPDATE background_jobs SET status = 'DEAD' WHERE kind = $1 AND status <> 'DONE'`, JobLogCheck)
	fake.Advance(27 * time.Hour)
	if n := overdue(); n != 1 {
		t.Errorf("the check stopped: %d mails, want 1", n)
	}
	exec(`DELETE FROM access_log_checks`)
	exec(`UPDATE schema_migrations SET applied_at = $1`, fake.Now().Add(-time.Hour))
	fake.Advance(24 * time.Hour)
	if n := overdue(); n != 1 {
		t.Errorf("an installation of yesterday: %d mails, want none more", n)
	}
	fake.Advance(24 * time.Hour)
	if n := overdue(); n != 2 {
		t.Errorf("the check never ran: %d mails, want 2", n)
	}

	exec(`DROP SCHEMA audit CASCADE`)
	gone := func() (n int) {
		t.Helper()
		if err := s.checkLog(ctx, jobs.Job{}); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM access_log_checks WHERE no_schema`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := gone(); n != 0 {
		t.Errorf("an installation that never had a log: %d", n)
	}
	exec(`INSERT INTO access_log_checks (at, entries, last_no) VALUES ($1, 3, 3)`, fake.Now())
	if n := gone(); n != 1 {
		t.Errorf("a log that was checked before is gone: %d", n)
	}
	exec(`DELETE FROM access_log_checks`)
	s.logged = true
	if n := gone(); n != 1 {
		t.Errorf("health is on and there is no log: %d", n)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.checkLog(cancelled, jobs.Job{}); err == nil {
		t.Error("a check without a database")
	}
}

// A database that is down or a part that fails: the run reports it, and the next night is queued before it.
func TestNight_aFailingPartKeepsTheChain(t *testing.T) {
	ctx, now := context.Background(), testfx.FixtureStart()
	pool := testfx.NewPool(t)
	s := &security{pool: pool, clock: clocktest.NewFakeClock(now), log: quiet(), maintain: func(context.Context, *pgxpool.Pool, time.Time) error { return errors.New("no space") }, wake: func() {}}
	if err := s.night(ctx, jobs.Job{}); jobs.Class(err) != "maintenance" {
		t.Fatalf("the failing part: %v", err)
	}
	var next time.Time
	if err := pool.QueryRow(ctx, `SELECT run_at FROM background_jobs WHERE kind = $1`, JobMaintenance).Scan(&next); err != nil || !next.Equal(time.Date(2027, 1, 12, 3, 30, 0, 0, clock.Zurich)) {
		t.Fatalf("the next night: %s, %v", next, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.night(gone, jobs.Job{}); jobs.Class(err) != "database" {
		t.Errorf("a night without a database: %v", err)
	}
	if err := s.start(gone); err == nil {
		t.Error("a start without a database")
	}
	// Before 03:30 the last night is yesterday's, and the change of the clock in March moves nothing.
	for at, want := range map[time.Time]string{
		time.Date(2027, 1, 11, 3, 29, 0, 0, clock.Zurich): "2027-01-10 03:30",
		time.Date(2027, 3, 28, 12, 0, 0, 0, clock.Zurich): "2027-03-28 03:30",
	} {
		if got := nightOf(at).Format("2006-01-02 15:04"); got != want {
			t.Errorf("the night of %s: %s, want %s", at, got, want)
		}
	}
}

// An alarm reaches the operator in English and every active data protection officer in her language; neither mail names a child (Steps UJ-06.E1 and E2).
func TestAlert_mailsTheOperatorAndTheDPO(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	in := startInstallation(t, pool, nil, nil)
	if _, err := pool.Exec(ctx, `UPDATE users SET preferred_locale = 'fr-CH' WHERE email = 'marc.buehler@example.ch'`); err != nil {
		t.Fatal(err)
	}
	for i, kind := range []alerts.Kind{alerts.AADFailure, alerts.KeyUnavailable, alerts.ChainBroken, alerts.LogMissing, "Unknown"} {
		if err := alerts.Raise(ctx, pool, in.app.clock.Now(), alerts.Alarm{Kind: kind, Entry: int64(40 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := in.app.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, m := range in.box.To(t, operatorEmail) {
		if strings.HasPrefix(m.Subject, "Schulkern alert: ") {
			subjects = append(subjects, strings.TrimPrefix(m.Subject, "Schulkern alert: "))
			if m.Subject == "Schulkern alert: AuditChainBroken" && !strings.Contains(m.Text, "Entry of the access log: 42.") {
				t.Errorf("the operator's mail: %s", m.Text)
			}
		}
	}
	if len(subjects) != 4 {
		t.Errorf("the operator's alarms: %q", subjects)
	}
	mails := in.box.To(t, "marc.buehler@example.ch")
	if len(mails) != 4 {
		t.Fatalf("Marc got %d mails, want 4", len(mails))
	}
	for _, m := range mails {
		if m.Subject != "Schulkern : alerte du journal des accès" || !strings.HasPrefix(m.Text, "Bonjour Marc") {
			t.Errorf("Marc's mail: %s\n%s", m.Subject, m.Text)
		}
	}
	// Without an operator's address, for somebody who left, with a payload nobody can read, and without a database.
	var id string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = 'marc.buehler@example.ch'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	s := &security{pool: pool, clock: in.app.clock, log: quiet(), ops: in.box, mailer: in.box}
	if all, err := s.recipients(ctx); err != nil || len(all) != 1 || all[0] != id {
		t.Errorf("without an operator's address the DPO still gets it: %v, %v", all, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.mail(ctx, jobs.Job{Payload: []byte("AuditChainBroken\n42\n\n" + id + "\n")}); err != nil || len(in.box.To(t, "marc.buehler@example.ch")) != 4 {
		t.Errorf("a mail to somebody who left: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	for _, run := range []func(context.Context, jobs.Job) error{s.alert, s.mail} {
		if err := run(ctx, jobs.Job{Payload: []byte("?")}); err != nil {
			t.Errorf("a payload nobody can read is dropped: %v", err)
		}
		if err := run(gone, jobs.Job{Payload: []byte("AuditChainBroken\n42\n\n" + id + "\n")}); err == nil {
			t.Error("an alarm without a database")
		}
	}
}
