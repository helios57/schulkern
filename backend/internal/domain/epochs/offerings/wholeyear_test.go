package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func TestOfferingSeries_wholeYear(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	draft := s.offer("Holzwerkstatt I", 4, 4, "", false)
	save := func(anchor string, whole bool, others ...string) (*epochsv1.SaveOfferingSeriesResponse, error) {
		return s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: anchor, LinkedOfferingIds: others, WholeYear: whole})
	}
	// A draft member refuses the mark; a released series takes it, and the flag alone is a change.
	if _, err := save(e2, true, e3, draft); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a draft member: %v", err)
	}
	if _, err := save(draft, true, e2); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a draft anchor: %v", err)
	}
	// Two different maximums refuse the mark; a maximum on one member is taken by the other.
	s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = $1::uuid`, e3)
	s.exec(`UPDATE module_offerings SET max_participants = 6 WHERE offering_id = $1::uuid`, e2)
	if _, err := save(e2, true, e3); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("another maximum: %v", err)
	}
	s.exec(`UPDATE module_offerings SET max_participants = NULL WHERE offering_id = $1::uuid`, e2)
	if _, err := save(e2, false, e3); err != nil {
		t.Fatal(err)
	}
	got, err := save(e2, true, e3)
	if err != nil || !got.Offering.Series.WholeYear {
		t.Fatalf("marking: %v %v", got, err)
	}
	// Everyone in the series has the maximum of the one that had it.
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = ANY($1::uuid[]) AND max_participants = 5`, []string{e2, e3}); n != 2 {
		t.Errorf("the maximum on %d offerings", n)
	}
	// With an enrolment of its own an offering cannot join, and an ordinary series is not marked.
	st := s.students(1)[0]
	e4 := s.offer("Holzwerkstatt I", 4, 4, "", true)
	s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = $1::uuid`, e4)
	s.enrol(st, s.epoch[4], e4, "CONFIRMED")
	if _, err := save(e2, true, e3, e4); code(err) != codes.FailedPrecondition || message(err) != "series_has_enrolments" {
		t.Errorf("joining with an enrolment: %v", err)
	}
	// An offering that was drawn alone cannot join.
	s.exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256) VALUES ($1::uuid, $2::uuid, now(), 0, 0, repeat('0', 64))`, s.epoch[4], e4)
	if _, err := save(e2, true, e3, e4); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a drawn offering: %v", err)
	}
}

func TestOfferingSeries_cancelLeaves(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
	if _, err := s.link(s.lukas, e2, e3, e4); err != nil {
		t.Fatal(err)
	}
	cancel := func(id string) {
		t.Helper()
		if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: id}); err != nil {
			t.Fatal(err)
		}
	}
	// A failure while the member leaves rolls the cancel back.
	for _, plant := range []struct{ table, op, when string }{
		{"module_offerings", "UPDATE", "OLD.series_id IS NOT NULL AND NEW.series_id IS NULL"},
		{"offering_series", "UPDATE", ""},
	} {
		unplant := s.plant(plant.table, plant.op, plant.when)
		if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: e3}); code(err) != codes.Internal {
			t.Errorf("planted %s: %v", plant.table, err)
		}
		unplant()
	}
	if s.series(e3) == "" {
		t.Fatal("a failed cancel left the series")
	}
	// A member that is cancelled leaves; the others keep the shorter series.
	cancel(e3)
	if s.series(e3) != "" || s.series(e2) == "" || s.series(e2) != s.series(e4) {
		t.Fatalf("after the first cancel: %q %q %q", s.series(e2), s.series(e3), s.series(e4))
	}
	// A series left with one offering ends; a failure of that rolls the cancel back.
	unplant := s.plant("offering_series", "DELETE", "")
	if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: e4}); code(err) != codes.Internal {
		t.Errorf("planted delete: %v", err)
	}
	unplant()
	cancel(e4)
	if s.series(e2) != "" || s.count(`SELECT count(*) FROM offering_series`) != 0 {
		t.Error("the series of one did not end")
	}
}

