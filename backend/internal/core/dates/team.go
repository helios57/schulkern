package dates

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Who of the team is there on a date (*Vom Team dabei*, REQ-CUST-COMM-030; UJ-17.S183, S184, E165, E166): the office enters anybody of the staff, everybody of
// the staff herself. The whole staff reads it, a family nowhere: ListSchoolDates alone gives it out, and the events of a change go to the staff only.

// MaxTeam is how many people one change may name.
const MaxTeam = 200

// teamOfHolidays are the accounts of the team that are there on the holidays and days off of a year, by date.
func teamOfHolidays(ctx context.Context, tx pgx.Tx, yearID string) (map[string][]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.date_id::text, t.user_id::text FROM school_date_team t JOIN school_holidays h ON h.holiday_id = t.date_id WHERE h.academic_year_id = $1::uuid ORDER BY 1, 2`, yearID)
	if err != nil {
		return nil, fmt.Errorf("dates: reading who is there: %w", err)
	}
	out := map[string][]string{}
	var date, user string
	if _, err := pgx.ForEachRow(rows, []any{&date, &user}, func() error { out[date] = append(out[date], user); return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading who is there: %w", err)
	}
	return out, nil
}

// staffToday are the members of today's staff by name, each with where she works. Whoever has left is not among them, so she is there on no date any more.
func staffToday(ctx context.Context, tx pgx.Tx, now time.Time) ([]*corev1.DateStaff, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, `+placesOf("staff_places", "NULL", "p.user_id = u.user_id")+`
		FROM users u WHERE u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, $1) & $2 <> 0
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, now, int32(authz.StaffRoles))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the staff: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.DateStaff, error) {
		x, places := &corev1.DateStaff{}, []string{}
		err := r.Scan(&x.UserId, &x.Name, &places)
		x.Places = placesProto(parsePlaces(places))
		return x, err
	})
}

// userIDs reads the people of a request, each once.
func userIDs(list []string) (out []string, err error) {
	for _, id := range list {
		if !command.IsUUID(id) {
			return nil, command.Missing("person")
		}
		if id = strings.ToLower(id); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// ChangeDateTeam enters members of the team on a date or takes them off.
func (s *Service) ChangeDateTeam(ctx context.Context, req *corev1.ChangeDateTeamRequest) (*corev1.ChangeDateTeamResponse, error) {
	add, err := userIDs(req.GetAddUserIds())
	if err != nil {
		return nil, err
	}
	remove, err := userIDs(req.GetRemoveUserIds())
	if err != nil {
		return nil, err
	}
	if n := len(add) + len(remove); n == 0 || n > MaxTeam || slices.ContainsFunc(add, func(id string) bool { return slices.Contains(remove, id) }) {
		return nil, command.Invalid("user_ids")
	}
	out := &corev1.ChangeDateTeamResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ChangeDateTeam", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		p = p.InView(req.GetView())
		if !p.Roles.Staff() {
			return command.Denied("others")
		}
		other := func(id string) bool { return id != p.UserID }
		if p.Roles&authz.Office == 0 && (slices.ContainsFunc(add, other) || slices.ContainsFunc(remove, other)) {
			return command.Denied("others")
		}
		d, y, err := find(ctx, tx, p, req.GetDateId(), now)
		if err != nil {
			return notThere(err)
		}
		if seen, _, err := visible(ctx, tx, p, command.Today(now), y.ID, []Date{d}); err != nil {
			return err
		} else if len(seen) == 0 {
			return command.Missing("date")
		}
		// Whoever left while the form was open is left out, and the page says who; the others are entered.
		staff, err := collect(ctx, tx, `SELECT user_id::text FROM users WHERE user_id = ANY($1::uuid[]) AND status <> 'LOCKED' AND roles_at(user_id, roles, $2) & $3 <> 0`,
			append([]string{}, add...), now, int32(authz.StaffRoles))
		if err != nil {
			return err
		}
		for _, id := range add {
			if !slices.Contains(staff, id) {
				out.LeftOutUserIds = append(out.LeftOutUserIds, id)
			}
		}
		fresh, err := collect(ctx, tx, `INSERT INTO school_date_team (date_id, user_id, told) SELECT $1::uuid, x, x = $3::uuid FROM unnest($2::uuid[]) x ON CONFLICT DO NOTHING RETURNING user_id::text`,
			d.ID, append([]string{}, staff...), p.UserID)
		if err != nil {
			return err
		}
		heard := []string{} // who is taken off, is of the staff today and knew that she was entered
		gone, err := collect(ctx, tx, `DELETE FROM school_date_team WHERE date_id = $1::uuid AND user_id = ANY($2::uuid[]) RETURNING user_id::text ||
			CASE WHEN told AND EXISTS (SELECT 1 FROM users u WHERE u.user_id = school_date_team.user_id AND u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, $3) & $4 <> 0) THEN '+' ELSE '' END`,
			d.ID, append([]string{}, remove...), now, int32(authz.StaffRoles))
		if err != nil {
			return err
		}
		for i, id := range gone {
			var knew bool
			if gone[i], knew = strings.CutSuffix(id, "+"); knew && gone[i] != p.UserID {
				heard = append(heard, gone[i])
			}
		}
		if len(fresh)+len(gone) == 0 {
			return nil
		}
		t := newTeller(p.UserID, now)
		if !d.Last.Before(t.today) {
			if err := t.add(ctx, tx, KindTakenOff, notify.Params{Subject: d.Title, Before: encode(d)}, heard); err != nil {
				return err
			}
			admins, err := yearparts.Admins(ctx, tx, now)
			if err != nil {
				return err
			}
			if slices.Contains(fresh, p.UserID) {
				err = t.add(ctx, tx, KindSelfIn, notify.Params{Subject: d.Title, After: encode(d)}, admins)
			} else if slices.Contains(gone, p.UserID) {
				err = t.add(ctx, tx, KindSelfOut, notify.Params{Subject: d.Title, After: encode(d)}, admins)
			}
			if err != nil {
				return err
			}
		}
		if err := t.team(ctx, tx, y.ID); err != nil {
			return err
		}
		if err := t.batch.Close(ctx, tx); err != nil {
			return err
		}
		out.Told = t.told
		return yearparts.ToStaff(ctx, tx, now, EventType)
	})
}

// notThere hides from somebody who may not know of a year that a date of it exists.
func notThere(err error) error {
	if err != nil && err.Error() == command.Missing("year").Error() {
		return command.Missing("date")
	}
	return err
}

func collect(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// team tells whoever somebody else entered on a date of the year and has not heard of it, once she may see that date: at once, with the release of the draft,
// or when she has the dates of the year in preparation. Of a date that is over nobody hears.
func (t *teller) team(ctx context.Context, tx pgx.Tx, yearID string) error {
	var released bool
	if err := tx.QueryRow(ctx, `SELECT year_released($1::uuid)`, yearID).Scan(&released); err != nil {
		return err
	}
	waiting := []string{}
	// Whoever is not of the staff any more hears of nothing: of a released year the staff of today read the dates, of another one the office and who has them.
	has, roles := map[string]bool{}, authz.StaffRoles
	if !released {
		roles = authz.Office
		list, err := yearparts.Readers(ctx, tx, t.now, yearID, yearparts.Dates)
		if err != nil {
			return err
		}
		for _, r := range list {
			has[r.UserID] = true
		}
	}
	all, err := collect(ctx, tx, `SELECT user_id::text FROM users WHERE status <> 'LOCKED' AND roles_at(user_id, roles, $1) & $2 <> 0`, t.now, int32(roles))
	if err != nil {
		return err
	}
	for _, id := range all {
		has[id] = true
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT date_id::text FROM school_date_team WHERE NOT told`)
	if err != nil {
		return err
	}
	if waiting, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(waiting) == 0 {
		return err
	}
	list, err := read(ctx, tx, yearID, "")
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Draft || !slices.Contains(waiting, d.ID) {
			continue
		}
		who, err := collect(ctx, tx, `UPDATE school_date_team SET told = true WHERE date_id = $1::uuid AND NOT told AND user_id = ANY($2::uuid[]) RETURNING user_id::text`,
			d.ID, slices.DeleteFunc(slices.Clone(d.Team), func(id string) bool { return !has[id] }))
		if err != nil {
			return err
		}
		if d.Last.Before(t.today) {
			continue
		}
		if err := t.add(ctx, tx, KindEntered, notify.Params{Subject: d.Title, After: encode(d)}, who); err != nil {
			return err
		}
	}
	return nil
}

