package bus_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The master data of the bus against a clone of the fixtures (slice 6C.0; UJ-03.S70, S71, E70, E71): the clock stands on Monday
// 2026-11-16, 10:00.
type depot struct {
	t     testing.TB
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *bus.Service
}

const (
	out  = busv1.BusDirection_BUS_DIRECTION_OUT
	home = busv1.BusDirection_BUS_DIRECTION_HOME
)

func newDepot(t testing.TB) *depot {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 11, 16, 10, 0, 0, 0, clock.Zurich))
	return &depot{t: t, pool: pool, clock: clk, svc: bus.NewService(command.Runner{Feature: bus.Name, Pool: pool, Clock: clk, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})}
}

func (d *depot) one(sql string, args ...any) string {
	d.t.Helper()
	var v string
	if err := d.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (d *depot) exec(sql string, args ...any) {
	d.t.Helper()
	if _, err := d.pool.Exec(context.Background(), sql, args...); err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
}

func (d *depot) as(address string) context.Context {
	d.t.Helper()
	var id string
	var roles int32
	if err := d.pool.QueryRow(context.Background(), `SELECT user_id::text, roles FROM users WHERE email = $1`, address).Scan(&id, &roles); err != nil {
		d.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

func (d *depot) student(first, last string) string {
	return d.one(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (d *depot) user(address string) string {
	return d.one(`SELECT user_id::text FROM users WHERE email = $1`, address)
}

func day(y, m, dd int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(dd)}
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

const (
	karin  = "karin.tobler@example.ch"
	andrea = "andrea.brunner@example.ch"
	beat   = "beat.zimmermann@example.ch"
	reto   = "reto@example.ch"
	sandra = "sandra@example.ch"
)

// north is the line of the journeys: every weekday out, home on every weekday but Wednesday.
func (d *depot) north() *busv1.BusRoute {
	return &busv1.BusRoute{Name: "Route Nord", Seats: 2, DriverUserId: d.user(beat), Timetables: []*busv1.BusTimetable{{OutWeekdays: []int32{1, 2, 3, 4, 5}, ArrivesAt: "07:50",
		HomeWeekdays: []int32{1, 2, 4, 5}, DepartsAt: "15:50", Stops: []*busv1.BusStop{
			{Name: "Hofmatt Abzweigung", OutTime: "07:20", HomeTime: "16:10"}, {Name: "Dorfplatz", OutTime: "07:28", HomeTime: "15:58"}, {Name: "Bahnhof", OutTime: "07:35"}}}}}
}

// now is the timetable that holds, ready to be saved again from today on.
func now(r *busv1.BusRoute) *busv1.BusTimetable {
	r.Timetables = r.Timetables[:1]
	r.Timetables[0].FromDay = nil
	return r.Timetables[0]
}

func (d *depot) save(r *busv1.BusRoute) *busv1.BusRoute {
	d.t.Helper()
	res, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
	if err != nil || res.Route == nil {
		d.t.Fatalf("saving the line: %v, %v", res, err)
	}
	return res.Route
}

func ride(weekday int32, direction busv1.BusDirection, stop *busv1.BusStop) *busv1.StudentRide {
	return &busv1.StudentRide{Weekday: weekday, Direction: direction, StopId: stop.Id}
}

func (d *depot) set(who, student string, from *commonv1.LocalDate, version int64, reason string, rides ...*busv1.StudentRide) (*busv1.SetStudentRidesResponse, error) {
	return d.confirm(who, &busv1.SetStudentRidesRequest{StudentId: student, FromDay: from, Version: version, OverrideReason: reason, Rides: rides})
}

// confirm saves a week as the page does: a reason goes with the full trips that the answer before it named.
func (d *depot) confirm(who string, req *busv1.SetStudentRidesRequest) (*busv1.SetStudentRidesResponse, error) {
	reason := req.OverrideReason
	req.IdempotencyKey, req.OverrideReason = key(), ""
	res, err := d.svc.SetStudentRides(d.as(who), req)
	if err != nil || reason == "" || len(res.OverSeats) == 0 {
		return res, err
	}
	req.OverrideReason, req.OverKey = reason, res.OverKey
	return d.svc.SetStudentRides(d.as(who), req)
}

// A reason is for the full trips that were read: when another one is full, or more children ride, it is asked for again (UJ-03.E71).
func TestRides_aReasonForOtherTrips(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north()) // two seats
	leo, mael, anna := d.student("Leo", "Keller"), d.student("Mael", "Wyss"), d.student("Anna", "Nussbaum")
	for _, x := range []string{leo, mael} {
		d.mustSet(x, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[1]), ride(4, out, now(r).Stops[1]))
	}
	send := func(reason, overKey string, rides ...*busv1.StudentRide) *busv1.SetStudentRidesResponse {
		t.Helper()
		res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: anna, FromDay: day(2026, 11, 17), Rides: rides, OverrideReason: reason, OverKey: overKey})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	tuesday, thursday := ride(2, out, now(r).Stops[0]), ride(4, out, now(r).Stops[0])
	first := send("", "", tuesday)
	if len(first.OverSeats) != 1 || first.OverKey == "" {
		t.Fatalf("the first question: %v", first)
	}
	both := send("Geschwister", first.OverKey, tuesday, thursday)
	if both.Rider != nil || len(both.OverSeats) != 2 || both.OverKey == first.OverKey {
		t.Fatalf("a reason for Tuesday saved Thursday too: %v", both)
	}
	if n := d.one(`SELECT count(*)::text FROM bus_subscriptions WHERE student_id = $1::uuid`, anna); n != "0" {
		t.Errorf("%s rides without a question", n)
	}
	if res := send("", both.OverKey, tuesday, thursday); res.Rider != nil {
		t.Error("a key without a reason")
	}
	if res := send("Geschwister", both.OverKey, tuesday, thursday); res.Rider == nil || len(res.OverSeats) != 0 {
		t.Errorf("what was read: %v", res)
	}
}

// Who drives is read from the roles of today: somebody whose role as a driver is over takes no line and stands in no list, also before the night has
// taken the role away (roles_at).
func TestRoutes_driversOfToday(t *testing.T) {
	d := newDepot(t) // 2026-11-17
	line := d.north()
	line.DriverUserId = ""
	r := d.save(line)
	d.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, $2, '2026-11-17', '2026-10-01')`, d.user(beat), int32(authz.RoleBusDriver))
	drives := func() (listed bool, err error) {
		t.Helper()
		listed = slices.ContainsFunc(routes(t, d, karin).Drivers, func(x *busv1.BusDriver) bool { return x.UserId == d.user(beat) })
		r.DriverUserId = d.user(beat)
		for _, x := range r.Timetables {
			x.FromDay = nil // from today on
		}
		_, err = d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
		return listed, err
	}
	d.clock.Set(time.Date(2026, 11, 18, 7, 15, 0, 0, clock.Zurich))
	if listed, err := drives(); listed || status.Convert(err).Message() != "driver" {
		t.Errorf("the day after the last: listed %t, %v", listed, err)
	}
	d.clock.Set(time.Date(2026, 11, 17, 7, 15, 0, 0, clock.Zurich))
	if listed, err := drives(); !listed || err != nil {
		t.Errorf("on the last day: listed %t, %v", listed, err)
	}
}

func (d *depot) mustSet(student string, from *commonv1.LocalDate, version int64, rides ...*busv1.StudentRide) *busv1.BusRider {
	d.t.Helper()
	res, err := d.set(andrea, student, from, version, "", rides...)
	if err != nil || res.Rider == nil {
		d.t.Fatalf("setting the rides: %v, %v", res, err)
	}
	return res.Rider
}

// told are who got a notice of the kind, by first name.
func (d *depot) told(kind string) string {
	return d.one(`SELECT coalesce(string_agg(u.first_name, ',' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

// text renders the last notice of the kind.
func (d *depot) text(kind string, l i18n.Locale) string {
	d.t.Helper()
	var payload []byte
	if err := d.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 ORDER BY created_at DESC, notification_id DESC LIMIT 1`, kind).Scan(&payload); err != nil {
		d.t.Fatal(err)
	}
	p, err := notify.ParseParams(payload)
	if err != nil {
		d.t.Fatal(err)
	}
	return bus.Renderers()[kind].Render(l, notify.View{Kind: kind, Params: p, Student: &notify.Student{FirstName: "Mael", LastName: "Wyss"}}).What
}

func (d *depot) riders() []*busv1.BusRider {
	d.t.Helper()
	res, err := d.svc.ListBusRiders(d.as(andrea), &busv1.ListBusRidersRequest{})
	if err != nil {
		d.t.Fatal(err)
	}
	return res.Riders
}

func (d *depot) rider(student string) *busv1.BusRider {
	d.t.Helper()
	for _, r := range d.riders() {
		if r.StudentId == student {
			return r
		}
	}
	d.t.Fatal("the child is not in the list")
	return nil
}

func routes(t testing.TB, d *depot, who string) *busv1.ListBusRoutesResponse {
	t.Helper()
	res, err := d.svc.ListBusRoutes(d.as(who), &busv1.ListBusRoutesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// UJ-03.S70: a line with its stops in order, the driver told, the times of a direction that does not run dropped.
func TestRoute_createdAndSaved(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	if len(now(r).Stops) != 3 || now(r).Stops[2].Name != "Bahnhof" || r.DriverName != "Beat Zimmermann" || r.Version != 1 {
		t.Fatalf("the line: %v", r)
	}
	if got := d.told(bus.KindDriverSet); got != "Beat" {
		t.Errorf("told: %q", got)
	}
	now(r).Stops[0], now(r).Stops[1] = now(r).Stops[1], now(r).Stops[0]
	now(r).HomeWeekdays, r.Name, r.Seats = nil, "Route Nordwest", 0
	r = d.save(r)
	if now(r).DepartsAt != "" || now(r).Stops[0].Name != "Dorfplatz" || now(r).Stops[0].HomeTime != "" || r.Version != 2 {
		t.Errorf("after the change: %v", r)
	}
	if got := d.text(bus.KindDriverRoute, i18n.DeCH); got != "Deine Linie Route Nordwest ändert sich ab 16.11.2026." {
		t.Errorf("the driver reads %q", got)
	}
	r.DriverUserId = ""
	d.save(r)
	if got := d.told(bus.KindDriverUnset); got != "Beat" {
		t.Errorf("told of the end: %q", got)
	}
	if got := d.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'bus_route'`); got != "3" {
		t.Errorf("%s audit rows", got)
	}
	// The secretary reads the lines, not the people who could drive them.
	if a, k := routes(t, d, andrea), routes(t, d, karin); len(a.Routes) != 1 || len(a.Drivers) != 0 || len(k.Drivers) != 1 {
		t.Errorf("read: %v, %v", a, k)
	}
}

func TestRoute_wrongEntries(t *testing.T) {
	d := newDepot(t)
	d.save(d.north())
	for message, change := range map[string]func(r *busv1.BusRoute){
		"name":        func(r *busv1.BusRoute) { r.Name = " " },
		"name_taken":  func(r *busv1.BusRoute) { r.Name = "route nord" },
		"seats":       func(r *busv1.BusRoute) { r.Seats = -1 },
		"driver":      func(r *busv1.BusRoute) { r.DriverUserId = d.user(karin) },
		"driver ":     func(r *busv1.BusRoute) { r.DriverUserId = "x" },
		"weekdays":    func(r *busv1.BusRoute) { now(r).OutWeekdays, now(r).HomeWeekdays = nil, nil },
		"arrives_at":  func(r *busv1.BusRoute) { now(r).ArrivesAt = "" },
		"departs_at":  func(r *busv1.BusRoute) { now(r).DepartsAt = "3 Uhr" },
		"stops":       func(r *busv1.BusRoute) { now(r).Stops = nil },
		"stop_name:2": func(r *busv1.BusRoute) { now(r).Stops[1].Name = "" },
		"stop_time:1": func(r *busv1.BusRoute) { now(r).Stops[0].OutTime = "07:50" }, // not before the arrival
		"stop_time:2": func(r *busv1.BusRoute) { now(r).Stops[1].HomeTime = "15:50" },
		"stop_time:3": func(r *busv1.BusRoute) { now(r).Stops[2].OutTime = "" },
		"route_id":    func(r *busv1.BusRoute) { r.Id = "x" },
		"site":        func(r *busv1.BusRoute) { r.SiteId = "x" },
		"site ":       func(r *busv1.BusRoute) { r.SiteId = key() },
		"from_day":    func(r *busv1.BusRoute) { r.Timetables[0].FromDay = &commonv1.LocalDate{} },
		"stops ":      func(r *busv1.BusRoute) { r.Timetables = nil },
		"stop_time:1 ": func(r *busv1.BusRoute) { // the bus drives out and stops nowhere
			for _, s := range now(r).Stops[:2] {
				s.OutTime = ""
			}
			now(r).Stops = now(r).Stops[:2]
		},
	} {
		r := d.north()
		r.Name = "Route Süd"
		change(r)
		_, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
		want(t, message, err, codes.InvalidArgument, strings.TrimSpace(message))
	}
	r := d.north()
	r.Name, now(r).Stops[0].Id = "Route Süd", key()
	_, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
	want(t, "a stop of another line", err, codes.InvalidArgument, "stops")
	_, err = d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: "x", Route: d.north()})
	want(t, "the key", err, codes.InvalidArgument, "idempotency_key")
}

// UJ-03.S71: two stops of two households, told to both guardians and the driver, never to one whom a pickup restriction names.
func TestRides_setForAWeek(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	got := d.mustSet(mael, day(2026, 11, 17), 0, ride(3, out, now(r).Stops[2]), ride(1, out, now(r).Stops[0]), ride(2, out, now(r).Stops[0]), ride(1, home, now(r).Stops[0]))
	if len(got.Plans) != 1 || len(got.Plans[0].Rides) != 4 || got.Plans[0].Rides[1].Direction != home || got.Plans[0].Rides[3].Time != "07:35" || got.Version != 1 || got.ClassName == "" {
		t.Fatalf("the rider: %v", got)
	}
	if who := d.told(bus.KindRidesSet); who != "Reto,Sandra" {
		t.Errorf("told: %q", who)
	}
	if text := d.text(bus.KindRidesSet, i18n.DeCH); text != "So fährt Mael mit dem Schulbus: Ab 17.11.2026 bis Ende Schuljahr (02.07.2027): Mo, Di hin 07:20 ab Hofmatt Abzweigung (Route Nord); Mi hin 07:35 ab Bahnhof (Route Nord); Mo zurück 16:10 bis Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
	if text := d.text(bus.KindDriverRides, i18n.En); text != "Line Route Nord: the rides of Mael Wyss change from 17.11.2026." {
		t.Errorf("the driver reads %q", text)
	}
	// The email names neither the child nor a stop.
	if n := d.one(`SELECT count(*)::text FROM background_jobs WHERE kind = 'notify.notice_email' AND (convert_from(payload, 'SQL_ASCII') LIKE '%Mael%' OR convert_from(payload, 'SQL_ASCII') LIKE '%Hofmatt%')`); n != "0" {
		t.Errorf("%s email jobs name the child or the stop", n)
	}
	// From December on another week, until Friday the 18th; today's stays until then.
	got = d.mustSet(mael, day(2026, 12, 1), 1, ride(4, out, now(r).Stops[1]))
	if len(got.Plans) != 2 || got.Plans[0].LastDay.Day != 30 || !got.Plans[1].Open || got.Plans[1].LastDay.Month != 7 {
		t.Errorf("two stretches: %v", got.Plans)
	}
	// The same week again tells nobody and writes no audit row.
	before := d.one(`SELECT (SELECT count(*) FROM notifications) || ' ' || (SELECT count(*) FROM admin_audit_log)`)
	d.mustSet(mael, day(2026, 12, 1), 2, ride(4, out, now(r).Stops[1]))
	if after := d.one(`SELECT (SELECT count(*) FROM notifications) || ' ' || (SELECT count(*) FROM admin_audit_log)`); after != before {
		t.Errorf("the same week again: %s, before %s", after, before)
	}

	// Reto may not learn where Mael is.
	d.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-1', '[2026-11-01,)', '2026-11-01' FROM guardians WHERE user_id = $2::uuid`, mael, d.user(reto))
	d.exec(`DELETE FROM notifications`)
	d.mustSet(mael, day(2026, 12, 1), 3)
	if who := d.told(bus.KindRidesSet); who != "Sandra" {
		t.Errorf("with the restriction: %q", who)
	}
	if text := d.text(bus.KindRidesSet, i18n.FrCH); text != "Dès le 01.12.2026, Mael ne prend plus le bus scolaire." {
		t.Errorf("no ride: %q", text)
	}
}

func TestRides_wrongEntries(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	from := day(2026, 11, 17)
	for _, c := range []struct {
		what, student string
		from          *commonv1.LocalDate
		version       int64
		rides         []*busv1.StudentRide
		code          codes.Code
		message       string
	}{
		{"no ID", "x", from, 0, nil, codes.InvalidArgument, "student_id"},
		{"an unknown child", key(), from, 0, nil, codes.NotFound, "student"},
		{"no day", mael, nil, 0, nil, codes.InvalidArgument, "from_day"},
		{"yesterday", mael, day(2026, 11, 15), 0, nil, codes.FailedPrecondition, "day_past"},
		{"after the last school year", mael, day(2031, 1, 1), 0, nil, codes.FailedPrecondition, "not_enrolled"},
		{"twice the same way", mael, from, 0, []*busv1.StudentRide{ride(1, out, now(r).Stops[0]), ride(1, out, now(r).Stops[1])}, codes.InvalidArgument, "rides"},
		{"a Saturday", mael, from, 0, []*busv1.StudentRide{ride(6, out, now(r).Stops[0])}, codes.InvalidArgument, "rides"},
		{"no direction", mael, from, 0, []*busv1.StudentRide{ride(1, 0, now(r).Stops[0])}, codes.InvalidArgument, "rides"},
		{"an unknown stop", mael, from, 0, []*busv1.StudentRide{ride(1, out, &busv1.BusStop{Id: key()})}, codes.InvalidArgument, "rides"},
		{"no bus home on Wednesday", mael, from, 0, []*busv1.StudentRide{ride(3, home, now(r).Stops[0])}, codes.InvalidArgument, "stop_not_served"},
		{"no stop at the station on the way home", mael, from, 0, []*busv1.StudentRide{ride(1, home, now(r).Stops[2])}, codes.InvalidArgument, "stop_not_served"},
		{"an old form", mael, from, 7, nil, codes.Aborted, "stale"},
	} {
		_, err := d.set(andrea, c.student, c.from, c.version, "", c.rides...)
		want(t, c.what, err, c.code, c.message)
	}
	_, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: from, LastDay: day(2026, 11, 16)})
	want(t, "the last day before the first", err, codes.InvalidArgument, "last_day")
	for field, req := range map[string]*busv1.SetStudentRidesRequest{
		"override_reason": {OverrideReason: strings.Repeat("x", 501)}, "message": {Message: strings.Repeat("x", 501)},
	} {
		req.IdempotencyKey, req.StudentId, req.FromDay = key(), mael, from
		_, err := d.svc.SetStudentRides(d.as(andrea), req)
		want(t, field, err, codes.InvalidArgument, field)
	}
	_, err = d.svc.ListBusRiders(d.as(andrea), &busv1.ListBusRidersRequest{RouteId: "x"})
	want(t, "the filter", err, codes.InvalidArgument, "route_id")
}

