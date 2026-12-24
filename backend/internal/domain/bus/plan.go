package bus

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// The plan of the bus is a list of real days: every school day from now to the end of the last school year that is entered, and who rides what on
// it. What a change does, whom it concerns, which trip gets too full and what a page or a notice says is read from the days before and after,
// never from the stretches in which lines and weeks are entered: a stretch can lie in the holidays, end after a child has left, or hold no
// Monday. Which ride a trip makes on a day is the one rule bus_rides of the database.

// trip is what a child rides on a day in one direction: the line and the stop as agreed, and when the bus is there. Without a Time no trip makes
// the ride on that day. The zero trip is no ride.
type trip struct{ RouteID, Route, StopID, Stop, Time, School string }

func (t trip) runs() bool { return t.Time != "" }

// alike is the trip as far as it matters to whoever takes it: the new name of a line is no other ride.
func (t trip) alike() trip {
	t.Route = ""
	if !t.runs() {
		t.Stop = ""
	}
	return t
}

// at is one direction of one day, by its place in plan.days.
type at struct {
	day       int
	direction string
}

// ride is a trip of a child with the agreement it comes from.
type ride struct {
	trip
	Agreement, Reason string
	// left: the trip of today is over, so nothing about it changes any more and no page speaks of it.
	left bool
}

// plan is who rides what from today on.
type plan struct {
	today time.Time
	days  []time.Time
	rides map[string]map[at]ride
	// enrolled are the places in days on which a child is at the school.
	enrolled map[string][]int
	// stays are the stretches of days on which a child is at the school.
	stays map[string][]period
	// agreed is what the office entered for each child from today on (weeks.go).
	agreed map[string][]agreedWeek
	// years are the school years from today on.
	years []period
}

// everybody is the scope of a plan of every child.
var everybody []string

// readPlan reads the plan of the children, or of everybody. A change reads only the children whom it can touch.
func readPlan(ctx context.Context, db command.Querier, now time.Time, students []string) (p plan, err error) {
	p = plan{today: command.Today(now), rides: map[string]map[at]ride{}, enrolled: map[string][]int{}, stays: map[string][]period{}, agreed: map[string][]agreedWeek{}}
	if p.years, err = schoolYears(ctx, db, p.today); err != nil {
		return p, err
	}
	last := p.today
	if n := len(p.years); n > 0 {
		last = p.years[n-1].To.AddDate(0, 0, -1)
	}
	if p.days, err = presence.SchoolDays(ctx, db, p.today, last); err != nil {
		return p, err
	}
	place := make(map[time.Time]int, len(p.days))
	for i, d := range p.days {
		place[d] = i
	}
	if students != nil && len(students) == 0 {
		return p, nil
	}
	of := append([]string{}, students...)
	rows, err := db.Query(ctx, `
		SELECT student_id::text, lower(active_period), upper(active_period) FROM student_enrollments
		WHERE (upper_inf(active_period) OR upper(active_period) > $1::date)
		  AND CASE WHEN cardinality($2::uuid[]) > 0 THEN student_id = ANY($2::uuid[]) ELSE student_id IN (SELECT b.student_id FROM bus_subscriptions b) END
		ORDER BY student_id, active_period`, command.ISO(p.today), of)
	if err != nil {
		return p, err
	}
	var student string
	var from time.Time
	var to *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&student, &from, &to}, func() error {
		held := period{From: from, To: end(to)}
		p.stays[student] = append(p.stays[student], held)
		for i, d := range p.days {
			if held.on(d) {
				p.enrolled[student] = append(p.enrolled[student], i)
			}
		}
		return nil
	}); err != nil {
		return p, err
	}
	only, args := "", []any{command.ISO(p.today), command.ISO(last)}
	if students != nil {
		only, args = " WHERE v.student_id = ANY($3::uuid[])", append(args, of)
	}
	over, err := gone(ctx, db, now)
	if err != nil {
		return p, err
	}
	if err := hashJoins(ctx, db, true); err != nil {
		return p, err
	}
	if rows, err = db.Query(ctx, `
		SELECT v.student_id::text, v.direction, v.subscription_id::text, coalesce(b.override_reason, ''), v.route_id::text, r.name, v.stop_id::text,
		       coalesce(v.stop, n.name), coalesce(to_char(v.stops_at, 'HH24:MI'), ''), coalesce(to_char(v.school_time, 'HH24:MI'), ''), array_agg(v.day)
		FROM bus_rides($1::date, $2::date) v JOIN bus_subscriptions b USING (subscription_id) JOIN bus_routes r ON r.route_id = v.route_id JOIN bus_stops n ON n.stop_id = v.stop_id`+only+` GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10`, args...); err != nil {
		return p, err
	}
	var days []time.Time
	var direction string
	var r ride
	if _, err = pgx.ForEachRow(rows, []any{&student, &direction, &r.Agreement, &r.Reason, &r.RouteID, &r.Route, &r.StopID, &r.Stop, &r.Time, &r.School, &days}, func() error {
		if p.rides[student] == nil {
			p.rides[student] = map[at]ride{}
		}
		for _, day := range days {
			r.left = day.Equal(p.today) && over(r.RouteID, direction)
			p.rides[student][at{place[day], direction}] = r
		}
		return nil
	}); err != nil {
		return p, err
	}
	if err := hashJoins(ctx, db, false); err != nil {
		return p, err
	}
	agreed, err := readAgreements(ctx, db, p.today, students...)
	for id, list := range agreed {
		// What would begin only after she has left the school is no week any more.
		p.agreed[id] = slices.DeleteFunc(weeksOf(list, p.today, over), func(w agreedWeek) bool {
			return !slices.ContainsFunc(p.stays[id], func(e period) bool { return e.To.IsZero() || e.To.After(w.From) })
		})
	}
	return p, err
}

