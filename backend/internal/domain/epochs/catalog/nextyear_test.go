package catalog_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// nextYearDates are the days of Epoch 1 of 2027/28 (UJ-17.S85).
func nextYearDates(first, last int) *epochsv1.EpochDates {
	return &epochsv1.EpochDates{
		FirstDay: d(2027, 8, first), LastDay: d(2027, 10, last),
		EnrolmentFirstDay: d(2027, 7, 5), EnrolmentLastDay: d(2027, 7, 9), EnrolmentClosesAt: "12:00",
		ClosingFirstDay: d(2027, 9, 27), ClosingLastDay: d(2027, 10, last),
	}
}

// UJ-17.S85, UJ-17.E66 (Go side): on 2027-01-11 the admin prepares the epochs of the year after the running one;
// the year that holds today stays what every reader sees.
func TestEpochsOfTheNextYear(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	s.clock.Set(at(2027, time.January, 11, 8, 0))

	// Without a next year there is one year to choose and a year_id of another one is refused.
	got, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{})
	if err != nil || len(got.Years) != 1 || got.Years[0].Next || got.YearId != got.Years[0].Id || len(got.Epochs) != 5 {
		t.Fatalf("one year: %v %v", got, err)
	}
	current := got.YearId
	for _, bad := range []string{"2027/28", key()} {
		if _, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: bad}); code(err) != codes.InvalidArgument || msg(err) != "year_id" {
			t.Errorf("list for %q: %v", bad, err)
		}
		if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: bad, Dates: nextYearDates(16, 1)}); code(err) != codes.InvalidArgument || msg(err) != "year_id" {
			t.Errorf("save for %q: %v", bad, err)
		}
	}

	if _, ok, err := catalog.YearByID(ctx, s.pool, key()); err != nil || ok {
		t.Errorf("a year that does not exist: %v %v", ok, err)
	}
	var next string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	// A year ahead of the next one is not offered.
	var later string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2028/29', '[2028-08-14,2029-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&later); err != nil {
		t.Fatal(err)
	}
	got, err = s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{})
	if err != nil || len(got.Years) != 2 || got.Years[1].Id != next || !got.Years[1].Next || got.YearId != current || len(got.Epochs) != 5 {
		t.Fatalf("two years, no year named: %v %v", got, err)
	}
	if _, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: later}); code(err) != codes.InvalidArgument || msg(err) != "year_id" {
		t.Errorf("the year after the next: %v", err)
	}
	empty, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: next})
	if err != nil || len(empty.Epochs) != 0 || empty.YearId != next || empty.YearFirstDay.Year != 2027 || empty.YearLastDay.Year != 2028 {
		t.Fatalf("the next year: %v %v", empty, err)
	}

	// UJ-17.E66: an epoch before the first day of its year is refused with nothing written.
	audit := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`)
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYearDates(2, 1)}); code(err) != codes.InvalidArgument || msg(err) != "outside_year" {
		t.Errorf("before the year: %v", err)
	}
	late := nextYearDates(16, 1)
	late.LastDay = d(2028, 8, 1)
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: late}); code(err) != codes.InvalidArgument || msg(err) != "outside_year" {
		t.Errorf("after the year: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM epochs WHERE academic_year_id = $1::uuid`, next); n != 0 || s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`) != audit {
		t.Errorf("%d epochs and %d new audit rows after the refusals", n, s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`)-audit)
	}
	// The running year's last epoch cannot be moved past its last day either.
	last := s.list()[4]
	moved := last.Dates
	moved.LastDay = d(2027, 7, 9)
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: last.Id, Dates: moved}); code(err) != codes.InvalidArgument || msg(err) != "outside_year" {
		t.Errorf("an epoch of the running year past its end: %v", err)
	}

	// A window that opens on or before the last day of 2026/27 (02.07.2027) would be closed when the year begins.
	early := nextYearDates(16, 1)
	early.EnrolmentFirstDay = d(2027, 7, 2)
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: early}); code(err) != codes.InvalidArgument || msg(err) != "window_before_year" {
		t.Errorf("a window opening on the last day of the running year: %v", err)
	}

	// UJ-17.S85: Epoch 1 of 2027/28 is saved, changed, and the running year is unchanged.
	saved, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYearDates(16, 1)})
	if err != nil || saved.Epoch.Number != 1 || saved.Epoch.State != epochsv1.EpochState_EPOCH_STATE_PLANNED {
		t.Fatalf("saving Epoch 1 of the next year: %v %v", saved, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch' AND before_value IS NULL`); n < 1 {
		t.Error("no audit row of the new epoch")
	}
	changed := nextYearDates(17, 1)
	if out, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: saved.Epoch.Id, Dates: changed}); err != nil || out.Epoch.Dates.FirstDay.Day != 17 {
		t.Fatalf("changing it: %v %v", out, err)
	}
	if got, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: next}); err != nil || len(got.Epochs) != 1 || got.Epochs[0].Number != 1 {
		t.Errorf("the next year lists: %v %v", got, err)
	}
	if got, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{}); err != nil || got.YearId != current || len(got.Epochs) != 5 {
		t.Errorf("without a year: %v %v", got, err)
	}
	if got, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: current}); err != nil || len(got.Epochs) != 5 {
		t.Errorf("the running year by ID: %v %v", got, err)
	}
	// The number follows within the year: a second epoch of the next year is Epoch 2, the running year keeps Epoch 6 free.
	second := &epochsv1.EpochDates{FirstDay: d(2027, 10, 18), LastDay: d(2027, 12, 17), EnrolmentFirstDay: d(2027, 9, 6), EnrolmentLastDay: d(2027, 9, 17),
		EnrolmentClosesAt: "12:00", ClosingFirstDay: d(2027, 12, 13), ClosingLastDay: d(2027, 12, 17)}
	if out, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: second}); err != nil || out.Epoch.Number != 2 {
		t.Errorf("a second epoch: %v %v", out, err)
	}
	// An epoch that overlaps another one of the same year is refused there too.
	if out, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYearDates(20, 30)}); code(err) != codes.FailedPrecondition || msg(err) != "overlap" {
		t.Errorf("an overlap in the next year: %v %v", out, err)
	}

	// An epoch keeps its year: another year_id with an epoch ID is refused.
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: saved.Epoch.Id, YearId: current, Dates: changed}); code(err) != codes.InvalidArgument || msg(err) != "year_id" {
		t.Errorf("an epoch with another year: %v", err)
	}
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: saved.Epoch.Id, YearId: next, Dates: nextYearDates(17, 1)}); err != nil {
		t.Errorf("an epoch with its own year: %v", err)
	}
	// A year that begins before today's is not "next" (the year after the running one only).
	if _, _, ok, err := catalog.NextYear(ctx, s.pool, catalog.Year{ID: current, Last: time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)}); err != nil || ok {
		t.Errorf("a year after 2031: %v %v", ok, err)
	}
	if _, found, err := catalog.ChooseYear(ctx, s.pool, time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC), ""); err != nil || found {
		t.Errorf("no school year: %v %v", found, err)
	}
	if ahead, _, err := catalog.YearAheadUntil(ctx, s.pool, next, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)); err != nil || !ahead {
		t.Errorf("the next year is ahead: %v %v", ahead, err)
	}
	if ahead, _, err := catalog.YearAheadUntil(ctx, s.pool, current, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)); err != nil || ahead {
		t.Errorf("the running year is not ahead: %v %v", ahead, err)
	}
	// In the gap between the years (after 02.07.2027) the next year is the year of today, so it is not ahead.
	if ahead, _, err := catalog.YearAheadUntil(ctx, s.pool, next, time.Date(2027, 8, 9, 0, 0, 0, 0, time.UTC)); err != nil || ahead {
		t.Errorf("the next year in the summer gap: %v %v", ahead, err)
	}
	if ahead, _, err := catalog.YearAheadUntil(ctx, s.pool, current, time.Date(2027, 8, 9, 0, 0, 0, 0, time.UTC)); err != nil || ahead {
		t.Errorf("a year that is over is not ahead: %v %v", ahead, err)
	}
	if _, _, err := catalog.YearAheadUntil(ctx, s.pool, key(), time.Now()); err == nil {
		t.Error("a year that does not exist")
	}
}

