package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/migrations"
)

// InitUsage is the usage of the init command.
const InitUsage = `usage: schulkern init --school-name <name> --admin-email <address>
                      [--school-short-name <name>] [--admin-first-name <name>] [--admin-last-name <name>]
                      [--admin-locale de-CH|fr-CH|it-CH|en]`

// The first admin's name until she changes it, when the command line gives none (UJ-12.S1 names
// only the address).
const (
	defaultAdminFirstName = "Schul"
	defaultAdminLastName  = "Admin"
)

// ErrAlreadyInitialised is the refusal of a second `schulkern init` (UJ-12.E7). It names no
// school and no person: the output of a Job ends up in the cluster's logs.
var ErrAlreadyInitialised = errors.New("init: this database is already initialised (it has its school settings); " +
	"init runs once per installation and changed nothing")

// InitCommand is `schulkern init` (REQ-TECH-OPS-003, OPERATIONS-AND-DEPLOYMENT §4.5), a one-off
// Job of the release image with the installation's SCHULKERN_DB_URL. It applies the migrations
// (as the server would), then in one transaction writes the school settings, creates the first
// school admin and queues her sign-in link: the running installation mails it. The link is never
// printed, and the output names neither the school nor the person. A second run refuses with
// ErrAlreadyInitialised and changes nothing.
func InitCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the error below names the problem; the default output would repeat values
	school := fs.String("school-name", "", "")
	short := fs.String("school-short-name", "", "")
	email := fs.String("admin-email", "", "")
	first := fs.String("admin-first-name", defaultAdminFirstName, "")
	last := fs.String("admin-last-name", defaultAdminLastName, "")
	locale := fs.String("admin-locale", string(i18n.DeCH), "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errors.New(InitUsage)
	}
	var problems []string
	if strings.TrimSpace(*school) == "" {
		problems = append(problems, "--school-name is required")
	}
	if *email == "" {
		problems = append(problems, "--admin-email is required")
	} else if _, err := auth.NormalizeEmail(*email); err != nil {
		problems = append(problems, "--admin-email must be an email address")
	}
	if strings.TrimSpace(*first) == "" || strings.TrimSpace(*last) == "" {
		problems = append(problems, "--admin-first-name and --admin-last-name must not be empty")
	}
	if i18n.Parse(*locale) != i18n.Locale(*locale) {
		problems = append(problems, "--admin-locale must be de-CH, fr-CH, it-CH or en")
	}
	if getenv("SCHULKERN_DB_URL") == "" {
		problems = append(problems, "SCHULKERN_DB_URL is required")
	}
	if len(problems) > 0 {
		return errors.New("init: " + strings.Join(problems, "; ") + "\n" + InitUsage)
	}
	if strings.TrimSpace(*short) == "" {
		*short = *school
	}

	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if err != nil {
		// pgx repeats the DSN in its error; it may hold a password.
		return errors.New("init: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("init: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	now := c.Now()
	if _, err := migrate.Apply(ctx, conn, migrations.FS, now); err != nil {
		return fmt.Errorf("init: %w", err)
	}

	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := settings.Initialise(ctx, tx, now, settings.School{Name: *school, ShortName: *short}); err != nil {
			return err
		}
		if _, err := auth.AddUser(ctx, tx, now, auth.NewUser{
			Email: *email, FirstName: *first, LastName: *last, Roles: authz.RoleSchoolAdmin,
			Status: auth.StatusActive, Locale: i18n.Locale(*locale),
		}); err != nil {
			return err
		}
		return auth.EnqueueLink(ctx, tx, now, *email)
	})
	switch {
	case errors.Is(err, settings.ErrInitialised):
		return ErrAlreadyInitialised
	case err != nil:
		return errors.New("init: the database refused the initialisation; nothing was changed")
	}
	_, err = io.WriteString(out, "schulkern init: the installation is initialised. The first school admin's sign-in link "+
		"is queued; the running installation emails it.\n")
	return err
}
