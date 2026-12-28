package plans_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Whichever statement of a copy, its list, its release or the way back fails, the answer is INTERNAL and nothing of it is written: each statement
// is failed in turn, on the way through the transaction too, until the call goes through.

var errStatement = errors.New("the database failed")

// failing counts the statements of a call and fails the nth.
type failing struct {
	plans.Conn
	n, at int
	sql   string // the statement that failed
}

func (f *failing) hit(sql string) bool {
	if f.n++; f.n == f.at {
		f.sql = sql
	}
	return f.n == f.at
}

type failedScan struct{}

func (failedScan) Scan(...any) error { return errStatement }

func (f *failing) Begin(ctx context.Context) (pgx.Tx, error) {
	if f.hit("BEGIN") {
		return nil, errStatement
	}
	tx, err := f.Conn.Begin(ctx)
	return &failingTx{Tx: tx, f: f}, err
}

func (f *failing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.hit(sql) {
		return failedScan{}
	}
	return f.Conn.QueryRow(ctx, sql, args...)
}

func (f *failing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.hit(sql) {
		return nil, errStatement
	}
	return f.Conn.Query(ctx, sql, args...)
}

type failingTx struct {
	pgx.Tx
	f *failing
}

func (t *failingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if t.f.hit(sql) {
		return pgconn.CommandTag{}, errStatement
	}
	return t.Tx.Exec(ctx, sql, args...)
}

func (t *failingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if t.f.hit(sql) {
		return failedScan{}
	}
	return t.Tx.QueryRow(ctx, sql, args...)
}

func (t *failingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if t.f.hit(sql) {
		return nil, errStatement
	}
	return t.Tx.Query(ctx, sql, args...)
}

func TestTakenAlong_everyStatementMayFail(t *testing.T) {
	t.Parallel()
	c := newCopySite(t)
	state := func() string {
		return c.id(`SELECT concat_ws(' ', (SELECT count(*) FROM module_offerings), (SELECT count(*) FROM module_offerings WHERE status = 'DRAFT'), (SELECT count(*) FROM epoch_copies),
			(SELECT string_agg(state || student_id, ',' ORDER BY offering_id, student_id) FROM taken_along), (SELECT count(*) FROM enrolments), (SELECT count(*) FROM notifications),
			(SELECT count(*) FROM epoch_preparers))`)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var theater string
	call := func(name string, writes bool, run func(copies *plans.EpochCopyService, off *offerings.Service) error) {
		t.Helper()
		before := state()
		for at := 1; ; at++ {
			f := &failing{Conn: c.pool, at: at}
			svc, off := plans.NewServiceOn(f, c.clock, log), offerings.NewServiceOn(f, c.clock, log)
			off.Places = svc
			err := run(plans.NewEpochCopyService(svc, off), off)
			if f.n < at {
				if err != nil || (state() != before) != writes {
					t.Fatalf("%s goes through: %v, %s then %s", name, err, before, state())
				}
				return
			}
			if code(err) != codes.Internal {
				t.Errorf("%s, statement %d of %d (%s): %v", name, at, f.n, f.sql, err)
			}
			if now := state(); now != before {
				t.Fatalf("%s, statement %d failed (%s): %s became %s", name, at, f.sql, before, now)
			}
		}
	}
	list := func(copies *plans.EpochCopyService, _ *offerings.Service) error {
		return second(copies.ListEpochCopies(c.admin, &epochsv1.ListEpochCopiesRequest{}))
	}
	taken := func(copies *plans.EpochCopyService, _ *offerings.Service) error {
		return second(copies.GetTakenAlong(c.petra, &epochsv1.GetTakenAlongRequest{EpochId: c.epoch3}))
	}
	copyAll := func(_ *plans.EpochCopyService, off *offerings.Service) error {
		return second(off.CopyEpochOfferings(c.petra, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: c.epoch2, TargetEpochId: c.epoch3, WithEnrolments: true}))
	}
	change := func(in bool) func(*plans.EpochCopyService, *offerings.Service) error {
		return func(copies *plans.EpochCopyService, _ *offerings.Service) error {
			return second(copies.ChangeTakenAlong(c.petra, &epochsv1.ChangeTakenAlongRequest{IdempotencyKey: key(), OfferingId: theater, StudentId: c.mael, Taken: in}))
		}
	}
	call("the copy", true, copyAll)
	call("the list of the copies", false, list)
	call("the list of the children", false, taken)
	theater = c.draft("Theater")
	call("a child taken out", true, change(false))
	call("a child added", true, change(true))
	call("the way back", true, func(copies *plans.EpochCopyService, _ *offerings.Service) error {
		return second(copies.UndoEpochCopy(c.petra, &epochsv1.UndoEpochCopyRequest{IdempotencyKey: key(), EpochId: c.epoch3}))
	})
	if _, err := c.copyEpoch(c.petra, true); err != nil {
		t.Fatal(err)
	}
	theater = c.draft("Theater")
	c.exec(`UPDATE level_enrolment_rules SET copy_enrolments = false WHERE level_id = $1::uuid`, c.leoLevel)
	c.exec(`DELETE FROM taken_along WHERE offering_id <> $1::uuid`, theater)
	call("the release", true, func(_ *plans.EpochCopyService, off *offerings.Service) error {
		return second(off.ReleaseOffering(c.admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: theater, OverrideReason: "besprochen"}))
	})
	call("the names", true, func(copies *plans.EpochCopyService, _ *offerings.Service) error {
		return second(copies.SaveEpochPreparers(c.admin, &epochsv1.SaveEpochPreparersRequest{IdempotencyKey: key()}))
	})
}
