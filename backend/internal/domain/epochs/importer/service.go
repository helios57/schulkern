package importer

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
)

// Files are the contents of modules.csv and offerings.csv; one of them may be left out (nil).
type Files struct{ Modules, Offerings []byte }

// Counts is what a file holds: every data row is new, already there or has an error.
type Counts struct{ Rows, Created, Existing, Errors int }

// Issue is a problem of a row, or a row that was skipped ("exists"), by file, line (the header is line 1; 0 for the whole file) and column.
type Issue struct {
	File, Column, Code, ExternalID, Detail string
	Line                                   int
}

// Report is what the files make of the catalog; a file that was not given has no counts.
type Report struct {
	Modules, Offerings *Counts
	Issues             []Issue
	// Ignored are the unknown columns, as "file:column".
	Ignored []string
	// Epoch is the number of the epoch of the new offerings; 0 without one.
	Epoch int
	// Told is the number of teachers who got a notice; 0 for a dry run.
	Told int
}

// What Run refuses, with nothing changed.
var (
	ErrFiles    = errors.New("importer: no file, or one that is too large")
	ErrNoAdmin  = errors.New("importer: no active school admin has this address")
	ErrUnusable = errors.New("importer: a file cannot be read at all") // the report names why
)

// Run imports the files for the school admin with the address, in one transaction and one import at a time: rows with a problem are left
// out and named in the report, and a failure while writing leaves nothing behind. A dry run makes the same report and writes nothing.
func Run(ctx context.Context, db interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}, now time.Time, admin string, f Files, dryRun bool) (*Report, error) {
	if len(f.Modules) == 0 && len(f.Offerings) == 0 || len(f.Modules) > MaxFileBytes || len(f.Offerings) > MaxFileBytes {
		return nil, ErrFiles
	}
	email, err := auth.NormalizeEmail(admin)
	if err != nil {
		return nil, ErrNoAdmin
	}
	var report *Report
	err = catalog.Retried(func() error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('import:catalog'))`); err != nil {
				return err
			}
			p := session.Principal{Roles: authz.RoleSchoolAdmin}
			err := tx.QueryRow(ctx, `SELECT user_id::text FROM users u WHERE email = $1 AND `+auth.ActsSQL+` AND roles_at(user_id, roles, $3) & $2 <> 0`,
				email, int32(authz.RoleSchoolAdmin), now).Scan(&p.UserID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoAdmin
			}
			if err != nil {
				return err
			}
			pl, w, err := planOf(ctx, tx, now, f)
			if err != nil {
				return err
			}
			report = pl.report
			if pl.fatal {
				return ErrUnusable
			}
			if dryRun {
				return nil
			}
			report.Told, err = write(ctx, tx, p, now, pl, w)
			return err
		})
	})
	if err != nil && !errors.Is(err, ErrUnusable) {
		return nil, err
	}
	return report, err
}

// planOf reads the world in the transaction and evaluates the files against it.
func planOf(ctx context.Context, tx pgx.Tx, now time.Time, f Files) (*plan, *world, error) {
	n := now.In(clock.Zurich)
	year, ok, err := catalog.YearOf(ctx, tx, time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, nil, err
	}
	w, err := loadWorld(ctx, tx, year, ok)
	if err != nil {
		return nil, nil, err
	}
	return evaluate(w, f.Modules, f.Offerings), w, nil
}

// write creates the modules and the draft offerings of the plan and tells each named teacher once; told is how many.
func write(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, pl *plan, w *world) (told int, err error) {
	ids := map[string]string{} // module external ID -> module
	owners := map[string]string{}
	for ext, m := range w.modules {
		ids[ext] = m.id
	}
	for _, m := range pl.modules {
		owner := m.owner
		if owner == "" {
			owner = p.UserID
		}
		id, err := modules.Create(ctx, tx, now, owner, m.f)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE modules SET external_source = $2, external_id = $3 WHERE module_id = $1::uuid`, id, Source, m.ext); err != nil {
			return 0, err
		}
		ids[m.ext], owners[id] = id, owner
	}
	counts := map[string]int{}
	for _, o := range pl.offerings {
		moduleID := ids[o.module]
		owner, ok := owners[moduleID]
		if !ok {
			if err := tx.QueryRow(ctx, `SELECT coalesce(owner_user_id::text, $2) FROM modules WHERE module_id = $1::uuid`, moduleID, p.UserID).Scan(&owner); err != nil {
				return 0, err
			}
		}
		lead := o.lead
		if lead == "" {
			// No teacher named: the module's owner teaches the draft.
			lead = owner
		}
		if _, err := offerings.ImportDraft(ctx, tx, now, p, moduleID, lead, o.second, Source, o.ext, o.f); err != nil {
			return 0, err
		}
		// Told once per offering: the teachers the file names and the module's owner, who is named by the module row and
		// holds the draft of her module (the importing school admin is not told, she did it).
		for _, t := range slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(o.named), owner)))) {
			if t != p.UserID {
				counts[t]++
			}
		}
	}
	if len(counts) == 0 {
		return 0, nil
	}
	return len(counts), offerings.ImportedNotices(ctx, tx, p, now, pl.epochOfFirst, counts)
}
