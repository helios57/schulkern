//go:build e2e

// Command schulkern-e2e is the one sanctioned test build (ADR-11, AGENTS.md
// §6.1): the release wiring of internal/app plus a settable clock and a
// loopback control listener. It needs the build tag "e2e", is never copied
// into the image (gate in ci/gates.sh) and changes nothing about
// authentication.
//
// One process serves one test. It clones the fixture template into its own
// database, listens on free loopback ports, prints one JSON line when it is
// ready and drops its database when it is told to shut down:
//
//	{"url":"http://127.0.0.1:41873","control":"http://127.0.0.1:38211","token":"…","database":"schulkern_t_…","start":"2027-01-11T08:00:00+01:00","feedback_token":"…"}
//
// Environment: SCHULKERN_TEST_DB_URL (superuser DSN, see internal/testfx),
// SCHULKERN_ENV=development, optional SCHULKERN_E2E_NOW (RFC 3339 start time
// of the clock; default: testfx.FixtureStart; it stands still), optional
// SCHULKERN_E2E_ENV (production or test: the wiring of that environment, UJ-13.E4), optional
// SCHULKERN_DEMO=1 (a demo instance: the clone holds the demo seed, with the role addresses on
// SCHULKERN_DEMO_MAIL_DOMAIN when that is set; it is cloned from the demo template, which
// `schulkern-e2e demo-templates <domain>…` builds ahead of a run), optional SCHULKERN_E2E_FRESH=1 (a
// school before its first roster sync: students, guardians and classes are removed, fresh.go), optional
// SCHULKERN_E2E_HOST=localhost (the base URL names localhost: passkeys need a domain), optional
// SCHULKERN_E2E_WITHOUT_LAST_EPOCH=1 (the last epoch of the school year is removed, fresh.go), optional
// SCHULKERN_E2E_LOST_FIELD_KEY=1 (Leo's health data is sealed with a key the server does not have, health.go; UJ-06.E7; "given-up": and the operator gave it up; UJ-06.E62), optional
// SCHULKERN_E2E_PROFILE_DIR (CPU, heap and allocation profiles of the process
// are written there, ci/profile.sh), optional SCHULKERN_TEST_SMTP_ADDR (the
// shared Mailpit as host:port; without it sending mail fails). The mail
// settings of an installation (SMTP_HOST, SMTP_PORT, SMTP_FROM) are derived
// from it; the sender is testSender. SCHULKERN_FIELD_KEYS is a fresh random key
// of the process, or SCHULKERN_E2E_FIELD_KEYS, the key the journey run generated
// for all its servers (e2e/fixtures/global-setup.ts): no key is ever in the
// repository, and nothing in the fixture template is sealed with one.
//
// Sessions (AGENTS.md §6.8): optional SCHULKERN_E2E_SAVE_AS names the session
// template of a journey run (testfx.SessionTemplatePrefix). The setup project's
// server signs the staff personas in for real (sign-in link, second factor) and,
// after a clean shutdown, keeps its clone under that name instead of dropping it.
// Optional SCHULKERN_E2E_TEMPLATE names that session template: the server clones
// it instead of the fixture template, so a test starts with those sessions.
// SCHULKERN_E2E_BUILT=1 says that its server had the same features on, so their data is there.
//
// Control listener (bearer token from the ready line):
//
//	GET  /stats      connections, streams, subscribers, goroutines (without the control listener's own)
//	POST /clock      {"set":"2026-08-17T08:00:00+02:00"} or {"advance":"36h"}
//	POST /quiesce    returns when due jobs have run and the outbox is drained
//	POST /mail       {"from":"…","to":["…"],"subject":"…","text":"…"} sends through the test build's
//	                 mail transport, which tags every recipient with the database name (mail.go)
//	POST /oauth/identity  {"provider":"GOOGLE","sub":"…","email":"…","email_verified":true,"tenant":"tid-other"}
//	                 sets who signs in at the local Google or Microsoft from now on (oidctest)
//	POST /access-log/change  {"entry":2}  changes one byte of an entry of the access log as the owner of the schema (UJ-06.E2)
//	POST /school-year/release  releases the school year in preparation (until slice 11A.2d)
//	POST /shutdown   stops the server and drops the database
//	GET  /debug/pprof/…  the standard pprof endpoints (only in this build)
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if len(os.Args) > 1 && os.Args[1] == "demo-templates" {
		if err := demoTemplates(ctx, os.Getenv, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "schulkern-e2e:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "schulkern-e2e:", err)
		os.Exit(1)
	}
}

