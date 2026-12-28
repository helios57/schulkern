package special

import (
	"context"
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
		if err := covers.Hold(ctx, tx, id, on); err != nil {
			return err
		}
		d, err := lockDay(ctx, tx, req.GetSpecialDayId())
		if err != nil {
			return err
		}
		if !d.released {
			return command.Refused("not_released")
		}
		list, err := covers.Clashes(ctx, tx, d.covers())
		if err != nil {
			return err
		}
		at := slices.IndexFunc(list, func(x *epochsv1.SpecialClash) bool {
			day, _ := command.Day(x.Date)
			return x.OfferingId == id && day.Equal(on)
		})
		if at < 0 {
			return command.Missing("offering")
		}
		decision := ""
		switch {
		case req.GetKept() && (!list[at].Covered || req.GetDropped() || substitute != ""):
			return command.Invalid("kept")
		case substitute != "" && len(list[at].TeacherNames) == 0:
			return command.Invalid("substitute") // none of its teachers is away
		case req.GetKept():
			decision = covers.Kept
		case req.GetDropped():
			decision = covers.Dropped
		case substitute != "":
			decision = covers.Substitute
		}
		if substitute != "" {
			free, err := ids(ctx, tx, `SELECT u.user_id::text FROM users u, (SELECT $2::date AS day) c WHERE u.user_id = $1::uuid AND `+covers.TeachesSQL+` AND u.status <> 'LOCKED'
				AND NOT EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = $3::uuid AND t.user_id = u.user_id)`, substitute, command.ISO(on), id)
			if err != nil {
				return err
			}
			if len(free) == 0 {
				return command.Invalid("substitute")
			}
		}
		b := notify.NewBatch(p.UserID, now)
		// Of two special days on one day both pages show the one decision, and whoever replaces it takes it back for everybody it concerned.
		had, err := covers.Of(ctx, tx, id, on)
		if err != nil {
			return err
		}
		if had != nil {
			if had.Decision == decision && had.Substitute == substitute {
				out.Clashes = list
				return nil
			}
			if err := had.Withdrawn(ctx, tx, now, b); err != nil {
				return err
			}
		}
		if err := covers.Decide(ctx, tx, now, p.UserID, d.id, list[at], on, decision, substitute); err != nil {
			return err
		}
		if decision != "" {
			has, err := covers.Of(ctx, tx, id, on)
			if err != nil {
				return err
			}
			if err := has.Tell(ctx, tx, now, b); err != nil {
				return err
			}
		}
		// An entry of the view Team for the same lesson gives way to the decision.
		if err := covers.SettleDays(ctx, tx, now, b); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if out.Clashes, err = covers.Clashes(ctx, tx, d.covers()); err != nil {
			return err
		}
		if had != nil && had.Special != d.id {
			// The page of the other special day shows it too.
			other, err := findDay(ctx, tx, had.Special, "")
			if err != nil {
				return err
			}
			if err := changed(ctx, tx, now, other); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now, d)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, req.GetSpecialDayId(), "")
		if err != nil {
			return err
		}
		out.Clashes, err = covers.Clashes(ctx, tx, d.covers())
		return err
	})
}
