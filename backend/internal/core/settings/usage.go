package settings

// What uses the entries of the lists (slice 2A.8; REQ-CUST-GOV-024, REQ-CUST-ACAD-006; UJ-17.E13,
// E28). Rooms, subjects and time windows are core; the offerings and modules that use them belong to
// a feature, so core declares Usage and an enabled feature implements it (ADR-24, synchronous needs).
// Without an enabled feature nothing counts as used. An entry in use is kept (integrity): it can be
// renamed or moved in time, never removed.

import (
	"context"
	"strconv"
)

// Uses counts what uses each entry, by its ID: the offerings in a room, the modules of a subject and
// the offerings that take a time window. A missing ID is unused.
type Uses struct {
	Rooms, Subjects, Windows map[string]int
}

// Usage is what a feature reports about the lists, read in the caller's transaction or pool.
type Usage interface {
	ListUses(ctx context.Context, db Querier) (Uses, error)
}

// Usages are the Usage of the enabled features, registered once at start and read-only afterwards.
// The zero value and nil count nothing.
type Usages struct {
	list []Usage
}

// Add registers a feature's Usage (feature.Registrar, while the installation starts).
func (u *Usages) Add(x Usage) { u.list = append(u.list, x) }

// Count sums the uses of every registered Usage.
func (u *Usages) Count(ctx context.Context, db Querier) (Uses, error) {
	out := Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}}
	if u == nil {
		return out, nil
	}
	for _, x := range u.list {
		got, err := x.ListUses(ctx, db)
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
	}
	return out, nil
}

// Fill counts the uses of the rooms, subjects and time windows of a.
func (u *Usages) Fill(ctx context.Context, db Querier, a *All) error {
	uses, err := u.Count(ctx, db)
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
	for i := range a.Windows {
		a.Windows[i].Uses = uses.Windows[a.Windows[i].ID]
		a.Windows[i].InUse = a.Windows[i].Uses > 0
	}
	return nil
}

// windowInUse refuses a save that removes or renumbers a window in use: the offerings name it by its
// weekday and position (INVALID_ARGUMENT "time_window_in_use:<weekday>.<position>").
func windowInUse(w TimeWindow) error {
	return invalid("time_window_in_use:" + strconv.Itoa(w.Weekday) + "." + strconv.Itoa(w.Position))
}
