package testfx

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// As is the context of a call by the person of the fixtures with the address.
func As(t testing.TB, pool *pgxpool.Pool, address string) context.Context {
	t.Helper()
	var id string
	var roles int32
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text, roles FROM users WHERE email = $1`, address).Scan(&id, &roles); err != nil {
		t.Fatalf("%s: %v", address, err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}
