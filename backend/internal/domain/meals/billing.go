package meals

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// What the lunch bills (REQ-CUST-OPS-004): the meals of a subscription in advance per billing period, as rows of core's
// billable_lines. ledger.go keeps the lines equal to what the days cost. A cancelled meal stays billed; only *Kulanz* credits it.

// The kinds of line the feature writes.
const (
	LineSubscription = "meals.subscription"
	LineAdjustment   = "meals.adjustment"
	LineGoodwill     = "meals.goodwill"
	LineSingle       = "meals.single"
)

// subscription is a row of meal_subscriptions.
type subscription struct {
	ID        string
	StudentID string
	Weekdays  Weekdays
	Menu      string
	Kind      string
	First     time.Time
	Last      *time.Time
	Site      string // "" in a school without sites
	Discount  int64  // the reduction in hundredths of a percent
	Reason    string // of the reduction
	// Unconfirmed: the weekdays come from an import that knew only their number.
	Unconfirmed bool
	// Chosen: staff or the import chose the site; every other subscription follows the student's class.
	Chosen bool
	// End is the end of the lunch that somebody set; the last day is at most this one, and earlier where the subscription ends by itself.
	End *time.Time
}

// span is the subscription's days, bounded by to when it goes on.
func (s subscription) span(to time.Time) Span {
	if s.Last != nil && s.Last.Before(to) {
		to = *s.Last
	}
	return Span{s.First, to}
}

// child is what decides the meal days of one student.
type child struct {
	calendar Calendar
	enrolled []Span
	served   func(site string, d time.Time) Weekdays
}

// eats reports whether the subscription has a meal for the student on the day.
func (c child) eats(s subscription, d time.Time) bool {
	return s.span(d).Holds(d) && s.Weekdays.Has(d) && c.lunch(s.Site, d)
}

// lunch reports whether the site serves lunch on the day and the student is at school.
func (c child) lunch(site string, d time.Time) bool {
	return c.served(site, d).Has(d) && c.calendar.SchoolDay(d) && c.attends(d)
}

func (c child) attends(d time.Time) bool {
	for _, e := range c.enrolled {
		if e.Holds(d) {
			return true
		}
	}
	return false
}

// days are the meal days of the subscription in the period.
func (c child) days(s subscription, p Span) []time.Time {
	var out []time.Time
	for d := p.From; !d.After(p.To); d = d.AddDate(0, 0, 1) {
		if c.eats(s, d) {
			out = append(out, d)
		}
	}
	return out
}

// payer is who paid a line that was exported or invoiced; Emails is empty while a line is open.
type payer struct {
	IDs    []string
	Emails string
}

// line is a row of billable_lines as the feature reads it.
type line struct {
	ID                     string
	Kind                   string
	SourceID               string
	Period, Service        Span
	Quantity, Full         int   // Full: the meals of the whole period where the line bills fewer, else 0
	Unit, Amount, Discount int64 // Discount in hundredths of a percent
	Consumed               bool
	Site, Text             string
	Account                string      // the key of the account in which lines correct each other
	Days                   []time.Time // the days it bills or credits, in order
	Payer                  payer       // who paid a line that has left, and who gets its credit
}

const lineColumns = `line_id::text, kind, coalesce(source_id::text, ''), period_from, period_to, service_from, service_to, quantity,
	unit_rappen, amount_rappen, (discount_percent * 100)::bigint, consumed_at IS NOT NULL,
	coalesce(site_id::text, ''), text, coalesce(quantity_full, 0), coalesce(account_key, ''), coalesce(service_days, '{}'), coalesce(payer_user_ids, '{}')::text[], coalesce(payer_emails, '')`

func scanLine(r pgx.CollectableRow) (l line, err error) {
	err = r.Scan(&l.ID, &l.Kind, &l.SourceID, &l.Period.From, &l.Period.To, &l.Service.From, &l.Service.To, &l.Quantity, &l.Unit,
		&l.Amount, &l.Discount, &l.Consumed, &l.Site, &l.Text, &l.Full, &l.Account, &l.Days, &l.Payer.IDs, &l.Payer.Emails)
	return
}

// readLines reads the lunch lines of a student; lock is "" or " FOR UPDATE".
func readLines(ctx context.Context, db querier, studentID, lock string) ([]line, error) {
	rows, err := db.Query(ctx, `SELECT `+lineColumns+` FROM billable_lines WHERE student_id = $1::uuid AND kind LIKE 'meals.%' ORDER BY line_id`+lock, studentID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLine)
}

// newLine is a line to write.
type newLine struct {
	line
	studentID, debtor, costCentre string // one of the three
	actor                         string
	text                          string
	calc                          string
}

