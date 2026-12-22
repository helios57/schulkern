package billing_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The lines of core against a clone of the fixtures (slice 3A.6; UJ-03.E11).

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// now is after every day the tests bill.
var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func add(t *testing.T, pool *pgxpool.Pool, kind, column, value string, on time.Time, amount int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO billable_lines (kind, `+column+`, period_from, period_to, service_from, service_to, quantity, unit_rappen, discount_percent, amount_rappen, text, calculation, created_at)
		VALUES ($1, $2, $3, $3, $3, $3, 1, $4, 12.5, $4, 'Essen', '1 x', $5)`, kind, value, on, amount, now); err != nil {
		t.Fatal(err)
	}
}

func take(t *testing.T, pool *pgxpool.Pool, on time.Time) []billing.Line {
	t.Helper()
	var got []billing.Line
	if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) (err error) {
		got, err = billing.Take(context.Background(), tx, now, billing.Selection{Feature: "meals", Month: on}, on)
		return
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTake_theNewLinesOfAMonthOnce(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	one := func(sql string) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	lukas := one(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	add(t, pool, "meals.subscription", "student_id", leo, day(11, 3), 950)
	add(t, pool, "meals.goodwill", "student_id", leo, day(11, 30), -950)
	add(t, pool, "meals.staff", "debtor_user_id", lukas, day(11, 17), 475)
	add(t, pool, "meals.guest", "cost_centre", "Verpflegung", day(11, 17), 950)
	// Not November's lunch: the days beside the month, and another feature.
	add(t, pool, "meals.single", "student_id", leo, day(10, 31), 950)
	add(t, pool, "meals.single", "student_id", leo, day(12, 1), 950)
	add(t, pool, "care.day", "student_id", leo, day(11, 10), 3000)

	months, err := billing.Months(ctx, pool, "meals")
	if err != nil || len(months) != 3 || !months[1].First.Equal(day(11, 1)) || months[1].New != 4 || months[0].New != 1 {
		t.Fatalf("the months: %v, %v", months, err)
	}
	open, err := billing.New(ctx, pool, billing.Selection{Feature: "meals", Month: day(11, 20)}, day(11, 20))
	if err != nil || len(open) != 4 {
		t.Fatalf("the new lines: %v, %v", open, err)
	}

	got := take(t, pool, day(11, 20))
	if len(got) != 4 {
		t.Fatalf("taken: %v", got)
	}
	sub, staff, guest, credit := got[0], got[1], got[2], got[3]
	if staff.Kind != "meals.staff" {
		staff, guest = guest, staff
	}
	if sub.ExternalID != one(`SELECT external_id FROM students WHERE student_id = '`+leo+`'`) || sub.ExternalID == "" || sub.DebtorEmail != "mirjam@example.ch" ||
		sub.Amount != 950 || sub.Discount != 1250 || sub.Quantity != 1 || sub.Text != "Essen" || !sub.From.Equal(day(11, 3)) {
		t.Errorf("Leo's line: %+v", sub)
	}
	if credit.Amount != -950 || credit.Kind != "meals.goodwill" {
		t.Errorf("the credit: %+v", credit)
	}
	if staff.DebtorEmail != "lukas.meier@example.ch" || staff.CostCentre != "" {
		t.Errorf("the staff meal: %+v", staff)
	}
	if guest.DebtorEmail != "" || guest.ExternalID != "" || guest.CostCentre != "Verpflegung" {
		t.Errorf("the guest meal: %+v", guest)
	}
	if again := take(t, pool, day(11, 20)); len(again) != 0 {
		t.Errorf("taken twice: %v", again)
	}
	if months, _ = billing.Months(ctx, pool, "meals"); months[1].New != 0 || months[2].New != 1 {
		t.Errorf("the months afterwards: %v", months)
	}
	if other := one(`SELECT count(*)::text FROM billable_lines WHERE consumed_at IS NULL`); other != "3" {
		t.Errorf("%s lines are left, want the two other months and the other feature", other)
	}
}

// A credit belongs to the charge it corrects: while the charge is open both leave together, and once the charge has left the credit goes to
// whoever paid it, also when the right billing has moved on since.
func TestTake_aCreditGoesWithItsCharge(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	line := func(account string, unit, discount int64, days ...time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO billable_lines (kind, student_id, period_from, period_to, service_from, service_to, quantity, unit_rappen, discount_percent, amount_rappen, text, calculation, created_at, account_key, service_days)
			VALUES ('meals.x', $1, $2, $3, $2, $3, $4::int, $5, $6, $4::int * $5::bigint, 'Essen', '1 x', $7, $8, $9)`, leo, days[0], days[len(days)-1], len(days), unit, discount, now, account, days); err != nil {
			t.Fatal(err)
		}
	}
	january := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	line("YEAR:2026:2", 950, 0, day(11, 3), january)
	line("YEAR:2026:2", -950, 0, january)
	// Another weekday, and another price of the same day: no charge of the credit.
	line("YEAR:2026:4", 950, 0, day(12, 3))
	line("YEAR:2026:4", -800, 0, january)
	months, err := billing.Months(ctx, pool, "meals")
	if err != nil || len(months) != 3 || months[2].New != 2 || months[1].New != 1 || months[0].New != 1 {
		t.Fatalf("the months: %v, %v", months, err)
	}
	if got := take(t, pool, day(11, 20)); len(got) != 2 || got[0].Amount+got[1].Amount != 950 || got[1].DebtorEmail != "mirjam@example.ch" {
		t.Errorf("November: %+v", got)
	}
	if got := take(t, pool, day(12, 1)); len(got) != 1 {
		t.Fatalf("December: %+v", got)
	}
	// Written while the charge was open, taken after it: without Mirjam's right it is still hers.
	line("YEAR:2026:4", -950, 0, day(12, 3))
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, leo); err != nil {
		t.Fatal(err)
	}
	open, err := billing.New(ctx, pool, billing.Selection{Feature: "meals", PaidOn: january}, january)
	if err != nil || len(open) != 1 || open[0].DebtorEmail != "mirjam@example.ch" || len(open[0].Payers) != 1 {
		t.Errorf("the credit of a charge that has left: %+v, %v", open, err)
	}
	if waiting, err := billing.New(ctx, pool, billing.Selection{Feature: "meals", UnpaidOn: january}, january); err != nil || len(waiting) != 1 || waiting[0].Unit != -800 {
		t.Errorf("without a payer: %+v, %v", waiting, err)
	}
	if got := take(t, pool, day(12, 20)); len(got) != 1 || got[0].DebtorEmail != "mirjam@example.ch" {
		t.Errorf("the credit taken: %+v", got)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT payer_emails FROM billable_lines WHERE account_key = 'YEAR:2026:4' AND unit_rappen = -950`).Scan(&stored); err != nil || stored != "mirjam@example.ch" {
		t.Errorf("who is credited stands on the line: %q, %v", stored, err)
	}
}

// The guardians with billing pay: two of them stand in one field, and one whose link has ended does not.
func TestLine_theGuardiansWhoPay(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	var student string
	if err := pool.QueryRow(ctx, `
		SELECT student_id::text FROM student_guardians WHERE valid_period @> '2026-11-03'::date
		GROUP BY student_id HAVING count(*) = 2 ORDER BY student_id LIMIT 1`).Scan(&student); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET billing = true WHERE student_id = $1::uuid`, student); err != nil {
		t.Fatal(err)
	}
	add(t, pool, "meals.subscription", "student_id", student, day(11, 3), 950)
	read := func(today time.Time) string {
		t.Helper()
		got, err := billing.New(ctx, pool, billing.Selection{Feature: "meals", Month: day(11, 3)}, today)
		if err != nil || len(got) != 1 {
			t.Fatalf("%v, %v", got, err)
		}
		return got[0].DebtorEmail
	}
	var both string
	if err := pool.QueryRow(ctx, `
		SELECT string_agg(u.email::text, '; ' ORDER BY u.last_name, u.first_name, u.user_id)
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id WHERE sg.student_id = $1::uuid`, student).Scan(&both); err != nil {
		t.Fatal(err)
	}
	if got := read(day(11, 3)); got != both {
		t.Errorf("both pay: %q, want %q", got, both)
	}
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-12-01') WHERE student_id = $1::uuid`, student); err != nil {
		t.Fatal(err)
	}
	if got := read(day(11, 30)); got != both {
		t.Errorf("on the last day of the links: %q, want %q", got, both)
	}
	if got := read(day(12, 1)); got != "" {
		t.Errorf("after every link has ended: %q", got)
	}
}

