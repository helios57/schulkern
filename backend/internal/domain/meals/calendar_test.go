package meals

import (
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The school year 2026/27 of the fixtures with its Christmas and Easter holidays.
func year() Calendar {
	return Calendar{
		Years: []Span{{date(2026, 8, 17), date(2027, 7, 2)}},
		Holidays: []Span{{date(2026, 10, 12), date(2026, 10, 23)}, {date(2026, 12, 21), date(2027, 1, 1)},
			{date(2027, 3, 26), date(2027, 3, 29)}},
	}
}

func enrolledAll() child {
	return child{calendar: year(), enrolled: []Span{{date(2026, 8, 17), date(2027, 7, 2)}}, served: func(string, time.Time) Weekdays { return EveryWeekday }}
}

func ptr(t time.Time) *time.Time { return &t }

func TestPeriod_datesComeFromTheCalendar(t *testing.T) {
	for _, c := range []struct {
		kind string
		day  time.Time
		want Span
		ok   bool
	}{
		{PeriodYear, date(2026, 11, 3), Span{date(2026, 8, 17), date(2027, 7, 2)}, true},
		{PeriodChristmas, date(2026, 11, 3), Span{date(2026, 8, 17), date(2026, 12, 18)}, true},
		{PeriodChristmas, date(2026, 12, 18), Span{date(2026, 8, 17), date(2026, 12, 18)}, true},
		{PeriodChristmas, date(2027, 1, 11), Span{date(2026, 8, 17), date(2026, 12, 18)}, false},
		{PeriodEaster, date(2027, 1, 11), Span{date(2026, 8, 17), date(2027, 3, 25)}, true},
		{PeriodMonth, date(2026, 11, 30), Span{date(2026, 11, 1), date(2026, 11, 30)}, true},
		{PeriodQuarter, date(2026, 12, 31), Span{date(2026, 10, 1), date(2026, 12, 31)}, true},
		{PeriodYear, date(2026, 8, 16), Span{}, false},
		{"WEEK", date(2026, 11, 3), Span{}, false},
	} {
		got, ok := year().Period(c.kind, c.day)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%s on %s: %v %t, want %v %t", c.kind, iso(c.day), got, ok, c.want, c.ok)
		}
	}
	// A calendar without Christmas holidays ends on the last weekday before the feast.
	bare := Calendar{Years: year().Years}
	if p, ok := bare.Period(PeriodChristmas, date(2026, 11, 3)); !ok || p.To != date(2026, 12, 24) {
		t.Errorf("without holidays: %v %t", p, ok)
	}
	for y, want := range map[int]time.Time{2026: date(2026, 4, 5), 2027: date(2027, 3, 28), 2038: date(2038, 4, 25)} {
		if got := easter(y); got != want {
			t.Errorf("easter %d: %s", y, iso(got))
		}
	}
}

func TestWeekdays(t *testing.T) {
	w, ok := ParseWeekdays([]int32{4, 2})
	if !ok || w.Count() != 2 || !w.Has(date(2026, 11, 3)) || w.Has(date(2026, 11, 4)) || w.Has(date(2026, 11, 7)) || weekdayList(w) != "2,4" {
		t.Errorf("Tuesday and Thursday: %v %t", w, ok)
	}
	for _, bad := range [][]int32{{}, {0}, {6}, {2, 2}} {
		if _, ok := ParseWeekdays(bad); ok {
			t.Errorf("%v is accepted", bad)
		}
	}
}

func TestMealDays_leaveOutHolidaysAndDaysNotEnrolled(t *testing.T) {
	c := enrolledAll()
	s := subscription{Weekdays: 2 | 8, Kind: PeriodChristmas, First: date(2026, 11, 3), Last: ptr(date(2026, 12, 18))}
	if n := len(c.days(s, Span{date(2026, 8, 17), date(2026, 12, 31)})); n != 14 {
		t.Errorf("Tuesday and Thursday from 03.11. to Christmas: %d meals, want 14", n)
	}
	c.enrolled[0].To = date(2026, 11, 12)
	if n := len(c.days(s, Span{date(2026, 8, 17), date(2026, 12, 31)})); n != 4 {
		t.Errorf("with the enrolment ended on 12.11.: %d meals, want 4", n)
	}
}

