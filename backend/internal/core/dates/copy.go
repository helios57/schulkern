package dates

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// oneYear is the step of a copy: 52 weeks, so a date stays on its weekday and moves by a day or two.
const oneYear = 52 * 7

// CopySchoolDates copies one date or all of a school year into the next one, as drafts.
func (s *Service) CopySchoolDates(ctx context.Context, req *corev1.CopySchoolDatesRequest) (*corev1.CopySchoolDatesResponse, error) {
	if req.GetDateId() != "" && !command.IsUUID(req.GetDateId()) {
		return nil, command.Missing("date")
	}
	if req.GetYearId() == "" {
		return nil, command.Invalid("year_id")
	}
	out := &corev1.CopySchoolDatesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "CopySchoolDates", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		today := command.Today(now)
		list, err := years(ctx, tx, p.Roles)
		if err != nil {
			return err
		}
		from, err := yearOf(list, req.GetYearId(), today)
		if err != nil {
			return err
		}
		to, ok := next(list, from)
		if !ok || to.over(today) {
			return command.Refused("no_next_year")
		}
		out.NextYearId = to.ID
		all, err := read(ctx, tx, from.ID, req.GetDateId())
		if err != nil {
			return err
		}
		all = slices.DeleteFunc(all, func(d Date) bool { return d.DayOff })
		if req.GetDateId() != "" && len(all) == 0 {
			return command.Missing("date")
		}
		// A date whose sites and levels are all gone was for nobody the school still has: it is not copied, and never becomes one for the whole school.
		all = slices.DeleteFunc(all, func(d Date) bool {
			return len(d.Places) > 0 && !slices.ContainsFunc(d.Places, func(p Place) bool { return p.Gone == "" })
		})
		for _, d := range all {
			var made bool
			if err := tx.QueryRow(ctx, `
				WITH made AS (
					INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, starts_at, ends_at, place, note, team_only, draft, copied_from)
					SELECT $2::uuid, kind_id, title, first_day + $3::int, last_day + $3::int, starts_at, ends_at, place, note, team_only, true, date_id FROM school_dates WHERE date_id = $1::uuid
					ON CONFLICT (copied_from) DO NOTHING RETURNING date_id),
				places AS (INSERT INTO school_date_places (date_id, site_id, level_id) SELECT made.date_id, p.site_id, p.level_id FROM made, school_date_places p WHERE p.date_id = $1::uuid AND p.gone IS NULL)
				SELECT EXISTS (SELECT 1 FROM made)`, d.ID, to.ID, oneYear).Scan(&made); err != nil {
				return err
			}
			if made {
				out.Copied++
			} else {
				out.Already++
			}
		}
		if out.Copied == 0 {
			return nil
		}
		if err := room(ctx, tx, "school_dates", to.ID, 0, MaxDates); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, "copy", from.Name, to.Name+" · "+strconv.Itoa(int(out.Copied))); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeOffice)
	})
}

// ReleaseSchoolDates shows drafts to the families and the team they are for.
func (s *Service) ReleaseSchoolDates(ctx context.Context, req *corev1.ReleaseSchoolDatesRequest) (*corev1.ReleaseSchoolDatesResponse, error) {
	if n := len(req.GetDateIds()); n == 0 || n > MaxDates || slices.ContainsFunc(req.GetDateIds(), func(id string) bool { return !command.IsUUID(id) }) {
		return nil, command.Invalid("date_ids")
	}
	out := &corev1.ReleaseSchoolDatesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ReleaseSchoolDates", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, err := openYear(ctx, tx, req.GetYearId(), command.Today(now))
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE school_dates SET draft = false, row_version = row_version + 1 WHERE academic_year_id = $1::uuid AND draft AND date_id = ANY($2::uuid[])`, y.ID, req.GetDateIds())
		if err != nil {
			return err
		}
		if out.Released = int32(tag.RowsAffected()); out.Released == 0 {
			return nil
		}
		if err := audited(ctx, tx, now, p, "release", "", y.Name+" · "+strconv.Itoa(int(out.Released))); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeSchool)
	})
}