// hashJoins tells PostgreSQL to join the days with hashes: it takes a stretch of days for one row, and looking everything up day by day makes the
// plan of 300 children nine times slower (size_test.go). off gives the choice back, also for the rest of a transaction that changes something.
func hashJoins(ctx context.Context, db command.Querier, on bool) error {
	nested := "on"
	if on {
		nested = "off"
	}
	return db.QueryRow(ctx, `SELECT set_config('enable_nestloop', $1, true)`, nested).Scan(&nested)
}

// gone tells which trips of today have left: the bus is past its first stop, or has driven off at the school.
func gone(ctx context.Context, db command.Querier, now time.Time) (func(routeID, direction string) bool, error) {
	rows, err := db.Query(ctx, `
		SELECT t.route_id::text, t.direction FROM bus_timetables t
		WHERE t.valid_period @> $1::date AND t.weekdays & (1 << (extract(isodow FROM $1::date)::int - 1)) <> 0
		  AND $2::time >= CASE t.direction WHEN 'HOME' THEN t.school_time ELSE (SELECT min(c.stops_at) FROM bus_timetable_stops c WHERE c.timetable_id = t.timetable_id) END`,
		command.ISO(command.Today(now)), now.In(clock.Zurich).Format("15:04"))
	if err != nil {
		return nil, err
	}
	type trip struct{ route, direction string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t trip, err error) {
		err = row.Scan(&t.route, &t.direction)
		return t, err
	})
	return func(routeID, direction string) bool { return slices.Contains(list, trip{routeID, direction}) }, err
}

// slot is one direction of one weekday.
type slot struct {
	Weekday   int
	Direction string
}

// inWeek orders the slots as a week is read: by weekday, the way out before the way home.
func inWeek(a, b slot) int {
	return cmp.Or(cmp.Compare(a.Weekday, b.Weekday), -cmp.Compare(a.Direction, b.Direction))
}

// stretch is a number of days in which every slot keeps its value: from the place First to Last in the days it was cut from.
type stretch[T comparable] struct {
	First, Last int
	values      map[slot]T
	// first and last are the first and the last day of each slot in the stretch.
	first, last map[slot]int
}

