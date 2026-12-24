package bus

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// The weeks of a child as the office entered them: calendar days, whether there is school on them or not. The form opens and saves these weeks,
// the page lists them, and what holds behind a week is read from them alone; the real days (plan.go) say what the trips make of them.

// agreement is a ride as it is stored: what the family and the office agreed. Its period ends at the latest with the school year in which it
// begins; stored is the period of the row, which goes on when no last day was given, so a school year that gets longer takes it along.
type agreement struct {
	period
	stored period
	slot
	id, stopID, stop, routeID, route, reason, by string
	at                                           *time.Time
	// year is the end of the school year in which it begins, nil when none is entered.
	year *time.Time
}

// endsWithYear reports whether the school year of a ends before the other one begins.
func (a agreement) endsWithYear(b agreement) bool {
	return a.year != nil && !b.From.Before(*a.year)
}

// readAgreements reads what is agreed for the children from today on, by their first day; without a child for all of them.
func readAgreements(ctx context.Context, db command.Querier, today time.Time, students ...string) (map[string][]agreement, error) {
	rows, err := db.Query(ctx, `
		SELECT b.student_id::text, b.subscription_id::text, b.stop_id::text, s.name, s.route_id::text, r.name, b.direction, b.weekday, lower(b.valid_period), upper(b.valid_period),
		       coalesce(b.override_reason, ''), coalesce(b.override_by::text, ''), b.override_at, y.ends
		FROM bus_subscriptions b JOIN bus_stops s USING (stop_id) JOIN bus_routes r USING (route_id)
		LEFT JOIN LATERAL (SELECT min(upper(y.period)) AS ends FROM academic_years y WHERE upper(y.period) > lower(b.valid_period)) y ON true
		WHERE (cardinality($1::uuid[]) = 0 OR b.student_id = ANY($1::uuid[])) AND (upper_inf(b.valid_period) OR upper(b.valid_period) > $2::date) AND (y.ends IS NULL OR y.ends > $2::date)
		ORDER BY lower(b.valid_period), b.subscription_id`, append([]string{}, students...), command.ISO(today))
	if err != nil {
		return nil, err
	}
	out := map[string][]agreement{}
	var student string
	var x agreement
	var to *time.Time
	_, err = pgx.ForEachRow(rows, []any{&student, &x.id, &x.stopID, &x.stop, &x.routeID, &x.route, &x.Direction, &x.Weekday, &x.From, &to, &x.reason, &x.by, &x.at, &x.year}, func() error {
		x.To = end(to)
		x.stored = x.period
		if x.year != nil && (to == nil || x.year.Before(*to)) {
			x.To = *x.year
		}
		out[student] = append(out[student], x)
		return nil
	})
	return out, err
}

// agreedWeek is a week as the office entered it. To is the day behind its own last day, or behind the school year when it is open: nobody gave
// it an end.
type agreedWeek struct {
	period
	open  bool
	rides []agreement
}

// weeksOf puts the agreements of a child together to the weeks from today on. A week ends where one of its rides does, where another one
// begins, and with the school year. gone tells whether the trip of today of a line has left: a ride that begins only tomorrow for that reason
// belongs to the week of today.
func weeksOf(list []agreement, today time.Time, gone func(routeID, direction string) bool) []agreedWeek {
	cuts := []time.Time{today}
	for _, a := range list {
		if a.From.After(today) {
			cuts = append(cuts, a.From)
		}
		if !a.To.IsZero() {
			cuts = append(cuts, a.To)
		}
	}
	tomorrow, weekday := today.AddDate(0, 0, 1), int(today.Weekday())
	var out []agreedWeek
	goesOn := false
	for _, p := range stretches(cuts) {
		w := agreedWeek{period: p}
		todayAlone := p.From.Equal(today) && p.To.Equal(tomorrow)
		for _, a := range list {
			if a.on(p.From) && !(todayAlone && a.Weekday == weekday && gone(a.routeID, a.Direction)) {
				w.rides = append(w.rides, a)
			}
		}
		slices.SortFunc(w.rides, func(a, b agreement) int { return inWeek(a.slot, b.slot) })
		if len(w.rides) == 0 {
			// Only a trip of today that has left stands before what begins tomorrow.
			if goesOn = todayAlone; goesOn {
				out = append(out, w)
			}
			continue
		}
		n := len(out) - 1
		if goesOn && n >= 0 && !slices.ContainsFunc(out[n].rides, func(a agreement) bool { return slices.ContainsFunc(w.rides, a.endsWithYear) }) &&
			sameRides(out[n].rides, w.rides, func(a agreement) bool {
				return p.From.Equal(tomorrow) && a.Weekday == weekday && gone(a.routeID, a.Direction)
			}) {
			out[n].To, out[n].rides = w.To, w.rides
		} else {
			out = append(out, w)
		}
		goesOn = true
	}
	out = slices.DeleteFunc(out, func(w agreedWeek) bool { return len(w.rides) == 0 })
	for i := range out {
		w := &out[i]
		w.open = !slices.ContainsFunc(w.rides, func(a agreement) bool { return !a.stored.To.IsZero() || !a.To.Equal(w.To) })
	}
	return out
}

