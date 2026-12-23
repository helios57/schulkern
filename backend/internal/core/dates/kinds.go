package dates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The limits of a kind of dates.
const (
	MaxKindName    = 60
	MaxDescription = 300
)

const kindColumns = `SELECT kind_id::text, row_version, name, description, day_off, retired FROM date_kinds`

func scanKind(r pgx.CollectableRow) (*corev1.DateKind, error) {
	k := &corev1.DateKind{}
	return k, r.Scan(&k.Id, &k.RowVersion, &k.Name, &k.Description, &k.DayOff, &k.Retired)
}

// kinds returns the kinds in the order of the school.
func kinds(ctx context.Context, db command.Querier) ([]*corev1.DateKind, error) {
	rows, err := db.Query(ctx, kindColumns+` ORDER BY position, kind_id`)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the kinds: %w", err)
	}
	return pgx.CollectRows(rows, scanKind)
}

// kind reads a kind; the lock of change keeps it as it is.
func kind(ctx context.Context, tx pgx.Tx, id string) (*corev1.DateKind, error) {
	if !command.IsUUID(id) {
		return nil, command.Missing("kind")
	}
	rows, err := tx.Query(ctx, kindColumns+` WHERE kind_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	k, err := pgx.CollectExactlyOneRow(rows, scanKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.Missing("kind")
	}
	return k, err
}

// SaveDateKind adds or changes a kind of dates.
func (s *Service) SaveDateKind(ctx context.Context, req *corev1.SaveDateKindRequest) (*corev1.SaveDateKindResponse, error) {
	in := req.GetKind()
	name, err := command.Name("name", in.GetName(), MaxKindName)
	if err != nil {
		return nil, err
	}
	description, err := command.Text("description", in.GetDescription(), MaxDescription)
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveDateKindResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveDateKind", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		before := ""
		var err error
		if in.GetId() == "" {
			err = tx.QueryRow(ctx, `INSERT INTO date_kinds (name, description, day_off, position) SELECT $1, $2, $3, coalesce(max(position), 0) + 1 FROM date_kinds RETURNING kind_id::text`,
				name, description, in.GetDayOff()).Scan(&out.Id)
		} else {
			old, readErr := kind(ctx, tx, in.GetId())
			if readErr != nil {
				return readErr
			}
			if old.RowVersion != in.GetRowVersion() || old.Retired {
				return command.Stale()
			}
			if old.DayOff != in.GetDayOff() {
				return command.Invalid("day_off")
			}
			before, out.Id = old.Name, old.Id
			_, err = tx.Exec(ctx, `UPDATE date_kinds SET name = $2, description = $3, row_version = row_version + 1 WHERE kind_id = $1::uuid`, old.Id, name, description)
		}
		if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.ConstraintName == "date_kinds_name_key" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, "kind", before, name); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeSchool)
	})
}

// RemoveDateKind removes a kind, or offers it no longer when dates have it.
func (s *Service) RemoveDateKind(ctx context.Context, req *corev1.RemoveDateKindRequest) (*corev1.RemoveDateKindResponse, error) {
	out := &corev1.RemoveDateKindResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveDateKind", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		k, err := kind(ctx, tx, req.GetId())
		if err != nil || k.Retired {
			return err
		}
		var others int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM school_dates WHERE kind_id = $1::uuid) + (SELECT count(*) FROM school_holidays WHERE kind_id = $1::uuid),
			       (SELECT count(*) FROM date_kinds WHERE day_off AND NOT retired AND kind_id <> $1::uuid)`, k.Id).Scan(&out.Kept, &others); err != nil {
			return err
		}
		if k.DayOff && others == 0 { // the holidays of the calendar always have a kind
			return command.Refused("last_day_off")
		}
		sql := `DELETE FROM date_kinds WHERE kind_id = $1::uuid`
		if out.Kept > 0 {
			sql = `UPDATE date_kinds SET retired = true, row_version = row_version + 1 WHERE kind_id = $1::uuid`
		}
		if _, err := tx.Exec(ctx, sql, k.Id); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, "kind", k.Name, ""); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeSchool)
	})
}