// cut parts days into as few stretches as possible. Where Tuesday's trip changes this week and Monday's from the next one on, one cut does for
// both, and lies before Tuesday. A value whose ok is false is left out. days are places in calendar.
func cut[T comparable](calendar []time.Time, days []int, value func(x at) (T, bool)) []stretch[T] {
	type seen struct {
		value T
		at    int
	}
	type turn struct{ after, by int } // another value holds on by than on after, the last day of the slot before it: a cut lies in between
	held := map[slot]seen{}
	var turns []turn
	for i, day := range days {
		for _, direction := range directions {
			v, ok := value(at{day, direction})
			if !ok {
				continue
			}
			s := slot{int(calendar[day].Weekday()), direction}
			if old, known := held[s]; known && old.value != v {
				turns = append(turns, turn{old.at, i})
			}
			held[s] = seen{v, i}
		}
	}
	slices.SortStableFunc(turns, func(a, b turn) int { return cmp.Compare(a.by, b.by) })
	// The turns that one cut can serve are joined; it lies as early as all of them allow.
	cuts, before := []int{0}, -1
	for _, t := range turns {
		if t.after >= before {
			cuts, before = append(cuts, t.after+1), t.by
			continue
		}
		cuts[len(cuts)-1] = max(cuts[len(cuts)-1], t.after+1)
	}
	// A stretch begins on the first day on which something is other than before.
	now := map[slot]T{}
	for i, n := 0, 1; i < len(days) && n < len(cuts); i++ {
		for _, direction := range directions {
			if v, ok := value(at{days[i], direction}); ok {
				s := slot{int(calendar[days[i]].Weekday()), direction}
				if i >= cuts[n] && now[s] != v {
					cuts[n] = i
					n++
				}
				now[s] = v
			}
			if n == len(cuts) {
				break
			}
		}
	}
	var out []stretch[T]
	for n, first := range cuts {
		last := len(days) - 1
		if n+1 < len(cuts) {
			last = cuts[n+1] - 1
		}
		x := stretch[T]{First: first, Last: last, values: map[slot]T{}, first: map[slot]int{}, last: map[slot]int{}}
		for i := first; i <= last; i++ {
			for _, direction := range directions {
				v, ok := value(at{days[i], direction})
				if !ok {
					continue
				}
				s := slot{int(calendar[days[i]].Weekday()), direction}
				if _, known := x.values[s]; !known {
					x.first[s] = i
				}
				x.values[s], x.last[s] = v, i
			}
		}
		out = append(out, x)
	}
	return out
}

func (x stretch[T]) slots() []slot {
	out := make([]slot, 0, len(x.values))
	for s := range x.values {
		out = append(out, s)
	}
	slices.SortFunc(out, inWeek)
	return out
}

// planned is a ride of a week.
type planned struct {
	slot
	trip
	Reason string
}

// week is what a child rides on a stretch of days; To is zero when it goes on to the end of her days.
type week struct {
	period
	// rides are the first and the last day of the week on which a trip takes her, zero when none does.
	rides struct{ First, Last time.Time }
	// entered: the week as the office entered it begins here; otherwise only a line runs in another way.
	entered bool
	// idle: there is no school day for these rides, so nothing is said about a trip.
	idle bool
	// open: nobody gave the week an end, so it goes to the end of the school year.
	open  bool
	Rides []planned
}

func (w week) runs() bool {
	return slices.ContainsFunc(w.Rides, func(r planned) bool { return r.runs() })
}

// told is the week as a notice names it: from the first to the last day on which a trip takes her.
func (w week) told() period {
	if !w.runs() {
		return w.period
	}
	out := period{From: w.rides.First}
	if !w.To.IsZero() {
		out.To = w.rides.Last.AddDate(0, 0, 1)
	}
	return out
}

// ends is up to which day the ride of a day is agreed: the last day of its week, or, for an open one, the end of the school year (year), as long as
// the child is at the school.
func (p plan) ends(student string, day time.Time) (last time.Time, year bool) {
	days := p.enrolled[student]
	i := slices.IndexFunc(p.agreed[student], func(w agreedWeek) bool { return w.on(day) })
	if i < 0 || len(days) == 0 {
		return day, false
	}
	w := p.agreed[student][i]
	if w.To.IsZero() {
		return p.days[days[len(days)-1]], false
	}
	last = w.To.AddDate(0, 0, -1)
	stays := slices.ContainsFunc(p.stays[student], func(e period) bool { return e.on(last) })
	return last, w.open && stays
}

// from are the places of the child's days from the day on.
func (p plan) from(student string, day time.Time) []int {
	all := p.enrolled[student]
	i := slices.IndexFunc(all, func(i int) bool { return !p.days[i].Before(day) })
	if i < 0 {
		return nil
	}
	return all[i:]
}

// weeks are what the child rides from the day on, also the stretches without a ride; the last one is left out when nothing is left by then.
// With reasons, a week also begins where a reason for one child too many does.
func (p plan) weeks(student string, day time.Time, reasons bool) []week {
	days := p.from(student, day)
	out := p.parts(student, days, reasons)
	if len(out) == 0 {
		return nil
	}
	// Until the first day on which she is at the school nothing is said about her; a week that holds now holds from today on.
	if days[0] == 0 && day.Equal(p.today) {
		out[0].From = p.today
	}
	if n := len(out); n > 1 && len(out[n-1].Rides) == 0 {
		out = out[:n-1]
	}
	return out
}