// demoReset marks the clone as a demo instance's database and restores the demo seed in it at now,
// with the public demo's mail domain (SCHULKERN_DEMO_MAIL_DOMAIN, "" for none) as `schulkern
// demo-reset` takes it. The blob directory is a fresh one: the clone of the fixture template has no
// feedback images to remove.
func demoReset(ctx context.Context, db *pgx.ConnConfig, domain notify.MailDomain, now time.Time) error {
	dir, err := os.MkdirTemp("", "schulkern-e2e-demo-blobs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	blobs, err := blob.Open(dir)
	if err != nil {
		return err
	}
	defer blobs.Close()
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, now); err != nil {
		return err
	}
	return seed.Reset(ctx, conn, blobs, now, nil, domain)
}

// demoTemplate is the template a demo server clones (testfx.DerivedTemplate): the fixture template
// after demoReset with domain at the instant now. The reset runs the seed's and the services' code,
// which the fixture template's name does not cover, so the template is keyed by this binary too: a
// changed build builds it anew.
func demoTemplate(domain notify.MailDomain, now time.Time) (testfx.DerivedTemplate, error) {
	build, err := executableHash()
	if err != nil {
		return testfx.DerivedTemplate{}, err
	}
	return testfx.DerivedTemplate{
		Variant: fmt.Sprintf("demo domain=%q now=%s build=%s", domain, now.UTC().Format(time.RFC3339), build),
		Fill: func(ctx context.Context, db *pgx.ConnConfig) error {
			return demoReset(ctx, db, domain, now)
		},
	}, nil
}

// executableHash is the SHA-256 of this binary.
func executableHash() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// demoTemplatesUsage is the usage of the command that builds the demo templates ahead of a journey run.
const demoTemplatesUsage = "usage: schulkern-e2e demo-templates [mail domain …]   (\"\" for none; SCHULKERN_TEST_DB_URL, optional SCHULKERN_E2E_NOW)"

