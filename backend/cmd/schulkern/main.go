// Command schulkern is the release binary: one process per school.
//
//	schulkern serve                                     run the installation (the default)
//	schulkern bootstrap                                 the database roles, as superuser (idempotent, versioned)
//	schulkern init --school-name … --admin-email …      initialise the installation, once
//	schulkern backup [--tag <tag>]                      a backup into SCHULKERN_BACKUP_DIR (in the PostgreSQL image)
//	schulkern restore --by … [--backup <name>]          a backup into a new database (--without-access-log: although its log was lost; --access-log-only: only the log, into a running one)
//	schulkern restore-test                              the weekly restore into a scratch database
//	schulkern check-access-log                          check the hash chain of the access log of the health data now
//	schulkern settle-access-log --by … --reason …       close an incident of the access log after it was cleared up, as superuser
//	schulkern rotate-keys [--leave-damaged] [--lost v1]  seal every value of an older field key with the newest one, while people work
//	schulkern withdraw-health-consent --student … --by …  end a family's consent to the health data while the feature health is off
//	schulkern import-catalog --by … [--modules …] [--offerings …] [--dry-run]  the modules and offerings a school already has, from two CSV files
//	schulkern copy-self <path>                          copies the binary (init container of the backup pods)
//	schulkern feedback export                           the open feedback of a test instance, as Markdown
//	schulkern feedback close <number> --ref <commit>    close an item with the commit that settled it
//	schulkern demo-reset [--if-unseeded]                restore the demo seed of a test instance (alias demo-seed); --if-unseeded only when it is not there yet or changed
//	schulkern recover-admin --email <address>           revoke a locked-out admin's second factor, mail a recovery link
//
// Configuration comes from the environment only (OPERATIONS-AND-DEPLOYMENT §2).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if len(os.Args) >= 2 {
		var command func(ctx context.Context) error
		switch os.Args[1] {
		case "feedback":
			command = func(ctx context.Context) error {
				return app.FeedbackCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "init":
			command = func(ctx context.Context) error {
				return app.InitCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "backup":
			command = func(ctx context.Context) error {
				return app.BackupCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "restore":
			command = func(ctx context.Context) error {
				return app.RestoreCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "restore-test":
			command = func(ctx context.Context) error {
				return app.RestoreTestCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "settle-access-log":
			command = func(ctx context.Context) error {
				return app.SettleAccessLogCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "rotate-keys":
			command = func(ctx context.Context) error {
				return app.RotateKeysCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "withdraw-health-consent":
			command = func(ctx context.Context) error {
				return app.WithdrawConsentCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "import-catalog":
			command = func(ctx context.Context) error {
				return app.ImportCatalogCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "check-access-log":
			command = func(ctx context.Context) error {
				return app.CheckAccessLogCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "demo-reset", "demo-seed":
			command = func(ctx context.Context) error {
				return app.DemoResetCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "recover-admin":
			command = func(ctx context.Context) error {
				return app.RecoverAdminCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
			}
		case "copy-self":
			command = func(context.Context) error { return app.CopySelfCommand(os.Args[2:], os.Stdout) }
		case "bootstrap":
			if len(os.Args) == 2 {
				command = func(ctx context.Context) error {
					return app.BootstrapCommand(ctx, os.Getenv, clock.SystemClock{}, os.Stdout)
				}
			}
		}
		if command != nil {
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
			err := command(ctx)
			stop()
			if err != nil {
				fmt.Fprintln(os.Stderr, "schulkern:", err)
				os.Exit(1)
			}
			return
		}
	}
	if len(os.Args) > 2 || (len(os.Args) == 2 && os.Args[1] != "serve") {
		fmt.Fprintln(os.Stderr, "usage: schulkern [serve]\n       schulkern bootstrap\n       "+app.InitUsage+"\n       "+app.FeedbackUsage+
			"\n       "+app.BackupUsage+"\n       "+app.RestoreUsage+"\n       "+app.RestoreTestUsage+"\n       "+app.CopySelfUsage+"\n       "+app.CheckAccessLogUsage+"\n       "+app.RotateKeysUsage+"\n       "+app.WithdrawConsentUsage+"\n       "+app.ImportCatalogUsage+"\n       "+app.SettleAccessLogUsage+
			"\n       "+app.DemoResetUsage+"\n       "+app.RecoverAdminUsage)
		os.Exit(2)
	}
	if err := serve(); err != nil {
		slog.Error("stopped", "error", err.Error())
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := app.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	a, err := app.Start(ctx, cfg, app.Options{})
	if err != nil {
		return err
	}
	select {
	case <-a.Done():
		// The server stopped by itself; Shutdown releases the pool and returns that error.
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return a.Shutdown(shutdownCtx)
}
