package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

func (u byName) ListUses(ctx context.Context, db settings.Querier, _ time.Time) (settings.Uses, error) {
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

// bySite is a feature that uses one site (the lines of the bus name the site they drive to).
type bySite string

func (id bySite) ListUses(context.Context, settings.Querier, time.Time) (settings.Uses, error) {
	return settings.Uses{Sites: map[string]int{string(id): 1}}, nil
}

func TestUsages_countAndFill(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)

	// Nothing registered (and nil): nothing is used.
	var none *settings.Usages
	a := read(t, pool)
	if err := none.Fill(ctx, pool, &a, time.Time{}); err != nil || a.Rooms[0].InUse || a.Rooms[0].Uses != 0 {
		t.Fatalf("nil usages: %v %+v", err, a.Rooms[0])
	}

	// Two features: their counts add up.
	u := &settings.Usages{}
	u.Add(byName{room: "Werkraum", subject: "Werken", n: 2})
	u.Add(byName{room: "Werkraum", subject: "Technik", n: 1})
	if err := u.Fill(ctx, pool, &a, time.Time{}); err != nil {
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

	// A site a feature uses is not taken off the list; one nobody uses is, and a new one comes.
	// The first site of a school is the one of every class without a site, so it is in use whatever the features say; the other two show what they say.
	var first, used, free string
	for _, site := range []struct {
		name string
		id   *string
	}{{"Lernwil", &first}, {"Spielhausen", &used}, {"Waldwil", &free}} {
		if err := pool.QueryRow(ctx, `INSERT INTO sites (name) VALUES ($1) RETURNING site_id::text`, site.name).Scan(site.id); err != nil {
			t.Fatal(err)
		}
	}
	u.Add(bySite(used))
	if err := u.KeepSites(ctx, pool, []settings.Site{{ID: first}, {ID: used}, {Name: "Neu"}}, time.Time{}); err != nil {
		t.Errorf("without the site nobody uses: %v", err)
	}
	if err := u.KeepSites(ctx, pool, []settings.Site{{ID: first}, {ID: free}}, time.Time{}); err == nil || !strings.Contains(err.Error(), "site_in_use:Spielhausen") {
		t.Errorf("without the site in use: %v", err)
	}
	a = read(t, pool)
	if err := u.Fill(ctx, pool, &a, time.Time{}); err != nil {
		t.Fatal(err)
	}
	inUse := map[string]bool{}
	for _, x := range a.Sites {
		inUse[x.Name] = x.InUse
	}
	if len(inUse) != 3 || !inUse["Lernwil"] || !inUse["Spielhausen"] || inUse["Waldwil"] {
		t.Errorf("the sites in use: %v", inUse)
	}

	// A feature that cannot count: the error, nothing filled.
	u.Add(byName{broken: true})
	if err := u.Fill(ctx, pool, &a, time.Time{}); err == nil {
		t.Error("a broken usage counted")
	}
}

func TestLists_inUseAreKept(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	u := &settings.Usages{}
	u.Add(byName{room: "Werkraum", subject: "Werken", n: 3})
	uses, err := u.Count(ctx, pool, time.Time{})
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
		if err := in(t, pool, func(tx pgx.Tx) error { _, _, err := settings.SaveWindows(ctx, tx, "", list, uses); return err }); !invalidAs(err, "time_window_in_use:1.4") {
			t.Errorf("%s: %v", name, err)
		}
	}
	later := keep(monday(5), func(w *settings.TimeWindow) {
		if monday(4)(*w) {
			w.Start = "13:45"
		}
	})
	if err := in(t, pool, func(tx pgx.Tx) error { _, _, err := settings.SaveWindows(ctx, tx, "", later, uses); return err }); err != nil {
		t.Errorf("a later start and the unused fifth window removed: %v", err)
	}
}

// effects is a feature's WindowEffects: it counts n offerings for each change and records who was told.
type effects struct {
	n      int
	broken error
	told   int
}

func (e *effects) Impact(_ context.Context, _ settings.Querier, changes []settings.WindowChange, _ time.Time) ([]settings.WindowImpact, error) {
	if e.broken != nil {
		return nil, e.broken
	}
	out := make([]settings.WindowImpact, len(changes))
	for i := range changes {
		out[i].Offerings, out[i].Enrolments = e.n, 2*e.n
	}
	return out, nil
}

