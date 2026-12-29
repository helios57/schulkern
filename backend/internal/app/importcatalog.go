package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/importer"
)

// ImportCatalogUsage is the usage of the import of the existing modules and offerings.
const ImportCatalogUsage = "usage: schulkern import-catalog --by <address of a school admin> [--modules <modules.csv>] [--offerings <offerings.csv>] [--dry-run]"

// ImportCatalogCommand is `schulkern import-catalog` (REQ-CUST-ACAD-022, OPERATIONS-AND-DEPLOYMENT §5): the one-time import of the modules and
// offerings a school already has. The modules without an owner belong to the school admin of --by, who also stands in the notices of the teachers.
func ImportCatalogCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("import-catalog", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	by, modules, offerings := flags.String("by", "", ""), flags.String("modules", "", ""), flags.String("offerings", "", "")
	dryRun := flags.Bool("dry-run", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *by == "" || *modules == "" && *offerings == "" {
		return errors.New(ImportCatalogUsage)
	}
	on := false
	for f := range strings.SplitSeq(getenv("SCHULKERN_FEATURES"), ",") {
		on = on || strings.TrimSpace(f) == "epochs"
	}
	if !on {
		return errors.New("import-catalog: the feature epochs is off; nothing was changed")
	}
	var files importer.Files
	for _, f := range []struct {
		path string
		to   *[]byte
	}{{*modules, &files.Modules}, {*offerings, &files.Offerings}} {
		if f.path == "" {
			continue
		}
		data, err := os.ReadFile(f.path)
		if err != nil {
			return fmt.Errorf("import-catalog: %w; nothing was changed", err)
		}
		if len(data) == 0 {
			return fmt.Errorf("import-catalog: %s is empty; nothing was changed", f.path)
		}
		*f.to = data
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if getenv("SCHULKERN_DB_URL") == "" || err != nil {
		return errors.New("import-catalog: SCHULKERN_DB_URL is required")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("import-catalog: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	report, err := importer.Run(ctx, conn, c.Now(), *by, files, *dryRun)
	if report != nil {
		if err := report.Write(out); err != nil {
			return err
		}
	}
	switch {
	case errors.Is(err, importer.ErrFiles):
		return fmt.Errorf("import-catalog: a file is larger than %d MB; nothing was changed", importer.MaxFileBytes>>20)
	case errors.Is(err, importer.ErrNoAdmin):
		return errors.New("import-catalog: no active school admin has the address of --by; nothing was changed")
	case errors.Is(err, importer.ErrUnusable):
		return errors.New("import-catalog: a file cannot be read; nothing was changed")
	case err != nil:
		return errors.New("import-catalog: the database refused it; nothing was changed")
	case *dryRun:
		_, err = fmt.Fprintln(out, "schulkern import-catalog: dry run, nothing was changed; the same command without --dry-run imports the new rows.")
	case report.Epoch > 0:
		_, err = fmt.Fprintf(out, "schulkern import-catalog: the new rows are imported, the offerings as drafts of epoch %d; teachers told: %d.\n", report.Epoch, report.Told)
	default:
		_, err = fmt.Fprintln(out, "schulkern import-catalog: the new rows are imported.")
	}
	return err
}
