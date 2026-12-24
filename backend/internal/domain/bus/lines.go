package bus

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

type day = commonv1.LocalDate

// EventPlan is the type of the live event of a change of the lines or the rides.
var EventPlan = string((&busv1.BusPlanChanged{}).ProtoReflect().Descriptor().FullName())

const (
	maxName  = 60
	maxStops = 40
	maxSeats = 200
	maxText  = 500
	outward  = "OUT"
	homeward = "HOME"
)

var directions = []string{outward, homeward}

// Service implements BusRouteService.
type Service struct {
	busv1.UnimplementedBusRouteServiceServer
	run command.Runner
}

// NewService returns the service.
func NewService(run command.Runner) *Service { return &Service{run: run} }

// period is a stretch of days [From, To); To zero: it goes on.
type period struct{ From, To time.Time }

func (p period) on(d time.Time) bool { return !p.From.After(d) && (p.To.IsZero() || p.To.After(d)) }

// and is what two stretches have in common; ok is false for none.
func (p period) and(o period) (period, bool) {
	out := p
	if o.From.After(out.From) {
		out.From = o.From
	}
	if out.To.IsZero() || (!o.To.IsZero() && o.To.Before(out.To)) {
		out.To = o.To
	}
	return out, out.To.IsZero() || out.From.Before(out.To)
}

// first and last day as the wire has them.
func (p period) wire() (from, last *day) {
	from = command.WireDay(p.From)
	if !p.To.IsZero() {
		last = command.WireDay(p.To.AddDate(0, 0, -1))
	}
	return from, last
}

// call is a stop of one trip: when the bus is there.
type call struct {
	StopID, Name, Time string
	Position           int
}

// timetable is when a line runs in one direction on a stretch of days.
type timetable struct {
	period
	ID, Direction string
	Days          command.Weekdays
	School        string // when the way out arrives at the school, when the way home leaves it
	Calls         []call
}

func (t timetable) call(stopID string) (call, bool) {
	i := slices.IndexFunc(t.Calls, func(c call) bool { return c.StopID == stopID })
	if i < 0 {
		return call{}, false
	}
	return t.Calls[i], true
}

// same reports whether the bus runs in the same way in both.
func (t timetable) same(o timetable) bool {
	return t.Days == o.Days && t.School == o.School && slices.Equal(t.Calls, o.Calls)
}

// left reports whether the trip of the day at now has left already: the bus is past its first stop, or has left the school.
func (t timetable) left(now time.Time) bool {
	z := now.In(clock.Zurich)
	if !t.Days.Has(int(z.Weekday())) {
		return false
	}
	at := t.School
	if t.Direction == outward {
		for _, c := range t.Calls {
			at = min(at, c.Time)
		}
	}
	return z.Format("15:04") >= at
}

// stop is a stop of a line on a stretch of days; Out and Home are "07:28" or "".
type stop struct {
	ID, Name, Out, Home string
	// fresh: the school admin has said that it is another stop than the one the line had under this name.
	fresh bool
}

// knownStop is a stop that the line has or had, under its last name, with the directions in which the bus ever stopped there; both when only a
// timetable had it that was withdrawn before it began.
type knownStop struct {
	ID, Name  string
	Out, Home bool
	// Last is the last day of its last timetable, zero when that one goes on or there is none.
	Last time.Time
}

// knownStops reads every stop of a line, by name.
func knownStops(ctx context.Context, db command.Querier, routeID string) ([]knownStop, error) {
	rows, err := db.Query(ctx, `
		SELECT s.stop_id::text, s.name, coalesce(bool_or(t.direction = 'OUT'), true), coalesce(bool_or(t.direction = 'HOME'), true),
		       CASE WHEN NOT coalesce(bool_or(upper_inf(t.valid_period)), true) THEN max(upper(t.valid_period)) - 1 END
		FROM bus_stops s LEFT JOIN (bus_timetable_stops c JOIN bus_timetables t USING (timetable_id)) ON c.stop_id = s.stop_id
		WHERE s.route_id = $1::uuid GROUP BY s.stop_id ORDER BY lower(s.name), s.stop_id`, routeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (k knownStop, err error) {
		var last *time.Time
		err = row.Scan(&k.ID, &k.Name, &k.Out, &k.Home, &last)
		k.Last = end(last)
		return k, err
	})
}

func (s stop) at(direction string) string {
	if direction == outward {
		return s.Out
	}
	return s.Home
}

