package seed

// What the public demo school has set up from the start besides its towns and grids (wish #217, REQ-TECH-QA-012): the *Arten* of every
// time grid with their colours, a colour for every subject, *Auch sichtbar für* of the grid of the *Oberstufe*, the coaching settings per grid and some coaching
// appointments. All of it is written through the services of the settings, as a school admin and the coaches would enter it.

import (
	"fmt"
	"maps"
	"slices"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// DemoType is an *Art* of the demo's grids: a kind with its built-in label, which every visitor reads in her own language, and a
// colour of the palette (1 to 12).
type DemoType struct {
	Kind   epochsv1.ModuleKind
	Colour int
}

// DemoTypes are the *Arten* of every grid of the demo school, the default grid too: one per *Modulform*; OffersGrid has those of
// DemoOfferTypes besides.
var DemoTypes = []DemoType{{guided, 5}, {guidedTasks, 8}, {tasks, 3}, {selfStudy, 10}, {studyTime, 12}, {offer, 1}}

// DemoSubjectColours is a colour of the palette (1 to 12) for every subject, each its own, so the evaluations tell them apart
// (REQ-CUST-ACAD-036). The journeys' fixture has none, like a new school.
var DemoSubjectColours = []DemoSubjectColour{{"Deutsch", 1}, {"Englisch", 7}, {"Französisch", 8}, {"Geografie", 4}, {"Geschichte", 12}, {"Gestalten", 11},
	{"Mathematik", 9}, {"Naturlehre", 5}, {"Sport", 2}, {"Technik", 6}, {"Theater", 10}, {"Werken", 3}}

// DemoSubjectColour is the colour of a subject of the demo school.
type DemoSubjectColour struct {
	Subject string `json:"subject"`
	Colour  int    `json:"colour"`
}

// UpperCoachingWindow is the window of UpperGrid in which coaching may lie (*Coaching wählbar*), on each of UpperCoachingDays; on the
// grids of BlockGrids no window is marked, so the coach chooses a time for each child.
const UpperCoachingWindow = 3

// UpperCoachingDays are the weekdays of the two coaching windows of UpperGrid: Tuesday and Thursday.
var UpperCoachingDays = []int{2, 4}

// UpperOwnCoaching is the window UpperGrid has only for coaching, over noon on Tuesday, and UpperCoachingColour the colour of its cards.
var UpperOwnCoaching = &epochsv1.OwnCoachingWindow{Weekday: 2, StartsAt: "12:15", EndsAt: "12:45"}

const UpperCoachingColour = 9

// UpperCoachingMax is the most coaching appointments a student on UpperGrid has per week.
const UpperCoachingMax = 1

const (
	weekly      = epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY
	everySecond = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY
)

// DemoAppointment is a coaching appointment of the demo: a coach (last name) with coachees of hers on one grid, on a weekday in a
// window of that grid (its position) or, with Window 0, at an own time. It begins Week weeks after the school year does and has no
// last day.
type DemoAppointment struct {
	Coach      string
	Grid       string
	Pupils     []string // "first last" as the roster spells them
	Day        int
	Window     int
	Start, End string
	Repeat     epochsv1.CoachingRepeat
	Week       int
	Note       string
}

// DemoAppointments are single children, a group, two children who take turns every second week, and own times; some coachees have
// none, so *Coachees* shows *Coaching nicht eingetragen* too.
var DemoAppointments = []DemoAppointment{
	{Coach: "Meier", Grid: "Oberstufe Lernwil", Pupils: []string{"Norah Keller"}, Day: 2, Window: UpperCoachingWindow, Repeat: weekly, Note: "Zimmer 5"},
	{Coach: "Meier", Grid: "Oberstufe Lernwil", Pupils: []string{"Elin Bucher", "Lara Wenger", "Tim Aebi"}, Day: 4, Window: UpperCoachingWindow, Repeat: weekly, Note: "Gruppencoaching, Lernraum"},
	{Coach: "Lang", Grid: "Oberstufe Lernwil", Pupils: []string{"Noah Stucki"}, Day: 2, Start: UpperOwnCoaching.StartsAt, End: UpperOwnCoaching.EndsAt, Repeat: everySecond},
	{Coach: "Lang", Grid: "Oberstufe Lernwil", Pupils: []string{"Ronja Zürcher"}, Day: 2, Start: UpperOwnCoaching.StartsAt, End: UpperOwnCoaching.EndsAt, Repeat: everySecond, Week: 1},
	{Coach: "Hunziker", Grid: "Oberstufe Lernwil", Pupils: []string{"Sofia Berisha", "Jana Hofmann"}, Day: 4, Window: UpperCoachingWindow, Repeat: weekly, Note: "Labor"},
	{Coach: "Meier", Grid: "Mittelstufe Spielhausen", Pupils: []string{"Leo Keller"}, Day: 3, Window: 3, Repeat: weekly},
	{Coach: "Meier", Grid: "Mittelstufe Spielhausen", Pupils: []string{"Mael Wyss"}, Day: 3, Start: "13:30", End: "14:00", Repeat: weekly, Note: "Zimmer 4"},
	{Coach: "Ryser", Grid: "Mittelstufe Lernwil", Pupils: []string{"Levin Kaufmann"}, Day: 5, Window: 4, Repeat: weekly},
	{Coach: "Ryser", Grid: "Mittelstufe Lernwil", Pupils: []string{"Julia Widmer"}, Day: 5, Start: "13:15", End: "13:45", Repeat: everySecond},
	{Coach: "Hofer", Grid: "Basisstufe Spielhausen", Pupils: []string{"Ben Aeschlimann"}, Day: 3, Window: 2, Repeat: weekly},
}

// at is when the appointment takes place, by real time.
func (a DemoAppointment) at() slot {
	if a.Window == 0 {
		return slot{a.Day, a.Start, a.End}
	}
	ws := UpperWindows(a.Day)
	for _, g := range BlockGrids {
		if g.Name == a.Grid {
			ws = BlockWindows(g.Site, a.Day)
		}
	}
	return slot{a.Day, ws[a.Window-1].Start, ws[a.Window-1].End}
}

// bookCoaches books the coaches at the times of their appointments, so no offering of theirs overlaps one.
func (y *year) bookCoaches(busy agenda) {
	for _, a := range DemoAppointments {
		busy.book(y.teachers[a.Coach], a.at())
	}
}

// colours gives every subject its colour.
func (y *year) colours() error {
	subjects, err := y.ids(`SELECT name, subject_id::text FROM subjects`)
	if err != nil {
		return err
	}
	for _, c := range DemoSubjectColours {
		if _, err := settings.SetSubjectColour(y.ctx, y.tx, subjects[c.Subject], c.Colour); err != nil {
			return fmt.Errorf("the colour of %s: %w", c.Subject, err)
		}
	}
	return nil
}

// types writes the *Arten* of every grid of the school.
func (y *year) types(grids map[string]string) error {
	svc := kinds.NewServiceOn(y.tx, y.at(y.now), y.log)
	for _, name := range slices.Sorted(maps.Keys(grids)) {
		req := &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: y.key(), GridId: grids[name]}
		for _, t := range DemoTypes {
			req.Types = append(req.Types, &epochsv1.OfferingType{Kind: t.Kind, Colour: int32(t.Colour)})
		}
		if name == OffersGrid {
			for _, t := range DemoOfferTypes {
				req.Types = append(req.Types, &epochsv1.OfferingType{Kind: offer, Label: t.Label, Colour: int32(t.Colour)})
			}
		}
		if _, err := svc.SaveOfferingTypes(y.as(y.admin), req); err != nil {
			return fmt.Errorf("the Arten of %s: %w", name, err)
		}
	}
	return nil
}

