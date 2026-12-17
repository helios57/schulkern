package seed

// The two towns of the public demo (REQ-CUST-ACAD-049, REQ-TECH-QA-012): the school has two sites in two different towns, each with
// its own classes, its own time grid with other start times and released offerings in every epoch, and a demo teacher whose class
// sits there (Lukas Meier in the second town, Daniel Ryser in the first), so the level and site choice opens on another one for each
// and switching shows other offerings. The names are invented. The e2e fixture seed has no site (UJ-17.S62 sets them up).

import (
	"context"
	"fmt"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
)

// townGrid is the time grid of one town: its windows are the same on every weekday.
type townGrid struct {
	Name    string
	Site    string
	Windows []GridWindow
}

// TownGrids are the grids of the demo's towns, for the primary level: the second town starts a quarter of an hour earlier than the first.
var TownGrids = []townGrid{
	{"Primarschule " + GridSites[0], GridSites[0], []GridWindow{{"08:30", "10:00"}, {"10:30", "12:00"}, {"13:45", "15:15"}}},
	{"Primarschule " + GridSites[1], GridSites[1], []GridWindow{{"08:15", "09:45"}, {"10:15", "11:45"}, {"13:30", "15:00"}}},
}

// townOffering is an offering of a town in every epoch: the module, its teacher (a last name) and the time.
type townOffering struct {
	Town            int
	Module, Teacher string
	Weekday, Window int
}

// townOfferings are the released offerings of the towns' grids: two for the first, two for the second, Monday and Tuesday.
var townOfferings = []townOffering{
	{0, "Theater", "Ryser", 1, 1}, {0, "Englisch A2", "Ryser", 1, 2},
	{1, "Töpfern", "Ammann", 2, 1}, {1, "Zeichnen", "Ammann", 2, 2},
}

// towns writes the sites (the first town is where a class without a site sits), moves the classes of the second town to it and writes
// the towns' grids with their windows. It runs before the offerings, whose default grid it leaves alone.
func (y *year) towns(ctx context.Context) (map[string]string, error) {
	sites := make([]settings.Site, 0, len(GridSites))
	for _, name := range GridSites {
		sites = append(sites, settings.Site{Name: name})
	}
	classIDs, err := y.ids(`SELECT name, class_id::text FROM classes`)
	if err != nil {
		return nil, err
	}
	var moved []settings.Assignment
	siteIDs := map[string]string{}
	// The classes move after the sites exist: SaveSites takes the sites first and the assignments by the names it saved.
	if _, err := settings.SaveSites(ctx, y.tx, sites, nil, nil); err != nil {
		return nil, fmt.Errorf("sites: %w", err)
	}
	if siteIDs, err = y.ids(`SELECT name, site_id::text FROM sites`); err != nil {
		return nil, err
	}
	for _, c := range PavilionClasses {
		moved = append(moved, settings.Assignment{ID: classIDs[c], SiteID: siteIDs[GridSites[1]]})
	}
	saved, err := y.siteRows()
	if err != nil {
		return nil, err
	}
	if _, err := settings.SaveSites(ctx, y.tx, saved, moved, nil); err != nil {
		return nil, fmt.Errorf("classes of the second town: %w", err)
	}
	var level string
	if err := y.tx.QueryRow(ctx, `SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`).Scan(&level); err != nil {
		return nil, fmt.Errorf("the primary level: %w", err)
	}
	grids := map[string]string{}
	for _, g := range TownGrids {
		id, _, err := settings.SaveGrid(ctx, y.tx, settings.Grid{Name: g.Name, SiteID: siteIDs[g.Site], LevelID: level})
		if err != nil {
			return nil, fmt.Errorf("grid %s: %w", g.Name, err)
		}
		var windows []settings.TimeWindow
		for day := 1; day <= settings.Weekdays; day++ {
			for i, w := range g.Windows {
				windows = append(windows, settings.TimeWindow{Weekday: day, Position: i + 1, Start: w.Start, End: w.End, Kind: settings.WindowModule})
			}
		}
		if _, _, err := settings.SaveWindows(ctx, y.tx, id, windows, settings.Uses{}); err != nil {
			return nil, fmt.Errorf("windows of %s: %w", g.Name, err)
		}
		grids[g.Site] = id
	}
	return grids, nil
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

// townOfferingsOf creates and releases the towns' offerings of one epoch as the school admin; a warning (a teacher who is busy in the
// default grid at that time) is released with a reason, as the school admin may.
func (y *year) townOfferingsOf(e catalog.Epoch, grids map[string]string) error {
	svc := offerings.NewServiceOn(y.tx, y.at(y.now), y.log)
	ctx := y.as(y.admin)
	for _, o := range townOfferings {
		f := &epochsv1.OfferingFields{EpochId: e.ID, Weekday: int32(o.Weekday), FirstWindow: int32(o.Window), LastWindow: int32(o.Window),
			GridId: grids[GridSites[o.Town]], GroupLabel: GridSites[o.Town]}
		made, err := svc.CreateOffering(ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: y.key(), ModuleId: y.modules[o.Module], TeacherId: y.teachers[o.Teacher], Fields: f})
		if err != nil {
			return fmt.Errorf("offering of %s in %s: %w", o.Module, GridSites[o.Town], err)
		}
		released, err := svc.ReleaseOffering(ctx, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: y.key(), OfferingId: made.Offering.Id,
			OverrideReason: "Das Angebot gehört zum Standort " + GridSites[o.Town]})
		if err != nil {
			return fmt.Errorf("releasing %s in %s: %w", o.Module, GridSites[o.Town], err)
		}
		if released.Offering.GetStatus() != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
			return fmt.Errorf("offering of %s in %s was held back (%v)", o.Module, GridSites[o.Town], released.Warnings)
		}
	}
	return nil
}
