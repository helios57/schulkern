package plans_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// A write that fails in the middle of the draw, the promotion, the joining epoch and the loosening of a whole-year series ends the
// whole change with an error and leaves everything as it was (UJ-15.S43, UJ-14.S30, E27, E28).
func TestSeriesPlaces_plantedFailures(t *testing.T) {
	t.Parallel()
	type stage struct {
		name   string
		prep   func(w *placesWorld)
		run    func(w *placesWorld) error
		plants [][3]string
	}
	drawErr := func(w *placesWorld) error {
		epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
		e, err := catalog.Get(context.Background(), w.pool, epoch)
		if err != nil {
			return err
		}
		_, closes := e.Window()
		w.clock.Set(closes)
		return w.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(w.t, w.site, epoch, closes)})
	}
	three := func(w *placesWorld) {
		if err := w.setMax(w.offs[1], 2); err != nil {
			w.t.Fatal(err)
		}
		for _, u := range w.users[:3] {
			if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
				w.t.Fatal(err)
			}
		}
	}
	fits := func(w *placesWorld) {
		if err := w.setMax(w.offs[1], 5); err != nil {
			w.t.Fatal(err)
		}
		for _, u := range w.users[:2] {
			if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
				w.t.Fatal(err)
			}
		}
	}
	drawn := func(w *placesWorld) {
		three(w)
		w.drawAt(2)
		// A fourth enrolment waits behind the waitlist, and a place is free for the first one after a raise.
		if _, err := w.enrol(w.as(w.users[3]), w.offs[0], ""); err != nil {
			w.t.Fatal(err)
		}
	}
	// A fourth student's Epoch 2 waits for a decision, and the places are free for her.
	pending := func(w *placesWorld) {
		drawn(w)
		if err := w.setMax(w.offs[2], 4); err != nil {
			w.t.Fatal(err)
		}
	}
	decide := func(accept bool) func(w *placesWorld) error {
		return func(w *placesWorld) error {
			enrolment := w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) JOIN students s ON s.student_id = p.student_id
				WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, w.users[3], w.offs[0])
			_, err := w.svc.DecideEnrolment(w.as(w.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)),
				&epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: enrolment, Accept: accept, Comment: "Nein"})
			return err
		}
	}
	whole := func(w *placesWorld) {
		if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
			w.t.Fatal(err)
		}
		if _, err := w.enrol(w.as(w.users[0]), w.offs[0], ""); err != nil {
			w.t.Fatal(err)
		}
	}
	const offering, plan = "NEW.type = 'schulkern.epochs.v1.OfferingChanged'", "NEW.type = '" + plans.PlanEventType + "'"
	for _, st := range []stage{
		{"the draw", three, drawErr, [][3]string{{"draw_runs", "INSERT", ""}, {"enrolments", "UPDATE", ""}, {"notifications", "INSERT", ""}, {"offering_series", "UPDATE", ""},
			{"domain_events", "INSERT", ""}, {"admin_audit_log", "INSERT", ""}, {"notifications", "INSERT", "NEW.kind = 'epochs.draw_unplaced'"},
			{"notifications", "INSERT", "NEW.kind = 'epochs.draw_result'"}, {"domain_events", "INSERT", offering},
			{"notifications", "INSERT", "NEW.kind = 'epochs.draw_result' AND encode(NEW.payload, 'escape') LIKE '%waitlisted%'"}}},
		{"the draw of requests that fit", fits, drawErr, [][3]string{{"notifications", "INSERT", "NEW.kind = 'epochs.enrolment_accepted'"}, {"domain_events", "INSERT", offering}}},
		{"the promotion", drawn, func(w *placesWorld) error { return w.setMax(w.offs[2], 3) }, [][3]string{{"enrolments", "UPDATE", ""}, {"notifications", "INSERT", ""},
			{"domain_events", "INSERT", ""}, {"domain_events", "INSERT", offering}}},
		{"the removal that frees every place of a student", drawn, func(w *placesWorld) error {
			order := plans.Lottery(w.epochSeed(2), w.offs[0], w.students[:3])
			_, err := w.svc.RemoveFromSeries(w.as(w.coachOf(order[0])), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: order[0],
				OfferingId: w.offs[0], FromEpochNumber: 2, Reason: "Umzug"})
			return err
		}, [][3]string{{"domain_events", "INSERT", offering}, {"notifications", "INSERT", "NEW.kind = 'epochs.promoted'"}, {"enrolments", "UPDATE", "NEW.status = 'CONFIRMED'"}}},
		{"the acceptance in the series", pending, decide(true), [][3]string{{"enrolments", "UPDATE", ""}, {"notifications", "INSERT", ""}, {"domain_events", "INSERT", offering}}},
		{"the rejection in the series", pending, decide(false), [][3]string{{"enrolments", "UPDATE", ""}, {"notifications", "INSERT", ""}, {"admin_audit_log", "INSERT", ""}}},
		{"the joining epoch", whole, func(w *placesWorld) error { return w.save(true, w.offs[0], w.offs[1], w.offs[2], w.offs[3]) },
			[][3]string{{"enrolments", "INSERT", ""}, {"admin_audit_log", "INSERT", ""}, {"notifications", "INSERT", ""}, {"domain_events", "INSERT", ""},
				{"epoch_plans", "INSERT", ""}, {"domain_events", "INSERT", plan}}},
		{"the cleared mark", whole, func(w *placesWorld) error { return w.save(false, w.offs[0], w.offs[1], w.offs[2]) }, [][3]string{{"notifications", "INSERT", ""},
			{"notifications", "INSERT", "NEW.kind = 'epochs.series_loosened_staff'"}}},
		{"the removal of one epoch", whole, func(w *placesWorld) error {
			_, err := w.svc.RemoveFromSeries(w.as(w.coachOf(w.students[0])), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.students[0],
				OfferingId: w.offs[0], FromEpochNumber: 3, OnlyThisEpoch: true, Reason: "Lager"})
			return err
		}, [][3]string{{"notifications", "INSERT", ""}, {"enrolments", "UPDATE", ""}}},
	} {
		for _, p := range st.plants {
			w := newPlacesWorld(t)
			st.prep(w)
			unplant := w.plantWhen(p[0], p[1], p[2])
			err := st.run(w)
			unplant()
			if err == nil {
				t.Errorf("%s with a failing %s %s: no error", st.name, p[1], p[0])
			}
		}
	}
}

// plantWhen is plant for the rows that match the condition ("" for every row).
func (s *site) plantWhen(table, op, when string) func() {
	s.t.Helper()
	if when == "" {
		return s.plant(table, op)
	}
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW WHEN (`+when+`) EXECUTE FUNCTION planted_failure()`); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		if _, err := s.pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			s.t.Fatal(err)
		}
	}
}
