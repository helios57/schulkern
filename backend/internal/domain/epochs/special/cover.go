package special

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// SetOfferingCover implements the RPC. See the contract in special_days.proto.
func (s *Service) SetOfferingCover(ctx context.Context, req *epochsv1.SetOfferingCoverRequest) (*epochsv1.SetOfferingCoverResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil, command.Denied("cover")
	}
	out := &epochsv1.SetOfferingCoverResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetOfferingCover", out, func(tx pgx.Tx, now time.Time) error {
		on, err := wireDate("date", req.GetDate())
		if err != nil {
			return err
		}
		substitute := command.Canonical(req.GetSubstituteId())
		if req.GetSubstituteId() != "" && (substitute == "" || req.GetDropped()) {
			return command.Invalid("substitute")
		}
		id := command.Canonical(req.GetOfferingId())
		if id == "" {
			return command.Missing("offering")
		}
		if err := covers.Hold(ctx, tx, id, on); err != nil {
			return err
		}
		back := !req.GetDropped() && substitute == ""
		// A dropped lesson is taken back on the view *Team* too, where there may be no special day any more; there is nothing else to decide without one.
		d := day{released: true}
		if req.GetSpecialDayId() != "" || !back {
			if d, err = lockDay(ctx, tx, req.GetSpecialDayId()); err != nil {
				return err
			}
			if !d.released {
				return command.Refused("not_released")
			}
			if out.Clashes, err = covers.Clashes(ctx, tx, d.covers()); err != nil {
				return err
			}
		}
		at := slices.IndexFunc(out.Clashes, func(x *epochsv1.SpecialClash) bool {
			day, _ := command.Day(x.Date)
			return x.OfferingId == id && day.Equal(on)
		})
		if at < 0 && !back {
			return command.Missing("offering")
		}
		if substitute != "" && out.Clashes[at].ReasonGone {
			return command.Refused("reason_gone")
		}
		if substitute != "" {
			free, err := ids(ctx, tx, `SELECT u.user_id::text FROM users u WHERE u.user_id = $1::uuid AND roles_at(u.user_id, u.roles, ($2::date + time '12:00') AT TIME ZONE 'Europe/Zurich') & $4 <> 0
				AND u.status <> 'LOCKED'
				AND NOT EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = $3::uuid AND t.user_id = u.user_id)`, substitute, command.ISO(on), id, int32(authz.RoleTeacher))
			if err != nil {
				return err
			}
			if len(free) == 0 {
				return command.Invalid("substitute")
			}
		}
		// Of two special days on one day both pages show the one decision, and whoever replaces it takes it back for everybody it concerned.
		lesson, err := covers.Of(ctx, tx, id, on)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && at < 0 && d.id != "" && !lesson.Dropped {
			return command.Missing("offering")
		}
		if err != nil {
			return err
		}
		// The button of the view *Team* only takes back that a lesson is dropped: who stands in by now was decided after the page was read.
		if d.id == "" && !lesson.Dropped {
			return nil
		}
		// The day is over and the lesson did not take place.
		if lesson.Dropped && !req.GetDropped() && on.Before(command.Today(now)) {
			return command.Invalid("date")
		}
		if lesson.Dropped == req.GetDropped() && lesson.Substitute == substitute && !lesson.Partly() && !(back && lesson.Left) {
			return nil
		}
		b := notify.NewBatch(p.UserID, now)
		if err := lesson.Decide(ctx, tx, now, b, p.UserID, req.GetDropped(), d.id, substitute); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if d.id == "" {
			d.id = id
			return changed(ctx, tx, now, d)
		}
		if out.Clashes, err = covers.Clashes(ctx, tx, d.covers()); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
	if req.GetSpecialDayId() == "" {
		return out, err
	}
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, req.GetSpecialDayId(), "")
		if err != nil {
			return err
		}
		out.Clashes, err = covers.Clashes(ctx, tx, d.covers())
		return err
	})
}
