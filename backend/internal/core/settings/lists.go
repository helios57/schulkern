package settings

// The lists of the school settings (slice 1B.2; REQ-CUST-GOV-024, REQ-CUST-ACAD-006; UJ-17.S24, S50,
// S51, S62, E10): the sites, the rooms, the subjects with their code prefix and the weekly grid of time
// windows (ADR-27). A save replaces a whole list: an entry with an ID is kept (and renamed), one
// without is new, a saved one missing from the list is removed. Each save returns its changes, one per
// entry, for the audit trail.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Site is a site of the school (*Standort*). InUse: a class or a room belongs to it.
type Site struct {
	ID, Name string
	InUse    bool
}

// Travel is the travel time between two sites in minutes (slice 2E.9; REQ-CUST-ACAD-050): one entry per pair, in either order.
type Travel struct {
	A, B    string
	Minutes int
}

// MaxTravelMinutes is the longest travel time of a pair of sites.
const MaxTravelMinutes = 600

// Room is a room; SiteID is its site ("" while the school has no site). Uses is the number of
// offerings in it (Usages.Fill); InUse is Uses > 0.
type Room struct {
	ID, Name, SiteID string
	InUse            bool
	Uses             int
}

// Subject is a subject with the three-letter prefix of its module codes. Uses is the number of
// modules of it (Usages.Fill); InUse is Uses > 0.
type Subject struct {
	ID, Name, Prefix string
	InUse            bool
	Uses             int
	// Colour is the number 1-12 of the palette (REQ-CUST-ACAD-036), 0 for none.
	Colour int
}

// WindowKind is what a time window is for.
type WindowKind string

const (
	// WindowModule takes offerings.
	WindowModule WindowKind = "MODULE"
	// WindowFixed is a labelled block such as Coaching: it takes no offerings.
	WindowFixed WindowKind = "FIXED"
)

// TimeWindow is a window of the weekly grid. Weekday is 1 (Monday) to 5 (Friday); Position counts the
// windows of the day by their start (the server sets it); Start and End are "HH:MM".
type TimeWindow struct {
	ID         string
	Weekday    int
	Position   int
	Start, End string
	Kind       WindowKind
	Label      string
	// Uses is the number of offerings that take the window, every one (Usages.Fill); InUse is Uses > 0.
	InUse bool
	Uses  int
	// OpenUses is the number of offerings a change of the window's time concerns (not cancelled, epoch not
	// over; the banner of UJ-17.S27), Enrolments the enrolments in them, and the self modules that hold the window (slice 2C.4, 2D.1; the banner's *Einschreibungen*). Uses is the
	// integrity count and also includes cancelled offerings and ended epochs.
	OpenUses, Enrolments int
	// GridID is the time grid the window belongs to (slice 2D.10); the last column of readWindows.
	GridID string
}

// Assignment puts a class or a room on a site. From is its site when the form was opened; "" is not compared.
type Assignment struct{ ID, SiteID, From string }

// Change is one changed entry of a list, as the audit trail stores it: Before is empty for a new
// entry, After for a removed one.
type Change struct {
	Field, Before, After string
	// Reason and Override are audited with the change: an override of a warning (slice 2C.4).
	Reason   string
	Override bool
}

// Limits of the lists.
const (
	maxListName  = 60
	maxLabel     = 40
	maxListItems = 200
	// MaxWindowsPerDay is the most windows (and blocks) a day may have.
	MaxWindowsPerDay = 20
	// Weekdays is the number of school days of the grid (Monday to Friday).
	Weekdays = 5
)

// cleanName tidies a list entry's name; ok is false for an empty, too long or control-character name.
func cleanName(s string, limit int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return s, s != "" && utf8.RuneCountInString(s) <= limit && !hasControl(s)
}

// fold is the form two names are compared in: "Atelier" and "atelier " are the same room.
func fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// defaultSite is the site a class or room without one belongs to: the first one created.
const defaultSite = `(SELECT site_id FROM sites ORDER BY site_id LIMIT 1)`

// Reader is what the reads of a list need: queries of several rows.
type Reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// collect reads the rows of a query into T by position.
func collect[T any](ctx context.Context, db Reader, what, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err == nil {
		var out []T
		if out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[T]); err == nil {
			return out, nil
		}
	}
	return nil, fmt.Errorf("settings: reading the %s: %w", what, err)
}

