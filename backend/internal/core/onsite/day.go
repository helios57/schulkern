package onsite

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Kind says who somebody is.
type Kind int

// The kinds, in the order of a group.
const (
	Grownup Kind = iota + 1
	Child
	Visitor
)

// State says what holds for a time of a day.
type State int

// The states. What lies in no Stay is not hers: nobody expects her.
const (
	// Here: she is expected at the site of the stay.
	Here State = iota + 1
	// Trip: away with the school (an excursion).
	Trip
	// Gone: reported absent.
	Gone
)

// Stay is a time of the day, "HH:MM" from From to before Until, with where she is. SiteID and LevelID are those of the stay while she is Here.
type Stay struct {
	From, Until     string
	State           State
	SiteID, LevelID string
}

// Somebody is a person of a day with her times.
type Somebody struct {
	Kind Kind
	// ID is the student, the account or the member of the staff plan without one, or the visit.
	ID          string
	First, Last string
	// Class is the class of a child.
	Class string
	// SiteID and LevelID are where she belongs: a child to the site of her class and to her level, everybody else to where she stands first.
	SiteID, LevelID string
	Stays           []Stay
	// Login: an adult with an account.
	Login bool
	// Remark is what a visit is about, Eats that the visitor eats along.
	Remark string
	Eats   bool
}

// Day is who is expected at the school on a day: the one answer that every list, count, printout and the assembly point take
// (REQ-CUST-SAFE-013).
type Day struct {
	Date time.Time
	// School: lessons are held.
	School bool
	Times  settings.SchoolDay
	// People are the adults by name, then the children, then the visitors.
	People []Somebody
	// Levels are the levels of the children of each site, whether they are there on the day or not.
	Levels map[string]map[string]bool
	// Planned are the sites at which the staff plan holds somebody on the day or a later one.
	Planned map[string]bool
	// enrolled are all children of the school by the site of their class and their level, whether they are there on the day or not.
	enrolled map[[2]string][]string
}

// Elsewhere is a time at which a child is at another site than the one of her class.
type Elsewhere struct {
	StudentID, SiteID string
	From, Until       string
}

// Places is a feature that knows where the children are during the day: epochs, for a module with a fixed time at another site.
type Places interface {
	Elsewhere(ctx context.Context, db Querier, day time.Time, students []string) ([]Elsewhere, error)
}

// Ticked says what the check-in of today has said about a child.
type Ticked int

// What it can say. A child of whom it says nothing is not in the answer.
const (
	// Awaited: she is expected, and nobody has ticked her yet.
	Awaited Ticked = iota + 1
	// Arrived: she is there.
	Arrived
	// Lacking: she is expected and is not there.
	Lacking
)

// CheckIn is the feature that keeps the check-in: safety. It is asked about the half-day of the instant.
type CheckIn interface {
	CheckedIn(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]Ticked, error)
	// Missed are the half-days from first to last on which the check-in missed a child who was expected and had not been seen by its end.
	Missed(ctx context.Context, tx pgx.Tx, first, last time.Time, students []string) (map[string]map[time.Time]presence.Halves, error)
}

// CheckedIn is what the check-in says now; nothing without one.
func (h *Hooks) CheckedIn(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]Ticked, error) {
	if h == nil || h.checkIn == nil {
		return nil, nil
	}
	return h.checkIn.CheckedIn(ctx, tx, now)
}

// Missed are the half-days on which the check-in missed a child; none without one.
func (h *Hooks) Missed(ctx context.Context, tx pgx.Tx, first, last time.Time, students []string) (map[string]map[time.Time]presence.Halves, error) {
	if h == nil || h.checkIn == nil || len(students) == 0 {
		return nil, nil
	}
	return h.checkIn.Missed(ctx, tx, first, last, students)
}

// Hooks are what the enabled features registered, once at start; read-only afterwards.
type Hooks struct {
	presence  *presence.Hooks
	checkIn   CheckIn
	places    []Places
	followers []Follower
}

