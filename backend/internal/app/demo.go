package app

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/migrations"
)

// DemoResetUsage is the usage of the demo-reset command.
const DemoResetUsage = "usage: schulkern demo-reset [--if-unseeded]   (alias: schulkern demo-seed)"

// testBuild is what /school.json tells about a test build; nil in production.
func testBuild(cfg Config, build string, demo bool) *httpapi.Testing {
	if cfg.Env == EnvProduction {
		return nil
	}
	t := &httpapi.Testing{Build: build, Demo: demo}
	if demo {
		t.VideosURL = cfg.DemoVideosURL
	}
	return t
}

// demoRoutes are the demo profiles of a demo instance (internal/seed.DemoPeople); nil elsewhere.
func demoRoutes(demo bool, domain notify.MailDomain) *httpapi.Demo {
	if !demo {
		return nil
	}
	d := &httpapi.Demo{}
	for _, p := range seed.DemoPeople() {
		d.Personas = append(d.Personas, httpapi.DemoPersona{Persona: p.Persona, Email: p.DemoEmail(domain)})
	}
	return d
}

// gallery is the screenshot gallery of a test image (SCHULKERN_GALLERY_DIR); nil in production.
func gallery(cfg Config, build string) *httpapi.Gallery {
	if cfg.Env == EnvProduction || cfg.GalleryDir == "" {
		return nil
	}
	return &httpapi.Gallery{Dir: cfg.GalleryDir, Key: httpapi.GalleryKey(build)}
}

// demoLoadLock is the advisory lock of a whole load of the example data.
const demoLoadLock = 0x5c4b_de31

