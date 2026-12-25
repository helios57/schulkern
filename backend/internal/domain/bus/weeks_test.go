package bus_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// weeks writes the weeks of a child as the form opens them: "2026-11-17 2026-11-30", "open" behind one without a last day of its own.
func weeks(r *busv1.BusRider) (out []string) {
	for _, w := range r.Weeks {
		text := fmt.Sprintf("%s %s", date(w.FromDay).Format(time.DateOnly), date(w.LastDay).Format(time.DateOnly))
		if w.Open {
			text += " open"
		}
		out = append(out, text)
	}
	return out
}

// The turn of the school year (REQ-CUST-OPS-006): an agreement ends with its year. In the new one the office finds who rode to the end of the
// last and has nothing entered yet, with the week to take over; whoever stopped before, has left or is entered is not among them.
func TestWeeks_theTurnOfTheSchoolYear(t *testing.T) {
	d := newDepot(t)
	line := d.north()
	line.Seats = 0
	r := d.save(line)
	mael, leo, anna, lara := d.student("Mael", "Wyss"), d.student("Leo", "Keller"), d.student("Anna", "Nussbaum"), d.student("Lara", "Wenger")
	for _, id := range []string{mael, leo, lara} {
		d.mustSet(id, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]), ride(4, home, now(r).Stops[1]))
	}
	if _, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: anna, FromDay: day(2026, 11, 17), LastDay: day(2027, 3, 31),
		Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[2])}}); err != nil {
		t.Fatal(err)
	}
	last := d.one(`SELECT (upper(period) - 1)::text FROM academic_years WHERE period @> '2026-11-17'::date`)
	equal(t, "open to the end of the year", weeks(d.rider(mael)), "2026-11-17 "+last+" open")
	equal(t, "until spring", weeks(d.rider(anna)), "2026-11-17 2027-03-31")
	if got := d.rider(mael).LastYear; got != nil {
		t.Errorf("this year: %v", got)
	}

	d.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	d.exec(`WITH new AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT student_id, n.class_id, grade, '[2027-08-16,2028-07-08)' FROM student_enrollments, new n
		WHERE student_id = ANY($1::uuid[]) AND active_period @> '2027-06-01'::date`, []string{mael, anna, lara})
	for _, today := range []struct {
		m, d  int
		first string
	}{{7, 20, "2027-08-16"}, {8, 25, "2027-08-25"}} {
		d.clock.Set(time.Date(2027, time.Month(today.m), today.d, 8, 0, 0, 0, clock.Zurich))
		got := d.rider(mael)
		if w := got.LastYear; len(got.Weeks) != 0 || w == nil || date(w.FromDay).Format(time.DateOnly) != today.first || date(w.LastDay).Format(time.DateOnly) != "2028-07-07" || !w.Open ||
			len(w.Rides) != 2 || w.Rides[0].StopName != "Hofmatt Abzweigung" || w.Rides[1].Direction != home {
			t.Errorf("on %d.%d.: %v", today.d, today.m, got)
		}
		if w := d.rider(anna).LastYear; w != nil {
			t.Errorf("Anna stopped in spring: %v", w)
		}
	}
	// While the classes are entered nobody can tell yet that Leo has left the school; a month after it began he has.
	d.rider(leo)
	d.clock.Set(time.Date(2027, 9, 15, 8, 0, 0, 0, clock.Zurich))
	for _, x := range d.riders() {
		if x.StudentId == leo {
			t.Error("Leo has left the school")
		}
	}
	d.clock.Set(time.Date(2027, 8, 25, 8, 0, 0, 0, clock.Zurich))
	// The office states that Lara does not ride any more: she is settled for this year, and nothing changes for anybody.
	d.exec(`DELETE FROM notifications`)
	for range 2 {
		if res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: lara, FromDay: day(2027, 8, 25), Version: d.rider(lara).Version}); err != nil ||
			res.Rider.LastYear != nil || len(res.Rider.Weeks) != 0 {
			t.Errorf("Lara: %v, %v", res, err)
		}
	}
	if n := d.one(`SELECT count(*)::text FROM notifications`); n != "0" {
		t.Errorf("%s notices of a child who has not ridden this year", n)
	}
	// She stays settled when the school admin moves the last day of the year.
	for _, end := range []string{"2028-07-15", "2028-07-01", "2028-07-08"} {
		d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2028-06-30') WHERE lower(active_period) = '2027-08-16'`)
		d.exec(`UPDATE academic_years SET period = daterange(lower(period), $1::date) WHERE lower(period) = '2027-08-16'`, end)
		d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $1::date) WHERE lower(active_period) = '2027-08-16'`, end)
		if got := d.rider(lara).LastYear; got != nil {
			t.Errorf("with a school year to %s Lara is asked about again: %v", end, got)
		}
		if got := d.rider(mael).LastYear; got == nil {
			t.Errorf("with a school year to %s Mael is not asked about any more", end)
		}
	}
	w := d.rider(mael).LastYear
	res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: w.FromDay, Rides: w.Rides, Version: d.rider(mael).Version})
	if err != nil || res.Rider.LastYear != nil {
		t.Fatalf("taken over: %v, %v", res, err)
	}
	equal(t, "this year again", weeks(res.Rider), "2027-08-25 2028-07-07 open")
	if text := d.text(bus.KindRidesSet, i18n.DeCH); !strings.Contains(text, "Ab 26.08.2027 bis Ende Schuljahr (07.07.2028): Di hin 07:20") || !strings.Contains(text, "Do zurück 15:58") {
		t.Errorf("the family reads %q", text)
	}
}

// The end that the family reads is the real one: of an open week the school year's, of a child who leaves her last ride.
func TestWeeks_ofAChildWhoLeaves(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-15') WHERE student_id = $1::uuid`, mael)
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	if text := d.text(bus.KindRidesSet, i18n.DeCH); text != "So fährt Mael mit dem Schulbus: Vom 17.11.2026 bis 12.01.2027: Di hin 07:20 ab Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the family reads %q", text)
	}
}

