package override_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func (s *site) tx(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), s.pool, do)
}

// Whoever asked takes her own request back while it waits, and nobody else's; one that somebody else asked for with it stays.
func TestTakeBack(t *testing.T) {
	s := newSite(t)
	andrea, _ := s.user(seed.Andrea)
	lukas, lukasCtx := s.user(seed.Lukas)
	mirjam, _ := s.user(seed.Mirjam)
	s.owners = []string{lukas}
	student := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	id, other := s.create(andrea, student, "", s.clock.Now()), s.create(mirjam, student, "", s.clock.Now())
	take := func(who, id string) (ok bool) {
		t.Helper()
		if err := s.tx(func(tx pgx.Tx) (err error) {
			ok, err = s.reg.TakeBack(context.Background(), tx, s.clock.Now(), id, who)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	s.exec(`DELETE FROM domain_events`)
	if take(lukas, id) || take(mirjam, id) || !take(andrea, id) || take(andrea, id) {
		t.Error("only Andrea takes her request back, once")
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE 'user:' || $1 = ANY(scopes)`, lukas); n != 1 {
		t.Errorf("the owner's list got %d live events", n)
	}
	if list, err := s.svc.ListOverrideRequests(lukasCtx, &corev1.ListOverrideRequestsRequest{}); err != nil || len(list.Requests) != 1 || list.Requests[0].Id != other {
		t.Errorf("the owner reads %v, %v", list, err)
	}
	s.exec(`UPDATE override_requests SET also_requested_by = ARRAY[$2::uuid], also_reasons = '{""}' WHERE request_id = $1::uuid`, other, andrea)
	if take(mirjam, other) || take(andrea, other) {
		t.Error("a request of two was taken away by one")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.tx(func(tx pgx.Tx) error {
		_, err := s.reg.TakeBack(ctx, tx, s.clock.Now(), other, mirjam)
		return err
	}); err == nil {
		t.Error("a call that was given up took it back")
	}
}

// What was decided cannot be read any more, because its record is damaged: the repeated decision is answered all the same.
func TestARepeatedDecision_aboutSomethingUnreadable(t *testing.T) {
	s := newSite(t)
	andrea, _ := s.user(seed.Andrea)
	_, karin := s.user(seed.Karin)
	broken := false
	s.reg.Register(override.Kind{
		Name: kindName, Owner: corev1.OwnerRole_OWNER_ROLE_OFFICE, Requested: "test.requested", Decided: "test.decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return nil, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			if broken {
				return override.Detail{}, errors.New("this is no report")
			}
			return override.Detail{Subject: "Montag"}, nil
		},
		Replay: func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
			return nil
		},
	})
	id := s.create(andrea, s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`), "", s.clock.Now())
	req := &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: id, Approve: true, Reason: "Telefon"}
	if _, err := s.svc.DecideOverrideRequest(karin, req); err != nil {
		t.Fatal(err)
	}
	broken = true
	if again, err := s.svc.DecideOverrideRequest(karin, req); err != nil || again.Request.GetId() != id {
		t.Errorf("the decision again: %v, %v", again, err)
	}
}

// A repeated decision answers from the request, whose reason and facts stand in no stored answer.
func TestDecide_repeated(t *testing.T) {
	s := newSite(t)
	andrea, _ := s.user(seed.Andrea)
	_, karin := s.user(seed.Karin)
	s.reg.Register(override.Kind{
		Name: kindName, Owner: corev1.OwnerRole_OWNER_ROLE_OFFICE, Requested: "test.requested", Decided: "test.decided",
		Owners: func(context.Context, override.Querier, time.Time, override.Request) ([]string, error) {
			return nil, nil
		},
		Describe: func(context.Context, override.Querier, time.Time, override.Request) (override.Detail, error) {
			return override.Detail{Subject: "Chor", Facts: []string{"Zahnweh"}}, nil
		},
		Replay: func(context.Context, pgx.Tx, time.Time, session.Principal, override.Request, string, []string) error {
			return nil
		},
	})
	id := s.create(andrea, s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`), "", s.clock.Now())
	req := &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: id, Approve: true, Reason: "Zahnweh bestätigt"}
	first, err := s.svc.DecideOverrideRequest(karin, req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.svc.DecideOverrideRequest(karin, req); err != nil || !proto.Equal(first, again) {
		t.Errorf("the same decision again: %v, %v, want %v", again, err, first)
	}
	var stored []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT response FROM processed_commands WHERE method = 'DecideOverrideRequest'`).Scan(&stored); err != nil || bytes.Contains(stored, []byte("Zahnweh")) {
		t.Errorf("the stored answer holds the reason: %q, %v", stored, err)
	}
	// The request goes with its student one day; the repeated call then has only its ID.
	s.exec(`DELETE FROM override_requests`)
	if again, err := s.svc.DecideOverrideRequest(karin, req); err != nil || again.Request.GetId() != id || again.Request.GetDecisionReason() != "" {
		t.Errorf("after the request is gone: %v, %v", again, err)
	}
}
