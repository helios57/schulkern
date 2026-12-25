package health_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Every way a tag or the safety flag comes and goes reaches the open kitchen list, without the child in it; what the kitchen does not see does not.
func TestKitchenHears(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mirjam, karin := s.as("Mirjam Keller"), s.as("Karin Tobler")
	hears := func(name string, want string, do func() error) {
		t.Helper()
		before := s.text(`SELECT count(*)::text FROM domain_events WHERE type = $1`, kitchen.EventChanged)
		if err := do(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := s.text(`SELECT coalesce(string_agg(scopes::text || length(payload) || (entity_id::text = $3 OR entity_id::text = $4)::text, ' '), '') FROM
			(SELECT * FROM domain_events WHERE type = $1 ORDER BY event_id OFFSET $2::text::int) x`, kitchen.EventChanged, before, s.leo, s.nora)
		same(t, name, got, want)
	}
	const told = "{kitchen,care}0false"
	var version int64
	save := func(note string, allergies ...*healthv1.Allergy) func() error {
		return func() (err error) {
			version, err = s.save(mirjam, s.leo, version, hint, note, allergies...)
			return err
		}
	}
	hears("a consent alone", "", func() error { return s.give(mirjam, s.leo) })
	hears("a life-threatening allergy", told, save(note, peanuts()))
	hears("another note", "", save("neu", peanuts()))
	hears("the allergy is gone", told, save("neu"))
	hears("and there again", told, save("neu", peanuts()))
	hears("the consent is withdrawn: only the flag stays", told, func() error { return s.revoke(mirjam, s.leo) })
	hears("Karin has talked to the family", told, func() error {
		_, err := s.svc.CloseSafetyFlag(karin, &healthv1.CloseSafetyFlagRequest{IdempotencyKey: key(), Talked: true,
			FlagId: s.text(`SELECT flag_id::text FROM vital_interest_flags WHERE closed_at IS NULL`)})
		return err
	})
	hears("a new consent", "", func() error { return s.give(mirjam, s.leo) })
	version = 0
	s.exec(`DELETE FROM student_health_profiles`)
	hears("the allergy once more", told, save(note, peanuts()))
	withdraw := func(id string) func() error {
		return func() error {
			return pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
				_, err := health.Withdraw(context.Background(), tx, s.clock.Now(), id, "Ivo")
				return err
			})
		}
	}
	hears("withdrawn for the family while the feature is off", told, withdraw(s.leo))
	s.ok(s.give(mirjam, s.nora))
	hears("withdrawn without an allergy", "", withdraw(s.nora))
}
