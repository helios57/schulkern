package bus

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// lockPlan makes the changes of the bus wait for each other: a line that changes while a child moves to another one would tell the wrong
// people and count the wrong seats, whichever of the two is locked first.
func lockPlan(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('bus.plan'))`)
	return err
}

// checkRoute compares the version of a line. The caller holds the plan.
func checkRoute(ctx context.Context, tx pgx.Tx, id string, version int64) error {
	var now int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM bus_routes WHERE route_id = $1::uuid FOR UPDATE`, id).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return command.Missing("route")
	}
	if err != nil {
		return err
	}
	if now != version {
		return command.Stale()
	}
	return nil
}

// schedule is a change of the timetables of a line: the version that holds from a day on, a line without one from then on ends.
type schedule struct {
	next version
	from time.Time
	// opened is the first day of the version that is changed when it is still to come, zero otherwise.
	opened time.Time
	// endLater drops what begins later, a planned end too.
	endLater bool
	// ends: the line ends on the day before from, also when it was to end earlier.
	ends bool
}

// tables are the timetables of the line after the change.
func (c schedule) tables(before route, now time.Time) ([]timetable, error) {
	list, held := before.Tables, before.versions(now)
	if last := before.end(); c.ends && !last.IsZero() && last.Before(c.from) {
		// It runs longer than planned: the timetable of its last day goes on.
		list = slices.Clone(list)
		for i := range list {
			if list[i].To.Equal(last) {
				list[i].To = c.from
			}
		}
		return list, nil
	}
	if !c.opened.IsZero() {
		v := on(held, c.opened)
		if !v.From.Equal(c.opened) {
			return nil, command.Stale()
		}
		if !c.from.Equal(c.opened) {
			// It moves to another day: on its days each direction goes on as on the day before. A direction may have begun another
			// timetable on another day, so both are taken back on their own.
			for _, direction := range directions {
				t, runs := before.table(direction, c.opened.AddDate(0, 0, -1))
				t.period, t.ID, t.Direction = v.period, "", direction
				list = replace(list, t, runs)
			}
			list = whole(list)
			held = route{Tables: list}.versions(now)
		}
	}
	var until time.Time
	if !c.endLater {
		if v := on(held, c.from); len(v.Stops) > 0 {
			until = v.To
		} else if i := slices.IndexFunc(held, func(v version) bool { return v.From.After(c.from) }); i >= 0 {
			until = held[i].From
		}
	}
	for _, direction := range directions {
		at := period{From: c.from, To: until}
		if first := before.start(direction, now); first.After(at.From) {
			at.From = first
		}
		if !at.To.IsZero() && !at.From.Before(at.To) {
			continue
		}
		t, runs := c.next.table(direction)
		t.period = at
		list = replace(list, t, runs)
	}
	return whole(list), nil
}

// whole puts timetables of a direction that follow each other and say the same into one, the first of them.
func whole(tables []timetable) []timetable {
	slices.SortStableFunc(tables, func(a, b timetable) int { return cmp.Or(cmp.Compare(a.Direction, b.Direction), a.From.Compare(b.From)) })
	var out []timetable
	for _, t := range tables {
		if n := len(out); n > 0 && out[n-1].Direction == t.Direction && out[n-1].To.Equal(t.From) && out[n-1].same(t) {
			out[n-1].To = t.To
			continue
		}
		out = append(out, t)
	}
	return out
}

// end is the first day without the line, zero when it goes on.
func (r route) end() (last time.Time) {
	for _, t := range r.Tables {
		if t.To.IsZero() {
			return t.To
		}
		if t.To.After(last) {
			last = t.To
		}
	}
	return last
}

// replace puts the timetable on its days; without a trip in the direction these days only become free.
func replace(tables []timetable, next timetable, runs bool) []timetable {
	var out []timetable
	for _, t := range tables {
		if _, both := t.and(next.period); t.Direction != next.Direction || !both {
			out = append(out, t)
			continue
		}
		if t.From.Before(next.From) {
			head := t
			head.To = next.From
			out = append(out, head)
			t.ID = ""
		}
		if !next.To.IsZero() && (t.To.IsZero() || t.To.After(next.To)) {
			t.From = next.To
			out = append(out, t)
		}
	}
	if !runs {
		return out
	}
	return append(out, next)
}

