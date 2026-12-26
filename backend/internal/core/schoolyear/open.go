package schoolyear

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// What is still open before the release (*Noch offen*, slice 11A.2c; REQ-CUST-ACAD-082; docs/architecture/SCHOOL-YEAR.md §4; UJ-07.S24, E36). It warns and
// prevents nothing. The page of the preparation and the row of the overview read the same list.

// The kinds of an open point, in the order of the list.
const (
	OpenNoClass      = "NO_CLASS"
	OpenNoCoach      = "NO_COACH"
	OpenClassFull    = "CLASS_FULL"
	OpenNoLevel      = "NO_LEVEL"
	OpenLevelKept    = "LEVEL_KEPT"
	OpenChanged      = "CHANGED"
	OpenIncomplete   = "INCOMPLETE"
	OpenLeaves       = "LEAVES"
	OpenNewGroup     = "NEW_GROUP"
	OpenGroupDiffers = "GROUP_DIFFERS"
)

// Point is something that is open.
type Point struct {
	Kind string
	// Of is what the point is about when there can be several of a kind: a class, a person, a group.
	Of string
	// Students are the children it is about, Names those to say beside it.
	Students, Names []string
	// Classes are the names of the classes: the full one, those Person leads, or the one a group comes from.
	Classes []string
	Places  int
	Person  string
	Grade   int
	// RuleClass is where the rule would send the group now, "" for open.
	RuleClass string
}

// ID names the point as long as it is open.
func (p Point) ID() string {
	if p.Of == "" {
		return p.Kind
	}
	return p.Kind + ":" + p.Of
}

// Incomplete reports whether the child enters without a guardian or a date of birth.
func (s Student) Incomplete() bool {
	return s.FromClassID == "" && (s.Guardians == 0 && s.GuardianEmail == "" || s.BirthDate == nil)
}

// leavers are those of the accounts whose exit is planned before the first day of the year, with their names.
func leavers(ctx context.Context, db Querier, first time.Time, users []string) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) AND (staff_goes_before(user_id, $2::date)
		OR status = 'LOCKED' AND EXISTS (SELECT 1 FROM staff_exits x WHERE x.user_id = users.user_id AND x.state IN ('ENDED', 'DONE')))`,
		users, first.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading who leaves: %w", err)
	}
	out := map[string]string{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("schoolyear: reading who leaves: %w", err)
	}
	return out, nil
}

// Open is what is still open in a year in preparation, from its children, groups and classes.
func Open(ctx context.Context, db Querier, y Year, students []Student, groups []Group, classes []Class) ([]Point, error) {
	var users []string
	for _, c := range classes {
		users = append(users, nonEmpty(c.TeacherID)...)
	}
	for _, s := range students {
		users = append(users, nonEmpty(s.OwnCoachID, s.FromCoachID)...)
	}
	leaving, err := leavers(ctx, db, y.First, users)
	if err != nil {
		return nil, err
	}
	return points(students, groups, classes, leaving), nil
}

func nonEmpty(ids ...string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return id == "" })
}

func points(students []Student, groups []Group, classes []Class, leaving map[string]string) []Point {
	var out []Point
	add := func(p Point, of func(Student) bool) *Point {
		for _, s := range students {
			if of(s) {
				p.Students, p.Names = append(p.Students, s.StudentID), append(p.Names, s.FirstName+" "+s.LastName)
			}
		}
		if len(p.Students) == 0 {
			return nil
		}
		out = append(out, p)
		return &out[len(out)-1]
	}
	in := func(of func(Student) bool) func(Student) bool {
		return func(s Student) bool { return s.Present() && of(s) }
	}
	add(Point{Kind: OpenNoClass}, in(func(s Student) bool { return s.ClassID == "" }))
	add(Point{Kind: OpenNoCoach}, in(func(s Student) bool { return s.CoachID == "" }))
	for _, c := range classes {
		size := 0
		for _, s := range students {
			if s.Present() && s.ClassID == c.ID {
				size++
			}
		}
		if c.Places > 0 && size > c.Places {
			add(Point{Kind: OpenClassFull, Of: c.ID, Classes: []string{c.Name}, Places: c.Places}, in(func(s Student) bool { return s.ClassID == c.ID }))
		}
	}
	add(Point{Kind: OpenNoLevel}, in(func(s Student) bool { return s.LevelID == "" }))
	add(Point{Kind: OpenLevelKept}, in(func(s Student) bool { return s.LevelByHand }))
	add(Point{Kind: OpenChanged}, func(s Student) bool { return s.Changed })
	add(Point{Kind: OpenIncomplete}, in(Student.Incomplete))

	// Whoever leaves is one point, whatever names her: a class, somebody by hand, or the coach of today whom the proposal dropped for it.
	who := make([]string, 0, len(leaving))
	for id := range leaving {
		who = append(who, id)
	}
	slices.SortFunc(who, func(a, b string) int { return cmp.Or(cmp.Compare(leaving[a], leaving[b]), cmp.Compare(a, b)) })
	for _, id := range who {
		p := Point{Kind: OpenLeaves, Of: id, Person: leaving[id]}
		led := map[string]bool{}
		for _, c := range classes {
			if c.TeacherID == id {
				led[c.ID], p.Classes = true, append(p.Classes, c.Name)
			}
		}
		for _, s := range students {
			hers := s.OwnCoachID == id || s.CoachLost == "EXIT" && s.FromCoachID == id
			if s.Present() && (hers || led[s.ClassID]) {
				p.Students = append(p.Students, s.StudentID)
				if hers {
					p.Names = append(p.Names, s.FirstName+" "+s.LastName)
				}
			}
		}
		if len(p.Classes)+len(p.Students) > 0 {
			out = append(out, p)
		}
	}
	for _, g := range groups {
		of := func(s Student) bool { return s.InGroup() && s.FromClassID == g.FromClassID && s.Grade == g.Grade }
		p := Point{Of: fmt.Sprint(g.FromClassID, "/", g.Grade), Classes: []string{g.FromClassName}, Grade: g.Grade}
		switch {
		case g.New:
			p.Kind = OpenNewGroup
		case g.RuleDiffers:
			p.Kind, p.RuleClass = OpenGroupDiffers, g.RuleClassName
		default:
			continue
		}
		add(p, of)
	}
	return out
}
