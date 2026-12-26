// Package dates serves schulkern.core.v1.SchoolDatesService: the dates of the school year (REQ-CUST-COMM-020 to -024; UJ-17.S142 to S148, S152 to S155, E142 to E144, E146 to E148). The
// school admin keeps the kinds and the dates, each with the sites and levels it holds for (*Wo*) and for the team and the parents or the team alone (*Für
// wen*); she copies them into the next school year as drafts and releases them. The office sees every date, a member of the staff those of the places where
// she works, a family those of its children. A date that moves or is cancelled tells everyone it was for, a new one everyone it is for. The office reads
// the holidays from a calendar file as drafts, prints the letter with the dates and notes which family has received it.
//
// It is core (ADR-24): the calendar is core's, and a holiday or day off entered here is the row of school_holidays that the meals, the duty and the
// coaching read, so there is one source for them. A draft of a day off is none yet: it is a row of school_dates, and its release moves it over.
package dates

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change.
var EventType = string((&corev1.SchoolDatesChanged{}).ProtoReflect().Descriptor().FullName())

// Calendar changes the holidays of the school's calendar as a save of the settings does (settingsrpc.Service).
type Calendar interface {
	ChangeCalendar(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, apply func() error) error
}

// Service implements SchoolDatesService.
type Service struct {
	corev1.UnimplementedSchoolDatesServiceServer
	run      command.Runner
	calendar Calendar
}

// NewService returns the service. wake is the job runner's Wake, for the neutral emails of the notices.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, calendar Calendar, wake func()) *Service {
	return &Service{run: command.Runner{Feature: Category, Pool: pool, Clock: c, Log: log, Wake: wake}, calendar: calendar}
}

// Place is a site, a level, or a level at a site; an empty ID is every one. Gone is the name of one the school removed, at a date of a year that is over: it
// meets nobody any more.
type Place struct{ Site, Level, Gone string }

func (p Place) meets(o Place) bool {
	return p.Gone == "" && (p.Site == "" || o.Site == "" || p.Site == o.Site) && (p.Level == "" || o.Level == "" || p.Level == o.Level)
}

// meet reports whether two lists of places have one in common; an empty list is every place.
func meet(a, b []Place) bool {
	return len(a) == 0 || len(b) == 0 || slices.ContainsFunc(a, func(p Place) bool { return slices.ContainsFunc(b, p.meets) })
}

// Date is a date of a school year; First and Last are days (UTC midnight), both inclusive. Start and End are "HH:MM", empty for none.
type Date struct {
	ID, YearID, KindID, Title string
	First, Last               time.Time
	Start, End, Place, Note   string
	Places                    []Place
	TeamOnly, Draft           bool
	Version                   int64
	// DayOff: it is a holiday or a day off, a row of school_holidays, or as a draft one of school_dates.
	DayOff bool
	// MovedFrom and MovedLast are the days it was announced for, zero while it did not move.
	MovedFrom, MovedLast time.Time
	// Replaces is the released holiday that this draft changes, and Outdated says that somebody has changed that one since the draft was made.
	Replaces string
	Outdated bool
	// Together: the draft came with others, by a copy or from a file, for the common release; it means nothing any more after that (telling).
	Together bool
	// Team are the accounts of the team who are there (school_date_team). It leaves the server for the staff alone (ListSchoolDates).
	Team []string
}

// Year is a school year; Last is its last day.
type Year struct {
	ID, Name    string
	First, Last time.Time
	// Released: it is no preparation, which the office finds by its ID alone.
	Released bool
}

// over reports whether the year has ended: its dates are history.
func (y Year) over(today time.Time) bool { return y.Last.Before(today) }

// years returns the school years the reader may know of, the newest first: the one in preparation is for the office, which plans its dates, and for whoever
// of the staff has its dates early (REQ-CUST-GOV-062, -079; yearparts.Readers).
func years(ctx context.Context, db command.Querier, p session.Principal, now time.Time) ([]Year, error) {
	if p.Roles&authz.Office != 0 {
		return officeYears(ctx, db)
	}
	early := []string{}
	if p.Roles.Staff() {
		list, err := yearparts.Years(ctx, db, now, yearparts.Dates, p.UserID)
		if err != nil {
			return nil, err
		}
		early = append(early, list...)
	}
	return yearList(ctx, db, false, early)
}

// officeYears are the years the office knows of: all of them. The caller has seen that it is the office.
func officeYears(ctx context.Context, db command.Querier) ([]Year, error) {
	return yearList(ctx, db, true, []string{})
}

