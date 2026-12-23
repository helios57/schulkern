package dates

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// staff refuses an account that is not a member of the staff today.
func staff(ctx context.Context, tx pgx.Tx, now time.Time, userID string) error {
	if !command.IsUUID(userID) {
		return command.Missing("person")
	}
	var is bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE user_id = $1::uuid AND roles_at(user_id, roles, $2) & $3 <> 0)`, userID, now, int32(authz.StaffRoles)).Scan(&is); err != nil {
		return err
	}
	if !is {
		return command.Missing("person")
	}
	return nil
}

// GetStaffPlaces reads where a member of the staff works.
func (s *Service) GetStaffPlaces(ctx context.Context, req *corev1.GetStaffPlacesRequest) (*corev1.GetStaffPlacesResponse, error) {
	out := &corev1.GetStaffPlacesResponse{}
	return out, s.run.Read(ctx, "reading where somebody works", func(tx pgx.Tx, now time.Time) error {
		if err := staff(ctx, tx, now, req.GetUserId()); err != nil {
			return err
		}
		works, err := worksAt(ctx, tx, req.GetUserId())
		if err != nil {
			return err
		}
		out.Places = placesProto(works)
		if out.Sites, err = named(ctx, tx, sitesSQL); err != nil {
			return err
		}
		out.Levels, err = named(ctx, tx, levelsSQL)
		return err
	})
}

// SaveStaffPlaces saves where a member of the staff works.
func (s *Service) SaveStaffPlaces(ctx context.Context, req *corev1.SaveStaffPlacesRequest) (*corev1.SaveStaffPlacesResponse, error) {
	list, err := readPlaces(req.GetPlaces())
	if err != nil {
		return nil, err
	}
	opened, err := readPlaces(req.GetOpened())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveStaffPlacesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveStaffPlaces", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if err := staff(ctx, tx, now, req.GetUserId()); err != nil {
			return err
		}
		stored, err := worksAt(ctx, tx, req.GetUserId())
		if err != nil {
			return err
		}
		if !slices.Equal(stored, opened) {
			return command.Stale()
		}
		if slices.Equal(stored, list) {
			return nil
		}
		if err := known(ctx, tx, list); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM staff_places WHERE user_id = $1::uuid`, req.GetUserId()); err != nil {
			return err
		}
		if err := writePlaces(ctx, tx, `INSERT INTO staff_places (user_id, site_id, level_id)`, req.GetUserId(), list); err != nil {
			return err
		}
		names := map[string]string{}
		for _, sql := range []string{sitesSQL, levelsSQL} {
			of, err := named(ctx, tx, sql)
			if err != nil {
				return err
			}
			for _, x := range of {
				names[x.Id] = x.Name
			}
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StaffPlacesChanged, SubjectKind: audit.KindStaff, SubjectID: req.GetUserId(),
			Field: "places", Before: words(names, stored), After: words(names, list)}); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.UserScope(req.GetUserId()))
	})
}

// words are places by name for the audit trail: "Lernwil · Mittelstufe, Spielhausen"; empty for everywhere.
func words(names map[string]string, list []Place) string {
	var out []string
	for _, p := range list {
		out = append(out, strings.Trim(names[p.Site]+" · "+names[p.Level], " ·"))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}
