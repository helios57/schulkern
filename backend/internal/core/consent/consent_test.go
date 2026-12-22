package consent_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A consent is a fact with a person and an instant at both ends; one stands at a time, and it can be given anew (REQ-CUST-GOV-004).
func TestConsent(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx, now := context.Background(), testfx.FixtureStart()
	var mael, reto, sandra string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Mael'), (SELECT user_id::text FROM users WHERE first_name = 'Reto'),
		(SELECT user_id::text FROM users WHERE first_name = 'Sandra')`).Scan(&mael, &reto, &sandra); err != nil {
		t.Fatal(err)
	}
	read := func() consent.State {
		t.Helper()
		s, err := consent.Read(ctx, pool, mael, consent.Health)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := read(); s.Stands() || !s.GivenAt.IsZero() {
		t.Errorf("before the first consent: %+v", s)
	}
	if err := consent.Revoke(ctx, pool, now, mael, consent.Health, sandra); !errors.Is(err, consent.ErrNotGiven) {
		t.Errorf("revoking nothing: %v", err)
	}
	if err := consent.Give(ctx, pool, now, mael, consent.Health, sandra); err != nil {
		t.Fatal(err)
	}
	if err := consent.Give(ctx, pool, now, mael, consent.Health, reto); !errors.Is(err, consent.ErrGiven) {
		t.Errorf("given twice: %v", err)
	}
	if s := read(); !s.Stands() || s.GivenBy != "Sandra Wyss" || !s.GivenAt.Equal(now) {
		t.Errorf("given: %+v", s)
	}
	if err := consent.Revoke(ctx, pool, now.Add(time.Hour), mael, consent.Health, reto); err != nil {
		t.Fatal(err)
	}
	if s := read(); s.Stands() || s.RevokedBy != "Reto Wyss" || !s.RevokedAt.Equal(now.Add(time.Hour)) {
		t.Errorf("revoked by the other: %+v", s)
	}
	if err := consent.Give(ctx, pool, now.Add(2*time.Hour), mael, consent.Health, reto); err != nil {
		t.Fatal(err)
	}
	if s := read(); !s.Stands() || s.GivenBy != "Reto Wyss" {
		t.Errorf("given anew: %+v", s)
	}
	pool.Close()
	if _, err := consent.Read(ctx, pool, mael, consent.Health); err == nil {
		t.Error("Read hides a database error")
	}
	if err := consent.Give(ctx, pool, now, mael, consent.Health, reto); err == nil || errors.Is(err, consent.ErrGiven) {
		t.Errorf("Give hides a database error: %v", err)
	}
	if err := consent.Revoke(ctx, pool, now, mael, consent.Health, reto); err == nil || errors.Is(err, consent.ErrNotGiven) {
		t.Errorf("Revoke hides a database error: %v", err)
	}
}