// readLists fills the lists of a.
func readLists(ctx context.Context, db Querier, a *All) (err error) {
	if a.Sites, err = collect[Site](ctx, db, "sites", `
		SELECT s.site_id::text, s.name,
		       EXISTS (SELECT 1 FROM classes c WHERE coalesce(c.site_id, `+defaultSite+`) = s.site_id)
		    OR EXISTS (SELECT 1 FROM rooms r WHERE coalesce(r.site_id, `+defaultSite+`) = s.site_id)
		    OR EXISTS (SELECT 1 FROM time_grids g WHERE g.site_id = s.site_id)
		FROM sites s ORDER BY s.name COLLATE "und-x-icu", s.site_id`); err != nil {
		return err
	}
	if a.Rooms, err = collect[Room](ctx, db, "rooms", `
		SELECT room_id::text, name, coalesce(coalesce(site_id, `+defaultSite+`)::text, ''), false, 0
		FROM rooms ORDER BY name COLLATE "und-x-icu", room_id`); err != nil {
		return err
	}
	if a.Subjects, err = collect[Subject](ctx, db, "subjects", `
		SELECT subject_id::text, name, prefix, false, 0, coalesce(colour, 0) FROM subjects ORDER BY name COLLATE "und-x-icu", subject_id`); err != nil {
		return err
	}
	if a.Travel, err = collect[Travel](ctx, db, "site travel", `
		SELECT site_a::text, site_b::text, minutes FROM site_travel ORDER BY site_a, site_b`); err != nil {
		return err
	}
	a.Windows, err = readWindows(ctx, db, "")
	return err
}

// readWindows reads the windows of every grid, by weekday and position; gridID narrows it to one grid.
func readWindows(ctx context.Context, db Querier, gridID string) ([]TimeWindow, error) {
	return collect[TimeWindow](ctx, db, "time windows", `
		SELECT time_window_id::text, weekday, position, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI'), kind,
		       coalesce(label, ''), false, 0, 0, 0, grid_id::text
		FROM time_windows WHERE $1 = '' OR grid_id = $1::uuid ORDER BY weekday, position, grid_id`, gridID)
}

// isUnique reports a unique violation (a name another entry has).
func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// CleanRooms checks the rooms as the form does: each needs a name, and no two have the same one
// (INVALID_ARGUMENT "room_duplicate:<name>").
func CleanRooms(rooms []Room) ([]Room, error) {
	if len(rooms) > maxListItems {
		return nil, invalid("rooms")
	}
	seen := map[string]bool{}
	out := make([]Room, 0, len(rooms))
	for _, r := range rooms {
		name, ok := cleanName(r.Name, maxListName)
		if !ok {
			return nil, invalid("room_name")
		}
		if seen[fold(name)] {
			return nil, invalid("room_duplicate:" + name)
		}
		seen[fold(name)] = true
		out = append(out, Room{ID: r.ID, Name: name})
	}
	return out, nil
}

// named is the saved names of a list by ID.
func named(ctx context.Context, tx Querier, what, sql string) (map[string]string, error) {
	list, err := collect[struct{ ID, Name string }](ctx, tx, what, sql)
	out := map[string]string{}
	for _, x := range list {
		out[x.ID] = x.Name
	}
	return out, err
}