// The cost of an account rounds to 5 Rappen once, half up (REQ-CUST-OPS-004).
func TestRounded_toFiveRappen(t *testing.T) {
	for _, c := range []struct {
		meals                int
		unit, discount, want int64
	}{
		{7, 950, 0, 6650}, {4, 950, 1200, 3345}, {1, 950, 1200, 835}, {1, 950, 10000, 0},
		{1, 5, 5000, 5}, {1, 5, 5001, 0}, {1, 950, 263, 925}, {8, 950, 0, 7600}, {0, 950, 0, 0},
	} {
		if got := rounded(rate{c.unit, c.discount}.exact(c.meals)); got != c.want {
			t.Errorf("%d × %d less %d: %d, want %d", c.meals, c.unit, c.discount, got, c.want)
		}
	}
}

func TestAccounts_followThePeriods(t *testing.T) {
	keys := func(s subscription, today time.Time) string {
		st := &state{child: enrolledAll(), today: today, subscriptions: []subscription{s}}
		out := []string{}
		list, _ := st.accounts()
		for _, a := range list {
			out = append(out, a.String())
		}
		return strings.Join(out, " ")
	}
	today := date(2027, 1, 11)
	month := subscription{Weekdays: 2 | 8, Kind: PeriodMonth, First: date(2026, 11, 3)}
	if got := keys(month, today); got != "MONTH:2026-11 MONTH:2026-12 MONTH:2027-01" {
		t.Errorf("per month from November to January: %s", got)
	}
	// In advance: before the first day only the period that holds it.
	if got := keys(month, date(2026, 10, 1)); got != "MONTH:2026-11" {
		t.Errorf("before it starts: %s", got)
	}
	month.Last = ptr(date(2026, 12, 3))
	if got := keys(month, today); got != "MONTH:2026-11 MONTH:2026-12" {
		t.Errorf("ended in December: %s", got)
	}
	whole := subscription{Weekdays: 2 | 8, Kind: PeriodYear, First: date(2026, 11, 3), Last: ptr(date(2027, 7, 2))}
	if got := keys(whole, today); got != "YEAR:2026:2 YEAR:2026:4" {
		t.Errorf("per school year, one per weekday: %s", got)
	}
	st := &state{child: enrolledAll(), today: date(2027, 9, 1), subscriptions: []subscription{whole}}
	st.calendar.Years = append(st.calendar.Years, Span{date(2027, 8, 16), date(2028, 6, 30)})
	if got, _ := st.accounts(); len(got) != 0 {
		t.Errorf("a past school year is closed: %v", got)
	}
	for _, bad := range []string{"", "x", "MONTH:x", "DAY:x", "YEAR:1999:2", "a:b:c:d"} {
		if a, ok := parseAccount(bad); ok {
			if span, known := st.calendar.span(a); known {
				t.Errorf("%q is an account of %v", bad, span)
			}
		}
	}
}

func TestTexts(t *testing.T) {
	q := Span{date(2026, 10, 1), date(2026, 12, 31)}
	for kind, want := range map[string]string{
		PeriodYear: "Mittagstisch Dienstag, Schuljahr", PeriodChristmas: "Mittagstisch Dienstag bis Weihnachten",
		PeriodEaster: "Mittagstisch Dienstag bis Ostern", PeriodMonth: "Mittagstisch Oktober 2026", PeriodQuarter: "Mittagstisch 4. Quartal 2026",
		accountDay: "Mittagstisch, einzelne Mahlzeit",
	} {
		if got := billText(account{Kind: kind, Weekday: 2}, q); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
	l := line{Service: Span{date(2026, 11, 12), date(2026, 11, 12)}, Quantity: 1, Unit: -950}
	if got := calculation(l); got != "12.11.2026 · 1 × −CHF 9.50" {
		t.Errorf("calculation: %q", got)
	}
	if got := shortDay(i18n.DeCH, "2026-11-12"); got != "Do 12.11.2026" {
		t.Errorf("shortDay: %q", got)
	}
	if got := weekdayNames(i18n.En, "2,4") + shortDay(i18n.En, "x"); got != "Tuesday, Thursdayx" {
		t.Errorf("weekdayNames: %q", got)
	}
	if r := (rules{Cutoff: "08:00"}); r.closed(date(2026, 11, 12), time.Date(2026, 11, 12, 6, 59, 0, 0, time.UTC)) || !r.closed(date(2026, 11, 12), time.Date(2026, 11, 12, 7, 0, 0, 0, time.UTC)) {
		t.Error("the cutoff is 08:00 in Zurich: 07:59 is before it, 08:00 is not")
	}
}
