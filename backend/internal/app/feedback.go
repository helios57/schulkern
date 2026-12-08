package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/feedback"
)

// FeedbackUsage is the usage of the feedback command.
const FeedbackUsage = "usage: schulkern feedback export | schulkern feedback close <number> --ref <commit>"

// FeedbackCommand is `schulkern feedback …` (OPERATIONS-AND-DEPLOYMENT §6): the same as GET
// /feedback/export and POST /feedback/{number}/close, as a one-off Job of the release image. It
// needs SCHULKERN_ENV (not production), SCHULKERN_DB_URL and, for the image links, SCHULKERN_BASE_URL.
// A close is written with its event, so the tester's open list follows live.
func FeedbackCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	var number int64
	var ref string
	switch {
	case len(args) == 1 && args[0] == "export":
	case len(args) == 4 && args[0] == "close" && args[2] == "--ref":
		n, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || n < 1 {
			return errors.New(FeedbackUsage)
		}
		number, ref = n, args[3]
	default:
		return errors.New(FeedbackUsage)
	}
	switch Env(getenv("SCHULKERN_ENV")) {
	case EnvTest, EnvDevelopment:
	default:
		return errors.New("feedback: only a test instance or a development installation has feedback (SCHULKERN_ENV)")
	}
	pool, err := pgxpool.New(ctx, getenv("SCHULKERN_DB_URL"))
	if err != nil {
		return errors.New("feedback: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	defer pool.Close()
	store := feedback.NewStore(pool)

	if ref == "" {
		text, err := feedback.Export(ctx, store, strings.TrimSuffix(getenv("SCHULKERN_BASE_URL"), "/"))
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, text)
		return err
	}
	it, err := store.Close(ctx, c.Now(), number, ref)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "feedback %d closed with %s\n", it.Number, it.ClosedRef)
	return err
}