// SaveRooms replaces the rooms (CleanRooms first). A new room belongs to the first site. A room in use
// (uses.Rooms) cannot be removed (INVALID_ARGUMENT "room_in_use:<name>"); an ID that is not saved
// (any more) means the form is stale.
func SaveRooms(ctx context.Context, tx Querier, rooms []Room, uses Uses) ([]Change, error) {
	rooms, err := CleanRooms(rooms)
	if err != nil {
		return nil, err
	}
	saved, err := named(ctx, tx, "rooms", `SELECT room_id::text, name FROM rooms`)
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, r := range rooms {
		if r.ID == "" {
			continue
		}
		if _, ok := saved[r.ID]; !ok {
			return nil, ErrStale
		}
		keep[r.ID] = true
	}
	var changes []Change
	for _, id := range sortedKeys(saved) {
		if keep[id] {
			continue
		}
		if uses.Rooms[id] > 0 {
			return nil, invalid("room_in_use:" + saved[id])
		}
		if uses.All {
			return nil, ErrSomeoneElse
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rooms WHERE room_id = $1::uuid`, id); err != nil {
			return nil, fmt.Errorf("settings: removing a room: %w", err)
		}
		changes = append(changes, Change{Field: "room", Before: saved[id]})
	}
	for _, r := range rooms {
		switch {
		case r.ID == "":
			_, err = tx.Exec(ctx, `INSERT INTO rooms (name, site_id) VALUES ($1, `+defaultSite+`)`, r.Name)
			changes = append(changes, Change{Field: "room", After: r.Name})
		case saved[r.ID] != r.Name:
			_, err = tx.Exec(ctx, `UPDATE rooms SET name = $2 WHERE room_id = $1::uuid`, r.ID, r.Name)
			changes = append(changes, Change{Field: "room", Before: saved[r.ID], After: r.Name})
		}
		if isUnique(err) {
			return nil, invalid("room_duplicate:" + r.Name)
		}
		if err != nil {
			return nil, fmt.Errorf("settings: writing a room: %w", err)
		}
	}
	return changes, nil
}

// ProposePrefix is the prefix the form proposes for a subject's name: its first three letters,
// without accents, in capitals ("Robotik" → "ROB", "Ölbild" → "OLB"); shorter when the name has fewer.
func ProposePrefix(name string) string {
	var b strings.Builder
	for _, r := range accents.Replace(name) {
		r = unicode.ToUpper(r)
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
			if b.Len() == 3 {
				break
			}
		}
	}
	return b.String()
}

// accents maps the accented letters of the four languages to their base letter.
var accents = strings.NewReplacer(
	"ä", "a", "à", "a", "â", "a", "á", "a", "Ä", "A", "À", "A", "Â", "A", "Á", "A",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "É", "E", "È", "E", "Ê", "E", "Ë", "E",
	"ï", "i", "î", "i", "ì", "i", "í", "i", "Ï", "I", "Î", "I", "Ì", "I", "Í", "I",
	"ö", "o", "ô", "o", "ò", "o", "ó", "o", "Ö", "O", "Ô", "O", "Ò", "O", "Ó", "O",
	"ü", "u", "û", "u", "ù", "u", "ú", "u", "Ü", "U", "Û", "U", "Ù", "U", "Ú", "U",
	"ç", "c", "Ç", "C", "ñ", "n", "Ñ", "N",
)

func validPrefix(p string) bool {
	if len(p) != 3 {
		return false
	}
	for _, r := range p {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// CleanSubjects checks the subjects as the form does: each needs a name and a prefix of three letters
// A–Z (taken in capitals), and no two share a name or a prefix (INVALID_ARGUMENT
// "subject_duplicate:<name>", "subject_prefix_duplicate:<prefix>").
func CleanSubjects(subjects []Subject) ([]Subject, error) {
	if len(subjects) > maxListItems {
		return nil, invalid("subjects")
	}
	names, prefixes := map[string]bool{}, map[string]bool{}
	out := make([]Subject, 0, len(subjects))
	for _, s := range subjects {
		name, ok := cleanName(s.Name, maxListName)
		if !ok {
			return nil, invalid("subject_name")
		}
		prefix := strings.ToUpper(strings.TrimSpace(s.Prefix))
		if !validPrefix(prefix) {
			return nil, invalid("subject_prefix:" + name)
		}
		if names[fold(name)] {
			return nil, invalid("subject_duplicate:" + name)
		}
		if prefixes[prefix] {
			return nil, invalid("subject_prefix_duplicate:" + prefix)
		}
		names[fold(name)], prefixes[prefix] = true, true
		out = append(out, Subject{ID: s.ID, Name: name, Prefix: prefix})
	}
	return out, nil
}

// SaveSubjects replaces the subjects (CleanSubjects first). A saved subject keeps its prefix
// (INVALID_ARGUMENT "subject_prefix_fixed:<name>" for another one). Only an unused subject can be
// removed (INVALID_ARGUMENT "subject_in_use:<name>" for one in uses.Subjects), so its prefix is in no
// module code and a new subject may take it.
func SaveSubjects(ctx context.Context, tx Querier, subjects []Subject, uses Uses) ([]Change, error) {
	subjects, err := CleanSubjects(subjects)
	if err != nil {
		return nil, err
	}
	list, err := collect[Subject](ctx, tx, "subjects", `SELECT subject_id::text, name, prefix, false, 0, coalesce(colour, 0) FROM subjects`)
	if err != nil {
		return nil, err
	}
	saved := map[string]Subject{}
	ids := make([]string, 0, len(list))
	for _, s := range list {
		saved[s.ID] = s
		ids = append(ids, s.ID)
	}
	sort.Strings(ids)
	keep := map[string]bool{}
	for _, s := range subjects {
		if s.ID == "" {
			continue
		}
		old, ok := saved[s.ID]
		if !ok {
			return nil, ErrStale
		}
		if old.Prefix != s.Prefix {
			return nil, invalid("subject_prefix_fixed:" + s.Name)
		}
		keep[s.ID] = true
	}
	label := func(s Subject) string { return s.Name + " (" + s.Prefix + ")" }
	var changes []Change
	for _, id := range ids {
		if keep[id] {
			continue
		}
		if uses.Subjects[id] > 0 {
			return nil, invalid("subject_in_use:" + saved[id].Name)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM subjects WHERE subject_id = $1::uuid`, id); namedElsewhere(err) {
			return nil, invalid("subject_in_use:" + saved[id].Name) // a template of the year report names it
		} else if err != nil {
			return nil, fmt.Errorf("settings: removing a subject: %w", err)
		}
		changes = append(changes, Change{Field: "subject", Before: label(saved[id])})
	}
	for _, s := range subjects {
		switch {
		case s.ID == "":
			_, err = tx.Exec(ctx, `INSERT INTO subjects (name, prefix) VALUES ($1, $2)`, s.Name, s.Prefix)
			changes = append(changes, Change{Field: "subject", After: label(s)})
		case saved[s.ID].Name != s.Name:
			_, err = tx.Exec(ctx, `UPDATE subjects SET name = $2 WHERE subject_id = $1::uuid`, s.ID, s.Name)
			changes = append(changes, Change{Field: "subject", Before: label(saved[s.ID]), After: label(s)})
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "subjects_prefix_key" {
				return nil, invalid("subject_prefix_duplicate:" + s.Prefix)
			}
			return nil, invalid("subject_duplicate:" + s.Name)
		}
		if err != nil {
			return nil, fmt.Errorf("settings: writing a subject: %w", err)
		}
	}
	return changes, nil
}

