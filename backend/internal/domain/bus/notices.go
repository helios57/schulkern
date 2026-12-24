package bus

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the bus (PROFILES §3, *Changes and who is informed*). The family's name the stop, so none goes to a guardian whom a pickup
// restriction names on one of the days it is about.
const (
	// KindRidesSet: the office set a child's rides (subject the student; After the weeks that begin with the change, as `encode` writes them,
	// From the first day, Message the office's message). To the guardians and the child.
	KindRidesSet = "bus.rides_set"
	// KindRouteChanged: a line changed, and with it the child's rides (Subject the line, After the rides before and after).
	KindRouteChanged = "bus.route_changed"
	// KindDriverRides: the rides of a child on the driver's line changed (subject the student, whose name is read with the entry; Subject the
	// line, From the first day, Before the last one).
	KindDriverRides = "bus.driver_rides"
	// KindDriverRoute: the driver's line changes (Subject the line, From the day); KindDriverSet and KindDriverUnset: she drives it now, or
	// no longer; KindDriverEnds: the line runs for the last time on From, or no more at all ("").
	KindDriverRoute = "bus.driver_route"
	KindDriverSet   = "bus.driver_set"
	KindDriverUnset = "bus.driver_unset"
	KindDriverEnds  = "bus.driver_ends"
	// KindHalfDays: a student has other half-days from a day on, and rides on one at which she is not at the school any more (subject the
	// student; After the rides, From the day). To the office, which decides; the rides stay.
	KindHalfDays = "bus.half_days"
)

// shortDate is how a notice names a day.
const shortDate = "02.01.2006"

// told is a ride as a notice keeps it.
type told struct {
	Time   string `json:"t"`
	Stop   string `json:"s"`
	Route  string `json:"r"`
	School string `json:"c,omitempty"`
}

// line is what a notice says about the weekdays of one direction on a stretch of days: the ride, or how it changes.
type line struct {
	From string `json:"f"`
	Last string `json:"l,omitempty"`
	// Year: Last is the end of the school year, up to which the ride is agreed without a last day of its own.
	Year      bool   `json:"y,omitempty"`
	Direction string `json:"d,omitempty"`
	Days      []int  `json:"w,omitempty"`
	Before    *told  `json:"b,omitempty"`
	After     *told  `json:"a,omitempty"`
	// Changed: Before and After are told, not only the ride; Before is unset then for a new ride, After for one that is gone.
	Changed bool `json:"x,omitempty"`
}

func (p period) dates() (from, last string) {
	from = p.From.Format(shortDate)
	if !p.To.IsZero() {
		last = p.To.AddDate(0, 0, -1).Format(shortDate)
	}
	return from, last
}

func (t trip) told() *told {
	if !t.runs() {
		return nil
	}
	return &told{Time: t.Time, Stop: t.Stop, Route: t.Route}
}

func same(a, b *told) bool { return a == b || (a != nil && b != nil && *a == *b) }

// lines puts the weekdays with the same ride on one line.
type lines []line

func (l *lines) add(weekday int, x line) {
	for i := range *l {
		o := &(*l)[i]
		if o.From == x.From && o.Last == x.Last && o.Direction == x.Direction && same(o.Before, x.Before) && same(o.After, x.After) {
			o.Days = append(o.Days, weekday)
			return
		}
	}
	x.Days = []int{weekday}
	*l = append(*l, x)
}

func (l lines) encode() string {
	b, _ := json.Marshal(l)
	return string(b)
}

// ofWeeks are the lines of whole weeks; a stretch without a ride is a line without a direction. ends is the real end of the agreement that holds
// on a day.
func ofWeeks(list []week, ends func(day time.Time) (last time.Time, year bool)) (out lines) {
	for i, w := range list {
		from, last := w.told().dates()
		year := false
		if w.runs() && (i+1 == len(list) || !list[i+1].runs()) {
			// The last ride before a pause: agreed to the end of the school year, or to the day named.
			end, open := ends(w.rides.Last)
			if year = open && (i+1 == len(list) || list[i+1].From.After(end)); year {
				last = end.Format(shortDate)
			} else {
				last = w.rides.Last.Format(shortDate)
			}
		}
		if !w.runs() {
			out = append(out, line{From: from, Last: last})
			continue
		}
		for _, direction := range directions {
			for _, r := range w.Rides {
				if r.Direction == direction && r.runs() {
					out.add(r.Weekday, line{From: from, Last: last, Year: year, Direction: direction, After: r.told()})
				}
			}
		}
	}
	return out
}

// ofChanges are the lines of what changes. The time at the school is told where it changes too.
func ofChanges(list []change) (out lines) {
	for _, c := range list {
		from, last := c.dates()
		x := line{From: from, Last: last, Direction: c.Direction, Before: c.Before.told(), After: c.After.told(), Changed: true}
		if x.Before != nil && x.After != nil && c.Before.School != c.After.School {
			x.Before.School, x.After.School = c.Before.School, c.After.School
		}
		out.add(c.Weekday, x)
	}
	return out
}

