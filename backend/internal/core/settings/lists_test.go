package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The lists of slice 1B.2 (UJ-17.S24, S50, S51, S62, E10), written through the package as the RPC
// service and the seed do.

// in runs f in a transaction that commits when f returns nil.
func in(t *testing.T, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	t.Helper()
	return pgx.BeginFunc(context.Background(), pool, f)
}

func read(t *testing.T, pool *pgxpool.Pool) settings.All {
	t.Helper()
	a, err := settings.Read(context.Background(), pool, day(2027, 1, 11))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func invalidAs(err error, field string) bool {
	return errors.Is(err, settings.ErrInvalid) && strings.HasSuffix(err.Error(), ": "+field)
}

func TestLists_theSeed(t *testing.T) {
	a := read(t, testfx.NewPool(t))
	if len(a.Sites) != 0 || len(a.Rooms) != len(seed.Rooms) || len(a.Subjects) != len(seed.Subjects) || len(a.Windows) != len(seed.Windows()) {
		t.Fatalf("%d sites, %d rooms, %d subjects, %d windows", len(a.Sites), len(a.Rooms), len(a.Subjects), len(a.Windows))
	}
	for i, r := range a.Rooms {
		if r.Name != seed.Rooms[i] || r.SiteID != "" || r.InUse {
			t.Fatalf("room %d: %+v", i, r)
		}
	}
	w := a.Windows[len(a.Windows)-1]
	if w.Weekday != 5 || w.Position != 3 || w.Start != "11:00" || w.End != "11:45" || w.Kind != settings.WindowFixed || w.Label != seed.CoachingLabel {
		t.Fatalf("Friday's coaching %+v", w)
	}
}

func TestRooms_writeAndRefuse(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	saved := read(t, pool).Rooms
	keep := []settings.Room{{ID: saved[0].ID, Name: "Aula gross"}, {Name: "Atelier"}}
	var changes []settings.Change
	if err := in(t, pool, func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveRooms(ctx, tx, keep, settings.Uses{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(changes) != len(saved)+1 || changes[len(changes)-1] != (settings.Change{Field: "room", After: "Atelier"}) {
		t.Fatalf("changes %v", changes)
	}
	if got := read(t, pool).Rooms; len(got) != 2 || got[0].Name != "Atelier" || got[1].Name != "Aula gross" {
		t.Fatalf("rooms %+v", got)
	}
	for field, rooms := range map[string][]settings.Room{
		"room_name":              {{Name: "a\tb\x01"}},
		"room_duplicate:ATELIER": {{Name: "Atelier"}, {Name: "ATELIER"}},
		"rooms":                  make([]settings.Room, 201),
	} {
		err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, rooms, settings.Uses{}); return err })
		if !invalidAs(err, field) {
			t.Fatalf("%s: %v", field, err)
		}
	}
	err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveRooms(ctx, tx, []settings.Room{{ID: "00000000-0000-4000-8000-000000000001", Name: "X"}}, settings.Uses{})
		return err
	})
	if !errors.Is(err, settings.ErrStale) {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestSubjects_writeAndRefuse(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	saved := read(t, pool).Subjects
	list := append([]settings.Subject{}, saved...)
	list[0].Name = "Deutsch und Literatur"
	list = append(list, settings.Subject{Name: "Robotik", Prefix: "rob"})
	var changes []settings.Change
	if err := in(t, pool, func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveSubjects(ctx, tx, list, settings.Uses{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[0].Before != "Deutsch (DEU)" || changes[0].After != "Deutsch und Literatur (DEU)" || changes[1].After != "Robotik (ROB)" {
		t.Fatalf("changes %v", changes)
	}
	for field, subjects := range map[string][]settings.Subject{
		"subject_name":                 {{Name: "", Prefix: "ABC"}},
		"subject_prefix:Musik":         {{Name: "Musik", Prefix: "MÜS"}},
		"subject_duplicate:musik":      {{Name: "Musik", Prefix: "MUS"}, {Name: "musik", Prefix: "MUK"}},
		"subject_prefix_duplicate:MUS": {{Name: "Musik", Prefix: "MUS"}, {Name: "Musical", Prefix: "mus"}},
		"subjects":                     make([]settings.Subject, 201),
	} {
		err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveSubjects(ctx, tx, subjects, settings.Uses{}); return err })
		if !invalidAs(err, field) {
			t.Fatalf("%s: %v", field, err)
		}
	}
	all := read(t, pool).Subjects
	// The prefix of a removed subject is taken by the table's unique key in the same save.
	reuse := append([]settings.Subject{}, all[1:]...)
	reuse = append(reuse, settings.Subject{Name: "Neu", Prefix: all[0].Prefix})
	if err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveSubjects(ctx, tx, reuse, settings.Uses{}); return err }); err != nil {
		t.Fatalf("reuse after removal: %v", err)
	}
	// A new name another subject has in the table (a swap) is refused at the name.
	cur := read(t, pool).Subjects
	swap := []settings.Subject{{ID: cur[0].ID, Name: cur[1].Name, Prefix: cur[0].Prefix}, {ID: cur[1].ID, Name: cur[0].Name, Prefix: cur[1].Prefix}}
	err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveSubjects(ctx, tx, swap, settings.Uses{}); return err })
	if !invalidAs(err, "subject_duplicate:"+cur[1].Name) {
		t.Fatalf("swap: %v", err)
	}
	err = in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSubjects(ctx, tx, []settings.Subject{{ID: "00000000-0000-4000-8000-000000000001", Name: "X", Prefix: "XXX"}}, settings.Uses{})
		return err
	})
	if !errors.Is(err, settings.ErrStale) {
		t.Fatalf("unknown id: %v", err)
	}
	for name, want := range map[string]string{"Robotik": "ROB", "Ökologie": "OKO", "Ça va": "CAV", "3D": "D", "": ""} {
		if got := settings.ProposePrefix(name); got != want {
			t.Errorf("ProposePrefix(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSites_placeMoveAndRemove(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{Name: "Nord"}, {Name: "Ost"}}, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	a := read(t, pool)
	nord, ost := a.Sites[0], a.Sites[1]
	if !nord.InUse || ost.InUse || a.Rooms[0].SiteID != nord.ID {
		t.Fatalf("%+v %+v", a.Sites, a.Rooms[0])
	}
	// A room added later belongs to the first site.
	rooms := append([]settings.Room{}, a.Rooms...)
	rooms = append(rooms, settings.Room{Name: "Neu"})
	if err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, rooms, settings.Uses{}); return err }); err != nil {
		t.Fatal(err)
	}
	for _, r := range read(t, pool).Rooms {
		if r.SiteID != nord.ID {
			t.Fatalf("room %+v", r)
		}
	}
	room := a.Rooms[0]
	var changes []settings.Change
	err := in(t, pool, func(tx pgx.Tx) (err error) {
		changes, err = settings.SaveSites(ctx, tx, testfx.FixtureStart(), a.Sites, nil, []settings.Assignment{{ID: room.ID, SiteID: ost.ID}, {ID: a.Rooms[1].ID, SiteID: nord.ID}})
		return err
	})
	if err != nil || len(changes) != 1 || changes[0].Field != "room_site" {
		t.Fatalf("moved: %v %v", changes, err)
	}
	// A swap of two names collides in the table; a removed site that is in use is refused.
	swap := []settings.Site{{ID: nord.ID, Name: ost.Name}, {ID: ost.ID, Name: nord.Name}}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), swap, nil, nil)
		return err
	}); !invalidAs(err, "site_duplicate:Ost") {
		t.Fatalf("swap: %v", err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{nord}, nil, nil)
		return err
	}); !invalidAs(err, "site_in_use:Ost") {
		t.Fatalf("in use: %v", err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{ID: "00000000-0000-4000-8000-000000000001", Name: "X"}}, nil, nil)
		return err
	}); !errors.Is(err, settings.ErrStale) {
		t.Fatalf("unknown id: %v", err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), make([]settings.Site, 201), nil, nil)
		return err
	}); !invalidAs(err, "sites") {
		t.Fatalf("too many: %v", err)
	}
}

