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
// SCHULKERN_DEMO=1 (a demo instance: the clone is reset to the demo seed first, with the role
// addresses on SCHULKERN_DEMO_MAIL_DOMAIN when that is set), optional SCHULKERN_E2E_FRESH=1 (a
// school before its first roster sync: students, guardians and classes are removed, fresh.go), optional
// SCHULKERN_E2E_WITHOUT_LAST_EPOCH=1 (the last epoch of the school year is removed, fresh.go), optional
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
//	POST /shutdown   stops the server and drops the database
//	GET  /debug/pprof/…  the standard pprof endpoints (only in this build)
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "schulkern-e2e:", err)
		os.Exit(1)
	}
}

// demoReset marks the clone as a demo instance's database and restores the demo seed in it, with the
// public demo's mail domain (SCHULKERN_DEMO_MAIL_DOMAIN, "" for none) as `schulkern demo-reset` takes it.
func demoReset(ctx context.Context, db *pgx.ConnConfig, blobDir string, domain notify.MailDomain, c *clocktest.FakeClock) error {
	blobs, err := blob.Open(blobDir)
	if err != nil {
		return err
	}
	defer blobs.Close()
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, c.Now()); err != nil {
		return err
	}
	return seed.Reset(ctx, conn, blobs, c.Now(), nil, domain)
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
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	if env := getenv("SCHULKERN_ENV"); env != string(app.EnvDevelopment) {
		return fmt.Errorf("SCHULKERN_ENV must be development, not %q", env)
	}
	// Never the real time: a test that does not set the clock sees the fixtures' instant on every run.
	start := testfx.FixtureStart()
	if raw := getenv("SCHULKERN_E2E_NOW"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return fmt.Errorf("SCHULKERN_E2E_NOW is not RFC 3339: %w", err)
		}
		start = t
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
	var database string
	var db *pgx.ConnConfig
	if template := getenv("SCHULKERN_E2E_TEMPLATE"); template != "" {
		database, db, err = testfx.CreateCloneOf(ctx, admin, template)
	} else {
		database, db, err = testfx.CreateClone(ctx, admin)
	}
	if err != nil {
		return err
	}
	// The clone goes away however this process ends, short of a kill; a clone to be saved as the
	// session template is kept only when the server shut down cleanly.
	saved := false
	defer func() {
		if saved {
			return
		}
		if err := testfx.DropDatabase(context.Background(), admin, database); err != nil {
			slog.Error("dropping the clone failed", "error", err.Error())
		}
	}()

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
	baseURL := "http://" + listener.Addr().String()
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
	// A demo instance is seeded by `schulkern demo-reset` (REQ-TECH-QA-012): the clone of the fixture
	// template, which holds the same school and personas, is marked as demo-seeded and reset once.
	if cfg.Demo {
		if err := demoReset(ctx, db, cfg.BlobDir, cfg.DemoMailDomain, fake); err != nil {
			listener.Close()
			return err
		}
	}
	// A school before its first roster sync (UJ-13.S1): the clone keeps its school, year and staff.
	if getenv("SCHULKERN_E2E_FRESH") == "1" {
		if err := freshRoster(ctx, db); err != nil {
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
	a, err := app.Start(ctx, cfg, app.Options{Clock: fake, Listener: listener, DB: db, Mailer: mailer, OAuth: []oidc.Provider{idp.Microsoft(), idp.Google()}})
	if err != nil {
		return err
	}

	ctl, err := startControl(a, fake, mailer, idp)
	if err != nil {
		_ = a.Shutdown(context.Background())
		return err
	}
	line, _ := json.Marshal(ready{URL: baseURL, Control: ctl.url, Token: ctl.token, Database: database, Start: fake.Now().Format(time.RFC3339), FeedbackToken: feedbackToken})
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