// parts cuts the given days of a child where she rides otherwise.
func (p plan) parts(student string, days []int, reasons bool) []week {
	rides := p.rides[student]
	if len(days) == 0 {
		return nil
	}
	type value struct {
		trip
		reason string
	}
	parts := cut(p.days, days, func(x at) (value, bool) {
		r := rides[x]
		if !reasons {
			r.Reason = ""
		}
		return value{r.trip, r.Reason}, !r.left
	})
	out := make([]week, 0, len(parts))
	for i, x := range parts {
		w := week{period: period{From: p.days[days[x.First]]}, entered: i == 0}
		for _, s := range x.slots() {
			t := x.values[s]
			if t.StopID == "" {
				continue
			}
			if t.runs() {
				a, b := p.days[days[x.first[s]]], p.days[days[x.last[s]]]
				if w.rides.First.IsZero() || a.Before(w.rides.First) {
					w.rides.First = a
				}
				if b.After(w.rides.Last) {
					w.rides.Last = b
				}
			}
			w.Rides = append(w.Rides, planned{slot: s, trip: t.trip, Reason: t.reason})
		}
		if i+1 < len(parts) {
			w.To = p.days[days[x.Last]].AddDate(0, 0, 1)
		}
		out = append(out, w)
	}
	return out
}

// shown are the weeks as a page lists them: each one that the office entered with its own first and last day, in parts where a line gets another
// timetable meanwhile. An open one ends with the school year.
func (p plan) shown(student string) []week {
	var out []week
	for _, a := range p.agreed[student] {
		days := slices.DeleteFunc(slices.Clone(p.from(student, a.From)), func(i int) bool { return !a.on(p.days[i]) })
		parts := slices.DeleteFunc(p.parts(student, days, true), func(w week) bool { return len(w.Rides) == 0 })
		if len(parts) == 0 {
			// Holidays, or no such weekday in between: what is agreed, without a time.
			w := week{period: a.period, idle: true}
			for _, r := range a.rides {
				w.Rides = append(w.Rides, planned{slot: r.slot, trip: trip{RouteID: r.routeID, Route: r.route, StopID: r.stopID, Stop: r.stop}, Reason: r.reason})
			}
			parts = []week{w}
		}
		parts[0].From, parts[0].entered = a.From, true
		last := &parts[len(parts)-1]
		last.To, last.open = a.To, a.open
		out = append(out, parts...)
	}
	return out
}

func (w week) wire(elsewhere map[string]bool) *busv1.RidePlan {
	out := &busv1.RidePlan{Entered: w.entered, NoSchool: w.idle, Open: w.open}
	out.FromDay, out.LastDay = w.period.wire()
	for _, r := range w.Rides {
		out.Rides = append(out.Rides, &busv1.StudentRide{Weekday: int32(r.Weekday), Direction: wireDirection(r.Direction), StopId: r.StopID, StopName: r.Stop,
			RouteId: r.RouteID, RouteName: r.Route, Time: r.Time, OverrideReason: r.Reason, OtherSite: elsewhere[r.RouteID]})
	}
	return out
}

// change is a ride of a weekday before and after, on the days on which they differ: From is the first such day of the weekdays that change
// together, To the day behind the last one, zero to the end of the child's days.
type change struct {
	period
	slot
	Before, After trip
}

func (c change) wire() *busv1.RideChange {
	out := &busv1.RideChange{Weekday: int32(c.Weekday), Direction: wireDirection(c.Direction)}
	if c.Before.runs() {
		out.StopBefore, out.TimeBefore, out.SchoolBefore = c.Before.Stop, c.Before.Time, c.Before.School
	}
	if c.After.runs() {
		out.StopAfter, out.TimeAfter, out.SchoolAfter = c.After.Stop, c.After.Time, c.After.School
	}
	out.FromDay, out.LastDay = c.period.wire()
	return out
}

