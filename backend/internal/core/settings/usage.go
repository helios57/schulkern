package settings

// What uses the entries of the lists (slice 2A.8; REQ-CUST-GOV-024, REQ-CUST-ACAD-006; UJ-17.E13,
// E28). Rooms, subjects and time windows are core; the offerings and modules that use them belong to
// a feature, so core declares Usage and an enabled feature implements it (ADR-24, synchronous needs).
// Without an enabled feature nothing counts as used. An entry in use is kept (integrity): it can be
// renamed or moved in time, never removed.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jackc/pgx/v5"
)

// Uses counts what uses each entry, by its ID: the offerings in a room, the modules of a subject and
// the offerings that take a time window. A missing ID is unused.
type Uses struct {
	Rooms, Subjects, Windows map[string]int
	// Grids counts the offerings and self modules of each time grid (slice 2D.10).
	Grids map[string]int
	// Sites counts what a feature keeps for a site (a line of the bus, a group of the care): such a site is not removed.
	Sites map[string]int
	// Levels counts what the staff plan keeps for a level from today on (slice 7B.2): such a level is not removed.
	Levels map[string]int
	// WindowOpen counts the offerings of each time window that a change of its time concerns: not
	// cancelled, in an epoch that is not over; WindowEnrolments the students enrolled in them (slice 2C.4).
	// Windows is the integrity count (every offering); the banner and the notices use these two.
	WindowOpen, WindowEnrolments map[string]int
}

// Usage is what a feature reports about the lists, read in the caller's transaction or pool.
type Usage interface {
	ListUses(ctx context.Context, db Querier, now time.Time) (Uses, error)
}

// WindowChange is a time window in use whose start or end changes (slice 2C.4; UJ-17.S27): it keeps its
// weekday and position (the offerings name it by them).
type WindowChange struct {
	GridID            string
	Weekday, Position int
	OldStart, OldEnd  string
	Start, End        string
}

// WindowImpact is what takes a changed window: the offerings and the students enrolled in them.
type WindowImpact struct {
	WindowChange
	Offerings, Enrolments int
}

// WindowEffects is what a feature does when a window in use changes: Impact counts what takes each
// changed window (read before the save is written, for the warning), Changed tells everyone concerned in
// the transaction of the save (old and new times; the reason stays in the audit row). Without an enabled feature
// nothing is in use, so neither runs.
type WindowEffects interface {
	Impact(ctx context.Context, db Querier, changes []WindowChange, now time.Time) ([]WindowImpact, error)
	Changed(ctx context.Context, tx Querier, changes []WindowChange, actorUserID, reason string, now time.Time) error
}

// OldTime is the time a window had before a save gave it another start or end.
type OldTime struct{ WindowID, Start, End string }

// WindowPast is what the WindowEffects of a feature also implement when its past must keep the time a window had: KeepPast runs in the transaction of the save, after
// the windows are written and before anyone is told, for every window with a new time, in use or not.
type WindowPast interface {
	KeepPast(ctx context.Context, tx Querier, old []OldTime, now time.Time) error
}

// CalendarChange is what a save of the school year and its holidays does to the days from today on.
type CalendarChange struct {
	ActorUserID string
	// Opened are days that become school days, Closed days that are none any more.
	Opened, Closed []time.Time
}

// CalendarEffects is what a feature does when school days come or go: it runs in the transaction of the save.
type CalendarEffects interface {
	// LockCalendar takes the lock under which the feature follows the school days. It runs before the save writes or locks a row: a command of
	// the feature takes it first too, then the rows of the other features.
	LockCalendar(ctx context.Context, tx pgx.Tx) error
	CalendarChanged(ctx context.Context, tx pgx.Tx, c CalendarChange, now time.Time) error
}

// AddCalendar registers a feature's CalendarEffects (feature.Registrar, while the installation starts).
func (u *Usages) AddCalendar(x CalendarEffects) { u.calendar = append(u.calendar, x) }

