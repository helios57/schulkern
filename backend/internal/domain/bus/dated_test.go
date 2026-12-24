package bus_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Timetables from a day on, and weeks that stay (slice 6C.0; REQ-CUST-OPS-006; UJ-03.S70, S71, E70, E71). The clock stands on Monday
// 2026-11-16, 10:00: the bus to the school has left, the one home has not.

func (d *depot) at(m, dd, hour int) {
	d.clock.Set(time.Date(2026, time.Month(m), dd, hour, 0, 0, 0, clock.Zurich))
}

// confirmed saves a change of a line and answers its question.
func (d *depot) confirmed(req *busv1.SaveBusRouteRequest) (*busv1.BusRoute, *busv1.SaveBusRouteResponse) {
	d.t.Helper()
	req.IdempotencyKey = key()
	asked, err := d.svc.SaveBusRoute(d.as(karin), req)
	if err != nil {
		d.t.Fatal(err)
	}
	if asked.Route != nil {
		return asked.Route, asked
	}
	req.IdempotencyKey, req.AffectedKey = key(), asked.AffectedKey
	res, err := d.svc.SaveBusRoute(d.as(karin), req)
	if err != nil || res.Route == nil {
		d.t.Fatalf("the confirmed change: %v, %v", res, err)
	}
	return res.Route, asked
}

func (d *depot) tables() string {
	return d.one(`SELECT string_agg(t.direction || valid_period::text || (SELECT to_char(min(stops_at), 'HH24:MI') FROM bus_timetable_stops s WHERE s.timetable_id = t.timetable_id), ' ' ORDER BY t.direction DESC, valid_period) FROM bus_timetables t`)
}

func days(r *busv1.BusRoute) (out []string) {
	for _, t := range r.Timetables {
		last := "-"
		if t.LastDay != nil {
			last = command.ISO(date(t.LastDay))
		}
		out = append(out, command.ISO(date(t.FromDay))+" "+last+" "+t.Stops[0].OutTime)
	}
	return out
}

func date(x *commonv1.LocalDate) time.Time { t, _ := command.Day(x); return t }

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %q, want %q", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s: %q, want %q", what, got, want)
			return
		}
	}
}

// A new timetable from December on: the days before keep theirs, it can be moved and replaced, and what stood on a past day stays.
func TestTimetable_preparedMovedAndReplaced(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]), ride(4, out, now(r).Stops[1]))
	next := now(r)
	next.FromDay, next.Stops[0].OutTime = day(2026, 12, 1), "07:15"
	r, asked := d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	equal(t, "prepared", days(r), "2026-11-16 2026-11-30 07:20", "2026-12-01 - 07:15")
	if c := asked.Affected[0].Changes; len(c) != 1 || c[0].FromDay.Month != 12 || c[0].LastDay != nil || c[0].TimeBefore != "07:20" || c[0].TimeAfter != "07:15" {
		t.Errorf("the question: %v", asked)
	}
	if text := d.text(bus.KindRouteChanged, i18n.DeCH); text != "Die Linie Route Nord ändert sich. Für Mael: Ab 01.12.2026: Di hin 07:20 ab Hofmatt Abzweigung (Route Nord) → 07:15 ab Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
	if text := d.text(bus.KindDriverRoute, i18n.En); text != "Your line Route Nord changes from 01.12.2026." {
		t.Errorf("the driver reads %q", text)
	}
	if p := d.rider(mael).Plans; len(p) != 2 || p[0].Rides[0].Time != "07:20" || p[1].Rides[0].Time != "07:15" || p[1].Entered || !p[0].Entered {
		t.Errorf("her week: %v", p)
	}

	// It moves to the middle of December: until then the old one goes on.
	moved := &busv1.BusRoute{Id: r.Id, Name: r.Name, Seats: r.Seats, DriverUserId: r.DriverUserId, Version: r.Version, Timetables: r.Timetables[1:]}
	moved.Timetables[0].FromDay = day(2026, 12, 15)
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: moved, OpenedDay: day(2026, 12, 1)})
	equal(t, "moved", days(r), "2026-11-16 2026-12-14 07:20", "2026-12-15 - 07:15")
	_, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r, OpenedDay: day(2026, 12, 1)})
	want(t, "two timetables at once", err, codes.InvalidArgument, "stops")
	first := now(r)
	_, err = d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r, OpenedDay: day(2026, 12, 1)})
	want(t, "one that is not there any more", err, codes.Aborted, "stale")

	// A change of today leaves the coming one, unless it is replaced.
	first.Stops[0].OutTime = "07:19"
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	equal(t, "today", days(r), "2026-11-16 2026-12-14 07:19", "2026-12-15 - 07:15")
	r.Seats = 9
	now(r)
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: r, EndLater: true})
	equal(t, "replaced", days(r), "2026-11-16 - 07:19")

	// On the next day a past Tuesday still says what was valid then; a day that is over takes no timetable.
	d.at(11, 18, 6)
	now(r).Stops[0].OutTime = "07:18"
	d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	if got := d.tables(); got != "OUT[2026-11-16,2026-11-17)07:20 OUT[2026-11-17,2026-11-18)07:19 OUT[2026-11-18,)07:18 HOME[2026-11-16,)15:58" {
		t.Errorf("the timetables: %s", got)
	}
	r = routes(t, d, karin).Routes[0]
	r.Timetables[0].FromDay = day(2026, 11, 17)
	_, err = d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
	want(t, "yesterday", err, codes.FailedPrecondition, "day_past")
	_, err = d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r, OpenedDay: &commonv1.LocalDate{}})
	want(t, "no day", err, codes.InvalidArgument, "from_day")
}

