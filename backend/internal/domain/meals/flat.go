package meals

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// How the lunch is billed is a setting that holds from the beginning of a month on (REQ-CUST-OPS-004): per meal, one amount per month by the number of
// weekdays, or not in Schulkern. The ledger asks the mode of each day. A month at the flat rate is an account of its own with one line, whose day is the
// first meal day of the month: what the subscription is on that day decides, and nothing that happens later in the month changes it.

// The modes, as meal_billing.mode stores them.
const (
	modePerMeal = "PER_MEAL"
	modeFlat    = "FLAT"
	modeNone    = "NONE"
)

// accountFlat is the kind of the account of a month at the flat rate: "FLAT:2027-02".
const accountFlat = "FLAT"

// maxRate bounds an amount of the flat rate: CHF 10000.
const maxRate = 1000000

var modeNames = []string{"", modePerMeal, modeFlat, modeNone}

// amounts are what a month costs a pupil and a member of the staff.
type amounts struct{ Pupil, Staff int64 }

// mode is how the lunch is billed from a day on. Rates are the months by the number of weekdays; Rates[0] is a single meal of somebody without a
// subscription in the month.
type mode struct {
	Day   time.Time
	Name  string
	Rates [6]amounts
}

// same reports whether the two bill the same.
func (m mode) same(o mode) bool { return m.Name == o.Name && m.Rates == o.Rates }

// mode is what holds on the day. The first entry has no beginning, so every day has one.
func (r rules) mode(d time.Time) mode {
	for _, m := range r.modes {
		if !m.Day.After(d) {
			return m
		}
	}
	return mode{Name: modePerMeal}
}

// readModes reads the setting, the last entry first.
func readModes(ctx context.Context, db querier) ([]mode, error) {
	rows, err := db.Query(ctx, `
		SELECT b.valid_from, b.mode, coalesce(f.weekdays, 0), coalesce(f.price_rappen, 0), coalesce(f.staff_price_rappen, 0)
		FROM meal_billing b LEFT JOIN meal_flat_rates f USING (valid_from) ORDER BY b.valid_from DESC, f.weekdays`)
	if err != nil {
		return nil, err
	}
	var out []mode
	var m mode
	var n int
	var a amounts
	_, err = pgx.ForEachRow(rows, []any{&m.Day, &m.Name, &n, &a.Pupil, &a.Staff}, func() error {
		if len(out) == 0 || !out[len(out)-1].Day.Equal(m.Day) {
			out = append(out, m)
		}
		out[len(out)-1].Rates[n] = a
		return nil
	})
	return out, err
}

// monthOf is the calendar month of the day.
func monthOf(d time.Time) Span {
	from := date(d.Year(), d.Month(), 1)
	return Span{from, from.AddDate(0, 1, -1)}
}

// nextMonth is the first day of the first month that has not begun.
func nextMonth(today time.Time) time.Time { return monthOf(today).To.AddDate(0, 0, 1) }

func flatAccount(d time.Time) account {
	return account{Kind: accountFlat, Start: monthOf(d).From.Format("2006-01")}
}

// amount is the one of the two that the person pays.
func (st *state) amount(a amounts) int64 {
	if st.adult != nil {
		return a.Staff
	}
	return a.Pupil
}

// price is what a meal of the person costs on the day where it is billed per meal.
func (st *state) price(d time.Time) int64 {
	if st.adult != nil {
		return st.rules.staffPrice(d)
	}
	return st.rules.price(d)
}

// first is the first meal day of the month with its subscription, whether somebody eats on it or not: absences and single days change nothing.
func (st *state) first(month Span) (time.Time, subscription, bool) {
	for d := month.From; !d.After(month.To); d = d.AddDate(0, 0, 1) {
		if s, ok := st.on(d); ok {
			return d, s, true
		}
	}
	return time.Time{}, subscription{}, false
}

// flat are the weekdays that count for the flat rate: a weekday the school has given up costs nothing.
func (st *state) flat(s subscription, d time.Time) int {
	return (s.Weekdays & st.rules.served(s.Site, d)).Count()
}

// month is what a month at the flat rate costs, as a target of the ledger; nothing where it is free.
func (st *state) month(month Span) map[cell][]time.Time {
	m := st.rules.mode(month.From)
	if m.Name != modeFlat {
		return nil
	}
	d, s, ok := st.first(month)
	if !ok {
		return nil
	}
	unit := st.amount(m.Rates[st.flat(s, d)])
	if unit == 0 {
		return nil
	}
	return map[cell][]time.Time{{rate{unit, s.Discount}, s.Site}: {d}}
}