// DemoResetCommand is `schulkern demo-reset` (alias `demo-seed`; REQ-TECH-QA-011, REQ-TECH-QA-012,
// UJ-13.S6), the nightly CronJob of deploy/k8s/components/demo-reset and, with --if-unseeded, the Job of every rollout, which loads the
// example data on a new instance and whenever they changed: it applies the migrations, then restores the demo seed in one transaction
// (internal/seed.Reset), binding SCHULKERN_TESTERS or, on the public demo, giving every address the
// domain SCHULKERN_DEMO_MAIL_DOMAIN (never both). It needs SCHULKERN_ENV (test or development,
// never production), SCHULKERN_DB_URL and SCHULKERN_BLOB_DIR (the images of
// the demo visitors' deleted feedback go), and refuses a database that `schulkern init` initialised.
// The output names no person and no address.
func DemoResetCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	ifUnseeded := false
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--if-unseeded":
		ifUnseeded = true
	default:
		return errors.New(DemoResetUsage)
	}
	switch Env(getenv("SCHULKERN_ENV")) {
	case EnvTest, EnvDevelopment:
	default:
		return errors.New("demo-reset: only a test instance or a development installation has the demo seed (SCHULKERN_ENV); nothing was changed")
	}
	testers, err := seed.ParseTesters(getenv("SCHULKERN_TESTERS"))
	if err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	// The public demo has role addresses on its own domain and no tester's address at all.
	domain, err := notify.ParseMailDomain(getenv("SCHULKERN_DEMO_MAIL_DOMAIN"))
	if err != nil {
		return errors.New("demo-reset: SCHULKERN_DEMO_MAIL_DOMAIN must be a mail domain such as schulkern.ch; nothing was changed")
	}
	if domain != "" && len(testers) > 0 {
		return errors.New("demo-reset: SCHULKERN_TESTERS and SCHULKERN_DEMO_MAIL_DOMAIN exclude each other: testers sign in on the test instance, " +
			"the public demo has role addresses only; nothing was changed")
	}
	// The images of the demo visitors' deleted items are removed from the blob directory.
	if getenv("SCHULKERN_BLOB_DIR") == "" {
		return errors.New("demo-reset: SCHULKERN_BLOB_DIR is required; nothing was changed")
	}
	blobs, err := blob.Open(getenv("SCHULKERN_BLOB_DIR"))
	if err != nil {
		return errors.New("demo-reset: SCHULKERN_BLOB_DIR cannot be opened as the blob directory; nothing was changed")
	}
	defer blobs.Close()
	// The invented logins of the children (feature logins) and important information about them (feature health) are sealed like real ones; without
	// the keys the demo has the services alone.
	var keys *crypto.Keys
	if spec := getenv("SCHULKERN_FIELD_KEYS"); spec != "" {
		if keys, err = crypto.ParseKeys(spec); err != nil {
			return errors.New("demo-reset: SCHULKERN_FIELD_KEYS cannot be read; nothing was changed")
		}
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if err != nil || getenv("SCHULKERN_DB_URL") == "" {
		// pgx repeats the DSN in its error; it may hold a password.
		return errors.New("demo-reset: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("demo-reset: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	now := c.Now()
	if _, err := migrate.Apply(ctx, conn, migrations.FS, now); err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	// One load at a time, from the look at the stamp to the new one: the nightly one and that of a rollout can meet. The connection ends it.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, int64(demoLoadLock)); err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	// --if-unseeded (the Job of components/demo-reset, which runs with every rollout): a database that already has the example data of this
	// binary is left alone, so a rollout without new ones never wipes the visitors' data; changed ones are loaded at once (owner, 2026-12-26).
	if ifUnseeded {
		var there bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM demo_personas)
			AND ($1 = '' OR EXISTS (SELECT 1 FROM demo_seed_stamp WHERE stamp = $1))`, seedStamp).Scan(&there); err != nil {
			return fmt.Errorf("demo-reset: %w", err)
		}
		if there {
			_, err := fmt.Fprintln(out, "schulkern demo-reset: the demo seed is already in place; nothing was changed.")
			return err
		}
	}
	// The stamp goes first and comes back last: a load that broke off is done again.
	if _, err := conn.Exec(ctx, `DELETE FROM demo_seed_stamp`); err != nil {
		return fmt.Errorf("demo-reset: %w", err)
	}
	if err := seed.Reset(ctx, conn, blobs, now, testers, domain); err != nil {
		return err
	}
	if err := seed.WriteDemoLogins(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the logins: %w", err)
	}
	if err := seed.WriteDemoWeekPlans(ctx, conn, blobs, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the week plans: %w", err)
	}
	if err := seed.WriteDemoChores(ctx, conn, now); err != nil {
		return fmt.Errorf("demo-reset: the chores: %w", err)
	}
	if err := seed.WriteDemoEmergencyList(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the emergency list: %w", err)
	}
	if err := seed.WriteDemoDiagnoses(ctx, conn, blobs, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the diagnoses: %w", err)
	}
	if err := seed.WriteDemoDocuments(ctx, conn, blobs, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the documents: %w", err)
	}
	if err := seed.WriteDemoFamilyForm(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the form of the families: %w", err)
	}
	if err := seed.WriteDemoPermissions(ctx, conn, now); err != nil {
		return fmt.Errorf("demo-reset: what the families allow: %w", err)
	}
	if err := seed.WriteDemoChildLists(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the lists of children: %w", err)
	}
	if err := seed.WriteDemoLetters(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the letters: %w", err)
	}
	if err := seed.WriteDemoDaily(ctx, conn, keys, now); err != nil {
		return fmt.Errorf("demo-reset: the daily life: %w", err)
	}
	if seedStamp != "" {
		if _, err := conn.Exec(ctx, `INSERT INTO demo_seed_stamp (stamp, loaded_at) VALUES ($1, $2)
			ON CONFLICT (only_row) DO UPDATE SET stamp = excluded.stamp, loaded_at = excluded.loaded_at`, seedStamp, now); err != nil {
			return fmt.Errorf("demo-reset: %w", err)
		}
	}
	_, err = fmt.Fprintf(out, "schulkern demo-reset: the demo seed is restored (%d personas, %d bound to testers); feedback is kept.\n",
		len(seed.People()), len(testers))
	return err
}