// Two exports at the same time: every line is in exactly one of them.
func TestTake_atTheSameTime(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	for i := range 20 {
		add(t, pool, "meals.guest", "cost_centre", "Verpflegung", day(11, 1+i), 950)
	}
	var wg sync.WaitGroup
	counts, errs := make([]int, 4), make([]error, 4)
	for i := range counts {
		wg.Go(func() {
			errs[i] = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				got, err := billing.Take(ctx, tx, now, billing.Selection{Feature: "meals", Month: day(11, 1)}, day(11, 1))
				counts[i] = len(got)
				return err
			})
		})
	}
	wg.Wait()
	sum := 0
	for i, n := range counts {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		sum += n
	}
	if sum != 20 {
		t.Errorf("20 lines left %d times: %v", sum, counts)
	}
}

func TestSink(t *testing.T) {
	var none *billing.Sink
	s := new(billing.Sink)
	if none.Invoiced() || s.Invoiced() {
		t.Error("nobody invoices yet")
	}
	if s.Invoice(); !s.Invoiced() {
		t.Error("finance invoices")
	}
}

func TestDatabaseGone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pool := testfx.NewPool(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	cancel()
	if _, err := billing.Months(ctx, tx, "meals"); err == nil {
		t.Error("Months")
	}
	if _, err := billing.New(ctx, tx, billing.Selection{Feature: "meals", Month: now}, now); err == nil {
		t.Error("New")
	}
	if _, err := billing.Take(ctx, tx, now, billing.Selection{Feature: "meals", Month: now}, now); err == nil {
		t.Error("Take")
	}
	if err := billing.Mark(ctx, tx, "x", nil); err == nil {
		t.Error("Mark")
	}
	if _, err := billing.Exported(ctx, tx, "x"); err == nil {
		t.Error("Exported")
	}
}