// UJ-14.E27 UJ-14.S30 (Go side): who may change a whole-year series with enrolments: its teacher and the school admin; another teacher, a
// student and a guardian are denied, and nothing changes. The maximum is written on every offering, also by the teacher of one of them.
func TestOfferingSeries_wholeYearWithEnrolmentsRoles(t *testing.T) {
	s := newSeriesSite(t)
	s.withPlaces()
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	st := s.students(1)[0]
	s.enrol(st, s.epoch[2], e2, "CONFIRMED")
	s.enrol(st, s.epoch[3], e3, "CONFIRMED")
	save := func(ctx context.Context, whole bool, others ...string) error {
		_, err := s.svc.SaveOfferingSeries(ctx, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: others, WholeYear: whole})
		return err
	}
	for who, ctx := range map[string]context.Context{"another teacher": s.simon, "student": s.student, "guardian": s.guardian} {
		if err := save(ctx, false, e3); err == nil {
			t.Errorf("%s cleared the mark", who)
		}
		if err := save(ctx, true, e3, e4); err == nil {
			t.Errorf("%s added an epoch", who)
		}
	}
	if s.series(e3) == "" || !s.wholeYear(e2) {
		t.Fatal("a refusal changed the series")
	}
	// Another maximum cannot join, and a series with enrolments takes no epoch that has started.
	other := s.offer("Holzwerkstatt I", 5, 4, "", true)
	s.exec(`UPDATE module_offerings SET max_participants = 9 WHERE offering_id = $1::uuid`, other)
	if err := save(s.lukas, true, e3, other); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("another maximum: %v", err)
	}
	started := s.offer("Holzwerkstatt I", 1, 4, "", true)
	if err := save(s.lukas, true, e3, started); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("an epoch that has started: %v", err)
	}
	// An offering with enrolments of its own cannot join; one without can, also for the teacher of the series.
	if err := save(s.lukas, true, e3, e4); err != nil {
		t.Fatalf("the teacher adds an epoch: %v", err)
	}
	if s.series(e4) == "" {
		t.Fatal("the epoch did not join")
	}
	if err := save(s.lukas, false, e3, e4); err != nil || s.wholeYear(e2) || s.series(e2) == "" {
		t.Fatalf("the teacher clears the mark: %v", err)
	}
}

// withPlaces wires the enrolments of the feature, as the installation does: the series' students are enrolled and told by plans.
func (s *seriesSite) withPlaces() {
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func (s *seriesSite) wholeYear(offering string) bool {
	return s.count(`SELECT count(*) FROM module_offerings o JOIN offering_series s USING (series_id) WHERE o.offering_id = $1::uuid AND s.whole_year`, offering) == 1
}

// UJ-14.E28 (Go side): the maximum of a whole-year series is one for all its offerings: entered on one it is written on all, below the
// confirmed students of the fullest one it needs a reason, and taking it away or changing it keeps the series' draw bookkeeping; a window
// that has closed with requests waiting sends them to the draw of their own epoch when the offering leaves the series.
func TestOfferingSeries_wholeYearMaximum(t *testing.T) {
	s := newSeriesSite(t)
	s.withPlaces()
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	st := s.students(3)
	s.enrol(st[0], s.epoch[2], e2, "CONFIRMED")
	s.enrol(st[1], s.epoch[3], e3, "CONFIRMED")
	s.enrol(st[2], s.epoch[3], e3, "CONFIRMED")
	setMax := func(offering string, max int32, reason string) (*epochsv1.UpdateOfferingResponse, error) {
		got, err := s.svc.GetOffering(s.karin, &epochsv1.GetOfferingRequest{OfferingId: offering})
		if err != nil {
			t.Fatal(err)
		}
		f := got.Offering.Fields
		f.MaxParticipants = max
		return s.svc.UpdateOffering(s.karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Fields: f, OverrideReason: reason})
	}
	// 2 is below the 2 confirmed of Epoch 3 only when the fullest offering counts: 1 is below it.
	held, err := setMax(e2, 1, "")
	if err != nil || len(held.Warnings) != 1 || s.count(`SELECT count(*) FROM module_offerings WHERE max_participants IS NOT NULL`) != 0 {
		t.Fatalf("the capacity warning: %v %v", held, err)
	}
	if _, err := setMax(e2, 1, "Raum"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = ANY($1::uuid[]) AND max_participants = 1`, []string{e2, e3}); n != 2 {
		t.Fatalf("the maximum on %d offerings", n)
	}
	// A window that closed before the maximum was set: the series is settled at once.
	if s.count(`SELECT count(*) FROM offering_series WHERE settled_at IS NOT NULL OR max_set_at IS NULL`) != 0 {
		// Both windows are still ahead on the test clock: the draw is due.
		t.Fatal("the series' draw is not due")
	}
	// Taking the maximum away forgets the draw and its run.
	s.exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256, series_id)
		SELECT $1::uuid, $2::uuid, now(), 0, 0, repeat('0', 64), series_id FROM module_offerings WHERE offering_id = $2::uuid`, s.epoch[2], e2)
	if _, err := setMax(e3, 0, ""); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM draw_runs`) != 0 || s.count(`SELECT count(*) FROM offering_series WHERE max_set_at IS NOT NULL`) != 0 {
		t.Error("the draw of a series without a maximum is kept")
	}
	// Requests that wait for the series' draw go to the draw of their epoch when the offering leaves and its window has closed.
	if _, err := setMax(e2, 3, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE enrolments SET status = 'REQUESTED' WHERE offering_id = $1::uuid`, e3)
	s.exec(`UPDATE epochs SET enrolment_window = tstzrange('2026-09-01T00:00:00Z', '2026-10-01T00:00:00Z') WHERE epoch_id = $1::uuid`, s.epoch[3])
	jobs := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'epochs.draw'`)
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{}, WholeYear: true}); code(err) != codes.InvalidArgument {
		t.Fatalf("a series of one: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.karin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'epochs.draw'`) - jobs; n != 1 {
		t.Errorf("%d draws queued", n)
	}
	if s.count(`SELECT count(*) FROM offering_series`) != 0 || s.count(`SELECT count(*) FROM module_offerings WHERE max_participants = 3`) != 2 {
		t.Error("each offering keeps its maximum when the series is dissolved")
	}
}