func (e *effects) Changed(_ context.Context, _ settings.Querier, changes []settings.WindowChange, _, _ string, _ time.Time) error {
	e.told += len(changes)
	return e.broken
}

// A window in use whose start or end differs is a change (UJ-17.S27); the features' effects add up.
func TestUsages_windowChanges(t *testing.T) {
	before := []settings.TimeWindow{{ID: "a", Weekday: 1, Position: 4, Start: "13:30", End: "14:30"}, {ID: "b", Weekday: 1, Position: 5, Start: "14:45", End: "15:45"}}
	after := []settings.TimeWindow{{ID: "a", Weekday: 1, Position: 4, Start: "13:45", End: "14:30"}, {ID: "b", Weekday: 1, Position: 5, Start: "15:00", End: "15:45"}}
	// A window used only by cancelled offerings or offerings of ended epochs concerns nobody: no warning.
	if got := settings.WindowChanges(before, after, settings.Uses{Windows: map[string]int{"a": 2, "b": 1}, WindowOpen: map[string]int{}}); len(got) != 0 {
		t.Fatalf("closed uses only: %v", got)
	}
	got := settings.WindowChanges(before, after, settings.Uses{Windows: map[string]int{"a": 2, "b": 1}, WindowOpen: map[string]int{"a": 1}})
	if len(got) != 1 || got[0].OldStart != "13:30" || got[0].Start != "13:45" || got[0].Position != 4 {
		t.Fatalf("changes: %v", got)
	}
	var none *settings.Usages
	if out, err := none.Impact(context.Background(), nil, got, time.Time{}); err != nil || len(out) != 1 || out[0].Offerings != 0 {
		t.Fatalf("no features: %v %v", out, err)
	}
	if err := none.Changed(context.Background(), nil, got, "", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	one, two := &effects{n: 1}, &effects{n: 2}
	u := &settings.Usages{}
	u.AddEffects(one)
	u.AddEffects(two)
	out, err := u.Impact(context.Background(), nil, got, time.Time{})
	if err != nil || out[0].Offerings != 3 || out[0].Enrolments != 6 {
		t.Fatalf("two features: %v %v", out, err)
	}
	if err := u.Changed(context.Background(), nil, got, "", "r", time.Time{}); err != nil || one.told != 1 || two.told != 1 {
		t.Fatalf("told: %v", err)
	}
	two.broken = errors.New("down")
	if _, err := u.Impact(context.Background(), nil, got, time.Time{}); err == nil {
		t.Error("a failing feature")
	}
	if err := u.Changed(context.Background(), nil, got, "", "r", time.Time{}); err == nil {
		t.Error("a failing feature tells")
	}
}

// kept is a WindowPast that records what it is given; its other effects are not called.
type kept struct {
	settings.WindowEffects
	old []settings.OldTime
	err error
}

func (k *kept) KeepPast(_ context.Context, _ settings.Querier, old []settings.OldTime, _ time.Time) error {
	k.old = append(k.old, old...)
	return k.err
}

// The past of a window is kept for each one with another start or end, in use or not: not for a removed, a new, a renumbered or a
// moved one with the same time, and nothing is asked when no time changes.
func TestUsages_keepPast(t *testing.T) {
	ctx := context.Background()
	window := func(id string, weekday, position int, start, end string) settings.TimeWindow {
		return settings.TimeWindow{ID: id, Weekday: weekday, Position: position, Start: start, End: end}
	}
	before := []settings.TimeWindow{window("a", 1, 1, "08:00", "09:00"), window("b", 1, 2, "09:00", "10:00"), window("c", 1, 3, "10:00", "11:00"), window("d", 1, 4, "11:00", "12:00")}
	after := []settings.TimeWindow{window("a", 1, 1, "08:15", "09:00"), window("b", 1, 2, "09:00", "09:45"), window("d", 1, 3, "11:00", "12:00"), window("e", 2, 1, "08:00", "09:00")}
	k := &kept{}
	u := &settings.Usages{}
	u.AddEffects(struct{ settings.WindowEffects }{}) // one without a past of its own
	u.AddEffects(k)
	if err := u.KeepPast(ctx, nil, before, before, time.Time{}); err != nil || k.old != nil {
		t.Fatalf("nothing changed: %v %v", k.old, err)
	}
	if err := u.KeepPast(ctx, nil, before, after, time.Time{}); err != nil || len(k.old) != 2 ||
		k.old[0] != (settings.OldTime{WindowID: "a", Start: "08:00", End: "09:00"}) || k.old[1] != (settings.OldTime{WindowID: "b", Start: "09:00", End: "10:00"}) {
		t.Errorf("the old times: %v %v", k.old, err)
	}
	k.err = errors.New("boom")
	if err := u.KeepPast(ctx, nil, before, after, time.Time{}); err == nil {
		t.Error("a failing feature is swallowed")
	}
	if err := (*settings.Usages)(nil).KeepPast(ctx, nil, before, after, time.Time{}); err != nil {
		t.Errorf("no usages: %v", err)
	}
}

// A level or a site that a feature names, such as a template of the year report, is kept, whether the feature is on or off.
func TestNamedElsewhere(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	run := func(f func(pgx.Tx) error) error { return in(t, pool, f) }
	// Lernwil first: classes without a site belong to the first one.
	if _, err := pool.Exec(ctx, `INSERT INTO sites (name) VALUES ('Lernwil')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		WITH other AS (INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id)
		INSERT INTO year_report_templates (academic_year_id, level_id, site_id, title, language, opens_on, created_at, updated_at)
		SELECT (SELECT academic_year_id FROM academic_years LIMIT 1), (SELECT level_id FROM school_levels WHERE name = 'Primarschule'), site_id, 'Jahresbericht', 'de-CH',
		       '2027-05-03', '2027-01-11', '2027-01-11' FROM other`); err != nil {
		t.Fatal(err)
	}
	if err := run(func(tx pgx.Tx) error { _, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), nil); return err }); !invalidAs(err, "level_used:Primarschule") {
		t.Errorf("the level: %v", err)
	}
	var keep []settings.Site
	for _, s := range read(t, pool).Sites {
		if s.Name != "Spielhausen" {
			keep = append(keep, s)
		}
	}
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), keep, nil, nil)
		return err
	}); !invalidAs(err, "site_in_use:Spielhausen") {
		t.Errorf("the site: %v", err)
	}
}

