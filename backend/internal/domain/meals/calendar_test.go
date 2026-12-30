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

func TestEats_notInHolidaysNorWithoutAnEnrolment(t *testing.T) {
	c := enrolledAll()
	s := subscription{Weekdays: 2 | 8, First: date(2026, 11, 3)}
	meals := func() (n int) {
		for d := date(2026, 8, 17); !d.After(date(2027, 1, 3)); d = d.AddDate(0, 0, 1) {
			if c.eats(s, d) {
				n++
			}
		}
		return n
	}
	if n := meals(); n != 14 {
		t.Errorf("Tuesday and Thursday from 03.11. to Christmas: %d meals, want 14", n)
	}
	c.enrolled[0].To = date(2026, 11, 12)
	if n := meals(); n != 4 {
		t.Errorf("with the enrolment ended on 12.11.: %d meals, want 4", n)
	}
}

func TestAccounts_followTheMonths(t *testing.T) {
	keys := func(s subscription, today time.Time, lines ...line) string {
		st := &state{child: enrolledAll(), today: today, subscriptions: []subscription{s}, lines: lines}
		out := []string{}
		list, due := st.accounts()
		for _, a := range list {
			text := a.String()
			if !due[text] {
				text += "!"
			}
			out = append(out, text)
		}
		return strings.Join(out, " ")
	}
	today := date(2027, 1, 11)
	s := subscription{Weekdays: 2 | 8, First: date(2026, 11, 3)}
	if got := keys(s, today); got != "FLAT:2026-11 FLAT:2026-12 FLAT:2027-01" {
		t.Errorf("from November to January: %s", got)
	}
	// In advance: before the first day only the month that holds it. A line of a month nobody has any more is looked at too, but is not due.
	if got := keys(s, date(2026, 10, 1), line{Account: "FLAT:2026-10", Day: date(2026, 10, 1)}, line{Account: "x"}); got != "FLAT:2026-10! FLAT:2026-11" {
		t.Errorf("before it starts: %s", got)
	}
	s.Last = ptr(date(2026, 12, 3))
	if got := keys(s, today); got != "FLAT:2026-11 FLAT:2026-12" {
		t.Errorf("ended in December: %s", got)
	}
	st := &state{child: enrolledAll(), today: date(2027, 9, 1), subscriptions: []subscription{s}}
	st.calendar.Years = append(st.calendar.Years, Span{date(2027, 8, 16), date(2028, 6, 30)})
	if got, _ := st.accounts(); len(got) != 0 {
		t.Errorf("a past school year is closed: %v", got)
	}
	for _, bad := range []string{"", "x", "FLAT:x", "DAY:x", "MONTH:2026-11", "a:b:c:d"} {
		if a, ok := parseAccount(bad); ok {
			t.Errorf("%q is the account %v", bad, a)
		}
	}
}

func TestTexts(t *testing.T) {
	for _, c := range []struct {
		line newLine
		want string
	}{
		{newLine{line: line{Day: date(2026, 11, 12), Amount: -950}}, "12.11.2026 · 1 × −CHF 9.50"},
		{newLine{line: line{Day: date(2026, 11, 3), Amount: 4000}, weekdays: 1}, "1 Wochentag · 03.11.2026 · 1 × CHF 40.00"},
		{newLine{line: line{Day: date(2026, 11, 3), Amount: 7500}, weekdays: 2}, "2 Wochentage · 03.11.2026 · 1 × CHF 75.00"},
	} {
		if got := c.line.calculation(); got != c.want {
			t.Errorf("calculation: %q, want %q", got, c.want)
		}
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
