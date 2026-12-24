// Package namedfx lets the tests of a feature call it as somebody a pickup restriction names (people.Keeper, REQ-CUST-SAFE-012). The release
// binary does not link it.
package namedfx

import (
	"context"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// Named records a restriction for the person of ctx and the child, valid from today. It returns the database as the installation opens it, with
// the keeper in front, and the guard every call passes: the context the method runs in.
func Named(t *testing.T, ctx context.Context, db *pgxpool.Pool, clk clock.Clock, student string) (*pgxpool.Pool, func(ctx context.Context, method string, req any) context.Context) {
	t.Helper()
	p, _ := session.PrincipalFrom(ctx)
	today := clk.Now().In(clock.Zurich).Format("2006-01-02")
	if _, err := db.Exec(ctx, `WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $4, $4) RETURNING guardian_id)
		INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $2::uuid, guardian_id, 'Entscheid', daterange($3::date, NULL), $4 FROM g`, p.UserID, student, today, clk.Now()); err != nil {
		t.Fatal(err)
	}
	keeper := people.NewKeeper(clk, slog.New(slog.DiscardHandler), &people.Hooks{})
	cfg := db.Config()
	cfg.PrepareConn = keeper.PrepareConn
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	guard := keeper.Guard(pool)
	return pool, func(ctx context.Context, method string, req any) context.Context {
		t.Helper()
		out, err := guard(ctx, method, req)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return out
	}
}