// tellTeam is teller.team with a batch of its own; it returns how many people got a notice.
func tellTeam(ctx context.Context, tx pgx.Tx, actor string, now time.Time, yearID string) (int32, error) {
	t := newTeller(actor, now)
	if err := t.team(ctx, tx, yearID); err != nil {
		return 0, err
	}
	return t.told, t.batch.Close(ctx, tx)
}

// tellGone tells who was entered on a date of a year in preparation that is removed before the team was told of it: no collected notice names it.
func tellGone(ctx context.Context, tx pgx.Tx, actor string, now time.Time, y Year, d Date) error {
	if y.Released || d.Draft {
		return nil
	}
	who, err := collect(ctx, tx, `
		SELECT user_id::text FROM school_date_team JOIN users u USING (user_id) WHERE date_id = $1::uuid AND told AND NOT EXISTS (SELECT 1 FROM year_part_told WHERE entry_id = $1::uuid)
			AND u.status <> 'LOCKED' AND roles_at(user_id, u.roles, $2) & $3 <> 0`, d.ID, now, int32(authz.StaffRoles))
	if err != nil {
		return err
	}
	t := newTeller(actor, now)
	if err := t.add(ctx, tx, KindTakenOff, notify.Params{Subject: d.Title, Before: encode(d)}, who); err != nil {
		return err
	}
	return t.batch.Close(ctx, tx)
}