// UJ-03.E71: a full trip is a warning that saves nothing without a reason; the reason stays with the ride, and the fullest day counts.
func TestRides_aFullTrip(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north()) // two seats
	leo, mael, anna := d.student("Leo", "Keller"), d.student("Mael", "Wyss"), d.student("Anna", "Nussbaum")
	d.mustSet(leo, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[1]))
	d.mustSet(mael, day(2026, 12, 1), 0, ride(2, out, now(r).Stops[0])) // begins later
	if res, err := d.set(andrea, anna, day(2026, 11, 17), 0, "", ride(2, out, now(r).Stops[0]), ride(2, home, now(r).Stops[0])); err != nil || res.Rider != nil ||
		len(res.OverSeats) != 1 || res.OverSeats[0].Riders != 3 || res.OverSeats[0].Seats != 2 || res.OverSeats[0].Direction != out {
		t.Fatalf("without a reason: %v, %v", res, err)
	}
	if n := d.one(`SELECT count(*)::text FROM bus_subscriptions WHERE student_id = $1::uuid`, anna); n != "0" {
		t.Errorf("%s rides without a reason", n)
	}
	// Until the end of November there is a place.
	res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: anna, FromDay: day(2026, 11, 17), LastDay: day(2026, 11, 30),
		Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[0])}})
	if err != nil || res.Rider == nil || res.Rider.Plans[0].LastDay.Day != 30 {
		t.Fatalf("while there is a place: %v, %v", res, err)
	}
	res, err = d.set(andrea, anna, day(2026, 12, 1), 1, "Geschwister fahren mit", ride(2, out, now(r).Stops[0]))
	if err != nil || res.Rider == nil || res.Rider.Plans[1].Rides[0].OverrideReason != "Geschwister fahren mit" {
		t.Fatalf("with a reason: %v, %v", res, err)
	}
	if got := d.one(`SELECT reason || ' ' || override FROM admin_audit_log WHERE action = 'BUS_RIDES_SET' ORDER BY entry_id DESC LIMIT 1`); got != "Geschwister fahren mit true" {
		t.Errorf("the audit row: %q", got)
	}
	// Another day of her week does not ask again about the trip she rides on already, and the reason stays.
	res, err = d.set(andrea, anna, day(2026, 12, 2), 2, "", ride(2, out, now(r).Stops[1]), ride(4, out, now(r).Stops[1]))
	if err != nil || res.Rider == nil || len(res.OverSeats) != 0 || res.Rider.Plans[2].Rides[0].OverrideReason == "" || res.Rider.Plans[2].Rides[1].OverrideReason != "" {
		t.Errorf("another day: %v, %v", res, err)
	}
}

