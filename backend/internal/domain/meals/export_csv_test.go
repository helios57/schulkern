package meals_test

import (
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The lunch lines for the school's own accounting (slice 3A.6; UJ-03.E11).

func (l *lunch) export(address, idempotency, reason string) (*mealsv1.ExportMealLinesResponse, error) {
	return meals.MealBillingService{Service: l.svc}.ExportMealLines(l.as(address), &mealsv1.ExportMealLinesRequest{IdempotencyKey: idempotency, Month: day(2026, 11, 1), OverrideReason: reason})
}

// november are the lines of the journey: Leo's subscription from 3 November, his Thursday waived, and Lukas with a guest at Lernwil.
func (l *lunch) november() {
	l.t.Helper()
	_, lernwil := l.sites()
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
	l.clock.Set(at(2026, 11, 12, 8, 30))
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 12)); err != nil {
		l.t.Fatal(err)
	}
	if err := l.waive(l.as(thomas), day(2026, 11, 12), "krank"); err != nil {
		l.t.Fatal(err)
	}
	if _, err := l.book(lukas, 17, lernwil, veg, veg); err != nil {
		l.t.Fatal(err)
	}
}

func TestExport_eachLineOnce(t *testing.T) {
	l := newLunch(t)
	l.november()
	svc := meals.MealBillingService{Service: l.svc}
	view := func() *mealsv1.GetMealExportResponse {
		t.Helper()
		out, err := svc.GetMealExport(l.as(thomas), &mealsv1.GetMealExportRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if v := view(); v.NewLines != 5 || v.Month.GetMonth() != 11 || v.MissingExternalIds != 0 || len(v.Months) != 1 || len(v.History) != 0 {
		t.Fatalf("before: %v", v)
	}

	k := key()
	first, err := l.export(thomas, k, "")
	if err != nil || first.Rows != 5 || first.FileName != "mittagstisch-2026-11.csv" {
		t.Fatalf("the first export: %v, %v", first, err)
	}
	leoID, lukasID := l.one(`SELECT external_id FROM students WHERE student_id = $1::uuid`, l.leo), l.one(`SELECT external_id FROM users WHERE email = $1`, lukas)
	rows := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(first.Data), "\xef\xbb\xbf")), "\n")
	if len(rows) != 6 || !strings.HasPrefix(rows[0], "line_id,kind,external_id,debtor_email,cost_centre,site,service_from,") {
		t.Fatalf("the file:\n%s", strings.Join(rows, "\n"))
	}
	count := func(parts ...string) (n int) {
		for _, r := range rows[1:] {
			all := true
			for _, p := range parts {
				all = all && strings.Contains(r, p)
			}
			if all {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		name  string
		parts []string
		n     int
	}{
		{"Leo's Tuesday and Thursday", []string{",meals.subscription," + leoID + "," + mirjam + ",,"}, 2},
		{"the credit as a plain number", []string{",meals.goodwill," + leoID + "," + mirjam + ",,", ",2026-11-12,2026-11-12,1,-9.50,0.00,-9.50,CHF,"}, 1},
		{"Lukas pays himself", []string{",meals.staff," + lukasID + "," + lukas + ",,Lernwil,", ",4.75,CHF,"}, 1},
		{"the guest on the cost centre", []string{",meals.guest,,,Verpflegung,Lernwil,", ",9.50,CHF,"}, 1},
	} {
		if got := count(c.parts...); got != c.n {
			t.Errorf("%s: %d rows, want %d in\n%s", c.name, got, c.n, strings.Join(rows, "\n"))
		}
	}
	if left := l.one(`SELECT count(*)::text FROM billable_lines WHERE consumed_at IS NULL`); left != "0" {
		t.Errorf("%s lines are not marked", left)
	}

	// A lost answer: the same key returns the same file. A new export has no line, only the header.
	if again, err := l.export(thomas, k, ""); err != nil || string(again.Data) != string(first.Data) {
		t.Errorf("the same key: %v, %v", again, err)
	}
	second, err := l.export(thomas, key(), "")
	if err != nil || second.Rows != 0 || strings.Count(string(second.Data), "\n") != 1 {
		t.Errorf("the second export: %v, %v", second, err)
	}
	v := view()
	if v.NewLines != 0 || len(v.History) != 2 || v.History[0].Rows != 0 || v.History[1].Rows != 5 || v.History[1].Month.GetMonth() != 11 || v.History[1].ByName != "Thomas Frei" {
		t.Errorf("afterwards: %v", v)
	}
	if got := l.one(`SELECT string_agg(after_value, ' / ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'MEAL_LINES_EXPORTED'`); got !=
		"month=2026-11; rows=5; missing=0 / month=2026-11; rows=0; missing=0" {
		t.Errorf("the audit trail: %s", got)
	}

	// A correction after the export is a new line of its month.
	l.clock.Set(at(2026, 11, 19, 8, 30))
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 19)); err != nil {
		t.Fatal(err)
	}
	if err := l.waive(l.as(thomas), day(2026, 11, 19), "krank"); err != nil {
		t.Fatal(err)
	}
	if third, err := l.export(andrea, key(), ""); err != nil || third.Rows != 1 {
		t.Errorf("the correction: %v, %v", third, err)
	}
}

