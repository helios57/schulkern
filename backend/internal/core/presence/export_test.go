package presence

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// PartsOn is the parts of a day of students as Stays turns them into times, without the lunch.
func (h *Hooks) PartsOn(ctx context.Context, db Querier, day time.Time, students []string) (map[string]Parts, error) {
	r, err := h.read(ctx, db, day, students)
	if err != nil || len(r.days) == 0 {
		return nil, err
	}
	parts, err := settings.ReadDay(ctx, db)
	if err != nil {
		return nil, err
	}
	return h.partsOf(ctx, db, day, parts, students, r, nil)
}
