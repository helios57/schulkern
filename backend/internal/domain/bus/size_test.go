package bus_test

import (
	"testing"

	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

// bigSchool is a school in which 300 children ride every day to the end of the school year on ten lines.
func bigSchool(b *testing.B) (d *depot, r *busv1.BusRoute, child string) {
	b.Helper()
	d = newDepot(b)
	for i := range 10 {
		line := d.north()
		line.Name, line.Seats = "Linie "+string(rune('A'+i)), 40
		r = d.save(line)
	}
	d.exec(`INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) SELECT 'Kind', 'Nr. ' || n, 'de-CH', '2026-08-01', '2026-08-01' FROM generate_series(1, 300) n`)
	d.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period)
		SELECT s.student_id, (SELECT class_id FROM classes LIMIT 1), 5, (SELECT period FROM academic_years WHERE period @> '2026-11-17'::date) FROM students s WHERE s.first_name = 'Kind'`)
	d.exec(`INSERT INTO bus_subscriptions (student_id, weekday, direction, stop_id, valid_period, created_at)
		SELECT s.student_id, w, x, (SELECT t.stop_id FROM bus_stops t WHERE t.name = 'Dorfplatz' ORDER BY t.stop_id OFFSET s.n % 10 LIMIT 1), '[2026-11-17,)', '2026-11-16'
		FROM (SELECT student_id, row_number() OVER (ORDER BY student_id) AS n FROM students WHERE first_name = 'Kind') s, generate_series(1, 5) w, unnest(ARRAY['OUT', 'HOME']) x`)
	d.exec(`ANALYZE`)
	return d, r, d.one(`SELECT student_id::text FROM students WHERE last_name = 'Nr. 7'`)
}

// The week of one child reads that child and the trips she rides.
func BenchmarkSetStudentRides(b *testing.B) {
	d, r, child := bigSchool(b)
	version := d.rider(child).Version
	for i := 0; b.Loop(); i++ {
		res, err := d.svc.SetStudentRides(d.as(andrea), &busv1.SetStudentRidesRequest{IdempotencyKey: key(), StudentId: child, FromDay: day(2026, 11, 17), Version: version, OverrideReason: "x",
			Rides: []*busv1.StudentRide{ride(1+int32(i%5), out, now(r).Stops[i%3])}})
		if err != nil || res.Rider == nil {
			b.Fatal(res, err)
		}
		version = res.Rider.Version
	}
}

// A line that thirty children ride gets other times: the question of the first call.
func BenchmarkSaveBusRoute(b *testing.B) {
	d, r, _ := bigSchool(b)
	r = routes(b, d, karin).Routes[0]
	now(r).Stops[1].OutTime = "07:27"
	for b.Loop() {
		if res, err := d.svc.SaveBusRoute(d.as(karin), &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r}); err != nil || len(res.Affected) == 0 {
			b.Fatal(res, err)
		}
	}
}

func BenchmarkListBusRiders(b *testing.B) {
	d, _, _ := bigSchool(b)
	for b.Loop() {
		if len(d.riders()) < 300 {
			b.Fatal("not everybody is listed")
		}
	}
}

func BenchmarkListBusRoutes(b *testing.B) {
	d, _, _ := bigSchool(b)
	for b.Loop() {
		if len(routes(b, d, karin).Routes) != 10 {
			b.Fatal("not every line is listed")
		}
	}
}