// text reads what encode wrote in a language: "Ab 18.01.2027: Mo, Di hin 07:28 ab Dorfplatz (Route Nord)".
func text(l i18n.Locale, stored string) string {
	var list lines
	if json.Unmarshal([]byte(stored), &list) != nil {
		return ""
	}
	var out []string
	for i, x := range list {
		says := x.text(l)
		if i > 0 && list[i-1].From == x.From && list[i-1].Last == x.Last {
			out[len(out)-1] += "; " + says
			continue
		}
		pattern := i18n.BusFrom
		if x.Year {
			pattern = i18n.BusYear
		} else if x.Last == x.From {
			pattern = i18n.BusOn
		} else if x.Last != "" {
			pattern = i18n.BusBetween
		}
		out = append(out, i18n.T(l, pattern, map[string]string{"from": x.From, "last": x.Last, "rides": says}))
	}
	return strings.Join(out, ". ")
}

// plain reads stored rides without their days: "Mo, Di zurück 16:10 bis Hofmatt (Route Nord)".
func plain(l i18n.Locale, stored string) string {
	var list lines
	if json.Unmarshal([]byte(stored), &list) != nil {
		return ""
	}
	return list.text(l)
}

func (l lines) text(in i18n.Locale) string {
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, x.text(in))
	}
	return strings.Join(out, "; ")
}

func fullName(s *notify.Student) string {
	if s == nil {
		return ""
	}
	return s.FirstName + " " + s.LastName
}

func (x line) text(l i18n.Locale) string {
	if x.Direction == "" {
		return i18n.T(l, i18n.BusNoRide, nil)
	}
	days := make([]string, 0, len(x.Days))
	for _, d := range x.Days {
		days = append(days, i18n.T(l, i18n.BusDay(d), nil))
	}
	at := func(t *told) string {
		if t == nil {
			return i18n.T(l, i18n.BusNoRide, nil)
		}
		pattern, school := i18n.BusAtOut, i18n.BusSchoolOut
		if x.Direction == homeward {
			pattern, school = i18n.BusAtHome, i18n.BusSchoolHome
		}
		args := map[string]string{"time": t.Time, "stop": t.Stop, "route": t.Route, "school": t.School}
		says := i18n.T(l, pattern, args)
		if t.School != "" {
			says += i18n.T(l, school, args)
		}
		return says
	}
	pattern := i18n.BusRideOut
	if x.Direction == homeward {
		pattern = i18n.BusRideHome
	}
	ride := at(x.After)
	if x.Changed {
		ride = at(x.Before) + " → " + ride
	}
	return i18n.T(l, pattern, map[string]string{"days": strings.Join(days, ", "), "ride": ride})
}

// notices are the notices of one change: at most one email per person.
type notices struct {
	batch *notify.Batch
	now   time.Time
}

func newNotices(actor string, now time.Time) *notices {
	return &notices{batch: notify.NewBatch(actor, now), now: now}
}

func (n *notices) close(ctx context.Context, tx pgx.Tx) error { return n.batch.Close(ctx, tx) }

// family tells the guardians who may know where the child is on these days, and the child with an account of her own.
func (n *notices) family(ctx context.Context, tx pgx.Tx, kind, student string, days period, params notify.Params) error {
	guardians, err := people.InformedGuardians(ctx, tx, command.Today(n.now), people.Days{From: days.From, To: days.To}, student)
	if err != nil {
		return err
	}
	var own string
	if err := tx.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, student).Scan(&own); err != nil {
		return err
	}
	_, err = n.batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, Params: params}, append(people.UserIDs(guardians), own)...)
	return err
}

// ridesSet tells the family the weeks from the first day of the change on: the new one, and what holds after its last day.
func (n *notices) ridesSet(ctx context.Context, tx pgx.Tx, e entry, after plan) error {
	list := after.weeks(e.student, e.From, false)
	first := e.From
	if len(list) > 0 {
		first = list[0].told().From
	}
	p := notify.Params{From: first.Format(shortDate), Message: e.message}
	if slices.ContainsFunc(list, week.runs) {
		p.After = ofWeeks(list, func(day time.Time) (time.Time, bool) { return after.ends(e.student, day) }).encode()
	}
	return n.family(ctx, tx, KindRidesSet, e.student, period{From: e.From}, p)
}

// routeChanged tells the family of a child each ride that the line changes.
func (n *notices) routeChanged(ctx context.Context, tx pgx.Tx, r rider, route string) error {
	return n.family(ctx, tx, KindRouteChanged, r.id, span(r.changes), notify.Params{Subject: route, After: ofChanges(r.changes).encode()})
}

func (n *notices) toDriver(ctx context.Context, tx pgx.Tx, kind, driver string, p notify.Params) error {
	if driver == "" {
		return nil
	}
	_, err := n.batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: driver, Params: p}, driver)
	return err
}

