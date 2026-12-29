// Package exports serves schulkern.epochs.v1.ExportService (slice 2E.5; REQ-CUST-ACAD-023; UJ-16.S26): the control sheet of a released
// offering as an A4 PDF.
package exports

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// maxFile is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxFile = 240 << 10

// Service implements ExportService.
type Service struct {
	epochsv1.UnimplementedExportServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "exports", what, err)
}

// participants are the names of the confirmed enrolments of an offering, by class and name (the order of the teacher's list).
func (s *Service) participants(ctx context.Context, offeringID string, today time.Time) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.first_name || ' ' || st.last_name
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED'
		ORDER BY c.name, st.last_name, st.first_name, st.student_id`, offeringID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ExportControlSheet is the control sheet of a released offering as an A4 PDF in the language of the reader (slice 2E.5;
// REQ-CUST-ACAD-023; UJ-16.S26). It tells nobody: nothing about the sheet is stored or sent.
func (s *Service) ExportControlSheet(ctx context.Context, req *epochsv1.ExportControlSheetRequest) (*epochsv1.ExportControlSheetResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// As the participants of an offering: every teacher reads every list (ADR-27), the office too.
	if p.Roles&(authz.Office|authz.RoleTeacher) == 0 {
		return nil, status.Error(codes.PermissionDenied, "participants")
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	now := s.clock.Now()
	o, e, err := s.releasedOffering(ctx, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	names, err := s.participants(ctx, o.Id, clampDay(catalog.Day(now), e))
	if err != nil {
		return nil, s.done("listing the participants", err)
	}
	weeks, err := offerings.SchoolWeeks(ctx, s.pool, e.ID)
	if err != nil {
		return nil, s.done("listing the weeks", err)
	}
	pc, err := printouts.LoadContext(ctx, s.pool, p.UserID, now)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	data, err := printouts.ControlSheet(pc, e, o, names, weeks)
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	if len(data) > maxFile {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	return &epochsv1.ExportControlSheetResponse{File: &epochsv1.ExportFile{FileName: "kontrollblatt-" + fileName(o) + ".pdf",
		ContentType: "application/pdf", Data: data, Rows: int32(len(names))}}, nil
}

// fileName is the module code and the group of an offering as a file name.
func fileName(o *epochsv1.Offering) string {
	name := unsafeName.ReplaceAllString(o.ModuleCode, "-")
	if g := o.GetFields().GetGroupLabel(); g != "" {
		name += "-" + unsafeName.ReplaceAllString(g, "-")
	}
	return name
}

// clampDay is today inside the epoch: its first day while it lies ahead, its last day once it is over.
func clampDay(today time.Time, e catalog.Epoch) time.Time {
	switch {
	case today.Before(e.First):
		return e.First
	case today.After(e.Last):
		return e.Last
	}
	return today
}

// releasedOffering is a released offering with its epoch; NOT_FOUND "offering" for one that is unknown or not released.
func (s *Service) releasedOffering(ctx context.Context, id string) (*epochsv1.Offering, catalog.Epoch, error) {
	var epochID string
	if err := s.pool.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, id).Scan(&epochID); errors.Is(err, pgx.ErrNoRows) {
		return nil, catalog.Epoch{}, status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return nil, catalog.Epoch{}, err
	}
	offs, err := plans.ReleasedOfferings(ctx, s.pool, epochID, id)
	if err != nil {
		return nil, catalog.Epoch{}, err
	}
	if len(offs) != 1 {
		return nil, catalog.Epoch{}, status.Error(codes.NotFound, "offering")
	}
	e, err := catalog.Find(ctx, s.pool, epochID)
	return offs[0], e, err
}
