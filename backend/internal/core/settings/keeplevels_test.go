package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type byLevel string

func (l byLevel) ListUses(context.Context, settings.Querier, time.Time) (settings.Uses, error) {
	return settings.Uses{Levels: map[string]int{string(l): 1}}, nil
}

// A level that the staff plan names stays (slice 7B.2, REQ-CUST-GOV-055).
func TestKeepLevels(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	var id, name string
	if err := pool.QueryRow(ctx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from LIMIT 1`).Scan(&id, &name); err != nil {
		t.Fatal(err)
	}
	u := &settings.Usages{}
	if err := u.KeepLevels(ctx, pool, nil, time.Time{}); err != nil {
		t.Errorf("nobody names one: %v", err)
	}
	u.Add(byLevel(id))
	if err := u.KeepLevels(ctx, pool, []settings.Level{{ID: id}}, time.Time{}); err != nil {
		t.Errorf("it stays: %v", err)
	}
	if err := u.KeepLevels(ctx, pool, []settings.Level{{Name: "Neu"}}, time.Time{}); err == nil || !strings.Contains(err.Error(), "level_in_plan:"+name) {
		t.Errorf("without it: %v", err)
	}
}