// alsoVisible shows the offerings of UpperGrid to the students of UpperAlsoGrade at its site.
func (y *year) alsoVisible(grid string) error {
	req := &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: y.key(), GridId: grid, Rules: []*epochsv1.GridGradeRule{{Grade: UpperAlsoGrade}}}
	svc := plans.NewRuleService(plans.NewServiceOn(y.tx, y.at(y.now), y.log))
	if _, err := svc.SaveGridGradeRules(y.as(y.admin), req); err != nil {
		return fmt.Errorf("who also sees %s: %w", UpperGrid.Name, err)
	}
	return nil
}

// coaching writes the coaching settings of UpperGrid and BlockGrids and DemoAppointments, and notes when each student has coaching.
func (y *year) coaching(grids map[string]string) error {
	windows, err := y.ids(`SELECT g.name || '/' || w.weekday || '/' || w.position, w.time_window_id::text
		FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id`)
	if err != nil {
		return err
	}
	window := func(grid string, day, position int) string {
		return windows[fmt.Sprintf("%s/%d/%d", grid, day, position)]
	}
	settings := []*epochsv1.CoachingSettings{{GridId: grids[UpperGrid.Name], Enabled: true, MaxPerWeek: UpperCoachingMax, NotifyGuardians: true,
		OwnWindows: []*epochsv1.OwnCoachingWindow{UpperOwnCoaching}, Colour: UpperCoachingColour}}
	for _, d := range UpperCoachingDays {
		settings[0].WindowIds = append(settings[0].WindowIds, window(UpperGrid.Name, d, UpperCoachingWindow))
	}
	for _, g := range BlockGrids {
		settings = append(settings, &epochsv1.CoachingSettings{GridId: grids[g.Name], Enabled: true, NotifyGuardians: true})
	}
	cat := catalog.NewServiceOn(y.tx, y.at(y.now), y.log)
	for _, s := range settings {
		if _, err := cat.SaveCoachingSettings(y.as(y.admin), &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: y.key(), Settings: s}); err != nil {
			return fmt.Errorf("the coaching settings: %w", err)
		}
	}
	students, err := y.ids(`SELECT first_name || ' ' || last_name, student_id::text FROM students`)
	if err != nil {
		return err
	}
	// The coaches entered them in the first week of the school year (never after the reset), so the students are enrolled that day
	// also when the reset runs in the summer break.
	from, _, _ := SchoolYear(y.now)
	entered := schoolDay(from, 2, 16, 0, y.now)
	svc := plans.NewCoachingService(plans.NewServiceOn(y.tx, y.at(entered), y.log))
	for _, a := range DemoAppointments {
		first := from.AddDate(0, 0, (a.Day-int(from.Weekday())+7)%7+7*a.Week)
		in := &epochsv1.CoachingAppointment{CoachUserId: y.teachers[a.Coach], Weekday: int32(a.Day), StartsAt: a.Start, EndsAt: a.End,
			Repeat: a.Repeat, FirstDay: dateOf(first), Note: a.Note}
		if a.Window > 0 {
			in.WindowId = window(a.Grid, a.Day, a.Window)
		}
		for _, name := range a.Pupils {
			id := students[name]
			in.StudentIds = append(in.StudentIds, id)
			y.coached[id] = append(y.coached[id], a.at())
		}
		if _, err := svc.SaveCoachingAppointment(y.as(y.admin), &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: y.key(), Appointment: in}); err != nil {
			return fmt.Errorf("the coaching of %s: %w", a.Pupils[0], err)
		}
	}
	return nil
}

// besideCoaching are the offerings that do not overlap the coaching of a student.
func (y *year) besideCoaching(studentID string, specs []*spec) []*spec {
	return slices.DeleteFunc(specs, func(s *spec) bool {
		return slices.ContainsFunc(y.coached[studentID], func(c slot) bool { return c.clash(s.at) })
	})
}