// UJ-03.E70: a stop that is taken away and a time that changes name the children first; only the answer to exactly that saves.
func TestRoute_changedWhileInUse(t *testing.T) {
	d := newDepot(t)
	d.clock.Set(time.Date(2026, 11, 10, 6, 0, 0, 0, clock.Zurich))
	r := d.save(d.north())
	leo, mael := d.student("Leo", "Keller"), d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 10), 0, ride(2, out, now(r).Stops[0]), ride(4, out, now(r).Stops[1]))
	d.clock.Set(time.Date(2026, 11, 17, 6, 0, 0, 0, clock.Zurich))
	d.exec(`DELETE FROM notifications`)
	now(r).Stops = now(r).Stops[1:]
	now(r).Stops[0].OutTime = "07:30"
	ask := func(confirm string) (*busv1.SaveBusRouteResponse, error) {
		return d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r, AffectedKey: confirm})
	}
	first, err := ask("")
	if err != nil || first.Route != nil || len(first.Affected) != 1 || len(first.Affected[0].Changes) != 2 || first.Affected[0].Changes[0].StopAfter != "" ||
		first.Affected[0].Changes[1].TimeBefore != "07:28" || first.Affected[0].Changes[1].TimeAfter != "07:30" || first.Affected[0].StudentName != "Mael Wyss" {
		t.Fatalf("the question: %v, %v", first, err)
	}
	// Leo joins between the question and the answer: it is asked again, and nothing is saved.
	d.mustSet(leo, day(2026, 11, 18), 0, ride(5, out, now(r).Stops[0]))
	again, err := ask(first.AffectedKey)
	if err != nil || again.Route != nil || len(again.Affected) != 2 || again.AffectedKey == first.AffectedKey {
		t.Fatalf("the second question: %v, %v", again, err)
	}
	if n := d.one(`SELECT count(*)::text FROM bus_timetables`); n != "2" || d.told(bus.KindRouteChanged) != "" {
		t.Error("the question changed something")
	}
	saved, err := ask(again.AffectedKey)
	if err != nil || saved.Route == nil || len(now(saved.Route).Stops) != 2 || saved.Route.Riders != 2 {
		t.Fatalf("saved: %v, %v", saved, err)
	}
	if who := d.told(bus.KindRouteChanged); who != "Mirjam,Reto,Sandra" {
		t.Errorf("told: %q", who)
	}
	if n := d.one(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1 AND n.kind = $2`, beat, bus.KindDriverRoute); n != "1" {
		t.Errorf("the driver has %s notices", n)
	}
	// What was agreed stands, although the bus no longer stops there.
	if got := d.one(`SELECT string_agg(weekday || ' ' || valid_period::text, '; ' ORDER BY weekday) FROM bus_subscriptions WHERE student_id = $1::uuid`, mael); got != "2 [2026-11-10,); 4 [2026-11-10,)" {
		t.Errorf("the rides: %s", got)
	}
	// A form of Mael's rides that was open is stale.
	_, err = d.set(andrea, mael, day(2026, 11, 18), 1, "")
	want(t, "the open form", err, codes.Aborted, "stale")
	// An old form of the line too.
	r.Version = 1
	_, err = ask("")
	want(t, "the old line", err, codes.Aborted, "stale")

	// The line goes: everybody loses the rides, the past stays.
	gone := &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: 2}
	res, err := d.svc.RemoveBusRoute(d.as(karin), gone)
	if err != nil || res.Removed || len(res.Affected) != 2 {
		t.Fatalf("the question before the removal: %v, %v", res, err)
	}
	gone.AffectedKey = res.AffectedKey
	if res, err = d.svc.RemoveBusRoute(d.as(karin), gone); err != nil || !res.Removed {
		t.Fatalf("removed: %v, %v", res, err)
	}
	if p := d.rider(mael).Plans; len(routes(t, d, andrea).Routes) != 0 || len(p) != 1 || p[0].Rides[0].Time+p[0].Rides[1].Time != "" {
		t.Errorf("the line is left, or a ride that a trip makes: %v", p)
	}
	if text := d.text(bus.KindDriverEnds, i18n.DeCH); text != "Deine Linie Route Nord fährt nicht mehr." {
		t.Errorf("the driver reads %q", text)
	}
	if text := d.text(bus.KindRouteChanged, i18n.DeCH); text != "Die Linie Route Nord ändert sich. Für Mael: Ab 19.11.2026: Do hin 07:30 ab Dorfplatz (Route Nord) → keine Fahrt." {
		t.Errorf("the family reads %q", text)
	}
	_, err = d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: 3})
	want(t, "removed twice", err, codes.NotFound, "route")
	_, err = d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: "x"})
	want(t, "no ID", err, codes.InvalidArgument, "route_id")
}

// A child who leaves the school is no rider any more: she takes no seat, is in no count and nobody is told about her.
func TestRides_ofAChildWhoLeft(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-01') WHERE student_id = $1::uuid`, mael)
	if n := routes(t, d, karin).Routes[0].Riders; n != 1 {
		t.Errorf("before she leaves: %d riders", n)
	}
	d.clock.Set(time.Date(2026, 12, 1, 8, 0, 0, 0, clock.Zurich))
	if n := routes(t, d, karin).Routes[0].Riders; n != 0 {
		t.Errorf("after she left: %d riders", n)
	}
	for _, x := range d.riders() {
		if x.StudentId == mael {
			t.Error("she is still in the list")
		}
	}
	res, err := d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: r.Version})
	if err != nil || !res.Removed {
		t.Errorf("the line without riders: %v, %v", res, err)
	}
}

