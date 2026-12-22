package meals

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/billing"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The lunch lines for the school's own accounting (slice 3A.6; REQ-CUST-OPS-004, REQ-TECH-SYS-011; UJ-03.E11): every line leaves once.

const (
	exportHistory = 20
	monthLayout   = "2006-01"
)

// maxExport keeps a file, and with it the answer, below the 256 KiB of one message.
var maxExport = 200 << 10

// exportHeader are the columns of the file, fixed and in English like every CSV of core.
var exportHeader = []string{"line_id", "kind", adapters.IDColumn, "debtor_email", "cost_centre", "site", "service_from", "service_to",
	"quantity", "unit_price", "discount_percent", "amount", "currency", "text", "calculation"}

// MealBillingService implements MealBillingService.
type MealBillingService struct {
	mealsv1.UnimplementedMealBillingServiceServer
	*Service
	// Sink says whether finance turns the lines into invoices; then no file takes them.
	Sink *billing.Sink
}

func missingID(l billing.Line) bool { return l.ExternalID == "" && l.CostCentre == "" }

func countMissing(lines []billing.Line) (n int) {
	for _, l := range lines {
		if missingID(l) {
			n++
		}
	}
	return n
}

// GetMealExport returns the months, the new lines of one and the history.
func (s MealBillingService) GetMealExport(ctx context.Context, req *mealsv1.GetMealExportRequest) (*mealsv1.GetMealExportResponse, error) {
	if s.Sink.Invoiced() {
		return nil, refused("invoiced")
	}
	var month time.Time
	if req.GetMonth() != nil {
		var ok bool
		if month, ok = parseDay(req.GetMonth()); !ok {
			return nil, invalid("month")
		}
	}
	out := &mealsv1.GetMealExportResponse{}
	err := s.read(ctx, "reading the lines for the accounting", func(tx pgx.Tx, now time.Time) error {
		months, err := billing.Months(ctx, tx, Name)
		if err != nil {
			return err
		}
		today := dayOf(now)
		if month.IsZero() {
			month = today
			if i := slices.IndexFunc(months, func(m billing.Month) bool { return m.New > 0 }); i >= 0 {
				month = months[i].First
			}
		}
		month = date(month.Year(), month.Month(), 1)
		i := slices.IndexFunc(months, func(m billing.Month) bool { return !m.First.After(month) })
		switch {
		case i < 0:
			months = append(months, billing.Month{First: month})
		case !months[i].First.Equal(month):
			months = slices.Insert(months, i, billing.Month{First: month})
		}
		for _, m := range months {
			out.Months = append(out.Months, wireDay(m.First))
		}
		lines, err := billing.New(ctx, tx, billing.Selection{Feature: Name, Month: month, PaidOn: today}, today)
		if err != nil {
			return err
		}
		// A line that nobody pays does not leave: the accounting could not book it.
		waiting, err := billing.New(ctx, tx, billing.Selection{Feature: Name, Month: month, UnpaidOn: today}, today)
		if err != nil {
			return err
		}
		if out.WithoutPayer, err = childrenOf(ctx, tx, waiting); err != nil {
			return err
		}
		out.Month, out.NewLines, out.MissingExternalIds = wireDay(month), int32(len(lines)), int32(countMissing(lines))
		out.LinesWithoutPayer = int32(len(waiting))
		runs, err := adapters.ExportHistory(ctx, tx, exportHistory, adapters.ExportMealLinesCSV)
		if err != nil {
			return err
		}
		for _, r := range runs {
			of, err := time.Parse(monthLayout, r.Label)
			if err != nil {
				return err
			}
			out.History = append(out.History, &mealsv1.MealExportRun{Id: r.ID, Month: wireDay(of), ByName: r.ByName, At: timestamppb.New(r.At),
				Rows: int32(r.Rows), Override: r.Override})
		}
		return nil
	})
	return out, err
}

