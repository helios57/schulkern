package dates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
)

// The dates of the view *Team* of the day sheet (REQ-CUST-GOV-103, UJ-17.S248, E247): it shows the dates for the team alone at whoever is entered on them, and
// a meeting that somebody enters there is such a date, which only those who take part have under *Termine* and in their calendars.

// maxMeetings is how many meetings a school year may have.
const maxMeetings = 2000

// TeamOn are the released dates for the team alone that have a time on the day, by time. They are for the staff alone; what the view shows of them it shows at
// their Team.
func TeamOn(ctx context.Context, db command.Querier, day time.Time) ([]Date, error) {
	rows, err := db.Query(ctx, `SELECT `+dateColumns+` FROM school_dates d WHERE $1::date BETWEEN d.first_day AND d.last_day AND d.team_only AND d.starts_at IS NOT NULL
		AND NOT d.draft AND year_released(d.academic_year_id) ORDER BY d.starts_at, d.title, d.date_id`, command.ISO(day))
	if err != nil {
		return nil, fmt.Errorf("dates: reading who of the team is there on a day: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanDate)
	if err != nil {
		return nil, fmt.Errorf("dates: reading who of the team is there on a day: %w", err)
	}
	return out, nil
}

// Meeting reads a meeting for a change, NOT_FOUND "meeting" for none. The dates of the school change one after the other, so this waits for its turn first.
func Meeting(ctx context.Context, tx pgx.Tx, id string) (d Date, err error) {
	if id = command.Canonical(id); id == "" {
		return d, command.Missing("meeting")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
		return d, err
	}
	rows, err := tx.Query(ctx, `SELECT `+dateColumns+` FROM school_dates d WHERE d.date_id = $1::uuid AND d.meeting`, id)
	if err != nil {
		return d, err
	}
	if d, err = pgx.CollectExactlyOneRow(rows, scanDate); errors.Is(err, pgx.ErrNoRows) {
		err = command.Missing("meeting")
	}
	return d, err
}

// SaveMeeting stores a meeting and tells whoever comes in, goes out or has it at another time now, except who made the change. old is it as Meeting read it, nil
// for a new one; of d it takes the title, the day, the times and the team. Whoever asks has checked that she may. INVALID_ARGUMENT "date" for a day in no
// released school year.
func SaveMeeting(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, old, d *Date) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
		return err
	}
	years, err := schoolyear.All(ctx, tx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(years, func(y schoolyear.Known) bool { return y.Released && !d.First.Before(y.First) && !d.First.After(y.Last) })
	if i < 0 {
		return command.Invalid("date")
	}
	d.YearID, d.Last, d.TeamOnly, d.Meeting = years[i].ID, d.First, true, true
	before := ""
	if old == nil {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM school_dates WHERE academic_year_id = $1::uuid AND meeting`, d.YearID).Scan(&n); err != nil {
			return err
		}
		if n >= maxMeetings {
			return command.Refused("too_many")
		}
		// The last kind that is no day off, which every school has beside its holidays; a school without one shows none.
		err := tx.QueryRow(ctx, `SELECT kind_id::text FROM date_kinds WHERE NOT day_off ORDER BY retired, position DESC, kind_id LIMIT 1`).Scan(&d.KindID)
		if errors.Is(err, pgx.ErrNoRows) {
			return command.Refused("no_kind")
		}
		if err != nil {
			return err
		}
		if err := Insert(ctx, tx, d); err != nil {
			return err
		}
		d.Version, old = 1, &Date{}
	} else {
		before = describe(*old)
		d.ID, d.Place = old.ID, old.Place
		if err := tx.QueryRow(ctx, `UPDATE school_dates SET academic_year_id = $2::uuid, title = $3, first_day = $4::date, last_day = $4::date, starts_at = $5::text::time, ends_at = nullif($6, '')::time,
			row_version = row_version + 1 WHERE date_id = $1::uuid RETURNING row_version`, d.ID, d.YearID, d.Title, command.ISO(d.First), d.Start, d.End).Scan(&d.Version); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM school_date_team WHERE date_id = $1::uuid AND user_id <> ALL($2::uuid[])`, d.ID, d.Team); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO school_date_team (date_id, user_id, told) SELECT $1::uuid, x, true FROM unnest($2::uuid[]) x ON CONFLICT DO NOTHING`, d.ID, d.Team); err != nil {
		return err
	}
	t := newTeller(p.UserID, now)
	minus := func(a, b []string) []string {
		return slices.DeleteFunc(slices.Clone(a), func(id string) bool { return id == p.UserID || slices.Contains(b, id) })
	}
	if err := t.add(ctx, tx, KindEntered, notify.Params{Subject: d.Title, After: encode(*d)}, minus(d.Team, old.Team)); err != nil {
		return err
	}
	if old.ID != "" {
		was := encode(*old)
		if err := t.add(ctx, tx, KindTakenOff, notify.Params{Subject: old.Title, Before: was}, minus(old.Team, d.Team)); err != nil {
			return err
		}
		if stay := minus(d.Team, minus(d.Team, old.Team)); was != encode(*d) {
			if err := t.add(ctx, tx, KindMoved, notify.Params{Subject: d.Title, Before: was, After: encode(*d)}, stay); err != nil {
				return err
			}
		}
	}
	return t.meeting(ctx, tx, p, before, describe(*d))
}

// RemoveMeeting removes a meeting as Meeting read it and tells the others that it is cancelled.
func RemoveMeeting(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, d Date) error {
	if _, err := tx.Exec(ctx, `DELETE FROM school_dates WHERE date_id = $1::uuid`, d.ID); err != nil {
		return err
	}
	t := newTeller(p.UserID, now)
	others := slices.DeleteFunc(slices.Clone(d.Team), func(id string) bool { return id == p.UserID })
	if err := t.add(ctx, tx, KindCancelled, notify.Params{Subject: d.Title, Before: encode(d)}, others); err != nil {
		return err
	}
	return t.meeting(ctx, tx, p, describe(d), "")
}

// meeting ends a change of a meeting: the notices, the audit trail and the open pages of the staff.
func (t *teller) meeting(ctx context.Context, tx pgx.Tx, p session.Principal, before, after string) error {
	if err := t.batch.Close(ctx, tx); err != nil {
		return err
	}
	if err := audited(ctx, tx, t.now, p, "date", before, after); err != nil {
		return err
	}
	return yearparts.ToStaff(ctx, tx, t.now, EventType)
}
