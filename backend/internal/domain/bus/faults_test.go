package bus_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A database that goes away in the middle of a call leaves nothing half stored.
func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	d := newDepot(t)
	pool, cut := testfx.Faulty(t, d.pool)
	svc := bus.NewService(command.Runner{Feature: bus.Name, Pool: pool, Clock: d.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	state := `SELECT concat_ws('|', (SELECT count(*) FROM bus_routes), (SELECT string_agg(name || row_version, ',' ORDER BY name) FROM bus_routes), (SELECT count(*) FROM bus_stops), (SELECT string_agg(direction || valid_period::text, ',' ORDER BY direction, valid_period) FROM bus_timetables),
		(SELECT string_agg(weekday || valid_period::text, ',' ORDER BY weekday, valid_period) FROM bus_subscriptions), (SELECT count(*) FROM notifications), (SELECT count(*) FROM admin_audit_log))`
	admin, office := d.as(karin), d.as(andrea)
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, d.pool, what, state, do) }

	line := d.north()
	every("SaveBusRoute, a new one", func() error {
		_, err := svc.SaveBusRoute(admin, &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: line})
		return err
	})
	r := routes(t, d, karin).Routes[0]
	mael, leo := d.student("Mael", "Wyss"), d.student("Leo", "Keller")
	d.mustSet(leo, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	d.exec(`UPDATE bus_routes SET seats = 1`)
	set := &busv1.SetStudentRidesRequest{StudentId: mael, FromDay: day(2026, 11, 17), OverrideReason: "x", Rides: []*busv1.StudentRide{ride(2, out, now(r).Stops[0])}}
	set.IdempotencyKey = key()
	full, err := d.svc.SetStudentRides(office, set)
	if err != nil || len(full.OverSeats) != 1 {
		t.Fatalf("%v, %v", full, err)
	}
	set.OverKey = full.OverKey
	every("SetStudentRides", func() error {
		set.IdempotencyKey = key()
		_, err := svc.SetStudentRides(office, set)
		return err
	})
	every("ListBusRiders", func() error { _, err := svc.ListBusRiders(office, &busv1.ListBusRidersRequest{}); return err })
	every("ListBusRoutes", func() error { _, err := svc.ListBusRoutes(admin, &busv1.ListBusRoutesRequest{}); return err })
	now(r).Stops, r.DriverUserId = now(r).Stops[1:], ""
	ask, err := svc.SaveBusRoute(admin, &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r})
	if err != nil || len(ask.Affected) != 2 {
		t.Fatalf("%v, %v", ask, err)
	}
	every("SaveBusRoute, one in use", func() error {
		_, err := svc.SaveBusRoute(admin, &busv1.SaveBusRouteRequest{IdempotencyKey: key(), Route: r, AffectedKey: ask.AffectedKey})
		return err
	})
	every("RemoveBusRoute", func() error {
		_, err := svc.RemoveBusRoute(admin, &busv1.RemoveBusRouteRequest{IdempotencyKey: key(), RouteId: r.Id, Version: r.Version + 1})
		return err
	})
}