// failingConn fails its nth QueryRow (counted from 1) and lets the rest through.
type failingConn struct {
	catalog.Conn
	n, failAt int
}

type failedRow struct{}

func (failedRow) Scan(...any) error { return errors.New("the database failed") }

func (f *failingConn) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.n++
	if f.n == f.failAt {
		return failedRow{}
	}
	return f.Conn.QueryRow(ctx, sql, args...)
}

// The reads of the years in ListEpochs fail one by one: the answer is INTERNAL each time.
func TestListEpochs_yearReadsFail(t *testing.T) {
	s := newSite(t)
	s.clock.Set(at(2027, time.January, 11, 8, 0))
	cases := map[string]struct {
		failAt int
		year   string
	}{"the year of today": {1, ""}, "the year again": {2, ""}, "the next year": {3, ""}, "the next year of a named year": {2, key()}}
	for name, c := range cases {
		svc := catalog.NewServiceOn(&failingConn{Conn: s.pool, failAt: c.failAt}, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if _, err := svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{YearId: c.year}); code(err) != codes.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A window job that came due while its year was ahead is queued again once per instant, and a payload that cannot be read
// queues nothing (slice 2D.27).
func TestPostpone(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	epoch := key()
	opens := time.Date(2027, 7, 5, 0, 0, 0, 0, time.UTC)
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epoch)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(opens.Unix()))
	again := time.Date(2027, 7, 3, 0, 0, 0, 0, time.UTC)
	for range 2 {
		if err := catalog.Postpone(ctx, s.pool, s.clock.Now(), catalog.JobDraw, payload, again); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.Postpone(ctx, s.pool, s.clock.Now(), catalog.JobDraw, []byte{0xff}, again); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND run_at = $2 AND idempotency_key LIKE '%:again:%'`, catalog.JobDraw, again).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d jobs queued again, want 1: %v", n, err)
	}
}
