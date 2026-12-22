package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/domain/health"
)

// WithdrawConsentUsage is the usage of the withdrawal of a health consent.
const WithdrawConsentUsage = "usage: schulkern withdraw-health-consent --student <ID in the school's list, or the one in the address of her page> --by <who>"

// WithdrawConsentCommand is `schulkern withdraw-health-consent` (REQ-CUST-GOV-004, OPERATIONS-AND-DEPLOYMENT §5): a school that switched the feature health off keeps the
// allergy tags for its kitchen, and the family has no page any more on which she withdraws her consent. The office passes her wish on, and the operator does it here. The name behind
// --by stands in the access log; the output names nobody.
func WithdrawConsentCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("withdraw-health-consent", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	student, by := flags.String("student", "", ""), flags.String("by", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || strings.TrimSpace(*student) == "" || strings.TrimSpace(*by) == "" {
		return errors.New(WithdrawConsentUsage)
	}
	for f := range strings.SplitSeq(getenv("SCHULKERN_FEATURES"), ",") {
		if strings.TrimSpace(f) == "health" {
			return errors.New("withdraw-health-consent: the feature health is on: the family withdraws the consent on its page; nothing was changed")
		}
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if getenv("SCHULKERN_DB_URL") == "" || err != nil {
		return errors.New("withdraw-health-consent: SCHULKERN_DB_URL is required")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("withdraw-health-consent: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var flagged bool
	way := "the ID in the school's list"
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		id := strings.TrimSpace(*student)
		find := func(column, id string) ([]string, error) {
			rows, err := tx.Query(ctx, `SELECT student_id::text FROM students WHERE `+column+` = $1`, id)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[string])
		}
		ids, err := find("external_id", id)
		if err != nil {
			return err
		}
		// A child entered by hand has no ID in the school's list.
		if _, wrong := uuid.Parse(id); len(ids) == 0 && wrong == nil {
			way = "the ID in the address of her page"
			if ids, err = find("student_id::text", strings.ToLower(id)); err != nil {
				return err
			}
		}
		if ids = slices.Compact(ids); len(ids) != 1 {
			return errStudent
		}
		flagged, err = health.Withdraw(ctx, tx, c.Now(), ids[0], strings.TrimSpace(*by))
		return err
	})
	switch {
	case errors.Is(err, errStudent):
		return errors.New("withdraw-health-consent: not exactly one student has this ID; nothing was changed")
	case errors.Is(err, consent.ErrNotGiven):
		return errors.New("withdraw-health-consent: no consent stands for this student; nothing was changed")
	case err != nil:
		return errors.New("withdraw-health-consent: the database refused it; nothing was changed")
	}
	stays := ""
	if flagged {
		stays = " An allergy was life-threatening: the kitchen and the care still see that there is one and ask the parents; tell the school to talk to them."
	}
	_, err = fmt.Fprintf(out, "schulkern withdraw-health-consent: the student was found by %s; the consent is withdrawn and what it covered is deleted; the access log says so.%s\n", way, stays)
	return err
}

var errStudent = errors.New("app: not exactly one student")