// A write that fails in the middle of a change of a whole-year series is INTERNAL, and the whole change is rolled back (UJ-14.E27, E28).
func TestOfferingSeries_wholeYearPlantedFailures(t *testing.T) {
	type op func(s *seriesSite, e2, e3 string) error
	updateMax := func(max int32) op {
		return func(s *seriesSite, e2, _ string) error {
			got, err := s.svc.GetOffering(s.karin, &epochsv1.GetOfferingRequest{OfferingId: e2})
			if err != nil {
				return err
			}
			f := got.Offering.Fields
			f.MaxParticipants = max
			_, err = s.svc.UpdateOffering(s.karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e2, Fields: f})
			return err
		}
	}
	for name, c := range map[string]struct {
		table, op, when string
		run             op
		limited         bool
	}{
		"the maximum of the other offerings": {"module_offerings", "UPDATE", "NEW.max_participants IS DISTINCT FROM OLD.max_participants AND NEW.updated_at IS NOT NULL AND OLD.max_participants IS NOT NULL", updateMax(0), true},
		"the draw bookkeeping":               {"offering_series", "UPDATE", "", updateMax(2), false},
		"the draw run":                       {"draw_runs", "DELETE", "", updateMax(0), true},
		"the announcement":                   {"domain_events", "INSERT", "", updateMax(2), false},
		"the queued draw": {"background_jobs", "INSERT", "", func(s *seriesSite, e2, _ string) error {
			_, err := s.svc.DissolveOfferingSeries(s.karin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2})
			return err
		}, true},
	} {
		s := newSeriesSite(t)
		s.withPlaces()
		e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
		if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
			t.Fatal(err)
		}
		if c.limited {
			if err := updateMax(2)(s, e2, e3); err != nil {
				t.Fatal(err)
			}
			s.exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256, series_id)
				SELECT $1::uuid, $2::uuid, now(), 0, 0, repeat('0', 64), series_id FROM module_offerings WHERE offering_id = $2::uuid`, s.epoch[2], e2)
			// The window of Epoch 3 has closed with a request waiting.
			s.enrol(s.students(1)[0], s.epoch[3], e3, "REQUESTED")
			s.exec(`UPDATE epochs SET enrolment_window = tstzrange('2026-09-01T00:00:00Z', '2026-10-01T00:00:00Z') WHERE epoch_id = $1::uuid`, s.epoch[3])
		}
		unplant := s.plant(c.table, c.op, c.when)
		if err := c.run(s, e2, e3); code(err) != codes.Internal {
			t.Errorf("planted %s: %v", name, err)
		}
		unplant()
	}
}

// UJ-14.E27 (Go side): a member of a whole-year series that is cancelled leaves it; the places of the series that stays move on.
func TestOfferingSeries_wholeYearCancelMoves(t *testing.T) {
	s := newSeriesSite(t)
	s.withPlaces()
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3, e4}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: e3}); err != nil {
		t.Fatal(err)
	}
	if !s.wholeYear(e2) || s.series(e3) != "" || s.series(e4) == "" {
		t.Fatal("the cancelled offering did not leave, or the series did not stay")
	}
	// The series of one ends with the next cancel.
	if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: e4}); err != nil {
		t.Fatal(err)
	}
	if s.series(e2) != "" {
		t.Error("the series of one did not end")
	}
}

// A failure while the students of a whole-year series are enrolled in a joining epoch, or told that the mark was cleared, rolls the whole
// change back (UJ-14.S30, E27).
func TestOfferingSeries_wholeYearPlantedFailuresWithEnrolments(t *testing.T) {
	for name, c := range map[string]struct {
		table, op string
		whole     bool
	}{
		"the enrolment in the joining epoch": {"enrolments", "INSERT", true},
		"the notices of the cleared mark":    {"notifications", "INSERT", false},
	} {
		s := newSeriesSite(t)
		s.withPlaces()
		e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
		if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
			t.Fatal(err)
		}
		st := s.students(1)[0]
		s.enrol(st, s.epoch[2], e2, "CONFIRMED")
		s.enrol(st, s.epoch[3], e3, "CONFIRMED")
		linked := []string{e3}
		if c.whole {
			linked = append(linked, e4)
		}
		unplant := s.plant(c.table, c.op, "")
		_, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: linked, WholeYear: c.whole})
		unplant()
		if code(err) != codes.Internal {
			t.Errorf("planted %s: %v", name, err)
		}
		if !s.wholeYear(e2) || s.series(e4) != "" {
			t.Errorf("%s: the failed change was not rolled back", name)
		}
	}
}

// A failure while the maximum is written on the offerings of a series that is marked whole-year, or while its draw is scheduled, rolls the
// marking back (UJ-14.E28).
func TestOfferingSeries_wholeYearPlantedFailuresAtMarking(t *testing.T) {
	for name, c := range map[string]struct{ table, when string }{
		"the maximum written on the others": {"module_offerings", "NEW.max_participants IS NOT NULL AND OLD.max_participants IS NULL"},
		"the draw of the series":            {"offering_series", "NEW.max_set_at IS NOT NULL"},
	} {
		s := newSeriesSite(t)
		e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
		s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = $1::uuid`, e2)
		unplant := s.plant(c.table, "UPDATE", c.when)
		_, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true})
		unplant()
		if code(err) != codes.Internal || s.series(e2) != "" {
			t.Errorf("planted %s: %v", name, err)
		}
	}
}