// single is what a single meal costs on the day; ok is false when nobody bills it: it is included in the month, free, or not billed in Schulkern.
func (st *state) single(d time.Time) (int64, bool) {
	switch m := st.rules.mode(d); m.Name {
	case modePerMeal:
		return st.price(d), true
	case modeFlat:
		if _, _, included := st.first(monthOf(d)); included {
			return 0, false
		}
		unit := st.amount(m.Rates[0])
		return unit, unit > 0
	}
	return 0, false
}

// singles say what a single meal costs in the months from today to the end of the last school year.
func (st *state) singles(today time.Time) (out []*mealsv1.MealSingle) {
	last := today
	for _, y := range st.calendar.Years {
		last = later(last, y.To)
	}
	for month := monthOf(today); !month.From.After(last) && len(out) < 24; month = monthOf(month.To.AddDate(0, 0, 1)) {
		w := &mealsv1.MealSingle{Month: wireDay(month.From), Mode: wireMode(st.rules.mode(month.From).Name)}
		if w.Mode == mealsv1.MealBillingMode_MEAL_BILLING_MODE_FLAT {
			_, _, w.Included = st.first(month)
		}
		w.PriceRappen, _ = st.single(later(today, month.From))
		out = append(out, w)
	}
	return out
}

// billedMonth is the account of the month of the day when it is billed at the flat rate and was not taken back.
func (st *state) billedMonth(d time.Time) (account, bool) {
	if d.IsZero() || st.rules.mode(d).Name != modeFlat {
		return account{}, false
	}
	a := flatAccount(d)
	return a, st.balance(a).open()
}

// open reports whether the account bills something.
func (b balance) open() bool {
	for _, n := range b.meals {
		if n > 0 {
			return true
		}
	}
	return false
}

// takeBack is the line that takes a month at the flat rate back as a whole.
func (st *state) takeBack(a account, span Span, b balance) (out []newLine) {
	for at, n := range b.meals {
		if n <= 0 {
			continue
		}
		var days []time.Time
		for day, left := range b.days[at] {
			if d, err := time.Parse(time.DateOnly, day); err == nil && left > 0 {
				days = append(days, d)
			}
		}
		slices.SortFunc(days, time.Time.Compare)
		if len(days) == 0 {
			continue
		}
		l := line{Kind: LineGoodwill, Account: a.String(), SourceID: b.source[at], Site: at.Site, Period: span, Service: Span{days[0], days[0]}, Days: days[:1], Quantity: 1,
			Unit: -at.Unit, Discount: at.Discount, Amount: -b.total, Payer: b.payer[at][iso(days[0])]}
		out = append(out, newLine{line: l, text: i18n.T(i18n.DeCH, i18n.MealBillGoodwill, nil), calc: calculation(l)})
	}
	return out
}

// flatText is how many weekdays the month was billed for: "2 Wochentage"; empty when the subscription is gone.
func (st *state) flatText(d time.Time) string {
	n := st.flatDays(d)
	if n == 0 {
		return ""
	}
	key := i18n.MealBillFlatDays
	if n == 1 {
		key = i18n.MealBillFlatDay
	}
	return i18n.T(i18n.DeCH, key, map[string]string{"n": strconv.Itoa(n)}) + " · "
}

func (st *state) flatDays(d time.Time) int {
	s, ok := st.on(d)
	if !ok {
		return 0
	}
	return st.flat(s, d)
}

// quoteFlat is what the first month at the flat rate costs that the subscription decides, and from which day it does; a zero day for none. A month whose first
// meal day lies in a subscription before it keeps what that one costs.
func (st *state) quoteFlat(s subscription) (int64, time.Time) {
	alone := st.alone(s)
	last := s.First.AddDate(0, 0, -1)
	for _, x := range st.subscriptions {
		if !x.First.Before(s.First) {
			continue
		}
		if x.Last == nil || x.Last.After(last) {
			x.Last = &last
		}
		alone.subscriptions = append(alone.subscriptions, x)
	}
	for month, n := monthOf(s.First), 0; n < 12 && (s.Last == nil || !month.From.After(*s.Last)); month, n = monthOf(month.To.AddDate(0, 0, 1)), n+1 {
		if st.rules.mode(month.From).Name != modeFlat {
			continue
		}
		if d, _, ok := alone.first(month); !ok || d.Before(s.First) {
			continue
		}
		for at := range alone.month(month) {
			return rounded(at.exact(1)), month.From
		}
		return 0, month.From
	}
	return 0, time.Time{}
}