// version is the timetable of both directions on a stretch of days.
type version struct {
	period
	OutDays, HomeDays    command.Weekdays
	ArrivesAt, DepartsAt string
	Stops                []stop
}

func (v version) stop(id string) (stop, bool) {
	i := slices.IndexFunc(v.Stops, func(s stop) bool { return s.ID == id })
	if i < 0 {
		return stop{}, false
	}
	return v.Stops[i], true
}

func (v version) wire() *busv1.BusTimetable {
	out := &busv1.BusTimetable{OutWeekdays: v.OutDays.List(), ArrivesAt: v.ArrivesAt, HomeWeekdays: v.HomeDays.List(), DepartsAt: v.DepartsAt}
	out.FromDay, out.LastDay = v.period.wire()
	for _, s := range v.Stops {
		out.Stops = append(out.Stops, &busv1.BusStop{Id: s.ID, Name: s.Name, OutTime: s.Out, HomeTime: s.Home})
	}
	return out
}

// table is the timetable of one direction; ok is false when the bus does not drive in it.
func (v version) table(direction string) (t timetable, ok bool) {
	t = timetable{period: v.period, Direction: direction, Days: v.OutDays, School: v.ArrivesAt}
	if direction == homeward {
		t.Days, t.School = v.HomeDays, v.DepartsAt
	}
	for i, s := range v.Stops {
		if at := s.at(direction); at != "" {
			t.Calls = append(t.Calls, call{StopID: s.ID, Name: s.Name, Time: at, Position: i})
		}
	}
	return t, t.Days != 0
}

// route is a line that is in use or still to come.
type route struct {
	ID, Name         string
	Seats            int32
	DriverID, Driver string
	SiteID, Site     string
	Version          int64
	// Tables are its timetables that hold today or later, by direction and day.
	Tables []timetable
}

// table is the timetable of the direction that holds on the day.
func (r route) table(direction string, day time.Time) (timetable, bool) {
	i := slices.IndexFunc(r.Tables, func(t timetable) bool { return t.Direction == direction && t.on(day) })
	if i < 0 {
		return timetable{}, false
	}
	return r.Tables[i], true
}

// start is the first day on which a change of today still reaches the trip of the direction: tomorrow once today's trip has left.
func (r route) start(direction string, now time.Time) time.Time {
	today := command.Today(now)
	if t, ok := r.table(direction, today); ok && t.left(now) {
		return today.AddDate(0, 0, 1)
	}
	return today
}

// versions are the stretches of days with the same timetable, from today on. A change of today that came after the morning trip holds for
// the way out from tomorrow on: it reads as one timetable from today on, unless the other direction really changes tomorrow.
func (r route) versions(now time.Time) []version {
	today := command.Today(now)
	tomorrow := today.AddDate(0, 0, 1)
	over := map[string]bool{} // no trip of the direction leaves any more today
	for _, direction := range directions {
		t, ok := r.table(direction, today)
		over[direction] = ok && (t.left(now) || !t.Days.Has(int(today.Weekday())))
	}
	apart := slices.ContainsFunc(r.Tables, func(t timetable) bool {
		return !over[t.Direction] && (t.From.Equal(tomorrow) || t.To.Equal(tomorrow))
	})
	var tables []timetable
	cuts := []time.Time{today}
	for _, t := range r.Tables {
		if over[t.Direction] && !apart {
			if t.To.Equal(tomorrow) {
				continue
			}
			if t.From.Equal(tomorrow) {
				t.From = today
			}
		}
		if t.From.Before(today) {
			t.From = today
		}
		tables = append(tables, t)
		cuts = append(cuts, t.From)
		if !t.To.IsZero() {
			cuts = append(cuts, t.To)
		}
	}
	var out []version
	for _, p := range stretches(cuts) {
		v := version{period: p}
		at := map[string]int{}
		for _, t := range tables {
			if !t.on(p.From) {
				continue
			}
			if t.Direction == outward {
				v.OutDays, v.ArrivesAt = t.Days, t.School
			} else {
				v.HomeDays, v.DepartsAt = t.Days, t.School
			}
			for _, c := range t.Calls {
				i := slices.IndexFunc(v.Stops, func(s stop) bool { return s.ID == c.StopID })
				if i < 0 {
					v.Stops, i = append(v.Stops, stop{ID: c.StopID, Name: c.Name}), len(v.Stops)
					at[c.StopID] = c.Position
				}
				if t.Direction == outward {
					v.Stops[i].Out = c.Time
				} else {
					v.Stops[i].Home = c.Time
				}
			}
		}
		if len(v.Stops) == 0 {
			continue
		}
		slices.SortStableFunc(v.Stops, func(a, b stop) int { return at[a.ID] - at[b.ID] })
		out = append(out, v)
	}
	return out
}

