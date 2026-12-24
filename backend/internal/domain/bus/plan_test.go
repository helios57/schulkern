package bus_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A ride is what the family and the office agreed; no timetable ever changes it (slice 6C.0; REQ-CUST-OPS-006, UJ-03.S70, S71).

// agreed are the stored rides of a child.
func (d *depot) agreed(student string) string {
	return d.one(`SELECT coalesce(string_agg(weekday || direction || valid_period::text, ' ' ORDER BY weekday, direction, valid_period), '') FROM bus_subscriptions WHERE student_id = $1::uuid`, student)
}

// week are the plans of a child as "2026-12-01 2026-12-31 07:20"; "-" is a ride that no trip makes.
func week(b *busv1.BusRider) (out []string) {
	for _, p := range b.Plans {
		last := "-"
		if !p.Open {
			last = command.ISO(date(p.LastDay))
		}
		var times []string
		for _, r := range p.Rides {
			times = append(times, map[bool]string{true: "none", false: r.Time}[r.Time == ""])
		}
		out = append(out, command.ISO(date(p.FromDay))+" "+last+" "+strings.Join(times, "+"))
	}
	return out
}

// A stop is taken out from December on: Mael has no ride there on these days, and what he agreed stands. When the change moves or is
// withdrawn, his rides are back by themselves, and the family and the driver read which days change each time.
func TestAgreement_aStopThatGoesAndComesBack(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	agreed := d.agreed(mael)
	change := func(req *busv1.SaveBusRouteRequest, family, driver string) *busv1.BusRoute {
		t.Helper()
		d.exec(`DELETE FROM notifications`)
		r, _ := d.confirmed(req)
		if text := d.text(bus.KindRouteChanged, i18n.DeCH); text != "Die Linie Route Nord ändert sich. Für Mael: "+family {
			t.Errorf("the family reads %q", text)
		}
		if text := d.text(bus.KindDriverRoute, i18n.DeCH); text != "Deine Linie Route Nord ändert sich ab "+driver+"." {
			t.Errorf("the driver reads %q", text)
		}
		if got := d.agreed(mael); got != agreed {
			t.Errorf("the agreement changed: %s, was %s", got, agreed)
		}
		return r
	}
	first := now(r)
	without := &busv1.BusTimetable{FromDay: day(2026, 12, 1), OutWeekdays: first.OutWeekdays, ArrivesAt: first.ArrivesAt, HomeWeekdays: first.HomeWeekdays, DepartsAt: first.DepartsAt, Stops: first.Stops[1:]}
	save := func(table *busv1.BusTimetable, opened *commonv1.LocalDate, later bool) *busv1.SaveBusRouteRequest {
		return &busv1.SaveBusRouteRequest{OpenedDay: opened, EndLater: later,
			Route: &busv1.BusRoute{Id: r.Id, Name: r.Name, Seats: r.Seats, DriverUserId: r.DriverUserId, Version: r.Version, Timetables: []*busv1.BusTimetable{table}}}
	}
	r = change(save(without, nil, false), "Ab 01.12.2026: Di hin 07:20 ab Hofmatt Abzweigung (Route Nord) → keine Fahrt.", "01.12.2026")
	equal(t, "without the stop", week(d.rider(mael)), "2026-11-17 2026-11-30 07:20", "2026-12-01 - none")
	// It comes two weeks later than planned: these two weeks are back.
	without.FromDay = day(2026, 12, 15)
	r = change(save(without, day(2026, 12, 1), false), "Vom 01.12.2026 bis 08.12.2026: Di hin keine Fahrt → 07:20 ab Hofmatt Abzweigung (Route Nord).", "01.12.2026")
	equal(t, "two weeks later", week(d.rider(mael)), "2026-11-17 2026-12-14 07:20", "2026-12-15 - none")
	// It is withdrawn: the timetable of today goes on, and so does his ride.
	first.FromDay = nil
	r = change(save(first, nil, true), "Ab 15.12.2026: Di hin keine Fahrt → 07:20 ab Hofmatt Abzweigung (Route Nord).", "15.12.2026")
	equal(t, "withdrawn", week(d.rider(mael)), "2026-11-17 - 07:20")
	if n := d.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND before_value LIKE '%2026-12-15%'`); n != "1" {
		t.Errorf("%s audit rows name the timetable that is withdrawn", n)
	}
	// The office saves another weekday while the bus does not stop there: the agreement about the first one stays.
	without.FromDay = nil
	change(save(without, nil, false), "Ab 17.11.2026: Di hin 07:20 ab Hofmatt Abzweigung (Route Nord) → keine Fahrt.", "16.11.2026")
	d.mustSet(mael, day(2026, 11, 17), d.rider(mael).Version, ride(2, out, first.Stops[0]), ride(4, out, without.Stops[0]))
	equal(t, "one more ride", week(d.rider(mael)), "2026-11-17 - none+07:28")
	leo := d.student("Leo", "Keller")
	_, err := d.set(andrea, leo, day(2026, 11, 17), 0, "", ride(2, out, first.Stops[0]))
	want(t, "somebody new at a stop that is not served", err, codes.InvalidArgument, "stop_not_served")
}

// An end moves: earlier it takes more days, later it gives them back, and the driver reads the day each time.
func TestAgreement_theEndOfALineMoves(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	version := r.Version
	end := func(from *commonv1.LocalDate, driver string, plans ...string) {
		t.Helper()
		d.exec(`DELETE FROM notifications`)
		req := &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: version, FromDay: from}
		res, err := d.svc.RemoveBusRoute(d.as(karin), req)
		if err != nil || res.Removed || len(res.Affected) != 1 {
			t.Fatalf("the question: %v, %v", res, err)
		}
		req.IdempotencyKey, req.AffectedKey = key(), res.AffectedKey
		if res, err = d.svc.RemoveBusRoute(d.as(karin), req); err != nil || !res.Removed {
			t.Fatalf("the end: %v, %v", res, err)
		}
		version++
		if text := d.text(bus.KindDriverEnds, i18n.DeCH); text != "Deine Linie Route Nord fährt am "+driver+" zum letzten Mal." {
			t.Errorf("the driver reads %q", text)
		}
		equal(t, "until "+driver, week(d.rider(mael)), plans...)
	}
	end(day(2027, 1, 20), "19.01.2027", "2026-11-17 2027-01-25 07:20", "2027-01-26 - none")
	end(day(2026, 12, 7), "04.12.2026", "2026-11-17 2026-12-07 07:20", "2026-12-08 - none")
	end(day(2026, 12, 21), "18.12.2026", "2026-11-17 2027-01-04 07:20", "2027-01-05 - none")
	if text := d.text(bus.KindRouteChanged, i18n.DeCH); text != "Die Linie Route Nord ändert sich. Für Mael: Vom 08.12.2026 bis 15.12.2026: Di hin keine Fahrt → 07:20 ab Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
	if got := d.agreed(mael); got != "2OUT[2026-11-17,)" {
		t.Errorf("the agreement: %s", got)
	}
}

// The way out changes on 1 February, the way home on 1 March; the first change moves by a week. The way out keeps its new time after 1 March.
func TestTimetable_eachWayOnItsOwnDay(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	table := func(outTime, homeTime string, from *commonv1.LocalDate) *busv1.BusTimetable {
		x := &busv1.BusTimetable{FromDay: from, OutWeekdays: []int32{1, 2, 3, 4, 5}, ArrivesAt: "07:50", HomeWeekdays: []int32{1, 2, 4, 5}, DepartsAt: "15:50"}
		x.Stops = []*busv1.BusStop{{Id: now(r).Stops[0].Id, Name: "Hofmatt", OutTime: outTime, HomeTime: homeTime}}
		return x
	}
	save := func(x *busv1.BusTimetable, opened *commonv1.LocalDate) {
		t.Helper()
		line := &busv1.BusRoute{Id: r.Id, Name: r.Name, Seats: r.Seats, DriverUserId: r.DriverUserId, Version: r.Version, Timetables: []*busv1.BusTimetable{x}}
		r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: line, OpenedDay: opened})
	}
	save(table("07:20", "16:10", nil), nil)
	save(table("07:10", "16:10", day(2027, 2, 1)), nil)
	save(table("07:10", "16:30", day(2027, 3, 1)), nil)
	save(table("07:10", "16:10", day(2027, 2, 8)), day(2027, 2, 1))
	var got []string
	for i, x := range days(r) {
		got = append(got, x+" "+r.Timetables[i].Stops[0].HomeTime)
	}
	equal(t, "after the move", got, "2026-11-16 2027-02-07 07:20 16:10", "2027-02-08 2027-02-28 07:10 16:10", "2027-03-01 - 07:10 16:30")
}

// Whatever is prepared, moved, replaced and withdrawn, in any order: every day has the timetable that the last save says about it. The model
// is a list of days; the line is read back through the page.
func TestTimetable_anySequenceOfChanges(t *testing.T) {
	d := newDepot(t)
	d.at(11, 16, 6)
	const horizon = 60
	first := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	on := func(i int) *commonv1.LocalDate { return command.WireDay(first.AddDate(0, 0, i)) }
	type content struct{ out, home int } // minutes after 07:00 and 16:00; 0: the bus does not drive in the direction
	for seed := range uint64(4) {
		rnd := rand.New(rand.NewPCG(seed, 6))
		var model [horizon + 1]content // the last one stands for every day after it
		var r *busv1.BusRoute
		table := func(c content, from int) *busv1.BusTimetable {
			x := &busv1.BusTimetable{FromDay: on(from)}
			s := &busv1.BusStop{Name: "Dorfplatz"}
			if r != nil {
				s.Id = r.Timetables[0].Stops[0].Id
			}
			if c.out > 0 {
				x.OutWeekdays, x.ArrivesAt, s.OutTime = []int32{1, 2, 3, 4, 5}, "08:00", fmt.Sprintf("07:%02d", c.out)
			}
			if c.home > 0 {
				x.HomeWeekdays, x.DepartsAt, s.HomeTime = []int32{1, 2, 3, 4, 5}, "15:55", fmt.Sprintf("16:%02d", c.home)
			}
			x.Stops = []*busv1.BusStop{s}
			return x
		}
		// starts are the days on which another timetable begins, as the page shows them.
		starts := func() (out []int) {
			for i := range model {
				if i == 0 || model[i] != model[i-1] {
					out = append(out, i)
				}
			}
			return out
		}
		until := func(i int) int {
			for _, s := range starts() {
				if s > i {
					return s
				}
			}
			return len(model)
		}
		log := []string{}
		for step := range 25 {
			c := content{1 + rnd.IntN(3), 1 + rnd.IntN(3)}
			switch rnd.IntN(6) {
			case 0:
				c.out = 0
			case 1:
				c.home = 0
			}
			from, later := rnd.IntN(horizon-1), rnd.IntN(8) == 0
			req := &busv1.SaveBusRouteRequest{EndLater: later}
			if step == 0 {
				from, later = 0, false
			} else if coming := starts()[1:]; len(coming) > 0 && rnd.IntN(2) == 0 {
				// One that is prepared is opened and stays on its day or moves: its days go back to what holds before.
				opened := coming[rnd.IntN(len(coming))]
				req.OpenedDay = on(opened)
				if rnd.IntN(3) == 0 {
					from = opened
				}
				if from != opened {
					for i, last := opened, until(opened); i < last; i++ {
						model[i] = model[opened-1]
					}
				}
			}
			last := until(from)
			if later {
				last = len(model)
			}
			for i := from; i < last; i++ {
				model[i] = c
			}
			log = append(log, fmt.Sprintf("%v from %d opened %v later %v", c, from, req.OpenedDay, later))
			req.Route = &busv1.BusRoute{Name: fmt.Sprintf("Linie %d", seed), Timetables: []*busv1.BusTimetable{table(c, from)}}
			if r != nil {
				req.Route.Id, req.Route.Version = r.Id, r.Version
			}
			r, _ = d.confirmed(req)
			for i := range model {
				at := on(i)
				j := slices.IndexFunc(r.Timetables, func(x *busv1.BusTimetable) bool {
					return !date(x.FromDay).After(date(at)) && (x.LastDay == nil || !date(x.LastDay).Before(date(at)))
				})
				got := content{}
				if j >= 0 {
					_, _ = fmt.Sscanf(r.Timetables[j].Stops[0].OutTime, "07:%d", &got.out)
					_, _ = fmt.Sscanf(r.Timetables[j].Stops[0].HomeTime, "16:%d", &got.home)
				}
				if got != model[i] {
					t.Fatalf("seed %d, day %d: %v, want %v after\n%s", seed, i, got, model[i], strings.Join(log, "\n"))
				}
			}
		}
	}
}

// A line changes while the office takes a child off it or moves her to another line: whoever comes second sees what the first one did. A child
// who is gone is not told about the change, and nobody waits for somebody who waits for her.
func TestAgreement_theLineChangesWhileAChildLeavesIt(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	south := d.north()
	south.Name = "Route Süd"
	other := d.save(south)
	mael := d.student("Mael", "Wyss")
	stops, seats := now(r).Stops, r.Seats
	for round := range 6 {
		d.mustSet(mael, day(2026, 11, 17), d.rider(mael).Version, ride(2, out, stops[0]))
		d.exec(`DELETE FROM notifications`)
		line := routes(t, d, karin).Routes[0]
		line.Seats = seats
		now(line).Stops[0].OutTime = fmt.Sprintf("07:%02d", 10+round)
		asked, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: line})
		if err != nil || len(asked.Affected) != 1 {
			t.Fatalf("the question: %v, %v", asked, err)
		}
		req := &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: day(2026, 11, 17), Version: d.rider(mael).Version}
		if round%2 == 1 {
			req.Rides = []*busv1.StudentRide{ride(2, out, now(other).Stops[0])}
		}
		admin, office := d.as(karin), d.as(andrea)
		errs := make(chan error, 2)
		var saved *busv1.SaveBusRouteResponse
		go func() {
			res, err := d.svc.SaveBusRoute(admin, &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: line, AffectedKey: asked.AffectedKey})
			saved = res
			errs <- err
		}()
		go func() { _, err := d.svc.SetStudentRides(office, req); errs <- err }()
		var refused error
		for range 2 {
			if err := <-errs; err != nil {
				refused = err
			}
		}
		// The line first: her form is stale. She first: the question about the line is another one, and nothing is saved.
		told := d.told(bus.KindRouteChanged)
		switch {
		case refused != nil:
			if status.Code(refused) != codes.Aborted || told == "" {
				t.Errorf("round %d, the line first: %v, told %q", round, refused, told)
			}
		case saved.Route != nil && len(saved.Affected) == 0 && told == "":
			// Nobody is left on it, so there was nothing to ask.
		case saved.Route == nil && told == "":
		default:
			t.Errorf("round %d, the child first: %v, told %q", round, saved, told)
		}
	}
}

// A stop that was taken out is typed in again under its name: it is offered as the old one, with the last day on which the bus stopped there,
// and taken up again it brings the rides that were agreed there back. Whoever means another stop says so.
func TestStop_typedInAgain(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	old := now(r).Stops[0]
	table := func(first ...*busv1.BusStop) *busv1.SaveBusRouteRequest {
		x := now(r)
		return &busv1.SaveBusRouteRequest{Route: &busv1.BusRoute{Id: r.Id, Name: r.Name, Seats: r.Seats, DriverUserId: r.DriverUserId, Version: r.Version, Timetables: []*busv1.BusTimetable{{
			OutWeekdays: x.OutWeekdays, ArrivesAt: x.ArrivesAt, HomeWeekdays: x.HomeWeekdays, DepartsAt: x.DepartsAt, Stops: append(first, x.Stops[len(x.Stops)-2:]...)}}}}
	}
	r, _ = d.confirmed(table())
	i := slices.IndexFunc(r.KnownStops, func(k *busv1.KnownStop) bool { return k.Id == old.Id })
	if len(r.KnownStops) != 3 || i < 0 || r.KnownStops[i].Name != "Hofmatt Abzweigung" || !r.KnownStops[i].Out || r.KnownStops[i].LastDay == nil {
		t.Fatalf("the stops the line had: %v", r.KnownStops)
	}
	again := &busv1.BusStop{Name: "  hofmatt abzweigung ", OutTime: "07:21"}
	req := table(again)
	req.IdempotencyKey = key()
	_, err := d.svc.SaveBusRoute(d.as(karin), req)
	want(t, "the name of an old stop", err, codes.InvalidArgument, "stop_known:1")
	if n := d.one(`SELECT count(*)::text FROM bus_stops`); n != "3" {
		t.Errorf("%s stops after the refusal", n)
	}
	// Another stop with the same name: nobody rides there.
	again.Fresh = true
	r, _ = d.confirmed(table(again))
	if now(r).Stops[0].Id == old.Id || d.rider(mael).Plans[0].Rides[0].Time != "" {
		t.Errorf("another stop of the same name: %v, %v", now(r).Stops[0], d.rider(mael))
	}
	r, _ = d.confirmed(table())
	// The old one: his ride is back.
	r, _ = d.confirmed(table(&busv1.BusStop{Id: old.Id, Name: "Hofmatt Abzweigung", OutTime: "07:21"}))
	if got := d.rider(mael).Plans; now(r).Stops[0].Id != old.Id || len(got) != 1 || got[0].Rides[0].Time != "07:21" {
		t.Errorf("the old stop: %v, %v", now(r).Stops[0], got)
	}
}

// The line is over, the agreement stands and is shown as a ride without a trip. The office ends it: that leaves an audit row and tells the family,
// although no ride changes; the driver has nothing to learn.
func TestAgreement_onALineThatIsOver(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	gone := &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: r.Version}
	res, err := d.svc.RemoveBusRoute(d.as(karin), gone)
	if err != nil {
		t.Fatal(err)
	}
	gone.AffectedKey = res.AffectedKey
	if res, err = d.svc.RemoveBusRoute(d.as(karin), gone); err != nil || !res.Removed {
		t.Fatalf("%v, %v", res, err)
	}
	got := d.rider(mael)
	if len(got.Plans) != 1 || got.Plans[0].Rides[0].StopName != "Hofmatt Abzweigung" || got.Plans[0].Rides[0].RouteName != "Route Nord" || got.Plans[0].Rides[0].Time != "" {
		t.Fatalf("the agreement: %v", got)
	}
	d.exec(`DELETE FROM notifications`)
	if left := d.mustSet(mael, day(2026, 11, 17), got.Version); len(left.Plans) != 0 {
		t.Errorf("after the end: %v", left)
	}
	if text := d.text(bus.KindRidesSet, i18n.DeCH); text != "Ab 17.11.2026 fährt Mael nicht mehr mit dem Schulbus." || d.told(bus.KindDriverRides) != "" {
		t.Errorf("the family reads %q, the driver was told %q", text, d.told(bus.KindDriverRides))
	}
	if row := d.one(`SELECT before_value || ' > ' || coalesce(after_value, '') FROM admin_audit_log WHERE action = 'BUS_RIDES_SET' ORDER BY entry_id DESC LIMIT 1`); row != "2026-11-17: 2O Hofmatt Abzweigung (Route Nord) – > " {
		t.Errorf("the audit row: %q", row)
	}
}

// A line that runs longer than planned can fill a trip: the children who ride it come from another line on these days.
func TestTimetable_aLaterEndFillsATrip(t *testing.T) {
	d := newDepot(t)
	line := d.north()
	line.Seats = 1
	r := d.save(line)
	leo, mael := d.student("Leo", "Keller"), d.student("Mael", "Wyss")
	d.mustSet(leo, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	version := r.Version
	end := func(from *commonv1.LocalDate, over int) {
		t.Helper()
		req := &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: version, FromDay: from}
		res, err := d.svc.RemoveBusRoute(d.as(karin), req)
		if err != nil || res.Removed || len(res.OverSeats) != over {
			t.Fatalf("the question: %v, %v", res, err)
		}
		if over > 0 && (res.OverSeats[0].Riders != 2 || res.OverSeats[0].Seats != 1 || res.OverSeats[0].Weekday != 2) {
			t.Errorf("the full trip: %v", res.OverSeats)
		}
		req.IdempotencyKey, req.AffectedKey = key(), res.AffectedKey
		if res, err = d.svc.RemoveBusRoute(d.as(karin), req); err != nil || !res.Removed {
			t.Fatalf("the end: %v, %v", res, err)
		}
		version++
	}
	end(day(2026, 12, 7), 0)
	// One Tuesday with a place too many, which was decided with a reason; what follows is over for the line and counts no seats.
	res, err := d.set(andrea, mael, day(2026, 12, 1), 0, "Nur bis zum Ende der Linie", ride(2, out, now(r).Stops[0]))
	if err != nil || res.Rider == nil {
		t.Fatalf("%v, %v", res, err)
	}
	end(day(2027, 1, 20), 1)
}