// The line ends in December; a line that ends can be brought back, and its name is free afterwards.
func TestTimetable_aLineEnds(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	leo := d.student("Leo", "Keller")
	d.mustSet(leo, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	end := &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: 1, FromDay: day(2026, 12, 21)}
	res, err := d.svc.RemoveBusRoute(d.as(karin), end)
	if err != nil || res.Removed || res.Affected[0].Changes[0].FromDay.Day != 5 {
		t.Fatalf("the question: %v, %v", res, err)
	}
	end.AffectedKey = res.AffectedKey
	if res, err = d.svc.RemoveBusRoute(d.as(karin), end); err != nil || !res.Removed {
		t.Fatalf("ended: %v, %v", res, err)
	}
	r = routes(t, d, karin).Routes[0]
	equal(t, "until December", days(r), "2026-11-16 2026-12-20 07:20")
	if p := d.rider(leo).Plans; len(p) != 2 || p[0].LastDay.Month != 1 || p[0].LastDay.Day != 4 || p[1].Rides[0].Time != "" {
		t.Errorf("Leo's rides: %v", p)
	}
	// A new time of today does not bring it back; replacing what is entered for later does.
	now(r).Stops[0].OutTime = "07:19"
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	equal(t, "still until December", days(r), "2026-11-16 2026-12-20 07:19")
	now(r)
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: r, EndLater: true})
	equal(t, "it goes on", days(r), "2026-11-16 - 07:19")
	for what, c := range map[string]struct {
		day     *commonv1.LocalDate
		code    codes.Code
		message string
	}{"yesterday": {day(2026, 11, 15), codes.FailedPrecondition, "day_past"}, "no day": {&commonv1.LocalDate{}, codes.InvalidArgument, "from_day"}} {
		_, err = d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: r.Version, FromDay: c.day})
		want(t, what, err, c.code, c.message)
	}
}