// sameRides reports whether two weeks are the same stops on the same weekdays, whatever the reasons; those that over tells are left out.
func sameRides(a, b []agreement, over func(agreement) bool) bool {
	type at struct {
		slot
		stop string
	}
	set := func(list []agreement) map[at]bool {
		out := map[at]bool{}
		for _, x := range list {
			if !over(x) {
				out[at{x.slot, x.stopID}] = true
			}
		}
		return out
	}
	x, y := set(a), set(b)
	for k := range x {
		if !y[k] {
			return false
		}
	}
	return len(x) == len(y)
}

// follows is the first day of the week that comes after the one of the day: a week without a last day holds until then.
func follows(list []agreedWeek, day time.Time) (time.Time, bool) {
	for _, w := range list {
		if w.From.After(day) {
			return w.From, true
		}
	}
	return time.Time{}, false
}

// wire is the week for the form.
func (w agreedWeek) wire() *busv1.RideWeek {
	out := &busv1.RideWeek{Open: w.open}
	out.FromDay, out.LastDay = w.period.wire()
	for _, a := range w.rides {
		out.Rides = append(out.Rides, &busv1.StudentRide{Weekday: int32(a.Weekday), Direction: wireDirection(a.Direction), StopId: a.stopID, StopName: a.stop, RouteId: a.routeID, RouteName: a.route,
			OverrideReason: a.reason})
	}
	return out
}

// schoolYears are the school years that are not over, in order.
func schoolYears(ctx context.Context, db command.Querier, today time.Time) ([]period, error) {
	rows, err := db.Query(ctx, `SELECT lower(period), upper(period) FROM academic_years WHERE upper(period) > $1::date ORDER BY period`, command.ISO(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p period, err error) {
		err = row.Scan(&p.From, &p.To)
		return p, err
	})
}

// lastYear are the weeks of the children who rode to the end of the school year before the one that runs or comes next, are at the school in
// this one, and for whom nothing is entered for it yet, not even that they do not ride: what the office settles child by child.
func lastYear(ctx context.Context, db command.Querier, today time.Time, year period) (map[string]*busv1.RideWeek, error) {
	rows, err := db.Query(ctx, `
		SELECT b.student_id::text, b.weekday, b.direction, b.stop_id::text, s.name, s.route_id::text, r.name
		FROM (SELECT max(upper(period)) AS ends FROM academic_years WHERE upper(period) <= $2::date) y
		JOIN bus_subscriptions b ON b.valid_period @> (y.ends - 1) AND (SELECT min(upper(x.period)) FROM academic_years x WHERE upper(x.period) > lower(b.valid_period)) = y.ends
		JOIN bus_stops s USING (stop_id) JOIN bus_routes r USING (route_id)
		WHERE EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = b.student_id AND e.active_period && daterange(greatest($1::date, $2::date), $3::date))
		  AND NOT EXISTS (SELECT 1 FROM bus_riders n WHERE n.student_id = b.student_id AND n.last_entry >= y.ends)
		ORDER BY 1, 2, 3 DESC`, command.ISO(today), command.ISO(year.From), command.ISO(year.To))
	if err != nil {
		return nil, err
	}
	from := year.From
	if from.Before(today) {
		from = today
	}
	out := map[string]*busv1.RideWeek{}
	var student, direction string
	var r busv1.StudentRide
	_, err = pgx.ForEachRow(rows, []any{&student, &r.Weekday, &direction, &r.StopId, &r.StopName, &r.RouteId, &r.RouteName}, func() error {
		if out[student] == nil {
			out[student] = &busv1.RideWeek{Open: true, FromDay: command.WireDay(from), LastDay: command.WireDay(year.To.AddDate(0, 0, -1))}
		}
		out[student].Rides = append(out[student].Rides, &busv1.StudentRide{Weekday: r.Weekday, Direction: wireDirection(direction), StopId: r.StopId, StopName: r.StopName, RouteId: r.RouteId, RouteName: r.RouteName})
		return nil
	})
	return out, err
}
