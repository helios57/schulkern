package seed

// The two towns of the public demo (REQ-CUST-ACAD-049, REQ-TECH-QA-012): the school has two sites in two different towns. The first
// (Lernwil) has the OS classes on the grid of the Oberstufe and the *5./6. Klasse* on the grid of the Mittelstufe there; the second
// (Spielhausen) has its own classes, *Basisstufe* and *3./4. Klasse*, on the grids of the Basisstufe and the Mittelstufe there, with
// other start times, and a grid of its own for the other levels there that no class reaches. Every grid that a student uses holds
// released offerings in every epoch, so her grid offers enough to plan with (the grid of the OS classes a full catalog, the others a few
// windowed offerings and some without a fixed time); a grid nobody uses, the default grid too, holds none. The offerings of the other
// grids are planned around the teachers' bookings of the grid of the OS classes and their coaching, so no teacher is booked twice. Lukas Meier's class
// sits in the second town, so the default of the level and site choice narrows to it and switching to the first shows the other
// offerings. The names are invented. The e2e fixture seed has no site (UJ-17.S62 sets them up).

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// TownGridName is the time grid of the second town: all its levels, a quarter of an hour earlier than the default grid.
const TownGridName = "Spielhausen"

// townWindows are the windows of the town's grid by weekday: five on Monday, Tuesday and Thursday, two on Wednesday and Friday.
func townWindows(day int) []GridWindow {
	if day == 3 || day == 5 {
		return []GridWindow{{"08:30", "09:30"}, {"09:45", "10:45"}}
	}
	return []GridWindow{{"08:15", "09:15"}, {"09:30", "10:30"}, {"10:45", "11:45"}, {"13:15", "14:15"}, {"14:30", "15:30"}}
}

// townsPerSlot is how many parallel offerings the town grid holds in one window.
const townsPerSlot = 1

// towns writes the sites (the first town is where a class without a site sits), moves the classes of the second town to it and writes
// the second town's grid with its windows. It returns the ID of that grid. It runs before the offerings.
func (y *year) towns(ctx context.Context) (string, error) {
	sites := make([]settings.Site, 0, len(GridSites))
	for _, name := range GridSites {
		sites = append(sites, settings.Site{Name: name})
	}
	if _, err := settings.SaveSites(ctx, y.tx, sites, nil, nil); err != nil {
		return "", fmt.Errorf("sites: %w", err)
	}
	classIDs, err := y.ids(`SELECT name, class_id::text FROM classes`)
	if err != nil {
		return "", err
	}
	siteIDs, err := y.ids(`SELECT name, site_id::text FROM sites`)
	if err != nil {
		return "", err
	}
	var moved []settings.Assignment
	for _, c := range SecondSiteClasses {
		moved = append(moved, settings.Assignment{ID: classIDs[c], SiteID: siteIDs[GridSites[1]]})
	}
	saved, err := y.siteRows()
	if err != nil {
		return "", err
	}
	if _, err := settings.SaveSites(ctx, y.tx, saved, moved, nil); err != nil {
		return "", fmt.Errorf("classes of the second town: %w", err)
	}
	id, _, err := settings.SaveGrid(ctx, y.tx, settings.Grid{Name: TownGridName, SiteID: siteIDs[GridSites[1]]})
	if err != nil {
		return "", fmt.Errorf("grid %s: %w", TownGridName, err)
	}
	var windows []settings.TimeWindow
	for day := 1; day <= settings.Weekdays; day++ {
		windows = append(windows, moduleWindows(day, townWindows(day))...)
	}
	if _, _, err := settings.SaveWindows(ctx, y.tx, id, windows, settings.Uses{}); err != nil {
		return "", fmt.Errorf("windows of %s: %w", TownGridName, err)
	}
	if err := y.blocks(ctx, siteIDs); err != nil {
		return "", err
	}
	return id, nil
}