// diff are the days, weekdays and directions on which a child's rides differ, by day and week. Both plans are of the same instant.
func diff(before, after plan, student string) []change {
	type pair struct{ before, after trip }
	days, was, is := after.enrolled[student], before.rides[student], after.rides[student]
	if len(days) == 0 {
		return nil
	}
	parts := cut(after.days, days, func(x at) (pair, bool) {
		a, b := was[x], is[x]
		return pair{a.alike(), b.alike()}, !a.left && !b.left
	})
	var out []change
	open := map[slot]int{} // the change of the slot that goes on
	for n, x := range parts {
		first, last := len(days), -1
		for s, v := range x.values {
			if v.before != v.after {
				first, last = min(first, x.first[s]), max(last, x.last[s])
			}
		}
		for _, s := range x.slots() {
			v := x.values[s]
			if v.before == v.after {
				delete(open, s)
				continue
			}
			c := change{period: period{From: after.days[days[first]]}, slot: s, Before: v.before, After: v.after}
			c.Before.Route, c.After.Route = was[at{days[x.first[s]], s.Direction}].Route, is[at{days[x.first[s]], s.Direction}].Route
			if gone := (at{days[first], s.Direction}); after.days[days[first]].Equal(after.today) && int(after.today.Weekday()) == s.Weekday && (was[gone].left || is[gone].left) {
				// Today's way home changes and today's way out is over: that one changes from tomorrow on.
				c.From = after.today.AddDate(0, 0, 1)
			}
			if n+1 < len(parts) {
				c.To = after.days[days[last]].AddDate(0, 0, 1)
			}
			if i, goesOn := open[s]; goesOn && out[i].Before.alike() == v.before && out[i].After.alike() == v.after {
				out[i].To = c.To
				continue
			}
			open[s] = len(out)
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b change) int { return cmp.Or(a.From.Compare(b.From), inWeek(a.slot, b.slot)) })
	return out
}

// span are the days from the first to the last change.
func span(list []change) period {
	out := list[0].period
	for _, c := range list[1:] {
		if c.From.Before(out.From) {
			out.From = c.From
		}
		if c.To.IsZero() || (!out.To.IsZero() && c.To.After(out.To)) {
			out.To = c.To
		}
	}
	return out
}

// load is a trip of a line on a day.
type load struct {
	at
	route string
}

// loads counts the children of the plan on every trip.
func (p plan) loads() map[load]int {
	out := map[load]int{}
	for _, rides := range p.rides {
		for x, r := range rides {
			if r.runs() && !r.left {
				out[load{x, r.RouteID}]++
			}
		}
	}
	return out
}

// others counts the other children on the trips of the lines that the child rides after her change.
func (p plan) others(ctx context.Context, db command.Querier, student string) (map[load]int, error) {
	var lines []string
	for _, r := range p.rides[student] {
		if r.runs() && !slices.Contains(lines, r.RouteID) {
			lines = append(lines, r.RouteID)
		}
	}
	out := map[load]int{}
	if len(lines) == 0 {
		return out, nil
	}
	if err := hashJoins(ctx, db, true); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT v.day, v.direction, v.route_id::text, count(*)::int FROM bus_rides($1::date, $2::date) v
		WHERE v.stops_at IS NOT NULL AND v.route_id = ANY($3::uuid[]) AND v.student_id <> $4::uuid GROUP BY 1, 2, 3`,
		command.ISO(p.today), command.ISO(p.days[len(p.days)-1]), lines, student)
	if err != nil {
		return nil, err
	}
	place := make(map[time.Time]int, len(p.days))
	for i, d := range p.days {
		place[d] = i
	}
	var day time.Time
	var direction, route string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&day, &direction, &route, &n}, func() error {
		out[load{at{place[day], direction}, route}] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, hashJoins(ctx, db, false)
}

// tooFull are the trips on which more children ride than there are seats, and more than before or with fewer seats than before: what was too
// full already was decided then. The counts are those of the trips concerned.
func tooFull(old, now map[load]int, was, is []route) map[load]int {
	seats := func(list []route, id string) int {
		if i := slices.IndexFunc(list, func(r route) bool { return r.ID == id }); i >= 0 {
			return int(list[i].Seats)
		}
		return 0
	}
	out := map[load]int{}
	for x, n := range now {
		have, then := seats(is, x.route), seats(was, x.route)
		if have > 0 && n > have && (n > old[x] || then == 0 || have < then) {
			out[x] = n
		}
	}
	return out
}

// overSeats are these trips as a page names them: the fullest one of each weekday and direction of a line.
func (p plan) overSeats(full map[load]int, routes []route) []*busv1.OverSeats {
	var out []*busv1.OverSeats
	for _, r := range routes {
		most := map[slot]int{}
		for x, n := range full {
			if x.route == r.ID {
				s := slot{int(p.days[x.day].Weekday()), x.direction}
				most[s] = max(most[s], n)
			}
		}
		slots := make([]slot, 0, len(most))
		for s := range most {
			slots = append(slots, s)
		}
		slices.SortFunc(slots, inWeek)
		for _, s := range slots {
			out = append(out, &busv1.OverSeats{RouteName: r.Name, Weekday: int32(s.Weekday), Direction: wireDirection(s.Direction), Riders: int32(most[s]), Seats: r.Seats})
		}
	}
	return out
}
