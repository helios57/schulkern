package meals_test

import (
	"context"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The expectation of the ledger tests (REQ-CUST-OPS-004): what Leo's lunch costs. It shares no code with billing.go, and it never
// reads the amounts and weekdays of the database: it keeps its own record of what was set and from when.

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
	school timeline            // the weekdays while the school has no site, as bits
	sites  map[string]timeline // by site; the oldest is the first ID
	rates  []amounts           // by month, the last one first
}

// amounts are what the lunch costs from the beginning of a month on, for 0 to 5 weekdays.
type amounts struct {
	from  time.Time
	rates [6]int64
}

func (r *record) at(d time.Time) amounts {
	return r.rates[slices.IndexFunc(r.rates, func(a amounts) bool { return !a.from.After(d) })]
}

// bill records other amounts from a month on, in place of whatever was planned for later.
func (r *record) bill(a amounts) {
	r.rates = slices.DeleteFunc(r.rates, func(x amounts) bool { return !x.from.Before(a.from) })
	r.rates = append([]amounts{a}, r.rates...)
}

// newRecord is the school of newLunch.
func newRecord() *record {
	return &record{school: newTimeline(31), sites: map[string]timeline{}, rates: []amounts{{rates: [6]int64{950, 4000, 7500, 10500, 13000, 15000}}}}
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
	last := 0
	if len(r.sites) == 0 {
		last = r.school.since()
	}
	for _, t := range r.sites {
		last = max(last, t.since())
	}
	if last <= index(today) {
		return -1
	}
	return last
}

// save records weekdays from the day on.
func (r *record) save(set *mealsv1.MealSettings, valid, today time.Time) {
	moved, v := r.planned(today), index(valid)
	if moved == v {
		moved = -1
	}
	for _, s := range set.Sites {
		bits := int64(0)
		for _, d := range s.Weekdays {
			bits |= 1 << (d - 1)
		}
		r.weekdays(s.SiteId).set(bits, v, moved)
	}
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

// balanced fails when a month or a single day does not bill what it costs, at the site and for the day that decide it. A month counts once it has begun, in
// advance for a subscription that starts later; one of which a line has left or was waived stays as it is. Those that ended before the school year of today are closed.
func (l *lunch) balanced(r *record, what string) {
	l.t.Helper()
	today := l.today()
	years := collect[spanOf](l, `SELECT lower(period), upper(period) - 1 FROM academic_years`)
	holidays := collect[spanOf](l, `SELECT first_day, last_day FROM school_holidays`)
	enrolled := collect[spanOf](l, `SELECT lower(active_period), coalesce(upper(active_period) - 1, '2029-01-01') FROM student_enrollments WHERE student_id = $1::uuid`, l.leo)
	type abo struct {
		Weekdays int64
		spanOf
		Site string
	}
	subs := collect[abo](l, `SELECT weekdays, first_day, coalesce(last_day, '2029-01-01'), coalesce(site_id::text, '') FROM meal_subscriptions WHERE student_id = $1::uuid`, l.leo)
	lines := collect[struct {
		Account, Site string
		Amount        int64
		Kept          bool
		Days          []time.Time
	}](l, `SELECT account_key, coalesce(site_id::text, ''), amount_rappen, kind = 'meals.goodwill' OR consumed_at IS NOT NULL, service_days FROM billable_lines WHERE student_id = $1::uuid ORDER BY line_id`, l.leo)
	// The school year of today, or the last one before it.
	floor := today
	for _, y := range years {
		if !y.From.After(today) && (floor.Equal(today) || y.From.After(floor)) {
			floor = y.From
		}
	}
	within := func(list []spanOf, d time.Time) bool {
		return slices.ContainsFunc(list, func(s spanOf) bool { return s.holds(d) })
	}
	lunch := func(site string, d time.Time) bool {
		weekday := (int(d.Weekday()) + 6) % 7
		return weekday < 5 && within(years, d) && !within(holidays, d) && within(enrolled, d) && r.weekdays(site).at(d)&(1<<weekday) != 0
	}
	type cost struct {
		amount    int64
		site, day string
	}
	owes := map[string]cost{}
	included := map[string]bool{}
	for month := horizon; index(month) < horizonDays-31; month = month.AddDate(0, 1, 0) {
		end := month.AddDate(0, 1, -1)
		begun := slices.ContainsFunc(subs, func(s abo) bool {
			return !month.After(s.To) && !end.Before(s.From) && (!month.After(today) || !month.After(s.From))
		})
		for d := month; !d.After(end) && !included[month.Format("2006-01")]; d = d.AddDate(0, 0, 1) {
			for _, s := range subs {
				if !s.holds(d) || s.Weekdays&(1<<((int(d.Weekday())+6)%7)) == 0 || !lunch(s.Site, d) {
					continue
				}
				included[month.Format("2006-01")] = true
				if a := r.at(month).rates[bits.OnesCount64(uint64(s.Weekdays&r.weekdays(s.Site).at(d)))]; a > 0 && begun && !end.Before(floor) {
					owes["FLAT:"+month.Format("2006-01")] = cost{a, r.site(s.Site), d.Format(time.DateOnly)}
				}
			}
		}
	}
	for _, o := range collect[struct {
		Day  time.Time
		Site string
	}](l, `SELECT meal_date, coalesce(site_id::text, '') FROM meal_day_overrides WHERE student_id = $1::uuid AND extra AND (cancelled_at IS NULL OR cancelled_late)`, l.leo) {
		if a := r.at(o.Day).rates[0]; a > 0 && !included[o.Day.Format("2006-01")] && lunch(o.Site, o.Day) && !o.Day.Before(floor) {
			owes["DAY:"+o.Day.Format(time.DateOnly)] = cost{a, r.site(o.Site), o.Day.Format(time.DateOnly)}
		}
	}
	got, kept := map[string]cost{}, map[string]bool{}
	var wrong []string
	fail := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	for _, x := range lines {
		b := got[x.Account]
		b.amount += x.Amount
		if x.Amount > 0 {
			b.site, b.day = r.site(x.Site), x.Days[0].Format(time.DateOnly)
		}
		if b.amount == 0 {
			b = cost{}
		}
		got[x.Account] = b
		kept[x.Account] = kept[x.Account] || x.Kept
		if kind, day, _ := strings.Cut(x.Account, ":"); len(x.Days) != 1 || kind == "DAY" && day != x.Days[0].Format(time.DateOnly) || kind == "FLAT" && day != x.Days[0].Format("2006-01") {
			fail("%s names the days %v", x.Account, x.Days)
		}
	}
	for account := range got {
		if _, ok := owes[account]; !ok {
			owes[account] = cost{}
		}
	}
	for account, w := range owes {
		g := got[account]
		kind, when, _ := strings.Cut(account, ":")
		if kind == "FLAT" && kept[account] {
			if g.amount < 0 {
				fail("%s credits %d", account, -g.amount)
			}
			continue
		}
		if g != w && when >= floor.Format(time.DateOnly)[:len(when)] {
			fail("%s owes %v, billed %v", account, w, g)
		}
	}
	if len(wrong) > 0 {
		l.t.Fatalf("%s, on %s:\n%s\nlines:\n%s", what, today.Format(time.DateOnly), strings.Join(wrong, "\n"),
			l.one(`SELECT coalesce(string_agg(account_key || ' ' || text || ' ' || calculation || ' = ' || amount_rappen, E'\n' ORDER BY line_id), '') FROM billable_lines`))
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
