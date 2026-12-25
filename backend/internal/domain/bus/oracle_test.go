package bus_test

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// The plan of the bus against an oracle that knows only days (REQ-CUST-OPS-006). It holds, for every day of two school years, how each line runs
// and what each child has agreed on, and applies the rule by hand:
//   - a child rides on a school day (Monday to Friday, inside a school year, no holiday) on which she is enrolled, when the line runs on that
//     weekday in that direction and stops where she has agreed to;
//   - what is agreed holds from its first to its last day, without one until the next week that is entered or to the end of the school year;
//   - a timetable holds from its day until the next one begins; a trip of today that has left stays as it was.
//
// After every random change it compares, day by day, the function bus_rides, the question to the office, the notices to the families and to the
// drivers and the trips that get too full.

var sequences = flag.Int("bus.sequences", 8, "how many random sequences TestPlan_againstTheOracle plays in each of its four worlds")

// timing is how a line runs in one direction on a day: on which weekdays, when it is at the school, and when at each stop.
type timing struct {
	days   int // bit 0 Monday
	school string
	stops  [2]string // the time at each of the two stops of the line, "" when it does not stop there
}

type oracle struct {
	*depot
	t       *testing.T
	rnd     *rand.Rand
	first   time.Time // day 0
	now     time.Time
	n       int // days
	years   [][2]int
	school  []bool
	kids    []kid
	lines   [2]busLine
	log     []string
	version map[string]int64
	// seen counts what the sequences came across, so that the test cannot pass by doing nothing.
	seen map[string]int
	// allowed are the trips with more children than seats that somebody has agreed to, by line, day and direction, with their number.
	allowed map[[3]int]int
	berta   string
}

type kid struct {
	id, name string
	until    int // the first day on which she is not enrolled any more
	// agreed[d][w][x] is the stop (line*2+stop+1, 0 for none) agreed for weekday w and direction x, as it holds on day d.
	agreed [][5][2]int
	// settled is the latest first day of a week that the office has entered for her.
	settled int
}

type busLine struct {
	id, name string
	seats    int
	driver   string
	stops    [2]string // the IDs, once they exist
	runs     [][2]timing
}

const (
	outWay = iota
	homeWay
)

func (o *oracle) day(i int) time.Time { return o.first.AddDate(0, 0, i) }

func (o *oracle) wire(i int) *commonv1.LocalDate { return command.WireDay(o.day(i)) }

func (o *oracle) place(d time.Time) int { return int(d.Sub(o.first).Hours()/24 + 0.5) }

func (o *oracle) today() int {
	return o.place(time.Date(o.now.Year(), o.now.Month(), o.now.Day(), 0, 0, 0, 0, time.UTC))
}

func (o *oracle) weekday(i int) int { return (int(o.day(i).Weekday()) + 6) % 7 }

// on reports whether the line has a trip on the day in the direction.
func (o *oracle) on(l, d, x int) (timing, bool) {
	t := o.lines[l].runs[d][x]
	w := o.weekday(d)
	return t, o.school[d] && w < 5 && t.days&(1<<w) != 0
}

// left reports whether today's trip is over: the bus is past its first stop, or has left the school.
func (o *oracle) left(l, x int) bool {
	w := o.weekday(o.today())
	t := o.lines[l].runs[o.today()][x]
	if w > 4 || t.days&(1<<w) == 0 {
		return false
	}
	at := t.school
	if x == outWay {
		for _, s := range t.stops {
			if s != "" {
				at = min(at, s)
			}
		}
	}
	return o.now.Format("15:04") >= at
}

// ride is what the child has on a day in a direction: "" for nothing agreed, "line/stop" when no trip makes it, "line/stop 07:20 07:50" when one does.
func (o *oracle) ride(k kid, d, x int) string {
	w := o.weekday(d)
	if !o.school[d] || w > 4 || d >= k.until || k.agreed[d][w][x] == 0 {
		return ""
	}
	a := k.agreed[d][w][x] - 1
	says := fmt.Sprintf("%d/%d", a/2, a%2)
	if t, runs := o.on(a/2, d, x); runs && t.stops[a%2] != "" {
		says += " " + t.stops[a%2] + " " + t.school
	}
	return says
}

func runs(ride string) bool { return strings.Contains(ride, " ") }

// snapshot is everybody's rides from now on, without what has left today.
type snapshot map[[3]int]string // child, day, direction

func (o *oracle) snapshot() snapshot {
	out := snapshot{}
	for c, k := range o.kids {
		for d := o.today(); d < o.n; d++ {
			for x := range 2 {
				r := o.ride(k, d, x)
				if r != "" && d == o.today() && o.left(int(r[0]-'0'), x) {
					r = "left"
				}
				if r != "" {
					out[[3]int{c, d, x}] = r
				}
			}
		}
	}
	return out
}

func newOracle(t *testing.T, d *depot, seed uint64, seen map[string]int) *oracle {
	o := &oracle{depot: d, t: t, rnd: rand.New(rand.NewPCG(seed, 8)), first: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), seen: seen, allowed: map[[3]int]int{}}
	o.berta = d.one(`WITH n AS (INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at) SELECT 'berta@example.ch', 'Berta', 'Fahrerin', roles, status, preferred_locale, created_at, updated_at FROM users WHERE email = $1
		ON CONFLICT DO NOTHING RETURNING user_id) SELECT coalesce((SELECT user_id::text FROM n), (SELECT user_id::text FROM users WHERE email = 'berta@example.ch'))`, beat)
	d.exec(`DELETE FROM notifications`)
	d.exec(`DELETE FROM bus_subscriptions`)
	d.exec(`DELETE FROM bus_riders`)
	d.exec(`DELETE FROM bus_routes`)
	d.exec(`DELETE FROM school_holidays WHERE name LIKE 'Zufall%'`)
	d.exec(`UPDATE student_enrollments e SET active_period = (SELECT period FROM academic_years y WHERE y.period @> lower(e.active_period))`)
	o.n = o.place(time.Date(2028, 8, 1, 0, 0, 0, 0, time.UTC))
	// Some single days off, so that a week can lack any weekday.
	for i := range 6 {
		d.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, $1, $2::date, $2::date FROM academic_years WHERE period @> $2::date`, fmt.Sprintf("Zufall %d", i), command.ISO(o.day(100+o.rnd.IntN(230))))
	}
	o.school = make([]bool, o.n)
	free := make([]bool, o.n)
	rows, err := d.pool.Query(context.Background(), `SELECT first_day, last_day FROM school_holidays`)
	if err != nil {
		t.Fatal(err)
	}
	var a, b time.Time
	if _, err := pgx.ForEachRow(rows, []any{&a, &b}, func() error {
		for i := max(0, o.place(a)); i <= o.place(b) && i < o.n; i++ {
			free[i] = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rows, err = d.pool.Query(context.Background(), `SELECT lower(period), upper(period) FROM academic_years ORDER BY period`); err != nil {
		t.Fatal(err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&a, &b}, func() error {
		o.years = append(o.years, [2]int{o.place(a), o.place(b)})
		for i := max(0, o.place(a)); i < o.place(b) && i < o.n; i++ {
			o.school[i] = o.weekday(i) < 5 && !free[i]
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for c, name := range []string{"Leo Keller", "Mael Wyss", "Lara Wenger"} {
		first, last, _ := strings.Cut(name, " ")
		k := kid{id: d.student(first, last), name: name, until: o.years[len(o.years)-1][1], agreed: make([][5][2]int, o.n)}
		d.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) > '2027-07-31'`, k.id)
		d.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT student_id, class_id, grade, (SELECT period FROM academic_years WHERE lower(period) > '2027-07-31')
			FROM student_enrollments WHERE student_id = $1::uuid`, k.id)
		if c == 1 && o.rnd.IntN(2) == 0 {
			// One of them leaves the school in between, on any day of the week.
			o.seen["a child who leaves"]++
			k.until = o.place(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) + o.rnd.IntN(150)
			d.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) > '2027-07-31'`, k.id)
			d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, k.id, command.ISO(o.day(k.until)))
		}
		o.kids = append(o.kids, k)
	}
	for l := range o.lines {
		o.lines[l] = busLine{name: []string{"Route Nord", "Route Süd"}[l], runs: make([][2]timing, o.n)}
	}
	o.clockTo(o.place(time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)) + o.rnd.IntN(12))
	return o
}