// CleanSites checks the sites as the form does: each needs a name, and no two have the same one
// (INVALID_ARGUMENT "site_duplicate:<name>").
func CleanSites(sites []Site) ([]Site, error) {
	if len(sites) > maxListItems {
		return nil, invalid("sites")
	}
	seen := map[string]bool{}
	out := make([]Site, 0, len(sites))
	for _, s := range sites {
		name, ok := cleanName(s.Name, maxListName)
		if !ok {
			return nil, invalid("site_name")
		}
		if seen[fold(name)] {
			return nil, invalid("site_duplicate:" + name)
		}
		seen[fold(name)] = true
		out = append(out, Site{ID: s.ID, Name: name})
	}
	return out, nil
}

// siteJSON is how the audit trail stores a class's or a room's site.
func siteJSON(name, site string) string {
	b, _ := json.Marshal(struct {
		Name string `json:"name"`
		Site string `json:"site"`
	}{name, site}) // two strings always marshal
	return string(b)
}

// SaveSites replaces the sites (CleanSites first; new ones in the order given) and moves classes and
// rooms to the sites named in classes and rooms, which must be saved sites (INVALID_ARGUMENT
// "site_unknown"). A class or room without a site belongs to the first site from then on. A site in use
// cannot be removed (INVALID_ARGUMENT "site_in_use:<name>"). An unknown site, class or room ID means
// the form is stale.
func SaveSites(ctx context.Context, tx Querier, today time.Time, sites []Site, classes, rooms []Assignment) ([]Change, error) {
	sites, err := CleanSites(sites)
	if err != nil {
		return nil, err
	}
	saved, err := named(ctx, tx, "sites", `SELECT site_id::text, name FROM sites`)
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, s := range sites {
		if s.ID == "" {
			continue
		}
		if _, ok := saved[s.ID]; !ok {
			return nil, ErrStale
		}
		keep[s.ID] = true
	}
	var changes []Change
	// Renamed and new sites first, so the classes and rooms can move before a site goes.
	for _, s := range sites {
		switch {
		case s.ID == "":
			_, err = tx.Exec(ctx, `INSERT INTO sites (name) VALUES ($1)`, s.Name)
			changes = append(changes, Change{Field: "site", After: s.Name})
		case saved[s.ID] != s.Name:
			_, err = tx.Exec(ctx, `UPDATE sites SET name = $2 WHERE site_id = $1::uuid`, s.ID, s.Name)
			changes = append(changes, Change{Field: "site", Before: saved[s.ID], After: s.Name})
		}
		if isUnique(err) {
			return nil, invalid("site_duplicate:" + s.Name)
		}
		if err != nil {
			return nil, fmt.Errorf("settings: writing a site: %w", err)
		}
	}
	// Every class and room without a site starts at the first one.
	for _, table := range []string{"classes", "rooms"} {
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET site_id = `+defaultSite+` WHERE site_id IS NULL`); err != nil {
			return nil, fmt.Errorf("settings: placing the %s: %w", table, err)
		}
	}
	names := map[string]string{}
	for id := range keep {
		names[id] = saved[id]
	}
	for _, s := range sites {
		if s.ID != "" {
			names[s.ID] = s.Name
		}
	}
	for _, m := range []struct {
		field, table, key, live string
		list                    []Assignment
	}{{"class_site", "classes", "class_id", " AND x.archived_at IS NULL", classes}, {"room_site", "rooms", "room_id", "", rooms}} {
		for _, a := range m.list {
			to, ok := names[a.SiteID]
			if !ok {
				return nil, invalid("site_unknown")
			}
			var name, from, fromID string
			err := tx.QueryRow(ctx, `
				SELECT x.name, coalesce(s.name, ''), coalesce(x.site_id::text, '') FROM `+m.table+` x LEFT JOIN sites s ON s.site_id = x.site_id
				WHERE x.`+m.key+` = $1::uuid`+m.live+` FOR UPDATE OF x`, a.ID).Scan(&name, &from, &fromID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrStale // removed, or a class archived, since the form was opened
			}
			if err != nil {
				return nil, fmt.Errorf("settings: reading a site's %s: %w", m.table, err)
			}
			if a.From != "" && a.From != fromID && a.SiteID != fromID {
				return nil, ErrStale // somebody else moved it since the form was opened
			}
			if from == to {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE `+m.table+` SET site_id = $2::uuid WHERE `+m.key+` = $1::uuid`, a.ID, a.SiteID); err != nil {
				return nil, fmt.Errorf("settings: moving a %s: %w", m.table, err)
			}
			changes = append(changes, Change{Field: m.field, Before: siteJSON(name, from), After: siteJSON(name, to)})
		}
	}
	for _, id := range sortedKeys(saved) {
		if keep[id] {
			continue
		}
		// A class or room without a site belongs to the first site, so it uses that one too.
		var used bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM classes WHERE coalesce(site_id, `+defaultSite+`) = $1::uuid)
			    OR EXISTS (SELECT 1 FROM rooms WHERE coalesce(site_id, `+defaultSite+`) = $1::uuid)
			    OR EXISTS (SELECT 1 FROM time_grids WHERE site_id = $1::uuid)`,
			id).Scan(&used); err != nil {
			return nil, fmt.Errorf("settings: checking a site: %w", err)
		}
		if !used {
			if used, err = placeUsed(ctx, tx, today, "site_id", id); err != nil {
				return nil, err
			}
		}
		if used {
			return nil, invalid("site_in_use:" + saved[id])
		}
		_, err := tx.Exec(ctx, `DELETE FROM sites WHERE site_id = $1::uuid`, id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			// A record of a feature names the site (a lunch subscription).
			return nil, invalid("site_in_use:" + saved[id])
		}
		if err != nil {
			return nil, fmt.Errorf("settings: removing a site: %w", err)
		}
		changes = append(changes, Change{Field: "site", Before: saved[id]})
	}
	return changes, nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// minutes reads "HH:MM" (00:00–23:59).
func minutes(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// CleanWindows checks the grid as the form does and sorts each day by start, numbering its windows
// (Position). A window that ends before it begins, overlaps another of its day (they may touch), has
// a bad time, or a fixed block without a label refuses the save: INVALID_ARGUMENT
// "time_windows:<weekdays>" names the days to correct ("time_windows:1,3").
func CleanWindows(windows []TimeWindow) ([]TimeWindow, error) {
	byDay := map[int][]TimeWindow{}
	bad := map[int]bool{}
	for _, w := range windows {
		if w.Weekday < 1 || w.Weekday > Weekdays {
			return nil, invalid("time_windows")
		}
		w.Label = strings.Join(strings.Fields(w.Label), " ")
		start, ok1 := minutes(w.Start)
		end, ok2 := minutes(w.End)
		switch {
		case !ok1 || !ok2 || end <= start:
			bad[w.Weekday] = true
		case w.Kind == WindowModule && w.Label != "":
			bad[w.Weekday] = true
		case w.Kind == WindowFixed && (w.Label == "" || utf8.RuneCountInString(w.Label) > maxLabel || hasControl(w.Label)):
			bad[w.Weekday] = true
		case w.Kind != WindowModule && w.Kind != WindowFixed:
			return nil, invalid("time_windows")
		}
		w.InUse = false
		byDay[w.Weekday] = append(byDay[w.Weekday], w)
	}
	out := make([]TimeWindow, 0, len(windows))
	for day := 1; day <= Weekdays; day++ {
		ws := byDay[day]
		if len(ws) > MaxWindowsPerDay {
			bad[day] = true
		}
		if bad[day] {
			continue
		}
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].Start < ws[j].Start })
		// A window overlaps when it starts before the latest end so far, not only the previous one's:
		// 08:00–12:00 holds 09:00–09:30 and 10:00–11:00.
		latest := ""
		for i := range ws {
			if i > 0 && ws[i].Start < latest {
				bad[day] = true
			}
			if ws[i].End > latest {
				latest = ws[i].End
			}
			ws[i].Position = i + 1
		}
		out = append(out, ws...)
	}
	if len(bad) > 0 {
		days := make([]string, 0, len(bad))
		for day := 1; day <= Weekdays; day++ {
			if bad[day] {
				days = append(days, strconv.Itoa(day))
			}
		}
		return nil, invalid("time_windows:" + strings.Join(days, ","))
	}
	return out, nil
}

// GridJSON is the grid as the audit trail stores it before and after a change.
func GridJSON(ws []TimeWindow) string {
	type window struct {
		Weekday int    `json:"weekday"`
		Start   string `json:"start"`
		End     string `json:"end"`
		Label   string `json:"label,omitempty"`
	}
	out := make([]window, 0, len(ws))
	for _, w := range ws {
		out = append(out, window{w.Weekday, w.Start, w.End, w.Label})
	}
	b, _ := json.Marshal(out) // plain structs always marshal
	return string(b)
}

// LockWindows locks the windows of a time grid ("" is the default grid) before their uses are counted: whoever puts something into a
// window holds it FOR SHARE (HoldWindows; a coaching appointment its one window), so what is counted cannot change before the save
// commits. FOR NO KEY UPDATE lets a row that only refers to a window be written.
func LockWindows(ctx context.Context, tx Querier, gridID string) error {
	rows, err := tx.Query(ctx, `SELECT 1 FROM time_windows WHERE grid_id = coalesce(nullif($1, '')::uuid, default_time_grid_id())
		ORDER BY time_window_id FOR NO KEY UPDATE`, gridID)
	if err != nil {
		return fmt.Errorf("settings: locking the time windows: %w", err)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("settings: locking the time windows: %w", err)
	}
	return nil
}

// HoldWindows holds a time grid and its windows until the commit, for an offering or a self module that takes a window by its weekday
// and position: a save of the windows or a removal of the grid at the same time waits and then counts it, or has committed first and
// the caller's next read finds the windows as they are then. The grid comes first, as in its removal, then all its windows in the
// order of LockWindows, so two transactions never wait for each other over them.
func HoldWindows(ctx context.Context, tx Querier, gridID string) error {
	for _, sql := range []string{
		`SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR KEY SHARE`,
		`SELECT 1 FROM time_windows WHERE grid_id = $1::uuid ORDER BY time_window_id FOR SHARE`,
	} {
		if _, err := tx.Exec(ctx, sql, gridID); err != nil {
			return fmt.Errorf("settings: holding the time windows: %w", err)
		}
	}
	return nil
}

// SaveWindows replaces the weekly windows of one time grid (gridID "" is the default grid; an unknown
// one is ErrStale; CleanWindows first). An ID that is not saved (any more) means
// the form is stale. A window in use (uses.Windows) keeps its weekday, position and kind: removing,
// renumbering or fixing it is refused (windowInUse); its start and end may change. It returns the grid before
// and after.
func SaveWindows(ctx context.Context, tx Querier, gridID string, windows []TimeWindow, uses Uses) (before, after []TimeWindow, err error) {
	windows, err = CleanWindows(windows)
	if err != nil {
		return nil, nil, err
	}
	if gridID, err = resolveGrid(ctx, tx, gridID); err != nil {
		return nil, nil, err
	}
	if before, err = readWindows(ctx, tx, gridID); err != nil {
		return nil, nil, err
	}
	saved := map[string]bool{}
	for _, w := range before {
		saved[w.ID] = true
	}
	keep := map[string]TimeWindow{}
	for _, w := range windows {
		if w.ID == "" {
			continue
		}
		if _, dup := keep[w.ID]; !saved[w.ID] || dup {
			return nil, nil, ErrStale
		}
		keep[w.ID] = w
	}
	for _, w := range before {
		now, kept := keep[w.ID]
		if !kept || now.Weekday != w.Weekday || now.Position != w.Position || now.Kind != w.Kind {
			if uses.Windows[w.ID] > 0 {
				return nil, nil, windowInUse(w)
			}
			if uses.All {
				return nil, nil, ErrSomeoneElse
			}
		}
		if kept {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM time_windows WHERE time_window_id = $1::uuid`, w.ID); err != nil {
			return nil, nil, fmt.Errorf("settings: removing a time window: %w", err)
		}
	}
	for _, w := range windows {
		var label *string
		if w.Kind == WindowFixed {
			label = &w.Label
		}
		if w.ID == "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind, label, grid_id)
				VALUES ($1, $2, $3::time, $4::time, $5, $6, $7::uuid)`, w.Weekday, w.Position, w.Start, w.End, string(w.Kind), label, gridID)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE time_windows SET weekday = $2, position = $3, starts_at = $4::time, ends_at = $5::time, kind = $6, label = $7
				WHERE time_window_id = $1::uuid`, w.ID, w.Weekday, w.Position, w.Start, w.End, string(w.Kind), label)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("settings: writing a time window: %w", err)
		}
	}
	// The deferred checks run now, so a violation is this save's error, not the commit's.
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS time_windows_position_key, time_windows_no_overlap IMMEDIATE`); err != nil {
		return nil, nil, fmt.Errorf("settings: checking the time windows: %w", err)
	}
	if after, err = readWindows(ctx, tx, gridID); err != nil {
		return nil, nil, err
	}
	return before, after, nil
}

// MaxColour is the size of the palette of subject colours (REQ-CUST-ACAD-036).
const MaxColour = 12

// SetSubjectColour gives a saved subject a colour of the palette (1-12; 0 takes it away). An unknown
// subject is ErrStale (it was removed meanwhile), a colour outside 0-12 INVALID_ARGUMENT "colour". It
// returns the one audit change, field "subject_colour", before and after as {"name":…,"colour":n}; none
// when the colour stays.
func SetSubjectColour(ctx context.Context, tx Querier, subjectID string, colour int) ([]Change, error) {
	if colour < 0 || colour > MaxColour {
		return nil, invalid("colour")
	}
	var name string
	var was int
	err := tx.QueryRow(ctx, `SELECT name, coalesce(colour, 0) FROM subjects WHERE subject_id = $1::uuid FOR UPDATE`, subjectID).Scan(&name, &was)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrStale
	}
	if err != nil {
		return nil, fmt.Errorf("settings: reading a subject colour: %w", err)
	}
	if was == colour {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE subjects SET colour = nullif($2, 0) WHERE subject_id = $1::uuid`, subjectID, colour); err != nil {
		return nil, fmt.Errorf("settings: writing a subject colour: %w", err)
	}
	shown := func(c int) string {
		b, _ := json.Marshal(struct {
			Name   string `json:"name"`
			Colour int    `json:"colour"`
		}{name, c})
		return string(b)
	}
	return []Change{{Field: "subject_colour", Before: shown(was), After: shown(colour)}}, nil
}

