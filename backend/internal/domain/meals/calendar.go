package meals

import (
	"context"
	"math/bits"
	"time"

	"github.com/jackc/pgx/v5"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The days of the lunch: the school year and its holidays. A day is a date at midnight UTC,
// like pgx reads one.

// Weekdays is a set of weekdays: bit 0 Monday … bit 4 Friday, as meal_subscriptions.weekdays stores it.
type Weekdays int16

// EveryWeekday is Monday to Friday.
const EveryWeekday Weekdays = 31

// Has reports whether the day's weekday is in the set; a Saturday or Sunday never is.
func (w Weekdays) Has(d time.Time) bool {
	i := (int(d.Weekday()) + 6) % 7
	return i < 5 && w&(1<<i) != 0
}

// Count is the number of weekdays: the meals per week.
func (w Weekdays) Count() int { return bits.OnesCount16(uint16(w)) }

// List returns the weekdays in order, 1 Monday … 5 Friday.
func (w Weekdays) List() []int32 {
	out := []int32{}
	for i := range 5 {
		if w&(1<<i) != 0 {
			out = append(out, int32(i+1))
		}
	}
	return out
}

// ParseWeekdays reads weekdays 1 to 5; ok is false for none, a repeated one or any other number.
func ParseWeekdays(days []int32) (w Weekdays, ok bool) {
	for _, d := range days {
		if d < 1 || d > 5 || w&(1<<(d-1)) != 0 {
			return 0, false
		}
		w |= 1 << (d - 1)
	}
	return w, w != 0
}

// Span is a range of days, both inclusive.
type Span struct{ From, To time.Time }

// Holds reports whether the day lies in the span.
func (s Span) Holds(d time.Time) bool { return !d.Before(s.From) && !d.After(s.To) }

// Calendar is the school's calendar as the lunch needs it.
type Calendar struct {
	Years    []Span
	Holidays []Span
}

// SchoolDay reports whether the day lies in a school year and is no holiday (weekends are no concern of it).
func (c Calendar) SchoolDay(d time.Time) bool {
	if _, ok := c.Year(d); !ok {
		return false
	}
	_, off := c.holiday(d)
	return !off
}

// Year is the school year that holds the day.
func (c Calendar) Year(d time.Time) (Span, bool) {
	for _, y := range c.Years {
		if y.Holds(d) {
			return y, true
		}
	}
	return Span{}, false
}

func (c Calendar) holiday(d time.Time) (Span, bool) {
	for _, h := range c.Holidays {
		if h.Holds(d) {
			return h, true
		}
	}
	return Span{}, false
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// readCalendar reads every school year and holiday the database holds.
func readCalendar(ctx context.Context, db querier) (Calendar, error) {
	var c Calendar
	rows, err := db.Query(ctx, `SELECT lower(period), upper(period) - 1 FROM released_years ORDER BY lower(period)`)
	if err != nil {
		return c, err
	}
	if c.Years, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Span]); err != nil {
		return c, err
	}
	if rows, err = db.Query(ctx, `SELECT first_day, last_day FROM school_holidays ORDER BY first_day`); err != nil {
		return c, err
	}
	c.Holidays, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Span])
	return c, err
}

// parseDay reads a date of a request; ok is false for none and for a day that does not exist.
func parseDay(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil || d.GetYear() < 1900 || d.GetYear() > 9999 {
		return time.Time{}, false
	}
	t := date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()))
	return t, int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
}

func wireDay(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

func iso(t time.Time) string { return t.Format(time.DateOnly) }

// menuNames are the stored names of the menus, in the order of the enum.
var menuNames = []string{"", "STANDARD", "VEGETARIAN", "VEGAN"}

func menuName(m mealsv1.MealMenu) (string, bool) {
	if m <= 0 || int(m) >= len(menuNames) {
		return "", false
	}
	return menuNames[m], true
}

func wireMenu(name string) mealsv1.MealMenu { return mealsv1.MealMenu(index(menuNames, name)) }

func index(list []string, name string) int {
	for i, n := range list {
		if n == name {
			return i
		}
	}
	return 0
}
