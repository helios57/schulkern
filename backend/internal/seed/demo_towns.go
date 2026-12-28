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
	"maps"
	"slices"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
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
	if _, err := settings.SaveSites(ctx, y.tx, y.now, sites, nil, nil); err != nil {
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
	if _, err := settings.SaveSites(ctx, y.tx, y.now, saved, moved, nil); err != nil {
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
// windows of 45 minutes (BlockGrids; wish #166) and the grid of the *Oberstufe* at the first site, where the OS classes are (UpperGrid; wish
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
	if _, err := settings.SaveLevels(ctx, y.tx, y.now, levels); err != nil {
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
	// Who enrols (issue #423): the students of the *Oberstufe* themselves, else only the coach; the guardians nowhere.
	for name, id := range levelIDs {
		if err := plans.SetEnrolmentRule(ctx, y.tx, y.now, "", &epochsv1.EnrolmentRule{LevelId: id, Student: DemoEnrolsHerself[name], CopyEnrolments: DemoCopiesEnrolments[name]}); err != nil {
			return fmt.Errorf("who enrols on %s: %w", name, err)
		}
	}
	for _, name := range DemoOverviews {
		if err := plans.SetPlanOverview(ctx, y.tx, y.now, "", levelIDs[name], true); err != nil {
			return fmt.Errorf("the overview of the week plans on %s: %w", name, err)
		}
	}
	bands := catalog.NewServiceOn(y.tx, y.at(y.now), y.log)
	for _, name := range slices.Sorted(maps.Keys(DemoWorkload)) {
		b := DemoWorkload[name]
		if _, err := bands.SaveLevelWorkloadBands(y.as(y.admin), &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: y.key(), LevelId: levelIDs[name],
			Bands: []*epochsv1.LevelBand{{FromTenths: int32(b.From), ToTenths: int32(b.To)}}}); err != nil {
			return fmt.Errorf("the weekly hours of %s: %w", name, err)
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

// townStep is how far the turn of the modules moves on from one epoch to the next: past the offerings of a grid, so the children find
// other modules in each epoch.
const townStep = 17

// townLayout plans the offerings of a grid of the demo in one epoch: in every window up to townsPerSlot offering of a module for the
// children, from the turn k on, each with a teacher who is free at that real time (busy: the coaching, the offerings of the grid of the
// OS classes and those planned so far), in turn; a slot no teacher is free in stays empty. A grid of the Basisstufe or the Mittelstufe
// (lenient) has no study time and is windowed on Monday and Thursday only.
func (y *year) townLayout(k int, grid string, windows func(int) []GridWindow, lenient bool, busy agenda) ([]*spec, error) {
	order := make([]string, 0, len(Teachers))
	for _, t := range Teachers {
		order = append(order, y.teachers[t.LastName])
	}
	// The teacher of a module when she is free, else the next one in turn.
	free := func(s slot, owner string) string {
		if owner != "" && busy.free(owner, s) {
			return owner
		}
		for n := range order {
			if c := order[(k+n)%len(order)]; busy.free(c, s) {
				return c
			}
		}
		return ""
	}
	groups := map[string]int{}
	var out []*spec
	add := func(m *entry, sp spec) {
		groups[m.Title]++
		sp.e, sp.grid, sp.group = m, grid, fmt.Sprintf("S%d", groups[m.Title])
		busy.book(sp.teacher, sp.at)
		out = append(out, &sp)
	}
	study := &entry{demoModule: demoModule{Title: StudyTimeTitle, Kind: studyTime}, kind: studyTime}
	for day := 1; day <= settings.Weekdays; day++ {
		for i, w := range windows(day) {
			s := slot{day, w.Start, w.End}
			// One study-time offering in every window, as the grid of the OS classes has.
			if !lenient {
				teacher := free(s, "")
				if teacher == "" {
					return nil, fmt.Errorf("no teacher is free for the study time of %s on weekday %d", w.Start, day)
				}
				busy.book(teacher, s)
				out = append(out, &spec{e: study, study: true, teacher: teacher, day: day, first: i + 1, last: i + 1, at: s, grid: grid})
				k++
			} else if day != 1 && day != 4 {
				continue
			}
			for range townsPerSlot {
				m := y.children[k%len(y.children)]
				if teacher := free(s, y.teachers[m.Owner]); teacher != "" && (!lenient || len(out) < BlockWindowed) {
					add(m, spec{teacher: teacher, day: day, first: i + 1, last: i + 1, at: s})
				}
				k++
			}
		}
	}
	// The teachers of a busy grid are all booked at the real times (several grids share the same times), so such a grid also offers
	// modules without a fixed time, which book nobody, so its students have enough to plan with.
	for j := 0; lenient && j < BlockUntimed; j++ {
		m := y.children[(k+j)%len(y.children)]
		add(m, spec{teacher: y.teachers[m.Owner], noTime: true})
	}
	return out, nil
}

// BlockWindowed is the most windowed offerings of such a grid per epoch, besides the four *Angebote* of OffersGrid.
const BlockWindowed = 8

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
