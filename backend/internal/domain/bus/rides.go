package bus

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// readRiders lists the children who are at the school today or later, by last name, with their weeks of the plan.
func readRiders(ctx context.Context, db command.Querier, p plan, students ...string) ([]*busv1.BusRider, error) {
	// Which lines serve another site than the one of a child's class.
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, r.route_id::text FROM bus_routes r CROSS JOIN students s
		WHERE r.site_id IS NOT NULL AND student_site_id(s.student_id, $1::date) <> r.site_id`, command.ISO(p.today))
	if err != nil {
		return nil, err
	}
	elsewhere := map[string]map[string]bool{}
	var student, route string
	if _, err := pgx.ForEachRow(rows, []any{&student, &route}, func() error {
		if elsewhere[student] == nil {
			elsewhere[student] = map[string]bool{}
		}
		elsewhere[student][route] = true
		return nil
	}); err != nil {
		return nil, err
	}
	left := map[string]*busv1.RideWeek{}
	if len(p.years) > 0 {
		if left, err = lastYear(ctx, db, p.today, p.years[0]); err != nil {
			return nil, err
		}
	}
	if rows, err = db.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(c.name, ''), coalesce(b.row_version, 0)
		FROM students s
		JOIN LATERAL (SELECT c.name FROM student_enrollments e LEFT JOIN classes c USING (class_id)
		              WHERE e.student_id = s.student_id AND (upper_inf(e.active_period) OR upper(e.active_period) > $1::date) ORDER BY e.active_period LIMIT 1) c ON true
		LEFT JOIN bus_riders b ON b.student_id = s.student_id
		WHERE cardinality($2::uuid[]) = 0 OR s.student_id = ANY($2::uuid[])
		ORDER BY s.last_name, s.first_name, s.student_id`, command.ISO(p.today), append([]string{}, students...)); err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*busv1.BusRider, error) {
		r := &busv1.BusRider{}
		err := row.Scan(&r.StudentId, &r.StudentName, &r.ClassName, &r.Version)
		for _, w := range p.shown(r.StudentId) {
			r.Plans = append(r.Plans, w.wire(elsewhere[r.StudentId]))
		}
		for _, w := range p.agreed[r.StudentId] {
			r.Weeks = append(r.Weeks, w.wire())
		}
		r.LastYear = left[r.StudentId]
		return r, err
	})
}

