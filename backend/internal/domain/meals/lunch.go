package meals

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/presence"
)

// Lunching tells core which children are registered for lunch on a day (presence.Lunch, slice 7B.3; REQ-CUST-SAFE-013): whoever eats is there at midday,
// also without a midday in her week.
func Lunching(ctx context.Context, db presence.Querier, day time.Time, students []string) (map[string]bool, error) {
	calendar, err := readCalendar(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("meals: reading who eats: %w", err)
	}
	r, err := readRules(ctx, db, false)
	if err != nil {
		return nil, fmt.Errorf("meals: reading who eats: %w", err)
	}
	guests, err := eaters(ctx, db, day)
	if err != nil {
		return nil, fmt.Errorf("meals: reading who eats: %w", err)
	}
	asked := make(map[string]bool, len(students))
	for _, id := range students {
		asked[id] = true
	}
	out := map[string]bool{}
	for _, g := range guests {
		if g.StudentID != "" && asked[g.StudentID] && r.serves(calendar, r.place(g.Site), day) {
			out[g.StudentID] = true
		}
	}
	return out, nil
}
