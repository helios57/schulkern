package offerings

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// Usage is what the feature names in the school settings (slice 2A.8; UJ-17.E13, E28; ADR-24): the
// offerings in each room and in each time window (by weekday and position), and the modules of each
// subject. Every offering counts for rooms and for the integrity of a time window, also a cancelled one
// and one of an ended epoch, since it still shows its room and its time; the banner and the notice of a
// change of a window's time count only the offerings that are not cancelled in an epoch that is not over
// (windows.go). A self module that holds a window (slice 2D.1) is a use like an offering, in every state
// (a proposal names its window too): it counts for the integrity of the window always, and for the banner,
// the impact and the notice while its epoch is not over.
type Usage struct{}

// theirs leaves out the personal offerings of the children $2.
const theirs = `(o.personal_for_student_id IS NULL OR o.personal_for_student_id <> ALL($2::uuid[]))`

// ListUses counts the uses in db (the settings' transaction or pool) without those of a child kept from the caller of a command: whoever a
// restriction names removes nothing at all (settings.Uses.All, REQ-CUST-SAFE-012).
func (Usage) ListUses(ctx context.Context, db settings.Querier, now time.Time) (settings.Uses, error) {
	out := settings.Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}, Grids: map[string]int{}, WindowOpen: map[string]int{}, WindowEnrolments: map[string]int{}}
	rows, err := db.Query(ctx, `
		SELECT 'room', room_id::text, count(*)::integer FROM (SELECT room_id FROM module_offerings o WHERE `+theirs+` UNION ALL SELECT room_id FROM special_offerings) o WHERE room_id IS NOT NULL GROUP BY room_id
		UNION ALL
		SELECT 'subject', subject_id::text, count(*)::integer FROM modules WHERE subject_id IS NOT NULL GROUP BY subject_id
		UNION ALL
		SELECT 'grid', grid_id::text, count(*)::integer FROM module_offerings o WHERE `+theirs+` GROUP BY grid_id
		UNION ALL
		SELECT 'selfgrid', grid_id::text, count(*)::integer FROM self_modules sm WHERE sm.student_id <> ALL($2::uuid[]) GROUP BY grid_id
		UNION ALL
		SELECT 'window', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND o.grid_id = w.grid_id AND w.position BETWEEN o.first_window AND o.last_window
		WHERE `+theirs+`
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'open', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND o.grid_id = w.grid_id AND w.position BETWEEN o.first_window AND o.last_window
		JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE `+open+` AND `+theirs+`
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'enrolments', w.time_window_id::text, count(DISTINCT en.enrolment_id)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND o.grid_id = w.grid_id AND w.position BETWEEN o.first_window AND o.last_window
		JOIN enrolments en ON en.offering_id = o.offering_id AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
		JOIN epochs e ON e.epoch_id = o.epoch_id JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE `+open+` AND pl.student_id <> ALL($2::uuid[])
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'selfwindow', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN self_modules sm ON sm.weekday = w.weekday AND sm.grid_id = w.grid_id AND sm.window_position = w.position
		WHERE sm.student_id <> ALL($2::uuid[])
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'selfopen', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN self_modules sm ON sm.weekday = w.weekday AND sm.grid_id = w.grid_id AND sm.window_position = w.position
		JOIN epochs e ON e.epoch_id = sm.epoch_id
		WHERE upper(e.active_period) > $1::date AND sm.student_id <> ALL($2::uuid[])
		GROUP BY w.time_window_id`, catalog.Day(now), append([]string{}, people.KeptBack(ctx)...))
	if err != nil {
		return settings.Uses{}, fmt.Errorf("offerings: counting the uses of the settings: %w", err)
	}
	var kind, id string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&kind, &id, &n}, func() error {
		switch kind {
		case "room":
			out.Rooms[id] = n
		case "subject":
			out.Subjects[id] = n
		case "grid", "selfgrid":
			out.Grids[id] += n
		case "open":
			out.WindowOpen[id] += n
		case "enrolments":
			out.WindowEnrolments[id] += n
		case "selfwindow":
			out.Windows[id] += n
		case "selfopen":
			out.WindowOpen[id] += n
			out.WindowEnrolments[id] += n
		default:
			out.Windows[id] += n
		}
		return nil
	}); err != nil {
		return settings.Uses{}, fmt.Errorf("offerings: counting the uses of the settings: %w", err)
	}
	return out, nil
}
