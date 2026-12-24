package importer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Service implements CatalogImportService.
type Service struct {
	epochsv1.UnimplementedCatalogImportServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}

var (
	errNotFound       = errors.New("importer: no such run")
	errNotCommittable = errors.New("importer: the run cannot be committed")
	errFilesChanged   = errors.New("importer: the files are not those of the dry run")
)

func (s *Service) internal(what string, err error) error {
	return dbfail.Internal(s.log, "catalog import", what, err)
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func (s *Service) today(now time.Time) time.Time {
	n := now.In(clock.Zurich)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// sizes checks the uploaded files: at least one, none over the cap.
func sizes(modulesCSV, offeringsCSV []byte) error {
	if len(modulesCSV) == 0 && len(offeringsCSV) == 0 {
		return status.Error(codes.InvalidArgument, "files")
	}
	if len(modulesCSV) > MaxFileBytes || len(offeringsCSV) > MaxFileBytes {
		return status.Error(codes.InvalidArgument, "too_large")
	}
	return nil
}

// planOf reads the world in the transaction and evaluates the files against it.
func planOf(ctx context.Context, tx pgx.Tx, today time.Time, modulesCSV, offeringsCSV []byte) (*plan, *world, error) {
	year, ok, err := catalog.YearOf(ctx, tx, today)
	if err != nil {
		return nil, nil, err
	}
	w, err := loadWorld(ctx, tx, year, ok)
	if err != nil {
		return nil, nil, err
	}
	return evaluate(w, modulesCSV, offeringsCSV), w, nil
}

// DryRunCatalogImport compares the files with the catalog and stores the run; nothing else changes.
func (s *Service) DryRunCatalogImport(ctx context.Context, req *epochsv1.DryRunCatalogImportRequest) (*epochsv1.DryRunCatalogImportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := sizes(req.GetModulesCsv(), req.GetOfferingsCsv()); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	var id string
	err = catalog.Retried(func() error {
		return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
			pl, _, err := planOf(ctx, tx, s.today(now), req.GetModulesCsv(), req.GetOfferingsCsv())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM sync_runs WHERE kind = $1 AND status = 'DRY_RUN' AND created_by = $2::uuid`, Kind, p.UserID); err != nil {
				return err
			}
			report, err := proto.Marshal(reportOf(pl.run))
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO sync_runs (kind, status, files, report, committable, created_by, created_at)
				VALUES ($1, 'DRY_RUN', $2, $3, $4, $5::uuid, $6) RETURNING run_id::text`,
				Kind, fingerprint(req.GetModulesCsv(), req.GetOfferingsCsv()), report, pl.run.Committable, p.UserID, now).Scan(&id); err != nil {
				return err
			}
			return storeIssues(ctx, tx, id, pl.issues)
		})
	})
	if err != nil {
		return nil, s.internal("a dry run", err)
	}
	run, err := s.load(ctx, s.pool, id)
	if err != nil {
		return nil, s.internal("reading a run", err)
	}
	return &epochsv1.DryRunCatalogImportResponse{Run: run}, nil
}