// The last seat goes to one of two children entered at the same moment.
func TestRides_twoForTheLastSeat(t *testing.T) {
	d := newDepot(t)
	line := d.north()
	line.Seats = 1
	r := d.save(line)
	type answer struct {
		res *busv1.SetStudentRidesResponse
		err error
	}
	answers := make(chan answer, 2)
	office, stop := d.as(andrea), now(r).Stops[0]
	for _, id := range []string{d.student("Leo", "Keller"), d.student("Mael", "Wyss")} {
		go func() {
			res, err := d.svc.SetStudentRides(office, &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: id, FromDay: day(2026, 11, 17), Rides: []*busv1.StudentRide{ride(2, out, stop)}})
			answers <- answer{res, err}
		}()
	}
	saved, asked := 0, 0
	for range 2 {
		a := <-answers
		if a.err != nil {
			t.Fatal(a.err)
		}
		if a.res.Rider != nil {
			saved++
		} else if len(a.res.OverSeats) == 1 {
			asked++
		}
	}
	if saved != 1 || asked != 1 {
		t.Errorf("%d saved, %d asked", saved, asked)
	}
}

// A repeated call with the same key gets the first answer; without a session nothing is read or written.
func TestRides_repeatedAndWithoutASession(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	req := &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: d.student("Mael", "Wyss"), FromDay: day(2026, 11, 17), Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[0])}}
	for range 2 {
		if res, err := d.svc.SetStudentRides(d.as(andrea), req); err != nil || res.Rider.GetVersion() != 1 {
			t.Fatalf("%v, %v", res, err)
		}
	}
	_, err := d.svc.SetStudentRides(d.as(karin), req)
	want(t, "somebody else's key", err, codes.InvalidArgument, "idempotency_key")
	nobody := context.Background()
	for name, call := range map[string]func() error{
		"the lines":  func() error { _, err := d.svc.ListBusRoutes(nobody, nil); return err },
		"a line":     func() error { _, err := d.svc.SaveBusRoute(nobody, nil); return err },
		"no line":    func() error { _, err := d.svc.RemoveBusRoute(nobody, nil); return err },
		"the riders": func() error { _, err := d.svc.SetStudentRides(nobody, nil); return err },
	} {
		if status.Code(call()) != codes.Unauthenticated {
			t.Errorf("%s without a session", name)
		}
	}
	if res, err := d.svc.ListBusRiders(d.as(andrea), &busv1.ListBusRidersRequest{RouteId: r.Id}); err != nil || len(res.Riders) != 1 {
		t.Errorf("the riders of the line: %v, %v", res, err)
	}
}
