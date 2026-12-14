package outbox_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/outbox"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// An event without scopes, type or entity is refused before it is written; one the database refuses
// (an entity that is no UUID) fails with the event's type named; a good one is stored with its
// scopes, and an empty payload as empty bytes.
func TestAppend(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	at := testfx.FixtureStart()
	ok := outbox.New{Scopes: []string{outbox.UserScope("u"), outbox.SessionScope("s"), outbox.ScopeSchool, outbox.ScopeOffice},
		Type: "test.Thing", EntityID: "00000000-0000-4000-8000-000000000001", RowVersion: 1}
	for name, e := range map[string]outbox.New{
		"no scopes": {Type: ok.Type, EntityID: ok.EntityID},
		"no type":   {Scopes: ok.Scopes, EntityID: ok.EntityID},
		"no entity": {Scopes: ok.Scopes, Type: ok.Type},
	} {
		if err := outbox.Append(ctx, pool, at, e); err == nil || !strings.Contains(err.Error(), "needs scopes, a type and an entity") {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := ok
	bad.EntityID = "kein-uuid"
	if err := outbox.Append(ctx, pool, at, bad); err == nil || !strings.Contains(err.Error(), "appending test.Thing") {
		t.Fatalf("an entity that is no UUID: %v", err)
	}
	if err := outbox.Append(ctx, pool, at, ok); err != nil {
		t.Fatal(err)
	}
	var scopes []string
	var empty bool
	if err := pool.QueryRow(ctx, `SELECT scopes, payload = '' FROM domain_events`).Scan(&scopes, &empty); err != nil {
		t.Fatal(err)
	}
	if strings.Join(scopes, " ") != "user:u session:s school office" || !empty {
		t.Fatalf("stored scopes %v, empty payload %v", scopes, empty)
	}
}

// The scope of a time grid in a school year (slice 2D.10; REALTIME §2) names both.
func TestGridScope(t *testing.T) {
	if got := outbox.GridScope("g", "y"); got != "grid:g:y" {
		t.Fatalf("the grid scope: %q", got)
	}
}
