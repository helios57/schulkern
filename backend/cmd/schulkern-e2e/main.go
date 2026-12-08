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
// SCHULKERN_E2E_PROFILE_DIR (CPU, heap and allocation profiles of the process
// are written there, ci/profile.sh), optional SCHULKERN_TEST_SMTP_ADDR (the
// shared Mailpit as host:port; without it sending mail fails). The mail
// settings of an installation (SMTP_HOST, SMTP_PORT, SMTP_FROM) are derived
// from it; the sender is testSender. SCHULKERN_FIELD_KEYS is a fresh random key
// of the process: no key is ever in the repository, and nothing in the fixture
// template is sealed with one.
//
// Control listener (bearer token from the ready line):
//
//	GET  /stats      connections, streams, subscribers, goroutines (without the control listener's own)
//	POST /clock      {"set":"2026-08-17T08:00:00+02:00"} or {"advance":"36h"}
//	POST /quiesce    returns when due jobs have run and the outbox is drained
//	POST /mail       {"from":"…","to":["…"],"subject":"…","text":"…"} sends through the test build's
//	                 mail transport, which tags every recipient with the database name (mail.go)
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

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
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
	database, db, err := testfx.CreateClone(ctx, admin)
	if err != nil {
		return err
	}
	// The clone goes away however this process ends, short of a kill.
	defer func() {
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
	// The field keys of this process (TOTP secrets): generated, never from the repository.
	fieldKeys := crypto.NewKeySpec()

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
	// Start owns the listener from here on and closes it when it fails.
	// The app sends its mail through the transport that tags every recipient with this database;
	// behind it is the mailer of the release wiring, with the settable clock.
	mailer := taggedMailer{database: database}
	if smtpAddr != "" {
		mailer.next = &notify.SMTP{Addr: cfg.SMTP.Addr(), From: cfg.SMTP.From, Clock: fake, Log: slog.Default(), DeliverReserved: true}
	}
	a, err := app.Start(ctx, cfg, app.Options{Clock: fake, Listener: listener, DB: db, Mailer: mailer})
	if err != nil {
		return err
	}

	ctl, err := startControl(a, fake, mailer)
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
	return err
}