func TestWindows_cleanAndSave(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	mod := func(day int, start, end string) settings.TimeWindow {
		return settings.TimeWindow{Weekday: day, Start: start, End: end, Kind: settings.WindowModule}
	}
	got, err := settings.CleanWindows([]settings.TimeWindow{mod(2, "10:00", "11:00"), mod(2, "08:00", "09:00"),
		{Weekday: 2, Start: "09:00", End: "09:30", Kind: settings.WindowFixed, Label: "  Pause  "}})
	if err != nil || got[0].Start != "08:00" || got[1].Label != "Pause" || got[1].Position != 2 || got[2].Position != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	for field, ws := range map[string][]settings.TimeWindow{
		"time_windows:1":   {mod(1, "24:00", "25:00")},
		"time_windows:2,5": {mod(2, "09:00", "09:00"), mod(5, "aa:bb", "09:00")},
		"time_windows:3":   {{Weekday: 3, Start: "08:00", End: "09:00", Kind: settings.WindowFixed, Label: strings.Repeat("x", 41)}},
		"time_windows":     {{Weekday: 1, Start: "08:00", End: "09:00", Kind: "OTHER"}},
	} {
		if _, err := settings.CleanWindows(ws); !invalidAs(err, field) {
			t.Fatalf("%s: %v", field, err)
		}
	}
	var before, after []settings.TimeWindow
	if err := in(t, pool, func(tx pgx.Tx) (err error) {
		before, after, err = settings.SaveWindows(ctx, tx, "", []settings.TimeWindow{mod(1, "08:00", "09:00")}, settings.Uses{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(before) != len(seed.Windows()) || len(after) != 1 || settings.GridJSON(after) != `[{"weekday":1,"start":"08:00","end":"09:00"}]` {
		t.Fatalf("before %d, after %s", len(before), settings.GridJSON(after))
	}
	// The table refuses an overlap itself, should a write ever bypass the check.
	if _, err := pool.Exec(ctx, `INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind) VALUES (1, 2, '08:30', '09:30', 'MODULE')`); err == nil {
		t.Fatal("the table took an overlapping window")
	}
}

// plant makes every op on table fail inside the clone until the test ends: the database's own error,
// no mock.
func plant(t *testing.T, pool *pgxpool.Pool, table, op string) func() {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION planted_failure()`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			t.Fatal(err)
		}
	}
}

// A failing write or read of the database is an error of its own, never taken for a refusal.
func TestLists_databaseErrors(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	saved := read(t, pool)
	var basis string
	if err := pool.QueryRow(ctx, `SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`).Scan(&basis); err != nil {
		t.Fatal(err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{Name: "Nord"}, {Name: "Ost"}, {Name: "Süd"}}, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sites := read(t, pool).Sites
	renamedRoom := append([]settings.Room{}, saved.Rooms...)
	renamedRoom[0].Name = "Neu"
	renamedSubject := append([]settings.Subject{}, saved.Subjects...)
	renamedSubject[0].Name = "Neu"
	mod := settings.TimeWindow{Weekday: 1, Start: "07:00", End: "07:30", Kind: settings.WindowModule}
	moved := append([]settings.TimeWindow{}, saved.Windows...)
	moved[0].Start = "08:15"
	for _, c := range []struct {
		table, op string
		run       func(pgx.Tx) error
	}{
		{"rooms", "DELETE", func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, nil, settings.Uses{}); return err }},
		{"rooms", "INSERT", func(tx pgx.Tx) error {
			_, err := settings.SaveRooms(ctx, tx, append(saved.Rooms, settings.Room{Name: "X"}), settings.Uses{})
			return err
		}},
		{"rooms", "UPDATE", func(tx pgx.Tx) error { _, err := settings.SaveRooms(ctx, tx, renamedRoom, settings.Uses{}); return err }},
		{"subjects", "DELETE", func(tx pgx.Tx) error { _, err := settings.SaveSubjects(ctx, tx, nil, settings.Uses{}); return err }},
		{"subjects", "INSERT", func(tx pgx.Tx) error {
			_, err := settings.SaveSubjects(ctx, tx, append(saved.Subjects, settings.Subject{Name: "X", Prefix: "XXX"}), settings.Uses{})
			return err
		}},
		{"subjects", "UPDATE", func(tx pgx.Tx) error {
			_, err := settings.SaveSubjects(ctx, tx, renamedSubject, settings.Uses{})
			return err
		}},
		{"sites", "INSERT", func(tx pgx.Tx) error {
			_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), append(sites, settings.Site{Name: "West"}), nil, nil)
			return err
		}},
		{"sites", "UPDATE", func(tx pgx.Tx) error {
			_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{ID: sites[0].ID, Name: "Anders"}, sites[1], sites[2]}, nil, nil)
			return err
		}},
		{"sites", "DELETE", func(tx pgx.Tx) error {
			_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), sites[:2], nil, nil)
			return err
		}},
		{"classes", "UPDATE", func(tx pgx.Tx) error {
			_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), sites, []settings.Assignment{{ID: basis, SiteID: sites[1].ID}}, nil)
			return err
		}},
		{"time_windows", "DELETE", func(tx pgx.Tx) error {
			_, _, err := settings.SaveWindows(ctx, tx, "", nil, settings.Uses{})
			return err
		}},
		{"time_windows", "INSERT", func(tx pgx.Tx) error {
			_, _, err := settings.SaveWindows(ctx, tx, "", append(saved.Windows, mod), settings.Uses{})
			return err
		}},
		{"time_windows", "UPDATE", func(tx pgx.Tx) error {
			_, _, err := settings.SaveWindows(ctx, tx, "", moved, settings.Uses{})
			return err
		}},
	} {
		undo := plant(t, pool, c.table, c.op)
		err := in(t, pool, c.run)
		undo()
		if err == nil || errors.Is(err, settings.ErrInvalid) || errors.Is(err, settings.ErrStale) || !strings.Contains(err.Error(), "planted") {
			t.Fatalf("%s %s: %v", c.op, c.table, err)
		}
	}
	// A list that cannot be read fails the read of all settings.
	for _, table := range []string{"sites", "rooms", "subjects", "time_windows"} {
		err := in(t, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone`); err != nil {
				return err
			}
			_, err := settings.Read(ctx, tx, day(2027, 1, 11))
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "reading the") {
			t.Fatalf("%s: %v", table, err)
		}
	}
}

// A window inside a long one overlaps it, even when the window before it ends earlier:
// 08:00–12:00 holds 09:00–09:30 and 10:00–11:00.
func TestWindows_nestedWindowOverlaps(t *testing.T) {
	nested := []settings.TimeWindow{
		{Weekday: 2, Start: "08:00", End: "12:00", Kind: settings.WindowModule},
		{Weekday: 2, Start: "09:00", End: "09:30", Kind: settings.WindowModule},
		{Weekday: 2, Start: "10:00", End: "11:00", Kind: settings.WindowModule},
	}
	if _, err := settings.CleanWindows(nested); !invalidAs(err, "time_windows:2") {
		t.Fatalf("nested: %v", err)
	}
	pool := testfx.NewPool(t)
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, _, err := settings.SaveWindows(context.Background(), tx, "", nested, settings.Uses{})
		return err
	}); !invalidAs(err, "time_windows:2") {
		t.Fatalf("saved nested: %v", err)
	}
}