// LockCalendar takes the locks of the features before a save that may move school days.
func (u *Usages) LockCalendar(ctx context.Context, tx pgx.Tx) error {
	if u == nil {
		return nil
	}
	for _, x := range u.calendar {
		if err := x.LockCalendar(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

// CalendarChanged lets every registered feature follow the school days that came and went.
func (u *Usages) CalendarChanged(ctx context.Context, tx pgx.Tx, c CalendarChange, now time.Time) error {
	if u == nil || len(c.Opened)+len(c.Closed) == 0 {
		return nil
	}
	for _, x := range u.calendar {
		if err := x.CalendarChanged(ctx, tx, c, now); err != nil {
			return err
		}
	}
	return nil
}

// Usages are the Usage of the enabled features, registered once at start and read-only afterwards.
// The zero value and nil count nothing.
type Usages struct {
	list    []Usage
	effects []WindowEffects
	// calendar follow the school days.
	calendar []CalendarEffects
}

// KeepPast lets every registered feature whose WindowEffects are a WindowPast keep the past of the windows of before that have another start or end in after.
func (u *Usages) KeepPast(ctx context.Context, tx Querier, before, after []TimeWindow, now time.Time) error {
	if u == nil {
		return nil
	}
	is := map[string]TimeWindow{}
	for _, w := range after {
		is[w.ID] = w
	}
	var old []OldTime
	for _, w := range before {
		if n, ok := is[w.ID]; ok && (n.Start != w.Start || n.End != w.End) {
			old = append(old, OldTime{WindowID: w.ID, Start: w.Start, End: w.End})
		}
	}
	if len(old) == 0 {
		return nil
	}
	for _, x := range u.effects {
		if p, ok := x.(WindowPast); ok {
			if err := p.KeepPast(ctx, tx, old, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// AddEffects registers a feature's WindowEffects (feature.Registrar, while the installation starts).
func (u *Usages) AddEffects(x WindowEffects) { u.effects = append(u.effects, x) }

// Impact sums what the registered features say takes each changed window.
func (u *Usages) Impact(ctx context.Context, db Querier, changes []WindowChange, now time.Time) ([]WindowImpact, error) {
	out := make([]WindowImpact, len(changes))
	for i, c := range changes {
		out[i].WindowChange = c
	}
	if u == nil {
		return out, nil
	}
	for _, x := range u.effects {
		got, err := x.Impact(ctx, db, changes, now)
		if err != nil {
			return nil, err
		}
		for i := range got {
			out[i].Offerings += got[i].Offerings
			out[i].Enrolments += got[i].Enrolments
		}
	}
	return out, nil
}

// Changed lets every registered feature tell those concerned.
func (u *Usages) Changed(ctx context.Context, tx Querier, changes []WindowChange, actorUserID, reason string, now time.Time) error {
	if u == nil {
		return nil
	}
	for _, x := range u.effects {
		if err := x.Changed(ctx, tx, changes, actorUserID, reason, now); err != nil {
			return err
		}
	}
	return nil
}

// WindowChanges lists the windows of before whose start or end differ in after and whose time concerns
// someone (uses.WindowOpen: an offering that is not cancelled, in an epoch that is not over), in the order of before.
func WindowChanges(before, after []TimeWindow, uses Uses) []WindowChange {
	now := map[string]TimeWindow{}
	for _, w := range after {
		now[w.ID] = w
	}
	var out []WindowChange
	for _, w := range before {
		if n, ok := now[w.ID]; ok && uses.WindowOpen[w.ID] > 0 && (n.Start != w.Start || n.End != w.End) {
			out = append(out, WindowChange{GridID: w.GridID, Weekday: w.Weekday, Position: w.Position, OldStart: w.Start, OldEnd: w.End, Start: n.Start, End: n.End})
		}
	}
	return out
}

// Add registers a feature's Usage (feature.Registrar, while the installation starts).
func (u *Usages) Add(x Usage) { u.list = append(u.list, x) }

// Count sums the uses of every registered Usage.
func (u *Usages) Count(ctx context.Context, db Querier, now time.Time) (Uses, error) {
	out := Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}, Grids: map[string]int{}, Sites: map[string]int{}, Levels: map[string]int{}, WindowOpen: map[string]int{}, WindowEnrolments: map[string]int{}}
	if u == nil {
		return out, nil
	}
	for _, x := range u.list {
		got, err := x.ListUses(ctx, db, now)
		if err != nil {
			return Uses{}, err
		}
		for id, n := range got.Rooms {
			out.Rooms[id] += n
		}
		for id, n := range got.Subjects {
			out.Subjects[id] += n
		}
		for id, n := range got.Windows {
			out.Windows[id] += n
		}
		for id, n := range got.Grids {
			out.Grids[id] += n
		}
		for id, n := range got.Sites {
			out.Sites[id] += n
		}
		for id, n := range got.Levels {
			out.Levels[id] += n
		}
		for id, n := range got.WindowOpen {
			out.WindowOpen[id] += n
		}
		for id, n := range got.WindowEnrolments {
			out.WindowEnrolments[id] += n
		}
	}
	return out, nil
}

// Fill counts the uses of the rooms, subjects and time windows of a.
func (u *Usages) Fill(ctx context.Context, db Querier, a *All, now time.Time) error {
	uses, err := u.Count(ctx, db, now)
	if err != nil {
		return err
	}
	for i := range a.Rooms {
		a.Rooms[i].Uses = uses.Rooms[a.Rooms[i].ID]
		a.Rooms[i].InUse = a.Rooms[i].Uses > 0
	}
	for i := range a.Subjects {
		a.Subjects[i].Uses = uses.Subjects[a.Subjects[i].ID]
		a.Subjects[i].InUse = a.Subjects[i].Uses > 0
	}
	for i := range a.Grids {
		a.Grids[i].Uses = uses.Grids[a.Grids[i].ID]
		a.Grids[i].InUse = a.Grids[i].Uses > 0
	}
	for i := range a.Sites {
		a.Sites[i].InUse = a.Sites[i].InUse || uses.Sites[a.Sites[i].ID] > 0
	}
	for i := range a.Windows {
		a.Windows[i].Uses = uses.Windows[a.Windows[i].ID]
		a.Windows[i].InUse = a.Windows[i].Uses > 0
		a.Windows[i].OpenUses = uses.WindowOpen[a.Windows[i].ID]
		a.Windows[i].Enrolments = uses.WindowEnrolments[a.Windows[i].ID]
	}
	return nil
}

// KeepSites refuses a save that removes a site a feature still uses (INVALID_ARGUMENT "site_in_use:<name>"); SaveSites itself looks at the
// classes, rooms and time grids.
func (u *Usages) KeepSites(ctx context.Context, tx Querier, sites []Site, now time.Time) error {
	uses, err := u.Count(ctx, tx, now)
	if err != nil || len(uses.Sites) == 0 {
		return err
	}
	saved, err := named(ctx, tx, "sites", `SELECT site_id::text, name FROM sites`)
	if err != nil {
		return err
	}
	for _, id := range sortedKeys(saved) {
		if uses.Sites[id] > 0 && !slices.ContainsFunc(sites, func(s Site) bool { return s.ID == id }) {
			return invalid("site_in_use:" + saved[id])
		}
	}
	return nil
}

// KeepLevels refuses a save that removes a level the staff plan names (INVALID_ARGUMENT "level_in_plan:<name>"); SaveLevels itself looks at the
// time grids and the students.
func (u *Usages) KeepLevels(ctx context.Context, tx Querier, levels []Level, now time.Time) error {
	uses, err := u.Count(ctx, tx, now)
	if err != nil || len(uses.Levels) == 0 {
		return err
	}
	saved, err := named(ctx, tx, "levels", `SELECT level_id::text, name FROM school_levels`)
	if err != nil {
		return err
	}
	for _, id := range sortedKeys(saved) {
		if uses.Levels[id] > 0 && !slices.ContainsFunc(levels, func(l Level) bool { return l.ID == id }) {
			return invalid("level_in_plan:" + saved[id])
		}
	}
	return nil
}

// windowInUse refuses a save that removes or renumbers a window in use: the offerings name it by its
// weekday and position (INVALID_ARGUMENT "time_window_in_use:<weekday>.<position>").
func windowInUse(w TimeWindow) error {
	return invalid("time_window_in_use:" + strconv.Itoa(w.Weekday) + "." + strconv.Itoa(w.Position))
}

// namedElsewhere reports whether a removal failed because a row of a feature names the entry, such as a level or a site that a
// template of reports is for: the entry is kept, whether the feature is on or off.
func namedElsewhere(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}
