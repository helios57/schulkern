package seed

import (
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
)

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

// DemoLevels are the levels of the public demo school (wish #166): the *Basisstufe* with the playgroup, the *Mittelstufe* and the
// *Oberstufe*. The e2e fixture seed keeps the default levels.
var DemoLevels = []GridLevel{{"Basisstufe", 0, 4}, {"Mittelstufe", 5, 8}, {"Oberstufe", 9, 12}}

// DemoEnrolsHerself are the levels of the demo whose students enrol themselves; on the others only the coach does, and the guardians nowhere
// (head of the partner school, 2026-12-22, issue #423; REQ-CUST-ACAD-085).
var DemoEnrolsHerself = map[string]bool{"Oberstufe": true}

// DemoCopiesEnrolments are the levels of the demo whose enrolments a copy of an epoch may take along (issue #559; REQ-CUST-ACAD-104).
var DemoCopiesEnrolments = map[string]bool{"Basisstufe": true, "Mittelstufe": true}

// DemoOverviews are the levels of the demo with the overview of the week plans (wish #457; REQ-CUST-ACAD-091).
var DemoOverviews = []string{"Mittelstufe"}

// DemoEvaluations are the levels of the demo whose children get a feedback instead of a completion sheet (slice 2F.12; REQ-CUST-ACAD-051).
var DemoEvaluations = map[string]string{"Basisstufe": evaluation.ModeFeedback, "Mittelstufe": evaluation.ModeYearReport}

// childBand are the weekly hours of the plan of a child on the *Basisstufe* or the *Mittelstufe* of the demo, in tenths: most of its lessons
// are in the class. DemoWorkload are the levels with weekly hours of their own; the *Oberstufe* keeps the default bands.
var (
	childBand    = settings.Band{From: 30, To: 80}
	DemoWorkload = map[string]settings.Band{"Basisstufe": childBand, "Mittelstufe": childBand}
)

// BlockGrids (in the order of their names, as the settings list them) are the grids of the public demo school for the *Basisstufe* and the *Mittelstufe* at both sites (wish #166), with
// the windows of BlockWindows; a level has the same times at one site.
var BlockGrids = []GridDef{
	{Name: "Basisstufe Lernwil", Site: "Lernwil", Level: "Basisstufe"},
	{Name: "Basisstufe Spielhausen", Site: "Spielhausen", Level: "Basisstufe"},
	{Name: "Mittelstufe Lernwil", Site: "Lernwil", Level: "Mittelstufe"},
	{Name: "Mittelstufe Spielhausen", Site: "Spielhausen", Level: "Mittelstufe"},
}

// BlockWindows are the six windows of 45 minutes of a site on a weekday (1 Monday to 5 Friday): Monday, Tuesday and Thursday all six,
// Wednesday and Friday the first four, the afternoon is free.
func BlockWindows(site string, day int) []GridWindow {
	all := []GridWindow{{"08:25", "09:10"}, {"09:15", "10:00"}, {"10:25", "11:10"}, {"11:10", "11:55"}, {"13:45", "14:30"}, {"14:30", "15:15"}}
	if site == GridSites[1] {
		all = []GridWindow{{"08:15", "09:00"}, {"09:00", "09:45"}, {"10:10", "10:55"}, {"10:55", "11:40"}, {"13:30", "14:15"}, {"14:30", "15:15"}}
	}
	if day == 3 || day == 5 {
		return all[:4]
	}
	return all
}

// UpperGrid is the grid of the public demo school for the *Oberstufe* at the first site, where the OS classes are (wish #217), with
// the windows of UpperWindows. The other grids of the *Oberstufe* and the default grid are reached by no class.
var UpperGrid = GridDef{Name: "Oberstufe Lernwil", Site: "Lernwil", Level: "Oberstufe"}

// UpperAlsoGrade is the grade that also sees the offerings of UpperGrid at its site (*Auch sichtbar für*, REQ-CUST-ACAD-043):
// *6. Klasse*.
const UpperAlsoGrade = 8

// UpperWindows are the five windows of 60 minutes of UpperGrid on a weekday (1 Monday to 5 Friday); Wednesday and Friday start a
// quarter of an hour later.
func UpperWindows(day int) []GridWindow {
	if day == 3 || day == 5 {
		return []GridWindow{{"08:45", "09:45"}, {"10:00", "11:00"}, {"11:00", "12:00"}, {"13:35", "14:35"}, {"14:45", "15:45"}}
	}
	return []GridWindow{{"08:30", "09:30"}, {"09:45", "10:45"}, {"11:00", "12:00"}, {"13:35", "14:35"}, {"14:45", "15:45"}}
}