// On is the day as it is known now: with the absences, the days that differ and, until the day is over at now, the visits. It is read on the
// connection of the caller, so for somebody whom a pickup restriction names the child is not in it (people.Keeper).
func (h *Hooks) On(ctx context.Context, db Querier, now, day time.Time) (Day, error) {
	out, err := h.read(ctx, db, day, false)
	if err != nil {
		return out, err
	}
	visitors, err := visitorsOn(ctx, db, now, day, out.Times)
	out.People = append(out.People, visitors...)
	return out, err
}

// Usual is a day as the weeks alone say it: without absences, single days and visits, and as if there were school (REQ-CUST-SAFE-014).
func (h *Hooks) Usual(ctx context.Context, db Querier, day time.Time) (Day, error) {
	return h.read(ctx, db, day, true)
}

func (h *Hooks) read(ctx context.Context, db Querier, day time.Time, usual bool) (Day, error) {
	out := Day{Date: day, School: usual, Planned: map[string]bool{}, Levels: map[string]map[string]bool{}, enrolled: map[[2]string][]string{}}
	var err error
	if out.Times, err = settings.ReadDay(ctx, db); err != nil {
		return out, err
	}
	if !usual {
		open, err := presence.SchoolDays(ctx, db, day, day)
		if err != nil {
			return out, err
		}
		out.School = len(open) > 0
	}
	list, err := adultsOn(ctx, db, day, day, "", usual)
	if err != nil {
		return out, err
	}
	for _, a := range list {
		if s := grownup(a, day, out.Times); len(s.Stays) > 0 {
			out.People = append(out.People, s)
		}
	}
	enrolled, err := people.EnrolledStudents(ctx, db, day)
	if err != nil {
		return out, err
	}
	for _, s := range enrolled {
		if out.Levels[s.SiteID] == nil {
			out.Levels[s.SiteID] = map[string]bool{}
		}
		out.Levels[s.SiteID][s.LevelID] = true
		at := [2]string{s.SiteID, s.LevelID}
		out.enrolled[at] = append(out.enrolled[at], s.ID)
	}
	if out.School && len(enrolled) > 0 {
		children, err := h.children(ctx, db, day, out.Times, enrolled, usual)
		if err != nil {
			return out, err
		}
		out.People = append(out.People, children...)
	}
	rows, err := db.Query(ctx, live+`
		SELECT DISTINCT coalesce(coalesce(x.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') FROM (
		    SELECT p.site_id FROM staff_plan_parts p JOIN live USING (member_id) WHERE p.valid_from >= coalesce((SELECT max(valid_from) FROM staff_plans s WHERE s.member_id = p.member_id AND s.valid_from <= $1::date), $1::date)
		    UNION ALL SELECT d.site_id FROM staff_days d JOIN live USING (member_id) WHERE d.there AND d.day >= $1::date) x`, day, atNoon(day), int32(planned))
	if err != nil {
		return out, fmt.Errorf("onsite: reading the sites with a staff plan: %w", err)
	}
	var site string
	if err := each(rows, []any{&site}, func() { out.Planned[site] = true }); err != nil {
		return out, fmt.Errorf("onsite: reading the sites with a staff plan: %w", err)
	}
	name := make(map[string]string, len(out.People))
	for _, s := range out.People {
		name[s.ID] = people.Sorted(s.First + " " + s.Last)
	}
	slices.SortStableFunc(out.People, func(a, b Somebody) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), strings.Compare(name[a.ID], name[b.ID]), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// atNoon is the instant that decides about the roles of a day, as in adults.
func atNoon(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, clock.Zurich)
}

