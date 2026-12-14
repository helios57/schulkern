package events_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-15.S38, REQ-CUST-ACAD-038, REALTIME §2: the stream of a student and of her guardians has the scope
// grid:<grid>:<school year> of her grid, and follows when her class moves to a site with a grid of its own; a
// teacher's stream has none, and nobody gets one without a clock.
func TestScopesOf_theGridOfTheFamily(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	svc := events.NewService(pool, events.NewHub()).WithClock(clocktest.NewFakeClock(testfx.FixtureStart()))
	userOf := func(email string) session.Principal {
		var p session.Principal
		if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE lower(email::text) = lower($1)`, email).Scan(&p.UserID, &p.Roles); err != nil {
			t.Fatal(err)
		}
		p.SessionID = "s"
		return p
	}
	gridScopes := func(p session.Principal) []string {
		var out []string
		for _, s := range svc.ScopesOf(ctx, p) {
			if strings.HasPrefix(s, "grid:") {
				out = append(out, s)
			}
		}
		return out
	}
	var def, year string
	if err := pool.QueryRow(ctx, `SELECT default_time_grid_id()::text, (SELECT academic_year_id::text FROM academic_years ORDER BY lower(period) LIMIT 1)`).Scan(&def, &year); err != nil {
		t.Fatal(err)
	}
	nora, mirjam, lukas := userOf(seed.Nora.Email), userOf(seed.Mirjam.Email), userOf(seed.Lukas.Email)
	if got := gridScopes(nora); !slices.Equal(got, []string{events.GridScope(def, year)}) {
		t.Fatalf("the student's grid: %v", got)
	}
	if got := gridScopes(mirjam); !slices.Contains(got, events.GridScope(def, year)) {
		t.Fatalf("the guardian's grid: %v", got)
	}
	if got := gridScopes(lukas); len(got) != 0 {
		t.Fatalf("a teacher has none: %v", got)
	}
	if got := events.NewService(pool, events.NewHub()).ScopesOf(ctx, nora); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "grid:") }) {
		t.Fatalf("without a clock: %v", got)
	}

	// Her class moves to a site that has a grid: her stream follows it (the facts changed, Revise reads again).
	var grid string
	if err := pool.QueryRow(ctx, `
		WITH a AS (INSERT INTO sites (name) VALUES ('Hauptgebäude') RETURNING site_id),
		     b AS (INSERT INTO sites (name) VALUES ('Pavillon') RETURNING site_id),
		     g AS (INSERT INTO time_grids (name, site_id) SELECT 'Pavillon', site_id FROM b RETURNING time_grid_id),
		     c AS (UPDATE classes SET site_id = (SELECT site_id FROM b) WHERE class_id IN
		           (SELECT se.class_id FROM student_enrollments se JOIN students st ON st.student_id = se.student_id WHERE st.user_id = $1::uuid) RETURNING 1)
		SELECT time_grid_id::text FROM g`, nora.UserID).Scan(&grid); err != nil {
		t.Fatal(err)
	}
	if got := gridScopes(nora); !slices.Equal(got, []string{events.GridScope(grid, year)}) {
		t.Fatalf("after the move: %v, want grid %s", got, grid)
	}
}

// REALTIME §2: only a guardian with custody or academic view, and not info-only, holds the grid scope.
func TestScopesOf_gridOnlyForGuardiansWithRights(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	svc := events.NewService(pool, events.NewHub()).WithClock(clocktest.NewFakeClock(testfx.FixtureStart()))
	var p session.Principal
	if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE lower(email::text) = lower($1)`, seed.Mirjam.Email).Scan(&p.UserID, &p.Roles); err != nil {
		t.Fatal(err)
	}
	p.SessionID = "s"
	has := func() bool {
		return slices.ContainsFunc(svc.ScopesOf(ctx, p), func(s string) bool { return strings.HasPrefix(s, "grid:") })
	}
	if !has() {
		t.Fatal("a guardian with rights has the grid scope")
	}
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET custody = false, academic_view = false, info_only = true
		WHERE guardian_id IN (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, p.UserID); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("an info-only guardian without custody and academic view has none")
	}
}
