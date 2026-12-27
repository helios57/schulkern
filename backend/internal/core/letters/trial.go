package letters

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// ListTrialChildren lists the children who come or came for a trial and are not enrolled.
func (s *Service) ListTrialChildren(ctx context.Context, _ *corev1.ListTrialChildrenRequest) (*corev1.ListTrialChildrenResponse, error) {
	out := &corev1.ListTrialChildrenResponse{}
	return out, s.run.Read(ctx, "listing the trial children", func(tx pgx.Tx, _ time.Time) (err error) {
		if out.Sites, err = siteProtos(ctx, tx); err != nil {
			return err
		}
		if _, out.NextYear, err = schoolyear.InPreparation(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT t.trial_child_id::text, t.first_name, t.last_name, coalesce(t.site_id::text, ''), t.first_day, t.last_day, t.parents, t.street, t.building_number, t.postal_code, t.town, t.country_code,
			       t.row_version, (SELECT count(*) FROM letters l WHERE l.trial_child_id = t.trial_child_id), (t.last_day + make_interval(months => s.trial_months))::date
			FROM trial_children t, letter_settings s WHERE t.student_id IS NULL ORDER BY t.first_day DESC, t.last_name, t.first_name, t.trial_child_id`)
		if err != nil {
			return err
		}
		out.Children, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.TrialChild, error) {
			c := &corev1.TrialChild{}
			var a people.Address
			var first, last, gone time.Time
			err := r.Scan(&c.Id, &c.FirstName, &c.LastName, &c.SiteId, &first, &last, &c.Parents, &a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode, &c.Version, &c.Letters, &gone)
			c.FirstDay, c.LastDay, c.DeletedOn, c.Address = command.WireDay(first), command.WireDay(last), command.WireDay(gone), people.AddressProto(a)
			return c, err
		})
		return err
	})
}

// logTrial writes what happened to a trial child, without her name.
func logTrial(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, id, field string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.TrialChildChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: id, Field: field})
}

// holdTrial locks a trial child as the caller saw her: NOT_FOUND "trial_child" for one who is gone or enrolled, ABORTED "stale" for another version.
func holdTrial(ctx context.Context, tx pgx.Tx, id string, seen int64) error {
	var version int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM trial_children WHERE trial_child_id = nullif($1, '')::uuid AND student_id IS NULL FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return command.Missing("trial_child")
	}
	if err == nil && version != seen {
		return command.Stale()
	}
	return err
}

// SaveTrialChild adds or changes a trial child.
func (s *Service) SaveTrialChild(ctx context.Context, req *corev1.SaveTrialChildRequest) (*corev1.SaveTrialChildResponse, error) {
	c := req.GetChild()
	first, err := command.Name("first_name", c.GetFirstName(), 80)
	if err != nil {
		return nil, err
	}
	last, err := command.Name("last_name", c.GetLastName(), 80)
	if err != nil {
		return nil, err
	}
	parents, err := command.Text("parents", c.GetParents(), 160)
	if err != nil || strings.ContainsAny(parents, "\r\n") {
		return nil, command.Invalid("parents")
	}
	from, ok := command.Day(c.GetFirstDay())
	if !ok {
		return nil, command.Invalid("first_day")
	}
	to, ok := command.Day(c.GetLastDay())
	if !ok || to.Before(from) {
		return nil, command.Invalid("last_day")
	}
	x := c.GetAddress()
	a, err := people.CheckAddress(people.Address{Street: x.GetStreet(), BuildingNumber: x.GetBuildingNumber(), PostalCode: x.GetPostalCode(), Town: x.GetTown(), CountryCode: x.GetCountryCode()})
	if err != nil {
		return nil, command.Invalid("address")
	}
	out := &corev1.SaveTrialChildResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveTrialChild", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		site := command.Canonical(c.GetSiteId())
		var known, over bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE site_id = nullif($1, '')::uuid), ($2::date + make_interval(months => trial_months))::date <= $3::date FROM letter_settings`,
			site, command.ISO(to), command.ISO(command.Today(now))).Scan(&known, &over); err != nil {
			return err
		}
		if c.GetSiteId() != "" && !known {
			return command.Invalid("site_id")
		}
		if over { // the next night would delete her
			return command.Invalid("last_day")
		}
		values := []any{first, last, site, command.ISO(from), command.ISO(to), parents, a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode}
		field := "trial_added"
		if c.GetId() == "" {
			if err := tx.QueryRow(ctx, `
				INSERT INTO trial_children (first_name, last_name, site_id, first_day, last_day, parents, street, building_number, postal_code, town, country_code, entered_at)
				VALUES ($1, $2, nullif($3, '')::uuid, $4::date, $5::date, $6, $7, $8, $9, $10, $11, $12) RETURNING trial_child_id::text`, append(values, now)...).Scan(&out.Id); err != nil {
				return err
			}
		} else {
			field, out.Id = "trial_changed", command.Canonical(c.GetId())
			if err := holdTrial(ctx, tx, out.Id, c.GetVersion()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE trial_children SET first_name = $1, last_name = $2, site_id = nullif($3, '')::uuid, first_day = $4::date, last_day = $5::date, parents = $6, street = $7, building_number = $8,
				       postal_code = $9, town = $10, country_code = $11, row_version = row_version + 1 WHERE trial_child_id = $12::uuid`, append(values, out.Id)...); err != nil {
				return err
			}
		}
		if err := logTrial(ctx, tx, now, p, out.Id, field); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// RemoveTrialChild deletes a trial child with her letters.
func (s *Service) RemoveTrialChild(ctx context.Context, req *corev1.RemoveTrialChildRequest) (*corev1.RemoveTrialChildResponse, error) {
	out := &corev1.RemoveTrialChildResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveTrialChild", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		id := command.Canonical(req.GetId())
		if err := holdTrial(ctx, tx, id, req.GetVersion()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM trial_children WHERE trial_child_id = $1::uuid`, id); err != nil {
			return err
		}
		if err := logTrial(ctx, tx, now, p, id, "trial_removed"); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}
