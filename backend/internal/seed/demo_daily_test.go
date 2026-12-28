package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-QA-012: the pages of the absences, the bus, the care, the messages and the pickup restriction have examples on the demo, on a school day, on a
// Sunday, in the Christmas holidays and in the summer, and nobody is told of them.
func TestWriteDemoDaily(t *testing.T) {
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		at     time.Time
		school bool // there is a school day ahead
	}{
		"a Monday night": {time.Date(2026, 11, 16, 3, 0, 0, 0, clock.Zurich), true},
		"a Sunday":       {time.Date(2026, 11, 22, 3, 0, 0, 0, clock.Zurich), true},
		"at Christmas":   {time.Date(2026, 12, 27, 3, 0, 0, 0, clock.Zurich), true},
		"the summer":     {time.Date(2027, 7, 20, 3, 0, 0, 0, clock.Zurich), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, ctx := testfx.NewPool(t), context.Background()
			if _, err := pool.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ('2026-11-01') ON CONFLICT DO NOTHING`); err != nil { // only a demo empties its trail
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO demo_personas (persona, user_id) SELECT x.persona, u.user_id FROM unnest($1::text[], $2::text[]) x (persona, email) JOIN users u USING (email)
				ON CONFLICT DO NOTHING`, personas(), emails()); err != nil {
				t.Fatal(err)
			}
			conn, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Release()
			if err := seed.WriteDemoDaily(ctx, conn.Conn(), keys, c.at); err != nil {
				t.Fatal(err)
			}
			n := func(sql string) (out int) {
				t.Helper()
				if err := conn.QueryRow(ctx, sql).Scan(&out); err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
				return out
			}
			if a, b, m := n(`SELECT count(*) FROM bus_routes`), n(`SELECT count(*) FROM care_offers`), n(`SELECT count(*) FROM broadcast_templates`); a != 2 || b < 3 || m != 3 {
				t.Errorf("%d lines, %d groups, %d messages", a, b, m)
			}
			riders, absent := n(`SELECT count(*) FROM bus_riders`), n(`SELECT count(*) FROM absences`)
			asked, named := n(`SELECT count(DISTINCT kind) FROM override_requests WHERE kind LIKE 'absences.%'`), n(`SELECT count(*) FROM pickup_restrictions`)
			if c.school && (riders < 4 || absent < 3 || asked != 2 || named != 1) || !c.school && riders+absent+asked != 0 {
				t.Errorf("%d children on the bus, %d absences, %d kinds of requests, %d restrictions", riders, absent, asked, named)
			}
			planned, visits := n(`SELECT count(DISTINCT member_id) FROM staff_plans`), n(`SELECT count(*) FROM visits WHERE day > date '2026-11-15'`)
			if c.school && (planned != 9 || visits != 1 || n(`SELECT count(*) FROM staff_absences`) != 1) || !c.school && (planned != 8 || visits != 0) {
				t.Errorf("%d people in the staff plan, %d visits", planned, visits)
			}
			drills, found := n(`SELECT count(*) FROM evacuation_events WHERE ended_at IS NOT NULL AND kind = 'DRILL' AND missing_children = 1 AND present > 5`),
				n(`SELECT count(*) FROM missing_child_cases WHERE outcome = 'FOUND' AND parents_told_at IS NULL AND parents_wait_since IS NOT NULL`)
			if rules := n(`SELECT count(*) FROM safety_settings WHERE evacuation_tells_coach AND evacuation_parents_wait AND NOT evacuation_tells_office`); rules != 1 || c.school && (drills != 1 || found != 1) {
				t.Errorf("%d settings, %d drills, %d cases", rules, drills, found)
			}
			// One conference with both kinds of notes, one of them shared, and two short talks (slice 9B.45).
			notes, shared, talks := n(`SELECT count(DISTINCT kind) FROM conference_notes WHERE booking_id IS NOT NULL`), n(`SELECT count(*) FROM conference_notes WHERE shared_at IS NOT NULL`), n(`SELECT count(*) FROM conference_talks`)
			if c.school && (notes != 2 || shared != 1 || talks != 2) {
				t.Errorf("%d kinds of notes, %d shared, %d talks", notes, shared, talks)
			}
			// The day sheet of the team: a meeting and both kinds of notes; the lessons of the whole demo are asserted by demoTeamDay (cmd/schulkern).
			meetings, written := n(`SELECT count(*) FROM school_dates WHERE meeting`), n(`SELECT (SELECT count(*) FROM team_day_notes) + (SELECT count(*) FROM team_person_notes)`)
			if c.school && name != "at Christmas" && (meetings != 1 || written != 2) || !c.school && meetings+written != 0 {
				t.Errorf("%d meetings, %d notes", meetings, written)
			}
			if k := n(`SELECT (SELECT count(*) FROM notifications WHERE kind ~ '^(absences|bus|comm|meals|safety)\.|^epochs\.substitute|^dates\.entered|^core\.(staff_|visit)') + (SELECT count(*) FROM background_jobs WHERE encode(payload, 'escape') ~ '(absences|bus|comm|safety)\.|core\.(staff_|visit)')
				+ (SELECT count(*) FROM domain_events WHERE type ~ '\.(absences|bus|care|comm|safety)\.')`); k != 0 {
				t.Errorf("%d notices, emails and events", k)
			}
		})
	}
	// Without the tables nothing is written.
	pool, ctx := testfx.NewPool(t), context.Background()
	if err := pool.AcquireFunc(ctx, func(conn *pgxpool.Conn) error {
		if _, err := conn.Exec(ctx, `ALTER TABLE care_offers RENAME TO gone`); err != nil {
			return err
		}
		if err := seed.WriteDemoDaily(ctx, conn.Conn(), nil, time.Date(2026, 11, 16, 3, 0, 0, 0, clock.Zurich)); err == nil {
			t.Error("written without the care")
		}
		var phone *string
		return conn.QueryRow(ctx, `SELECT phone FROM school_settings WHERE phone IS NOT NULL UNION ALL SELECT NULL LIMIT 1`).Scan(&phone)
	}); err != nil {
		t.Error(err)
	}
}

func personas() (out []string) {
	for _, p := range seed.People() {
		out = append(out, p.Persona)
	}
	return out
}

func emails() (out []string) {
	for _, p := range seed.People() {
		out = append(out, p.Email)
	}
	return out
}
