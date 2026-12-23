package events_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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
		WITH a AS (INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id),
		     b AS (INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id),
		     g AS (INSERT INTO time_grids (name, site_id) SELECT 'Spielhausen', site_id FROM b RETURNING time_grid_id),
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

// UJ-17.S76, REQ-CUST-GOV-028, REALTIME §2: a level set by hand gives the stream of the student and of her guardians the
// grid scope of that level; its reset brings the grid of her grade back.
func TestScopesOf_followTheLevelByHand(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	svc := events.NewService(pool, events.NewHub()).WithClock(clocktest.NewFakeClock(testfx.FixtureStart()))
	var nora, mirjam session.Principal
	for p, email := range map[*session.Principal]string{&nora: seed.Nora.Email, &mirjam: seed.Mirjam.Email} {
		if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE lower(email::text) = lower($1)`, email).Scan(&p.UserID, &p.Roles); err != nil {
			t.Fatal(err)
		}
		p.SessionID = "s"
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
	var def, year, grid, level string
	if err := pool.QueryRow(ctx, `
		WITH l AS (SELECT level_id FROM school_levels WHERE name = 'Kindergarten'),
		     g AS (INSERT INTO time_grids (name, level_id) SELECT 'Kindergarten', level_id FROM l RETURNING time_grid_id)
		SELECT default_time_grid_id()::text, (SELECT academic_year_id::text FROM academic_years ORDER BY lower(period) LIMIT 1),
		       (SELECT time_grid_id::text FROM g), (SELECT level_id::text FROM l)`).Scan(&def, &year, &grid, &level); err != nil {
		t.Fatal(err)
	}
	if got := gridScopes(nora); !slices.Equal(got, []string{events.GridScope(def, year)}) {
		t.Fatalf("before: %v", got)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT st.student_id, $2::uuid, $3::uuid, now() FROM students st WHERE st.user_id = $1::uuid`, nora.UserID, year, level); err != nil {
		t.Fatal(err)
	}
	for who, p := range map[string]session.Principal{"student": nora, "guardian": mirjam} {
		// A guardian of several children holds the grids of all of them: the new one is among them.
		if got := gridScopes(p); !slices.Contains(got, events.GridScope(grid, year)) || (who == "student" && slices.Contains(got, events.GridScope(def, year))) {
			t.Fatalf("%s after the level by hand: %v", who, got)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM student_levels`); err != nil {
		t.Fatal(err)
	}
	if got := gridScopes(nora); !slices.Equal(got, []string{events.GridScope(def, year)}) {
		t.Fatalf("after the reset: %v", got)
	}
}

// REALTIME §2 (slice 2D.13): a feature adds the grids it unlocks through a grid source; a duplicate of a scope the stream
// has already counts once, and a source that fails leaves the others' grids in place.
func TestScopesOf_gridSourcesOfFeatures(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	svc := events.NewService(pool, events.NewHub()).WithClock(clocktest.NewFakeClock(testfx.FixtureStart()))
	var nora session.Principal
	if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE lower(email::text) = lower($1)`, seed.Nora.Email).Scan(&nora.UserID, &nora.Roles); err != nil {
		t.Fatal(err)
	}
	nora.SessionID = "s"
	var def, year string
	if err := pool.QueryRow(ctx, `SELECT default_time_grid_id()::text, (SELECT academic_year_id::text FROM academic_years ORDER BY lower(period) LIMIT 1)`).Scan(&def, &year); err != nil {
		t.Fatal(err)
	}
	svc.AddGridSource(func(context.Context, *pgxpool.Pool, string, string) ([]events.GridYear, error) {
		return nil, errors.New("the feature cannot tell")
	})
	svc.AddGridSource(func(_ context.Context, _ *pgxpool.Pool, user, today string) ([]events.GridYear, error) {
		if user != nora.UserID || today == "" {
			t.Errorf("the source is asked for the user and the day: %q %q", user, today)
		}
		return []events.GridYear{{GridID: "unlocked", YearID: year}, {GridID: def, YearID: year}}, nil
	})
	var got []string
	for _, s := range svc.ScopesOf(ctx, nora) {
		if strings.HasPrefix(s, "grid:") {
			got = append(got, s)
		}
	}
	if want := []string{events.GridScope(def, year), events.GridScope("unlocked", year)}; !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

// UJ-14.S26, REQ-CUST-ACAD-038, REALTIME §3: a class that moves to a site with a grid of its own revises the streams of
// its students and guardians (AuthzFactsChanged): the streams that held the old grid scope end, a teacher's stream, not named,
// is untouched, and a fresh subscription of the student and of the guardian gets the new grid's events and not the old one's.
func TestFactsChanged_aClassChangeFollowsOnAllStreams(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	hub := events.NewHub()
	svc := events.NewService(pool, hub).WithClock(clocktest.NewFakeClock(testfx.FixtureStart()))
	open := func(email string) (session.Principal, *events.Subscriber) {
		var p session.Principal
		if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE lower(email::text) = lower($1)`, email).Scan(&p.UserID, &p.Roles); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `
			INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
			VALUES ($1::uuid, gen_random_uuid()::text::bytea, '2099-01-01', gen_random_uuid()::text::bytea, '2099-01-01', 1, 'MAGIC_LINK', $2, $2)
			RETURNING session_id::text`, p.UserID, testfx.FixtureStart()).Scan(&p.SessionID); err != nil {
			t.Fatal(err)
		}
		sub, _ := hub.SubscribeAs(events.Owner{UserID: p.UserID, SessionID: p.SessionID}, svc.ScopesOf(ctx, p))
		return p, sub
	}
	nora, noraSub := open(seed.Nora.Email)
	mirjam, mirjamSub := open(seed.Mirjam.Email)
	_, lukasSub := open(seed.Lukas.Email)

	var def, year, grid string
	if err := pool.QueryRow(ctx, `
		WITH b AS (INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id),
		     g AS (INSERT INTO time_grids (name, site_id) SELECT 'Spielhausen', site_id FROM b RETURNING time_grid_id),
		     c AS (UPDATE classes SET site_id = (SELECT site_id FROM b) WHERE class_id IN
		           (SELECT se.class_id FROM student_enrollments se JOIN students st ON st.student_id = se.student_id WHERE st.user_id = $1::uuid) RETURNING 1)
		SELECT default_time_grid_id()::text, (SELECT academic_year_id::text FROM academic_years ORDER BY lower(period) LIMIT 1), time_grid_id::text FROM g`,
		nora.UserID).Scan(&def, &year, &grid); err != nil {
		t.Fatal(err)
	}
	svc.FactsChanged(ctx, []string{nora.UserID, mirjam.UserID})
	if !hub.Revoked(noraSub) {
		t.Fatal("the stream of the student that held the old grid scope is still open")
	}
	if hub.Revoked(lukasSub) {
		t.Fatal("a teacher's stream, not named, was revised")
	}
	// Both of Mirjam's children are in classes of that site's move or have no other grid: she holds only the new grid, so her old
	// stream, which held the old one, ended too.
	if got := svc.ScopesOf(ctx, mirjam); slices.Contains(got, events.GridScope(def, year)) || !slices.Contains(got, events.GridScope(grid, year)) {
		t.Fatalf("the seed changed: the guardian must hold only the new grid: %v", got)
	}
	if !hub.Revoked(mirjamSub) {
		t.Fatal("the guardian's stream that held the old grid is still open")
	}
	// A fresh subscription of the student has the new grid and not the old one.
	fresh, _ := hub.SubscribeAs(events.Owner{UserID: nora.UserID, SessionID: nora.SessionID}, svc.ScopesOf(ctx, nora))
	hub.Publish([]events.Event{
		{Seq: 1, Scopes: []string{events.GridScope(def, year)}, EntityID: "old"},
		{Seq: 2, Scopes: []string{events.GridScope(grid, year)}, EntityID: "new"},
	})
	// A failure ends the wait with the deadline instead of hanging.
	wait, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	recv := func(sub *events.Subscriber) string {
		select {
		case b := <-sub.Events():
			return b[0].EntityID
		case <-wait.Done():
			t.Fatal("no event reached the stream")
			return ""
		}
	}
	if got := recv(fresh); got != "new" {
		t.Fatalf("the student's fresh stream got %q first", got)
	}
	select {
	case b := <-fresh.Events():
		t.Fatalf("the student's stream got a second event %q", b[0].EntityID)
	default:
	}
	freshGuardian, _ := hub.SubscribeAs(events.Owner{UserID: mirjam.UserID, SessionID: mirjam.SessionID}, svc.ScopesOf(ctx, mirjam))
	hub.Publish([]events.Event{
		{Seq: 3, Scopes: []string{events.GridScope(def, year)}, EntityID: "old2"},
		{Seq: 4, Scopes: []string{events.GridScope(grid, year)}, EntityID: "new2"},
	})
	if got := recv(freshGuardian); got != "new2" {
		t.Fatalf("the guardian's fresh stream got %q first", got)
	}
}

// A revision of the streams reads the roles of now (roles_at): the stream of a school admin whose last day was yesterday loses the office's scope, before the
// job of the day has run.
func TestFactsChanged_aRoleThatEnded(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	hub := events.NewHub()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	svc := events.NewService(pool, hub).WithClock(clk)
	var p session.Principal
	if err := pool.QueryRow(ctx, `
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
		SELECT user_id, '\x01', '2099-01-01', '\x02', '2099-01-01', 1, 'MAGIC_LINK', $2, $2 FROM users WHERE email = $1
		RETURNING session_id::text, user_id::text, (SELECT roles FROM users WHERE email = $1)`, seed.Karin.Email, clk.Now()).Scan(&p.SessionID, &p.UserID, &p.Roles); err != nil {
		t.Fatal(err)
	}
	sub, _ := hub.SubscribeAs(events.Owner{UserID: p.UserID, SessionID: p.SessionID}, svc.ScopesOf(ctx, p))
	if _, err := pool.Exec(ctx, `INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, 256, '2027-01-11', $2)`, p.UserID, clk.Now()); err != nil {
		t.Fatal(err)
	}
	if svc.FactsChanged(ctx, []string{p.UserID}); hub.Revoked(sub) {
		t.Fatal("revoked on the last day")
	}
	clk.Set(testfx.FixtureStart().AddDate(0, 0, 1))
	if svc.FactsChanged(ctx, []string{p.UserID}); !hub.Revoked(sub) {
		t.Fatal("the stream keeps the office's scope")
	}
}