// ApplyCatalogImport commits a dry run in one transaction; a committed run answers with its report.
func (s *Service) ApplyCatalogImport(ctx context.Context, req *epochsv1.ApplyCatalogImportRequest) (*epochsv1.ApplyCatalogImportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(req.GetRunId()); err != nil {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	if len(req.GetModulesCsv()) > MaxFileBytes || len(req.GetOfferingsCsv()) > MaxFileBytes {
		return nil, status.Error(codes.InvalidArgument, "too_large")
	}
	now := s.clock.Now()
	// A commit writes the school's catalog and tells its teachers: a sensitive action like ApplyRoster
	// (REQ-TECH-SEC-010); the retry after the code carries the same run_id and commits once.
	if err := auth.StepUp(ctx, s.pool, p.SessionID, now); err != nil {
		switch {
		case errors.Is(err, auth.ErrStepUpRequired):
			return nil, status.Error(codes.FailedPrecondition, auth.StepUpRequired)
		case errors.Is(err, auth.ErrNoSession):
			return nil, status.Error(codes.Unauthenticated, "no session")
		}
		return nil, s.internal("checking the step-up", err)
	}
	err = catalog.Retried(func() error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if err := s.apply(ctx, tx, p, now, req); err != nil {
				return err
			}
			// Last: still her session, still within the step-up, and held until the commit.
			return auth.StepUpHeld(ctx, tx, p.SessionID, now)
		})
	})
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, status.Error(codes.FailedPrecondition, auth.StepUpRequired)
	case errors.Is(err, auth.ErrNoSession):
		return nil, status.Error(codes.Unauthenticated, "no session")
	case errors.Is(err, errNotFound):
		return nil, status.Error(codes.NotFound, "no such run")
	case errors.Is(err, errNotCommittable):
		return nil, status.Error(codes.FailedPrecondition, "not_committable")
	case errors.Is(err, errFilesChanged):
		return nil, status.Error(codes.FailedPrecondition, "files_changed")
	case err != nil:
		return nil, s.internal("committing a run", err)
	}
	run, err := s.load(ctx, s.pool, req.GetRunId())
	if err != nil {
		return nil, s.internal("reading a run", err)
	}
	return &epochsv1.ApplyCatalogImportResponse{Run: run}, nil
}

// apply checks the files again against the catalog as it is now and writes the rows without a problem. One import at a time.
// Anything that fails after the check (a row the form's own rules refuse) rolls the whole commit back.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *epochsv1.ApplyCatalogImportRequest) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sync:' || $1))`, Kind); err != nil {
		return err
	}
	var state string
	var stored []byte
	var committable bool
	err := tx.QueryRow(ctx, `SELECT status, files, committable FROM sync_runs WHERE run_id = $1::uuid AND kind = $2 FOR UPDATE`,
		req.GetRunId(), Kind).Scan(&state, &stored, &committable)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return errNotFound
	case err != nil:
		return err
	case state == "APPLIED":
		return nil // committed before: the same answer
	case !committable:
		return errNotCommittable
	case !bytes.Equal(stored, fingerprint(req.GetModulesCsv(), req.GetOfferingsCsv())):
		return errFilesChanged
	}
	pl, w, err := planOf(ctx, tx, s.today(now), req.GetModulesCsv(), req.GetOfferingsCsv())
	if err != nil {
		return err
	}
	if !pl.run.Committable {
		return errNotCommittable
	}
	teachers, err := write(ctx, tx, p, now, pl, w)
	if err != nil {
		return err
	}
	pl.run.Teachers, pl.run.EpochId, pl.run.EpochNumber = teachers, pl.epochOfFirst, int32(pl.epochNumber)
	report, err := proto.Marshal(reportOf(pl.run))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sync_runs SET status = 'APPLIED', files = NULL, report = $2, committable = true, applied_by = $3::uuid, applied_at = $4
		WHERE run_id = $1::uuid`, req.GetRunId(), report, p.UserID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_issues WHERE run_id = $1::uuid`, req.GetRunId()); err != nil {
		return err
	}
	return storeIssues(ctx, tx, req.GetRunId(), pl.issues)
}

// write creates the modules and the draft offerings of the plan and tells each named teacher once.
func write(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, pl *plan, w *world) ([]*epochsv1.CatalogImportTeacher, error) {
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
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE modules SET external_source = $2, external_id = $3 WHERE module_id = $1::uuid`, id, Source, m.ext); err != nil {
			return nil, err
		}
		ids[m.ext], owners[id] = id, owner
	}
	counts := map[string]int{}
	for _, o := range pl.offerings {
		moduleID := ids[o.module]
		owner, ok := owners[moduleID]
		if !ok {
			if err := tx.QueryRow(ctx, `SELECT coalesce(owner_user_id::text, $2) FROM modules WHERE module_id = $1::uuid`, moduleID, p.UserID).Scan(&owner); err != nil {
				return nil, err
			}
		}
		lead := o.lead
		if lead == "" {
			// No teacher named: the module's owner teaches the draft.
			lead = owner
		}
		if _, err := offerings.ImportDraft(ctx, tx, now, p, moduleID, lead, o.second, Source, o.ext, o.f); err != nil {
			return nil, err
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
		return nil, nil
	}
	if err := offerings.ImportedNotices(ctx, tx, p, now, pl.epochOfFirst, counts); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id::text = ANY($1)`, keys(counts))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*epochsv1.CatalogImportTeacher
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out = append(out, &epochsv1.CatalogImportTeacher{Name: name, Drafts: int32(counts[id])})
	}
	slices.SortFunc(out, func(a, b *epochsv1.CatalogImportTeacher) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out, rows.Err()
}