// stretches cuts the days from the earliest cut on.
func stretches(cuts []time.Time) []period {
	slices.SortFunc(cuts, time.Time.Compare)
	cuts = slices.Compact(cuts)
	out := make([]period, len(cuts))
	for i, from := range cuts {
		out[i].From = from
		if i+1 < len(cuts) {
			out[i].To = cuts[i+1]
		}
	}
	return out
}

// on is the version that holds on the day, the zero version for none.
func on(list []version, day time.Time) version {
	if i := slices.IndexFunc(list, func(v version) bool { return v.on(day) }); i >= 0 {
		return list[i]
	}
	return version{}
}

func (r route) wire(now time.Time, riders int32, known []knownStop) *busv1.BusRoute {
	out := &busv1.BusRoute{Id: r.ID, Name: r.Name, Seats: r.Seats, DriverUserId: r.DriverID, DriverName: r.Driver, SiteId: r.SiteID, Version: r.Version, Riders: riders}
	for _, k := range known {
		x := &busv1.KnownStop{Id: k.ID, Name: k.Name, Out: k.Out, Home: k.Home}
		if !k.Last.IsZero() {
			x.LastDay = command.WireDay(k.Last)
		}
		out.KnownStops = append(out.KnownStops, x)
	}
	for _, v := range r.versions(now) {
		out.Timetables = append(out.Timetables, v.wire())
	}
	return out
}

// countRiders is how many children who are at the school have agreed to ride each line today or later.
func countRiders(ctx context.Context, db command.Querier, today time.Time) (map[string]int32, error) {
	rows, err := db.Query(ctx, `
		SELECT s.route_id::text, count(DISTINCT b.student_id)::int FROM bus_subscriptions b JOIN bus_stops s USING (stop_id)
		LEFT JOIN LATERAL (SELECT min(upper(y.period)) AS ends FROM academic_years y WHERE upper(y.period) > lower(b.valid_period)) y ON true
		WHERE EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = b.student_id AND e.active_period && b.valid_period * daterange($1::date, CASE WHEN y.ends IS NOT NULL THEN greatest(y.ends, $1::date) END))
		GROUP BY 1`, command.ISO(today))
	if err != nil {
		return nil, err
	}
	out := map[string]int32{}
	var id string
	var n int32
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil })
	return out, err
}

// audited is the line with every timetable from today on as the audit row holds it; "" for no line.
func (r route) audited(now time.Time) string {
	versions := r.versions(now)
	if r.ID == "" || len(versions) == 0 {
		return ""
	}
	tables := make([]map[string]any, 0, len(versions))
	for _, v := range versions {
		stops := make([]string, 0, len(v.Stops))
		for _, s := range v.Stops {
			stops = append(stops, s.Name+" "+s.Out+"/"+s.Home)
		}
		t := map[string]any{"from": command.ISO(v.From), "out": v.OutDays.List(), "arrives": v.ArrivesAt, "home": v.HomeDays.List(), "departs": v.DepartsAt, "stops": stops}
		if !v.To.IsZero() {
			t["last"] = command.ISO(v.To.AddDate(0, 0, -1))
		}
		tables = append(tables, t)
	}
	b, _ := json.Marshal(map[string]any{"name": r.Name, "seats": r.Seats, "driver": r.Driver, "site": r.Site, "timetables": tables})
	return string(b)
}

