package offerings_test

import (
	"testing"

	"google.golang.org/grpc/codes"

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
	s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = $1::uuid`, e3)
	if _, err := save(e2, true, e3); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a member with a maximum: %v", err)
	}
	s.exec(`UPDATE module_offerings SET max_participants = NULL WHERE offering_id = $1::uuid`, e3)
	if _, err := save(e2, false, e3); err != nil {
		t.Fatal(err)
	}
	got, err := save(e2, true, e3)
	if err != nil || !got.Offering.Series.WholeYear {
		t.Fatalf("marking: %v %v", got, err)
	}
	// With an enrolment the mark, its removal and a change of the members are held.
	st := s.students(1)[0]
	s.enrol(st, s.epoch[2], e2, "CONFIRMED")
	if _, err := save(e2, false, e3); code(err) != codes.FailedPrecondition || message(err) != "series_has_enrolments" {
		t.Errorf("clearing with an enrolment: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); code(err) != codes.FailedPrecondition || message(err) != "series_has_enrolments" {
		t.Errorf("dissolving with an enrolment: %v", err)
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
