package dates

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The holidays of a calendar file, for example the one of the canton (REQ-CUST-COMM-023): they become drafts of days off. What the file said when it was
// read last stands in school_date_imports, so a holiday that says something else now was changed by the school and stays unless she chooses otherwise.

// fileState is how an entry of a file stands to the school year.
type fileState = corev1.HolidayFileState

const (
	fileNew       = corev1.HolidayFileState_HOLIDAY_FILE_STATE_NEW
	fileChanged   = corev1.HolidayFileState_HOLIDAY_FILE_STATE_CHANGED
	fileUnchanged = corev1.HolidayFileState_HOLIDAY_FILE_STATE_UNCHANGED
	fileOwn       = corev1.HolidayFileState_HOLIDAY_FILE_STATE_OWN
	fileRemoved   = corev1.HolidayFileState_HOLIDAY_FILE_STATE_REMOVED
)

// fileRow is an entry with what the school has of it; has is nil for nothing.
type fileRow struct {
	ical.FileDay
	state fileState
	has   *Date
}

func (r fileRow) version() int64 {
	if r.has == nil {
		return 0
	}
	return r.has.Version
}

// imported is what a file said about a date when it was read last.
type imported struct {
	Entry, DateID, Title string
	First, Last          time.Time
}

func readFile(file []byte) ([]ical.FileDay, int, error) {
	days, skipped, err := ical.ReadDays(file)
	if err != nil {
		return nil, 0, command.Invalid(err.Error())
	}
	return days, skipped, nil
}

// inYear returns the entries of the school year: a holiday belongs to the year in which it begins, the summer holidays to the one they follow. outside
// counts the others.
func inYear(list []Year, y Year, days []ical.FileDay) (in []ical.FileDay, outside int) {
	end := y.Last.Add(around)
	if to, ok := next(list, y); ok && to.First.Before(end) {
		end = to.First.AddDate(0, 0, -1)
	}
	for _, d := range days {
		if d.First.Before(y.First) || d.First.After(end) || d.Last.After(y.Last.Add(around)) {
			outside++
		} else {
			in = append(in, d)
		}
	}
	return in, outside
}

