package command_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/command"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func runner(t *testing.T) (command.Runner, *bytes.Buffer, *int) {
	t.Helper()
	log, woken := &bytes.Buffer{}, new(int)
	return command.Runner{Feature: "fixture", Pool: testfx.NewPool(t), Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Log: slog.New(slog.NewTextHandler(log, nil)),
		Wake: func() { *woken++ }}, log, woken
}

// A change runs once per key: the repeated call gets the first answer, somebody else's or another method's key is refused, a change that
// has to be confirmed first leaves the key free.
func TestChange_oncePerKey(t *testing.T) {
	r, log, woken := runner(t)
	ctx := testfx.As(t, r.Pool.(*pgxpool.Pool), "karin.tobler@example.ch")
	p, err := command.Principal(ctx)
	if err != nil || command.Subject(p).UserID != p.UserID {
		t.Fatal(err)
	}
	key, runs := uuid.New().String(), 0
	out := &commonv1.LocalDate{}
	change := func(method string, end error) error {
		return r.Change(ctx, p, key, method, out, func(pgx.Tx, time.Time) error {
			runs++
			out.Year = int32(runs)
			return end
		})
	}
	if err := change("A", command.ErrNothing); err != nil || out.Year != 1 || *woken != 0 {
		t.Fatalf("nothing yet: %v, %v", out, err)
	}
	for range 2 {
		if err := change("A", nil); err != nil || out.Year != 2 || runs != 2 {
			t.Fatalf("the change: %v, %d runs, %v", out, runs, err)
		}
	}
	if err := change("B", nil); status.Convert(err).Message() != "idempotency_key" {
		t.Errorf("the key of another method: %v", err)
	}
	other, _ := command.Principal(testfx.As(t, r.Pool.(*pgxpool.Pool), "andrea.brunner@example.ch"))
	if err := r.Change(ctx, other, key, "A", out, nil); status.Convert(err).Message() != "idempotency_key" {
		t.Errorf("somebody else's key: %v", err)
	}
	if err := r.Change(ctx, p, "x", "A", out, nil); status.Code(err) != codes.InvalidArgument {
		t.Errorf("no key: %v", err)
	}
	// A deadlock runs again, three times at most; an error of the database is named by its class alone.
	key, runs = uuid.New().String(), 0
	if err := change("A", &pgconn.PgError{Code: "40P01"}); status.Code(err) != codes.Internal || runs != 3 {
		t.Errorf("a deadlock: %v after %d runs", err, runs)
	}
	if err := change("A", errors.New("Leo Keller")); status.Convert(err).Message() != "internal" || strings.Contains(log.String(), "Leo") {
		t.Errorf("an error: %v, the log %s", err, log)
	}
	if err := change("A", command.Refused("x")); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("a refusal: %v", err)
	}
	if _, err := command.Principal(context.Background()); status.Code(err) != codes.Unauthenticated {
		t.Errorf("nobody: %v", err)
	}
}

func TestChange_aLostDatabase(t *testing.T) {
	r, _, _ := runner(t)
	ctx := testfx.As(t, r.Pool.(*pgxpool.Pool), "karin.tobler@example.ch")
	p, _ := command.Principal(ctx)
	healthy := r.Pool.(*pgxpool.Pool)
	pool, cut := testfx.Faulty(t, healthy)
	r.Pool = pool
	state := `SELECT count(*)::text FROM processed_commands`
	cut.EveryStatement(t, healthy, "a change", state, func() error {
		return r.Change(ctx, p, uuid.New().String(), "A", &commonv1.LocalDate{}, func(pgx.Tx, time.Time) error { return nil })
	})
	cut.EveryStatement(t, healthy, "a read", state, func() error {
		return r.Read(ctx, "x", func(tx pgx.Tx, _ time.Time) error {
			var n int
			return tx.QueryRow(ctx, `SELECT 1`).Scan(&n)
		})
	})
}

func TestEntries(t *testing.T) {
	if s, err := command.Name("name", " Hort ", 4); err != nil || s != "Hort" {
		t.Errorf("a name: %q, %v", s, err)
	}
	for _, bad := range []string{"", "  ", "Horte"} {
		if _, err := command.Name("name", bad, 4); status.Convert(err).Message() != "name" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for text, ok := range map[string]bool{"": true, "07:30": true, "7:30": false, "24:00": false, "x": false} {
		if _, err := command.Clock("at", text); (err == nil) != ok {
			t.Errorf("the time %q: %v", text, err)
		}
	}
	for _, c := range []struct {
		d  *commonv1.LocalDate
		ok bool
	}{{nil, false}, {&commonv1.LocalDate{Year: 2027, Month: 2, Day: 28}, true}, {&commonv1.LocalDate{Year: 2027, Month: 2, Day: 29}, false}, {&commonv1.LocalDate{Year: 1, Month: 1, Day: 1}, false}} {
		if d, ok := command.Day(c.d); ok != c.ok || (ok && command.WireDay(d).Day != c.d.Day) {
			t.Errorf("%v: %v %v", c.d, d, ok)
		}
	}
	if command.WireDay(time.Time{}) != nil {
		t.Error("no day")
	}
	// Half past eleven at night in winter UTC is the next day in Zurich.
	if d := command.ISO(command.Today(time.Date(2027, 1, 10, 23, 30, 0, 0, time.UTC))); d != "2027-01-11" {
		t.Errorf("today: %s", d)
	}
	if w, ok := command.ParseWeekdays([]int32{5, 1}); !ok || len(w.List()) != 2 || w.List()[0] != 1 || w.Has(2) || w.Has(6) {
		t.Errorf("the weekdays: %v", w)
	}
	for _, bad := range [][]int32{{0}, {6}, {1, 1}} {
		if _, ok := command.ParseWeekdays(bad); ok {
			t.Errorf("%v is no set of weekdays", bad)
		}
	}
	if status.Code(command.Denied("x")) != codes.PermissionDenied || status.Code(command.Missing("x")) != codes.NotFound || status.Code(command.Stale()) != codes.Aborted {
		t.Error("the answers")
	}
}
