package meals_test

import (
	"context"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The expectation of the ledger tests (REQ-CUST-OPS-004): what Leo's lunch costs, day by day. It shares no code with the ledger, and it never
// reads the prices and weekdays of the database: it keeps its own record of what was set and from when.

// timeline is a value per day from horizon on.
type timeline []int64

var horizon = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

const horizonDays = 1100

func newTimeline(v int64) timeline {
	t := make(timeline, horizonDays)
	t.fill(0, v)
	return t
}

func (t timeline) fill(from int, v int64) {
	for i := from; i < len(t); i++ {
		t[i] = v
	}
}

func index(d time.Time) int { return int(d.Sub(horizon) / (24 * time.Hour)) }

func (t timeline) at(d time.Time) int64 { return t[index(d)] }

// since is where the last value begins.
func (t timeline) since() int {
	i := len(t) - 1
	for i > 0 && t[i-1] == t[i] {
		i--
	}
	return i
}

// set records what the school admin saved: v from the day on. moved is the day of the planned change that she moved, -1 for none.
func (t timeline) set(v int64, valid, moved int) {
	since := t.since()
	switch {
	case since > 0 && since == moved:
		t.fill(since, t[since-1])
	case t[len(t)-1] == v:
		return
	}
	t.fill(valid, v)
}

// record is what the school set.
type record struct {
	price  timeline
	school timeline            // the weekdays while the school has no site, as bits
	sites  map[string]timeline // by site; the oldest is the first ID
	modes  []billedAs          // how the lunch is billed, by month, the last one first; empty for per meal
}

// billedAs is how the lunch is billed from the beginning of a month on: "FLAT" with the amounts for 0 to 5 weekdays, "NONE" or "PER_MEAL".
type billedAs struct {
	from  time.Time
	mode  string
	rates [6]int64
}

func (r *record) mode(d time.Time) billedAs {
	for _, m := range r.modes {
		if !m.from.After(d) {
			return m
		}
	}
	return billedAs{mode: "PER_MEAL"}
}

// bill records another way to bill from a month on, in place of whatever was planned for later.
func (r *record) bill(m billedAs) {
	r.modes = slices.DeleteFunc(r.modes, func(x billedAs) bool { return !x.from.Before(m.from) })
	r.modes = append([]billedAs{m}, r.modes...)
}

func newRecord() *record {
	return &record{price: newTimeline(950), school: newTimeline(31), sites: map[string]timeline{}}
}

func (r *record) addSite(id string) { r.sites[id] = slices.Clone(r.school) }

// record is the school after sites(): what they serve holds from the first open day.
func (l *lunch) record(spielhausen, lernwil string) *record {
	r := newRecord()
	r.addSite(spielhausen)
	r.addSite(lernwil)
	from := index(l.today()) + 1
	r.sites[spielhausen].set(1|2|8, from, -1)
	r.sites[lernwil].set(1|2|16, from, -1)
	return r
}

func (r *record) site(id string) string {
	if id != "" || len(r.sites) == 0 {
		return id
	}
	ids := []string{}
	for x := range r.sites {
		ids = append(ids, x)
	}
	return slices.Min(ids)
}

func (r *record) weekdays(id string) timeline {
	if t, ok := r.sites[r.site(id)]; ok {
		return t
	}
	return r.school
}

// planned is the day the form shows: the last change that is still to come, -1 for none.
func (r *record) planned(today time.Time) int {
	last := r.price.since()
	if len(r.sites) == 0 {
		last = max(last, r.school.since())
	}
	for _, t := range r.sites {
		last = max(last, t.since())
	}
	if last <= index(today) {
		return -1
	}
	return last
}

// save records prices and weekdays from the day on.
func (r *record) save(set *mealsv1.MealSettings, valid, today time.Time) {
	moved, v := r.planned(today), index(valid)
	if moved == v {
		moved = -1
	}
	r.price.set(set.PriceRappen, v, moved)
	for _, s := range set.Sites {
		bits := int64(0)
		for _, d := range s.Weekdays {
			bits |= 1 << (d - 1)
		}
		r.weekdays(s.SiteId).set(bits, v, moved)
	}
}

type cost struct {
	exact int64
	meals map[string]int // by site
	days  map[string]int // by day
}

type spanOf struct{ From, To time.Time }

func (s spanOf) holds(d time.Time) bool { return !d.Before(s.From) && !d.After(s.To) }

func collect[T any](l *lunch, sql string, args ...any) []T {
	l.t.Helper()
	rows, err := l.pool.Query(context.Background(), sql, args...)
	if err != nil {
		l.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		l.t.Fatal(err)
	}
	return out
}

func (l *lunch) today() time.Time {
	n := l.clock.Now().In(at(2027, 1, 1, 0, 0).Location())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// balanced fails when an account does not bill what its days cost, bills them at another site, names other days, or credits more than it
// billed. An account counts once its period has begun, in advance for a subscription that starts later, or once a line of it has left: what was billed
// in advance for a plan that was taken back goes. Those that
// ended before the school year of today are closed.
func (l *lunch) balanced(r *record, what string) {
	l.t.Helper()
	today := l.today()
	years := collect[spanOf](l, `SELECT lower(period), upper(period) - 1 FROM academic_years`)
	holidays := collect[spanOf](l, `SELECT first_day, last_day FROM school_holidays`)
	enrolled := collect[spanOf](l, `SELECT lower(active_period), coalesce(upper(active_period) - 1, '2029-01-01') FROM student_enrollments WHERE student_id = $1::uuid`, l.leo)
	subs := collect[struct {
		Weekdays int64
		Kind     string
		spanOf
		Site     string
		Discount int64
	}](l, `SELECT weekdays, period_kind, first_day, coalesce(last_day, '2029-01-01'), coalesce(site_id::text, ''), (discount_percent * 100)::bigint FROM meal_subscriptions WHERE student_id = $1::uuid`, l.leo)
	single := map[string]struct {
		Day           time.Time
		Extra, Waived bool
		Site          string
	}{}
	for _, o := range collect[struct {
		Day           time.Time
		Extra, Waived bool
		Site          string
	}](l, `SELECT meal_date, extra, waived_at IS NOT NULL, coalesce(site_id::text, '') FROM meal_day_overrides WHERE student_id = $1::uuid`, l.leo) {
		single[o.Day.Format(time.DateOnly)] = o
	}
	lines := collect[struct {
		Account, Site string
		Quantity      int
		Unit, Amount  int64
		Credit        bool
		From, To      time.Time
		Days          []time.Time
		Kept          bool
	}](l, `SELECT account_key, coalesce(site_id::text, ''), quantity, unit_rappen, amount_rappen, kind = 'meals.goodwill' OR unit_rappen < 0, service_from, service_to, service_days,
		       kind = 'meals.goodwill' OR consumed_at IS NOT NULL
		FROM billable_lines WHERE student_id = $1::uuid`, l.leo)
	in := func(list []spanOf, d time.Time) (spanOf, bool) {
		i := slices.IndexFunc(list, func(s spanOf) bool { return s.holds(d) })
		if i < 0 {
			return spanOf{}, false
		}
		return list[i], true
	}
	// The school year of today, or the last one before it.
	floor := today
	for _, y := range years {
		if !y.From.After(today) && (floor.Equal(today) || y.From.After(floor)) {
			floor = y.From
		}
	}
	kept := map[string]bool{}
	for _, x := range lines {
		kept[x.Account] = kept[x.Account] || x.Kept
	}
	want := map[string]*cost{}
	add := func(key, site string, d time.Time, price, share int64) {
		if want[key] == nil {
			want[key] = &cost{meals: map[string]int{}, days: map[string]int{}}
		}
		if single[d.Format(time.DateOnly)].Waived {
			return
		}
		want[key].exact += price * share
		if price > 0 {
			want[key].meals[site]++
			want[key].days[d.Format(time.DateOnly)]++
		}
	}
	closed := func(end time.Time) bool { return end.Before(floor) }
	// first is the first day with a meal of a subscription in the month of the day: it alone decides what a month at the flat rate costs.
	eats := func(d time.Time) (int, int, bool) {
		_, ok := in(years, d)
		_, off := in(holidays, d)
		_, there := in(enrolled, d)
		weekday := (int(d.Weekday()) + 6) % 7
		if !ok || off || !there || weekday > 4 {
			return 0, 0, false
		}
		for i, s := range subs {
			if served := s.Weekdays & r.weekdays(s.Site).at(d); s.holds(d) && served&(1<<weekday) != 0 {
				return i, bits.OnesCount64(uint64(served)), true
			}
		}
		return 0, 0, false
	}
	first := func(month time.Time) (time.Time, int, int) {
		for d := month; d.Month() == month.Month(); d = d.AddDate(0, 0, 1) {
			if i, n, ok := eats(d); ok {
				return d, i, n
			}
		}
		return time.Time{}, 0, 0
	}
	for month := horizon.AddDate(0, 0, 1-horizon.Day()); index(month) < horizonDays-31; month = month.AddDate(0, 1, 0) {
		if r.mode(month).mode != "FLAT" || month.Before(horizon) {
			continue
		}
		key := "FLAT:" + month.Format("2006-01")
		d, i, n := first(month)
		if d.IsZero() || r.mode(month).rates[n] == 0 || closed(month.AddDate(0, 1, -1)) {
			continue
		}
		if begun := slices.ContainsFunc(subs, func(s struct {
			Weekdays int64
			Kind     string
			spanOf
			Site     string
			Discount int64
		}) bool {
			return !month.After(s.To) && !month.AddDate(0, 1, -1).Before(s.From) && (!month.After(today) || !month.After(s.From))
		}); begun || kept[key] {
			want[key] = &cost{exact: r.mode(month).rates[n] * (10000 - subs[i].Discount), meals: map[string]int{r.site(subs[i].Site): 1}, days: map[string]int{d.Format(time.DateOnly): 1}}
		}
	}
	// rolling is the month or the quarter of the day.
	rolling := func(kind string, d time.Time) (key string, begins, ends time.Time) {
		begins = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		ends = begins.AddDate(0, 1, -1)
		if kind == "QUARTER" {
			begins = time.Date(d.Year(), (d.Month()-1)/3*3+1, 1, 0, 0, 0, 0, time.UTC)
			ends = begins.AddDate(0, 3, -1)
		}
		return kind + ":" + begins.Format("2006-01"), begins, ends
	}
	// One subscription that has its turn opens the month for all of them.
	open := map[string]bool{}
	for d := horizon; index(d) < horizonDays; d = d.AddDate(0, 0, 1) {
		for _, s := range subs {
			if key, begins, _ := rolling(s.Kind, d); s.holds(d) && (!begins.After(today) || !begins.After(s.From)) {
				open[key] = true
			}
		}
	}
	for d := horizon; index(d) < horizonDays; d = d.AddDate(0, 0, 1) {
		year, ok := in(years, d)
		_, off := in(holidays, d)
		_, there := in(enrolled, d)
		weekday := (int(d.Weekday()) + 6) % 7
		if !ok || off || !there || weekday > 4 {
			continue
		}
		eaten := false
		for _, s := range subs {
			if !s.holds(d) || s.Weekdays&(1<<weekday) == 0 || r.weekdays(s.Site).at(d)&(1<<weekday) == 0 {
				continue
			}
			eaten = true
			if r.mode(d).mode != "PER_MEAL" {
				continue
			}
			key, ends, begun := fmt.Sprintf("%s:%d:%d", s.Kind, year.From.Year(), weekday+1), year.To, true
			if s.Kind == "MONTH" || s.Kind == "QUARTER" {
				key, _, ends = rolling(s.Kind, d)
				begun = open[key]
			}
			if !closed(ends) && (begun || kept[key]) {
				add(key, r.site(s.Site), d, r.price.at(d), 10000-s.Discount)
			}
		}
		if o := single[d.Format(time.DateOnly)]; o.Extra && !eaten && !closed(d) && r.weekdays(o.Site).at(d)&(1<<weekday) != 0 {
			price := r.price.at(d)
			switch m := r.mode(d); m.mode {
			case "NONE":
				continue
			case "FLAT":
				if with, _, _ := first(d.AddDate(0, 0, 1-d.Day())); !with.IsZero() || m.rates[0] == 0 {
					continue
				}
				price = m.rates[0]
			}
			add("DAY:"+d.Format(time.DateOnly), r.site(o.Site), d, price, 10000)
		}
	}
	type bill struct {
		amount int64
		meals  map[string]int
		days   map[string]int
	}
	got := map[string]*bill{}
	var wrong []string
	fail := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	for _, x := range lines {
		if got[x.Account] == nil {
			got[x.Account] = &bill{meals: map[string]int{}, days: map[string]int{}}
		}
		b := got[x.Account]
		b.amount += x.Amount
		if x.Unit != 0 {
			for _, d := range x.Days {
				if x.Credit {
					b.days[d.Format(time.DateOnly)]--
				} else {
					b.days[d.Format(time.DateOnly)]++
				}
			}
			if x.Credit {
				b.meals[r.site(x.Site)] -= x.Quantity
			} else {
				b.meals[r.site(x.Site)] += x.Quantity
			}
		}
		if n := len(x.Days); n != x.Quantity || !x.Days[0].Equal(x.From) || !x.Days[n-1].Equal(x.To) || !slices.IsSortedFunc(x.Days, time.Time.Compare) {
			fail("%s names %d days from %v to %v for %d meals", x.Account, n, x.From, x.To, x.Quantity)
		}
		for _, d := range x.Days {
			parts := strings.Split(x.Account, ":")
			weekday := fmt.Sprint((int(d.Weekday())+6)%7 + 1)
			if parts[0] == "DAY" && parts[1] != d.Format(time.DateOnly) || (parts[0] == "MONTH" || parts[0] == "FLAT") && parts[1] != d.Format("2006-01") || len(parts) == 3 && parts[2] != weekday {
				fail("%s names the %s", x.Account, d.Format(time.DateOnly))
			}
		}
	}
	for key, b := range got {
		if b.amount < 0 {
			fail("%s credits %d", key, -b.amount)
		}
		if parts := strings.Split(key, ":"); parts[0] == "FLAT" && kept[key] {
			if m, _ := time.Parse("2006-01", parts[1]); r.mode(m).mode == "FLAT" {
				delete(want, key) // a month that has left stays as it is, or is taken back as a whole
				continue
			}
		}
		if w := want[key]; w == nil {
			if parts := strings.Split(key, ":"); len(parts[1]) == 4 && parts[1] < fmt.Sprint(floor.Year()) || len(parts[1]) > 4 && parts[1] < floor.Format(time.DateOnly)[:len(parts[1])] {
				continue // closed
			}
			want[key] = &cost{}
		}
	}
	for key, w := range want {
		b := got[key]
		if b == nil {
			b = &bill{}
		}
		if owed := (w.exact + 25000) / 50000 * 5; owed != b.amount {
			fail("%s owes %d, billed %d", key, owed, b.amount)
		}
		for _, d := range slices.Concat(slices.Collect(maps.Keys(b.days)), slices.Collect(maps.Keys(w.days))) {
			if b.days[d] != w.days[d] {
				fail("%s bills the %s %d times, eaten %d", key, d, b.days[d], w.days[d])
			}
		}
		for _, site := range slices.Concat(slices.Collect(maps.Keys(b.meals)), slices.Collect(maps.Keys(w.meals))) {
			if b.meals[site] != w.meals[site] {
				fail("%s bills %d meals at %q, eaten %d", key, b.meals[site], site, w.meals[site])
			}
		}
	}
	if len(wrong) > 0 {
		l.t.Fatalf("%s, on %s:\n%s\nlines:\n%s", what, today.Format(time.DateOnly), strings.Join(wrong, "\n"),
			l.one(`SELECT coalesce(string_agg(account_key || ' ' || text || ' ' || calculation || ' = ' || amount_rappen, E'\n' ORDER BY line_id), '') FROM billable_lines`))
	}
}

// weeks are the booked weekdays per week from this one on and per billing period, by the Monday and the period, whatever holidays make of them: a
// week that two periods share counts in each. running are those whose period runs: one of its meals is past the cutoff of today, or a line of
// it has left. ends is the end that somebody set and the last subscription carries, "" for none, and reduced what each day of a subscription is reduced by.
type weeks struct {
	booked  map[string]int
	running map[string]bool
	ends    string
	reduced map[string]int64
}

func (l *lunch) weeks(r *record) weeks {
	l.t.Helper()
	open := l.today()
	if n := l.clock.Now().In(at(2027, 1, 1, 0, 0).Location()); n.Hour() >= 8 {
		open = open.AddDate(0, 0, 1)
	}
	subs := collect[struct {
		Weekdays int64
		Kind     string
		spanOf
		Site     string
		Ended    string
		Discount int64
	}](l, `SELECT weekdays, period_kind, first_day, coalesce(last_day, '2029-01-01'), coalesce(site_id::text, ''), coalesce(ended_on::text, ''), (discount_percent * 100)::bigint FROM meal_subscriptions WHERE student_id = $1::uuid ORDER BY first_day`, l.leo)
	years := collect[spanOf](l, `SELECT lower(period), upper(period) - 1 FROM academic_years`)
	holidays := collect[spanOf](l, `SELECT first_day, last_day FROM school_holidays`)
	enrolled := collect[spanOf](l, `SELECT lower(active_period), coalesce(upper(active_period) - 1, '2029-01-01') FROM student_enrollments WHERE student_id = $1::uuid`, l.leo)
	runs := map[string]bool{}
	for _, key := range collect[struct{ Account string }](l, `SELECT DISTINCT account_key FROM billable_lines WHERE student_id = $1::uuid AND consumed_at IS NOT NULL`, l.leo) {
		parts := strings.Split(key.Account, ":")
		runs[parts[0]+":"+parts[1]] = true
	}
	holds := func(list []spanOf, d time.Time) bool {
		return slices.ContainsFunc(list, func(s spanOf) bool { return s.holds(d) })
	}
	out, period := weeks{booked: map[string]int{}, running: map[string]bool{}, reduced: map[string]int64{}}, map[string]string{}
	if n := len(subs); n > 0 {
		out.ends = subs[n-1].Ended
	}
	for d := horizon; index(d) < horizonDays; d = d.AddDate(0, 0, 1) {
		weekday := (int(d.Weekday()) + 6) % 7
		i := slices.IndexFunc(years, func(y spanOf) bool { return y.holds(d) })
		if weekday > 4 || i < 0 {
			continue
		}
		for _, s := range subs {
			if !s.holds(d) {
				continue
			}
			out.reduced[d.Format(time.DateOnly)] = s.Discount
			key := fmt.Sprintf("%s:%d", s.Kind, years[i].From.Year())
			if s.Kind == "MONTH" {
				key = "MONTH:" + d.Format("2006-01")
			} else if s.Kind == "QUARTER" {
				key = "QUARTER:" + time.Date(d.Year(), (d.Month()-1)/3*3+1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
			}
			week := d.AddDate(0, 0, -weekday).Format(time.DateOnly) + " " + key
			if !holds(holidays, d) {
				period[week] = key // a part of a week without a school day has no meal to keep
			}
			if s.Weekdays&(1<<weekday) == 0 || r.weekdays(s.Site).at(d)&(1<<weekday) == 0 {
				continue
			}
			out.booked[week]++
			if d.Before(open) && !holds(holidays, d) && holds(enrolled, d) {
				runs[key] = true
			}
		}
	}
	this := open.AddDate(0, 0, -(int(open.Weekday())+6)%7).Format(time.DateOnly)
	for week, key := range period {
		out.running[week] = runs[key] && week >= this
	}
	return out
}

// keeps fails when a week of a period that ran before has fewer booked weekdays now, or the end or a reduction changed.
func (l *lunch) keeps(r *record, before weeks, what string) {
	l.t.Helper()
	after := l.weeks(r)
	for week, runs := range before.running {
		if runs && after.booked[week] < before.booked[week] {
			l.t.Fatalf("%s, on %s: the week of %s had %d booked weekdays and has %d", what, l.today().Format(time.DateOnly), week, before.booked[week], after.booked[week])
		}
	}
	// Whatever else she changes, the end and the reduction somebody set are not hers.
	for day := range after.reduced {
		if _, held := before.reduced[day]; !held && before.ends != "" && day > before.ends {
			l.t.Fatalf("%s, on %s: the lunch ended on %s and goes on on %s", what, l.today().Format(time.DateOnly), before.ends, day)
		}
	}
	for day, percent := range before.reduced {
		if now, ok := after.reduced[day]; ok && now != percent {
			l.t.Fatalf("%s, on %s: the reduction of the %s was %d and is %d", what, l.today().Format(time.DateOnly), day, percent, now)
		}
	}
}

func TestTimeline(t *testing.T) {
	tl := newTimeline(1)
	tl.set(2, 10, -1)
	tl.set(2, 20, 10) // the date alone
	if tl[19] != 1 || tl[20] != 2 || tl.since() != 20 {
		t.Error("a moved change")
	}
	if tl.set(2, 30, -1); tl[20] != 2 {
		t.Error("the same value")
	}
}