// clockTo moves the clock to a day, before, between or after the trips.
func (o *oracle) clockTo(day int) {
	d := o.day(day)
	o.now = time.Date(d.Year(), d.Month(), d.Day(), []int{6, 10, 17}[o.rnd.IntN(3)], 0, 0, 0, time.UTC)
	o.clock.Set(time.Date(d.Year(), d.Month(), d.Day(), o.now.Hour(), 0, 0, 0, clock.Zurich))
	o.log = append(o.log, "clock "+o.now.Format("Mon 2006-01-02 15:04"))
}

func (o *oracle) fail(format string, args ...any) {
	o.t.Helper()
	o.t.Fatalf(format+"\nafter\n"+strings.Join(o.log, "\n"), args...)
}

// begins are the days from today on where another timetable of the line begins. One that begins tomorrow only because a trip of today has left
// (or does not run today) reads as one that begins today.
func (o *oracle) begins(l int) (out []int) {
	runs, today := o.lines[l].runs, o.today()
	differs := func(d, x int) bool { return runs[d][x] != runs[d-1][x] }
	for d := today + 1; d < o.n; d++ {
		turns := false
		for x := range 2 {
			over := o.left(l, x) || runs[today][x].days != 0 && (o.weekday(today) > 4 || runs[today][x].days&(1<<o.weekday(today)) == 0)
			turns = turns || differs(d, x) && !(d == today+1 && over)
		}
		if turns {
			out = append(out, d)
		}
	}
	return out
}

func (o *oracle) randomTiming(x int) timing {
	t := timing{days: 1 + o.rnd.IntN(31), school: []string{"07:50", "15:50"}[x]}
	if o.rnd.IntN(3) > 0 {
		t.days = 31
	}
	for i := range t.stops {
		if o.rnd.IntN(6) > 0 {
			t.stops[i] = fmt.Sprintf([]string{"07:%02d", "16:%02d"}[x], 10+o.rnd.IntN(3)+5*i)
		}
	}
	if t.stops == [2]string{} || o.rnd.IntN(8) == 0 {
		return timing{}
	}
	return t
}

// saveLine enters a line, prepares a timetable, changes or moves one that is prepared, replaces what comes later, or changes the seats.
func (o *oracle) saveLine() { o.saveLineAs(o.rnd.IntN(2), -1) }

// saveLineAs saves the line; with seats of its own it keeps the timetable that holds on the first day on which the line runs.
func (o *oracle) saveLineAs(l, only int) {
	line := &o.lines[l]
	today := o.today()
	next := [2]timing{o.randomTiming(outWay), o.randomTiming(homeWay)}
	if next[0].days|next[1].days == 0 {
		return
	}
	inUse := slices.ContainsFunc(line.runs[today:], func(t [2]timing) bool { return t != [2]timing{} })
	from, opened, later := today+o.rnd.IntN(60), -1, o.rnd.IntN(6) == 0
	if !inUse || o.rnd.IntN(3) == 0 {
		from = today
	}
	runs := slices.Clone(line.runs)
	seats := line.seats
	if only >= 0 {
		day := slices.IndexFunc(line.runs[today:], func(t [2]timing) bool { return t != [2]timing{} })
		if day < 0 {
			return
		}
		from, later, next = today+day, false, line.runs[today+day]
	}
	driver := line.driver
	if o.rnd.IntN(4) == 0 || driver == "" {
		driver = []string{o.user(beat), o.berta}[o.rnd.IntN(2)]
	}
	if only >= 0 {
		seats = only
	} else if o.rnd.IntN(2) == 0 {
		seats = []int{0, 1, 1, 1, 2}[o.rnd.IntN(5)]
	}
	if !inUse {
		for c := range o.kids {
			for d := range o.kids[c].agreed {
				for w := range 5 {
					for x := range 2 {
						if a := o.kids[c].agreed[d][w][x]; a > 0 && (a-1)/2 == l {
							return // somebody has still agreed on the old one; the oracle knows only two lines
						}
					}
				}
			}
		}
		// The old line is over: the same name starts another one.
		*line = busLine{name: line.name, runs: line.runs}
		if line.seats = 0; slices.ContainsFunc(line.runs, func(t [2]timing) bool { return t != [2]timing{} }) {
			line.name += "+"
		}
	}
	before := o.snapshot()
	if inUse {
		if coming := o.begins(l); only >= 0 {
			if slices.Contains(coming, from) {
				opened = from
			}
		} else if len(coming) > 0 && o.rnd.IntN(2) == 0 {
			opened = coming[o.rnd.IntN(len(coming))]
			if runs[opened] == [2]timing{} {
				opened = -1 // the line ends there: nothing to open
			}
		}
	}
	shift := [2]int{today, today}
	for x := range 2 {
		if inUse && o.left(l, x) {
			shift[x] = today + 1
		}
	}
	until := func(list [][2]timing, d int) int {
		saved := line.runs
		line.runs = list
		defer func() { line.runs = saved }()
		for _, b := range o.begins(l) {
			if b > d {
				return b
			}
		}
		return o.n
	}
	if opened >= 0 && only < 0 {
		if o.rnd.IntN(3) == 0 {
			from = opened
		}
		if from != opened {
			// It moves: on its days each way runs as on the day before.
			last := until(runs, opened)
			for d := opened; d < last; d++ {
				runs[d] = line.runs[opened-1]
			}
		}
	}
	last := o.n
	if !later {
		last = until(runs, from)
	}
	for d := from; d < last; d++ {
		for x := range 2 {
			if d >= shift[x] {
				runs[d][x] = next[x]
			}
		}
	}
	req := &busv1.SaveBusRouteRequest{EndLater: later, Route: &busv1.BusRoute{Id: line.id, Name: line.name, Seats: int32(seats), DriverUserId: driver, Timetables: []*busv1.BusTimetable{o.table(l, next, from)}}}
	if opened >= 0 {
		req.OpenedDay = o.wire(opened)
	}
	o.log = append(o.log, fmt.Sprintf("line %d: %v from %v opened %v later %v seats %d driver %s", l, next, o.wire(from), req.OpenedDay, later, seats, map[bool]string{true: "Berta", false: "Beat"}[driver == o.berta]))
	was := o.lines[l]
	was.runs = slices.Clone(was.runs)
	line.runs, line.seats, line.driver = runs, seats, driver
	o.confirmLine(l, was, before, func(confirm string) (affected []*busv1.AffectedRider, over []*busv1.OverSeats, affectedKey string, done bool, err error) {
		req.IdempotencyKey, req.AffectedKey = key(), confirm
		if line.id != "" {
			req.Route.Version = o.lineVersion(line.id)
		}
		res, err := o.svc.SaveBusRoute(o.as(karin), req)
		if err != nil {
			return nil, nil, "", false, err
		}
		if res.Route != nil {
			line.id = res.Route.Id
			for _, s := range res.Route.KnownStops {
				line.stops[strings.Index("01", s.Name[len(s.Name)-1:])] = s.Id
			}
		}
		return res.Affected, res.OverSeats, res.AffectedKey, res.Route != nil, nil
	})
}