func keys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// GetCatalogImportRun returns a run, or the newest committed one.
func (s *Service) GetCatalogImportRun(ctx context.Context, req *epochsv1.GetCatalogImportRunRequest) (*epochsv1.GetCatalogImportRunResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	id := req.GetRunId()
	if id == "" {
		err := s.pool.QueryRow(ctx, `SELECT run_id::text FROM sync_runs WHERE kind = $1 AND status = 'APPLIED' ORDER BY applied_at DESC, run_id DESC LIMIT 1`, Kind).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return &epochsv1.GetCatalogImportRunResponse{}, nil
		}
		if err != nil {
			return nil, s.internal("reading the newest run", err)
		}
	} else if _, err := uuid.Parse(id); err != nil {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	run, err := s.load(ctx, s.pool, id)
	if errors.Is(err, errNotFound) {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	if err != nil {
		return nil, s.internal("reading a run", err)
	}
	return &epochsv1.GetCatalogImportRunResponse{Run: run}, nil
}

// reportOf is the run as stored: the problems are rows of sync_issues.
func reportOf(r *epochsv1.CatalogImportRun) *epochsv1.CatalogImportRun {
	out := proto.Clone(r).(*epochsv1.CatalogImportRun)
	out.Issues = nil
	return out
}

func storeIssues(ctx context.Context, tx pgx.Tx, id string, issues []issue) error {
	rows := make([][]any, len(issues))
	for i, is := range issues {
		rows[i] = []any{id, i, is.file, is.line, is.column, is.code, is.externalID, is.detail}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"sync_issues"},
		[]string{"run_id", "position", "file", "line", "column_name", "code", "external_id", "detail"}, pgx.CopyFromRows(rows))
	return err
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// load reads a run with its report, its problems and the names of who ran it.
func (s *Service) load(ctx context.Context, db querier, id string) (*epochsv1.CatalogImportRun, error) {
	var state, createdBy, appliedBy string
	var report []byte
	var created time.Time
	var applied *time.Time
	err := db.QueryRow(ctx, `
		SELECT r.status, r.report, r.created_at, r.applied_at,
		       coalesce(c.first_name || ' ' || c.last_name, ''), coalesce(a.first_name || ' ' || a.last_name, '')
		FROM sync_runs r LEFT JOIN users c ON c.user_id = r.created_by LEFT JOIN users a ON a.user_id = r.applied_by
		WHERE r.run_id = $1::uuid AND r.kind = $2`, id, Kind).Scan(&state, &report, &created, &applied, &createdBy, &appliedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &epochsv1.CatalogImportRun{}
	if err := proto.Unmarshal(report, out); err != nil {
		return nil, err
	}
	out.Id, out.CreatedAt, out.CreatedByName, out.AppliedByName = id, timestamppb.New(created), createdBy, appliedBy
	out.Status = epochsv1.CatalogImportStatus_CATALOG_IMPORT_STATUS_DRY_RUN
	if state == "APPLIED" {
		out.Status, out.AppliedAt = epochsv1.CatalogImportStatus_CATALOG_IMPORT_STATUS_APPLIED, timestamppb.New(*applied)
	}
	rows, err := db.Query(ctx, `SELECT file, line, column_name, code, external_id, detail FROM sync_issues WHERE run_id = $1::uuid ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	out.Issues, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*epochsv1.CatalogImportIssue, error) {
		i := &epochsv1.CatalogImportIssue{}
		err := row.Scan(&i.File, &i.Line, &i.Column, &i.Code, &i.ExternalId, &i.Detail)
		return i, err
	})
	return out, err
}