// blocks writes the demo's levels (DemoLevels), the four grids of the *Basisstufe* and the *Mittelstufe* at both sites with their
// Blockzeiten (BlockGrids; wish #166) and the grid of the *Oberstufe* at the first site, where the OS classes are (UpperGrid; wish
// #217). The grid of the second town without a level stays for the *Oberstufe* there; no class reaches the default grid.
func (y *year) blocks(ctx context.Context, siteIDs map[string]string) error {
	have, err := settings.ReadLevels(ctx, y.tx)
	if err != nil {
		return err
	}
	byName := map[string]string{}
	for _, l := range have {
		byName[l.Name] = l.ID
	}
	levels := make([]settings.Level, 0, len(DemoLevels))
	for _, l := range DemoLevels {
		levels = append(levels, settings.Level{ID: byName[l.Name], Name: l.Name, From: l.From, To: l.To})
	}
	// A level of the default list that the demo drops goes with the save; one the demo keeps by name keeps its ID.
	if _, err := settings.SaveLevels(ctx, y.tx, levels); err != nil {
		return fmt.Errorf("levels: %w", err)
	}
	saved, err := settings.ReadLevels(ctx, y.tx)
	if err != nil {
		return err
	}
	levelIDs := map[string]string{}
	for _, l := range saved {
		levelIDs[l.Name] = l.ID
	}
	// The feedback levels of the demo (slice 2F.12; REQ-TECH-QA-012); the others keep the completion sheets, the default.
	for name, mode := range DemoEvaluations {
		if err := evaluation.SetLevel(ctx, y.tx, y.now, "", levelIDs[name], mode); err != nil {
			return fmt.Errorf("evaluation of %s: %w", name, err)
		}
	}
	save := func(g GridDef, day func(int) []GridWindow) (string, error) {
		id, _, err := settings.SaveGrid(ctx, y.tx, settings.Grid{Name: g.Name, SiteID: siteIDs[g.Site], LevelID: levelIDs[g.Level]})
		if err != nil {
			return "", fmt.Errorf("grid %s: %w", g.Name, err)
		}
		var windows []settings.TimeWindow
		for d := 1; d <= settings.Weekdays; d++ {
			windows = append(windows, moduleWindows(d, day(d))...)
		}
		if _, _, err := settings.SaveWindows(ctx, y.tx, id, windows, settings.Uses{}); err != nil {
			return "", fmt.Errorf("windows of %s: %w", g.Name, err)
		}
		return id, nil
	}
	for _, g := range BlockGrids {
		id, err := save(g, func(day int) []GridWindow { return BlockWindows(g.Site, day) })
		if err != nil {
			return err
		}
		y.blockGrids = append(y.blockGrids, blockGrid{id: id, site: g.Site})
	}
	if y.upper, err = save(UpperGrid, UpperWindows); err != nil {
		return err
	}
	return nil
}

// travel sets the travel time between the two towns (REQ-CUST-ACAD-050).
func (y *year) travel(ctx context.Context) error {
	sites, err := y.siteRows()
	if err != nil {
		return err
	}
	if len(sites) < 2 {
		return nil
	}
	if _, err := settings.SaveTravel(ctx, y.tx, []settings.Travel{{A: sites[0].ID, B: sites[1].ID, Minutes: TravelMinutes}}); err != nil {
		return fmt.Errorf("travel time: %w", err)
	}
	return nil
}