// store brings the timetables in the database to the list.
func store(ctx context.Context, tx pgx.Tx, now time.Time, actor, routeID string, before, after []timetable) error {
	kept := func(id string) (timetable, bool) {
		i := slices.IndexFunc(after, func(t timetable) bool { return t.ID == id })
		if i < 0 {
			return timetable{}, false
		}
		return after[i], true
	}
	// Shorter ones first, so that no two of them ever hold on the same day.
	for _, longer := range []bool{false, true} {
		for _, old := range before {
			t, ok := kept(old.ID)
			if !ok {
				if _, err := tx.Exec(ctx, `DELETE FROM bus_timetables WHERE timetable_id = $1::uuid`, old.ID); err != nil {
					return err
				}
				continue
			}
			grows := !old.To.IsZero() && (t.To.IsZero() || t.To.After(old.To))
			if t.period == old.period || longer != grows {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE bus_timetables SET valid_period = daterange($2::date, $3::date) WHERE timetable_id = $1::uuid`,
				t.ID, command.ISO(t.From), optional(t.To)); err != nil {
				return err
			}
		}
	}
	for _, t := range after {
		if t.ID != "" {
			continue
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO bus_timetables (route_id, direction, valid_period, weekdays, school_time, created_by, created_at)
			VALUES ($1::uuid, $2, daterange($3::date, $4::date), $5, $6::time, $7::uuid, $8) RETURNING timetable_id::text`,
			routeID, t.Direction, command.ISO(t.From), optional(t.To), int16(t.Days), t.School, actor, now).Scan(&id); err != nil {
			return err
		}
		for _, c := range t.Calls {
			if _, err := tx.Exec(ctx, `INSERT INTO bus_timetable_stops (timetable_id, stop_id, position, name, stops_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5::time)`,
				id, c.StopID, c.Position, c.Name, c.Time); err != nil {
				return err
			}
		}
	}
	return nil
}

func optional(day time.Time) any {
	if day.IsZero() {
		return nil
	}
	return command.ISO(day)
}

// save writes the line itself, without its timetables, and returns its ID; before is the zero route for a new one.
func (r route) save(ctx context.Context, tx pgx.Tx, now time.Time, before route) (string, error) {
	if r.DriverID != "" && r.DriverID != before.DriverID {
		var drives bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE user_id = $1::uuid AND roles_at(user_id, roles, $3) & $2 <> 0)`, r.DriverID, int32(authz.RoleBusDriver), now).Scan(&drives); err != nil {
			return "", err
		}
		if !drives {
			return "", command.Invalid("driver")
		}
	}
	// Two lines that run at the same time never have the same name; the lock keeps two saves from taking one at once.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('bus_routes.name'))`); err != nil {
		return "", err
	}
	var taken, site bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM bus_routes r JOIN bus_timetables t USING (route_id)
		               WHERE lower(r.name) = lower($1) AND r.route_id::text <> $2 AND (upper_inf(t.valid_period) OR upper(t.valid_period) > $3::date)),
		       $4 = '' OR EXISTS (SELECT 1 FROM sites WHERE site_id = NULLIF($4, '')::uuid)`, r.Name, r.ID, command.ISO(command.Today(now)), r.SiteID).Scan(&taken, &site); err != nil {
		return "", err
	}
	if taken {
		return "", command.Invalid("name_taken")
	}
	if !site {
		return "", command.Invalid("site")
	}
	if r.ID == "" {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO bus_routes (name, seats, driver_user_id, site_id) VALUES ($1, NULLIF($2, 0), NULLIF($3, '')::uuid, NULLIF($4, '')::uuid) RETURNING route_id::text`,
			r.Name, r.Seats, r.DriverID, r.SiteID).Scan(&id)
		return id, err
	}
	_, err := tx.Exec(ctx, `
		UPDATE bus_routes SET name = $2, seats = NULLIF($3, 0), driver_user_id = NULLIF($4, '')::uuid, site_id = NULLIF($5, '')::uuid, row_version = row_version + 1
		WHERE route_id = $1::uuid`, r.ID, r.Name, r.Seats, r.DriverID, r.SiteID)
	return r.ID, err
}

