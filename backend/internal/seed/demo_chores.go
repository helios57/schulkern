package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
)

// demoChore is a chore of a level's list: weekdays from bit 0, Monday; parts from bit 0, the morning.
type demoChore struct {
	Name                   string
	Weekdays, Parts, Seats int
	StandsIn, Extra        bool
}

const allWeek = 31

// demoChoreLevels are the levels of the demo that keep their chores by site and level: one for the epoch, one day by day with counting (issue #520). The
// others keep them as a school without settings does, by class and week.
var demoChoreLevels = []struct {
	level, period, checking string
	again                   bool
	chores                  []demoChore
}{
	{"Mittelstufe", "EPOCH", "NONE", false, []demoChore{{"Garderobe", allWeek, 4, 3, false, false}, {"Sofazimmer", allWeek, 4, 2, false, false}, {"Kreativzimmer", allWeek, 4, 2, false, false},
		{"Abfall und Papier", 1 << 2, 4, 2, false, false}, {"Springer:in", allWeek, 0, 0, true, false}}},
	{"Oberstufe", "DAY", "DAILY", true, []demoChore{{"Oben", allWeek, 4, 2, false, false}, {"Unten", allWeek, 4, 2, false, false}, {"Küche", allWeek, 2, 2, false, true},
		{"Abfall", 1 << 2, 4, 1, false, false}}},
}

// WriteDemoChores gives a demo that Reset has just restored the chores of two levels, in every place with children of them. By the epoch every child has one,
// but for every seventh, who has none, and every ninth, about whom nobody has said anything. Day by day there are the last five school days of the epoch;
// one chore of the last of them was skipped, so today has a proposal.
func WriteDemoChores(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		today := command.ISO(command.Today(now))
		for _, l := range demoChoreLevels {
			var level string
			if err := tx.QueryRow(ctx, `SELECT level_id::text FROM school_levels WHERE name = $1`, l.level).Scan(&level); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO chore_rules (level_id, by_level, period, checking, parents, again) VALUES ($1::uuid, true, $2, $3, false, $4)`,
				level, l.period, l.checking, l.again); err != nil {
				return err
			}
			for i, c := range l.chores {
				if _, err := tx.Exec(ctx, `INSERT INTO chores (site_id, level_id, name, weekdays, parts, seats, stands_in, extra, created_at)
					SELECT p.site_id, $1::uuid, $2, $3, $4, $5, $6, $7, $8::timestamptz + $9 * interval '1 second'
					FROM (SELECT DISTINCT c.site_id FROM student_enrollments e JOIN classes c USING (class_id)
						WHERE e.active_period @> $10::date AND student_level_id(e.student_id, $10::date, $10::date) = $1::uuid) p`,
					level, c.Name, c.Weekdays, c.Parts, c.Seats, c.StandsIn, c.Extra, now, i, today); err != nil {
					return err
				}
			}
		}
		for _, sql := range []string{demoEpochChores, demoDayChores, demoSkipped} {
			if _, err := tx.Exec(ctx, sql, today, now); err != nil {
				return err
			}
		}
		return nil
	})
}

const (
	// demoChoreKids numbers the children of the two levels and their chores in each place.
	demoChoreKids = `WITH kids AS (
			SELECT e.student_id, c.site_id, student_level_id(e.student_id, $1::date, $1::date) AS level_id,
			       row_number() OVER (PARTITION BY c.site_id, student_level_id(e.student_id, $1::date, $1::date) ORDER BY e.student_id) - 1 AS n
			FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.active_period @> $1::date),
		list AS (SELECT h.*, r.period, row_number() OVER w - 1 AS n, count(*) OVER (PARTITION BY h.site_id, h.level_id) AS of
			FROM chores h JOIN chore_rules r USING (level_id) WINDOW w AS (PARTITION BY h.site_id, h.level_id ORDER BY h.created_at))`
	// demoEpochChores: the epoch that is running, or the next one.
	demoEpochChores = demoChoreKids + `, term AS (SELECT epoch_id FROM epochs WHERE upper(active_period) > $1::date ORDER BY active_period LIMIT 1)
		INSERT INTO chore_assignments (chore_id, student_id, term_id, created_at)
		SELECT CASE WHEN k.n % 7 <> 6 THEN l.chore_id END, k.student_id, t.epoch_id, $2::timestamptz
		FROM term t CROSS JOIN kids k JOIN list l ON l.period = 'EPOCH' AND l.level_id = k.level_id AND l.site_id IS NOT DISTINCT FROM k.site_id AND l.n = k.n % l.of
		WHERE k.n % 9 <> 8`
	// demoDayChores: another child for each seat of each day.
	demoDayChores = demoChoreKids + `, days AS (
			SELECT d, row_number() OVER (ORDER BY d) AS n FROM (SELECT d FROM epochs e CROSS JOIN school_days(greatest(lower(e.active_period), $1::date - 14), $1::date - 1) d
				WHERE e.active_period @> $1::date ORDER BY d DESC LIMIT 5) x)
		INSERT INTO chore_assignments (chore_id, student_id, day, created_at)
		SELECT DISTINCT l.chore_id, k.student_id, d.d, $2::timestamptz
		FROM days d JOIN list l ON l.period = 'DAY' AND l.weekdays & (1 << (extract(isodow FROM d.d)::int - 1)) <> 0 CROSS JOIN generate_series(1, l.seats) seat
		JOIN kids k ON k.level_id = l.level_id AND k.site_id IS NOT DISTINCT FROM l.site_id
			AND k.n = (d.n * 7 + l.n * 2 + seat) % (SELECT count(*) FROM kids o WHERE o.level_id = k.level_id AND o.site_id IS NOT DISTINCT FROM k.site_id)`
	// demoSkipped: one chore of the last day in each place, not the extra one.
	demoSkipped = `UPDATE chore_assignments SET skipped = true WHERE assignment_id IN (
			SELECT DISTINCT ON (h.site_id, h.level_id) a.assignment_id FROM chore_assignments a JOIN chores h USING (chore_id)
			WHERE a.day IS NOT NULL AND a.day < $1::date AND a.created_at = $2::timestamptz AND NOT h.extra ORDER BY h.site_id, h.level_id, a.day DESC, h.created_at, a.student_id)`
)