func (o *oracle) lineVersion(id string) (v int64) {
	if err := o.pool.QueryRow(context.Background(), `SELECT row_version FROM bus_routes WHERE route_id = $1::uuid`, id).Scan(&v); err != nil {
		o.fail("%v", err)
	}
	return v
}

func (o *oracle) table(l int, t [2]timing, from int) *busv1.BusTimetable {
	out := &busv1.BusTimetable{FromDay: o.wire(from), OutWeekdays: weekdays(t[0].days), ArrivesAt: t[0].school, HomeWeekdays: weekdays(t[1].days), DepartsAt: t[1].school}
	for i := range 2 {
		if t[0].stops[i]+t[1].stops[i] != "" {
			out.Stops = append(out.Stops, &busv1.BusStop{Id: o.lines[l].stops[i], Name: fmt.Sprintf("Halt %d%d", l, i), OutTime: t[0].stops[i], HomeTime: t[1].stops[i]})
		}
	}
	return out
}

func weekdays(mask int) (out []int32) {
	for w := range 5 {
		if mask&(1<<w) != 0 {
			out = append(out, int32(w+1))
		}
	}
	return out
}

// endLine ends a line on a day, earlier or later than planned.
func (o *oracle) endLine() {
	l := o.rnd.IntN(2)
	line := &o.lines[l]
	today := o.today()
	last := -1
	for d := today; d < o.n; d++ {
		if line.runs[d] != [2]timing{} {
			last = d
		}
	}
	if last < 0 {
		return
	}
	from := today + o.rnd.IntN(80)
	before, was := o.snapshot(), *line
	was.runs = slices.Clone(line.runs)
	shift := [2]int{today, today}
	for x := range 2 {
		if o.left(l, x) {
			shift[x] = today + 1
		}
	}
	if last < o.n-1 && from > last+1 {
		for d := last + 1; d < from; d++ {
			line.runs[d] = was.runs[last]
		}
	} else {
		for d := from; d < o.n; d++ {
			for x := range 2 {
				if d >= shift[x] {
					line.runs[d][x] = timing{}
				}
			}
		}
	}
	o.log = append(o.log, fmt.Sprintf("line %d ends on %v", l, o.wire(from)))
	o.confirmLine(l, was, before, func(confirm string) ([]*busv1.AffectedRider, []*busv1.OverSeats, string, bool, error) {
		res, err := o.svc.RemoveBusRoute(o.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: line.id, Version: o.lineVersion(line.id), FromDay: o.wire(from), AffectedKey: confirm})
		return res.GetAffected(), res.GetOverSeats(), res.GetAffectedKey(), res.GetRemoved(), err
	})
}

// confirmLine makes a change of a line and compares the question, the notices and everybody's rides with the days before and after.
func (o *oracle) confirmLine(l int, was busLine, before snapshot, call func(confirm string) ([]*busv1.AffectedRider, []*busv1.OverSeats, string, bool, error)) {
	o.t.Helper()
	after := o.snapshot()
	o.exec(`DELETE FROM notifications`)
	affected, over, confirm, done, err := call("")
	if err != nil {
		o.fail("the line: %v", err)
	}
	wantOver := o.tooFull(before, after, map[int][2]int{l: {was.seats, o.lines[l].seats}})
	concerned := map[int]bool{}
	// A trip that is entered for today at an hour that is over already takes nobody anywhere.
	nobody := func(at [3]int) bool { return after[at] == "left" && !runs(before[at]) }
	for at, r := range after {
		if before[at] != r && !nobody(at) {
			concerned[at[0]] = true
		}
	}
	for at, r := range before {
		if after[at] != r && !nobody(at) {
			concerned[at[0]] = true
		}
	}
	if done != (len(concerned)+len(wantOver) == 0) {
		o.fail("asked %v, but %d children and %v are concerned", !done, len(concerned), wantOver)
	}
	if !done {
		if got := overText(over); got != overText(wantOver) {
			o.fail("too full: %s, want %s", got, overText(wantOver))
		}
		o.compareQuestion(affected, before, after)
		if _, _, _, done, err = call(confirm); err != nil || !done {
			o.fail("confirmed: %v, %v", done, err)
		}
	}
	o.seen["a line saved"]++
	if !done || confirm != "" {
		o.seen["a question"]++
	}
	if len(wantOver) > 0 {
		o.seen["a line that fills a trip"]++
	}
	o.compareRides(after)
	o.seated(after, confirm != "")
	for c := range o.kids {
		o.compareNotice(c, bus.KindRouteChanged, concerned[c], before, after)
	}
	o.compareDriver(l, was)
}

// changesOf are the days on which the child's rides differ, with what they were and are; a ride that no trip makes counts as none.
func changesOf(c int, before, after snapshot) map[[2]int][2]string {
	out := map[[2]int][2]string{}
	served := func(r string) string {
		if runs(r) {
			return r
		}
		return ""
	}
	for _, list := range []snapshot{before, after} {
		for at := range list {
			if a, b := served(before[at]), served(after[at]); at[0] == c && a != b {
				out[[2]int{at[1], at[2]}] = [2]string{a, b}
			}
		}
	}
	return out
}