// At ten the morning trip has left: a change of today holds for the way home at once and for the way out from tomorrow. The
// page reads it as one timetable, the question and the family's notice say from which day each way changes.
func TestTimetable_aTripThatHasLeft(t *testing.T) {
	d := newDepot(t)
	d.at(11, 9, 6)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 9), 0, ride(1, out, now(r).Stops[0]), ride(1, home, now(r).Stops[0]))
	d.at(11, 16, 10)
	now(r).Stops[0].OutTime, now(r).Stops[0].HomeTime = "07:10", "16:20"
	r, asked := d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	equal(t, "one timetable", days(r), "2026-11-16 - 07:10")
	if c := asked.Affected[0].Changes; len(c) != 2 || c[0].Direction != home || c[0].FromDay.Day != 16 || c[1].FromDay.Day != 17 {
		t.Errorf("the question: %v", c)
	}
	if got := d.tables(); got != "OUT[2026-11-09,2026-11-17)07:20 OUT[2026-11-17,)07:10 HOME[2026-11-09,2026-11-16)15:58 HOME[2026-11-16,)15:58" {
		t.Errorf("the timetables: %s", got)
	}
	// Her own week follows the same rule: this morning she rode.
	d.mustSet(mael, day(2026, 11, 16), 2)
	if got := d.one(`SELECT string_agg(direction || valid_period::text, ' ' ORDER BY direction DESC) FROM bus_subscriptions`); got != "OUT[2026-11-09,2026-11-17) HOME[2026-11-09,2026-11-16)" {
		t.Errorf("her rides: %s", got)
	}
	if p := d.rider(mael).Plans; len(p) != 0 {
		t.Errorf("her page still shows %v", p)
	}
	// Nothing leaves any more today: the whole line can end from now on.
	d.at(11, 16, 17)
	if res, err := d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: r.Version}); err != nil || !res.Removed {
		t.Fatalf("ended: %v, %v", res, err)
	}
	if got := d.tables(); got != "OUT[2026-11-09,2026-11-17)07:20 HOME[2026-11-09,2026-11-16)15:58 HOME[2026-11-16,2026-11-17)15:58" {
		t.Errorf("after the end: %s", got)
	}
}

// Another time at the school is told too, also when the stop keeps its own.
func TestTimetable_theTimeAtTheSchool(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	d.mustSet(d.student("Mael", "Wyss"), day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]), ride(2, home, now(r).Stops[0]))
	now(r).ArrivesAt, now(r).DepartsAt = "07:55", "15:45"
	_, asked := d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	if c := asked.Affected[0].Changes; len(c) != 2 || c[0].SchoolBefore != "07:50" || c[0].SchoolAfter != "07:55" || c[0].TimeBefore != c[0].TimeAfter {
		t.Errorf("the question: %v", c)
	}
	if text := d.text(bus.KindRouteChanged, i18n.DeCH); text != "Die Linie Route Nord ändert sich. Für Mael: Ab 17.11.2026: Di hin 07:20 ab Hofmatt Abzweigung (Route Nord), an der Schule 07:50 → 07:20 ab Hofmatt Abzweigung (Route Nord), an der Schule 07:55; Di zurück 16:10 bis Hofmatt Abzweigung (Route Nord), ab der Schule 15:50 → 16:10 bis Hofmatt Abzweigung (Route Nord), ab der Schule 15:45." {
		t.Errorf("the family reads %q", text)
	}
}

// Fewer seats than children on a trip: a warning that a second click confirms; nobody's ride changes, so no family is told.
func TestRoute_fewerSeatsThanRiders(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	d.mustSet(d.student("Leo", "Keller"), day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]), ride(3, out, now(r).Stops[0]))
	d.mustSet(d.student("Mael", "Wyss"), day(2026, 12, 1), 0, ride(2, out, now(r).Stops[1]))
	d.exec(`DELETE FROM notifications`)
	r.Seats = 1
	r, asked := d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	if o := asked.OverSeats; len(o) != 1 || len(asked.Affected) != 0 || o[0].Weekday != 2 || o[0].Direction != out || o[0].Riders != 2 || o[0].Seats != 1 || o[0].RouteName != "Route Nord" {
		t.Errorf("the question: %v", asked)
	}
	if r.Seats != 1 || d.told(bus.KindRouteChanged) != "" || d.told(bus.KindDriverRoute) != "Beat" {
		t.Errorf("saved: %v", r)
	}
	// More seats, or a new name with the same ones, ask nothing.
	r.Name = "Route Nordost"
	now(r)
	if _, asked = d.confirmed(&busv1.SaveBusRouteRequest{Route: r}); len(asked.OverSeats) != 0 {
		t.Errorf("asked again: %v", asked)
	}
}