func insertLine(ctx context.Context, tx pgx.Tx, now time.Time, n newLine) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO billable_lines (kind, student_id, source_id, period_from, period_to, service_from, service_to, quantity,
		                            unit_rappen, discount_percent, amount_rappen, text, calculation, created_by, created_at, site_id, quantity_full, debtor_user_id, cost_centre, account_key, service_days, payer_user_ids, payer_emails)
		VALUES ($1, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $10::bigint / 100.0, $11, $12, $13, NULLIF($14, '')::uuid, $15, NULLIF($16, '')::uuid, NULLIF($17, 0), NULLIF($18, '')::uuid, NULLIF($19, ''), NULLIF($20, ''), $21, CASE WHEN $23 <> '' THEN $22::uuid[] END, NULLIF($23, ''))
		RETURNING line_id::text`,
		n.Kind, n.studentID, n.SourceID, n.Period.From, n.Period.To, n.Service.From, n.Service.To, n.Quantity, n.Unit, n.Discount,
		n.Amount, n.text, n.calc, n.actor, now, n.Site, n.Full, n.debtor, n.costCentre, n.Account, n.Days, n.Payer.IDs, n.Payer.Emails).Scan(&id)
	return id, err
}

// dropLine removes a line that nobody exported or invoiced yet; any other stays and gets a credit over the same amount.
func dropLine(ctx context.Context, tx pgx.Tx, now time.Time, id, actor string) error {
	if id == "" {
		return nil
	}
	gone, err := tx.Exec(ctx, `DELETE FROM billable_lines WHERE line_id = $1::uuid AND consumed_at IS NULL`, id)
	if err != nil || gone.RowsAffected() > 0 {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO billable_lines (kind, student_id, debtor_user_id, cost_centre, site_id, source_id, period_from, period_to, service_from, service_to,
		                            quantity, unit_rappen, discount_percent, amount_rappen, text, calculation, created_by, created_at, payer_user_ids, payer_emails)
		SELECT $2, student_id, debtor_user_id, cost_centre, site_id, source_id, period_from, period_to, service_from, service_to,
		       quantity, -unit_rappen, discount_percent, -amount_rappen, replace($3, '{line}', text), replace(calculation, '× CHF', '× −CHF'), NULLIF($4, '')::uuid, $5, payer_user_ids, payer_emails
		FROM billable_lines WHERE line_id = $1::uuid`, id, LineAdjustment, i18n.T(i18n.DeCH, i18n.MealBillFewer, nil), actor, now)
	return err
}

// yearNow is the school year of today, or the last one before it; zero before the first one.
func (c child) yearNow(today time.Time) (out Span) {
	for _, y := range c.calendar.Years {
		if !y.From.After(today) {
			out = y
		}
	}
	return out
}

// floor is the first day settle still touches: the one after the school year before the running one, not the first day of the running one, which may
// have moved past what was billed. It is zero without a year before.
func (c child) floor(today time.Time) (out time.Time) {
	from := c.yearNow(today).From
	for _, y := range c.calendar.Years {
		if y.To.Before(from) {
			out = y.To.AddDate(0, 0, 1)
		}
	}
	return out
}

// billText is the text of an account on an invoice, in the school's language: "Mittagstisch Dienstag bis Weihnachten".
func billText(a account, span Span) string {
	switch a.Kind {
	case accountDay:
		return i18n.T(i18n.DeCH, i18n.MealBillSingle, nil)
	case PeriodMonth, accountFlat:
		text := i18n.MealBillMonth
		if a.Kind == accountFlat {
			text = i18n.MealBillFlat
		}
		return i18n.T(i18n.DeCH, text, map[string]string{"year": strconv.Itoa(span.From.Year()), "month": i18n.T(i18n.DeCH, i18n.MealMonth(int(span.From.Month())), nil)})
	case PeriodQuarter:
		return i18n.T(i18n.DeCH, i18n.MealBillQuarter, map[string]string{"year": strconv.Itoa(span.From.Year()), "quarter": strconv.Itoa((int(span.From.Month())-1)/3 + 1)})
	}
	text := map[string]i18n.Key{PeriodYear: i18n.MealBillYear, PeriodChristmas: i18n.MealBillChristmas, PeriodEaster: i18n.MealBillEaster}[a.Kind]
	return i18n.T(i18n.DeCH, text, map[string]string{"year": strconv.Itoa(span.From.Year()), "day": i18n.T(i18n.DeCH, i18n.MealWeekday(a.Weekday), nil)})
}

// calculation is how a line came about: "03.11.2026–15.12.2026 · 7 × CHF 9.50".
func calculation(l line) string {
	from, to := l.Service.From.Format("02.01.2006"), l.Service.To.Format("02.01.2006")
	if from != to {
		from += "–" + to
	}
	text := fmt.Sprintf("%s · ", from)
	if l.Full > 0 {
		text += i18n.T(i18n.DeCH, i18n.MealBillOf, map[string]string{"n": strconv.Itoa(l.part()), "m": strconv.Itoa(l.Full)}) + " · "
	}
	text += fmt.Sprintf("%d × %s", l.Quantity, CHF(l.Unit))
	if l.Discount > 0 {
		text += " · " + i18n.T(i18n.DeCH, i18n.MealBillReduction, map[string]string{"percent": Percent(l.Discount), "amount": CHF(l.taken())})
	}
	return text
}

// part is the n of "n of m meals": what the line bills, or on a credit what remains.
func (l line) part() int {
	if l.Unit < 0 {
		return l.Full - l.Quantity
	}
	return l.Quantity
}

// taken is what the reduction takes off the line: negative on a charge.
func (l line) taken() int64 { return l.Amount - int64(l.Quantity)*l.Unit }

// Percent writes hundredths of a percent: "12", "7.5".
func Percent(hundredths int64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100), "0"), ".")
}

// CHF writes an amount of Rappen as "CHF 66.50", a credit as "−CHF 9.50".
func CHF(rappen int64) string {
	sign := ""
	if rappen < 0 {
		sign, rappen = "−", -rappen
	}
	return fmt.Sprintf("%sCHF %d.%02d", sign, rappen/100, rappen%100)
}

// weekdayList names weekdays for the audit trail: "2,4".
func weekdayList(w Weekdays) string {
	parts := []string{}
	for _, d := range w.List() {
		parts = append(parts, strconv.Itoa(int(d)))
	}
	return strings.Join(parts, ",")
}