// A write that fails while a series is formed, marked or changed rolls the whole change back (UJ-14.S28, S29).
func TestOfferingSeries_plantedFailures(t *testing.T) {
	for name, c := range map[string]struct {
		table, op, when string
		first           bool // the series does not exist yet
		whole           bool
	}{
		"the series row":        {"offering_series", "INSERT", "", true, false},
		"the mark":              {"offering_series", "UPDATE", "", false, true},
		"the link":              {"module_offerings", "UPDATE", "NEW.series_id IS DISTINCT FROM OLD.series_id", true, false},
		"the members that stay": {"module_offerings", "UPDATE", "NEW.series_id IS NOT DISTINCT FROM OLD.series_id AND OLD.series_id IS NOT NULL", false, false},
		"the audit row":         {"admin_audit_log", "INSERT", "", true, false},
		"the announcement":      {"domain_events", "INSERT", "", true, false},
	} {
		s := newSeriesSite(t)
		e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
		linked := []string{e3}
		if !c.first {
			if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}}); err != nil {
				t.Fatal(err)
			}
			if !c.whole {
				linked = append(linked, e4)
			}
		}
		unplant := s.plant(c.table, c.op, c.when)
		_, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: linked, WholeYear: c.whole})
		unplant()
		if code(err) != codes.Internal {
			t.Errorf("planted %s: %v", name, err)
		}
	}
}