// siteRows are the sites as saved, with their IDs (SaveSites keeps a site that it is given by ID).
func (y *year) siteRows() ([]settings.Site, error) {
	rows, err := y.tx.Query(y.ctx, `SELECT site_id::text, name FROM sites ORDER BY array_position($1::text[], name)`, GridSites)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []settings.Site
	for rows.Next() {
		var s settings.Site
		if err := rows.Scan(&s.ID, &s.Name); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ids reads a two-column query (a name and an ID) as a map.
func (y *year) ids(sql string) (map[string]string, error) {
	rows, err := y.tx.Query(y.ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return nil, err
		}
		out[name] = id
	}
	return out, rows.Err()
}

// townOfferingsOf creates and releases the offerings of a grid of the demo in one epoch as the school admin: in every window up to
// townsPerSlot offering of a module of the catalog, each with a teacher who is free at that real time (the coaching, the bookings of
// the specs of the grid of the OS classes and of the offerings made so far), in turn; a slot no teacher is free in stays empty. A grid of the Basisstufe or
// the Mittelstufe (lenient) has no study time and is windowed on Monday and Thursday only.
func (y *year) townOfferingsOf(e catalog.Epoch, specs []*spec, grid string, windows func(int) []GridWindow, lenient bool, busy agenda) (int, error) {
	for _, sp := range specs {
		busy.book(sp.teacher, sp.at)
		busy.book(sp.second, sp.at)
	}
	var modules []*entry
	for _, m := range y.entries {
		if (m.kind == guided || m.kind == guidedTasks || m.kind == tasks) && !m.Own {
			modules = append(modules, m)
		}
	}
	order := make([]string, 0, len(Teachers))
	for _, t := range Teachers {
		order = append(order, y.teachers[t.LastName])
	}
	svc := offerings.NewServiceOn(y.tx, y.at(y.now), y.log)
	ctx := y.as(y.admin)
	groups := map[string]int{}
	made, k := 0, 0
	// One study-time offering in every window of the grid, as the grid of the OS classes has, each with a teacher who is free then (a grid of the
	// Basisstufe or the Mittelstufe, which only has to give its students something to plan with, has none).
	for day := 1; !lenient && day <= settings.Weekdays; day++ {
		for i, w := range windows(day) {
			s := slot{day, w.Start, w.End}
			teacher := ""
			for n := range order {
				if c := order[(k+n)%len(order)]; busy.free(c, s) {
					teacher = c
					break
				}
			}
			k++
			if teacher == "" {
				return made, fmt.Errorf("no teacher is free for the study time of %s on weekday %d", w.Start, day)
			}
			busy.book(teacher, s)
			f := &epochsv1.OfferingFields{EpochId: e.ID, Weekday: int32(day), FirstWindow: int32(i + 1), LastWindow: int32(i + 1), GridId: grid}
			if err := y.townOffering(ctx, svc, y.modules[StudyTimeTitle], teacher, f); err != nil {
				return made, err
			}
			made++
		}
	}
	for day := 1; day <= settings.Weekdays; day++ {
		if lenient && day != 1 && day != 4 {
			continue // a grid of the Basisstufe or the Mittelstufe is windowed on Monday and Thursday only
		}
		for i, w := range windows(day) {
			s := slot{day, w.Start, w.End}
			for range townsPerSlot {
				m := modules[k%len(modules)]
				teacher := ""
				for n := range order {
					if c := order[(k+n)%len(order)]; busy.free(c, s) {
						teacher = c
						break
					}
				}
				k++
				if teacher == "" {
					continue
				}
				busy.book(teacher, s)
				groups[m.Title]++
				f := &epochsv1.OfferingFields{EpochId: e.ID, Weekday: int32(day), FirstWindow: int32(i + 1), LastWindow: int32(i + 1), GridId: grid,
					GroupLabel: fmt.Sprintf("S%d", groups[m.Title])}
				if err := y.townOffering(ctx, svc, y.modules[m.Title], teacher, f); err != nil {
					return made, err
				}
				made++
			}
		}
	}
	// The teachers of a busy grid are all booked at the real times (several grids share the same times), so such a grid also offers
	// modules without a fixed time, which book nobody, so its students have enough to plan with.
	for j := 0; lenient && j < BlockUntimed; j++ {
		m := modules[(k+j)%len(modules)]
		groups[m.Title]++
		f := &epochsv1.OfferingFields{EpochId: e.ID, NoFixedTime: true, GridId: grid, GroupLabel: fmt.Sprintf("S%d", groups[m.Title])}
		if err := y.townOffering(ctx, svc, y.modules[m.Title], order[(k+j)%len(order)], f); err != nil {
			return made, err
		}
		made++
	}
	return made, nil
}

// BlockUntimed is how many offerings without a fixed time a used grid of the Basisstufe or the Mittelstufe holds per epoch.
const BlockUntimed = 6

// townOffering creates and releases one offering of the second town's grid; a warning that holds the release back is an error.
func (y *year) townOffering(ctx context.Context, svc *offerings.Service, module, teacher string, f *epochsv1.OfferingFields) error {
	created, err := svc.CreateOffering(ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: y.key(), ModuleId: module, TeacherId: teacher, Fields: f})
	if err != nil {
		return fmt.Errorf("offering in %s: %w", TownGridName, err)
	}
	released, err := svc.ReleaseOffering(ctx, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: y.key(), OfferingId: created.Offering.Id})
	if err != nil {
		return fmt.Errorf("releasing an offering in %s: %w", TownGridName, err)
	}
	if released.Offering.GetStatus() != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		return fmt.Errorf("an offering in %s was held back (%v)", TownGridName, released.Warnings)
	}
	return nil
}

// used reports whether a student of the school year that holds the reset instant has the grid as her own on its first day
// (student_grid_id).
func (y *year) used(grid string) (bool, error) {
	from, _, _ := SchoolYear(y.now)
	var n int
	err := y.tx.QueryRow(y.ctx, `SELECT count(*) FROM student_enrollments se WHERE se.active_period @> $1::date AND student_grid_id(se.student_id, $1::date)::text = $2`,
		from.Format(time.DateOnly), grid).Scan(&n)
	return n > 0, err
}
