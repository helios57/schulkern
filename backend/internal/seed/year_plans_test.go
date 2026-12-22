package seed

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// planYear is the demo's year without a database: the catalog, the six teachers and the rooms by name, every grid that a class uses, and
// the students of the roster.
func planYear() (*year, []blockGrid, []pupil) {
	y := &year{upper: "upper", windows: map[int][]settings.TimeWindow{}, coached: map[string][]slot{}, teachers: map[string]string{},
		rooms: map[string]string{}, past: map[string]record{}, first: map[string]*spec{}}
	for _, t := range Teachers {
		y.teachers[t.LastName] = t.LastName
	}
	for _, r := range Rooms {
		y.rooms[r] = r
	}
	y.catalog()
	for _, a := range DemoAppointments {
		for _, name := range a.Pupils {
			y.coached[name] = append(y.coached[name], a.at())
		}
	}
	gridOf := map[string]string{"Basisstufe": "Basisstufe Spielhausen", "3./4. Klasse": "Mittelstufe Spielhausen", "5./6. Klasse": "Mittelstufe Lernwil"}
	var grids []blockGrid
	for _, g := range BlockGrids {
		for _, used := range gridOf {
			if used == g.Name {
				grids = append(grids, blockGrid{id: g.Name, site: g.Site})
			}
		}
	}
	var pupils []pupil
	for _, p := range Pupils {
		grid := gridOf[p.Class]
		if grid == "" {
			grid = y.upper
		}
		pupils = append(pupils, pupil{studentID: p.FirstName + " " + p.LastName, name: p.LastName + " " + p.FirstName, first: p.FirstName, grade: p.Grade,
			grid: grid, child: grid != y.upper, nora: p.Persona == Nora.Persona})
	}
	return y, grids, pupils
}

// REQ-TECH-QA-011: every module the children take has sentences of its own.
func TestFeedback_ofEveryModuleForChildren(t *testing.T) {
	t.Parallel()
	y, _, _ := planYear()
	for _, e := range y.children {
		if n := len(feedbackOfModule[e.Title]); n != 3 {
			t.Errorf("%s has %d sentences, want 3", e.Title, n)
		}
	}
	if len(feedbackOfModule) != len(y.children) {
		t.Errorf("sentences for %d modules, the children have %d", len(feedbackOfModule), len(y.children))
	}
}

// REQ-TECH-QA-011: over the whole school year nobody takes a module twice, a module that requires another comes after it, offerings keep
// to their maximum and minimum, and every open window finds a plan for everybody on top of the epochs before it.
func TestChoose_aSchoolYear(t *testing.T) {
	t.Parallel()
	y, grids, pupils := planYear()
	required, agreed := 0, 0
	for ei := range 5 {
		specs, _, err := y.layoutAll(ei, grids)
		if err != nil {
			t.Fatal(err)
		}
		distinct, starts := map[string]bool{}, map[slot]int{}
		upper := 0
		for _, s := range specs {
			if s.grid != y.upper {
				continue
			}
			upper++
			distinct[s.e.Title] = true
			if s.first > 0 { // the planner lists an offering in its first window
				w := y.windows[s.day][s.first-1]
				starts[slot{s.day, w.Start, w.End}]++
			}
		}
		for w, n := range starts {
			if n < 2 {
				t.Errorf("epoch %d: %d offerings begin in the window %v, want several", ei+1, n, w)
			}
		}
		if len(starts) != 25 {
			t.Errorf("epoch %d: offerings begin in %d windows, want 25", ei+1, len(starts))
		}
		if upper < 60 || upper > 80 {
			t.Errorf("epoch %d: %d offerings on the grid of the OS classes, want 60 to 80", ei+1, upper)
		}
		var logins []pupil
		for _, p := range pupils {
			if !p.child {
				logins = append(logins, p)
			}
		}
		if _, err := y.choose(ei+1, specs, logins, true); err != nil {
			t.Errorf("epoch %d, open: %v", ei+1, err)
		}
		chosen, err := y.choose(ei+1, specs, pupils, false)
		if err != nil {
			t.Fatalf("epoch %d: %v", ei+1, err)
		}
		groups := groupsOf(pupils, chosen)
		limited := 0
		for _, s := range specs {
			n := len(groups[s])
			if s.max > 0 && n > s.max || n > 0 && n < s.min {
				t.Errorf("epoch %d: %d take %s, which has room for %d to %d", ei+1, n, s.e.Title, s.min, s.max)
			}
			if s.max > 0 && n > 0 {
				limited++
			}
			if n > 0 && s.e.Agreement {
				agreed++
			}
		}
		if limited < 3 {
			t.Errorf("epoch %d: %d offerings with a maximum have participants", ei+1, limited)
		}
		for _, p := range pupils {
			for _, s := range chosen[p.studentID] {
				if s.study {
					continue
				}
				past := y.pastOf(p.studentID)
				if _, again := past[s.e.Title]; again {
					t.Errorf("epoch %d: %s takes %s again", ei+1, p.name, s.e.Title)
				}
				if s.e.Requires != "" {
					required++
					if !past[s.e.Requires] {
						t.Errorf("epoch %d: %s takes %s without %s", ei+1, p.name, s.e.Title, s.e.Requires)
					}
				}
			}
		}
		y.remember(chosen)
		t.Logf("epoch %d: %d offerings on the upper grid, %d titles, %d on the others, %d limited ones taken", ei+1, upper, len(distinct), len(specs)-upper, limited)
	}
	if required == 0 || agreed == 0 {
		t.Errorf("%d choices of a module that requires another, %d offerings by agreement: want some of both", required, agreed)
	}
}
