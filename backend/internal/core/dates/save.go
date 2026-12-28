package dates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The limits of a date. A day off has the ones of a holiday of the settings.
const (
	MaxTitle   = 100
	MaxPlace   = 100
	MaxNote    = 500
	MaxPlaces  = 200
	MaxDates   = 500
	MaxDaysOff = 100
	// around is how far before the first and after the last school day a date of the year may lie: the summer holidays end in the middle of August.
	around = 92 * 24 * time.Hour
)

// change runs a command of the school admin. The row of the settings is locked first, as a save of the settings does: two changes of the dates run one after
// the other, and a site, a level or a kind stays as it was read.
func (s *Service) change(ctx context.Context, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time, p session.Principal) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
			return err
		}
		return do(tx, now, p)
	})
}

// openYear is a school year whose dates may change.
func openYear(ctx context.Context, tx pgx.Tx, p session.Principal, id string, now time.Time) (Year, error) {
	if id == "" {
		return Year{}, command.Invalid("year_id")
	}
	list, err := years(ctx, tx, p, now)
	if err != nil {
		return Year{}, err
	}
	y, err := yearOf(list, id, command.Today(now))
	if err == nil && y.over(command.Today(now)) {
		err = command.Refused("year_over")
	}
	return y, err
}

// find returns a stored date and its school year.
func find(ctx context.Context, tx pgx.Tx, p session.Principal, id string, now time.Time) (Date, Year, error) {
	if !command.IsUUID(id) {
		return Date{}, Year{}, command.Missing("date")
	}
	var yearID string
	err := tx.QueryRow(ctx, `
		SELECT academic_year_id::text FROM school_dates WHERE date_id = $1::uuid UNION ALL SELECT academic_year_id::text FROM school_holidays WHERE holiday_id = $1::uuid`, id).Scan(&yearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Date{}, Year{}, command.Missing("date")
	}
	if err != nil {
		return Date{}, Year{}, err
	}
	y, err := openYear(ctx, tx, p, yearID, now)
	if err != nil {
		return Date{}, Year{}, err
	}
	list, err := read(ctx, tx, yearID, strings.ToLower(id))
	if err != nil {
		return Date{}, Year{}, err
	}
	return list[0], y, nil
}