// stops gives every new stop of the version its ID and refuses one that is not a stop of this line. A new stop with the name of one that the
// line has or had in the same direction is asked about first: as a new one the rides that were agreed at the old one would not come back.
func (v *version) stops(ctx context.Context, tx pgx.Tx, routeID string, known []knownStop) error {
	for i := range v.Stops {
		s := &v.Stops[i]
		if s.ID != "" {
			var ours bool
			if err := tx.QueryRow(ctx, `WITH u AS (UPDATE bus_stops SET name = $3 WHERE stop_id = $1::uuid AND route_id = $2::uuid RETURNING 1) SELECT EXISTS (SELECT 1 FROM u)`,
				s.ID, routeID, s.Name).Scan(&ours); err != nil {
				return err
			}
			if !ours {
				return command.Invalid("stops")
			}
			continue
		}
		if !s.fresh && slices.ContainsFunc(known, func(k knownStop) bool {
			_, used := v.stop(k.ID)
			return !used && strings.EqualFold(k.Name, s.Name) && (k.Out && s.Out != "" || k.Home && s.Home != "")
		}) {
			return command.Invalid("stop_known:" + strconv.Itoa(i+1))
		}
		if err := tx.QueryRow(ctx, `INSERT INTO bus_stops (route_id, name) VALUES ($1::uuid, $2) RETURNING stop_id::text`, routeID, s.Name).Scan(&s.ID); err != nil {
			return err
		}
	}
	return nil
}

// SaveBusRoute creates or saves a line.
func (s *Service) SaveBusRoute(ctx context.Context, req *busv1.SaveBusRouteRequest) (*busv1.SaveBusRouteResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	next, v, err := clean(req.GetRoute())
	if err != nil {
		return nil, err
	}
	opened, err := optionalDay(req.GetOpenedDay())
	if err != nil {
		return nil, err
	}
	out := &busv1.SaveBusRouteResponse{}
	// The answer names the driver: stored is only which line it is.
	recall := command.Recall{
		Keep: func() proto.Message {
			return &busv1.SaveBusRouteResponse{Route: &busv1.BusRoute{Id: out.GetRoute().GetId()}}
		},
		Again: func(tx pgx.Tx, now time.Time) error {
			// A line that has ended meanwhile is its ID alone.
			if err := s.route(ctx, tx, now, out.GetRoute().GetId(), out); status.Code(err) != codes.NotFound {
				return err
			}
			return nil
		},
	}
	err = s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "SaveBusRoute", out, recall, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		change := schedule{next: v, opened: opened, endLater: req.GetEndLater()}
		var err error
		if change.from, err = fromDay(v.From, today); err != nil {
			return err
		}
		if !opened.After(today) {
			change.opened = time.Time{}
		}
		if err := lockPlan(ctx, tx); err != nil {
			return err
		}
		var before route
		if next.ID != "" {
			if err := checkRoute(ctx, tx, next.ID, req.GetRoute().GetVersion()); err != nil {
				return err
			}
			if before, err = readRoute(ctx, tx, today, next.ID); err != nil {
				return err
			}
		}
		touched, err := s.apply(ctx, tx, now, p.UserID, before, next, change)
		if err != nil {
			return err
		}
		if key := touched.key(); key != "" && req.GetAffectedKey() != key {
			out.Affected, out.OverSeats, out.AffectedKey = touched.wire(), touched.over, key
			return command.ErrNothing
		}
		if err := touched.follow(ctx, tx, now, p); err != nil {
			return err
		}
		return s.route(ctx, tx, now, touched.after.ID, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// route is the answer of a saved line: as it is now.
func (s *Service) route(ctx context.Context, tx pgx.Tx, now time.Time, id string, out *busv1.SaveBusRouteResponse) error {
	today := command.Today(now)
	r, err := readRoute(ctx, tx, today, id)
	if err != nil {
		return err
	}
	known, err := knownStops(ctx, tx, r.ID)
	if err != nil {
		return err
	}
	riders, err := countRiders(ctx, tx, today)
	if err != nil {
		return err
	}
	out.Route = r.wire(now, riders[r.ID], known)
	return nil
}

// touch is what a change of a line does.
type touch struct {
	before, after route
	// was and now are the rides of everybody before and after it.
	was, now plan
	riders   []rider
	over     []*busv1.OverSeats
}

// rider is a child whose rides change.
type rider struct {
	id, name, class string
	changes         []change
}

// apply writes the line and its timetables and tells for whom which ride changes on which day, and which trip gets too full, of all days to
// come. The caller decides whether it stays.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, now time.Time, actor string, before, next route, c schedule) (t touch, err error) {
	t.before = before
	today := command.Today(now)
	// Only the children who have agreed to ride this line can be touched.
	riders, err := ridersOf(ctx, tx, today, before.ID)
	if err != nil {
		return t, err
	}
	if t.was, err = readPlan(ctx, tx, now, riders); err != nil {
		return t, err
	}
	if next.ID != "" || before.ID == "" {
		if next.ID, err = next.save(ctx, tx, now, before); err != nil {
			return t, err
		}
	}
	routeID := next.ID
	if routeID == "" {
		routeID = before.ID
	}
	known, err := knownStops(ctx, tx, routeID)
	if err != nil {
		return t, err
	}
	if err := c.next.stops(ctx, tx, routeID, known); err != nil {
		return t, err
	}
	tables, err := c.tables(before, now)
	if err != nil {
		return t, err
	}
	if err := store(ctx, tx, now, actor, routeID, before.Tables, tables); err != nil {
		return t, err
	}
	list, err := readRoutes(ctx, tx, today, routeID)
	if err != nil {
		return t, err
	}
	if len(list) > 0 {
		t.after = list[0]
	}
	if t.now, err = readPlan(ctx, tx, now, riders); err != nil {
		return t, err
	}
	t.over = t.now.overSeats(tooFull(t.was.loads(), t.now.loads(), []route{t.before}, []route{t.after}), []route{t.after})
	changes := map[string][]change{}
	for id := range t.now.rides {
		if list := diff(t.was, t.now, id); len(list) > 0 {
			changes[id] = list
		}
	}
	t.riders, err = named(ctx, tx, today, changes)
	return t, err
}

// ridersOf are the children who have agreed to ride the line today or later.
func ridersOf(ctx context.Context, db command.Querier, today time.Time, routeID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT b.student_id::text FROM bus_subscriptions b JOIN bus_stops s USING (stop_id)
		WHERE s.route_id = NULLIF($1, '')::uuid AND (upper_inf(b.valid_period) OR upper(b.valid_period) > $2::date)`, routeID, command.ISO(today))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return append([]string{}, list...), err
}

// named are the children whose rides change, by name.
func named(ctx context.Context, db command.Querier, today time.Time, changes map[string][]change) ([]rider, error) {
	if len(changes) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name,
		       coalesce((SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id)
		                 WHERE e.student_id = st.student_id AND (upper_inf(e.active_period) OR upper(e.active_period) > $1::date) ORDER BY e.active_period LIMIT 1), '')
		FROM students st WHERE st.student_id = ANY($2::uuid[]) ORDER BY st.last_name, st.first_name, st.student_id`, command.ISO(today), slices.Collect(maps.Keys(changes)))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r rider, err error) {
		err = row.Scan(&r.id, &r.name, &r.class)
		r.changes = changes[r.id]
		return r, err
	})
}

