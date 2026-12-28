package dates

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// oneYear is the step of a copy: 52 weeks, so a date stays on its weekday and moves by a day or two.
const oneYear = 52 * 7

// Moved is a day of a school year as a copy brings it into a later one, that many years on: on the same weekday.
func Moved(day time.Time, years int) time.Time { return day.AddDate(0, 0, years*oneYear) }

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
		list, err := years(ctx, tx, p, now)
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
		all = slices.DeleteFunc(all, func(d Date) bool { return d.DayOff || d.Meeting })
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
					INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, starts_at, ends_at, place, note, team_only, draft, together, copied_from)
					SELECT $2::uuid, kind_id, title, first_day + $3::int, last_day + $3::int, starts_at, ends_at, place, note, team_only, true, true, date_id FROM school_dates WHERE date_id = $1::uuid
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

// settle notes that the drafts of a school year were released together: a date that comes from now on tells whom it is for (telling), and so does a draft
// that was held back. A year in preparation is released to nobody.
func settle(ctx context.Context, tx pgx.Tx, yearID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO school_date_years (academic_year_id, dates_released)
		VALUES ($1::uuid, true) ON CONFLICT (academic_year_id) DO UPDATE SET dates_released = true WHERE NOT school_date_years.dates_released`, yearID)
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE school_dates SET together = false WHERE academic_year_id = $1::uuid AND together`, yearID)
	}
	return err
}

// ReleaseSchoolDates shows drafts to the families and the team they are for. A draft of a day off becomes a holiday of the school's calendar.
func (s *Service) ReleaseSchoolDates(ctx context.Context, req *corev1.ReleaseSchoolDatesRequest) (*corev1.ReleaseSchoolDatesResponse, error) {
	if n := len(req.GetDateIds()); n == 0 || n > MaxDates || slices.ContainsFunc(req.GetDateIds(), func(id string) bool { return !command.IsUUID(id) }) {
		return nil, command.Invalid("date_ids")
	}
	out := &corev1.ReleaseSchoolDatesResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ReleaseSchoolDates", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, err := openYear(ctx, tx, p, req.GetYearId(), now)
		if err != nil {
			return err
		}
		out.Released, out.Told, err = s.release(ctx, tx, p, now, y, req.GetDateIds(), req.GetOverwriteIds())
		return err
	})
}

// release makes the drafts with these IDs finished ones and tells whom they are for; overwrite are those that replace a holiday although it was changed since.
func (s *Service) release(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, y Year, dateIDs, overwrite []string) (released, told int32, err error) {
	_, news, common, err := telling(ctx, tx, y, command.Today(now))
	if err != nil {
		return 0, 0, err
	}
	all, err := read(ctx, tx, y.ID, "")
	if err != nil {
		return 0, 0, err
	}
	var plain, off []Date
	together := false // the drafts of a copy are among them and the year had no common release yet: this is it, and it tells nobody
	ids := []string{}
	for _, d := range all {
		named := func(id string) bool { return strings.EqualFold(id, d.ID) }
		switch {
		case !d.Draft || !slices.ContainsFunc(dateIDs, named):
		case d.Outdated && !slices.ContainsFunc(overwrite, named):
			return 0, 0, command.Stale() // the holiday it changes was changed since: somebody chooses which one holds
		case d.DayOff:
			off = append(off, d) // from a file or not, it makes no other date quiet
		default:
			plain, ids, together = append(plain, d), append(ids, d.ID), together || d.Together && !common
		}
	}
	if released = int32(len(plain) + len(off)); released == 0 {
		return 0, 0, nil
	}
	t := newTeller(p.UserID, now)
	if len(plain) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE school_dates SET draft = false, together = false, row_version = row_version + 1 WHERE date_id = ANY($1::uuid[])`, ids); err != nil {
			return 0, 0, err
		}
		if y.Released && len(plain) > 1 {
			if err := settle(ctx, tx, y.ID); err != nil {
				return 0, 0, err
			}
		}
		for _, d := range plain {
			d.Draft = false
			if err := t.about(ctx, tx, nil, &d, news && !together); err != nil {
				return 0, 0, err
			}
		}
	}
	if len(off) > 0 {
		if err := s.releaseDaysOff(ctx, tx, p, t, y, all, off); err != nil {
			return 0, 0, err
		}
	}
	if err := t.team(ctx, tx, y.ID); err != nil {
		return 0, 0, err
	}
	if err := t.batch.Close(ctx, tx); err != nil {
		return 0, 0, err
	}
	if err := audited(ctx, tx, now, p, "release", "", y.Name+" · "+strconv.Itoa(int(released))); err != nil {
		return 0, 0, err
	}
	return released, t.told, announce(ctx, tx, now, y)
}

// releaseDaysOff makes the drafts holidays of the school's calendar, each under its ID; one that changes a holiday changes that one. A new holiday has no
// notice of its own (head of the partner school, 2026-12-25), one that moves tells everyone like any other date.
func (s *Service) releaseDaysOff(ctx context.Context, tx pgx.Tx, p session.Principal, t *teller, y Year, all, list []Date) error {
	return s.calendar.ChangeCalendar(ctx, tx, p, t.now, func() error {
		for _, d := range list {
			at := slices.IndexFunc(all, func(o Date) bool { return d.Replaces != "" && o.ID == d.Replaces })
			if at < 0 {
				if err := room(ctx, tx, "school_holidays", y.ID, 1, MaxDaysOff); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO school_holidays (holiday_id, academic_year_id, name, first_day, last_day, kind_id, note, row_version)
					VALUES ($1::uuid, $2::uuid, $3, $4::date, $5::date, $6::uuid, $7, $8)`,
					d.ID, y.ID, d.Title, command.ISO(d.First), command.ISO(d.Last), d.KindID, d.Note, d.Version+1); err != nil {
					return err
				}
				// Only now the draft goes: its team stays while the date is one of both (school_date_gone, migration 0581).
				if _, err := tx.Exec(ctx, `DELETE FROM school_dates WHERE date_id = $1::uuid`, d.ID); err != nil {
					return err
				}
				continue
			}
			was := all[at]
			if _, err := tx.Exec(ctx, `
				INSERT INTO school_date_team (date_id, user_id, told) SELECT $2::uuid, user_id, told FROM school_date_team WHERE date_id = $1::uuid ON CONFLICT DO NOTHING`, d.ID, was.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM school_dates WHERE date_id = $1::uuid`, d.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE school_date_imports SET date_id = $2::uuid WHERE date_id = $1::uuid`, d.ID, was.ID); err != nil {
				return err
			}
			d.ID, d.Draft, d.Replaces, d.MovedFrom, d.MovedLast = was.ID, false, "", was.MovedFrom, was.MovedLast
			if y.Released && !(was.Last.Before(t.today) && d.Last.Before(t.today)) {
				d.MovedFrom, d.MovedLast = settings.MovedFrom(was.MovedFrom, was.MovedLast, was.First, was.Last, d.First, d.Last)
			}
			if err := updateDayOff(ctx, tx, d); err != nil {
				return err
			}
			if err := t.about(ctx, tx, &was, &d, false); err != nil {
				return err
			}
		}
		return nil
	})
}