// readPlaces checks the sites and levels of a request; the same one twice counts once.
func readPlaces(list []*corev1.SchoolPlace) ([]Place, error) {
	if len(list) > MaxPlaces {
		return nil, command.Invalid("places")
	}
	var out []Place
	for _, x := range list {
		p := Place{Site: strings.ToLower(x.GetSiteId()), Level: strings.ToLower(x.GetLevelId())}
		if p == (Place{}) || p.Site != "" && !command.IsUUID(p.Site) || p.Level != "" && !command.IsUUID(p.Level) {
			return nil, command.Invalid("places")
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return sorted(out), nil
}

// sorted puts places into one order, so that two lists compare.
func sorted(list []Place) []Place {
	slices.SortFunc(list, func(a, b Place) int { return strings.Compare(a.Site+"/"+a.Level, b.Site+"/"+b.Level) })
	return list
}

// known refuses a place whose site or level is gone since the page was opened.
func known(ctx context.Context, tx pgx.Tx, list []Place) error {
	sites, levels := []string{}, []string{}
	for _, p := range list {
		if p.Site != "" && !slices.Contains(sites, p.Site) {
			sites = append(sites, p.Site)
		}
		if p.Level != "" && !slices.Contains(levels, p.Level) {
			levels = append(levels, p.Level)
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM sites WHERE site_id = ANY($1::uuid[])) + (SELECT count(*) FROM school_levels WHERE level_id = ANY($2::uuid[]))`,
		sites, levels).Scan(&n); err != nil {
		return err
	}
	if n != len(sites)+len(levels) {
		return command.Stale()
	}
	return nil
}

// check reads a date of a request.
func check(in *corev1.SchoolDate) (d Date, err error) {
	d = Date{ID: in.GetId(), KindID: in.GetKindId(), TeamOnly: in.GetTeamOnly(), Draft: in.GetDraft(), Version: in.GetRowVersion()}
	if !command.IsUUID(d.KindID) {
		return d, command.Invalid("kind_id")
	}
	if d.Title, err = command.Name("title", in.GetTitle(), MaxTitle); err != nil {
		return d, err
	}
	if d.Place, err = command.Text("place", in.GetPlace(), MaxPlace); err != nil {
		return d, err
	}
	if d.Note, err = command.Text("note", in.GetNote(), MaxNote); err != nil {
		return d, err
	}
	var ok bool
	if d.First, ok = command.Day(in.GetFirstDay()); !ok {
		return d, command.Invalid("first_day")
	}
	if d.Last = d.First; in.GetLastDay() != nil {
		if d.Last, ok = command.Day(in.GetLastDay()); !ok || d.Last.Before(d.First) {
			return d, command.Invalid("last_day")
		}
	}
	if d.Start, err = command.Clock("starts_at", in.GetStartsAt()); err != nil {
		return d, err
	}
	if d.End, err = command.Clock("ends_at", in.GetEndsAt()); err != nil {
		return d, err
	}
	if d.End != "" && (d.Start == "" || d.First.Equal(d.Last) && d.End <= d.Start) {
		return d, command.Invalid("ends_at")
	}
	d.Places, err = readPlaces(in.GetPlaces())
	return d, err
}

// allowed refuses a change of a stored date (nil for a new one) that the rules of the year or of the kind do not take.
func allowed(old *Date, d Date, k *corev1.DateKind, y Year) error {
	switch {
	case old != nil && old.Version != d.Version:
		return command.Stale()
	case old != nil && old.DayOff != d.DayOff, k.GetRetired() && (old == nil || old.KindID != d.KindID):
		return command.Invalid("kind_id")
	case old != nil && !old.Draft && d.Draft && !d.DayOff:
		return command.Refused("released")
	case old != nil && old.Meeting && (d.Start == "" || !d.First.Equal(d.Last)): // a meeting stays one: on one day, at a time, for the team alone
		return command.Invalid("starts_at")
	case d.First.Before(y.First.Add(-around)) || d.First.After(y.Last.Add(around)):
		return command.Invalid("first_day")
	case d.Last.After(y.Last.Add(around)):
		return command.Invalid("last_day")
	}
	return nil
}

// SaveSchoolDate adds or changes a date.
func (s *Service) SaveSchoolDate(ctx context.Context, req *corev1.SaveSchoolDateRequest) (*corev1.SaveSchoolDateResponse, error) {
	typed, err := check(req.GetDate())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveSchoolDateResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveSchoolDate", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		d, today := typed, command.Today(now)
		var old, stored *Date // what it was, for the notices and as it is stored
		var y Year
		var err error
		if d.ID == "" {
			y, err = openYear(ctx, tx, p, req.GetYearId(), now)
		} else {
			var was Date
			was, y, err = find(ctx, tx, p, d.ID, now)
			old, stored = &was, &was
		}
		if err != nil {
			return err
		}
		k, err := kind(ctx, tx, d.KindID)
		if err != nil {
			return err
		}
		d.YearID, d.DayOff = y.ID, k.GetDayOff()
		if err := allowed(old, d, k, y); err != nil {
			return err
		}
		fresh, release, common, err := telling(ctx, tx, y, today)
		if err != nil {
			return err
		}
		news := fresh
		if old != nil {
			d.Team, d.Meeting = old.Team, old.Meeting
			d.Replaces, d.MovedFrom, d.MovedLast = old.Replaces, old.MovedFrom, old.MovedLast
			if d.DayOff && old.Draft { // its release makes it a holiday (ReleaseSchoolDates)
				d.Draft = true
			}
			if old.Draft {
				news = release && (common || !old.Together)
			}
			if req.GetCorrection() {
				old = corrected(*old, &d)
			} else if y.Released && !old.Draft && !(old.Last.Before(today) && d.Last.Before(today)) {
				d.MovedFrom, d.MovedLast = settings.MovedFrom(old.MovedFrom, old.MovedLast, old.First, old.Last, d.First, d.Last)
			}
		}
		if d.Meeting {
			d.TeamOnly, d.Places = true, nil
		}
		if d.DayOff { // it is the calendar's, which knows a name, the days and a note, and holds for the whole school
			d.Start, d.End, d.Place, d.Places, d.TeamOnly, d.Draft = "", "", "", nil, false, d.Draft && old != nil && old.Draft
		}
		if d.DayOff && !d.Draft {
			err = s.saveDayOff(ctx, tx, p, now, &d)
		} else {
			err = saveDate(ctx, tx, p, now, stored, &d)
		}
		if err != nil {
			return err
		}
		out.Id = d.ID
		if out.Told, err = tell(ctx, tx, p.UserID, now, old, &d, news); err != nil {
			return err
		}
		if told, err := tellTeam(ctx, tx, p.UserID, now, y.ID); err != nil {
			return err
		} else {
			out.Told += told
		}
		return announce(ctx, tx, now, y)
	})
}

// corrected is what a date was when its day, time and place were typed wrong: it never was on other ones, so nobody hears of them.
func corrected(old Date, d *Date) *Date {
	old.First, old.Last, old.Start, old.End, old.Place = d.First, d.Last, d.Start, d.End, d.Place
	if d.MovedFrom.Equal(d.First) && d.MovedLast.Equal(d.Last) {
		d.MovedFrom, d.MovedLast = time.Time{}, time.Time{}
	}
	return &old
}

// room refuses one more row than a school year may have; the meetings have a limit of their own (maxMeetings).
func room(ctx context.Context, tx pgx.Tx, table, yearID string, more, limit int) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE academic_year_id = $1::uuid`+map[string]string{"school_dates": ` AND NOT meeting`}[table], yearID).Scan(&n); err != nil {
		return err
	}
	if n+more > limit {
		return command.Refused("too_many")
	}
	return nil
}

// Insert stores a new date (not a day off) with its places and gives it its ID.
func Insert(ctx context.Context, tx pgx.Tx, d *Date) error {
	if err := tx.QueryRow(ctx, `
		INSERT INTO school_dates (kind_id, title, first_day, last_day, starts_at, ends_at, place, note, team_only, draft, academic_year_id, meeting)
		VALUES ($1::uuid, $2, $3::date, $4::date, NULLIF($5, '')::time, NULLIF($6, '')::time, $7, $8, $9, $10, $11::uuid, $12) RETURNING date_id::text`,
		d.KindID, d.Title, command.ISO(d.First), command.ISO(d.Last), d.Start, d.End, d.Place, d.Note, d.TeamOnly, d.Draft, d.YearID, d.Meeting).Scan(&d.ID); err != nil {
		return err
	}
	return writePlaces(ctx, tx, `INSERT INTO school_date_places (date_id, site_id, level_id)`, d.ID, d.Places)
}

func saveDate(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, old, d *Date) error {
	if err := known(ctx, tx, d.Places); err != nil {
		return err
	}
	if old == nil {
		if err := room(ctx, tx, "school_dates", d.YearID, 1, MaxDates); err != nil {
			return err
		}
		if err := Insert(ctx, tx, d); err != nil {
			return err
		}
		return audited(ctx, tx, now, p, "date", "", describe(*d))
	}
	if _, err := tx.Exec(ctx, `
		UPDATE school_dates SET kind_id = $1::uuid, title = $2, first_day = $3::date, last_day = $4::date, starts_at = NULLIF($5, '')::time, ends_at = NULLIF($6, '')::time,
		       place = $7, note = $8, team_only = $9, draft = $10, moved_from = $12::date, moved_from_last = $13::date, row_version = row_version + 1 WHERE date_id = $11::uuid`,
		d.KindID, d.Title, command.ISO(d.First), command.ISO(d.Last), d.Start, d.End, d.Place, d.Note, d.TeamOnly, d.Draft, d.ID, settings.Day(d.MovedFrom), settings.Day(d.MovedLast)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM school_date_places WHERE date_id = $1::uuid`, d.ID); err != nil {
		return err
	}
	if err := writePlaces(ctx, tx, `INSERT INTO school_date_places (date_id, site_id, level_id)`, d.ID, d.Places); err != nil {
		return err
	}
	return audited(ctx, tx, now, p, "date", describe(*old), describe(*d))
}

// writePlaces stores the sites and levels of a date or of a member of the staff.
func writePlaces(ctx context.Context, tx pgx.Tx, insert, id string, list []Place) error {
	sites, levels := []string{}, []string{}
	for _, p := range list {
		sites, levels = append(sites, p.Site), append(levels, p.Level)
	}
	_, err := tx.Exec(ctx, insert+` SELECT $1::uuid, NULLIF(site, '')::uuid, NULLIF(level, '')::uuid FROM unnest($2::text[], $3::text[]) AS p (site, level)`, id, sites, levels)
	return err
}

// saveDayOff writes a holiday or day off into the school's calendar: the settings audit it and tell their open pages.
func (s *Service) saveDayOff(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, d *Date) error {
	return s.calendar.ChangeCalendar(ctx, tx, p, now, func() error {
		if d.ID == "" {
			if err := room(ctx, tx, "school_holidays", d.YearID, 1, MaxDaysOff); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `
				INSERT INTO school_holidays (academic_year_id, name, first_day, last_day, kind_id, note) VALUES ($1::uuid, $2, $3::date, $4::date, $5::uuid, $6) RETURNING holiday_id::text`,
				d.YearID, d.Title, command.ISO(d.First), command.ISO(d.Last), d.KindID, d.Note).Scan(&d.ID)
		}
		return updateDayOff(ctx, tx, *d)
	})
}

func updateDayOff(ctx context.Context, tx pgx.Tx, d Date) error {
	_, err := tx.Exec(ctx, `
		UPDATE school_holidays SET name = $2, first_day = $3::date, last_day = $4::date, kind_id = $5::uuid, note = $6, moved_from = $7::date, moved_from_last = $8::date,
		       row_version = row_version + 1 WHERE holiday_id = $1::uuid`,
		d.ID, d.Title, command.ISO(d.First), command.ISO(d.Last), d.KindID, d.Note, settings.Day(d.MovedFrom), settings.Day(d.MovedLast))
	return err
}

// RemoveSchoolDate removes a date.
func (s *Service) RemoveSchoolDate(ctx context.Context, req *corev1.RemoveSchoolDateRequest) (*corev1.RemoveSchoolDateResponse, error) {
	out := &corev1.RemoveSchoolDateResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "RemoveSchoolDate", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		d, y, err := find(ctx, tx, p, req.GetId(), now)
		if err != nil {
			return err
		}
		if d.Version != req.GetRowVersion() {
			return command.Stale()
		}
		if err := tellGone(ctx, tx, p.UserID, now, y, d); err != nil {
			return err
		}
		if d.DayOff && !d.Draft {
			err = s.calendar.ChangeCalendar(ctx, tx, p, now, func() error {
				_, err := tx.Exec(ctx, `DELETE FROM school_holidays WHERE holiday_id = $1::uuid`, d.ID)
				return err
			})
		} else if _, err = tx.Exec(ctx, `DELETE FROM school_dates WHERE date_id = $1::uuid`, d.ID); err == nil {
			err = audited(ctx, tx, now, p, "date", describe(d), "")
		}
		if err != nil {
			return err
		}
		if out.Told, err = tell(ctx, tx, p.UserID, now, &d, nil, false); err != nil {
			return err
		}
		return announce(ctx, tx, now, y)
	})
}

// describe is a date in one line for the audit trail.
func describe(d Date) string { return d.Title + " · " + when(d) }

// DaysOffChanged tells everyone about the holidays and days off that a save of the settings added, moved or took away: the same as when they change on the page
// of the dates (settingsrpc.Service.OnDaysOffChanged).
func (s *Service) DaysOffChanged(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, yearID string, before, after []settings.DayOff) error {
	if slices.Equal(before, after) {
		return nil
	}
	y, err := openYear(ctx, tx, p, yearID, now)
	if err != nil {
		return err
	}
	fresh, _, _, err := telling(ctx, tx, y, command.Today(now))
	if err != nil {
		return err
	}
	t := newTeller(p.UserID, now)
	for _, o := range before {
		was := ofDayOff(yearID, o)
		var is *Date
		if i := slices.IndexFunc(after, func(a settings.DayOff) bool { return a.ID == o.ID }); i >= 0 {
			d := ofDayOff(yearID, after[i])
			is = &d
		}
		if err := t.about(ctx, tx, &was, is, fresh); err != nil {
			return err
		}
	}
	for _, a := range after {
		if is := ofDayOff(yearID, a); !slices.ContainsFunc(before, func(o settings.DayOff) bool { return o.ID == a.ID }) {
			if err := t.about(ctx, tx, nil, &is, fresh); err != nil {
				return err
			}
		}
	}
	if err := t.batch.Close(ctx, tx); err != nil {
		return err
	}
	return announce(ctx, tx, now, y)
}
