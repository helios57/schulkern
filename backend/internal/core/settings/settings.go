// Package settings reads and writes the school's settings (school_settings, one row; the school
// year in academic_years with its school_holidays). Slice K2 brought the name and the default theme;
// slice 1B.1 the short name, the privacy notice address, the school year and holidays, the sign-in
// methods and the login grade (REQ-CUST-GOV-024, ADR-22: calendar and holidays are settings, never
// code). Slice 1B.2 adds the sites, rooms, subjects and time windows (lists.go). The RPC service, the
// audit and the live event are in settingsrpc. The school theme (slice 5A.1) is in theme.go.
package settings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB is what the package needs from a pool, a connection or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Querier is DB with queries of several rows.
type Querier interface {
	DB
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// School is what every page and every email shows of the school.
type School struct {
	Name      string
	ShortName string
	// PrivacyURL is the address of the privacy notice; "" for none.
	PrivacyURL string
	// Phone is the number of the school office in E.164 ("+41440003355"), which a family is asked to call; "" for none.
	Phone string
}

// Uninitialised is shown until the installation has its row (before `schulkern init`).
var Uninitialised = School{Name: "Schulkern", ShortName: "Schulkern"}

// ReadSchool returns the school, or Uninitialised when the row does not exist yet.
func ReadSchool(ctx context.Context, db DB) (School, error) {
	var s School
	err := db.QueryRow(ctx, `SELECT name, short_name, coalesce(privacy_url, '') FROM school_settings`).Scan(&s.Name, &s.ShortName, &s.PrivacyURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return Uninitialised, nil
	}
	if err != nil {
		return School{}, fmt.Errorf("settings: reading the school: %w", err)
	}
	return s, nil
}

// SetSchool creates the row or renames the school; the privacy notice stays as it is. now is the
// instant of the injected clock.
func SetSchool(ctx context.Context, db DB, now time.Time, s School) error {
	s.Name, s.ShortName = strings.TrimSpace(s.Name), strings.TrimSpace(s.ShortName)
	if s.Name == "" || s.ShortName == "" {
		return errors.New("settings: a school needs a name and a short name")
	}
	_, err := db.Exec(ctx, `
		INSERT INTO school_settings (name, short_name, updated_at) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, short_name = EXCLUDED.short_name, updated_at = EXCLUDED.updated_at`,
		s.Name, s.ShortName, now)
	if err != nil {
		return fmt.Errorf("settings: writing the school: %w", err)
	}
	return nil
}

// ErrInitialised means the installation has its school already: `schulkern init` runs once.
var ErrInitialised = errors.New("settings: the installation is already initialised")

// Initialise creates the school's row and refuses with ErrInitialised when it exists. Two runs at
// once cannot both succeed: the second waits for the first's row and then finds it. now is the
// instant of the injected clock.
func Initialise(ctx context.Context, db DB, now time.Time, s School) error {
	s.Name, s.ShortName = strings.TrimSpace(s.Name), strings.TrimSpace(s.ShortName)
	if s.Name == "" || s.ShortName == "" {
		return errors.New("settings: a school needs a name and a short name")
	}
	tag, err := db.Exec(ctx, `
		INSERT INTO school_settings (name, short_name, updated_at) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING`, s.Name, s.ShortName, now)
	if err != nil {
		return fmt.Errorf("settings: writing the school: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInitialised
	}
	return nil
}

// DefaultLoginGrade is the HarmoS grade from which students get their own login unless the school
// chooses another: OS 7 (grade 9), the default of school_settings.login_grade.
const DefaultLoginGrade = 9

// Limits of the inputs.
const (
	maxName       = 100
	maxShortName  = 40
	maxPrivacyURL = 500
	maxHolidays   = 100
)

// ErrSomeoneElse refuses to somebody whom a pickup restriction names the removal of an entry she reads no use of: whether a child kept from her
// uses it is not said, so it is said of every such entry, and somebody else of the office removes it (REQ-CUST-SAFE-012).
var ErrSomeoneElse = errors.New("settings: somebody else has to do it")

// ErrInvalid is an input the settings refuse; the error names the field after a colon.
var ErrInvalid = errors.New("settings: invalid")

func invalid(field string) error { return fmt.Errorf("%w: %s", ErrInvalid, field) }

// Holiday is a holiday or a day off; First and Last are days (UTC midnight), both inclusive.
type Holiday struct {
	Name        string
	First, Last time.Time
}

// Calendar is the school year (first and last school day) with its holidays, sorted by date. A
// school without a year has zero days and no holidays. YearID is the academic year it belongs to;
// "" for none, and saving without one creates the year.
type Calendar struct {
	YearID      string
	First, Last time.Time
	Holidays    []Holiday
	// Released: the year is no preparation (slice 11A.2a); a next year that is not is for the office only.
	Released bool
}

// SignIn is the sign-in besides the sign-in link, which is always on, and the login grade.
type SignIn struct {
	Microsoft, Google bool
	LoginGrade        int
}

// All is every setting of slices 1B.1 and 1B.2 and the version of the row.
type All struct {
	School   School
	Calendar Calendar
	SignIn   SignIn
	// The lists (slice 1B.2), each sorted by name; the time windows by weekday and position.
	Sites    []Site
	Rooms    []Room
	Subjects []Subject
	Windows  []TimeWindow
	// Travel is the travel time between sites in minutes, a pair without an entry is 0 (slice 2E.9).
	Travel []Travel
	// Grids are the time grids, the default grid first (slice 2D.10).
	Grids []Grid
	// Bands are the workload bands (slice 2A.1), in order.
	Bands []Band
	// Levels and GradeLabels are the school's levels in the order of their grades and the own labels of
	// the grades by grade (slice 1D.16).
	Levels      []Level
	GradeLabels []GradeLabel
	// RoleNames are the school's own names of the roles (slice 9B.9).
	RoleNames i18n.RoleNames
	Version   int64
	// NextCalendar is the school year after Calendar's (slice 1D.19); its YearID is "" while there is none.
	NextCalendar Calendar
	// CanCreateNext is true while a year holds today and none follows it: the school admin may create the
	// next year then.
	CanCreateNext bool
	// APIAccess is who may use personal API keys (slice 1D.20; REQ-CUST-GOV-031): "off", "staff" or "all".
	APIAccess string
	// CoDecideGrade is the grade from which a student decides about her health data herself (slice 6A.1; REQ-CUST-GOV-004).
	CoDecideGrade int
	// Languages are the offered languages and the default one (slice 5A.3).
	Languages Languages
	// Noon is when the morning ends and the afternoon begins, "12:00".
	Noon string
	// Parts are the parts of the school day, Noon among them.
	Parts SchoolDay
	// Reach is whom a switch-off reaches; nil but for the school admin (ReadReach).
	Reach *Reach
	// Start is the rule by which a child enters the first school year of the canton (REQ-CUST-GOV-068).
	Start SchoolStart
}

// ErrNotInitialised means the installation has no school yet (before `schulkern init`).
var ErrNotInitialised = errors.New("settings: the installation is not initialised")

// Read returns the settings. The school year is the one that holds today, else the next one; a year
// that has ended is not shown, so in the summer the school enters the next one. today is a day (UTC
// midnight) of the injected clock.
func Read(ctx context.Context, db Querier, today time.Time) (All, error) {
	var a All
	err := db.QueryRow(ctx, `
		SELECT name, short_name, coalesce(privacy_url, ''), coalesce(phone, ''), sign_in_microsoft, sign_in_google, login_grade, version, api_access, co_decide_grade,
		       start_cutoff_month, start_cutoff_day, start_age
		FROM school_settings`).Scan(&a.School.Name, &a.School.ShortName, &a.School.PrivacyURL, &a.School.Phone,
		&a.SignIn.Microsoft, &a.SignIn.Google, &a.SignIn.LoginGrade, &a.Version, &a.APIAccess, &a.CoDecideGrade,
		&a.Start.Month, &a.Start.Day, &a.Start.Age)
	if errors.Is(err, pgx.ErrNoRows) {
		return All{}, ErrNotInitialised
	}
	if err != nil {
		return All{}, fmt.Errorf("settings: reading: %w", err)
	}
	if a.Parts, err = ReadDay(ctx, db); err != nil {
		return All{}, err
	}
	a.Noon = a.Parts.Noon
	if a.Languages, err = ReadLanguages(ctx, db); err != nil {
		return All{}, err
	}
	if err := readLists(ctx, db, &a); err != nil {
		return All{}, err
	}
	if a.Bands, err = readBands(ctx, db); err != nil {
		return All{}, err
	}
	if a.Levels, err = ReadLevels(ctx, db); err != nil {
		return All{}, err
	}
	if a.GradeLabels, err = ReadGradeLabels(ctx, db); err != nil {
		return All{}, err
	}
	if a.RoleNames, err = ReadRoleNames(ctx, db); err != nil {
		return All{}, err
	}
	if a.Grids, err = ReadGrids(ctx, db, today, a.Levels); err != nil {
		return All{}, err
	}
	id, err := yearOf(ctx, db, today, &a.Calendar)
	a.Calendar.YearID = id
	if err != nil {
		return a, err
	}
	if a.NextCalendar, err = nextYear(ctx, db, today, id); err != nil {
		return All{}, err
	}
	if id == "" {
		return a, nil
	}
	a.Calendar.Released = true
	rows, err := db.Query(ctx, `
		SELECT name, first_day, last_day FROM school_holidays
		WHERE academic_year_id = $1::uuid ORDER BY first_day, last_day, name`, id)
	if err != nil {
		return All{}, fmt.Errorf("settings: reading the holidays: %w", err)
	}
	a.Calendar.Holidays, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Holiday])
	if err != nil {
		return All{}, fmt.Errorf("settings: reading the holidays: %w", err)
	}
	a.CanCreateNext = a.NextCalendar.YearID == "" && !a.Calendar.First.After(today)
	return a, nil
}