// What a command keeps for its repetition are IDs, and the driver's notice keeps no name: both are read from the rows.
func TestStored_noNames(t *testing.T) {
	d := newDepot(t)
	save := &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: d.north()}
	line, err := d.svc.SaveBusRoute(d.as(karin), save)
	if err != nil {
		t.Fatal(err)
	}
	mael := d.student("Mael", "Wyss")
	set := &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: mael, FromDay: day(2026, 11, 17), Rides: []*busv1.StudentRide{ride(2, out, line.Route.Timetables[0].Stops[0])}}
	first, err := d.svc.SetStudentRides(d.as(andrea), set)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Mael", "Wyss", "Hofmatt", "Zimmermann"} {
		if n := d.one(`SELECT count(*)::text FROM processed_commands WHERE position(convert_to($1, 'UTF8') IN response) > 0`, name); n != "0" {
			t.Errorf("%s stands in %s stored answers", name, n)
		}
	}
	if n := d.one(`SELECT count(*)::text FROM notifications WHERE kind LIKE 'bus.driver%' AND (position(convert_to('Mael', 'UTF8') IN payload) > 0 OR position(convert_to('Wyss', 'UTF8') IN payload) > 0)`); n != "0" {
		t.Errorf("%s notices of the driver keep the name", n)
	}
	if text := bus.Renderers()[bus.KindDriverRides].Render(i18n.DeCH, notify.View{}).What; strings.Contains(text, "Mael") {
		t.Errorf("without the child: %q", text)
	}
	if again, err := d.svc.SetStudentRides(d.as(andrea), set); err != nil || !proto.Equal(first, again) {
		t.Errorf("the week again: %v, %v, want %v", again, err, first)
	}
	if again, err := d.svc.SaveBusRoute(d.as(karin), save); err != nil || again.Route.GetDriverName() != "Beat Zimmermann" || again.Route.Riders != 1 {
		t.Errorf("the line again, as it is now: %v, %v", again, err)
	}
	// What is gone meanwhile is its ID alone.
	d.exec(`DELETE FROM bus_timetables`)
	d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-10') WHERE student_id = $1::uuid`, mael)
	if again, err := d.svc.SaveBusRoute(d.as(karin), save); err != nil || again.Route.GetId() != line.Route.Id || again.Route.Name != "" {
		t.Errorf("a line that is over: %v, %v", again, err)
	}
	if again, err := d.svc.SetStudentRides(d.as(andrea), set); err != nil || again.Rider.GetStudentId() != mael || again.Rider.StudentName != "" {
		t.Errorf("a child who has left: %v, %v", again, err)
	}
}