// Classes and rooms without a site belong to the first site: it is in use and cannot be removed.
func TestSites_firstSiteUsedByClassesWithoutOne(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	// Sites written past the package (as an older binary or an import leaves them): no class has one.
	var first, second string
	if err := pool.QueryRow(ctx, `INSERT INTO sites (name) VALUES ('Nord') RETURNING site_id::text`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO sites (name) VALUES ('Ost') RETURNING site_id::text`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	a := read(t, pool)
	if len(a.Sites) != 2 || !a.Sites[0].InUse || a.Sites[1].InUse {
		t.Fatalf("sites %+v: the first is used by the classes without a site", a.Sites)
	}
	err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{ID: second, Name: "Ost"}}, nil, nil)
		return err
	})
	if !invalidAs(err, "site_in_use:Nord") {
		t.Fatalf("removing the first site: %v", err)
	}
	var unplaced int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM classes WHERE site_id IS NULL`).Scan(&unplaced); err != nil || unplaced == 0 {
		t.Fatalf("the refused save changed the classes: %d, %v", unplaced, err)
	}
}

// UJ-17.S63, E31: a colour 1-12 or none; another value is INVALID_ARGUMENT, an unknown subject stale,
// the same colour no change; a closed database is an error.
func TestSetSubjectColour_writeAndRefuse(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	id := read(t, pool).Subjects[0].ID
	var changes []settings.Change
	if err := in(t, pool, func(tx pgx.Tx) (err error) {
		changes, err = settings.SetSubjectColour(ctx, tx, id, 12)
		return err
	}); err != nil || len(changes) != 1 || changes[0].Field != "subject_colour" || !strings.Contains(changes[0].After, `"colour":12`) {
		t.Fatalf("set: %v %+v", err, changes)
	}
	if got := read(t, pool).Subjects[0].Colour; got != 12 {
		t.Fatalf("colour %d", got)
	}
	for _, c := range []struct {
		id     string
		colour int
		check  func(error) bool
	}{
		{id, 13, func(err error) bool { return invalidAs(err, "colour") }},
		{id, -1, func(err error) bool { return invalidAs(err, "colour") }},
		{"00000000-0000-4000-8000-00000000abcd", 3, func(err error) bool { return errors.Is(err, settings.ErrStale) }},
		{"not a uuid", 3, func(err error) bool { return err != nil }},
	} {
		err := in(t, pool, func(tx pgx.Tx) error { _, err := settings.SetSubjectColour(ctx, tx, c.id, c.colour); return err })
		if !c.check(err) {
			t.Fatalf("%s %d: %v", c.id, c.colour, err)
		}
	}
	if err := in(t, pool, func(tx pgx.Tx) (err error) {
		changes, err = settings.SetSubjectColour(ctx, tx, id, 12)
		return err
	}); err != nil || changes != nil {
		t.Fatalf("same colour: %v %v", err, changes)
	}
	closed := testfx.NewPool(t)
	closed.Close()
	if _, err := settings.SetSubjectColour(ctx, closed, id, 3); err == nil {
		t.Fatal("a closed database wrote a colour")
	}
}