// What an invoice of finance needs: whose line it is, what is behind it, its billing period and the lines that correct each other; and the
// lines of one record or one period alone.
func TestTake_ofARecordAndAPeriod(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	one := func(sql string) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	lukas := one(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	const a, b = "0198f000-0000-7000-8000-00000000000a", "0198f000-0000-7000-8000-00000000000b"
	for _, sql := range []string{
		`INSERT INTO billable_lines (kind, student_id, source_id, account_key, period_from, period_to, service_from, service_to, quantity, unit_rappen, amount_rappen, text, calculation, created_at, service_days)
		 VALUES ('meals.subscription', '` + leo + `', '` + a + `', 'MONTH:2026-11', '2026-11-01', '2026-11-30', '2026-11-03', '2026-11-05', 2, 950, 1900, 'x', 'x', '2026-11-01', '{2026-11-03,2026-11-05}'),
		        ('meals.subscription', '` + leo + `', '` + a + `', 'MONTH:2026-12', '2026-12-01', '2026-12-31', '2026-12-01', '2026-12-01', 1, 950, 950, 'x', 'x', '2026-11-01', NULL),
		        ('meals.subscription', '` + leo + `', '` + b + `', 'MONTH:2026-11', '2026-11-01', '2026-11-30', '2026-11-10', '2026-11-10', 1, 950, 950, 'x', 'x', '2026-11-01', NULL)`,
		`INSERT INTO billable_lines (kind, debtor_user_id, period_from, period_to, service_from, service_to, quantity, unit_rappen, amount_rappen, text, calculation, created_at)
		 VALUES ('meals.staff', '` + lukas + `', '2026-11-17', '2026-11-17', '2026-11-17', '2026-11-17', 1, 475, 475, 'x', 'x', '2026-11-01')`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE billable_lines SET service_days = '{2026-12-01,2026-12-02}' WHERE period_from = '2026-12-01'`); err == nil {
		t.Error("two days for one meal")
	}
	open := func(s billing.Selection) []billing.Line {
		t.Helper()
		s.Feature = "meals"
		got, err := billing.New(ctx, pool, s, day(11, 20))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if n := len(open(billing.Selection{})); n != 4 {
		t.Errorf("%d lines in all", n)
	}
	if n := len(open(billing.Selection{SourceID: a})); n != 2 {
		t.Errorf("%d lines of the first record", n)
	}
	if n := len(open(billing.Selection{PeriodFrom: day(11, 1), PeriodTo: day(11, 30)})); n != 3 {
		t.Errorf("%d lines of November", n)
	}
	november := billing.Selection{Feature: "meals", SourceID: a, PeriodFrom: day(11, 1), PeriodTo: day(11, 30)}
	var got []billing.Line
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		got, err = billing.Take(ctx, tx, now, november, day(11, 20))
		return
	}); err != nil || len(got) != 1 {
		t.Fatalf("taken: %v, %v", got, err)
	}
	if l := got[0]; len(l.Days) != 2 || len(l.Payers) != 1 || l.StudentID != leo || l.DebtorID != "" || l.SourceID != a || l.Account != "MONTH:2026-11" || !l.PeriodFrom.Equal(day(11, 1)) || !l.PeriodTo.Equal(day(11, 30)) || l.Amount != 1900 {
		t.Errorf("the line: %+v", l)
	}
	left := open(billing.Selection{})
	if len(left) != 3 {
		t.Errorf("%d lines are left", len(left))
	}
	for _, l := range left {
		if l.Kind == "meals.staff" && (l.DebtorID != lukas || l.StudentID != "" || l.Account != "") {
			t.Errorf("the staff meal: %+v", l)
		}
	}
}

// Lines that nobody pays wait, and the file of an export can be made again from the lines it took.
func TestSelection_whoPaysAndWhatAnExportTook(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	one := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	add(t, pool, "meals.subscription", "student_id", leo, day(11, 3), 950)
	add(t, pool, "meals.guest", "cost_centre", "Verpflegung", day(11, 3), 950)
	count := func(s billing.Selection) int {
		t.Helper()
		s.Feature = "meals"
		got, err := billing.New(ctx, pool, s, day(11, 20))
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if a, b := count(billing.Selection{PaidOn: day(11, 20)}), count(billing.Selection{UnpaidOn: day(11, 20)}); a != 2 || b != 0 {
		t.Errorf("Mirjam pays: %d and %d", a, b)
	}
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, leo); err != nil {
		t.Fatal(err)
	}
	if a, b := count(billing.Selection{PaidOn: day(11, 20)}), count(billing.Selection{UnpaidOn: day(11, 20)}); a != 1 || b != 1 {
		t.Errorf("nobody pays for Leo: %d and %d", a, b)
	}
	if n := count(billing.Selection{IDs: []string{}}); n != 0 {
		t.Errorf("no line asked for, %d given", n)
	}
	export := one(`INSERT INTO export_runs (kind, subject_label, row_count, exported_at) VALUES ('MEAL_LINES_CSV', '2026-11', 1, $1) RETURNING export_id::text`, now)
	var taken []billing.Line
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		if taken, err = billing.Take(ctx, tx, now, billing.Selection{Feature: "meals", PaidOn: day(11, 20)}, day(11, 20)); err != nil {
			return err
		}
		return billing.Mark(ctx, tx, export, taken)
	}); err != nil || len(taken) != 1 {
		t.Fatalf("taken: %v, %v", taken, err)
	}
	if again, err := billing.Exported(ctx, pool, export); err != nil || !reflect.DeepEqual(again, taken) {
		t.Errorf("made again: %v, %v, want %v", again, err, taken)
	}
	// A line that nobody took belongs to no export.
	if _, err := pool.Exec(ctx, `UPDATE billable_lines SET export_id = $1::uuid WHERE consumed_at IS NULL`, export); err == nil {
		t.Error("an open line names an export")
	}
}

// Who paid a line stays on it when the rights change, and lines asked for by their IDs leave all or not at all.
func TestTake_keepsWhoPaidAndTakesAllOrNothing(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	add(t, pool, "meals.subscription", "student_id", leo, day(11, 3), 950)
	add(t, pool, "meals.single", "student_id", leo, day(11, 4), 950)
	all := billing.Selection{Feature: "meals", Month: day(11, 3)}
	lines, err := billing.New(ctx, pool, all, day(11, 20))
	if err != nil || len(lines) != 2 {
		t.Fatalf("%v, %v", lines, err)
	}
	take := func(s billing.Selection) (got []billing.Line, err error) {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
			got, err = billing.Take(ctx, tx, now, s, day(11, 20))
			return
		})
		return
	}
	first := all
	first.IDs = []string{lines[0].ID}
	got, err := take(first)
	if err != nil || len(got) != 1 || got[0].DebtorEmail != "mirjam@example.ch" || len(got[0].Payers) != 1 {
		t.Fatalf("taken: %v, %v", got, err)
	}
	both := all
	both.IDs = []string{lines[0].ID, lines[1].ID}
	if got, err := take(both); !errors.Is(err, billing.ErrGone) || got != nil {
		t.Errorf("one of two is gone: %v, %v", got, err)
	}
	if open, err := billing.New(ctx, pool, all, day(11, 20)); err != nil || len(open) != 1 {
		t.Errorf("after the refusal: %v, %v", open, err)
	}
	// Nobody pays any more: the taken line keeps Mirjam, the open one has nobody.
	if _, err := pool.Exec(ctx, `UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, leo); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT string_agg(coalesce(payer_emails, '-'), ' ' ORDER BY service_from) FROM billable_lines`).Scan(&stored); err != nil || stored != "mirjam@example.ch -" {
		t.Errorf("who paid: %q, %v", stored, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE billable_lines SET payer_emails = 'x' WHERE consumed_at IS NULL`); err == nil {
		t.Error("an address without its account")
	}
}