// ExportMealLines takes the new lines of a month into a CSV, marks them exported and records the export.
func (s MealBillingService) ExportMealLines(ctx context.Context, req *mealsv1.ExportMealLinesRequest) (*mealsv1.ExportMealLinesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.Sink.Invoiced() {
		return nil, refused("invoiced")
	}
	month, ok := parseDay(req.GetMonth())
	if !ok {
		return nil, invalid("month")
	}
	reason, err := text("override_reason", req.GetOverrideReason())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.ExportMealLinesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ExportMealLines", out, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		open, err := billing.Hold(ctx, tx, billing.Selection{Feature: Name, Month: month, PaidOn: today}, today)
		if err != nil {
			return err
		}
		// A month that is larger than one message leaves in parts: the next click takes the rest.
		part, err := fitting(open)
		if err != nil {
			return err
		}
		ids := make([]string, part)
		for i := range ids {
			ids[i] = open[i].ID
		}
		lines, err := billing.Take(ctx, tx, now, billing.Selection{Feature: Name, Month: month, PaidOn: today, IDs: ids}, today)
		if err != nil {
			return err
		}
		missing := countMissing(lines)
		override := missing > 0
		switch {
		case override && reason == "":
			return refused("missing_external_id")
		case !override:
			reason = ""
		}
		label := month.Format(monthLayout)
		id, err := adapters.RecordExportID(ctx, tx, now, adapters.ExportRun{Kind: adapters.ExportMealLinesCSV, Label: label, Rows: len(lines),
			By: p.UserID, Override: override, Reason: reason})
		if err != nil {
			return err
		}
		if err := billing.Mark(ctx, tx, id, lines); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealLinesExported,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "meal_lines",
			After: fmt.Sprintf("month=%s; rows=%d; missing=%d", label, len(lines), missing), Reason: reason, Override: override}); err != nil {
			return err
		}
		// The stored answer names the export; the file with its personal data is made from the lines, now and for a repeated call.
		out.ExportId, out.Rows, out.Remaining = id, int32(len(lines)), int32(len(open)-part)
		return nil
	}, func(pgx.Tx, time.Time, time.Time) error { return nil })

	if err != nil {
		return nil, err
	}
	err = s.read(ctx, "writing the file of an export", func(tx pgx.Tx, _ time.Time) error {
		lines, err := billing.Exported(ctx, tx, out.ExportId)
		if err != nil {
			return err
		}
		out.FileName, out.ContentType = "mittagstisch-"+month.Format(monthLayout)+".csv", "text/csv; charset=utf-8"
		out.Data, err = csvOf(lines)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func csvOf(lines []billing.Line) ([]byte, error) {
	return adapters.WriteCSV(exportHeader, exportRows(lines), "unit_price", "discount_percent", "amount")
}

// fitting is how many of the lines fit into one file, at least one.
func fitting(lines []billing.Line) (int, error) {
	for n := len(lines); ; n = n * 9 / 10 {
		data, err := csvOf(lines[:n])
		if err != nil || len(data) <= maxExport || n <= 1 {
			return n, err
		}
	}
}

// childrenOf are the names of the students of the lines, each once.
func childrenOf(ctx context.Context, db querier, lines []billing.Line) ([]string, error) {
	var students []string
	for _, l := range lines {
		students = append(students, l.StudentID)
	}
	rows, err := db.Query(ctx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY last_name, first_name, student_id`, students)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func exportRows(lines []billing.Line) [][]string {
	rows := make([][]string, len(lines))
	for i, l := range lines {
		rows[i] = []string{l.ID, l.Kind, l.ExternalID, l.DebtorEmail, l.CostCentre, l.Site, l.From.Format(time.DateOnly), l.To.Format(time.DateOnly),
			strconv.Itoa(l.Quantity), hundredths(l.Unit), hundredths(l.Discount), hundredths(l.Amount), "CHF", l.Text, l.Calculation}
	}
	return rows
}

// hundredths writes Rappen as francs, and hundredths of a percent as percent: 950 → "9.50".
func hundredths(n int64) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}