func (o *oracle) compareQuestion(affected []*busv1.AffectedRider, before, after snapshot) {
	o.t.Helper()
	for c, k := range o.kids {
		want, got := changesOf(c, before, after), map[[2]int][2]string{}
		i := slices.IndexFunc(affected, func(a *busv1.AffectedRider) bool { return a.StudentId == k.id })
		if i < 0 {
			if len(want) > 0 {
				o.fail("the question does not name %s", k.name)
			}
			continue
		}
		for _, x := range affected[i].Changes {
			last := o.n - 1
			if x.LastDay != nil {
				last = o.place(date(x.LastDay))
			}
			from, dir := o.place(date(x.FromDay)), int(x.Direction)-1
			text := func(stop, time, school string) string {
				if stop == "" {
					return ""
				}
				return stopText(stop) + " " + time + " " + school
			}
			real := false
			for d := from; d <= last; d++ {
				if o.weekday(d) == int(x.Weekday)-1 && o.school[d] && d < k.until {
					if _, twice := got[[2]int{d, dir}]; twice {
						o.fail("%s: %v is told twice", k.name, o.wire(d))
					}
					got[[2]int{d, dir}] = [2]string{text(x.StopBefore, x.TimeBefore, x.SchoolBefore), text(x.StopAfter, x.TimeAfter, x.SchoolAfter)}
					real = true
				}
			}
			if !real {
				o.fail("%s: a change without a day: %v", k.name, x)
			}
			first := func(d int) bool {
				_, changes := want[[2]int{d, 0}]
				_, home := want[[2]int{d, 1}]
				return changes || home
			}
			if !first(from) && !(from == o.today()+1 && first(from-1)) || (x.LastDay != nil && !first(last)) {
				o.fail("%s: nothing changes on the first or the last day of %v", k.name, x)
			}
		}
		o.compareDays(k.name+", the question", got, want)
	}
}

func (o *oracle) compareDays(what string, got, want map[[2]int][2]string) {
	o.t.Helper()
	if maps.Equal(got, want) {
		return
	}
	for _, at := range slices.SortedFunc(maps.Keys(maps.Collect(maps.All(merged(got, want)))), func(a, b [2]int) int { return a[0]*2 + a[1] - b[0]*2 - b[1] }) {
		if got[at] != want[at] {
			o.fail("%s: %s, direction %d: %q, want %q", what, o.day(at[0]).Format("Mon 2006-01-02"), at[1], got[at], want[at])
		}
	}
}

