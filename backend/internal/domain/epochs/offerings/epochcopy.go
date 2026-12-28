package offerings

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The way back from the copy of a whole epoch (issue #559; REQ-CUST-ACAD-105; DATA-MODEL §4, "Children Taken Along With a Copy").

// Undone is what the way back removed: the drafts, how many of them somebody had edited, their teachers, and the epoch they came from.
type Undone struct {
	Removed, Edited, Source int
	Teachers                []string
}

// SeenCopy is what the person who takes a copy back saw of it.
type SeenCopy struct {
	ID     string
	Edited int
}

// RemoveCopy deletes the drafts that the one copy of an epoch made, with the children taken along, also drafts somebody edited since; the epoch can
// be copied into again. mayUndo judges who copied; seen is the copy the person saw with how many of its drafts were edited: with any other nothing goes
// (catalog.ErrStale). NOT_FOUND "copy" without a copy, FAILED_PRECONDITION "released" once one of its offerings was
// released.
func (s *Service) RemoveCopy(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, epochID string, seen SeenCopy, mayUndo func(copiedBy string) error) (Undone, error) {
	var out Undone
	var by, copyID string
	err := tx.QueryRow(ctx, `SELECT c.copy_id::text, coalesce(c.copied_by::text, ''), e.number FROM epoch_copies c JOIN epochs e ON e.epoch_id = c.source_epoch_id
		WHERE c.epoch_id = $1::uuid FOR UPDATE OF c`, epochID).Scan(&copyID, &by, &out.Source)
	if err == pgx.ErrNoRows {
		return out, status.Error(codes.NotFound, "copy")
	}
	if err != nil {
		return out, err
	}
	// First whether it is the copy she saw: about another one, also somebody else's, she hears that things have changed.
	if copyID != seen.ID {
		return out, catalog.ErrStale
	}
	if err := mayUndo(by); err != nil {
		return out, err
	}
	// The series of the modules, then the offerings: the lock order of series.go.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('series:' || module_id)) FROM (SELECT DISTINCT o.module_id::text AS module_id
		FROM epoch_copy_offerings c JOIN module_offerings o USING (offering_id) WHERE c.epoch_id = $1::uuid ORDER BY 1) m`, epochID); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('taken:' || offering_id)) FROM (SELECT offering_id::text AS offering_id
		FROM epoch_copy_offerings WHERE epoch_id = $1::uuid ORDER BY 1) c`, epochID); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT o.offering_id::text, o.released_at IS NOT NULL OR o.status <> 'DRAFT', o.row_version <> c.row_version
		FROM epoch_copy_offerings c JOIN module_offerings o USING (offering_id) WHERE c.epoch_id = $1::uuid ORDER BY o.offering_id FOR UPDATE OF o`, epochID)
	if err != nil {
		return out, err
	}
	var ids []string
	var id string
	var released, edited, open bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &released, &edited}, func() error {
		ids = append(ids, id)
		open = open || released
		if edited {
			out.Edited++
		}
		return nil
	}); err != nil {
		return out, err
	}
	if open {
		return out, status.Error(codes.FailedPrecondition, "released")
	}
	if out.Edited != seen.Edited {
		return out, catalog.ErrStale
	}
	out.Removed = len(ids)
	var gone []*epochsv1.Offering
	for _, id := range ids {
		r, err := known(ctx, tx, p, now, id)
		if err != nil {
			return out, err
		}
		teachers, err := teacherIDs(ctx, tx, id)
		if err != nil {
			return out, err
		}
		for _, t := range teachers {
			if !slices.Contains(out.Teachers, t) {
				out.Teachers = append(out.Teachers, t)
			}
		}
		if err := s.leaveSeries(ctx, tx, now, p, r.offering); err != nil {
			return out, err
		}
		gone = append(gone, r.offering)
	}
	for _, o := range gone {
		if err := changed(ctx, tx, now, p.UserID, o); err != nil {
			return out, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM module_offerings WHERE offering_id = ANY($1::uuid[])`, ids); err != nil {
		return out, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM epoch_copies WHERE epoch_id = $1::uuid`, epochID)
	return out, err
}