// nextYear reads the first school year besides the current one (its ID, "" for none) that is not over, with its holidays: the one the school
// prepares, or a released one that has not begun; a zero Calendar when there is none (slices 1D.19, 11A.2a).
func nextYear(ctx context.Context, db Querier, today time.Time, current string) (Calendar, error) {
	var c Calendar
	err := db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years
		WHERE upper(period) > $1::date AND academic_year_id::text <> $2
		ORDER BY lower(period)
		LIMIT 1`, today.Format(time.DateOnly), current).Scan(&c.YearID, &c.First, &c.Last, &c.Released)
	if errors.Is(err, pgx.ErrNoRows) {
		return Calendar{}, nil
	}
	if err != nil {
		return Calendar{}, fmt.Errorf("settings: reading the next school year: %w", err)
	}
	rows, err := db.Query(ctx, `
		SELECT name, first_day, last_day FROM school_holidays
		WHERE academic_year_id = $1::uuid ORDER BY first_day, last_day, name`, c.YearID)
	if err != nil {
		return Calendar{}, fmt.Errorf("settings: reading the holidays: %w", err)
	}
	if c.Holidays, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Holiday]); err != nil {
		return Calendar{}, fmt.Errorf("settings: reading the holidays: %w", err)
	}
	return c, nil
}

// YearBegins is the first day of the school year that runs, in the summer of the one that ended last; today when the school has none.
func YearBegins(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, today time.Time) (time.Time, error) {
	first := today
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT max(lower(period)) FROM released_years WHERE lower(period) <= $1::date), $1::date)`, today.Format(time.DateOnly)).Scan(&first); err != nil {
		return today, fmt.Errorf("settings: reading when the school year begins: %w", err)
	}
	return first, nil
}