func TestExport_withoutExternalID(t *testing.T) {
	l := newLunch(t)
	l.november()
	l.exec(`UPDATE students SET external_id = NULL, external_source = NULL WHERE student_id = $1::uuid`, l.leo)
	svc := meals.MealBillingService{Service: l.svc}
	if v, err := svc.GetMealExport(l.as(thomas), &mealsv1.GetMealExportRequest{Month: day(2026, 11, 20)}); err != nil || v.MissingExternalIds != 3 {
		t.Errorf("Leo's three lines: %v, %v", v, err)
	}
	_, err := l.export(thomas, key(), " ")
	want(t, "no reason", err, codes.FailedPrecondition, "missing_external_id")
	if left := l.one(`SELECT count(*)::text FROM billable_lines WHERE consumed_at IS NOT NULL`); left != "0" {
		t.Errorf("a refused export marked %s lines", left)
	}
	if out, err := l.export(thomas, key(), "Die Buchhaltung ordnet sie zu."); err != nil || out.Rows != 5 {
		t.Errorf("with a reason: %v, %v", out, err)
	}
	if got := l.one(`SELECT override::text || ' ' || override_reason FROM export_runs`); got != "true Die Buchhaltung ordnet sie zu." {
		t.Errorf("the history: %s", got)
	}
}

func TestExport_refusals(t *testing.T) {
	l := newLunch(t)
	svc := meals.MealBillingService{Service: l.svc}
	ctx := l.as(thomas)
	// The current month is on offer although nothing is billed, and any month can be asked for.
	if v, err := svc.GetMealExport(ctx, &mealsv1.GetMealExportRequest{}); err != nil || v.Month.GetMonth() != 11 || len(v.Months) != 1 {
		t.Errorf("no line yet: %v, %v", v, err)
	}
	l.november()
	if v, err := svc.GetMealExport(ctx, &mealsv1.GetMealExportRequest{Month: day(2026, 12, 3)}); err != nil || len(v.Months) != 2 || v.Months[0].GetMonth() != 12 || v.NewLines != 0 {
		t.Errorf("December: %v, %v", v, err)
	}
	_, err := svc.GetMealExport(ctx, &mealsv1.GetMealExportRequest{Month: day(2026, 13, 1)})
	want(t, "no month", err, codes.InvalidArgument, "month")
	_, err = svc.ExportMealLines(ctx, &mealsv1.ExportMealLinesRequest{IdempotencyKey: key()})
	want(t, "no month to export", err, codes.InvalidArgument, "month")
	_, err = l.export(thomas, "x", "")
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	_, err = l.export(thomas, key(), strings.Repeat("x", 501))
	want(t, "a long reason", err, codes.InvalidArgument, "override_reason")
	_, err = svc.ExportMealLines(t.Context(), &mealsv1.ExportMealLinesRequest{})
	want(t, "nobody", err, codes.Unauthenticated, "no session")

	// With finance the lines go into its invoices.
	svc.Sink = new(billing.Sink)
	svc.Sink.Invoice()
	_, err = svc.GetMealExport(ctx, &mealsv1.GetMealExportRequest{})
	want(t, "the card with finance", err, codes.FailedPrecondition, "invoiced")
	_, err = svc.ExportMealLines(ctx, &mealsv1.ExportMealLinesRequest{IdempotencyKey: key(), Month: day(2026, 11, 1)})
	want(t, "the file with finance", err, codes.FailedPrecondition, "invoiced")
}

