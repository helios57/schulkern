package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
)

// The database roles of OPERATIONS-AND-DEPLOYMENT §1.
const (
	AppRole        = "schulkern_app"
	AuditOwnerRole = "schulkern_audit_owner"
)

// bootstrapLock serialises two bootstrap Jobs on one database (an advisory lock of its own; the
// migrations use another key).
const bootstrapLock int64 = 0x5343484b424f4f54 // "SCHKBOOT"

// bootstrapStep is one version of the superuser part of an installation. A step runs once per
// database, in the transaction that records its version; a later version is a new step at the end,
// a step never changes once released (like a migration).
type bootstrapStep func(ctx context.Context, tx pgx.Tx, target bootstrapTarget) error

type bootstrapTarget struct {
	database    string
	appPassword string // empty: the app signs in without one (a Unix socket on an own VM)
}

// bootstrapSteps are the versions, from 1. Version 1 is the roles: they are not a step of their own,
// because every run applies them (bootstrapRoles) — a database restored from a dump onto a new
// server needs the role again, and a changed app password in the Secret must take effect. Version 2 is the
// schema `audit`, the access log of the health data (slice 6A.1, ADR-08).
var bootstrapSteps = []bootstrapStep{
	func(context.Context, pgx.Tx, bootstrapTarget) error { return nil },
	func(ctx context.Context, tx pgx.Tx, _ bootstrapTarget) error { return accesslog.Install(ctx, tx) },
}

// BootstrapVersion is the version a run brings the database to.
var BootstrapVersion = len(bootstrapSteps)

// BootstrapCommand is `schulkern bootstrap` (REQ-TECH-OPS-001, OPERATIONS-AND-DEPLOYMENT §4.4): the
// bootstrap Job runs it before every start of a new image. It connects with the superuser DSN
// SCHULKERN_BOOTSTRAP_DB_URL and takes the app's role, password and database from SCHULKERN_DB_URL,
// the app's own DSN, so both always agree. It applies the versions the database lacks and records
// each; every run also sets the roles, the app's password and the database's owner (idempotent),
// so a restored database or a changed password is put right. The output names versions only,
// never a password or a DSN.
func BootstrapCommand(ctx context.Context, getenv func(string) string, c clock.Clock, out io.Writer) error {
	var problems []string
	superDSN, appDSN := getenv("SCHULKERN_BOOTSTRAP_DB_URL"), getenv("SCHULKERN_DB_URL")
	if superDSN == "" {
		problems = append(problems, "SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required")
	}
	if appDSN == "" {
		problems = append(problems, "SCHULKERN_DB_URL (the app's DSN) is required")
	}
	if len(problems) > 0 {
		return errors.New("bootstrap: " + strings.Join(problems, "; "))
	}
	superCfg, err := pgx.ParseConfig(superDSN)
	if err != nil {
		return errors.New("bootstrap: SCHULKERN_BOOTSTRAP_DB_URL is not a valid PostgreSQL connection string")
	}
	appCfg, err := pgx.ParseConfig(appDSN)
	if err != nil {
		return errors.New("bootstrap: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	switch {
	case appCfg.User != AppRole:
		return fmt.Errorf("bootstrap: SCHULKERN_DB_URL must sign in as %s (the app never runs as another role)", AppRole)
	case superCfg.User == AppRole:
		return errors.New("bootstrap: SCHULKERN_BOOTSTRAP_DB_URL must be the superuser's DSN, not the app's")
	case superCfg.Database != appCfg.Database:
		return errors.New("bootstrap: SCHULKERN_BOOTSTRAP_DB_URL and SCHULKERN_DB_URL must name the same database")
	}

	conn, err := connectPatiently(ctx, superCfg, slog.Default())
	if err != nil {
		return errors.New("bootstrap: the database cannot be reached with SCHULKERN_BOOTSTRAP_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	from, to, err := bootstrap(ctx, conn, c.Now(), bootstrapTarget{database: superCfg.Database, appPassword: appCfg.Password})
	if err != nil {
		return err
	}
	if from == to {
		_, err = fmt.Fprintf(out, "schulkern bootstrap: version %d is current; the roles are in place.\n", to)
	} else {
		_, err = fmt.Fprintf(out, "schulkern bootstrap: version %d → %d.\n", from, to)
	}
	return err
}

// bootstrap brings the database to BootstrapVersion and returns the versions before and after.
func bootstrap(ctx context.Context, conn *pgx.Conn, now time.Time, target bootstrapTarget) (from, to int, err error) {
	var super bool
	if err := conn.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		return 0, 0, fmt.Errorf("bootstrap: reading the signed-in role: %w", err)
	}
	if !super {
		return 0, 0, errors.New("bootstrap: SCHULKERN_BOOTSTRAP_DB_URL must sign in as a superuser")
	}
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bootstrapLock); err != nil {
			return err
		}
		// The record of the versions; superuser only, the app has no right on it.
		if _, err := tx.Exec(ctx, `
			CREATE SCHEMA IF NOT EXISTS bootstrap;
			CREATE TABLE IF NOT EXISTS bootstrap.versions (version integer PRIMARY KEY, applied_at timestamptz NOT NULL);
			COMMENT ON TABLE bootstrap.versions IS 'retention: NONE (no personal data)'`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM bootstrap.versions`).Scan(&from); err != nil {
			return err
		}
		// Every run: the roles, the app's password from the Secret and the database's owner.
		if err := bootstrapRoles(ctx, tx, target); err != nil {
			return fmt.Errorf("the roles: %w", err)
		}
		if from > len(bootstrapSteps) {
			// A rollback to the previous image: the newer version stays (like the migrations).
			to = from
			return nil
		}
		for v := from + 1; v <= len(bootstrapSteps); v++ {
			if err := bootstrapSteps[v-1](ctx, tx, target); err != nil {
				return fmt.Errorf("version %d: %w", v, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO bootstrap.versions (version, applied_at) VALUES ($1, $2)`, v, now); err != nil {
				return err
			}
		}
		to = len(bootstrapSteps)
		return nil
	})
	if err != nil {
		// A PostgreSQL error names objects, never the password (it travels as a literal of its own).
		return 0, 0, fmt.Errorf("bootstrap: %w", err)
	}
	return from, to, nil
}