// readRoutes reads the lines that run today or later with their timetables, by name; an ID narrows it to one.
func readRoutes(ctx context.Context, db command.Querier, today time.Time, id string) ([]route, error) {
	rows, err := db.Query(ctx, `
		SELECT r.route_id::text, r.name, coalesce(r.seats, 0), coalesce(r.driver_user_id::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''),
		       coalesce(r.site_id::text, ''), coalesce(x.name, ''), r.row_version
		FROM bus_routes r LEFT JOIN users u ON u.user_id = r.driver_user_id LEFT JOIN sites x ON x.site_id = r.site_id
		WHERE ($2 = '' OR r.route_id = NULLIF($2, '')::uuid)
		  AND EXISTS (SELECT 1 FROM bus_timetables t WHERE t.route_id = r.route_id AND (upper_inf(t.valid_period) OR upper(t.valid_period) > $1::date))
		ORDER BY lower(r.name), r.route_id`, command.ISO(today), id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r route, err error) {
		err = row.Scan(&r.ID, &r.Name, &r.Seats, &r.DriverID, &r.Driver, &r.SiteID, &r.Site, &r.Version)
		return
	})
	if err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT t.route_id::text, t.timetable_id::text, t.direction, lower(t.valid_period), upper(t.valid_period), t.weekdays, to_char(t.school_time, 'HH24:MI'),
		       s.stop_id::text, s.name, to_char(s.stops_at, 'HH24:MI'), s.position
		FROM bus_timetables t JOIN bus_timetable_stops s USING (timetable_id)
		WHERE ($2 = '' OR t.route_id = NULLIF($2, '')::uuid) AND (upper_inf(t.valid_period) OR upper(t.valid_period) > $1::date)
		ORDER BY t.route_id, t.direction DESC, lower(t.valid_period), s.position, s.stop_id`, command.ISO(today), id)
	if err != nil {
		return nil, err
	}
	var of string
	var t timetable
	var to *time.Time
	var c call
	_, err = pgx.ForEachRow(rows, []any{&of, &t.ID, &t.Direction, &t.From, &to, &t.Days, &t.School, &c.StopID, &c.Name, &c.Time, &c.Position}, func() error {
		i := slices.IndexFunc(out, func(r route) bool { return r.ID == of })
		if i < 0 {
			return nil
		}
		t.To = end(to)
		tables := &out[i].Tables
		if n := len(*tables); n == 0 || (*tables)[n-1].ID != t.ID {
			*tables = append(*tables, t)
		}
		last := &(*tables)[len(*tables)-1]
		last.Calls = append(last.Calls, c)
		return nil
	})
	return out, err
}

func end(to *time.Time) time.Time {
	if to == nil {
		return time.Time{}
	}
	return *to
}

// readRoute reads one line.
func readRoute(ctx context.Context, db command.Querier, today time.Time, id string) (route, error) {
	list, err := readRoutes(ctx, db, today, id)
	if err != nil {
		return route{}, err
	}
	if len(list) == 0 {
		return route{}, command.Missing("route")
	}
	return list[0], nil
}

// ListBusRoutes lists the lines, for the school admin with the people who can drive one.
func (s *Service) ListBusRoutes(ctx context.Context, _ *busv1.ListBusRoutesRequest) (*busv1.ListBusRoutesResponse, error) {
	who, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &busv1.ListBusRoutesResponse{}
	err = s.run.Read(ctx, "reading the lines", func(tx pgx.Tx, now time.Time) error {
		routes, err := readRoutes(ctx, tx, command.Today(now), "")
		if err != nil {
			return err
		}
		riders, err := countRiders(ctx, tx, command.Today(now))
		if err != nil {
			return err
		}
		for _, r := range routes {
			known, err := knownStops(ctx, tx, r.ID)
			if err != nil {
				return err
			}
			// A line whose last trip has left today is over.
			if w := r.wire(now, riders[r.ID], known); len(w.Timetables) > 0 {
				out.Routes = append(out.Routes, w)
			}
		}
		var id, name string
		rows, err := tx.Query(ctx, `SELECT site_id::text, name FROM sites WHERE (SELECT count(*) FROM sites) > 1 ORDER BY lower(name), site_id`)
		if err != nil {
			return err
		}
		if _, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			out.Sites = append(out.Sites, &busv1.BusSite{Id: id, Name: name})
			return nil
		}); err != nil {
			return err
		}
		if !authz.Allow(command.Subject(who), authz.ActionDailySettings) {
			return nil
		}
		if rows, err = tx.Query(ctx, `
			SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status <> 'LOCKED' ORDER BY last_name, first_name, user_id`,
			int32(authz.RoleBusDriver), now); err != nil {
			return err
		}
		_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			out.Drivers = append(out.Drivers, &busv1.BusDriver{UserId: id, Name: name})
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// clean checks a line of a request with its one timetable; From is zero when the request names no day.
func clean(w *busv1.BusRoute) (r route, v version, err error) {
	r = route{ID: w.GetId(), DriverID: w.GetDriverUserId(), SiteID: w.GetSiteId(), Seats: w.GetSeats()}
	if r.ID != "" && !command.IsUUID(r.ID) {
		return r, v, command.Invalid("route_id")
	}
	if r.Name, err = command.Name("name", w.GetName(), maxName); err != nil {
		return r, v, err
	}
	if r.Seats < 0 || r.Seats > maxSeats {
		return r, v, command.Invalid("seats")
	}
	if r.DriverID != "" && !command.IsUUID(r.DriverID) {
		return r, v, command.Invalid("driver")
	}
	if r.SiteID != "" && !command.IsUUID(r.SiteID) {
		return r, v, command.Invalid("site")
	}
	if len(w.GetTimetables()) != 1 {
		return r, v, command.Invalid("stops")
	}
	v, err = cleanTimetable(w.GetTimetables()[0])
	return r, v, err
}

func cleanTimetable(w *busv1.BusTimetable) (v version, err error) {
	if v.From, err = optionalDay(w.GetFromDay()); err != nil {
		return v, err
	}
	var ok1, ok2 bool
	v.OutDays, ok1 = command.ParseWeekdays(w.GetOutWeekdays())
	v.HomeDays, ok2 = command.ParseWeekdays(w.GetHomeWeekdays())
	if !ok1 || !ok2 || v.OutDays|v.HomeDays == 0 {
		return v, command.Invalid("weekdays")
	}
	// A direction without a weekday has no time, so a form that still holds one loses it.
	if v.OutDays != 0 {
		if v.ArrivesAt, err = command.Clock("arrives_at", w.GetArrivesAt()); err != nil || v.ArrivesAt == "" {
			return v, command.Invalid("arrives_at")
		}
	}
	if v.HomeDays != 0 {
		if v.DepartsAt, err = command.Clock("departs_at", w.GetDepartsAt()); err != nil || v.DepartsAt == "" {
			return v, command.Invalid("departs_at")
		}
	}
	if n := len(w.GetStops()); n == 0 || n > maxStops {
		return v, command.Invalid("stops")
	}
	for i, x := range w.GetStops() {
		s, err := cleanStop(v, x, strconv.Itoa(i+1))
		if err != nil {
			return v, err
		}
		v.Stops = append(v.Stops, s)
	}
	// A direction that runs stops somewhere.
	for _, direction := range directions {
		if t, runs := v.table(direction); runs && len(t.Calls) == 0 {
			return v, command.Invalid("stop_time:1")
		}
	}
	return v, nil
}

func cleanStop(v version, x *busv1.BusStop, n string) (stop, error) {
	s := stop{ID: x.GetId(), fresh: x.GetFresh()}
	if _, twice := v.stop(s.ID); s.ID != "" && (twice || !command.IsUUID(s.ID)) {
		return s, command.Invalid("stops")
	}
	var err error
	if s.Name, err = command.Name("stop_name:"+n, x.GetName(), maxName); err != nil {
		return s, err
	}
	wrong := command.Invalid("stop_time:" + n)
	if v.OutDays != 0 {
		if s.Out, err = command.Clock("", x.GetOutTime()); err != nil || (s.Out != "" && s.Out >= v.ArrivesAt) {
			return s, wrong
		}
	}
	if v.HomeDays != 0 {
		if s.Home, err = command.Clock("", x.GetHomeTime()); err != nil || (s.Home != "" && s.Home <= v.DepartsAt) {
			return s, wrong
		}
	}
	if s.Out == "" && s.Home == "" {
		return s, wrong
	}
	return s, nil
}

func optionalDay(d *day) (time.Time, error) {
	if d == nil {
		return time.Time{}, nil
	}
	t, ok := command.Day(d)
	if !ok {
		return t, command.Invalid("from_day")
	}
	return t, nil
}

// fromDay is the day a change begins: the one asked for, today or later, or today.
func fromDay(asked, today time.Time) (time.Time, error) {
	if asked.IsZero() {
		return today, nil
	}
	if asked.Before(today) {
		return asked, command.Refused("day_past")
	}
	return asked, nil
}

// planID is the entity of the live events: there is one plan of the bus.
const planID = "00000000-0000-0000-0000-000000000000"

func announce(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: EventPlan, EntityID: planID, RowVersion: now.UnixMicro()})
}

func wireDirection(d string) busv1.BusDirection {
	if d == outward {
		return busv1.BusDirection_BUS_DIRECTION_OUT
	}
	return busv1.BusDirection_BUS_DIRECTION_HOME
}

func directionName(d busv1.BusDirection) (string, bool) {
	switch d {
	case busv1.BusDirection_BUS_DIRECTION_OUT:
		return outward, true
	case busv1.BusDirection_BUS_DIRECTION_HOME:
		return homeward, true
	}
	return "", false
}