// demoTemplates builds the demo template of every mail domain in args at the start instant of the
// run's servers, side by side, before the tests start (e2e/fixtures/global-setup.ts): a demo test then
// only clones it, and the reset (several seconds, the demo school year) never runs inside a test.
func demoTemplates(ctx context.Context, getenv func(string) string, args []string) error {
	if len(args) == 0 {
		return errors.New(demoTemplatesUsage)
	}
	start, err := startInstant(getenv)
	if err != nil {
		return err
	}
	// Every argument is read before the first builder starts: a wrong one leaves nothing running behind the error.
	demos := make([]testfx.DerivedTemplate, len(args))
	for i, arg := range args {
		domain, err := notify.ParseMailDomain(arg)
		if err != nil {
			return fmt.Errorf("demo-templates: %q is not a mail domain: %w", arg, err)
		}
		if demos[i], err = demoTemplate(domain, start); err != nil {
			return err
		}
	}
	admin, err := testfx.AdminConfig()
	if err != nil {
		return err
	}
	// The fixture template first, so the builders below do not queue on its lock one after another.
	if _, err := testfx.EnsureTemplate(ctx, admin); err != nil {
		return err
	}
	errs := make([]error, len(demos))
	var wg sync.WaitGroup
	for i, demo := range demos {
		wg.Go(func() {
			_, errs[i] = demo.Ensure(ctx, admin)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// startInstant is where the clock of the test build starts: testfx.FixtureStart, or SCHULKERN_E2E_NOW.
func startInstant(getenv func(string) string) (time.Time, error) {
	start := testfx.FixtureStart()
	if raw := getenv("SCHULKERN_E2E_NOW"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return time.Time{}, fmt.Errorf("SCHULKERN_E2E_NOW is not RFC 3339: %w", err)
		}
		start = t
	}
	return start, nil
}

// testSender is the sender address of every mail of the test build.
const testSender = "schule@demo.schulkern.test"

// ready is the line printed on stdout once the server answers.
type ready struct {
	URL      string `json:"url"`
	Control  string `json:"control"`
	Token    string `json:"token"`
	Database string `json:"database"`
	// Start is the instant the clock stands at (RFC 3339, Europe/Zurich).
	Start string `json:"start"`
	// FeedbackToken is the bearer token of the feedback routes (GET /feedback/export, POST
	// /feedback/{number}/close): a fresh one per process.
	FeedbackToken string `json:"feedback_token"`
	// Blobs is the directory of the stored files: a journey shows what happens when they are lost.
	Blobs string `json:"blobs"`
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	if env := getenv("SCHULKERN_ENV"); env != string(app.EnvDevelopment) {
		return fmt.Errorf("SCHULKERN_ENV must be development, not %q", env)
	}
	// Never the real time: a test that does not set the clock sees the fixtures' instant on every run.
	start, err := startInstant(getenv)
	if err != nil {
		return err
	}
	fake := clocktest.NewFakeClock(start)

	if dir := getenv("SCHULKERN_E2E_PROFILE_DIR"); dir != "" {
		stop, err := startProfiles(dir)
		if err != nil {
			return fmt.Errorf("SCHULKERN_E2E_PROFILE_DIR: %w", err)
		}
		defer stop()
	}

	admin, err := testfx.AdminConfig()
	if err != nil {
		return err
	}
	saveAs := getenv("SCHULKERN_E2E_SAVE_AS")
	if saveAs != "" {
		if err := testfx.CheckSessionTemplate(saveAs); err != nil {
			return fmt.Errorf("SCHULKERN_E2E_SAVE_AS: %w", err)
		}
	}
	// The blob directory of this process, removed however it ends, short of a kill.
	blobDir, err := os.MkdirTemp("", "schulkern-e2e-blobs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(blobDir)
	feedbackToken := rand.Text() + rand.Text()
	// The field keys of this process (TOTP secrets): generated, never from the repository. A journey
	// run hands all its servers one key, so the TOTP secrets in its session template open.
	fieldKeys := getenv("SCHULKERN_E2E_FIELD_KEYS")
	if fieldKeys == "" {
		fieldKeys = crypto.NewKeySpec()
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	// SCHULKERN_E2E_HOST=localhost: the same listener under a name instead of its address, because a browser
	// makes no passkey for an IP address (UJ-11.S18).
	baseURL := "http://" + listener.Addr().String()
	switch host := getenv("SCHULKERN_E2E_HOST"); host {
	case "":
	case "localhost":
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		baseURL = "http://localhost:" + port
	default:
		listener.Close()
		return fmt.Errorf("SCHULKERN_E2E_HOST must be localhost, not %q", host)
	}
	smtpHost, smtpPort := "mail.invalid", "25" // without SCHULKERN_TEST_SMTP_ADDR nothing is sent (taggedMailer)
	smtpAddr := getenv("SCHULKERN_TEST_SMTP_ADDR")
	if smtpAddr != "" {
		if smtpHost, smtpPort, err = net.SplitHostPort(smtpAddr); err != nil {
			listener.Close()
			return fmt.Errorf("SCHULKERN_TEST_SMTP_ADDR must be host:port: %w", err)
		}
	}
	cfg, err := app.LoadConfig(func(key string) string {
		switch key {
		case "SCHULKERN_BASE_URL":
			return baseURL
		case "SCHULKERN_DB_URL":
			return "postgres://" // replaced by the clone's config below
		case "SMTP_HOST":
			return smtpHost
		case "SMTP_PORT":
			return smtpPort
		case "SMTP_FROM":
			return testSender
		case "SCHULKERN_BLOB_DIR":
			return blobDir
		case "SCHULKERN_FEEDBACK_TOKEN":
			return feedbackToken
		case "SCHULKERN_FIELD_KEYS":
			return fieldKeys
		case "SCHULKERN_OPERATOR_EMAIL":
			// Only the journeys of the health data look at the operator's mail (UJ-06.E2, E7).
			if strings.Contains(getenv("SCHULKERN_FEATURES"), health.Name) {
				return seed.Health.Operator
			}
			return ""
		case "SMTP_USER", "SMTP_PASSWORD":
			return ""
		}
		return getenv(key)
	})
	if err != nil {
		listener.Close()
		return err
	}
	// SCHULKERN_E2E_ENV=production or test runs the same wiring as that environment would (UJ-13.E4):
	// the configuration is read as development (an http base URL on loopback), then the environment
	// is set. Authentication is the same in all of them.
	switch env := getenv("SCHULKERN_E2E_ENV"); env {
	case "", string(app.EnvDevelopment):
	case string(app.EnvProduction), string(app.EnvTest):
		cfg.Env = app.Env(env)
	default:
		listener.Close()
		return fmt.Errorf("SCHULKERN_E2E_ENV must be development, test or production, not %q", env)
	}
	// A demo instance is seeded by `schulkern demo-reset` (REQ-TECH-QA-012): its clone comes from the
	// demo template (demoTemplate), a clone of the fixture template that the reset ran on once. A
	// demo server starts from it whatever session template the run has: the reset signs everyone out.
	var database string
	var db *pgx.ConnConfig
	switch template := getenv("SCHULKERN_E2E_TEMPLATE"); {
	case cfg.Demo:
		var demo testfx.DerivedTemplate
		if demo, err = demoTemplate(cfg.DemoMailDomain, fake.Now()); err == nil {
			database, db, err = demo.CreateClone(ctx, admin)
		}
	case template != "":
		database, db, err = testfx.CreateCloneOf(ctx, admin, template)
	default:
		database, db, err = testfx.CreateClone(ctx, admin)
	}
	if err != nil {
		listener.Close()
		return err
	}
	// The clone goes away however this process ends, short of a kill; a clone to be saved as the
	// session template is kept only when the server shut down cleanly.
	saved := false
	defer func() {
		if !saved {
			if err := testfx.DropDatabase(context.Background(), admin, database); err != nil {
				slog.Error("dropping the clone failed", "error", err.Error())
			}
		}
		// Last, because a Mailpit that does not answer must not leave the clone behind.
		if err := testfx.ForgetMail(getenv(testfx.EnvMailpitURL), database); err != nil {
			slog.Error("the mail of the test stays in Mailpit", "error", err.Error())
		}
	}()
	// A school before its first roster sync (UJ-13.S1): the clone keeps its school, year and staff.
	if getenv("SCHULKERN_E2E_FRESH") == "1" {
		if err := freshRoster(ctx, db); err != nil {
			listener.Close()
			return err
		}
	}
	// The data of the features below is written into a clone of the fixture template: a fresh school has none, and one that a test built and saved (SCHULKERN_E2E_BUILT) has its own.
	written := getenv("SCHULKERN_E2E_FRESH") != "1" && getenv("SCHULKERN_E2E_BUILT") != "1"
	// The half-day timetables of UJ-02 exist where their feature is on (seed.WriteHalfDays); a demo has none.
	if slices.Contains(cfg.Features, schedules.Name) && !cfg.Demo && written {
		if err := halfDays(ctx, db, fake.Now()); err != nil {
			listener.Close()
			return err
		}
	}
	// The health data of UJ-06 exists where its feature is on (seed.WriteHealth); a demo has none.
	if slices.Contains(cfg.Features, health.Name) && !cfg.Demo && written {
		if err := healthData(ctx, db, cfg.FieldKeys, fake.Now(), getenv("SCHULKERN_E2E_LOST_FIELD_KEY")); err != nil {
			listener.Close()
			return err
		}
	}
	// A demo has the emergency list that its nightly reset writes.
	if slices.Contains(cfg.Features, health.Name) && cfg.Demo {
		if err := demoEmergencyList(ctx, db, cfg.FieldKeys, fake.Now()); err != nil {
			listener.Close()
			return err
		}
	}
	// So do the logins of UJ-17.S130 to S139 (logins.WriteExample); a demo has those that its nightly reset writes (UJ-17.E139).
	if slices.Contains(cfg.Features, logins.Name) && written {
		if err := loginsData(ctx, db, cfg.FieldKeys, fake.Now(), cfg.Demo); err != nil {
			listener.Close()
			return err
		}
	}
	// A school year whose last epoch is not created yet (UJ-17.S28).
	if getenv("SCHULKERN_E2E_WITHOUT_LAST_EPOCH") == "1" {
		if err := withoutLastEpoch(ctx, db); err != nil {
			listener.Close()
			return err
		}
	}
	// Start owns the listener from here on and closes it when it fails.
	// The app sends its mail through the transport that tags every recipient with this database;
	// behind it is the mailer of the release wiring, with the settable clock.
	mailer := taggedMailer{database: database}
	if smtpAddr != "" {
		mailer.next = &notify.SMTP{Addr: cfg.SMTP.Addr(), From: cfg.SMTP.From, Clock: fake, Log: slog.Default(), DeliverReserved: true}
	}
	// The local Google and Microsoft (two tenants) of this process (slice 1C.4): the app signs in
	// against them as against the real ones. Their goroutines count as the control listener's.
	idp, err := oidctest.Start(controlContext(), fake)
	if err != nil {
		listener.Close()
		return err
	}
	defer func() { _ = idp.Close(context.Background()) }()
	a, err := app.Start(ctx, cfg, app.Options{Clock: fake, Listener: listener, DB: db, Mailer: mailer, OAuth: []oidc.Provider{idp.Microsoft(), idp.Google()},
		PushAllowed: func(u *url.URL) bool { return u.Hostname() == "127.0.0.1" }})
	if err != nil {
		return err
	}

	ctl, err := startControl(a, fake, mailer, idp, db)
	if err != nil {
		_ = a.Shutdown(context.Background())
		return err
	}
	// "Ready" is a server at rest, because the leak check compares with what it counts now (e2e/fixtures/harness.ts).
	if err := a.Settled(ctx); err != nil {
		_ = a.Shutdown(context.Background())
		return err
	}
	line, _ := json.Marshal(ready{URL: baseURL, Control: ctl.url, Token: ctl.token, Database: database, Start: fake.Now().Format(time.RFC3339), FeedbackToken: feedbackToken, Blobs: blobDir})
	fmt.Fprintln(stdout, string(line))

	select {
	case <-ctl.shutdown:
	case <-ctx.Done():
	case <-a.Done(): // the server ended by itself; Shutdown returns why
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = a.Shutdown(shutdownCtx)
	ctl.close(shutdownCtx)
	if err == nil && saveAs != "" {
		if err = testfx.SaveAsSessionTemplate(context.Background(), admin, database, saveAs); err == nil {
			saved = true
		}
	}
	return err
}