func ids(list []rider) []string {
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, r.id)
	}
	return out
}

// keep leaves of a stored ride only the given parts, with who entered it and why.
func keep(ctx context.Context, tx pgx.Tx, id string, held period, parts []period) error {
	if len(parts) == 1 && parts[0] == held {
		return nil
	}
	if len(parts) == 0 {
		_, err := tx.Exec(ctx, `DELETE FROM bus_subscriptions WHERE subscription_id = $1::uuid`, id)
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE bus_subscriptions SET valid_period = daterange($2::date, $3::date) WHERE subscription_id = $1::uuid`,
		id, command.ISO(parts[0].From), optional(parts[0].To)); err != nil {
		return err
	}
	for _, p := range parts[1:] {
		if _, err := tx.Exec(ctx, `
			INSERT INTO bus_subscriptions (student_id, weekday, direction, stop_id, valid_period, created_by, created_at, override_reason, override_by, override_at)
			SELECT student_id, weekday, direction, stop_id, daterange($2::date, $3::date), created_by, created_at, override_reason, override_by, override_at
			FROM bus_subscriptions WHERE subscription_id = $1::uuid`, id, command.ISO(p.From), optional(p.To)); err != nil {
			return err
		}
	}
	return nil
}

func (t touch) wire() []*busv1.AffectedRider {
	out := make([]*busv1.AffectedRider, 0, len(t.riders))
	for _, r := range t.riders {
		a := &busv1.AffectedRider{StudentId: r.id, StudentName: r.name, ClassName: r.class}
		for _, c := range r.changes {
			a.Changes = append(a.Changes, c.wire())
		}
		out = append(out, a)
	}
	return out
}

// key names exactly what the caller has read, so a child who joins between the question and the answer is asked about again; "" when the
// change touches nobody.
func (t touch) key() string { return keyOf(t.wire(), t.over) }

// keyOf is the key of what a caller has read before she confirms it; "" for nothing.
func keyOf(affected []*busv1.AffectedRider, over []*busv1.OverSeats) string {
	if len(affected)+len(over) == 0 {
		return ""
	}
	h := sha256.New()
	add := func(m proto.Message) {
		b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		_, _ = fmt.Fprintf(h, "%d:", len(b))
		_, _ = h.Write(b)
	}
	for _, a := range affected {
		add(a)
	}
	for _, o := range over {
		add(o)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// follow tells the families and the drivers, and writes the audit row and the live event of a changed line. The line before is the zero route
// for a new one, after for one that ends.
func (t touch) follow(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) error {
	if err := bump(ctx, tx, ids(t.riders)); err != nil {
		return err
	}
	n := newNotices(p.UserID, now)
	for _, r := range t.riders {
		if err := n.routeChanged(ctx, tx, r, t.before.Name); err != nil {
			return err
		}
	}
	before, after := t.before.audited(now), t.after.audited(now)
	if err := n.drivers(ctx, tx, t, before != after); err != nil {
		return err
	}
	if err := n.close(ctx, tx); err != nil {
		return err
	}
	if before != after {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "bus_route", Before: before, After: after}); err != nil {
			return err
		}
	}
	return announce(ctx, tx, now)
}

// trips is how the line runs on a day: the timetable of each direction that has a trip on it.
func (r route) trips(day time.Time) (out []timetable) {
	for _, direction := range directions {
		if t, ok := r.table(direction, day); ok && t.Days.Has(int(day.Weekday())) {
			out = append(out, t)
		}
	}
	return out
}

// differs is the first school day on which the line runs in another way.
func (t touch) differs() (time.Time, bool) {
	for _, day := range t.now.days {
		// Another timetable that says the same for this day is no change of it.
		if !slices.EqualFunc(t.before.trips(day), t.after.trips(day), func(a, b timetable) bool {
			return a.Direction == b.Direction && a.School == b.School && slices.EqualFunc(a.Calls, b.Calls, func(x, y call) bool { return x.StopID == y.StopID && x.Name == y.Name && x.Time == y.Time })
		}) {
			return day, true
		}
	}
	return time.Time{}, false
}

// lastTrip is the last school day on which the line runs, zero for none. ends is false when it runs to the end of the school year without an end
// of its own.
func (t touch) lastTrip(r route) (last time.Time, ends bool) {
	for _, day := range t.now.days {
		if len(r.trips(day)) > 0 {
			last = day
		}
	}
	return last, r.ID == "" || !r.end().IsZero()
}

// bump moves the version of the children's rides: a form that is open on them is stale.
func bump(ctx context.Context, tx pgx.Tx, students []string) error {
	_, err := tx.Exec(ctx, `UPDATE bus_riders SET row_version = row_version + 1 WHERE student_id = ANY($1::uuid[])`, students)
	return err
}

// RemoveBusRoute ends a line on a day, also earlier or later than planned.
func (s *Service) RemoveBusRoute(ctx context.Context, req *busv1.RemoveBusRouteRequest) (*busv1.RemoveBusRouteResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetRouteId()) {
		return nil, command.Invalid("route_id")
	}
	asked, err := optionalDay(req.GetFromDay())
	if err != nil {
		return nil, err
	}
	out := &busv1.RemoveBusRouteResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveBusRoute", out, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		from, err := fromDay(asked, today)
		if err != nil {
			return err
		}
		if err := lockPlan(ctx, tx); err != nil {
			return err
		}
		if err := checkRoute(ctx, tx, req.GetRouteId(), req.GetVersion()); err != nil {
			return err
		}
		before, err := readRoute(ctx, tx, today, req.GetRouteId())
		if err != nil {
			return err
		}
		touched, err := s.apply(ctx, tx, now, p.UserID, before, route{}, schedule{from: from, endLater: true, ends: true})
		if err != nil {
			return err
		}
		if key := touched.key(); key != "" && req.GetAffectedKey() != key {
			out.Affected, out.OverSeats, out.AffectedKey = touched.wire(), touched.over, key
			return command.ErrNothing
		}
		if _, err := tx.Exec(ctx, `UPDATE bus_routes SET row_version = row_version + 1 WHERE route_id = $1::uuid`, before.ID); err != nil {
			return err
		}
		out.Removed = true
		return touched.follow(ctx, tx, now, p)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