func merged(a, b map[[2]int][2]string) map[[2]int][2]string {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

// stopText is "Halt 01" as the oracle writes it: "0/1".
func stopText(name string) string { return name[5:6] + "/" + name[6:7] }

type crowd struct {
	line, weekday, direction int
}

// tooFull are the fullest trips per line, weekday and direction on which more children ride than there are seats, where it is worse than before.
func (o *oracle) tooFull(before, after snapshot, seats map[int][2]int) map[crowd]int {
	count := func(s snapshot) map[[3]int]int { // line, day, direction
		out := map[[3]int]int{}
		for at, r := range s {
			if runs(r) {
				out[[3]int{int(r[0] - '0'), at[1], at[2]}]++
			}
		}
		return out
	}
	was, out := count(before), map[crowd]int{}
	for at, n := range count(after) {
		have, had := o.lines[at[0]].seats, o.lines[at[0]].seats
		if x, ok := seats[at[0]]; ok {
			had, have = x[0], x[1]
		}
		if have > 0 && n > have && (n > was[at] || had == 0 || have < had) {
			c := crowd{at[0], o.weekday(at[1]), at[2]}
			out[c] = max(out[c], n)
		}
	}
	return out
}

// seated is what the rule of the full trips is there for: whatever was changed in whatever order, on no trip to come do more children ride than
// there are seats unless somebody has agreed to that number. asked: she was asked in this change and agreed.
func (o *oracle) seated(after snapshot, asked bool) {
	o.t.Helper()
	riders := map[[3]int]int{}
	for at, r := range after {
		if runs(r) {
			riders[[3]int{int(r[0] - '0'), at[1], at[2]}]++
		}
	}
	for trip, n := range o.allowed {
		o.allowed[trip] = min(n, riders[trip]) // whoever comes later is asked about again
	}
	for trip, n := range riders {
		if seats := o.lines[trip[0]].seats; seats > 0 && n > seats && n > o.allowed[trip] {
			if !asked {
				o.fail("line %d on %s, direction %d: %d children on %d seats, and nobody was asked", trip[0], o.day(trip[1]).Format("Mon 2006-01-02"), trip[2], n, seats)
			}
			o.allowed[trip] = n
		}
	}
}

func overText(list any) string {
	var out []string
	switch x := list.(type) {
	case map[crowd]int:
		for c, n := range x {
			out = append(out, fmt.Sprintf("%d %d %d: %d", c.line, c.weekday, c.direction, n))
		}
	case []*busv1.OverSeats:
		for _, s := range x {
			l := 0
			if strings.HasPrefix(s.RouteName, "Route Süd") {
				l = 1
			}
			out = append(out, fmt.Sprintf("%d %d %d: %d", l, s.Weekday-1, int(s.Direction)-1, s.Riders))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// compareRides reads bus_rides for the whole time and compares every row.
func (o *oracle) compareRides(after snapshot) {
	o.t.Helper()
	rows, err := o.pool.Query(context.Background(), `
		SELECT v.student_id::text, v.day, v.direction, v.stop_id::text, coalesce(to_char(v.stops_at, 'HH24:MI'), ''), coalesce(to_char(v.school_time, 'HH24:MI'), '')
		FROM bus_rides($1::date, $2::date) v`, command.ISO(o.day(o.today())), command.ISO(o.day(o.n-1)))
	if err != nil {
		o.fail("%v", err)
	}
	got := map[[3]int]string{}
	var id, direction, stop, at, school string
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &day, &direction, &stop, &at, &school}, func() error {
		c := slices.IndexFunc(o.kids, func(k kid) bool { return k.id == id })
		says := "?"
		for l := range o.lines {
			if i := slices.Index(o.lines[l].stops[:], stop); i >= 0 {
				says = strings.TrimSpace(fmt.Sprintf("%d/%d %s %s", l, i, at, school))
			}
		}
		got[[3]int{c, o.place(day), map[string]int{"OUT": 0, "HOME": 1}[direction]}] = says
		return nil
	}); err != nil {
		o.fail("%v", err)
	}
	for c, k := range o.kids {
		for d := o.today(); d < o.n; d++ {
			for x := range 2 {
				if a, b := got[[3]int{c, d, x}], o.ride(k, d, x); a != b {
					o.fail("bus_rides: %s on %s, direction %d: %q, want %q", k.name, o.day(d).Format("Mon 2006-01-02"), x, a, b)
				}
			}
		}
	}
	_ = after
}

type toldLine struct {
	From      string `json:"f"`
	Last      string `json:"l"`
	Direction string `json:"d"`
	Days      []int  `json:"w"`
	Before    *struct {
		Time   string `json:"t"`
		Stop   string `json:"s"`
		School string `json:"c"`
	} `json:"b"`
	After *struct {
		Time   string `json:"t"`
		Stop   string `json:"s"`
		School string `json:"c"`
	} `json:"a"`
}

func (o *oracle) told(id string, kind string) []notify.Params { return o.toldTo("", id, kind) }

// toldTo are the notices of a kind about a subject to a person, "" for any.
func (o *oracle) toldTo(who, id, kind string) []notify.Params {
	o.t.Helper()
	rows, err := o.pool.Query(context.Background(), `
		SELECT DISTINCT payload FROM notifications WHERE kind = $1 AND ($2 = '' OR subject_id = NULLIF($2, '')::uuid) AND ($3 = '' OR user_id = NULLIF($3, '')::uuid)`, kind, id, who)
	if err != nil {
		o.fail("%v", err)
	}
	var out []notify.Params
	var payload []byte
	if _, err := pgx.ForEachRow(rows, []any{&payload}, func() error {
		p, err := notify.ParseParams(payload)
		out = append(out, p)
		return err
	}); err != nil {
		o.fail("%v", err)
	}
	return out
}

func (o *oracle) noticeDay(text string) int {
	d, err := time.Parse("02.01.2006", text)
	if err != nil {
		o.fail("a notice names the day %q", text)
	}
	return o.place(d)
}

// compareNotice expands what the family of a child reads to days.
func (o *oracle) compareNotice(c int, kind string, concerned bool, before, after snapshot) {
	o.t.Helper()
	k := o.kids[c]
	list := o.told(k.id, kind)
	if !concerned {
		if len(list) != 0 {
			o.fail("%s: the family is told although nothing changes", k.name)
		}
		return
	}
	if len(list) != 1 {
		o.fail("%s: the family has %d notices of one change", k.name, len(list))
	}
	var lines []toldLine
	if err := json.Unmarshal([]byte(list[0].After), &lines); err != nil {
		o.fail("%s: %v", k.name, err)
	}
	want, got := changesOf(c, before, after), map[[2]int][2]string{}
	for _, x := range lines {
		last := o.n - 1
		if x.Last != "" {
			last = o.noticeDay(x.Last)
		}
		for d := o.noticeDay(x.From); d <= last; d++ {
			if !o.school[d] || d >= k.until || !slices.Contains(x.Days, o.weekday(d)+1) {
				continue
			}
			dir := map[string]int{"OUT": 0, "HOME": 1}[x.Direction]
			var pair [2]string
			if x.Before != nil {
				pair[0] = stopText(x.Before.Stop) + " " + x.Before.Time
			}
			if x.After != nil {
				pair[1] = stopText(x.After.Stop) + " " + x.After.Time
			}
			got[[2]int{d, dir}] = pair
		}
	}
	for at, pair := range want {
		// The time at the school stands in a notice only where it changes; the question holds it always.
		for i := range pair {
			if pair[i] != "" {
				pair[i] = pair[i][:strings.LastIndex(pair[i], " ")]
			}
		}
		want[at] = pair
	}
	o.compareDays(k.name+", the notice", got, want)
}

// compareDriver: the last trip when the line ends or its end moves, else the first day on which it runs in another way.
func (o *oracle) compareDriver(l int, was busLine) {
	o.t.Helper()
	line := o.lines[l]
	trips := func(b busLine, d int) string {
		saved := o.lines[l]
		o.lines[l] = b
		defer func() { o.lines[l] = saved }()
		says := ""
		for x := range 2 {
			if t, on := o.on(l, d, x); on {
				says += fmt.Sprintf("%d %s %v;", x, t.school, t.stops)
			}
		}
		return says
	}
	ends := line.runs[o.n-1] == [2]timing{} // without an end a line runs on to the last day
	first, last, lastBefore := -1, -1, -1
	for d := o.today(); d < o.n; d++ {
		a, b := trips(was, d), trips(line, d)
		if first < 0 && a != b {
			first = d
		}
		if b != "" {
			last = d
		}
		if a != "" {
			lastBefore = d
		}
	}
	day := func(d int) string {
		if d < 0 {
			return ""
		}
		return o.day(d).Format("02.01.2006")
	}
	// What each driver should read, and nothing else.
	want := map[string]map[string][]string{o.user(beat): {}, o.berta: {}}
	add := func(who, kind, from string) { want[who][kind] = append(want[who][kind], from) }
	stays := slices.ContainsFunc(line.runs[o.today():], func(t [2]timing) bool { return t != [2]timing{} })
	moves := was.id != "" && ends && last != lastBefore
	other := was.driver != line.driver && stays
	if other {
		o.seen["another driver"]++
		if was.driver != "" {
			add(was.driver, bus.KindDriverUnset, "")
		}
		add(line.driver, bus.KindDriverSet, "")
	}
	if moves || other && ends {
		o.seen["a last trip"]++
		add(line.driver, bus.KindDriverEnds, day(last))
	}
	if first >= 0 && was.id != "" && !other && (!moves || first <= min(last, lastBefore)) {
		o.seen["a driver's change"]++
		add(line.driver, bus.KindDriverRoute, day(first))
	}
	for who, kinds := range want {
		for _, kind := range []string{bus.KindDriverSet, bus.KindDriverUnset, bus.KindDriverEnds, bus.KindDriverRoute} {
			var got []string
			for _, p := range o.toldTo(who, "", kind) {
				got = append(got, p.From)
			}
			if kind == bus.KindDriverRoute && len(kinds[kind]) == 0 && len(got) == 1 && got[0] == day(o.today()) && !moves {
				continue // another number of seats: that is no other trip, and she reads it all the same
			}
			if !slices.Equal(got, kinds[kind]) {
				o.fail("the driver %s reads %s %q, want %q", map[bool]string{true: "Berta", false: "Beat"}[who == o.berta], kind, got, kinds[kind])
			}
		}
	}
}

// setRides enters the week of a child.
func (o *oracle) setRides() { o.setRidesAs(o.rnd.IntN(len(o.kids)), wanted{}) }

// wanted is a week that is entered on purpose: from a day on, with one ride.
type wanted struct {
	from     int
	nextYear bool
	slot     [2]int // weekday, direction
	stop     int    // as in kid.agreed, 0 for a week by chance
}

func (o *oracle) setRidesAs(c int, order wanted) {
	k := &o.kids[c]
	today := o.today()
	from := today + o.rnd.IntN(50)
	if o.rnd.IntN(3) == 0 {
		from = today
	}
	if order.stop > 0 {
		from = order.from
	}
	if order.nextYear || order.stop == 0 && o.rnd.IntN(12) == 0 {
		from = max(today, o.years[len(o.years)-1][0]) + o.rnd.IntN(20) // the next school year
	}
	if from >= k.until {
		return
	}
	year := o.n
	for _, y := range slices.Backward(o.years) {
		if y[1] > from {
			year = min(year, y[1])
		}
	}
	last, later := -1, o.rnd.IntN(5) == 0
	req := &busv1.SetStudentRidesRequest{StudentId: k.id, FromDay: o.wire(from), EndLater: later, OverrideReason: "x"}
	if order.stop == 0 && o.rnd.IntN(3) == 0 {
		last = from + o.rnd.IntN(20)
		req.LastDay = o.wire(last)
	}
	before := o.snapshot()
	until := min(year, last+1)
	if last < 0 {
		until = year
		if !later {
			until = min(year, o.nextWeek(*k, from))
		}
	}
	agreed := slices.Clone(k.agreed)
	clears := o.rnd.IntN(6) == 0
	refused := false
	few := o.rnd.IntN(3) > 0   // at stops that a trip serves on the first day
	often := 1 + o.rnd.IntN(3) // of four rides
	main := o.rnd.IntN(2)      // the line of most rides
	for w := range 5 {
		for x := range 2 {
			stop := 0
			if order.stop > 0 {
				if order.slot == [2]int{w, x} {
					stop = order.stop
					l, i := (stop-1)/2, (stop-1)%2
					req.Rides = append(req.Rides, &busv1.StudentRide{Weekday: int32(w + 1), Direction: []busv1.BusDirection{out, home}[x], StopId: o.lines[l].stops[i]})
				}
			} else if !clears && o.rnd.IntN(4) < often {
				l, i := main, o.rnd.IntN(2)
				if o.rnd.IntN(5) == 0 {
					l = 1 - l
				}
				if o.lines[l].stops[i] != "" && (!few || o.lines[l].runs[from][x].stops[i] != "" && o.lines[l].runs[from][x].days&(1<<w) != 0) {
					stop = l*2 + i + 1
					req.Rides = append(req.Rides, &busv1.StudentRide{Weekday: int32(w + 1), Direction: []busv1.BusDirection{out, home}[x], StopId: o.lines[l].stops[i]})
				}
			}
			start := from
			if from == today && o.weekday(today) == w {
				if a := k.agreed[today][w][x]; a > 0 && o.left((a-1)/2, x) || stop > 0 && o.left((stop-1)/2, x) {
					start = today + 1
				}
			}
			end := until
			if later {
				end = o.n
			}
			// Is there a trip on one of the new days, or has she agreed on this stop for a day to come?
			some, served, known := false, false, false
			for d := today; d < o.n; d++ {
				if !o.school[d] || o.weekday(d) != w || d >= k.until {
					continue
				}
				known = known || stop > 0 && k.agreed[d][w][x] == stop
				if stop > 0 && d >= start && d < until {
					some = true
					if t, on := o.on((stop-1)/2, d, x); on && t.stops[(stop-1)%2] != "" {
						served = true
					}
				}
			}
			refused = refused || some && !served && !known
			for d := start; d < end; d++ {
				if d < until {
					agreed[d][w][x] = stop
				} else {
					agreed[d][w][x] = 0
				}
			}
		}
	}
	o.log = append(o.log, fmt.Sprintf("%s: %v from %v last %v later %v", k.name, req.Rides, req.FromDay, req.LastDay, later))
	o.exec(`DELETE FROM notifications`)
	send := func() (*busv1.SetStudentRidesResponse, error) {
		req.IdempotencyKey, req.Version = key(), o.version[k.id]
		return o.svc.SetStudentRides(o.as(andrea), req)
	}
	if o.version == nil {
		o.version = map[string]int64{}
	}
	var version int64
	if err := o.pool.QueryRow(context.Background(), `SELECT row_version FROM bus_riders WHERE student_id = $1::uuid`, k.id).Scan(&version); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		o.fail("%v", err)
	}
	o.version[k.id] = version
	req.OverrideReason = ""
	res, err := send()
	if status.Convert(err).Message() == "stop_not_served" && status.Code(err) == codes.InvalidArgument {
		if !refused {
			o.fail("refused: %v", err)
		}
		o.seen["a stop that is not served"]++
		return
	}
	if err != nil {
		o.fail("the week: %v", err)
	}
	old := k.agreed
	k.agreed = agreed
	if res.Rider != nil {
		k.settled = max(k.settled, from)
	}
	after := o.snapshot()
	wantOver := o.tooFull(before, after, nil)
	if (res.Rider == nil) != (len(wantOver) > 0) || overText(res.OverSeats) != overText(wantOver) {
		o.fail("too full: %s, want %s", overText(res.OverSeats), overText(wantOver))
	}
	if res.Rider == nil {
		o.seen["a full trip"]++
		req.OverrideReason, req.OverKey = "Nur diese Woche", res.OverKey
		if res, err = send(); err != nil || res.Rider == nil {
			o.fail("with a reason: %v, %v", res, err)
		}
		k.settled = max(k.settled, from)
	}
	_ = old
	o.compareRides(after)
	o.seated(after, len(wantOver) > 0)
	o.comparePage(c, res.Rider)
	changed := false
	for d := today; d < o.n && !changed; d++ {
		for x := range 2 {
			at := [3]int{c, d, x}
			changed = changed || before[at] != after[at]
		}
	}
	o.compareWeeks(c, from, changed, after)
	o.seen["a week"]++
	if from >= o.years[len(o.years)-1][0] {
		o.seen["a week of the next year"]++
	}
	if later {
		o.seen["later weeks ended"]++
	}
	for i := range o.kids {
		if i != c && len(o.told(o.kids[i].id, bus.KindRidesSet)) != 0 {
			o.fail("%s is told about another child", o.kids[i].name)
		}
	}
}

// nextWeek is the first day after the given one on which another week of the child begins: she rides otherwise from there on, whether there is
// school on it or not. A ride of today whose trip has left begins tomorrow and makes no other week.
func (o *oracle) nextWeek(k kid, after int) int {
	today := o.today()
	for d := after + 1; d < o.n; d++ {
		other, rides := false, false
		for w := range 5 {
			for x := range 2 {
				a, b := k.agreed[d-1][w][x], k.agreed[d][w][x]
				rides = rides || b > 0
				if a == b || d == today+1 && w == o.weekday(today) && (a > 0 && o.left((a-1)/2, x) || b > 0 && o.left((b-1)/2, x)) {
					continue
				}
				other = true
			}
		}
		if other && rides {
			return d
		}
	}
	return o.n
}

// rider reads a child as the page does.
func (o *oracle) rider(c int) *busv1.BusRider {
	o.t.Helper()
	list, err := o.svc.ListBusRiders(o.as(andrea), &busv1.ListBusRidersRequest{})
	if err != nil {
		o.fail("the riders: %v", err)
	}
	i := slices.IndexFunc(list.Riders, func(r *busv1.BusRider) bool { return r.StudentId == o.kids[c].id })
	defer func() {
		if i >= 0 {
			o.compareLastYear(c, list.Riders[i].LastYear)
		}
	}()
	if i < 0 {
		if o.kids[c].until > o.today() {
			o.fail("%s is not on the page", o.kids[c].name)
		}
		return &busv1.BusRider{}
	}
	return list.Riders[i]
}

// compareLastYear: who rode to the last day of the school year that is over, is at the school in the next one and the office has entered nothing for it yet.
func (o *oracle) compareLastYear(c int, got *busv1.RideWeek) {
	o.t.Helper()
	k, today := o.kids[c], o.today()
	want := map[[2]int]int{}
	for i, y := range o.years {
		if i == 0 || today >= y[1] || today < o.years[i-1][1] || k.until <= max(today, y[0]) {
			continue
		}
		for w := range 5 {
			for x := range 2 {
				if stop := k.agreed[o.years[i-1][1]-1][w][x]; stop > 0 {
					want[[2]int{w, x}] = stop
				}
			}
		}
		if k.settled >= o.years[i-1][1] {
			want = nil
		}
	}
	rides := map[[2]int]int{}
	for _, r := range got.GetRides() {
		for l := range o.lines {
			if i := slices.Index(o.lines[l].stops[:], r.StopId); i >= 0 {
				rides[[2]int{int(r.Weekday) - 1, int(r.Direction) - 1}] = l*2 + i + 1
			}
		}
	}
	if len(want)+len(rides) > 0 && !maps.Equal(rides, want) {
		o.fail("%s rode last year %v, want %v", k.name, rides, want)
	}
	if len(want) > 0 {
		o.seen["who rode last year"]++
	}
}

// reopen opens each week of a child in the form and saves it as it is: nothing changes, and nobody is told.
func (o *oracle) reopen() {
	c := o.rnd.IntN(len(o.kids))
	k := o.kids[c]
	o.log = append(o.log, k.name+": every week opened and saved")
	before := o.snapshot()
	for i := range o.rider(c).Weeks {
		r := o.rider(c)
		w := r.Weeks[i]
		o.exec(`DELETE FROM notifications`)
		// On any day of the week as *Gilt ab*, also a coming one.
		from, last := o.place(date(w.FromDay)), min(o.place(date(w.LastDay)), k.until-1)
		req := opened(r.Weeks, o.day(from+o.rnd.IntN(last-from+1)))
		req.IdempotencyKey, req.StudentId, req.Version = key(), k.id, r.Version
		res, err := o.svc.SetStudentRides(o.as(andrea), req)
		if err != nil || res.Rider == nil {
			o.fail("%s, the week from %v: %v, %v", k.name, w.FromDay, res, err)
		}
		if n := o.one(`SELECT count(*)::text FROM notifications`); n != "0" {
			o.fail("%s, the week from %v: %s notices of a week saved as it was", k.name, w.FromDay, n)
		}
		o.kids[c].settled = max(o.kids[c].settled, o.place(date(req.FromDay)))
		o.compareRides(before)
		if !slices.EqualFunc(r.Weeks, res.Rider.Weeks, func(a, b *busv1.RideWeek) bool { return proto.Equal(a, b) }) {
			o.fail("%s, the week from %v: the weeks were %v and are %v", k.name, w.FromDay, r.Weeks, res.Rider.Weeks)
		}
		o.seen["a week opened and saved as it was"]++
	}
}

// holiday moves a day off: one more, or one less.
func (o *oracle) holiday() {
	d := o.today() + 1 + o.rnd.IntN(60)
	if o.weekday(d) > 4 {
		return
	}
	in := slices.ContainsFunc(o.years, func(y [2]int) bool { return d >= y[0] && d < y[1] })
	o.exec(`DELETE FROM notifications`)
	switch {
	case o.school[d]:
		o.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Zufall später', $1::date, $1::date FROM academic_years WHERE period @> $1::date`, command.ISO(o.day(d)))
		o.school[d] = false
	case in && o.one(`SELECT count(*)::text FROM school_holidays WHERE $1::date BETWEEN first_day AND last_day AND name NOT LIKE 'Zufall%'`, command.ISO(o.day(d))) == "0":
		o.exec(`DELETE FROM school_holidays WHERE first_day = $1::date AND last_day = $1::date AND name LIKE 'Zufall%'`, command.ISO(o.day(d)))
		o.school[d] = true
	default:
		return
	}
	o.seen["a holiday that moves"]++
	o.log = append(o.log, "school on "+o.day(d).Format("Mon 2006-01-02")+": "+fmt.Sprint(o.school[d]))
	o.follow()
}

// leave ends the enrolment of a child on a day.
func (o *oracle) leave() {
	c := o.rnd.IntN(len(o.kids))
	k := &o.kids[c]
	d := o.today() + 1 + o.rnd.IntN(90)
	if d >= k.until {
		return
	}
	k.until = d
	for i, y := range o.years {
		if i > 0 && d > o.years[i-1][1] && d <= y[0] {
			k.until = o.years[i-1][1] // between two school years nobody is enrolled
		}
	}
	o.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) >= $2::date`, k.id, command.ISO(o.day(d)))
	o.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid AND active_period @> $2::date`, k.id, command.ISO(o.day(d)))
	o.seen["an enrolment that ends"]++
	o.log = append(o.log, k.name+" leaves on "+o.day(d).Format("Mon 2006-01-02"))
	o.follow()
}