// Another driver, other times and another end in one save: whoever is new is told that she drives now and until when, whoever stays both that the
// times change and when the last trip is.
func TestDrivers_severalThingsAtOnce(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	berta := d.one(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at) SELECT 'berta@example.ch', 'Berta', 'Fahrerin', roles, status, preferred_locale, created_at, updated_at
		FROM users WHERE email = $1 RETURNING user_id::text`, beat)
	end := func(from [3]int, version int64) {
		t.Helper()
		if res, err := d.svc.RemoveBusRoute(d.as(karin), &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: version, FromDay: day(from[0], from[1], from[2])}); err != nil || !res.Removed {
			t.Fatalf("the end: %v, %v", res, err)
		}
	}
	end([3]int{2027, 1, 20}, r.Version)
	r = routes(t, d, karin).Routes[0]
	told := func(who, kind string) string {
		return d.one(`SELECT coalesce(string_agg(u.first_name, ','), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 AND u.first_name = $2`, kind, who)
	}
	// The same driver: earlier times from tomorrow on, and no end any more.
	d.exec(`DELETE FROM notifications`)
	now(r).Stops[0].OutTime = "07:15"
	r, _ = d.confirmed(&busv1.SaveBusRouteRequest{Route: r, EndLater: true})
	if told("Beat", bus.KindDriverRoute) == "" {
		t.Error("the driver does not read that the times change")
	}
	// A new driver for a line with an end.
	end([3]int{2027, 1, 20}, r.Version)
	r = routes(t, d, karin).Routes[0]
	d.exec(`DELETE FROM notifications`)
	now(r).Stops[0].OutTime = "07:18"
	r.DriverUserId = berta
	d.confirmed(&busv1.SaveBusRouteRequest{Route: r})
	if told("Beat", bus.KindDriverUnset) == "" || told("Berta", bus.KindDriverSet) == "" || told("Berta", bus.KindDriverEnds) == "" || told("Beat", bus.KindDriverRoute)+told("Beat", bus.KindDriverEnds) != "" {
		t.Errorf("told: %s", d.one(`SELECT string_agg(u.first_name || ' ' || n.kind, ', ') FROM notifications n JOIN users u USING (user_id)`))
	}
	if text := d.text(bus.KindDriverEnds, i18n.DeCH); text != "Deine Linie Route Nord fährt am 19.01.2027 zum letzten Mal." {
		t.Errorf("Berta reads %q", text)
	}
}

// UJ-02.E37 (Go, with the bus on): a student gives up the Thursday afternoon and still rides home at four then. The preview names the ride, the
// approved change names it to the office, and the ride stays. A bus that leaves after the morning belongs to the morning.
func TestHalfDays_aRideThatNobodyNeeds(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	noon := d.save(&busv1.BusRoute{Name: "Mittagsbus", DriverUserId: d.user(beat), Timetables: []*busv1.BusTimetable{{HomeWeekdays: []int32{4}, DepartsAt: "12:10",
		Stops: []*busv1.BusStop{{Name: "Hofmatt Abzweigung", HomeTime: "12:30"}}}}})
	mael, leo := d.student("Mael", "Wyss"), d.student("Leo", "Keller")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, home, now(r).Stops[0]), ride(4, out, now(r).Stops[0]), ride(4, home, now(r).Stops[0]))
	d.mustSet(leo, day(2026, 11, 17), 0, ride(4, home, now(noon).Stops[0]))
	d.exec(`DELETE FROM notifications`)
	all, _ := halfdays.Parse("1111111111")
	without, _ := halfdays.Parse("1111111101") // no Thursday afternoon
	at := func(y, m, dd int) time.Time { return time.Date(y, time.Month(m), dd, 0, 0, 0, 0, time.UTC) }
	change := func(student string) halfdays.Change {
		return halfdays.Change{StudentID: student, Locale: i18n.DeCH, Weeks: []halfdays.Week{
			{From: at(2026, 11, 9), To: at(2026, 11, 16), Before: all, After: without}, // over
			{From: at(2027, 2, 1), To: at(2027, 7, 3), Before: all, After: without}}}
	}
	got, err := bus.HalfDays{}.HalfDayEffects(context.Background(), d.pool, d.clock.Now(), change(mael))
	if err != nil || len(got) != 1 || got[0].Kind != halfdays.EffectBus || got[0].Title != "Schulbus" ||
		got[0].Text != "Diese Fahrten bleiben eingetragen, bis das Sekretariat sie ändert: Do zurück 16:10 bis Hofmatt Abzweigung (Route Nord)." {
		t.Errorf("the preview: %v, %v", got, err)
	}
	if got, err := (bus.HalfDays{}).HalfDayEffects(context.Background(), d.pool, d.clock.Now(), change(leo)); err != nil || len(got) != 0 {
		t.Errorf("the bus at noon: %v, %v", got, err)
	}
	before := d.agreed(mael)
	for _, id := range []string{mael, leo} {
		if err := pgx.BeginFunc(context.Background(), d.pool, func(tx pgx.Tx) error {
			return bus.HalfDays{}.HalfDaysChanged(context.Background(), tx, d.clock.Now(), d.user(karin), change(id))
		}); err != nil {
			t.Fatal(err)
		}
	}
	if who := d.told(bus.KindHalfDays); who != "Andrea" || d.one(`SELECT count(*)::text FROM notifications`) != "1" || d.agreed(mael) != before {
		t.Errorf("told %q, the rides %s", who, d.agreed(mael))
	}
	if text := d.text(bus.KindHalfDays, i18n.DeCH); !strings.HasPrefix(text, "Mael Wyss ist ab 01.02.2027 an einigen Halbtagen nicht mehr in der Schule") || !strings.Contains(text, "Do zurück 16:10") {
		t.Errorf("the office reads %q", text)
	}
	// An absence of the morning concerns the bus at noon, one of the afternoon does not.
	for h, n := range map[presence.Halves]int{{Morning: true}: 1, {Afternoon: true}: 0} {
		if got, err := bus.Effects().AbsenceEffects(context.Background(), d.pool, d.clock.Now(), presence.AbsencePlan{StudentID: leo, Locale: i18n.DeCH,
			Days: []presence.DayChange{{Day: at(2026, 11, 19), After: h}}}); err != nil || len(got) != n {
			t.Errorf("an absence of %v: %v, %v", h, got, err)
		}
	}
	broken := change(mael)
	broken.StudentID = "x"
	if _, err := (bus.HalfDays{}).HalfDayEffects(context.Background(), d.pool, d.clock.Now(), broken); err == nil {
		t.Error("a change that cannot be read has no effects")
	}
}

// Before the classes of the new school year are entered the office can put a child on the bus (REQ-CUST-GOV-072): she is in the list with her last class, the
// trip counts her, and the family reads the end of the year, not a day on which nobody can tell yet that she has left.
func TestWeeks_beforeTheNewClassesAreEntered(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	d.clock.Set(time.Date(2027, 8, 9, 8, 0, 0, 0, clock.Zurich))
	if x := d.rider(mael); x == nil || x.ClassName == "" {
		t.Fatalf("Mael in the list: %v", x)
	}
	equal(t, "his week", weeks(d.mustSet(mael, day(2027, 8, 16), 0, ride(2, out, now(r).Stops[0]))), "2027-08-16 2028-07-07 open")
	if text := d.text(bus.KindRidesSet, i18n.DeCH); !strings.Contains(text, "bis Ende Schuljahr (07.07.2028)") {
		t.Errorf("the family reads %q", text)
	}
}