// yearOf finds the school year that holds today, else the next one, and fills its days; "" when
// there is none (also when every year has ended). A year in preparation is neither (docs/architecture/SCHOOL-YEAR.md §2).
func yearOf(ctx context.Context, db DB, today time.Time, c *Calendar) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) - 1 FROM released_years
		WHERE upper(period) > $1::date
		ORDER BY lower(period)
		LIMIT 1`, today.Format(time.DateOnly)).Scan(&id, &c.First, &c.Last)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("settings: reading the school year: %w", err)
	}
	return id, nil
}

// ErrStale means the settings changed since the form opened, or the school year it edits has ended:
// the form reloads (DATA-MODEL §1, concurrency).
var ErrStale = errors.New("settings: stale")

// Lock takes the settings row for the rest of the transaction, so two saves run one after the
// other, and refuses with ErrStale when its version is not the one the form opened with.
// ErrNotInitialised before `schulkern init`.
func Lock(ctx context.Context, tx DB, expected int64) error {
	var version int64
	err := tx.QueryRow(ctx, `SELECT version FROM school_settings FOR UPDATE`).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotInitialised
	}
	if err != nil {
		return fmt.Errorf("settings: locking: %w", err)
	}
	if version != expected {
		return ErrStale
	}
	return nil
}

// Bump counts a change and returns the new version. now is the instant of the injected clock.
func Bump(ctx context.Context, tx DB, now time.Time) (int64, error) {
	var version int64
	if err := tx.QueryRow(ctx, `UPDATE school_settings SET version = version + 1, updated_at = $1 RETURNING version`, now).Scan(&version); err != nil {
		return 0, fmt.Errorf("settings: counting the change: %w", err)
	}
	return version, nil
}

// CleanSchool checks and tidies the school's name, short name and privacy notice address.
func CleanSchool(s School) (School, error) {
	s.Name, s.ShortName, s.PrivacyURL = strings.TrimSpace(s.Name), strings.TrimSpace(s.ShortName), strings.TrimSpace(s.PrivacyURL)
	switch {
	case s.Name == "" || utf8.RuneCountInString(s.Name) > maxName || hasControl(s.Name):
		return School{}, invalid("name")
	case s.ShortName == "" || utf8.RuneCountInString(s.ShortName) > maxShortName || hasControl(s.ShortName):
		return School{}, invalid("short_name")
	case s.PrivacyURL != "" && !secureURL(s.PrivacyURL):
		return School{}, invalid("privacy_url")
	case s.Phone != "" && !e164.MatchString(s.Phone):
		return School{}, invalid("phone")
	}
	return s, nil
}

// e164 is a phone number as it is stored; the page writes it so from what is typed.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// secureURL accepts an absolute https address with a host, no credentials and no white space.
func secureURL(raw string) bool {
	if len(raw) > maxPrivacyURL || !strings.HasPrefix(raw, "https://") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || hasControl(raw) {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && !strings.HasPrefix(u.Host, "/")
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

// SaveSchool writes the name, the short name and the privacy notice address (CleanSchool first).
func SaveSchool(ctx context.Context, tx DB, now time.Time, s School) error {
	s, err := CleanSchool(s)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE school_settings SET name = $1, short_name = $2, privacy_url = NULLIF($3, ''), phone = NULLIF($5, ''), updated_at = $4`,
		s.Name, s.ShortName, s.PrivacyURL, now, s.Phone)
	if err != nil {
		return fmt.Errorf("settings: writing the school: %w", err)
	}
	return nil
}

