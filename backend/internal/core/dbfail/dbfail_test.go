package dbfail_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A person who leaves a page while it loads is no error in the log (#105); a query that fails is one, without its text.
func TestInternal(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	ctx, leave := context.WithCancel(context.Background())
	leave()
	_, before := pool.Exec(ctx, `SELECT 1`)
	during := leftDuring(t, pool)
	// The database stops a statement itself: its time limit, or an administrator (SQLSTATE 57014 both times).
	limit := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `SET LOCAL statement_timeout = '1ms'`); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `SELECT count(*) FROM generate_series(1, 100000000)`)
		return err
	})
	admin := stoppedByAdmin(t, pool)
	for name, err := range map[string]error{"the time limit": limit, "the administrator": admin} {
		if pg := (*pgconn.PgError)(nil); !errors.As(err, &pg) || pg.Code != "57014" {
			t.Fatalf("%s: %v, want SQLSTATE 57014", name, err)
		}
	}
	_, broken := pool.Exec(context.Background(), `SELECT 'geheim'::integer`)
	for name, tc := range map[string]struct {
		err error
		log string
	}{
		"she left before the query":   {before, ""},
		"she left during the query":   {fmt.Errorf("listing: %w", during), ""},
		"the time limit stopped it":   {limit, `level=ERROR msg="lists: listing the children failed" class=database`},
		"an administrator stopped it": {admin, `level=ERROR msg="lists: listing the children failed" class=database`},
		"the query is wrong":          {broken, `level=ERROR msg="lists: listing the children failed" class=database`},
		"something else":              {errors.New("geheim"), `level=ERROR msg="lists: listing the children failed" class=database`},
	} {
		var log bytes.Buffer
		err := dbfail.Internal(slog.New(slog.NewTextHandler(&log, nil)), "lists", "listing the children", tc.err)
		if tc.err == nil || status.Code(err) != codes.Internal || !strings.Contains(log.String(), tc.log) || tc.log == "" && log.Len() > 0 || strings.Contains(log.String(), "geheim") {
			t.Errorf("%s (%v): %v, log %q", name, tc.err, err, log.String())
		}
	}
}

const lock = `SELECT pg_advisory_lock(495)`

// waits runs a statement that waits for a lock somebody else holds, calls stop as soon as it does, and returns how the statement ended.
func waits(t *testing.T, pool *pgxpool.Pool, ctx context.Context, stop func(pid int)) error {
	t.Helper()
	holder, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(context.Background(), lock); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = holder.Exec(context.Background(), `SELECT pg_advisory_unlock_all()`) }()
	ended := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, lock)
		ended <- err
	}()
	var pid int
	testfx.Eventually(t, "the statement waits for the lock", func() bool {
		return holder.QueryRow(context.Background(), `SELECT pid FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'advisory'`).Scan(&pid) == nil
	})
	stop(pid)
	return <-ended
}

func leftDuring(t *testing.T, pool *pgxpool.Pool) error {
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	return waits(t, pool, ctx, func(int) { leave() })
}

func stoppedByAdmin(t *testing.T, pool *pgxpool.Pool) error {
	return waits(t, pool, context.Background(), func(pid int) {
		if _, err := pool.Exec(context.Background(), `SELECT pg_cancel_backend($1)`, pid); err != nil {
			t.Error(err)
		}
	})
}