// halfDays tells the office which rides of a student lie on half-days that she no longer attends.
func (n *notices) halfDays(ctx context.Context, tx pgx.Tx, student string, from time.Time, rides lines) error {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.Office), n.now)
	if err != nil {
		return err
	}
	office, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	_, err = n.batch.Add(ctx, tx, notify.Notice{Kind: KindHalfDays, SubjectKind: notify.SubjectStudent, SubjectID: student,
		Params: notify.Params{From: from.Format(shortDate), After: rides.encode()}}, office...)
	return err
}

// drivers tells whoever takes the line over or gives it up, the person who drives it when it runs for the last time, if that moves, and from
// which day it runs otherwise.
func (n *notices) drivers(ctx context.Context, tx pgx.Tx, t touch, changed bool) error {
	before, after := t.before, t.after
	driver := after.DriverID
	if after.ID == "" {
		driver = before.DriverID // the line is over
	}
	other := after.ID != "" && before.DriverID != driver
	if other {
		if err := n.toDriver(ctx, tx, KindDriverUnset, before.DriverID, notify.Params{Subject: before.Name}); err != nil {
			return err
		}
		if err := n.toDriver(ctx, tx, KindDriverSet, driver, notify.Params{Subject: after.Name}); err != nil {
			return err
		}
	}
	name := before.Name
	if after.ID != "" {
		name = after.Name
	}
	was, _ := t.lastTrip(before)
	last, ends := t.lastTrip(after)
	moves := before.ID != "" && ends && !last.Equal(was)
	if moves || (other && ends) {
		p := notify.Params{Subject: name, Before: "over"}
		if !last.IsZero() {
			p = notify.Params{Subject: name, From: last.Format(shortDate)}
		}
		if err := n.toDriver(ctx, tx, KindDriverEnds, driver, p); err != nil {
			return err
		}
	}
	if other || !changed || before.ID == "" || after.ID == "" {
		return nil // whoever is new on the line learns it as it is
	}
	day, differs := t.differs()
	if moves && (!differs || day.After(was) || day.After(last)) {
		return nil // only the end is another one
	}
	if !differs {
		day = t.now.today // another name or number of seats holds at once
	}
	return n.toDriver(ctx, tx, KindDriverRoute, driver, notify.Params{Subject: name, From: day.Format(shortDate)})
}

// driversOf tells the drivers of the lines on which the child rides differently, one notice per line with the first and the last day.
func (n *notices) driversOf(ctx context.Context, tx pgx.Tx, routes []route, student string, changes []change) error {
	for _, r := range routes {
		on := func(t trip) bool { return t.runs() && t.RouteID == r.ID }
		mine := slices.DeleteFunc(slices.Clone(changes), func(c change) bool { return !on(c.Before) && !on(c.After) })
		if len(mine) == 0 {
			continue
		}
		if r.DriverID == "" {
			continue
		}
		from, last := span(mine).dates()
		if _, err := n.batch.Add(ctx, tx, notify.Notice{Kind: KindDriverRides, SubjectKind: notify.SubjectStudent, SubjectID: student,
			Params: notify.Params{Subject: r.Name, From: from, Before: last}}, r.DriverID); err != nil {
			return err
		}
	}
	return nil
}

// Renderers are the texts of the notices in the notification list. A renderer keeps nothing from one entry to the next.
func Renderers() map[string]notify.Renderer {
	family := func(set, none i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Whereabouts: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"rides": text(l, v.Params.After), "route": v.Params.Subject, "from": v.Params.From, "message": v.Params.Message}
			if v.Student != nil {
				args["student"] = v.Student.FirstName
			}
			key := set
			if args["rides"] == "" {
				key = none
			}
			what := i18n.T(l, key, args)
			if v.Params.Message != "" {
				what += " " + i18n.T(l, i18n.NoticeBusMessage, args)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), What: what, Link: "/"}
		}}
	}
	own := func(key, until i18n.Key) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := key
			if v.Params.Before != "" {
				key = until
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), Link: "/",
				What: i18n.T(l, key, map[string]string{"route": v.Params.Subject, "child": fullName(v.Student), "from": v.Params.From, "last": v.Params.Before})}
		}}
	}
	halfDays := notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), Link: "/bus",
			What: i18n.T(l, i18n.NoticeBusHalfDays, map[string]string{"student": fullName(v.Student), "from": v.Params.From, "rides": plain(l, v.Params.After)})}
	}}
	return map[string]notify.Renderer{
		KindRidesSet:     family(i18n.NoticeBusRides, i18n.NoticeBusNoRides),
		KindRouteChanged: family(i18n.NoticeBusRouteChanged, i18n.NoticeBusRouteChanged),
		KindDriverRides:  own(i18n.NoticeBusDriverRides, i18n.NoticeBusDriverRidesUntil),
		KindDriverRoute:  own(i18n.NoticeBusDriverRoute, ""),
		KindDriverSet:    own(i18n.NoticeBusDriverSet, ""),
		KindDriverUnset:  own(i18n.NoticeBusDriverUnset, ""),
		KindHalfDays:     halfDays,
		KindDriverEnds:   own(i18n.NoticeBusDriverEnds, i18n.NoticeBusDriverOver),
	}
}

// RegisterTopics names the topic of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicBus)
	}
}