// CleanTravel checks the travel times as the form does: two different sites, 0 (no entry) to MaxTravelMinutes minutes, and each pair
// once in either order (INVALID_ARGUMENT "site_travel" for the first two, "site_travel_duplicate" for the third). It returns the
// pairs with a time above 0, the smaller ID first.
func CleanTravel(list []Travel) ([]Travel, error) {
	if len(list) > maxListItems {
		return nil, invalid("site_travel")
	}
	seen := map[[2]string]bool{}
	out := make([]Travel, 0, len(list))
	for _, t := range list {
		if t.A == t.B || t.Minutes < 0 || t.Minutes > MaxTravelMinutes {
			return nil, invalid("site_travel")
		}
		if t.A > t.B {
			t.A, t.B = t.B, t.A
		}
		key := [2]string{t.A, t.B}
		if seen[key] {
			return nil, invalid("site_travel_duplicate")
		}
		seen[key] = true
		if t.Minutes > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

// SaveTravel replaces the travel times whole (CleanTravel first): a saved pair missing from the list or set to 0 is removed. Every site
// must be saved (INVALID_ARGUMENT "site_unknown"). One audit change per added, changed or removed pair, named by its two sites.
func SaveTravel(ctx context.Context, tx Querier, list []Travel) ([]Change, error) {
	list, err := CleanTravel(list)
	if err != nil {
		return nil, err
	}
	names, err := named(ctx, tx, "sites", `SELECT site_id::text, name FROM sites`)
	if err != nil {
		return nil, err
	}
	saved, err := collect[Travel](ctx, tx, "site travel", `SELECT site_a::text, site_b::text, minutes FROM site_travel`)
	if err != nil {
		return nil, err
	}
	was := map[[2]string]int{}
	for _, t := range saved {
		was[[2]string{t.A, t.B}] = t.Minutes
	}
	pair := func(a, b string) string { return names[a] + " – " + names[b] }
	var changes []Change
	now := map[[2]string]bool{}
	for _, t := range list {
		if names[t.A] == "" || names[t.B] == "" {
			return nil, invalid("site_unknown")
		}
		key := [2]string{t.A, t.B}
		now[key] = true
		if was[key] == t.Minutes {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO site_travel (site_a, site_b, minutes) VALUES ($1::uuid, $2::uuid, $3)
			ON CONFLICT (site_a, site_b) DO UPDATE SET minutes = excluded.minutes`, t.A, t.B, t.Minutes); err != nil {
			return nil, fmt.Errorf("settings: writing a travel time: %w", err)
		}
		changes = append(changes, Change{Field: "site_travel", Before: siteJSON(pair(t.A, t.B), strconv.Itoa(was[key])), After: siteJSON(pair(t.A, t.B), strconv.Itoa(t.Minutes))})
	}
	for _, t := range saved {
		key := [2]string{t.A, t.B}
		if now[key] {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM site_travel WHERE site_a = $1::uuid AND site_b = $2::uuid`, t.A, t.B); err != nil {
			return nil, fmt.Errorf("settings: removing a travel time: %w", err)
		}
		changes = append(changes, Change{Field: "site_travel", Before: siteJSON(pair(t.A, t.B), strconv.Itoa(t.Minutes)), After: siteJSON(pair(t.A, t.B), "0")})
	}
	return changes, nil
}
