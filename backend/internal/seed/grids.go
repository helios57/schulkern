package seed

// The time grids of slice 2D.10 (REQ-CUST-ACAD-038; UJ-17.S69, E44, E50, UJ-14.S26, UJ-15.S38, E28): what the
// journeys add to the Spiel-Schule on top of the seed. The seed itself has no site and only the default
// grid and the default levels (UJ-17.S62 and S71 start from them), so these are not written by Fill; the
// journeys' setup writes them through the RPCs and reads the names and times from the export.

// GridSites are the sites of UJ-17.S62: the first one is where a class without a site belongs.
var GridSites = []string{"Lernwil", "Spielhausen"}

// TravelMinutes is the travel time between the two sites (REQ-CUST-ACAD-050; UJ-17.S87, UJ-17.E71, UJ-15.S45, UJ-15.E31, UJ-14.E30): the demo school
// has it from the start, the journeys set it themselves.
const TravelMinutes = 40

// SecondSiteClasses are the classes at the second site; the others stay at the first.
var SecondSiteClasses = []string{"Basisstufe", "3./4. Klasse"}

// SecondSiteRooms are the rooms at the second site (UJ-17.S62).
var SecondSiteRooms = []string{"Werkraum"}

// GridLevel is a level of UJ-17.S71 (grades are the HarmoS numbers 0-12).
type GridLevel struct {
	Name     string
	From, To int
}

// GridLevels replace the default *Primarschule* and *Orientierungsschule* in UJ-17.S71; *Spielgruppe* and
// *Kindergarten* stay.
var GridLevels = []GridLevel{{"Unterstufe", 3, 4}, {"Mittelstufe", 5, 8}, {"Oberstufe", 9, 12}}

// NarrowMittelstufe is the range of UJ-17.E50: *5 · 3. Klasse* to *6 · 4. Klasse*.
var NarrowMittelstufe = GridLevel{"Mittelstufe", 5, 6}

// GridWindow is one time of a day of a grid, the same on every weekday.
type GridWindow struct{ Start, End string }

// GridDef is a time grid of the journeys: a name, its site and level by name, its windows on Monday to Friday.
type GridDef struct {
	Name, Site, Level string
	Windows           []GridWindow
}

// Grids are the two grids of UJ-17.S69, in the order they are created.
var Grids = []GridDef{
	{"Mittelstufe Spielhausen", "Spielhausen", "Mittelstufe", []GridWindow{{"08:15", "09:45"}, {"10:15", "11:45"}, {"13:30", "15:00"}}},
	{"Mittelstufe Lernwil", "Lernwil", "Mittelstufe", []GridWindow{{"08:30", "10:00"}, {"10:30", "12:00"}, {"13:45", "15:15"}}},
}

// OberstufeGrid is the grid UJ-16.S30 adds for the students of the *Oberstufe* at the first site (UJ-16.S33 has the
// same windows at the second site): a student on it draws it, and her offerings of the Standardraster stand by their real times.
var OberstufeGrid = GridDef{"Oberstufe Lernwil", "Lernwil", "Oberstufe", []GridWindow{{"08:00", "09:30"}, {"10:00", "11:30"}, {"13:15", "14:45"}}}

// DefaultGridName is the name of the grid the migration creates.
const DefaultGridName = "Standardraster"

// ClashGrid is the grid UJ-17.E44 tries to add for the site and level of the first grid.
const ClashGrid = "Spielhausen Blockzeit"
