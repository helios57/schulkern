package catalog_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Whichever statement of a page fails, the page says so: it never shows a part of the epochs as the whole.
func TestReads_everyFailedStatement(t *testing.T) {
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	svc := catalog.NewService(pool, s.clock, slog.New(slog.DiscardHandler))
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, s.pool, what, `SELECT 'x'`, do) }
	every("ListEpochs", func() error { _, err := svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{}); return err })
	every("ListLevelWorkloadBands", func() error {
		_, err := svc.ListLevelWorkloadBands(s.admin, &epochsv1.ListLevelWorkloadBandsRequest{})
		return err
	})
}

// The epochs that existed before the reminders did get theirs, once however often it runs.
func TestScheduleAllReminders(t *testing.T) {
	s, ctx := newSite(t), context.Background()
	count := func() (n int) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT count(*)::integer FROM background_jobs WHERE feature = 'epochs' AND run_at > $1`, s.clock.Now()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	if err := catalog.ScheduleAllReminders(ctx, s.pool, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	first := count()
	if err := catalog.ScheduleAllReminders(ctx, s.pool, s.clock.Now()); err != nil || first <= before || count() != first {
		t.Errorf("%d reminders before, %d after, %d after a second run: %v", before, first, count(), err)
	}
}
