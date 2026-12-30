package meals

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// What the lunch bills (REQ-CUST-OPS-004), as rows of core's billable_lines. A month with a subscription costs the flat rate, a single day outside of one
// the price of a single meal. A command changes facts (subscriptions, single days, amounts, weekdays, the calendar), and what is billed follows from
// them alone, whatever the order in which they came about. Lines belong to an account, a month or a single day, that bills one line at a time: settle
// writes it when it is due and takes it back when it is not. A line that was exported or invoiced is never touched: a single day gets a credit, a month stays.

// The kinds of line the feature writes.
const (
	LineSubscription = "meals.subscription"
	LineAdjustment   = "meals.adjustment"
	LineGoodwill     = "meals.goodwill"
	LineSingle       = "meals.single"
)

// The kinds of account: a month at the flat rate ("FLAT:2027-02") and a single meal ("DAY:2027-02-03").
const (
	accountFlat = "FLAT"
	accountDay  = "DAY"
)

// subscription is a row of meal_subscriptions; it goes on until somebody ends it or the next one begins.
type subscription struct {
	ID        string
	StudentID string
	Weekdays  Weekdays
	Menu      string
	First     time.Time
	Last      *time.Time
	Site      string // "" in a school without sites
	// Chosen: staff chose the site; every other subscription follows the student's class.
	Chosen bool
	// End is the end of the lunch that somebody set; the last day is at most this one, and earlier where another subscription follows.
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

// eats reports whether the subscription gives the student a meal on the day.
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

// payer is who paid a line that was exported or invoiced; Emails is empty while a line is open.
type payer struct {
	IDs    []string
	Emails string
}

// line is a row of billable_lines as the feature reads it.
type line struct {
	ID       string
	Kind     string
	SourceID string
	Period   Span
	Day      time.Time // of a month its first meal day
	Amount   int64     // Rappen, negative on a credit
	Consumed bool
	Site     string
	Account  string // the key of the account
}

const lineColumns = `line_id::text, kind, coalesce(source_id::text, ''), period_from, period_to, service_from, amount_rappen, consumed_at IS NOT NULL,
	coalesce(site_id::text, ''), coalesce(account_key, '')`

func scanLine(r pgx.CollectableRow) (l line, err error) {
	err = r.Scan(&l.ID, &l.Kind, &l.SourceID, &l.Period.From, &l.Period.To, &l.Day, &l.Amount, &l.Consumed, &l.Site, &l.Account)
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
	text                          string
	weekdays                      int // of a month: how many it was billed for
}

func insertLine(ctx context.Context, tx pgx.Tx, now time.Time, n newLine, actor string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO billable_lines (kind, student_id, source_id, period_from, period_to, service_from, service_to, service_days, quantity,
		                            unit_rappen, amount_rappen, text, calculation, created_by, created_at, site_id, debtor_user_id, cost_centre, account_key)
		VALUES ($1, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $6, ARRAY[$6::date], 1, $7, $7, $8, $9, NULLIF($10, '')::uuid, $11, NULLIF($12, '')::uuid,
		        NULLIF($13, '')::uuid, NULLIF($14, ''), NULLIF($15, ''))`,
		n.Kind, n.studentID, n.SourceID, n.Period.From, n.Period.To, n.Day, n.Amount, n.text, n.calculation(), actor, now, n.Site, n.debtor, n.costCentre, n.Account)
	return err
}

// dropLine takes a line back: one that nobody exported or invoiced yet goes, any other stays and gets a credit over the same amount.
func dropLine(ctx context.Context, tx pgx.Tx, now time.Time, id, actor string) error {
	gone, err := tx.Exec(ctx, `DELETE FROM billable_lines WHERE line_id = $1::uuid AND consumed_at IS NULL`, id)
	if err != nil || gone.RowsAffected() > 0 {
		return err
	}
	return creditLine(ctx, tx, now, id, LineAdjustment, i18n.T(i18n.DeCH, i18n.MealBillFewer, nil), actor)
}

// creditLine writes the credit of a line, for whoever paid it; {line} in the text is the text of the line.
func creditLine(ctx context.Context, tx pgx.Tx, now time.Time, id, kind, text, actor string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO billable_lines (kind, student_id, debtor_user_id, cost_centre, site_id, source_id, period_from, period_to, service_from, service_to, service_days, account_key,
		                            quantity, unit_rappen, discount_percent, amount_rappen, text, calculation, created_by, created_at, payer_user_ids, payer_emails)
		SELECT $2, student_id, debtor_user_id, cost_centre, site_id, source_id, period_from, period_to, service_from, service_to, service_days, account_key,
		       quantity, -unit_rappen, discount_percent, -amount_rappen, replace($3, '{line}', text), replace(calculation, '× CHF', '× −CHF'), NULLIF($4, '')::uuid, $5, payer_user_ids, payer_emails
		FROM billable_lines WHERE line_id = $1::uuid`, id, kind, text, actor, now)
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

// calculation is how a line came about: "2 Wochentage · 03.11.2026 · 1 × CHF 75.00".
func (n newLine) calculation() string {
	text := n.Day.Format("02.01.2006") + " · 1 × " + CHF(n.Amount)
	switch n.weekdays {
	case 0:
		return text
	case 1:
		return i18n.T(i18n.DeCH, i18n.MealBillFlatDay, nil) + " · " + text
	}
	return i18n.T(i18n.DeCH, i18n.MealBillFlatDays, map[string]string{"n": strconv.Itoa(n.weekdays)}) + " · " + text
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

// account is a month at the flat rate or a single day.
type account struct {
	Kind string
	Days Span
}

func (a account) String() string {
	if a.Kind == accountFlat {
		return a.Kind + ":" + a.Days.From.Format("2006-01")
	}
	return a.Kind + ":" + iso(a.Days.From)
}

func flatAccount(d time.Time) account { return account{accountFlat, monthOf(d)} }

func dayAccount(d time.Time) account { return account{accountDay, Span{d, d}} }

// parseAccount reads the key of a line; ok is false for one that settle does not keep.
func parseAccount(key string) (account, bool) {
	kind, start, _ := strings.Cut(key, ":")
	switch kind {
	case accountFlat:
		d, err := time.Parse("2006-01", start)
		return flatAccount(d), err == nil
	case accountDay:
		d, err := time.Parse(time.DateOnly, start)
		return dayAccount(d), err == nil
	}
	return account{}, false
}

func isoWeekday(d time.Time) int { return (int(d.Weekday())+6)%7 + 1 }

// target is the line that the account should bill; nil for none.
func (st *state) target(a account) *newLine {
	d := a.Days.From
	n := newLine{line: line{Kind: LineSingle, Period: a.Days, Day: d, Account: a.String()}, text: i18n.T(i18n.DeCH, i18n.MealBillSingle, nil)}
	if st.adult != nil {
		n.Kind, n.text = LineStaff, i18n.T(i18n.DeCH, i18n.MealBillStaff, nil)
	}
	if a.Kind == accountFlat {
		day, s, ok := st.first(a.Days)
		if !ok {
			return nil
		}
		n.weekdays = st.flat(s, day)
		n.Day, n.Amount, n.SourceID, n.Site = day, st.amount(st.rules.rates(d).Amounts[n.weekdays]), s.ID, s.Site
		if st.adult == nil {
			n.Kind = LineSubscription
		}
		n.text = i18n.T(i18n.DeCH, i18n.MealBillFlat, map[string]string{"year": strconv.Itoa(d.Year()), "month": i18n.T(i18n.DeCH, i18n.MealMonth(int(d.Month())), nil)})
	} else {
		o := st.overrides[iso(d)]
		// One that was cancelled before its cutoff is not billed. After an absence it leaves the bill when the day is over: whoever pays may be
		// somebody who must not learn before that the child is away.
		free := (o.HandAt != nil && !o.HandLate) || (o.AbsentAt != nil && !o.AbsentLate && d.Before(st.today))
		if st.adult != nil {
			free, n.SourceID = st.free(d), o.ID // the booking, as the overview names it
		}
		if _, eats := st.on(d); !o.Extra || eats || free || !st.lunch(o.Site, d) {
			return nil
		}
		n.Amount, n.Site = st.single(d), o.Site
	}
	if n.Amount == 0 {
		return nil
	}
	return &n
}

// billed is the line that bills the account now, nil for none; fixed reports whether one of its lines has left or was waived.
func (st *state) billed(a account) (open *line, fixed bool) {
	key := a.String()
	for i, l := range st.lines {
		if l.Account != key {
			continue
		}
		open, fixed = nil, fixed || l.Consumed || l.Kind == LineGoodwill
		if l.Amount > 0 {
			open = &st.lines[i]
		}
	}
	return open, fixed
}

// accounts are those settle looks at, by their key: of every subscription the months that have begun and the first one in advance, the single meals, and what
// the lines bill. due are those whose turn it is; the others are only taken back: a month billed in advance for a planned subscription that is gone.
func (st *state) accounts() (list []account, due map[string]bool) {
	floor, begin := st.floor(st.today), st.yearNow(st.today).From
	set := map[string]account{}
	for _, s := range st.subscriptions {
		until := later(st.today, s.First)
		for month := monthOf(s.First); !month.From.After(until) && (s.Last == nil || !month.From.After(*s.Last)); month = monthOf(month.To.AddDate(0, 0, 1)) {
			set[flatAccount(month.From).String()] = flatAccount(month.From)
		}
	}
	for _, o := range st.overrides {
		if o.Extra {
			set[dayAccount(o.Day).String()] = dayAccount(o.Day)
		}
	}
	due = map[string]bool{}
	for key := range set {
		due[key] = true
	}
	recent := map[string]bool{} // something was billed from the floor on
	for _, l := range st.lines {
		if a, ok := parseAccount(l.Account); ok {
			set[l.Account] = a
			recent[l.Account] = recent[l.Account] || !l.Day.Before(floor)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(set)) {
		// A month that began in the finished year and ends before the running one is that year's, unless something was billed after it.
		if a := set[key]; !a.Days.To.Before(floor) && (!a.Days.From.Before(floor) || !a.Days.To.Before(begin) || recent[key]) {
			list = append(list, a)
		}
	}
	return list, due
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// settle brings the lunch of a locked student in line with her absences, then the lines to the facts, and reports whether a line changed.
func (s *Service) settle(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string) (bool, error) {
	if _, err := s.absences.follow(ctx, tx, now, studentID, r, actor); err != nil {
		return false, err
	}
	return settle(ctx, tx, now, studentID, r, actor)
}

// settle brings the lines of a locked student to the facts as they are now. Lines are read with their rows held, in the order in which an export takes them:
// either the export waits for this transaction, or its lines are fixed here.
func settle(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string) (bool, error) {
	st, err := readState(ctx, tx, studentID, r, dayOf(now))
	if err != nil {
		return false, err
	}
	if st.lines, err = readLines(ctx, tx, studentID, " FOR UPDATE"); err != nil {
		return false, err
	}
	return st.settle(ctx, tx, now, actor)
}

// settle writes the lines that are due and takes back those that are not; the lines of the state are held.
func (st *state) settle(ctx context.Context, tx pgx.Tx, now time.Time, actor string) (changed bool, err error) {
	list, due := st.accounts()
	for _, a := range list {
		had, fixed := st.billed(a)
		if a.Kind == accountFlat && fixed {
			// A month that has left is never changed, only waived as a whole, and one that was waived stays so.
			continue
		}
		var want *newLine
		if due[a.String()] {
			want = st.target(a)
		}
		if had == nil && want == nil || had != nil && want != nil && had.Amount == want.Amount && had.Day.Equal(want.Day) && st.rules.place(had.Site) == want.Site {
			continue
		}
		changed = true
		if had != nil {
			if err := dropLine(ctx, tx, now, had.ID, actor); err != nil {
				return false, err
			}
		}
		if want == nil {
			continue
		}
		if want.studentID = st.id; st.adult != nil {
			// Whoever has a login pays her lunch herself; without one it goes to the cost centre, and the line names her.
			want.studentID, want.debtor = "", st.id
			if !st.adult.Login() {
				want.debtor, want.costCentre, want.SourceID = "", st.adult.costCentre, st.id
			}
		}
		if err := insertLine(ctx, tx, now, *want, actor); err != nil {
			return false, err
		}
	}
	return changed, nil
}