// moveYear moves the last day of the next school year, while nobody has agreed on a ride in it: whoever is settled for it stays so.
func (o *oracle) moveYear() {
	y := &o.years[len(o.years)-1]
	for _, k := range o.kids {
		if slices.ContainsFunc(k.agreed[y[0]:], func(week [5][2]int) bool { return week != [5][2]int{} }) {
			return
		}
	}
	old, now := y[1], y[1]+[]int{-9, -3, 4, 10}[o.rnd.IntN(4)]
	if now >= o.n || o.today() >= min(old, now) {
		return
	}
	years := func() {
		o.exec(`UPDATE academic_years SET period = daterange(lower(period), $1::date) WHERE lower(period) = $2::date`, command.ISO(o.day(now)), command.ISO(o.day(y[0])))
	}
	if now > old {
		years()
	}
	o.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $1::date) WHERE upper(active_period) = $2::date`, command.ISO(o.day(now)), command.ISO(o.day(old)))
	if now < old {
		years()
	}
	for d := min(old, now); d < max(old, now); d++ {
		o.school[d] = now > old && o.weekday(d) < 5
	}
	y[1] = now
	for c := range o.kids {
		if o.kids[c].until == old {
			o.kids[c].until = now
		}
	}
	o.seen["the end of a school year that moves"]++
	o.log = append(o.log, "the next school year ends on "+o.day(now-1).Format("Mon 2006-01-02"))
	o.follow()
}

// follow compares everything after a change that is none of the bus: the rides and every page follow by themselves.
func (o *oracle) follow() {
	after := o.snapshot()
	o.compareRides(after)
	// A trip that is full because a day of school came back was agreed to with its week or its line.
	o.seated(after, true)
	for c := range o.kids {
		if o.kids[c].until > o.today() {
			o.comparePage(c, o.rider(c))
		}
	}
}

// fill puts two children on the same trip of a line with one seat, or takes the second seat away while both ride.
func (o *oracle) fill(seatsLast bool) {
	today := o.today()
	for l := range o.lines {
		for d := today + 1; d < min(o.n, today+80); d++ {
			for x := range 2 {
				t, on := o.on(l, d, x)
				i := slices.IndexFunc(t.stops[:], func(at string) bool { return at != "" })
				if !on || i < 0 || o.kids[0].until <= d || o.kids[2].until <= d {
					continue
				}
				if !seatsLast {
					o.saveLineAs(l, 1)
				}
				for _, c := range []int{0, 2} {
					o.setRidesAs(c, wanted{from: d, slot: [2]int{o.weekday(d), x}, stop: l*2 + i + 1})
				}
				if seatsLast {
					o.saveLineAs(l, 1)
				}
				return
			}
		}
	}
}

// comparePage expands the weeks of the page to days: each names only what holds, also what no trip makes.
func (o *oracle) comparePage(c int, r *busv1.BusRider) {
	o.t.Helper()
	k, today := o.kids[c], o.today()
	got := map[[2]int][2]string{}
	for _, p := range r.Plans {
		last := o.n - 1
		if p.LastDay != nil {
			last = o.place(date(p.LastDay))
		}
		for d := o.place(date(p.FromDay)); d <= last; d++ {
			for _, x := range p.Rides {
				if o.school[d] && d < k.until && o.weekday(d) == int(x.Weekday)-1 {
					got[[2]int{d, int(x.Direction) - 1}] = [2]string{strings.TrimSpace(stopText(x.StopName) + " " + x.Time)}
				}
			}
		}
	}
	want := map[[2]int][2]string{}
	for d := today; d < o.n; d++ {
		for x := range 2 {
			if says := o.ride(k, d, x); says != "" && !(d == today && o.left(int(says[0]-'0'), x)) {
				if runs(says) {
					says = says[:strings.LastIndex(says, " ")]
				}
				want[[2]int{d, x}] = [2]string{says}
			}
		}
	}
	// A trip of today that has left stands on no page of its own, but in the week that goes on.
	for x := range 2 {
		if _, there := want[[2]int{today, x}]; !there {
			delete(got, [2]int{today, x})
		}
	}
	o.compareDays(k.name+", the page", got, want)
}

// compareWeeks expands the notice of a week to days: from the first day of the change on it says every ride that a trip makes.
func (o *oracle) compareWeeks(c, from int, changed bool, after snapshot) {
	o.t.Helper()
	k := o.kids[c]
	list := o.told(k.id, bus.KindRidesSet)
	if (len(list) == 1) != changed || len(list) > 1 {
		o.fail("%s: %d notices, changed %v", k.name, len(list), changed)
	}
	if !changed {
		return
	}
	var lines []toldLine
	if list[0].After != "" {
		if err := json.Unmarshal([]byte(list[0].After), &lines); err != nil {
			o.fail("%v", err)
		}
	}
	got, want := map[[2]int][2]string{}, map[[2]int][2]string{}
	for _, x := range lines {
		last := o.n - 1
		if x.Last != "" {
			last = o.noticeDay(x.Last)
		}
		for d := o.noticeDay(x.From); d <= last; d++ {
			if o.school[d] && d < k.until && slices.Contains(x.Days, o.weekday(d)+1) && x.After != nil {
				got[[2]int{d, map[string]int{"OUT": 0, "HOME": 1}[x.Direction]}] = [2]string{stopText(x.After.Stop) + " " + x.After.Time}
			}
		}
	}
	for at, r := range after {
		if at[0] == c && at[1] >= from && runs(r) {
			want[[2]int{at[1], at[2]}] = [2]string{r[:strings.LastIndex(r, " ")]}
		}
	}
	for x := range 2 {
		if _, there := want[[2]int{o.today(), x}]; !there {
			delete(got, [2]int{o.today(), x})
		}
	}
	o.compareDays(k.name+", the notice of the week", got, want)
}

func TestPlan_againstTheOracle(t *testing.T) {
	var lock sync.Mutex
	seen := map[string]int{}
	t.Run("worlds", func(t *testing.T) {
		for world := range uint64(4) {
			t.Run(fmt.Sprint(world), func(t *testing.T) {
				t.Parallel()
				d := newDepot(t)
				d.exec(`INSERT INTO academic_years (name, period, released_at) SELECT '2027/28', '[2027-08-16,2028-07-08)', '2026-08-17' WHERE NOT EXISTS (SELECT 1 FROM academic_years WHERE lower(period) > '2027-07-31')`)
				mine := map[string]int{}
				for i := range uint64(*sequences) {
					o := newOracle(t, d, world*1_000_000+i, mine)
					o.log = append(o.log, fmt.Sprintf("world %d, sequence %d", world, i))
					o.play(i)
				}
				lock.Lock()
				defer lock.Unlock()
				for what, n := range mine {
					seen[what] += n
				}
			})
		}
	})
	t.Log(seen)
	// Whatever the number of sequences: a case that never came up was not tested.
	for _, what := range []string{"a line saved", "a question", "a week", "a full trip", "a line that fills a trip", "a last trip", "a driver's change", "another driver", "a stop that is not served",
		"a week of the next year", "later weeks ended", "a child who leaves", "an enrolment that ends", "a holiday that moves", "the turn of the school year", "who rode last year", "the end of a school year that moves", "a week opened and saved as it was"} {
		if seen[what] == 0 && !t.Failed() {
			t.Errorf("no sequence had %s", what)
		}
	}
}

func (o *oracle) play(i uint64) {
	for range 3 {
		o.saveLine()
	}
	o.fill(i%2 == 0)
	if i%4 == 0 {
		o.setRidesAs(o.rnd.IntN(len(o.kids)), wanted{nextYear: true})
	}
	for range 12 {
		switch o.rnd.IntN(11) {
		case 0, 1, 2:
			o.saveLine()
		case 3:
			o.endLine()
		case 4:
			if next := o.years[len(o.years)-1][0]; o.rnd.IntN(8) == 0 && o.today() < next {
				o.seen["the turn of the school year"]++
				o.clockTo(next - 10 + o.rnd.IntN(20))
				o.follow()
			} else if o.today() < o.n-100 {
				o.clockTo(o.today() + 1 + o.rnd.IntN(12))
			}
		case 5:
			o.reopen()
		case 6:
			if o.rnd.IntN(2) == 0 {
				o.holiday()
			} else if o.rnd.IntN(3) == 0 {
				o.leave()
			} else {
				o.moveYear()
			}
		default:
			o.setRides()
		}
	}
	o.reopen()
}