// compare says how each entry stands to the holidays of the year, drafts among them; a holiday that a draft changes stands there as the draft.
func compare(ctx context.Context, tx pgx.Tx, y Year, days []ical.FileDay) ([]fileRow, error) {
	all, err := read(ctx, tx, y.ID, "")
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT entry, date_id::text, title, first_day, last_day FROM school_date_imports WHERE academic_year_id = $1::uuid ORDER BY entry`, y.ID)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the last import: %w", err)
	}
	said, err := pgx.CollectRows(rows, pgx.RowToStructByPos[imported])
	if err != nil {
		return nil, fmt.Errorf("dates: reading the last import: %w", err)
	}
	has := slices.DeleteFunc(all, func(d Date) bool {
		return !d.DayOff || slices.ContainsFunc(all, func(o Date) bool { return o.Replaces == d.ID })
	})
	inFile := map[string]bool{}
	for _, d := range days {
		inFile[d.Key] = true
	}
	byEntry, byDate := map[string]imported{}, map[string]imported{}
	for _, x := range said {
		byEntry[x.Entry], byDate[x.DateID] = x, x
	}
	out := make([]fileRow, len(days))
	taken := map[string]bool{}
	for i, d := range days {
		out[i] = fileRow{FileDay: d, state: fileNew}
	}
	// The same entry first, then one that says the same, then one of the same days, then the only one of the same name: a file that names its entries
	// otherwise every time, and a holiday typed by hand, are found too.
	name := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	sameDays := func(r fileRow, d Date) bool { return r.First.Equal(d.First) && r.Last.Equal(d.Last) }
	for _, same := range []func(r fileRow, d Date) bool{
		func(r fileRow, d Date) bool { x, ok := byEntry[r.Key]; return ok && x.DateID == d.ID },
		func(r fileRow, d Date) bool { return name(r.Title, d.Title) && sameDays(r, d) },
		sameDays,
		func(r fileRow, d Date) bool {
			count := 0
			for _, o := range has {
				if name(o.Title, d.Title) {
					count++
				}
			}
			for _, o := range out {
				if name(o.Title, d.Title) {
					count++
				}
			}
			return count == 2 && name(r.Title, d.Title)
		},
	} {
		for i := range out {
			for j := range has {
				d := has[j]
				if out[i].has != nil || taken[d.ID] || !same(out[i], d) {
					continue
				}
				if x, ok := byDate[d.ID]; ok && x.Entry != out[i].Key && inFile[x.Entry] {
					continue // it belongs to another entry of this file
				}
				out[i].has, taken[d.ID] = &d, true
			}
		}
	}
	for i := range out {
		r := &out[i]
		if r.has != nil {
			x, was := byDate[r.has.ID]
			switch {
			case r.Title == r.has.Title && sameDays(*r, *r.has):
				r.state = fileUnchanged
			case was && x.Title == r.has.Title && x.First.Equal(r.has.First) && x.Last.Equal(r.has.Last):
				r.state = fileChanged
			default:
				r.state = fileOwn
			}
			continue
		}
		if _, was := byEntry[r.Key]; was || slices.ContainsFunc(said, func(x imported) bool {
			return !inFile[x.Entry] && !slices.ContainsFunc(has, func(d Date) bool { return d.ID == x.DateID }) && x.Title == r.Title && x.First.Equal(r.First) && x.Last.Equal(r.Last)
		}) {
			r.state = fileRemoved
		}
	}
	return out, nil
}

// PreviewHolidayFile compares a calendar file with the holidays of a school year.
func (s *Service) PreviewHolidayFile(ctx context.Context, req *corev1.PreviewHolidayFileRequest) (*corev1.PreviewHolidayFileResponse, error) {
	days, skipped, err := readFile(req.GetFile())
	if err != nil {
		return nil, err
	}
	out := &corev1.PreviewHolidayFileResponse{}
	return out, s.run.Read(ctx, "comparing a calendar file", func(tx pgx.Tx, now time.Time) error {
		rows, _, outside, err := ofFile(ctx, tx, req.GetYearId(), command.Today(now), days)
		if err != nil {
			return err
		}
		out.Outside, out.Skipped = int32(outside), int32(skipped)
		for _, r := range rows {
			e := &corev1.HolidayFileEntry{Key: r.Key, State: r.state, Title: r.Title, FirstDay: command.WireDay(r.First), LastDay: command.WireDay(r.Last), RowVersion: r.version()}
			if r.has != nil {
				e.CurrentTitle, e.CurrentFirstDay, e.CurrentLastDay = r.has.Title, command.WireDay(r.has.First), command.WireDay(r.has.Last)
			}
			out.Entries = append(out.Entries, e)
		}
		return nil
	})
}

func ofFile(ctx context.Context, tx pgx.Tx, yearID string, today time.Time, days []ical.FileDay) ([]fileRow, Year, int, error) {
	y, err := openYear(ctx, tx, yearID, today)
	if err != nil {
		return nil, y, 0, err
	}
	list, err := years(ctx, tx, authz.Office) // only the office comes here
	if err != nil {
		return nil, y, 0, err
	}
	in, outside := inYear(list, y, days)
	rows, err := compare(ctx, tx, y, in)
	return rows, y, outside, err
}

// ImportHolidayFile takes the chosen entries over as drafts. It is the office's: what holds is decided by the school admin with the release.
func (s *Service) ImportHolidayFile(ctx context.Context, req *corev1.ImportHolidayFileRequest) (*corev1.ImportHolidayFileResponse, error) {
	days, _, err := readFile(req.GetFile())
	if err != nil {
		return nil, err
	}
	if n := len(req.GetChoices()); n == 0 || n > MaxDates {
		return nil, command.Invalid("choices")
	}
	out := &corev1.ImportHolidayFileResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ImportHolidayFile", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		rows, y, _, err := ofFile(ctx, tx, req.GetYearId(), command.Today(now), days)
		if err != nil {
			return err
		}
		done := map[string]bool{}
		for _, c := range req.GetChoices() {
			i := slices.IndexFunc(rows, func(r fileRow) bool { return r.Key == c.GetKey() })
			if i < 0 || done[c.GetKey()] || rows[i].state != c.GetState() || rows[i].state == fileUnchanged || rows[i].version() != c.GetRowVersion() {
				return command.Stale()
			}
			done[c.GetKey()] = true
			if err := take(ctx, tx, y.ID, rows[i]); err != nil {
				return err
			}
			if rows[i].has == nil {
				out.Added++
			} else {
				out.Changed++
			}
		}
		var off int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM school_holidays WHERE academic_year_id = $1::uuid)
			     + (SELECT count(*) FROM school_dates d JOIN date_kinds k USING (kind_id) WHERE d.academic_year_id = $1::uuid AND k.day_off AND d.replaces IS NULL)`, y.ID).Scan(&off); err != nil {
			return err
		}
		if off > MaxDaysOff {
			return command.Refused("too_many")
		}
		if err := room(ctx, tx, "school_dates", y.ID, 0, MaxDates); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, "import", "", y.Name+" · "+strconv.Itoa(len(done))); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeOffice)
	})
}

// take writes one entry: a new draft, a draft it changes, or a draft that changes the holiday the school has.
func take(ctx context.Context, tx pgx.Tx, yearID string, r fileRow) error {
	var id string
	var err error
	first, last := command.ISO(r.First), command.ISO(r.Last)
	switch {
	case r.has != nil && r.has.Draft:
		id = r.has.ID
		_, err = tx.Exec(ctx, `UPDATE school_dates SET title = $2, first_day = $3::date, last_day = $4::date, together = true, row_version = row_version + 1 WHERE date_id = $1::uuid`, id, r.Title, first, last)
	case r.has != nil:
		err = tx.QueryRow(ctx, `
			INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, note, draft, together, replaces, replaces_version)
			VALUES ($1::uuid, $2::uuid, $3, $4::date, $5::date, $6, true, true, $7::uuid, $8) RETURNING date_id::text`,
			yearID, r.has.KindID, r.Title, first, last, r.has.Note, r.has.ID, r.has.Version).Scan(&id)
	default:
		err = tx.QueryRow(ctx, `
			INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, draft, together)
			VALUES ($1::uuid, day_off_kind($3::date, $4::date), $2, $3::date, $4::date, true, true) RETURNING date_id::text`, yearID, r.Title, first, last).Scan(&id)
	}
	if err != nil {
		return err
	}
	if r.has != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM school_date_imports WHERE date_id = $1::uuid`, r.has.ID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO school_date_imports (academic_year_id, entry, date_id, title, first_day, last_day) VALUES ($1::uuid, $2, $3::uuid, $4, $5::date, $6::date)
		ON CONFLICT (academic_year_id, entry) DO UPDATE SET date_id = EXCLUDED.date_id, title = EXCLUDED.title, first_day = EXCLUDED.first_day, last_day = EXCLUDED.last_day`,
		yearID, r.Key, id, r.Title, first, last)
	return err
}