// Two children ride only this Monday, and the bus has left with both: fewer seats from now on concern nobody.
func TestRoute_fewerSeatsAfterTheTrip(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	d.at(11, 16, 6)
	for _, child := range []string{d.student("Leo", "Keller"), d.student("Mael", "Wyss")} {
		if res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: child, FromDay: day(2026, 11, 16), LastDay: day(2026, 11, 16),
			Rides: []*busv1.StudentRide{ride(1, out, now(r).Stops[0])}}); err != nil || res.Rider == nil {
			t.Fatalf("%v, %v", res, err)
		}
	}
	d.at(11, 16, 10)
	r.Seats = 1
	now(r)
	if _, asked := d.confirmed(&busv1.SaveBusRouteRequest{Route: r}); len(asked.OverSeats) != 0 {
		t.Errorf("asked about a trip that has left: %v", asked)
	}
}

// A week with a last day is a week in between; what was entered for later stays and holds again, for the family and
// the driver with its days, unless the office ends it.
func TestRides_aWeekInBetween(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	set := func(req *busv1.SetStudentRidesRequest) *busv1.BusRider {
		t.Helper()
		req.IdempotencyKey, req.StudentId, req.Version = key(), mael, d.rider(mael).Version
		d.exec(`DELETE FROM notifications`)
		res, err := d.svc.SetStudentRides(d.as(andrea), req)
		if err != nil || res.Rider == nil {
			t.Fatalf("%v, %v", res, err)
		}
		return res.Rider
	}
	stretches := func(b *busv1.BusRider) (out []string) {
		for _, p := range b.Plans {
			last := "-"
			if !p.Open {
				last = command.ISO(date(p.LastDay))
			}
			out = append(out, command.ISO(date(p.FromDay))+" "+last+" "+p.Rides[0].StopName)
		}
		return out
	}
	got := set(&busv1.SetStudentRidesRequest{FromDay: day(2026, 11, 23), LastDay: day(2026, 11, 27), Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[1])}})
	// The page names the weeks as they were entered, the notices the days on which he rides.
	equal(t, "the week in between", stretches(got), "2026-11-17 2026-11-22 Hofmatt Abzweigung", "2026-11-23 2026-11-27 Dorfplatz", "2026-11-28 - Hofmatt Abzweigung")
	if text := d.text(bus.KindRidesSet, i18n.DeCH); text != "So fährt Mael mit dem Schulbus: Am 24.11.2026: Di hin 07:28 ab Dorfplatz (Route Nord). Ab 01.12.2026 bis Ende Schuljahr (02.07.2027): Di hin 07:20 ab Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
	if text := d.text(bus.KindDriverRides, i18n.DeCH); text != "Linie Route Nord: Die Fahrten von Mael Wyss ändern sich vom 24.11.2026 bis 24.11.2026." {
		t.Errorf("the driver reads %q", text)
	}
	// Only the last day moves: that is a change for the driver too.
	got = set(&busv1.SetStudentRidesRequest{FromDay: day(2026, 11, 23), LastDay: day(2026, 12, 4), Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[1])}})
	if text := d.text(bus.KindDriverRides, i18n.DeCH); text != "Linie Route Nord: Die Fahrten von Mael Wyss ändern sich vom 01.12.2026 bis 01.12.2026." {
		t.Errorf("after a week longer the driver reads %q, %v", text, got)
	}
	// A week without a last day holds until the next one that is entered.
	got = set(&busv1.SetStudentRidesRequest{FromDay: day(2026, 11, 18), Rides: []*busv1.StudentRide{ride(4, out, now(r).Stops[2])}})
	equal(t, "until the next one", stretches(got), "2026-11-17 2026-11-17 Hofmatt Abzweigung", "2026-11-18 2026-11-22 Bahnhof", "2026-11-23 2026-12-04 Dorfplatz", "2026-12-05 - Hofmatt Abzweigung")
	// No ride for two weeks: the family reads that, and what holds afterwards.
	set(&busv1.SetStudentRidesRequest{FromDay: day(2026, 12, 5), LastDay: day(2026, 12, 18)})
	if text := d.text(bus.KindRidesSet, i18n.En); text != "This is how Mael takes the school bus: From 07.12.2026 to 04.01.2027: no ride. From 05.01.2027 to the end of the school year (02.07.2027): Tue to school 07:20 from Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
	// The office ends what is entered for later.
	got = set(&busv1.SetStudentRidesRequest{FromDay: day(2026, 11, 18), LastDay: day(2026, 11, 18), EndLater: true, Rides: []*busv1.StudentRide{ride(3, out, now(r).Stops[2])}})
	equal(t, "ended", stretches(got), "2026-11-17 2026-11-17 Hofmatt Abzweigung", "2026-11-18 2026-11-18 Bahnhof")
	if text := d.text(bus.KindRidesSet, i18n.ItCH); text != "Così viaggia Mael con lo scuolabus: Il 18.11.2026: Me andata 07:35 da Bahnhof (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
}