// ListBusRiders lists the children with their rides.
func (s *Service) ListBusRiders(ctx context.Context, req *busv1.ListBusRidersRequest) (*busv1.ListBusRidersResponse, error) {
	if req.GetRouteId() != "" && !command.IsUUID(req.GetRouteId()) {
		return nil, command.Invalid("route_id")
	}
	out := &busv1.ListBusRidersResponse{}
	err := s.run.Read(ctx, "reading the riders", func(tx pgx.Tx, now time.Time) error {
		p, err := readPlan(ctx, tx, now, everybody)
		if err != nil {
			return err
		}
		all, err := readRiders(ctx, tx, p)
		if err != nil {
			return err
		}
		for _, y := range p.years {
			x := &busv1.SchoolYear{}
			x.FirstDay, x.LastDay = y.wire()
			out.Years = append(out.Years, x)
		}
		out.Riders = slices.DeleteFunc(all, func(r *busv1.BusRider) bool {
			return req.GetRouteId() != "" && !slices.ContainsFunc(r.Plans, func(p *busv1.RidePlan) bool {
				return slices.ContainsFunc(p.Rides, func(x *busv1.StudentRide) bool { return x.RouteId == req.GetRouteId() })
			})
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// wish is a ride that the office chooses for a weekday and direction.
type wish struct {
	slot
	StopID string
}

// entry is a checked request: the rides of a child on a stretch of days.
type entry struct {
	period
	student  string
	rides    []wish
	endLater bool
	reason   string
	message  string
	// open: no last day was given and no later week bounds it, so the rides go on to the end of the school year, also when that moves.
	open bool
}

func cleanEntry(req *busv1.SetStudentRidesRequest, today time.Time) (e entry, err error) {
	e.student, e.endLater = req.GetStudentId(), req.GetEndLater()
	if !command.IsUUID(e.student) {
		return e, command.Invalid("student_id")
	}
	var ok bool
	if e.From, ok = command.Day(req.GetFromDay()); !ok {
		return e, command.Invalid("from_day")
	}
	if e.From.Before(today) {
		return e, command.Refused("day_past")
	}
	if req.GetLastDay() != nil {
		last, ok := command.Day(req.GetLastDay())
		if !ok || last.Before(e.From) {
			return e, command.Invalid("last_day")
		}
		e.To = last.AddDate(0, 0, 1)
	}
	for _, x := range req.GetRides() {
		direction, ok := directionName(x.GetDirection())
		r := wish{slot: slot{int(x.GetWeekday()), direction}, StopID: x.GetStopId()}
		if !ok || r.Weekday < 1 || r.Weekday > 5 || !command.IsUUID(r.StopID) || slices.ContainsFunc(e.rides, func(o wish) bool { return o.slot == r.slot }) {
			return e, command.Invalid("rides")
		}
		e.rides = append(e.rides, r)
	}
	if e.reason, err = command.Text("override_reason", req.GetOverrideReason(), maxText); err != nil {
		return e, err
	}
	e.message, err = command.Text("message", req.GetMessage(), maxText)
	return e, err
}

// SetStudentRides sets the week of one child on a stretch of days.
func (s *Service) SetStudentRides(ctx context.Context, req *busv1.SetStudentRidesRequest) (*busv1.SetStudentRidesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &busv1.SetStudentRidesResponse{}
	// The answer names the child, her stops and a reason: stored is only whose rides they are.
	recall := command.Recall{
		Keep: func() proto.Message {
			return &busv1.SetStudentRidesResponse{Rider: &busv1.BusRider{StudentId: out.GetRider().GetStudentId()}}
		},
		Again: func(tx pgx.Tx, now time.Time) error {
			// A child who has left meanwhile is her ID alone.
			if err := s.rider(ctx, tx, now, out.GetRider().GetStudentId(), out); status.Code(err) != codes.FailedPrecondition {
				return err
			}
			return nil
		},
	}
	err = s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "SetStudentRides", out, recall, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		e, err := cleanEntry(req, today)
		if err != nil {
			return err
		}
		if err := lockPlan(ctx, tx); err != nil {
			return err
		}
		if err := e.lockRider(ctx, tx, req.GetVersion()); err != nil {
			return err
		}
		before, err := readPlan(ctx, tx, now, []string{e.student})
		if err != nil {
			return err
		}
		routes, err := readRoutes(ctx, tx, today, "")
		if err != nil {
			return err
		}
		fresh, err := e.store(ctx, tx, now, p.UserID, before, routes)
		if err != nil {
			return err
		}
		after, err := readPlan(ctx, tx, now, []string{e.student})
		if err != nil {
			return err
		}
		if err := e.served(before, after); err != nil {
			return err
		}
		full, err := e.full(ctx, tx, before, after, routes)
		if err != nil {
			return err
		}
		if len(full) > 0 {
			// The reason is for the trips she has read: when another one is full, or more children ride, she is asked again.
			over := after.overSeats(full, routes)
			if key := keyOf(nil, over); e.reason == "" || req.GetOverKey() != key {
				out.OverSeats, out.OverKey = over, key
				return command.ErrNothing
			}
		}
		if err := e.tidy(ctx, tx, now, p.UserID, after, full, fresh); err != nil {
			return err
		}
		if changes := diff(before, after, e.student); len(changes) > 0 {
			row := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.BusRidesSet, SubjectKind: audit.KindStudent, SubjectID: e.student,
				Field: "rides", Before: weekText(before.shown(e.student)), After: weekText(after.shown(e.student))}
			if len(full) > 0 {
				row.Reason, row.Override = e.reason, true
			}
			if err := audit.Append(ctx, tx, now, row); err != nil {
				return err
			}
			n := newNotices(p.UserID, now)
			if err := n.ridesSet(ctx, tx, e, after); err != nil {
				return err
			}
			if err := n.driversOf(ctx, tx, routes, e.student, changes); err != nil {
				return err
			}
			if err := n.close(ctx, tx); err != nil {
				return err
			}
			if err := announce(ctx, tx, now); err != nil {
				return err
			}
		}
		return s.rider(ctx, tx, now, e.student, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// rider is the answer of a saved week: the child with her rides as they are now.
func (s *Service) rider(ctx context.Context, tx pgx.Tx, now time.Time, student string, out *busv1.SetStudentRidesResponse) error {
	p, err := readPlan(ctx, tx, now, []string{student})
	if err != nil {
		return err
	}
	riders, err := readRiders(ctx, tx, p, student)
	if err != nil {
		return err
	}
	if len(riders) == 0 {
		return command.Refused("not_enrolled") // she left the school in this moment
	}
	out.Rider = riders[0]
	return nil
}

// full are the trips that the week of the child makes too full: with her there are more children than seats, and she did not ride there before.
func (e *entry) full(ctx context.Context, tx pgx.Tx, before, after plan, routes []route) (map[load]int, error) {
	others, err := after.others(ctx, tx, e.student)
	if err != nil {
		return nil, err
	}
	old, now := before.loads(), after.loads()
	for x := range now {
		now[x] += others[x]
		old[x] += others[x]
	}
	return tooFull(old, now, routes, routes), nil
}

// weekText is the plan as the audit row holds it: "2026-11-17: 2O Dorfplatz (Route Nord), 2H …; 2027-01-04–2027-01-08: …"; a ride that no trip
// makes is "2O Hofmatt (Route Nord) –".
func weekText(list []week) string {
	parts := make([]string, 0, len(list))
	for _, w := range list {
		rides := make([]string, 0, len(w.Rides))
		for _, r := range w.Rides {
			says := strconv.Itoa(r.Weekday) + r.Direction[:1] + " " + r.Stop + " (" + r.Route + ")"
			if !r.runs() {
				says += " –"
			}
			rides = append(rides, says)
		}
		days := command.ISO(w.From)
		if !w.To.IsZero() && !w.open {
			days += "–" + command.ISO(w.To.AddDate(0, 0, -1))
		}
		parts = append(parts, days+": "+strings.Join(rides, ", "))
	}
	return strings.Join(parts, "; ")
}

// lockRider checks that the child is still at the school when the rides begin, and compares the version of her week.
func (e entry) lockRider(ctx context.Context, tx pgx.Tx, version int64) error {
	var known, enrolled bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid),
		       EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND (upper_inf(active_period) OR upper(active_period) > $2::date))`,
		e.student, command.ISO(e.From)).Scan(&known, &enrolled); err != nil {
		return err
	}
	if !known {
		return command.Missing("student")
	}
	if !enrolled {
		return command.Refused("not_enrolled")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bus_riders (student_id, row_version) VALUES ($1::uuid, 0) ON CONFLICT DO NOTHING`, e.student); err != nil {
		return err
	}
	var now int64
	if err := tx.QueryRow(ctx, `SELECT row_version FROM bus_riders WHERE student_id = $1::uuid FOR UPDATE`, e.student).Scan(&now); err != nil {
		return err
	}
	if now != version {
		return command.Stale()
	}
	return nil
}

// store puts the week on its days and returns the agreements it made on days that are new for the child on that line. A week without a last day
// holds until the next one that the office entered already; what lies behind the week stays, unless the office ends it.
func (e *entry) store(ctx context.Context, tx pgx.Tx, now time.Time, actor string, before plan, routes []route) (fresh []agreement, err error) {
	// What was agreed without an end in a school year that is over has ended with it: its rows make room for those of this year.
	if _, err := tx.Exec(ctx, `
		UPDATE bus_subscriptions b SET valid_period = daterange(lower(b.valid_period), y.ends)
		FROM bus_subscriptions x CROSS JOIN LATERAL (SELECT min(upper(a.period)) AS ends FROM academic_years a WHERE upper(a.period) > lower(x.valid_period)) y
		WHERE x.subscription_id = b.subscription_id AND b.student_id = $1::uuid AND y.ends <= $2::date AND (upper_inf(b.valid_period) OR upper(b.valid_period) > y.ends)`,
		e.student, command.ISO(before.today)); err != nil {
		return nil, err
	}
	list, err := readAgreements(ctx, tx, before.today, e.student)
	if err != nil {
		return nil, err
	}
	old := list[e.student]
	if e.To.IsZero() && !e.endLater {
		if next, ok := follows(before.agreed[e.student], e.From); ok {
			e.To = next
		}
	}
	e.open = e.To.IsZero()
	var year *time.Time
	if err := tx.QueryRow(ctx, `SELECT min(upper(period)) FROM academic_years WHERE upper(period) > $1::date`, command.ISO(e.From)).Scan(&year); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE bus_riders SET last_entry = greatest(last_entry, $2::date) WHERE student_id = $1::uuid`, e.student, command.ISO(e.From)); err != nil {
		return nil, err
	}
	if year != nil && (e.open || year.Before(e.To)) {
		e.To = *year
	}
	for weekday := 1; weekday <= 5; weekday++ {
		for _, direction := range directions {
			s := slot{weekday, direction}
			of := slices.DeleteFunc(slices.Clone(old), func(o agreement) bool { return o.slot != s })
			next := ""
			if i := slices.IndexFunc(e.rides, func(r wish) bool { return r.slot == s }); i >= 0 {
				next = e.rides[i].StopID
			}
			made, err := e.put(ctx, tx, now, actor, routes, of, s, next)
			if err != nil {
				return nil, err
			}
			fresh = append(fresh, made...)
		}
	}
	return fresh, bump(ctx, tx, []string{e.student})
}

// put replaces the agreements of one weekday and direction by a ride at the stop, or by none; the trip of today that has left stays as it was.
func (e *entry) put(ctx context.Context, tx pgx.Tx, now time.Time, actor string, routes []route, old []agreement, s slot, stopID string) (fresh []agreement, err error) {
	today, days := command.Today(now), e.period
	leaves := func(routeID string) {
		i := slices.IndexFunc(routes, func(r route) bool { return r.ID == routeID })
		if i < 0 || s.Weekday != int(today.Weekday()) {
			return
		}
		if first := routes[i].start(s.Direction, now); first.After(days.From) {
			days.From = first
		}
	}
	for _, o := range old {
		if o.on(today) {
			leaves(o.routeID)
		}
	}
	routeID := ""
	if stopID != "" {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT route_id::text FROM bus_stops WHERE stop_id = $1::uuid), '')`, stopID).Scan(&routeID); err != nil {
			return nil, err
		}
		if routeID == "" {
			return nil, command.Invalid("rides")
		}
		leaves(routeID)
	}
	// The one day of the week was today, and its trip has left: nothing changes, except that what comes later ends.
	over := !days.To.IsZero() && !days.From.Before(days.To)
	if over && !e.endLater {
		return nil, nil
	}
	for _, o := range old {
		reach := days
		if e.endLater {
			reach.To = time.Time{}
		}
		if _, touched := o.stored.and(reach); !touched {
			continue
		}
		var parts []period
		if p, ok := o.stored.and(period{To: days.From}); ok {
			parts = append(parts, p)
		}
		if !days.To.IsZero() && !e.endLater {
			// What lies behind the week stays, with the end that the row has: an open one goes on to the end of the school year.
			if p, ok := o.and(period{From: days.To}); ok {
				p.To = o.stored.To
				parts = append(parts, p)
			}
		}
		if err := keep(ctx, tx, o.id, o.stored, parts); err != nil {
			return nil, err
		}
	}
	if stopID == "" || over {
		return nil, nil
	}
	// Without a last day the row has none either, unless something is agreed for the next school year.
	until := func(p period) period {
		later := slices.ContainsFunc(old, func(o agreement) bool { return !o.From.Before(p.To) })
		if e.open && p.To.Equal(e.To) && (e.endLater || !later) {
			p.To = time.Time{}
		}
		return p
	}
	// Where she rides the line at that time already, the reason stays with whoever gave it; every other day is new for her.
	left := []period{days}
	for _, o := range old {
		if p, ok := days.and(o.period); ok && o.routeID == routeID {
			kept := o
			kept.period, kept.stopID = until(p), stopID
			if _, err := e.add(ctx, tx, now, actor, kept); err != nil {
				return nil, err
			}
			left = less(left, p)
		}
	}
	for _, p := range left {
		made := agreement{period: until(p), slot: s, stopID: stopID, routeID: routeID}
		if made.id, err = e.add(ctx, tx, now, actor, made); err != nil {
			return nil, err
		}
		fresh = append(fresh, made)
	}
	return fresh, nil
}

// served refuses a stop at which no trip takes the child on any of the days, unless she has agreed on it before: what is agreed stays also while
// the bus does not stop there.
func (e *entry) served(before, after plan) error {
	agreed := map[slot]map[string]bool{}
	for x, r := range before.rides[e.student] {
		s := slot{int(before.days[x.day].Weekday()), x.direction}
		if agreed[s] == nil {
			agreed[s] = map[string]bool{}
		}
		agreed[s][r.StopID] = true
	}
	exists, runs := map[wish]bool{}, map[wish]bool{}
	for x, r := range after.rides[e.student] {
		if day := after.days[x.day]; e.on(day) && !r.left {
			w := wish{slot{int(day.Weekday()), x.direction}, r.StopID}
			exists[w], runs[w] = true, runs[w] || r.runs()
		}
	}
	for _, w := range e.rides {
		if exists[w] && !runs[w] && !agreed[w.slot][w.StopID] {
			return command.Invalid("stop_not_served")
		}
	}
	return nil
}

// tidy writes the reason to the new agreements on whose days a trip is too full, and puts those without a reason that touch into one, so the
// week that the office entered stays one.
func (e *entry) tidy(ctx context.Context, tx pgx.Tx, now time.Time, actor string, after plan, full map[load]int, fresh []agreement) error {
	var over []string
	for x, r := range after.rides[e.student] {
		if _, is := full[load{x, r.RouteID}]; is && r.runs() && slices.ContainsFunc(fresh, func(a agreement) bool { return a.id == r.Agreement }) {
			over = append(over, r.Agreement)
		}
	}
	if len(over) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE bus_subscriptions SET override_reason = $2, override_by = $3::uuid, override_at = $4 WHERE subscription_id = ANY($1::uuid[])`, over, e.reason, actor, now); err != nil {
			return err
		}
	}
	all, err := readAgreements(ctx, tx, after.today, e.student)
	if err != nil {
		return err
	}
	list := all[e.student]
	for i, a := range list {
		j := slices.IndexFunc(list, func(b agreement) bool {
			// One that ends with its school year is another one than the one of the next.
			return b.slot == a.slot && b.stopID == a.stopID && b.reason == "" && a.reason == "" && !b.stored.To.IsZero() && b.stored.To.Equal(a.From) && b.To.Equal(a.From) && !b.endsWithYear(a)
		})
		if j < 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM bus_subscriptions WHERE subscription_id = $1::uuid`, a.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bus_subscriptions SET valid_period = daterange(lower(valid_period), $2::date) WHERE subscription_id = $1::uuid`, list[j].id, optional(a.stored.To)); err != nil {
			return err
		}
		// The first of three is where the third one goes.
		list[i].id, list[i].From, list[i].stored.From = list[j].id, list[j].From, list[j].stored.From
		list[j].To, list[j].stored.To = a.To, a.stored.To
	}
	return nil
}

// less takes the days of p out of the stretches.
func less(list []period, p period) []period {
	var out []period
	for _, x := range list {
		if head, ok := x.and(period{To: p.From}); ok {
			out = append(out, head)
		}
		if !p.To.IsZero() {
			if tail, ok := x.and(period{From: p.To}); ok {
				out = append(out, tail)
			}
		}
	}
	return out
}

func (e *entry) add(ctx context.Context, tx pgx.Tx, now time.Time, actor string, a agreement) (id string, err error) {
	err = tx.QueryRow(ctx, `
		INSERT INTO bus_subscriptions (student_id, weekday, direction, stop_id, valid_period, created_by, created_at, override_reason, override_by, override_at)
		VALUES ($1::uuid, $2, $3, $4::uuid, daterange($5::date, $6::date), $7::uuid, $8::timestamptz, NULLIF($9, ''),
		        CASE WHEN $9 <> '' THEN NULLIF($10, '')::uuid END, CASE WHEN $9 <> '' THEN $11::timestamptz END) RETURNING subscription_id::text`,
		e.student, a.Weekday, a.Direction, a.stopID, command.ISO(a.From), optional(a.To), actor, now, a.reason, a.by, a.at).Scan(&id)
	return id, err
}
