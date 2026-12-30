package meals

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The amounts of the lunch (REQ-CUST-OPS-004): one per month by the number of weekdays, from the beginning of a month on. The month is billed for what the
// subscription is on its first meal day; nothing that happens later in the month changes it.

// maxRate bounds an amount: CHF 10000.
const maxRate = 1000000

// amounts are what something costs a pupil and a member of the staff.
type amounts struct{ Pupil, Staff int64 }

// rates are the amounts from a day on: Amounts are the months by the number of weekdays, Amounts[0] is a single meal of somebody without a subscription in
// the month, and of a guest. Nothing is billed where the amount is 0.
type rates struct {
	Day     time.Time
	Amounts [6]amounts
}

// rates are what holds on the day. The first entry has no beginning, so every day has one.
func (r rules) rates(d time.Time) rates {
	for _, x := range r.flat {
		if !x.Day.After(d) {
			return x
		}
	}
	return rates{}
}

// readRates reads the amounts, the last entry first.
func readRates(ctx context.Context, db querier) ([]rates, error) {
	rows, err := db.Query(ctx, `SELECT valid_from, weekdays, price_rappen, staff_price_rappen FROM meal_flat_rates ORDER BY valid_from DESC, weekdays`)
	if err != nil {
		return nil, err
	}
	var out []rates
	var day time.Time
	var n int
	var a amounts
	_, err = pgx.ForEachRow(rows, []any{&day, &n, &a.Pupil, &a.Staff}, func() error {
		if len(out) == 0 || !out[len(out)-1].Day.Equal(day) {
			out = append(out, rates{Day: day})
		}
		out[len(out)-1].Amounts[n] = a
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

// amount is the one of the two that the person pays.
func (st *state) amount(a amounts) int64 {
	if st.adult != nil {
		return a.Staff
	}
	return a.Pupil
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

// single is what a single meal costs on the day; 0 when it is included in the month or free.
func (st *state) single(d time.Time) int64 {
	if _, _, included := st.first(monthOf(d)); included {
		return 0
	}
	return st.amount(st.rules.rates(d).Amounts[0])
}

// singles say what a single meal costs in the months from today to the end of the last school year.
func (st *state) singles(today time.Time) (out []*mealsv1.MealSingle) {
	last := today
	for _, y := range st.calendar.Years {
		last = later(last, y.To)
	}
	for month := monthOf(today); !month.From.After(last) && len(out) < 24; month = monthOf(month.To.AddDate(0, 0, 1)) {
		_, _, included := st.first(month)
		out = append(out, &mealsv1.MealSingle{Month: wireDay(month.From), Included: included, PriceRappen: st.single(month.From)})
	}
	return out
}

// flatDays is how many weekdays the month of a line was billed for: at least 1, also when the subscription is gone.
func (st *state) flatDays(d time.Time) int {
	s, _ := st.on(d)
	return max(1, st.flat(s, d))
}

// quoteFlat is what the first month costs that the subscription decides, and from which day it does; a zero day for none. A month whose first
// meal day lies in a subscription before it keeps what that one costs.
func (st *state) quoteFlat(s subscription) (int64, time.Time) {
	alone := *st
	alone.subscriptions = []subscription{s}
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
		if d, _, ok := alone.first(month); ok && !d.Before(s.First) {
			return st.amount(st.rules.rates(month.From).Amounts[alone.flat(s, d)]), month.From
		}
	}
	return 0, time.Time{}
}

// eatsAtAll reports whether the subscription has a meal day in the school year in which it starts.
func (st *state) eatsAtAll(s subscription) bool {
	year, _ := st.calendar.Year(s.First)
	for d := s.First; !d.After(year.To); d = d.AddDate(0, 0, 1) {
		if st.eats(s, d) {
			return true
		}
	}
	return false
}

// wire are the amounts; valid_from names their first day while that is still to come.
func (x rates) wire(today time.Time) *mealsv1.MealBilling {
	out := &mealsv1.MealBilling{}
	for n, a := range x.Amounts {
		out.Rates = append(out.Rates, &mealsv1.MealFlatRate{Weekdays: int32(n), PriceRappen: a.Pupil, StaffPriceRappen: a.Staff})
	}
	if x.Day.After(today) {
		out.ValidFrom = wireDay(x.Day)
	}
	return out
}

// next are the first planned amounts after the day that differ; ok is false without any.
func (r rules) next(d time.Time) (rates, bool) {
	now := r.rates(d)
	for _, x := range slices.Backward(r.flat) {
		if x.Day.After(d) && x.Amounts != now.Amounts {
			return x, true
		}
	}
	return rates{}, false
}

// cleanRates checks the amounts of a request.
func cleanRates(w *mealsv1.MealBilling) (rates, error) {
	var out rates
	seen := map[int32]bool{}
	for _, x := range w.GetRates() {
		ok := func(p int64) bool { return p >= 0 && p <= maxRate && p%5 == 0 }
		if x.GetWeekdays() < 0 || x.GetWeekdays() > 5 || seen[x.GetWeekdays()] || !ok(x.GetPriceRappen()) || !ok(x.GetStaffPriceRappen()) {
			return out, invalid("rates")
		}
		seen[x.GetWeekdays()] = true
		out.Amounts[x.GetWeekdays()] = amounts{x.GetPriceRappen(), x.GetStaffPriceRappen()}
	}
	if len(seen) != len(out.Amounts) {
		return out, invalid("rates")
	}
	return out, nil
}

// setRates writes the amounts from the first day of a month on, in place of every later entry, like setWeekdays.
func setRates(ctx context.Context, tx pgx.Tx, r rules, x rates, valid, moved time.Time) error {
	last, from := r.flat[0], valid
	if !moved.IsZero() && last.Day.Equal(moved) {
		from = earlier(valid, moved)
	} else if last.Amounts == x.Amounts {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM meal_flat_rates WHERE valid_from >= $1`, from); err != nil {
		return err
	}
	if r.rates(from.AddDate(0, 0, -1)).Amounts == x.Amounts {
		return nil
	}
	for n, a := range x.Amounts {
		if _, err := tx.Exec(ctx, `INSERT INTO meal_flat_rates (valid_from, weekdays, price_rappen, staff_price_rappen) VALUES ($1, $2, $3, $4)`, valid, n, a.Pupil, a.Staff); err != nil {
			return err
		}
	}
	return nil
}

// billingFrom is the first day of the month from which saved amounts hold, and the planned month that they move; zero for none.
func (r rules) billingFrom(w *mealsv1.SaveMealSettingsRequest, today time.Time) (valid, moved time.Time, err error) {
	valid = nextMonth(today)
	planned := r.flat[0].Day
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