// The warning of a full trip is about every day that is new for her; a reason that was given stays with whoever gave it.
func TestRides_newDaysOnAFullTrip(t *testing.T) {
	d := newDepot(t)
	line := d.north()
	line.Seats = 1
	r := d.save(line)
	leo, mael := d.student("Leo", "Keller"), d.student("Mael", "Wyss")
	d.mustSet(leo, day(2026, 12, 1), 0, ride(2, out, now(r).Stops[0]))
	week := func(who string, last *commonv1.LocalDate, version int64, reason string) *busv1.SetStudentRidesResponse {
		t.Helper()
		res, err := d.svc.SetStudentRides(d.as(who), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: day(2026, 11, 17), LastDay: last, Version: version,
			OverrideReason: reason, Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[1])}})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := week(andrea, day(2026, 11, 30), 0, ""); res.Rider == nil {
		t.Fatalf("while there is a place: %v", res)
	}
	// Longer than Leo's first day: these days are new, although she rides on the first one already.
	if res := week(andrea, day(2026, 12, 4), 1, ""); res.Rider != nil || len(res.OverSeats) != 1 || res.OverSeats[0].Riders != 2 {
		t.Fatalf("the new days: %v", res)
	}
	if res := week(andrea, day(2026, 12, 4), 1, "Nur eine Woche"); res.Rider == nil {
		t.Fatalf("with a reason: %v", res)
	}
	if res := week(karin, nil, 2, "Leos Bruder"); res.Rider == nil {
		t.Fatalf("without an end: %v", res)
	}
	if got := d.one(`SELECT string_agg(valid_period::text || ' ' || coalesce(override_reason || ' ' || u.first_name, '-'), '; ' ORDER BY valid_period) FROM bus_subscriptions b LEFT JOIN users u ON u.user_id = b.override_by WHERE student_id = $1::uuid`, mael); got !=
		"[2026-11-17,2026-12-01) -; [2026-12-01,2026-12-05) Nur eine Woche Andrea; [2026-12-05,) Leos Bruder Karin" {
		t.Errorf("the reasons: %s", got)
	}
	// Three agreements with other reasons are one ride for the family.
	if text := d.text(bus.KindRidesSet, i18n.DeCH); text != "So fährt Mael mit dem Schulbus: Ab 17.11.2026 bis Ende Schuljahr (02.07.2027): Di hin 07:28 ab Dorfplatz (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
}

// Who is told: a child with an account of her own, and no guardian whom a pickup restriction names on one of the days, also one that begins
// later. What such a guardian was told before disappears from her list when the restriction is recorded.
func TestRides_whoIsTold(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	d.mustSet(d.student("Norah", "Keller"), day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	if who := d.told(bus.KindRidesSet); who != "Mirjam,Nora" {
		t.Errorf("Nora's ride told %q", who)
	}
	d.exec(`DELETE FROM notifications`)
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	registry := notify.NewRegistry()
	for kind, renderer := range bus.Renderers() {
		registry.Register(kind, renderer)
	}
	entries := func(address string) int {
		t.Helper()
		list, unread, err := notify.NewReader(registry).List(context.Background(), d.pool, authz.Subject{UserID: d.user(address), Roles: authz.RoleGuardian}, time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), i18n.DeCH, 0)
		if err != nil || unread != len(list) {
			t.Fatalf("%d unread of %d, %v", unread, len(list), err)
		}
		return len(list)
	}
	if entries(reto) != 1 || entries(sandra) != 1 {
		t.Errorf("before: %d and %d entries", entries(reto), entries(sandra))
	}
	d.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-1', '[2027-01-04,)', '2026-11-16' FROM guardians WHERE user_id = $2::uuid`, mael, d.user(reto))
	if entries(reto) != 0 || entries(sandra) != 1 {
		t.Errorf("with the restriction: %d and %d entries", entries(reto), entries(sandra))
	}
	d.exec(`DELETE FROM notifications`)
	d.mustSet(mael, day(2026, 11, 18), 1, ride(4, out, now(r).Stops[0]))
	if who := d.told(bus.KindRidesSet); who != "Sandra" {
		t.Errorf("a ride without an end told %q", who)
	}
}

