package settingsrpc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-COMM-020: the page of the dates changes the holidays like a save of the settings: one version more and one row of the trail, and nothing of it
// when nothing changed or the change fails.
func TestChangeCalendar(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	p, _ := session.PrincipalFrom(ctx)
	change := func(sql string, fail error) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return s.svc.ChangeCalendar(ctx, tx, p, s.clock.Now(), func() error {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
				return fail
			})
		})
	}
	version := s.get().GetVersion()
	const rename = `UPDATE school_holidays SET name = 'Winterferien' WHERE name = 'Sportferien'`
	broken := errors.New("broken")
	if err := change(rename, broken); !errors.Is(err, broken) || s.get().GetVersion() != version {
		t.Errorf("a change that fails: %v", err)
	}
	for range 2 { // the second time nothing changes
		if err := change(rename, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'calendar' AND after_value LIKE '%Winterferien%'`); n != 1 || s.audits() != 1 || s.get().GetVersion() != version+1 {
		t.Errorf("%d rows of the trail, version %d after %d", n, s.get().GetVersion(), version)
	}
}

// A save of the calendar hands its days off, before and after, to whoever tells the families; when a statement fails, nothing is stored.
func TestCalendar_daysOffChanged(t *testing.T) {
	s := newSite(t, "")
	pool, cut := testfx.Faulty(t, s.pool)
	var told [][2]int
	svc := settingsrpc.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").OnDaysOffChanged(
		func(_ context.Context, _ pgx.Tx, _ time.Time, _ session.Principal, _ string, before, after []settings.DayOff) error {
			told = append(told, [2]int{len(before), len(after)})
			return nil
		})
	ctx, now := s.as(seed.Karin.Persona), s.get()
	n := len(now.Calendar.Holidays)
	now.Calendar.Holidays = append(now.Calendar.Holidays[1:], &corev1.Holiday{Name: "Neu", FirstDay: now.Calendar.Holidays[0].FirstDay}, &corev1.Holiday{Name: "Neu 2", FirstDay: now.Calendar.Holidays[1].FirstDay})
	key := keys()
	cut.EveryStatement(t, s.pool, "a save of the calendar", `SELECT concat((SELECT string_agg(name || first_day, ',' ORDER BY holiday_id) FROM school_holidays),
		(SELECT version FROM school_settings), (SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM processed_commands), (SELECT count(*) FROM domain_events))`, func() error {
		_, err := svc.SaveSchoolSettings(ctx, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: key, ExpectedVersion: now.Version, Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: now.Calendar}})
		return err
	})
	if len(told) == 0 || told[len(told)-1] != [2]int{n, n + 1} {
		t.Errorf("the days off before and after: %v, want %d and %d", told, n, n+1)
	}
}
