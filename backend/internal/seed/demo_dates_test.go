package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The dates and the coaches of the next school year are there for the team early, with a change that waits for its notice, a draft, one confirmation and one feedback; what a
// visitor made of it is gone after a reset (issues #525, #526; UJ-07.S37 to S40, UJ-17.S183).
func TestReset_earlyDates(t *testing.T) {
	pool := demoPool(t)
	ctx := context.Background()
	type state struct{ parts, people, changed, drafts, confirmed, feedback, there int }
	read := func() (s state) {
		t.Helper()
		if err := pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM year_parts WHERE audience = 'TEAM' AND round = 1), (SELECT count(*) FROM year_part_people),
			       (SELECT count(*) FROM school_dates d JOIN year_part_told p ON p.entry_id = d.date_id WHERE d.row_version > 1),
			       (SELECT count(*) FROM school_dates d JOIN year_parts p USING (academic_year_id) WHERE d.draft AND p.part = 'DATES'), (SELECT count(*) FROM year_part_confirmations),
			       (SELECT count(*) FROM year_part_feedback), (SELECT count(*) FROM school_date_team)`).
			Scan(&s.parts, &s.people, &s.changed, &s.drafts, &s.confirmed, &s.feedback, &s.there); err != nil {
			t.Fatal(err)
		}
		return s
	}
	want := state{parts: 2, changed: 1, drafts: 1, confirmed: 1, feedback: 2, there: 8}
	if got := read(); got != want {
		t.Fatalf("after the first reset: %+v, want %+v", got, want)
	}
	for _, sql := range []string{`UPDATE year_parts SET audience = 'PERSONS', round = 5`, `INSERT INTO year_part_people SELECT academic_year_id, part, user_id FROM year_parts, users`,
		`INSERT INTO year_part_confirmations SELECT academic_year_id, part, user_id, 5 FROM year_parts, users ON CONFLICT DO NOTHING`,
		`INSERT INTO school_date_team (date_id, user_id, told) SELECT date_id, user_id, true FROM school_dates, demo_personas ON CONFLICT DO NOTHING`} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := seed.Reset(ctx, conn, blobs, townsDay.Add(time.Hour), nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != want {
		t.Errorf("after the second reset: %+v, want %+v", got, want)
	}
}