// A line of a site: a child of another site is shown, and the site cannot go while the line needs it.
func TestRoute_ofASite(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	leo := d.student("Leo", "Keller")
	d.mustSet(leo, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	if d.rider(leo).Plans[0].Rides[0].OtherSite {
		t.Error("a line without a site belongs to every site")
	}
	d.exec(`INSERT INTO sites (name) VALUES ('Ost'), ('West')`)
	sites := routes(t, d, andrea).Sites
	mine := d.one(`SELECT student_site_id($1::uuid, '2026-11-17')::text`, leo)
	var other string
	for _, s := range sites {
		if s.Id != mine {
			other = s.Id
		}
	}
	r.SiteId = other
	now(r)
	r = d.save(r)
	if !d.rider(leo).Plans[0].Rides[0].OtherSite {
		t.Error("Leo's line serves another site")
	}
	r.SiteId = mine
	now(r)
	d.save(r)
	if d.rider(leo).Plans[0].Rides[0].OtherSite {
		t.Error("Leo's line serves his site")
	}
	usages := &settings.Usages{}
	usages.Add(bus.Usage())
	keep := []settings.Site{}
	for _, s := range sites {
		if s.Id != mine {
			keep = append(keep, settings.Site{ID: s.Id, Name: s.Name})
		}
	}
	if err := usages.KeepSites(context.Background(), d.pool, keep, d.clock.Now()); err == nil {
		t.Error("the site of the line went")
	}
	if err := usages.KeepSites(context.Background(), d.pool, append(keep, settings.Site{ID: mine}), d.clock.Now()); err != nil {
		t.Errorf("every site stays: %v", err)
	}
}

// A child whose enrolment ends in the same moment: an answer, no crash.
func TestRides_ofAChildWhoLeavesMeanwhile(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	d.exec(`CREATE FUNCTION leaves() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM student_enrollments e WHERE e.student_id = NEW.student_id; RETURN NULL; END $$`)
	d.exec(`CREATE TRIGGER leaves AFTER INSERT ON bus_subscriptions FOR EACH ROW EXECUTE FUNCTION leaves()`)
	_, err := d.set(andrea, d.student("Mael", "Wyss"), day(2026, 11, 17), 0, "", ride(2, out, now(r).Stops[0]))
	want(t, "she left", err, codes.FailedPrecondition, "not_enrolled")
}

// A week of today alone ends what comes later also for the trip that has left already.
func TestRides_endLaterAfterTheTripOfToday(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	stop := now(r).Stops[0]
	d.clock.Set(time.Date(2026, 11, 17, 10, 0, 0, 0, clock.Zurich)) // Tuesday, the bus of the morning has left
	d.mustSet(mael, day(2026, 11, 24), 0, ride(2, out, stop), ride(3, out, stop))
	res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: day(2026, 11, 17), LastDay: day(2026, 11, 17), EndLater: true,
		Rides: []*busv1.StudentRide{ride(2, out, stop)}, Version: d.rider(mael).Version})
	if err != nil || len(res.Rider.GetWeeks()) != 0 {
		t.Errorf("%v, %v", res, err)
	}
	if n := d.one(`SELECT count(*)::text FROM bus_subscriptions`); n != "0" {
		t.Errorf("%s agreements are left", n)
	}
}