// CleanCalendar checks the year and tidies the holidays as the board does: an entry without a name
// or a first day is left out, a missing last day or one before the first is the first, and the list
// is sorted by date.
func CleanCalendar(c Calendar) (Calendar, error) {
	if c.First.IsZero() {
		return Calendar{}, invalid("first_day")
	}
	if c.Last.IsZero() || !c.Last.After(c.First) {
		return Calendar{}, invalid("last_day")
	}
	out := Calendar{YearID: c.YearID, First: c.First, Last: c.Last, Holidays: []Holiday{}}
	for _, h := range c.Holidays {
		h.Name = strings.TrimSpace(h.Name)
		if h.Name == "" || h.First.IsZero() {
			continue
		}
		if utf8.RuneCountInString(h.Name) > maxName || hasControl(h.Name) {
			return Calendar{}, invalid("holiday")
		}
		if h.Last.Before(h.First) {
			h.Last = h.First
		}
		out.Holidays = append(out.Holidays, h)
	}
	if len(out.Holidays) > maxHolidays {
		return Calendar{}, invalid("holiday")
	}
	sortHolidays(out.Holidays)
	return out, nil
}

func sortHolidays(hs []Holiday) {
	for i := 1; i < len(hs); i++ {
		for j := i; j > 0 && holidayBefore(hs[j], hs[j-1]); j-- {
			hs[j], hs[j-1] = hs[j-1], hs[j]
		}
	}
}

func holidayBefore(a, b Holiday) bool {
	if !a.First.Equal(b.First) {
		return a.First.Before(b.First)
	}
	if !a.Last.Equal(b.Last) {
		return a.Last.Before(b.Last)
	}
	return a.Name < b.Name
}

// YearInUseError: what these children have of their own in the school year stands against its new days.
type YearInUseError struct{ Names []string }

func (e *YearInUseError) Error() string {
	return "settings: enrolments stand against the days of the school year"
}

// YearDays returns the first and the last day of a school year, none for "" or an unknown one (SaveCalendar refuses it).
func YearDays(ctx context.Context, tx DB, yearID string) (Calendar, error) {
	c := Calendar{YearID: yearID}
	if yearID == "" {
		return c, nil
	}
	err := tx.QueryRow(ctx, `SELECT lower(period), upper(period) - 1 FROM academic_years WHERE academic_year_id = $1::uuid`, yearID).Scan(&c.First, &c.Last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c, fmt.Errorf("settings: reading the school year: %w", err)
	}
	return c, nil
}

