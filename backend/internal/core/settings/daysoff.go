package settings

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DayOff is a holiday or a day off as the page of the dates shows it (REQ-CUST-COMM-020). It is the row of school_holidays that Holiday is of: the
// meals, the duty, the coaching and the calendars read it there, so there is one source.
type DayOff struct {
	ID, KindID, Name, Note string
	First, Last            time.Time
	Version                int64
}

// ReadDaysOff returns the holidays and days off of a school year by date. The kind is the one the school admin chose, else the one of day_off_kind.
func ReadDaysOff(ctx context.Context, db Querier, yearID string) ([]DayOff, error) {
	rows, err := db.Query(ctx, `
		SELECT holiday_id::text, coalesce(coalesce(kind_id, day_off_kind(first_day, last_day))::text, ''), name, note, first_day, last_day, row_version
		FROM school_holidays WHERE academic_year_id = $1::uuid ORDER BY first_day, last_day, name, holiday_id`, yearID)
	if err != nil {
		return nil, fmt.Errorf("settings: reading the days off: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DayOff])
	if err != nil {
		return nil, fmt.Errorf("settings: reading the days off: %w", err)
	}
	return out, nil
}

// saveHolidays writes the whole list of a school year. A holiday of the list that the school has already, moved or renamed, keeps its row and with it
// its kind and its note: the same one first, then one of the same name, then one of the same days.
func saveHolidays(ctx context.Context, tx Querier, yearID string, list []Holiday) error {
	old, err := ReadDaysOff(ctx, tx, yearID)
	if err != nil {
		return err
	}
	row := make([]*DayOff, len(list))
	taken := map[string]bool{}
	for _, same := range []func(h Holiday, o DayOff) bool{
		func(h Holiday, o DayOff) bool {
			return h.Name == o.Name && h.First.Equal(o.First) && h.Last.Equal(o.Last)
		},
		func(h Holiday, o DayOff) bool { return h.Name == o.Name },
		func(h Holiday, o DayOff) bool { return h.First.Equal(o.First) && h.Last.Equal(o.Last) },
	} {
		for i, h := range list {
			for j := range old {
				if row[i] == nil && !taken[old[j].ID] && same(h, old[j]) {
					row[i], taken[old[j].ID] = &old[j], true
				}
			}
		}
	}
	gone := []string{}
	for _, o := range old {
		if !taken[o.ID] {
			gone = append(gone, o.ID)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM school_holidays WHERE holiday_id = ANY($1::uuid[])`, gone); err != nil {
		return fmt.Errorf("settings: writing the holidays: %w", err)
	}
	for i, h := range list {
		o := row[i]
		switch {
		case o == nil:
			_, err = tx.Exec(ctx, `INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) VALUES ($1::uuid, $2, $3::date, $4::date)`,
				yearID, h.Name, h.First.Format(time.DateOnly), h.Last.Format(time.DateOnly))
		case o.Name != h.Name || !o.First.Equal(h.First) || !o.Last.Equal(h.Last):
			_, err = tx.Exec(ctx, `UPDATE school_holidays SET name = $2, first_day = $3::date, last_day = $4::date, row_version = row_version + 1 WHERE holiday_id = $1::uuid`,
				o.ID, h.Name, h.First.Format(time.DateOnly), h.Last.Format(time.DateOnly))
		}
		if err != nil {
			return fmt.Errorf("settings: writing the holidays: %w", err)
		}
	}
	return nil
}
