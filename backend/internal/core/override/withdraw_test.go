package override_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// Withdraw takes back a request (slice 8A.1): while others asked for the same, theirs stays open.
func TestWithdraw(t *testing.T) {
	s := newSite(t)
	lukas, _ := s.user(seed.Lukas)
	andrea, _ := s.user(seed.Andrea)
	karin, _ := s.user(seed.Karin)
	s.owners = []string{lukas}
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	target := uuid.New().String()
	id := s.create(andrea, student, target, s.clock.Now())
	s.exec(`UPDATE override_requests SET also_requested_by = ARRAY[$2::uuid] WHERE request_id = $1::uuid`, id, karin)
	withdraw := func(kind, person string) (ok bool, err error) {
		err = pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			ok, err = s.reg.Withdraw(context.Background(), tx, s.clock.Now(), kind, student, target, person)
			return err
		})
		return ok, err
	}
	if ok, err := withdraw(kindName, lukas); ok || err != nil {
		t.Errorf("someone who did not ask: %v %v", ok, err)
	}
	if _, err := withdraw("test.unknown", andrea); err == nil {
		t.Error("an unknown kind")
	}
	events := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, override.EventType)
	if ok, err := withdraw(kindName, andrea); !ok || err != nil {
		t.Fatalf("the requester: %v %v", ok, err)
	}
	if by := s.id(`SELECT requested_by::text || cardinality(also_requested_by) FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING'`, id); by != karin+"0" {
		t.Errorf("the request belongs to %s", by)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, override.EventType); n != events+1 {
		t.Error("the open lists do not follow")
	}
	if ok, err := withdraw(kindName, karin); !ok || err != nil {
		t.Fatalf("the last one: %v %v", ok, err)
	}
	if n := s.count(`SELECT count(*) FROM override_requests`); n != 0 {
		t.Errorf("%d requests are left", n)
	}
	s.reg.Register(override.Kind{Name: "test.broken", Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
		return nil, errors.New("down")
	}})
	s.exec(`INSERT INTO override_requests (kind, payload, student_id, target_id, requested_by, requested_at) VALUES ('test.broken', 'x', $1::uuid, $2::uuid, $3::uuid, $4)`, student, target, andrea, s.clock.Now())
	if _, err := withdraw("test.broken", andrea); err == nil {
		t.Error("the owners cannot be read")
	}
}