// SaveCalendar writes the school year c.YearID, or a new one when it is "", and its whole list of
// holidays (CleanCalendar first; a holiday that stays keeps its row, saveHolidays). A year that has ended (or no longer exists) is never changed: its
// classes and enrolments stay with it, so ErrStale, and the form reloads and offers the next year. A
// year that would overlap another is refused on first_day, and a last school day before today on
// last_day: the year would end at once and could then be neither edited nor entered again.
func SaveCalendar(ctx context.Context, tx Querier, today time.Time, c Calendar) error {
	c, err := CleanCalendar(c)
	if err != nil {
		return err
	}
	if c.Last.Before(today) {
		return invalid("last_day")
	}
	id := c.YearID
	if id == "" {
		// A new year: when one holds today or lies ahead, it is the next one (slice 1D.19). It begins after
		// the last day of the year that holds today, and only one lies ahead.
		var ahead int
		var lastDay *time.Time
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE lower(period) > $1::date OR NOT year_released(academic_year_id)), max(upper(period) - 1)
			FROM academic_years WHERE upper(period) > $1::date`, today.Format(time.DateOnly)).Scan(&ahead, &lastDay); err != nil {
			return fmt.Errorf("settings: reading the school years: %w", err)
		}
		if ahead > 0 {
			return invalid("next_year_exists")
		}
		if lastDay != nil && !c.First.After(*lastDay) {
			return invalid("first_day")
		}
	}
	if id != "" {
		var open bool
		err := tx.QueryRow(ctx, `SELECT upper(period) > $2::date FROM academic_years WHERE academic_year_id = $1::uuid`,
			id, today.Format(time.DateOnly)).Scan(&open)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !open {
			return ErrStale
		}
		if err != nil {
			return fmt.Errorf("settings: reading the school year: %w", err)
		}
	}
	name := fmt.Sprintf("%d/%02d", c.First.Year(), c.Last.Year()%100)
	first, end := c.First.Format(time.DateOnly), c.Last.AddDate(0, 0, 1).Format(time.DateOnly)
	if id != "" {
		// A year that begins after this one's first day and overlaps it is reached by the last day (the
		// running year extended into the next one); a query after the failed write would find the
		// transaction aborted, so it is asked first.
		var reached bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM academic_years WHERE academic_year_id <> $1::uuid AND lower(period) > $2::date
			               AND period && daterange($2::date, $3::date))`, id, first, end).Scan(&reached); err != nil {
			return fmt.Errorf("settings: reading the school years: %w", err)
		}
		if reached {
			return invalid("last_overlap")
		}
	}
	if id == "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO academic_years (name, period) VALUES ($1, daterange($2::date, $3::date))
			RETURNING academic_year_id::text`, name, first, end).Scan(&id)
		if err == nil {
			// The first year of an installation has nothing to be prepared from, and prepare_year does nothing.
			_, err = tx.Exec(ctx, `SELECT prepare_year($1::uuid)`, id)
		}
	} else {
		_, err = tx.Exec(ctx, `UPDATE academic_years SET name = $2, period = daterange($3::date, $4::date) WHERE academic_year_id = $1::uuid`,
			id, name, first, end)
	}
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && (pgErr.Code == "23P01" || pgErr.Code == "23505") {
		return invalid("first_day") // another school year overlaps it or has its name
	}
	if err != nil {
		return fmt.Errorf("settings: writing the school year: %w", err)
	}
	return saveHolidays(ctx, tx, id, today, c.Holidays)
}

// SaveAPIAccess writes who may use personal API keys: "off", "staff" or "all" (slice 1D.20).
func SaveAPIAccess(ctx context.Context, tx DB, now time.Time, access string) error {
	if access != "off" && access != "staff" && access != "all" {
		return invalid("api_access")
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET api_access = $1, updated_at = $2`, access, now); err != nil {
		return fmt.Errorf("settings: writing the API access: %w", err)
	}
	return nil
}

// SaveSignIn writes the sign-in methods and the login grade (HarmoS 1–12).
func SaveSignIn(ctx context.Context, tx DB, now time.Time, s SignIn) error {
	if s.LoginGrade < 1 || s.LoginGrade > 12 {
		return invalid("login_grade")
	}
	_, err := tx.Exec(ctx, `
		UPDATE school_settings SET sign_in_microsoft = $1, sign_in_google = $2, login_grade = $3, updated_at = $4`,
		s.Microsoft, s.Google, s.LoginGrade, now)
	if err != nil {
		return fmt.Errorf("settings: writing the sign-in: %w", err)
	}
	return nil
}
