// Command schulkern is the release binary: one process per school.
//
//	schulkern serve                                     run the installation (the default)
//	schulkern feedback export                           the open feedback of a test instance, as Markdown
//	schulkern feedback close <number> --ref <commit>    close an item with the commit that settled it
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
	if len(os.Args) >= 2 && os.Args[1] == "feedback" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		err := app.FeedbackCommand(ctx, os.Getenv, clock.SystemClock{}, os.Args[2:], os.Stdout)
		stop()
		if err != nil {
			fmt.Fprintln(os.Stderr, "schulkern:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 2 || (len(os.Args) == 2 && os.Args[1] != "serve") {
		fmt.Fprintln(os.Stderr, "usage: schulkern [serve]\n       "+app.FeedbackUsage)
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