func yearList(ctx context.Context, db command.Querier, office bool, early []string) ([]Year, error) {
	rows, err := db.Query(ctx, `
		SELECT academic_year_id::text, name, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years
		WHERE $1 OR year_released(academic_year_id) OR academic_year_id = ANY($2::uuid[]) ORDER BY lower(period) DESC`, office, early)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the school years: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Year])
}

// yearOf picks the year with the ID; without one the running year, in the summer the next one, and when all are over the last one. A
// year that nobody has released is never picked without its ID.
func yearOf(list []Year, id string, today time.Time) (Year, error) {
	if id != "" {
		if !command.IsUUID(id) {
			return Year{}, command.Invalid("year_id")
		}
		at := slices.IndexFunc(list, func(y Year) bool { return strings.EqualFold(y.ID, id) })
		if at < 0 {
			return Year{}, command.Missing("year")
		}
		return list[at], nil
	}
	var out Year
	for _, y := range list { // the newest first: the last one that is not over wins
		if y.Released && (out.ID == "" || !y.over(today)) {
			out = y
		}
	}
	return out, nil
}

// HasDates reports whether a school year has a date or a letter with the dates: then it is not removed with a click (schoolyear.Keeps).
func HasDates(ctx context.Context, db schoolyear.Querier, yearID string) (has bool, err error) {
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM school_dates WHERE academic_year_id = $1::uuid UNION ALL SELECT 1 FROM date_letter_receipts WHERE academic_year_id = $1::uuid
		UNION ALL SELECT 1 FROM school_date_years WHERE academic_year_id = $1::uuid AND letter_text <> '')`, yearID).Scan(&has); err != nil {
		return false, fmt.Errorf("dates: looking for the dates of a year: %w", err)
	}
	return has, nil
}

// next returns the school year that follows y; ok is false without one.
func next(list []Year, y Year) (Year, bool) {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].First.After(y.First) {
			return list[i], true
		}
	}
	return Year{}, false
}

func yearProto(y Year, today time.Time) *corev1.DatesYear {
	return &corev1.DatesYear{Id: y.ID, Name: y.Name, Over: y.over(today), FirstDay: command.WireDay(y.First), LastDay: command.WireDay(y.Last), InPreparation: !y.Released}
}

// telling reports whether a new date of the year and whether a draft that is released now tells everyone it is for (REQ-CUST-COMM-021). The dates with which a
// year begins do not, each for itself: until its drafts were released together, and before its first school day, nobody hears of a new one. In a year that
// has begun a new one tells, and so does a draft once other dates stand there. What came by a copy or from a file (Date.Together) waits for the common release
// and tells nobody with it; common says that this has been, and from then on such a draft tells like any other.
func telling(ctx context.Context, tx pgx.Tx, y Year, today time.Time) (fresh, release, common bool, err error) {
	if !y.Released || y.over(today) {
		return false, false, false, nil
	}
	var any bool
	if err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT dates_released FROM school_date_years WHERE academic_year_id = $1::uuid), false), EXISTS (SELECT 1 FROM school_dates WHERE academic_year_id = $1::uuid AND NOT draft)`,
		y.ID).Scan(&common, &any); err != nil {
		return false, false, false, fmt.Errorf("dates: reading whether the dates are released: %w", err)
	}
	begun := !today.Before(y.First)
	return common || begun, common || begun && any, common, nil
}

// placesOf is the SQL of the places of a date or a member of the staff (who has none that is gone: NULL), as parsePlaces reads them.
func placesOf(table, gone, where string) string {
	return `ARRAY(SELECT concat(p.site_id, '/', p.level_id, '/', ` + gone + `) FROM ` + table + ` p WHERE ` + where + `)`
}

func parsePlaces(list []string) []Place {
	var out []Place
	for _, s := range list {
		x := strings.SplitN(s, "/", 3)
		out = append(out, Place{x[0], x[1], x[2]})
	}
	return sorted(out)
}

// dateColumns are what every reader of school_dates d takes, for scanDate.
var dateColumns = `d.date_id::text, d.academic_year_id::text, d.kind_id::text, d.title, d.first_day, d.last_day,
	coalesce(to_char(d.starts_at, 'HH24:MI'), ''), coalesce(to_char(d.ends_at, 'HH24:MI'), ''), d.place, d.note, d.team_only, d.draft, d.row_version,
	(SELECT day_off FROM date_kinds k WHERE k.kind_id = d.kind_id), coalesce(d.moved_from, '0001-01-01'), coalesce(d.moved_from_last, '0001-01-01'), coalesce(d.replaces::text, ''),
	coalesce((SELECT h.row_version <> d.replaces_version FROM school_holidays h WHERE h.holiday_id = d.replaces), false), d.together, ` +
	placesOf("school_date_places", "p.gone", "p.date_id = d.date_id") + `, ARRAY(SELECT t.user_id::text FROM school_date_team t WHERE t.date_id = d.date_id ORDER BY 1)`