type calendarBy func(c settings.CalendarChange) error

func (f calendarBy) LockCalendar(context.Context, pgx.Tx) error {
	return f(settings.CalendarChange{ActorUserID: "lock"})
}

func (f calendarBy) CalendarChanged(_ context.Context, _ pgx.Tx, c settings.CalendarChange, _ time.Time) error {
	return f(c)
}

// Every feature follows the days that open or close; the first that fails stops the save, and a save that moves no day asks nobody.
func TestUsages_calendarChanged(t *testing.T) {
	ctx, day := context.Background(), []time.Time{time.Date(2027, 5, 17, 0, 0, 0, 0, time.UTC)}
	var none *settings.Usages
	if err := none.CalendarChanged(ctx, nil, settings.CalendarChange{Opened: day}, time.Time{}); err != nil {
		t.Errorf("without features: %v", err)
	}
	asked, fail := 0, errors.New("no answer")
	u := &settings.Usages{}
	u.AddCalendar(calendarBy(func(settings.CalendarChange) error { asked++; return nil }))
	u.AddCalendar(calendarBy(func(settings.CalendarChange) error { asked++; return fail }))
	u.AddCalendar(calendarBy(func(settings.CalendarChange) error { asked++; return nil }))
	if err := errors.Join(none.LockCalendar(ctx, nil), (&settings.Usages{}).LockCalendar(ctx, nil)); err != nil {
		t.Errorf("without features: %v", err)
	}
	if err := u.LockCalendar(ctx, nil); !errors.Is(err, fail) || asked != 2 {
		t.Errorf("a lock that fails: %v, %d asked", err, asked)
	}
	asked = 0
	if err := u.CalendarChanged(ctx, nil, settings.CalendarChange{}, time.Time{}); err != nil || asked != 0 {
		t.Errorf("no day moves: %v, %d asked", err, asked)
	}
	if err := u.CalendarChanged(ctx, nil, settings.CalendarChange{Closed: day}, time.Time{}); !errors.Is(err, fail) || asked != 2 {
		t.Errorf("one fails: %v, %d asked", err, asked)
	}
}
