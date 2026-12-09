package settings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// What uses the lists (slice 2A.8; UJ-17.E13, E28). byName is a Usage as a feature writes one: it
// reads the IDs of the entries it uses from the database (the feature epochs counts its offerings and
// modules the same way, internal/domain/epochs/offerings).
type byName struct {
	room, subject string
	n             int
	broken        bool
}

func (u byName) ListUses(ctx context.Context, db settings.Querier) (settings.Uses, error) {
	out := settings.Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}}
	sql := `SELECT (SELECT room_id::text FROM rooms WHERE name = $1), (SELECT subject_id::text FROM subjects WHERE name = $2),
	               (SELECT time_window_id::text FROM time_windows WHERE weekday = 1 AND position = 4)`
	if u.broken {
		sql = `SELECT no_such_column FROM rooms`
	}
	var room, subject, window string
	if err := db.QueryRow(ctx, sql, u.room, u.subject).Scan(&room, &subject, &window); err != nil {
		return settings.Uses{}, err
	}
	out.Rooms[room], out.Subjects[subject], out.Windows[window] = u.n, u.n, u.n
	return out, nil
}

func TestUsages_countAndFill(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)

	// Nothing registered (and nil): nothing is used.
	var none *settings.Usages
	a := read(t, pool)
	if err := none.Fill(ctx, pool, &a); err != nil || a.Rooms[0].InUse || a.Rooms[0].Uses != 0 {
		t.Fatalf("nil usages: %v %+v", err, a.Rooms[0])
	}

	// Two features: their counts add up.
	u := &settings.Usages{}
	u.Add(byName{room: "Werkraum", subject: "Werken", n: 2})
	u.Add(byName{room: "Werkraum", subject: "Technik", n: 1})
	if err := u.Fill(ctx, pool, &a); err != nil {
		t.Fatal(err)
	}
	uses := map[string]int{}
	for _, r := range a.Rooms {
		uses[r.Name] = r.Uses
		if r.InUse != (r.Uses > 0) {
			t.Errorf("room %+v", r)
		}
	}
	for _, x := range a.Subjects {
		uses[x.Name] = x.Uses
	}
	if uses["Werkraum"] != 3 || uses["Werken"] != 2 || uses["Technik"] != 1 || uses["Aula"] != 0 || uses["Deutsch"] != 0 {
		t.Errorf("uses %v", uses)
	}
	for _, w := range a.Windows {
		if want := w.Weekday == 1 && w.Position == 4; w.InUse != want || (want && w.Uses != 3) {
			t.Errorf("window %+v", w)
		}
	}

	// A feature that cannot count: the error, nothing filled.
	u.Add(byName{broken: true})
	if err := u.Fill(ctx, pool, &a); err == nil {
		t.Error("a broken usage counted")
	}
}

func TestLists_inUseAreKept(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	u := &settings.Usages{}
	u.Add(byName{room: "Werkraum", subject: "Werken", n: 3})
	uses, err := u.Count(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	a := read(t, pool)
	without := func(name string) (out []settings.Room) {
		for _, r := range a.Rooms {
			if r.Name != name {
				out = append(out, r)
			}
		}
		return out
	}
	if err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, without("Werkraum"), uses); return err }); !invalidAs(err, "room_in_use:Werkraum") {
		t.Errorf("removing the Werkraum: %v", err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, without("Aula"), uses); return err }); err != nil {
		t.Errorf("removing the unused Aula: %v", err)
	}
	var subjects []settings.Subject
	for _, x := range a.Subjects {
		if x.Name != "Werken" {
			subjects = append(subjects, x)
		}
	}
	if err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveSubjects(ctx, tx, subjects, uses); return err }); !invalidAs(err, "subject_in_use:Werken") {
		t.Errorf("removing Werken: %v", err)
	}

	// Monday's fourth window is in use: it is kept with its number; its time may change.
	keep := func(drop func(w settings.TimeWindow) bool, change func(w *settings.TimeWindow)) []settings.TimeWindow {
		var out []settings.TimeWindow
		for _, w := range a.Windows {
			if drop(w) {
				continue
			}
			if change != nil {
				change(&w)
			}
			out = append(out, w)
		}
		return out
	}
	monday := func(p int) func(w settings.TimeWindow) bool {
		return func(w settings.TimeWindow) bool { return w.Weekday == 1 && w.Position == p }
	}
	never := func(settings.TimeWindow) bool { return false }
	for name, list := range map[string][]settings.TimeWindow{
		"removed":    keep(monday(4), nil),
		"renumbered": keep(monday(1), nil),
		"to a block": keep(never, func(w *settings.TimeWindow) {
			if monday(4)(*w) {
				w.Kind, w.Label = settings.WindowFixed, "Coaching"
			}
		}),
		"another day": keep(never, func(w *settings.TimeWindow) {
			if monday(4)(*w) {
				w.Weekday = 2
				w.Start, w.End = "16:00", "17:00"
			}
		}),
	} {
		if err := in(t, pool, func(tx pgx.Tx) error { _, _, err := settings.SaveWindows(ctx, tx, list, uses); return err }); !invalidAs(err, "time_window_in_use:1.4") {
			t.Errorf("%s: %v", name, err)
		}
	}
	later := keep(monday(5), func(w *settings.TimeWindow) {
		if monday(4)(*w) {
			w.Start = "13:45"
		}
	})
	if err := in(t, pool, func(tx pgx.Tx) error { _, _, err := settings.SaveWindows(ctx, tx, later, uses); return err }); err != nil {
		t.Errorf("a later start and the unused fifth window removed: %v", err)
	}
}