// bootstrapRoles is version 1, applied on every run (idempotent): the app's login role with the
// Secret's password, which owns the installation's database (so its migrations create the schema
// and the trusted extensions btree_gist and citext), and the owner of the `audit` schema, which
// never signs in.
func bootstrapRoles(ctx context.Context, tx pgx.Tx, target bootstrapTarget) error {
	password := "NULL"
	if target.appPassword != "" {
		escaped, err := tx.Conn().PgConn().EscapeString(target.appPassword)
		if err != nil {
			return errors.New("the app's password cannot be quoted")
		}
		password = "'" + escaped + "'"
	}
	// Roles belong to the server and an advisory lock to one database, so the Jobs of two databases of one server wait for each other here,
	// before the role is looked for: without it the second one fails ("already exists", "tuple concurrently updated").
	if _, err := tx.Exec(ctx, `LOCK TABLE pg_catalog.pg_authid IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	app := pgx.Identifier{AppRole}.Sanitize()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, AppRole).Scan(&exists); err != nil {
		return err
	}
	verb := "CREATE"
	if exists {
		// Another database of the same server was bootstrapped first (roles belong to the server).
		verb = "ALTER"
	}
	if _, err := tx.Exec(ctx, verb+" ROLE "+app+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD "+password); err != nil {
		// Only the code of the error: the statement holds the password.
		code := "no answer"
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
			code = "SQLSTATE " + pgErr.Code
		}
		return errors.New("creating the role " + AppRole + " failed (" + code + ")")
	}
	if _, err := tx.Exec(ctx, `
		DO $$BEGIN
			CREATE ROLE `+pgx.Identifier{AuditOwnerRole}.Sanitize()+` NOLOGIN;
		EXCEPTION WHEN duplicate_object THEN NULL;
		END$$`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `ALTER DATABASE `+pgx.Identifier{target.database}.Sanitize()+` OWNER TO `+app); err != nil {
		return err
	}
	return nil
}