// eatsAtAll reports whether the subscription has a meal day in the billing period in which it starts.
func (st *state) eatsAtAll(s subscription) bool {
	p, ok := st.calendar.Period(s.Kind, s.First)
	return ok && len(st.days(s, Span{s.First, s.span(p.To).To})) > 0
}

func wireMode(name string) mealsv1.MealBillingMode {
	return mealsv1.MealBillingMode(index(modeNames, name))
}

// wire is the setting; from names its first day while that is still to come.
func (m mode) wire(today time.Time) *mealsv1.MealBilling {
	out := &mealsv1.MealBilling{Mode: wireMode(m.Name)}
	if m.Name == modeFlat {
		for n, a := range m.Rates {
			out.Rates = append(out.Rates, &mealsv1.MealFlatRate{Weekdays: int32(n), PriceRappen: a.Pupil, StaffPriceRappen: a.Staff})
		}
	}
	if m.Day.After(today) {
		out.ValidFrom = wireDay(m.Day)
	}
	return out
}

// next is the first planned mode after the day that bills differently; ok is false without one.
func (r rules) next(d time.Time) (mode, bool) {
	now := r.mode(d)
	for _, m := range slices.Backward(r.modes) {
		if m.Day.After(d) && !m.same(now) {
			return m, true
		}
	}
	return mode{}, false
}

// cleanMode checks the billing of a request.
func cleanMode(w *mealsv1.MealBilling) (mode, error) {
	if w.GetMode() <= 0 || int(w.GetMode()) >= len(modeNames) {
		return mode{}, invalid("billing")
	}
	m := mode{Name: modeNames[w.GetMode()]}
	if m.Name != modeFlat {
		return m, nil
	}
	seen := map[int32]bool{}
	for _, x := range w.GetRates() {
		ok := func(p int64) bool { return p >= 0 && p <= maxRate && p%5 == 0 }
		if x.GetWeekdays() < 0 || x.GetWeekdays() > 5 || seen[x.GetWeekdays()] || !ok(x.GetPriceRappen()) || !ok(x.GetStaffPriceRappen()) {
			return m, invalid("rates")
		}
		seen[x.GetWeekdays()] = true
		m.Rates[x.GetWeekdays()] = amounts{x.GetPriceRappen(), x.GetStaffPriceRappen()}
	}
	if len(seen) != len(m.Rates) {
		return m, invalid("rates")
	}
	return m, nil
}

// setMode writes how the lunch is billed from the first day of a month on, in place of every later entry, like setTariff.
func setMode(ctx context.Context, tx pgx.Tx, r rules, m mode, valid, moved time.Time) error {
	last, from := r.modes[0], valid
	if !moved.IsZero() && last.Day.Equal(moved) {
		from = earlier(valid, moved)
	} else if last.same(m) {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM meal_billing WHERE valid_from >= $1`, from); err != nil {
		return err
	}
	if r.mode(from.AddDate(0, 0, -1)).same(m) {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO meal_billing (valid_from, mode) VALUES ($1, $2)`, valid, m.Name); err != nil {
		return err
	}
	if m.Name != modeFlat {
		return nil
	}
	for n, a := range m.Rates {
		if _, err := tx.Exec(ctx, `INSERT INTO meal_flat_rates (valid_from, weekdays, price_rappen, staff_price_rappen) VALUES ($1, $2, $3, $4)`, valid, n, a.Pupil, a.Staff); err != nil {
			return err
		}
	}
	return nil
}

// billingFrom is the first day of the month from which a saved billing holds, and the planned month that it moves; zero for none.
func (r rules) billingFrom(w *mealsv1.SaveMealSettingsRequest, today time.Time) (valid, moved time.Time, err error) {
	valid = nextMonth(today)
	planned := r.modes[0].Day
	if w.GetBillingFrom() == nil {
		return later(valid, planned), moved, nil
	}
	day, ok := parseDay(w.GetBillingFrom())
	switch {
	case !ok || day.Day() != 1:
		return valid, moved, invalid("billing_from")
	case day.Before(valid):
		return valid, moved, refused("first_month_past")
	case planned.After(today) && !planned.Equal(day):
		moved = planned
	}
	return day, moved, nil
}