func scanDate(r pgx.CollectableRow) (d Date, err error) {
	var places []string
	err = r.Scan(&d.ID, &d.YearID, &d.KindID, &d.Title, &d.First, &d.Last, &d.Start, &d.End, &d.Place, &d.Note, &d.TeamOnly, &d.Draft, &d.Version, &d.DayOff, &d.MovedFrom, &d.MovedLast, &d.Replaces, &d.Outdated, &d.Together, &places, &d.Team)
	d.Places = parsePlaces(places)
	return d, err
}

// read returns the dates of a school year, with an ID only that one, in the order of time: the holidays of the calendar are among them.
func read(ctx context.Context, tx pgx.Tx, yearID, id string) ([]Date, error) {
	rows, err := tx.Query(ctx, `SELECT `+dateColumns+` FROM school_dates d WHERE d.academic_year_id = $1::uuid AND ($2 = '' OR d.date_id = NULLIF($2, '')::uuid)`, yearID, id)
	if err != nil {
		return nil, fmt.Errorf("dates: reading: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanDate)
	if err != nil {
		return nil, fmt.Errorf("dates: reading: %w", err)
	}
	off, err := settings.ReadDaysOff(ctx, tx, yearID)
	if err != nil {
		return nil, err
	}
	team, err := teamOfHolidays(ctx, tx, yearID)
	if err != nil {
		return nil, err
	}
	for _, o := range off {
		if id == "" || id == o.ID {
			d := ofDayOff(yearID, o)
			d.Team = team[o.ID]
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Date) int {
		return cmp.Or(a.First.Compare(b.First), cmp.Compare(a.Start, b.Start), cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func ofDayOff(yearID string, o settings.DayOff) Date {
	return Date{ID: o.ID, YearID: yearID, KindID: o.KindID, Title: o.Name, First: o.First, Last: o.Last, Note: o.Note, Version: o.Version, DayOff: true, MovedFrom: o.MovedFrom, MovedLast: o.MovedLast}
}

// nowhere is no site of any school.
const nowhere = "00000000-0000-0000-0000-000000000000"

// pupils returns, for each date, the children it holds for: those of the school year who are at the school on one of its days, at one of its sites and on
// one of its levels (the level a child has on the first of these days). A day before the first or after the last school day counts as that day. only
// narrows it to some children; nil is all. It is the one answer to "whom does a date concern" for the page, the calendars and the notices.
func pupils(ctx context.Context, db command.Querier, yearID string, list []Date, only []string) ([][]string, error) {
	out := make([][]string, len(list))
	at, placeOf := []int32{}, []int32{}
	first, last, site, level := []string{}, []string{}, []string{}, []string{}
	for i, d := range list {
		at, first, last = append(at, int32(i)), append(first, command.ISO(d.First)), append(last, command.ISO(d.Last))
		for _, p := range d.Places {
			if p.Gone != "" {
				p.Site = nowhere
			}
			placeOf, site, level = append(placeOf, int32(i)), append(site, p.Site), append(level, p.Level)
		}
	}
	rows, err := db.Query(ctx, `
		WITH d AS (SELECT * FROM unnest($2::int[], $3::text[]::date[], $4::text[]::date[]) AS d (i, first, last)),
		p AS (SELECT i, NULLIF(site, '')::uuid AS site, NULLIF(level, '')::uuid AS level FROM unnest($5::int[], $6::text[], $7::text[]) AS p (i, site, level)),
		e AS (SELECT e.student_id, e.active_period AS days, coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site,
		             lower(y.period) AS lo, upper(y.period) - 1 AS hi
		      FROM student_enrollments e JOIN classes c USING (class_id) JOIN academic_years y USING (academic_year_id)
		      WHERE c.academic_year_id = $1::uuid AND ($8::uuid[] IS NULL OR e.student_id = ANY($8::uuid[])))
		SELECT DISTINCT d.i, e.student_id::text
		FROM d JOIN e ON e.days && daterange(least(greatest(d.first, e.lo), e.hi), least(greatest(d.last, e.lo), e.hi), '[]')
		WHERE NOT EXISTS (SELECT 1 FROM p WHERE p.i = d.i)
		   OR EXISTS (SELECT 1 FROM p CROSS JOIN LATERAL (SELECT greatest(lower(e.days), least(greatest(d.first, e.lo), e.hi)) AS day) x
		              WHERE p.i = d.i AND (p.site IS NULL OR p.site = e.site) AND (p.level IS NULL OR p.level = student_level_id(e.student_id, x.day, x.day)))`,
		yearID, at, first, last, placeOf, site, level, only)
	if err != nil {
		return nil, fmt.Errorf("dates: reading whom they hold for: %w", err)
	}
	var i int32
	var student string
	if _, err := pgx.ForEachRow(rows, []any{&i, &student}, func() error { out[i] = append(out[i], student); return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading whom they hold for: %w", err)
	}
	return out, nil
}

// children are the children whose calendar the person reads today, by ID with the first name: her own as a guardian, or herself. Whom a pickup restriction
// names learns nothing about the child here either (REQ-CUST-SAFE-012).
func children(ctx context.Context, tx pgx.Tx, p session.Principal, today time.Time) (map[string]string, error) {
	ids := []string{}
	if p.Roles.Has(authz.RoleGuardian) {
		rel, err := people.GuardianRelations(ctx, tx, today, p.UserID)
		if err != nil {
			return nil, err
		}
		held, err := people.RestrictedFor(ctx, tx, people.Days{From: today}, p.UserID)
		if err != nil {
			return nil, err
		}
		for id := range rel.Guardian {
			if rel.SeesCalendarOf(id) && !held[id] {
				ids = append(ids, id)
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[]) OR ($2 AND user_id = $3::uuid)`,
		ids, p.Roles.Has(authz.RoleStudentOS), p.UserID)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	out := map[string]string{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	return out, nil
}

// visible narrows the dates to what the person may see, with the first names of her children each is for.
func visible(ctx context.Context, tx pgx.Tx, p session.Principal, today time.Time, yearID string, list []Date) ([]Date, map[string][]string, error) {
	names := map[string][]string{}
	kids, err := children(ctx, tx, p, today)
	if err != nil {
		return nil, nil, err
	}
	if len(kids) > 0 {
		only := make([]string, 0, len(kids))
		for id := range kids {
			only = append(only, id)
		}
		of, err := pupils(ctx, tx, yearID, list, only)
		if err != nil {
			return nil, nil, err
		}
		for i, d := range list {
			if d.Draft || d.TeamOnly {
				continue
			}
			for _, id := range of[i] {
				names[d.ID] = append(names[d.ID], kids[id])
			}
			slices.Sort(names[d.ID])
		}
	}
	if p.Roles&authz.Office != 0 {
		return list, names, nil
	}
	var works []Place
	if p.Roles.Staff() {
		if works, err = worksAt(ctx, tx, p.UserID); err != nil {
			return nil, nil, err
		}
	}
	return slices.DeleteFunc(slices.Clone(list), func(d Date) bool {
		return d.Draft || !(d.DayOff || len(names[d.ID]) > 0 || p.Roles.Staff() && (meet(d.Places, works) || slices.Contains(d.Team, p.UserID)))
	}), names, nil
}

// WorksAt is where the school admin entered that a member of the staff works: for a feature that shows the children of her sites and levels. Without an entry
// she sees every date, but nothing says which children are hers.
func WorksAt(ctx context.Context, db command.Querier, userID string) ([]Place, error) {
	return worksAt(ctx, db, userID)
}

// At reports whether the place holds a child of the site and the level.
func (p Place) At(site, level string) bool {
	return p.Gone == "" && (p.Site == "" || p.Site == site) && (p.Level == "" || p.Level == level)
}

// worksAt is where a member of the staff works; none is everywhere.
func worksAt(ctx context.Context, db command.Querier, userID string) ([]Place, error) {
	var list []string
	if err := db.QueryRow(ctx, `SELECT `+placesOf("staff_places", "NULL", "p.user_id = NULLIF($1, '')::uuid"), userID).Scan(&list); err != nil {
		return nil, fmt.Errorf("dates: reading where she works: %w", err)
	}
	return parsePlaces(list), nil
}

// named reads the sites or the levels of the school.
func named(ctx context.Context, db command.Querier, sql string) ([]*corev1.NamedPlace, error) {
	rows, err := db.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the sites and levels: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.NamedPlace, error) {
		x := &corev1.NamedPlace{}
		return x, r.Scan(&x.Id, &x.Name)
	})
}

const (
	sitesSQL  = `SELECT site_id::text, name FROM sites ORDER BY lower(name)`
	levelsSQL = `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`
)

func placeProto(p Place) *corev1.SchoolPlace {
	out := &corev1.SchoolPlace{SiteId: p.Site, LevelId: p.Level}
	if p.Gone != "" {
		out.Gone = &p.Gone
	}
	return out
}

func placesProto(list []Place) []*corev1.SchoolPlace {
	var out []*corev1.SchoolPlace
	for _, p := range list {
		out = append(out, placeProto(p))
	}
	return out
}

func dateProto(d Date) *corev1.SchoolDate {
	out := &corev1.SchoolDate{Id: d.ID, RowVersion: d.Version, KindId: d.KindID, Title: d.Title, FirstDay: command.WireDay(d.First), LastDay: command.WireDay(d.Last),
		StartsAt: d.Start, EndsAt: d.End, Place: d.Place, Note: d.Note, Places: placesProto(d.Places), TeamOnly: d.TeamOnly, Draft: d.Draft, DayOff: d.DayOff, Replaces: d.Replaces, Outdated: d.Outdated, Together: d.Together}
	if !d.MovedFrom.IsZero() {
		out.MovedFrom, out.MovedFromLast = command.WireDay(d.MovedFrom), command.WireDay(d.MovedLast)
	}
	return out
}

// ListSchoolDates reads the dates of a school year.
func (s *Service) ListSchoolDates(ctx context.Context, req *corev1.ListSchoolDatesRequest) (*corev1.ListSchoolDatesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	p = p.InView(req.GetView())
	out := &corev1.ListSchoolDatesResponse{}
	return out, s.run.Read(ctx, "reading the dates", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		list, err := years(ctx, tx, p, now)
		if err != nil {
			return err
		}
		y, err := yearOf(list, req.GetYearId(), today)
		if err != nil {
			return err
		}
		for _, x := range list {
			out.Years = append(out.Years, yearProto(x, today))
		}
		if out.Kinds, err = kinds(ctx, tx); err != nil {
			return err
		}
		if out.Sites, err = named(ctx, tx, sitesSQL); err != nil {
			return err
		}
		if out.Levels, err = named(ctx, tx, levelsSQL); err != nil {
			return err
		}
		if y.ID == "" {
			return nil
		}
		out.YearId = y.ID
		common := false
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			to, ok := next(list, y)
			out.HasNextYear = ok && !to.over(today)
			if out.NewTells, out.ReleaseTells, common, err = telling(ctx, tx, y, today); err != nil {
				return err
			}
		}
		all, err := read(ctx, tx, y.ID, "")
		if err != nil {
			return err
		}
		seen, names, err := visible(ctx, tx, p, today, y.ID, all)
		if err != nil {
			return err
		}
		// Who of the team is there is for the staff alone: this is the one place where it leaves the server (REQ-CUST-COMM-030).
		var team map[string]string
		if p.Roles.Staff() {
			list, err := staffToday(ctx, tx, now)
			if err != nil {
				return err
			}
			team = map[string]string{}
			for _, x := range list {
				team[x.UserId] = x.Name
			}
			if p.Roles&authz.Office != 0 {
				out.Staff = list
			}
		}
		for _, d := range seen {
			d.Together = d.Together && !common
			x := dateProto(d)
			x.Children = names[d.ID]
			for _, id := range d.Team {
				if name := team[id]; name != "" {
					x.Team = append(x.Team, &corev1.DateTeamMember{UserId: id, Name: name})
				}
			}
			slices.SortFunc(x.Team, func(a, b *corev1.DateTeamMember) int { return cmp.Compare(a.Name, b.Name) })
			out.Dates = append(out.Dates, x)
		}
		return nil
	})
}

// changed tells the open pages that something about the dates is another one.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, scope string) error {
	payload, err := proto.Marshal(&corev1.SchoolDatesChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{scope}, Type: EventType, EntityID: audit.SchoolID, RowVersion: 1, Payload: payload})
}

// announce tells the open pages about a change of the dates of a year: everybody's, and of a year in preparation those of the staff alone.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, y Year) error {
	if !y.Released {
		return yearparts.ToStaff(ctx, tx, now, EventType)
	}
	return changed(ctx, tx, now, events.ScopeSchool)
}

// audited writes what the school admin did into the audit trail of the settings.
func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, field, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SchoolDateChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: field, Before: before, After: after})
}
