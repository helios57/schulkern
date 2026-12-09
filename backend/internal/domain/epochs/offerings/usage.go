package offerings

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// Usage is what the feature names in the school settings (slice 2A.8; UJ-17.E13, E28; ADR-24): the
// offerings in each room and in each time window (by weekday and position), and the modules of each
// subject. Every offering counts for rooms and for the integrity of a time window, also a cancelled one
// and one of an ended epoch, since it still shows its room and its time; the banner and the notice of a
// change of a window's time count only the offerings that are not cancelled in an epoch that is not over
// (windows.go).
type Usage struct{}

// ListUses counts the uses in db (the settings' transaction or pool).
func (Usage) ListUses(ctx context.Context, db settings.Querier, now time.Time) (settings.Uses, error) {
	out := settings.Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}, WindowOpen: map[string]int{}, WindowEnrolments: map[string]int{}}
	rows, err := db.Query(ctx, `
		SELECT 'room', room_id::text, count(*)::integer FROM module_offerings WHERE room_id IS NOT NULL GROUP BY room_id
		UNION ALL
		SELECT 'subject', subject_id::text, count(*)::integer FROM modules WHERE subject_id IS NOT NULL GROUP BY subject_id
		UNION ALL
		SELECT 'window', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND w.position BETWEEN o.first_window AND o.last_window
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'open', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND w.position BETWEEN o.first_window AND o.last_window
		JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE `+open+`
		GROUP BY w.time_window_id
		UNION ALL
		SELECT 'enrolments', w.time_window_id::text, count(DISTINCT en.enrolment_id)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND w.position BETWEEN o.first_window AND o.last_window
		JOIN enrolments en ON en.offering_id = o.offering_id AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
		JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE `+open+`
		GROUP BY w.time_window_id`, catalog.Day(now))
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
		case "open":
			out.WindowOpen[id] = n
		case "enrolments":
			out.WindowEnrolments[id] = n
		default:
			out.Windows[id] = n
		}
		return nil
	}); err != nil {
		return settings.Uses{}, fmt.Errorf("offerings: counting the uses of the settings: %w", err)
	}
	return out, nil
}
