package exports

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// ExportControlSheet is the control sheet of a released offering as an A4 PDF in the language of the reader (slice 2E.5;
// REQ-CUST-ACAD-023; UJ-16.S26). It writes no row of the history and tells nobody: nothing about the sheet is stored or sent.
func (s *Service) ExportControlSheet(ctx context.Context, req *epochsv1.ExportControlSheetRequest) (*epochsv1.ExportControlSheetResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// As the participant list: every teacher reads every list (ADR-27), the office too.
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
	list, err := s.participants(ctx, o.Id, clampDay(catalog.Day(now), e))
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
	names := make([]string, len(list))
	for i, x := range list {
		names[i] = x.name
	}
	data, err := printouts.ControlSheet(pc, e, o, names, weeks)
	if err != nil {
		return nil, s.done("writing the PDF", err)
	}
	if len(data) > maxFile {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	return &epochsv1.ExportControlSheetResponse{File: &epochsv1.ExportFile{FileName: "kontrollblatt-" + fileName(o) + ".pdf",
		ContentType: "application/pdf", Data: data, Rows: int32(len(list))}}, nil
}

// fileName is the module code and the group of an offering as a file name.
func fileName(o *epochsv1.Offering) string {
	name := unsafeName.ReplaceAllString(o.ModuleCode, "-")
	if g := o.GetFields().GetGroupLabel(); g != "" {
		name += "-" + unsafeName.ReplaceAllString(g, "-")
	}
	return name
}
