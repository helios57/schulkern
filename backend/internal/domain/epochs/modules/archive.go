package modules

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Delete and archive (slice 2A.9; UJ-14.S23, E14): a module that was never offered is deleted for
// good, one that was offered is archived and can be restored. Nobody is told (no student has seen
// the module before an offering was released), one audit row each.

// owned locks a module and checks that the caller may change it; it returns the module's code and
// title and whether it is archived. NOT_FOUND for none, PERMISSION_DENIED for another teacher's.
func owned(ctx context.Context, tx pgx.Tx, p session.Principal, id string) (code, title string, archived bool, err error) {
	if !isUUID(id) {
		return "", "", false, status.Error(codes.InvalidArgument, "module_id")
	}
	var owner string
	err = tx.QueryRow(ctx, `
		SELECT coalesce(owner_user_id::text, ''), code, title, archived_at IS NOT NULL
		FROM modules WHERE module_id = $1::uuid FOR UPDATE`, id).Scan(&owner, &code, &title, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, status.Error(codes.NotFound, "module")
	}
	if err != nil {
		return "", "", false, err
	}
	if !mayEdit(p, owner) {
		return "", "", false, status.Error(codes.PermissionDenied, "not_owner")
	}
	return code, title, archived, nil
}

func auditModule(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, action audit.Action, id, code, title string) error {
	return audit.Append(ctx, tx, now, audit.Entry{
		ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: id, Field: "module", Before: code, After: title,
	})
}

// DeleteModule deletes a module none of whose offerings was ever released. Its drafts and the
// prerequisite rules naming it go with it (ON DELETE CASCADE); its code is not given again, as the
// running number of its prefix stays.
func (s *Service) DeleteModule(ctx context.Context, req *epochsv1.DeleteModuleRequest) (*epochsv1.DeleteModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.DeleteModuleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DeleteModule", out, func(tx pgx.Tx, now time.Time) error {
		code, title, _, err := owned(ctx, tx, p, req.GetModuleId())
		if err != nil {
			return err
		}
		var offered bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offerings WHERE module_id = $1::uuid AND released_at IS NOT NULL)`,
			req.GetModuleId()).Scan(&offered); err != nil {
			return err
		}
		if offered {
			return status.Error(codes.FailedPrecondition, "offered")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM modules WHERE module_id = $1::uuid`, req.GetModuleId()); err != nil {
			return err
		}
		return auditModule(ctx, tx, p, now, audit.ModuleDeleted, req.GetModuleId(), code, title)
	})
	if err != nil {
		return nil, s.done("deleting a module", err)
	}
	return out, nil
}

// setArchived archives or restores a module; a module already in that state is returned unchanged.
func (s *Service) setArchived(ctx context.Context, key, method, id string, archive bool, action audit.Action) (*epochsv1.Module, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// Archive and restore answer with the same message layout (a Module in field 1), so one stored response type serves both.
	out := &epochsv1.ArchiveModuleResponse{}
	err = s.command(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		code, title, archived, err := owned(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if archived != archive {
			var at any
			if archive {
				at = now
			}
			if _, err := tx.Exec(ctx, `UPDATE modules SET archived_at = $2, updated_at = $3, row_version = row_version + 1 WHERE module_id = $1::uuid`,
				id, at, now); err != nil {
				return err
			}
			if err := auditModule(ctx, tx, p, now, action, id, code, title); err != nil {
				return err
			}
		}
		out.Module, err = one(ctx, tx, p, id)
		return err
	})
	if err != nil {
		return nil, s.done("archiving a module", err)
	}
	return out.Module, nil
}

// ArchiveModule archives a module; it leaves the lists and takes no new or copied offering.
func (s *Service) ArchiveModule(ctx context.Context, req *epochsv1.ArchiveModuleRequest) (*epochsv1.ArchiveModuleResponse, error) {
	m, err := s.setArchived(ctx, req.GetIdempotencyKey(), "ArchiveModule", req.GetModuleId(), true, audit.ModuleArchived)
	if err != nil {
		return nil, err
	}
	return &epochsv1.ArchiveModuleResponse{Module: m}, nil
}

// RestoreModule brings an archived module back.
func (s *Service) RestoreModule(ctx context.Context, req *epochsv1.RestoreModuleRequest) (*epochsv1.RestoreModuleResponse, error) {
	m, err := s.setArchived(ctx, req.GetIdempotencyKey(), "RestoreModule", req.GetModuleId(), false, audit.ModuleRestored)
	if err != nil {
		return nil, err
	}
	return &epochsv1.RestoreModuleResponse{Module: m}, nil
}