// children are the children of the day who have a time at the school, wherever they are then.
func (h *Hooks) children(ctx context.Context, db Querier, day time.Time, p settings.SchoolDay, list []people.ListedStudent, usual bool) ([]Somebody, error) {
	ids := make([]string, len(list))
	for i, s := range list {
		ids[i] = s.ID
	}
	var stays map[string][]presence.Stay
	var err error
	if usual {
		stays, err = h.usual(ctx, db, day, p, ids)
	} else {
		stays, err = h.presence.Stays(ctx, db, day, p, ids)
	}
	if err != nil {
		return nil, err
	}
	elsewhere := map[string][]Elsewhere{}
	for _, f := range h.places {
		found, err := f.Elsewhere(ctx, db, day, ids)
		if err != nil {
			return nil, err
		}
		for _, e := range found {
			elsewhere[e.StudentID] = append(elsewhere[e.StudentID], e)
		}
	}
	var out []Somebody
	for _, s := range list {
		x := Somebody{Kind: Child, ID: s.ID, First: s.FirstName, Last: s.LastName, Class: s.ClassName, SiteID: s.SiteID, LevelID: s.LevelID}
		for _, st := range stays[s.ID] {
			switch st.Why {
			case presence.Expected:
				x.Stays = append(x.Stays, placed(Stay{st.From, st.Until, Here, s.SiteID, s.LevelID}, elsewhere[s.ID])...)
			case presence.OutWithSchool:
				x.Stays = append(x.Stays, Stay{From: st.From, Until: st.Until, State: Trip})
			case presence.Absent:
				x.Stays = append(x.Stays, Stay{From: st.From, Until: st.Until, State: Gone})
			}
		}
		if len(x.Stays) > 0 {
			out = append(out, x)
		}
	}
	return out, nil
}

// usual are the times of the children by their weeks alone.
func (h *Hooks) usual(ctx context.Context, db Querier, day time.Time, p settings.SchoolDay, students []string) (map[string][]presence.Stay, error) {
	parts, err := h.presence.Planned(ctx, db, day, p, students)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]presence.Stay, len(parts))
	for id, x := range parts {
		for _, y := range []struct {
			half presence.Half
			part settings.Part
		}{{x.Morning, settings.Morning}, {x.Midday, settings.Midday}, {x.Afternoon, settings.Afternoon}} {
			if from, until := p.Window(y.part); y.half.Expected() && from < until {
				out[id] = append(out[id], presence.Stay{From: from, Until: until})
			}
		}
	}
	return out, nil
}

// placed cuts a stay where the child is at another site for a time.
func placed(s Stay, elsewhere []Elsewhere) []Stay {
	pieces := []Stay{s}
	for _, e := range elsewhere {
		if e.SiteID == s.SiteID {
			continue
		}
		var next []Stay
		for _, p := range pieces {
			from, until := max(p.From, e.From), min(p.Until, e.Until)
			if p.SiteID != s.SiteID || from >= until {
				next = append(next, p)
				continue
			}
			for _, q := range []Stay{{p.From, from, Here, p.SiteID, p.LevelID}, {from, until, Here, e.SiteID, p.LevelID}, {until, p.Until, Here, p.SiteID, p.LevelID}} {
				if q.From < q.Until {
					next = append(next, q)
				}
			}
		}
		pieces = next
	}
	return pieces
}

// grownup is an adult of the staff plan with her times of the day. One who is away for a part is not in it: nobody waits for her.
func grownup(a Adult, day time.Time, p settings.SchoolDay) Somebody {
	out := Somebody{Kind: Grownup, ID: a.ID, First: a.First, Last: a.Last, Login: a.Login()}
	for _, part := range settings.DayParts {
		s := a.Days[day][part]
		if from, until := p.Window(part); s.There && from < until {
			out.Stays = append(out.Stays, Stay{from, until, Here, s.SiteID, s.LevelID})
		}
	}
	if len(out.Stays) > 0 {
		out.SiteID, out.LevelID = out.Stays[0].SiteID, out.Stays[0].LevelID
	}
	return out
}
