package seed

// The two towns of the public demo (REQ-CUST-ACAD-049, REQ-TECH-QA-012): the school has two sites in two different towns. The first
// (Lernwil) keeps the school's default grid; the second (Spielhausen) has its own classes and its own time grid with other start times,
// which holds a full catalog of released offerings in every epoch, so every student's grid offers enough to plan with. The offerings
// of the second town are planned around the teachers' bookings of the default grid, so no teacher is booked twice. Lukas Meier's class
// sits in the second town, so the default of the level and site choice narrows to it and switching to the first shows the other
// offerings. The names are invented. The e2e fixture seed has no site (UJ-17.S62 sets them up).

import (
	"context"
	"fmt"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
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
		for i, w := range townWindows(day) {
			windows = append(windows, settings.TimeWindow{Weekday: day, Position: i + 1, Start: w.Start, End: w.End, Kind: settings.WindowModule})
		}
	}
	if _, _, err := settings.SaveWindows(ctx, y.tx, id, windows, settings.Uses{}); err != nil {
		return "", fmt.Errorf("windows of %s: %w", TownGridName, err)
	}
	return id, nil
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

// townOfferingsOf creates and releases the offerings of the second town's grid in one epoch as the school admin: in every window up to
// townsPerSlot offering of a module of the catalog, each with a teacher who is free at that real time (the bookings of the
// default grid's specs and of the offerings made so far), in turn; a slot no teacher is free in stays empty.
func (y *year) townOfferingsOf(e catalog.Epoch, specs []*spec, grid string) (int, error) {
	busy := agenda{}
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
	// One study-time offering in every window of the grid, as the default grid has, each with a teacher who is free then.
	for day := 1; day <= settings.Weekdays; day++ {
		for i, w := range townWindows(day) {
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
		for i, w := range townWindows(day) {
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
	return made, nil
}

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