func TestExport_atTheSameTime(t *testing.T) {
	l := newLunch(t)
	l.november()
	var wg sync.WaitGroup
	rows := make([]int32, 3)
	for i := range rows {
		wg.Go(func() {
			out, err := l.export(thomas, key(), "")
			if err != nil {
				t.Error(err)
				return
			}
			rows[i] = out.Rows
		})
	}
	wg.Wait()
	if rows[0]+rows[1]+rows[2] != 5 {
		t.Errorf("the five lines left as %v", rows)
	}
}

// A month that is larger than one file leaves in parts, each line once; the answer keeps no file, which is made again from its lines.
func TestExport_inPartsAndMadeAgain(t *testing.T) {
	l := newLunch(t)
	l.november()
	defer meals.SetMaxExport(700)()
	seen := map[string]int{}
	left := int32(5)
	for n := 0; left > 0; n++ {
		if n > 5 {
			t.Fatal("the parts do not end")
		}
		k := key()
		part, err := l.export(thomas, k, "")
		if err != nil || part.Rows == 0 || part.Remaining != left-part.Rows {
			t.Fatalf("part %d: %d rows, %d remain, %v", n, part.GetRows(), part.GetRemaining(), err)
		}
		left = part.Remaining
		for _, r := range strings.Split(strings.TrimSpace(string(part.Data)), "\n")[1:] {
			seen[strings.Split(r, ",")[0]]++
		}
		if stored := l.one(`SELECT position('line_id' IN encode(response, 'escape'))::text || ' ' || (length(response) < 200)::text FROM processed_commands WHERE idempotency_key = $1::uuid`, k); stored != "0 true" {
			t.Errorf("the stored answer holds the file: %s", stored)
		}
		if again, err := l.export(thomas, k, ""); err != nil || string(again.Data) != string(part.Data) || again.Remaining != part.Remaining {
			t.Errorf("part %d again: %v", n, err)
		}
	}
	if len(seen) != 5 {
		t.Errorf("%d lines left, want 5", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("line %s left %d times", id, n)
		}
	}
}

// A line that nobody pays is named before the export and stays until somebody does.
func TestExport_withoutAPayer(t *testing.T) {
	l := newLunch(t)
	l.november()
	l.exec(`UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, l.leo)
	svc := meals.MealBillingService{Service: l.svc}
	view, err := svc.GetMealExport(l.as(thomas), &mealsv1.GetMealExportRequest{Month: day(2026, 11, 1)})
	if err != nil || view.NewLines != 2 || view.LinesWithoutPayer != 3 || len(view.WithoutPayer) != 1 || view.WithoutPayer[0] != "Leo Keller" {
		t.Errorf("before: %v, %v", view, err)
	}
	if file, err := l.export(thomas, key(), ""); err != nil || file.Rows != 2 {
		t.Errorf("the file: %v, %v", file, err)
	}
	if n := l.one(`SELECT count(*)::text FROM billable_lines WHERE consumed_at IS NULL AND student_id = $1::uuid`, l.leo); n != "3" {
		t.Errorf("%s lines of Leo wait, want 3", n)
	}
	l.exec(`UPDATE student_guardians SET billing = true WHERE student_id = $1::uuid`, l.leo)
	if file, err := l.export(thomas, key(), ""); err != nil || file.Rows != 3 {
		t.Errorf("once somebody pays: %v, %v", file, err)
	}
}
