package offerings

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Usage is what the feature names in the school settings (slice 2A.8; UJ-17.E13, E28; ADR-24): the
// offerings in each room and in each time window (by weekday and position), and the modules of each
// subject. Every offering counts, also a cancelled one and one of an ended epoch, since it still shows
// its room and its time; so a list entry in use is kept.
type Usage struct{}

// ListUses counts the uses in db (the settings' transaction or pool).
func (Usage) ListUses(ctx context.Context, db settings.Querier) (settings.Uses, error) {
	out := settings.Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}}
	rows, err := db.Query(ctx, `
		SELECT 'room', room_id::text, count(*)::integer FROM module_offerings WHERE room_id IS NOT NULL GROUP BY room_id
		UNION ALL
		SELECT 'subject', subject_id::text, count(*)::integer FROM modules WHERE subject_id IS NOT NULL GROUP BY subject_id
		UNION ALL
		SELECT 'window', w.time_window_id::text, count(*)::integer
		FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday AND w.position BETWEEN o.first_window AND o.last_window
		GROUP BY w.time_window_id`)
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
		default:
			out.Windows[id] = n
		}
		return nil
	}); err != nil {
		return settings.Uses{}, fmt.Errorf("offerings: counting the uses of the settings: %w", err)
	}
	return out, nil
}
