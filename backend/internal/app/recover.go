package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
)

// RecoverAdminUsage is the usage of the recover-admin command.
const RecoverAdminUsage = `usage: schulkern recover-admin --email <address>`

// RecoverAdminCommand is `schulkern recover-admin --email …` (REQ-CUST-GOV-012, REQ-TECH-SEC-011;
// AUTH-AND-SECURITY §4; UJ-11.S16): the operator's way back for a school admin who has lost her
// second factor, run as a one-off Job with the installation's SCHULKERN_DB_URL. In one transaction
// it revokes her sessions and second factor, makes her account active, writes one admin_audit_log
// row without an actor (the operator) and queues her recovery link and the DPO's email; the running
// installation mails both. It needs no active admin. The output names neither the person nor the
// address, and the operator gets no session.
func RecoverAdminCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("recover-admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	email := fs.String("email", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *email == "" {
		return errors.New(RecoverAdminUsage)
	}
	if getenv("SCHULKERN_DB_URL") == "" {
		return errors.New("recover-admin: SCHULKERN_DB_URL is required\n" + RecoverAdminUsage)
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if err != nil {
		// pgx repeats the DSN in its error; it may hold a password.
		return errors.New("recover-admin: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("recover-admin: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var ended int
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		sessions, err := auth.RecoverAdmin(ctx, tx, c.Now(), *email)
		ended = len(sessions)
		return err
	})
	switch {
	case errors.Is(err, auth.ErrNoAdmin):
		return errors.New("recover-admin: no school admin has this address; nothing was changed")
	case errors.Is(err, auth.ErrOtherAdmin):
		return errors.New("recover-admin: another school admin is active; she recovers this account in the app with the " +
			"four-eyes recovery (UJ-11.S3). Nothing was changed")
	case err != nil:
		return errors.New("recover-admin: the database refused the recovery; nothing was changed")
	}
	_, err = fmt.Fprintf(out, "schulkern recover-admin: the second factor revoked, sessions ended: %d; the account is active, "+
		"one audit entry written. The recovery link and the data protection officer's email are queued; "+
		"the running installation emails them.\n", ended)
	return err
}
