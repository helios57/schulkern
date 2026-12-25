package meals

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The ledger of the lunch (REQ-CUST-OPS-004). A command changes facts: subscriptions, single days, waivers, prices, weekdays, the calendar.
// What a student owes follows from the facts of each day alone, whatever the order in which they came about: the price of the day less the
// reduction of the subscription that holds on it, and nothing on a day without a meal and for a waived one. The lines are grouped into
// accounts (a weekday of a school year, a month, a quarter, a single day). settle compares what the days of an account cost with what its
// lines bill and writes the difference, rounded once over the whole account. A line that was exported or invoiced is never touched.

// accountDay is the kind of the account of a single meal; the others are the kinds of period.
const accountDay = "DAY"

// account is a group of lines that correct each other.
type account struct {
	Kind string
	// Start is the year in which the school year begins, the first month of a month or quarter, or the day.
	Start string
	// Weekday is 1 Monday … 5 Friday for the kinds that are billed per weekday, else 0.
	Weekday int
}

func (a account) String() string {
	if a.Weekday == 0 {
		return a.Kind + ":" + a.Start
	}
	return a.Kind + ":" + a.Start + ":" + strconv.Itoa(a.Weekday)
}

func parseAccount(key string) (account, bool) {
	parts := strings.Split(key, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return account{}, false
	}
	a := account{Kind: parts[0], Start: parts[1]}
	if len(parts) == 3 {
		a.Weekday, _ = strconv.Atoi(parts[2])
	}
	return a, true
}

func isoWeekday(d time.Time) int { return (int(d.Weekday())+6)%7 + 1 }

// account is where a meal of a subscription of the kind is billed; ok is false for a day outside the period.
func (c Calendar) account(kind string, d time.Time) (account, bool) {
	p, ok := c.Period(kind, d)
	if !ok {
		return account{}, false
	}
	if Rolling(kind) {
		return account{Kind: kind, Start: p.From.Format("2006-01")}, true
	}
	return account{Kind: kind, Start: strconv.Itoa(p.From.Year()), Weekday: isoWeekday(d)}, true
}

// span are the days of an account; ok is false when the calendar does not have them any more: such an account stays as it is.
func (c Calendar) span(a account) (Span, bool) {
	switch {
	case a.Kind == accountDay:
		d, err := time.Parse(time.DateOnly, a.Start)
		return Span{d, d}, err == nil
	case a.Kind == accountFlat:
		d, err := time.Parse("2006-01", a.Start)
		return monthOf(d), err == nil
	case Rolling(a.Kind):
		m, err := time.Parse("2006-01", a.Start)
		if err != nil {
			return Span{}, false
		}
		return c.Period(a.Kind, m)
	}
	for _, y := range c.Years {
		if strconv.Itoa(y.From.Year()) == a.Start {
			return c.Period(a.Kind, y.From)
		}
	}
	return Span{}, false
}

// rate is what a meal costs: the price and the reduction in hundredths of a percent.
type rate struct{ Unit, Discount int64 }

// cell is what the meals of a line have in common: what one costs and the site that cooks it, for the cost centre of the accounting.
type cell struct {
	rate
	Site string
}

func compareCells(x, y cell) int {
	return cmp.Or(cmp.Compare(x.Unit, y.Unit), cmp.Compare(x.Discount, y.Discount), cmp.Compare(x.Site, y.Site))
}

// exact is the cost of n meals in Rappen times 10000, before rounding.
func (r rate) exact(n int) int64 { return int64(n) * r.Unit * (10000 - r.Discount) }

// rounded turns an exact cost into Rappen, to 5 Rappen, half up (AGENTS §5). A cost is never negative.
func rounded(exact int64) int64 { return (exact + 25000) / 50000 * 5 }

// target are the meal days of an account by what they cost and where they are eaten; asked counts although it is waived (the day whose waiver is being written).
func (st *state) target(a account, span Span, asked time.Time) map[cell][]time.Time {
	if a.Kind == accountFlat {
		return st.month(span)
	}
	out := map[cell][]time.Time{}
	for d := span.From; !d.After(span.To); d = d.AddDate(0, 0, 1) {
		o := st.overrides[iso(d)]
		if o.Waived && !o.Waits && !d.Equal(asked) {
			continue
		}
		s, eats := st.on(d)
		if a.Kind == accountDay {
			// One that was cancelled before its cutoff is not billed. After an absence it leaves the bill when the day is over: whoever pays may be
			// somebody who must not learn before that the child is away.
			free := (o.HandAt != nil && !o.HandLate) || (o.AbsentAt != nil && !o.AbsentLate && d.Before(st.today))
			if st.adult != nil {
				free = st.free(d)
			}
			if o.Extra && !eats && !free && st.lunch(o.Site, d) {
				if unit, billed := st.single(d); billed {
					at := cell{rate{Unit: unit}, o.Site}
					out[at] = append(out[at], d)
				}
			}
			continue
		}
		if st.rules.mode(d).Name != modePerMeal || st.adult != nil && st.free(d) {
			continue
		}
		if !eats || s.Kind != a.Kind || (a.Weekday != 0 && a.Weekday != isoWeekday(d)) {
			continue
		}
		at := cell{rate{st.price(d), s.Discount}, s.Site}
		out[at] = append(out[at], d)
	}
	return out
}

// balance is what the lines of an account bill.
type balance struct {
	meals map[cell]int
	// days are the meals billed per day: 1, or 0 once it was credited.
	days  map[cell]map[string]int
	total int64
	// source is the subscription of the last line per cell.
	source map[cell]string
	// payer is who paid the meal of a day, once its line has left.
	payer map[cell]map[string]payer
	ids   []string
	fixed bool // one of the lines was exported, invoiced or is a waiver
	// waived: one of them is a waiver.
	waived bool
}

func (st *state) balance(a account) balance {
	b := balance{meals: map[cell]int{}, days: map[cell]map[string]int{}, source: map[cell]string{}, payer: map[cell]map[string]payer{}}
	key := a.String()
	for _, l := range st.lines {
		if l.Account != key {
			continue
		}
		at, sign := cell{rate{max(l.Unit, -l.Unit), l.Discount}, st.rules.place(l.Site)}, 1
		if l.Unit < 0 || (l.Unit == 0 && l.Kind != LineSubscription && l.Kind != LineSingle) {
			sign = -1
		}
		b.meals[at] += sign * l.Quantity
		if b.days[at] == nil {
			b.days[at], b.payer[at] = map[string]int{}, map[string]payer{}
		}
		for _, d := range l.Days {
			b.days[at][iso(d)] += sign
			if sign > 0 {
				b.payer[at][iso(d)] = l.Payer
			}
		}
		b.total += l.Amount
		b.source[at] = l.SourceID
		b.ids = append(b.ids, l.ID)
		b.fixed, b.waived = b.fixed || l.Consumed || l.Kind == LineGoodwill, b.waived || l.Kind == LineGoodwill
	}
	return b
}

// differ are the days that are billed and not wanted, and those wanted and not billed.
func differ(want []time.Time, billed map[string]int) (gone, more []time.Time) {
	open := maps.Clone(billed)
	if open == nil {
		open = map[string]int{}
	}
	for _, d := range want {
		open[iso(d)]--
	}
	for _, key := range slices.Sorted(maps.Keys(open)) {
		d, _ := time.Parse(time.DateOnly, key)
		for left := open[key]; left > 0; left-- {
			gone = append(gone, d)
		}
		for left := open[key]; left < 0; left++ {
			more = append(more, d)
		}
	}
	return gone, more
}

// moved reports whether the meals billed are those of other days.
func moved(want []time.Time, billed map[string]int) bool {
	gone, more := differ(want, billed)
	return len(gone)+len(more) > 0
}

// due are the lines that bring an account to its target. waived is the day whose waiver is being written: the account is brought to the facts
// without it first, then the waiver gets a line of its own, the last one.
func (st *state) due(a account, span Span, b balance, waived time.Time) []newLine {
	if a.Kind == accountFlat && !waived.IsZero() {
		return st.takeBack(a, span, b)
	}
	want := st.target(a, span, waived)
	var exact int64
	for at, n := range b.meals {
		exact += at.exact(n)
	}
	total := b.total
	var out []newLine
	// add writes the meals of the days at the rate, more or fewer. The amount is the step of the rounded total, so the sum is rounded once.
	var add func(kind string, at cell, days []time.Time, sign int, full int, source, text string)
	add = func(kind string, at cell, days []time.Time, sign int, full int, source, text string) {
		var by payer
		if sign < 0 {
			// A credit goes to who paid the meal: days that different people paid are different lines.
			by = b.payer[at][iso(days[0])]
			same := 1
			for same < len(days) && b.payer[at][iso(days[same])].Emails == by.Emails {
				same++
			}
			if same < len(days) {
				add(kind, at, days[:same], sign, full, source, text)
				add(kind, at, days[same:], sign, max(0, full-same), source, text)
				return
			}
		}
		n := len(days)
		exact += at.exact(sign * n)
		l := line{Kind: kind, Account: a.String(), SourceID: source, Site: at.Site, Period: span, Service: Span{days[0], days[n-1]}, Days: days, Quantity: n, Full: full,
			Unit: int64(sign) * at.Unit, Discount: at.Discount, Amount: rounded(exact) - total, Payer: by}
		total += l.Amount
		calc := calculation(l)
		if a.Kind == accountFlat {
			calc = st.flatText(days[0]) + calc
		}
		out = append(out, newLine{line: l, text: text, calc: calc})
	}
	cells := map[cell]bool{}
	for at := range want {
		cells[at] = true
	}
	for at := range b.meals {
		cells[at] = true
	}
	// What falls away first, then what is new: a credit never exceeds what was billed before it.
	list := slices.SortedFunc(maps.Keys(cells), func(x, y cell) int {
		return cmp.Or(cmp.Compare(len(want[x])-b.meals[x], len(want[y])-b.meals[y]), compareCells(x, y))
	})
	for _, at := range list {
		days, had := want[at], b.meals[at]
		n := len(days) - had
		_, billed := b.meals[at]
		switch {
		case n == 0 && !moved(days, b.days[at]), at.Unit == 0 && billed: // free meals: a correction of nothing says nothing
		case !billed:
			source, full := st.of(a, days[len(days)-1]), 0
			if whole := st.whole(a, span, source); len(b.ids) == 0 && len(want) == 1 && Rolling(a.Kind) && whole > n {
				full = whole
			}
			kind, text := LineSubscription, billText(a, span)
			if a.Kind == accountDay {
				kind = LineSingle
			}
			if st.adult != nil {
				kind = LineStaff
				if a.Kind == accountDay {
					text = i18n.T(i18n.DeCH, i18n.MealBillStaff, nil)
				}
			}
			add(kind, at, days, 1, full, source.ID, text)
		default:
			// The days that fall away, then the ones that are new: other days of the same number are two lines, so every line names its days.
			gone, more := differ(days, b.days[at])
			line := map[string]string{"line": billText(a, span)}
			if len(gone) > 0 {
				full := had
				if len(more) > 0 {
					full = 0
				}
				add(LineAdjustment, at, gone, -1, full, b.source[at], i18n.T(i18n.DeCH, i18n.MealBillFewer, line))
			}
			if len(more) > 0 {
				add(LineAdjustment, at, more, 1, 0, st.of(a, more[len(more)-1]).ID, i18n.T(i18n.DeCH, i18n.MealBillMore, line))
			}
		}
	}
	if !waived.IsZero() {
		source := st.of(a, waived)
		at := cell{rate{Unit: st.price(waived)}, source.Site}
		if a.Kind == accountDay {
			at.Unit, _ = st.single(waived)
		}
		if a.Kind != accountDay {
			at.Discount = source.Discount
		}
		add(LineGoodwill, at, []time.Time{waived}, -1, 0, source.ID, i18n.T(i18n.DeCH, i18n.MealBillGoodwill, nil))
	}
	return out
}

// of is the subscription that gives the meal of the day, or for a single meal its site.
func (st *state) of(a account, d time.Time) subscription {
	if a.Kind == accountDay {
		s := subscription{Site: st.overrides[iso(d)].Site}
		if st.adult != nil {
			s.ID = st.overrides[iso(d)].ID // the booking, as the overview names it
		}
		return s
	}
	s, _ := st.on(d)
	return s
}

// whole is how many meals the subscription would have in the whole month or quarter: "5 von 9 Mahlzeiten" when it joins later.
func (st *state) whole(a account, span Span, s subscription) (n int) {
	if !Rolling(a.Kind) {
		return 0
	}
	s.First, s.Last = span.From, nil
	return len(st.days(s, span))
}

// billedFrom reports whether a line of the account names a day from the day on.
func (st *state) billedFrom(a account, from time.Time) bool {
	key := a.String()
	return slices.ContainsFunc(st.lines, func(l line) bool { return l.Account == key && !l.Service.To.Before(from) })
}

// accounts are those settle looks at: of every subscription what has begun and the first period in advance, of the single meals their days,
// and of the lines what they bill. One that ended before the floor is closed. early are those that only lines are left of: a period billed in
// advance for a planned subscription that was taken back.
func (st *state) accounts() (list []account, early map[account]bool) {
	floor, begin := st.floor(st.today), st.yearNow(st.today).From
	set := map[string]account{}
	put := func(a account, ok bool) {
		span, known := st.calendar.span(a)
		if !ok || !known || span.To.Before(floor) {
			return
		}
		// A month that began in the finished year and ends before the running one is that year's, unless something was billed after it.
		if span.From.Before(floor) && span.To.Before(begin) && !st.billedFrom(a, floor) {
			return
		}
		set[a.String()] = a
	}
	for _, s := range st.subscriptions {
		until := later(st.today, s.First)
		for month := monthOf(s.First); !month.From.After(until) && (s.Last == nil || !month.From.After(*s.Last)); month = monthOf(month.To.AddDate(0, 0, 1)) {
			put(flatAccount(month.From), st.rules.mode(month.From).Name == modeFlat)
		}
		if !Rolling(s.Kind) {
			// The school year is the one its days lie in: its first day may lie before a year that begins later now (followYear).
			for _, y := range st.calendar.Years {
				if s.First.After(y.To) || s.Last.Before(y.From) {
					continue
				}
				for _, wd := range s.Weekdays.List() {
					put(account{Kind: s.Kind, Start: strconv.Itoa(y.From.Year()), Weekday: int(wd)}, true)
				}
			}
			continue
		}
		for p, _ := st.calendar.Period(s.Kind, s.First); !p.From.After(until) && (s.Last == nil || !p.From.After(*s.Last)); p, _ = st.calendar.Period(s.Kind, p.To.AddDate(0, 0, 1)) {
			put(st.calendar.account(s.Kind, p.From))
		}
	}
	for _, o := range st.overrides {
		if o.Extra {
			put(account{Kind: accountDay, Start: iso(o.Day)}, true)
		}
	}
	due := maps.Clone(set)
	early = map[account]bool{}
	for _, l := range st.lines {
		put(parseAccount(l.Account))
	}
	for key, a := range set {
		// Only a month or a quarter has a turn: the lines of a school year go when none of its days is left, never because no subscription was found.
		if _, ok := due[key]; !ok && (Rolling(a.Kind) || a.Kind == accountFlat) {
			early[a] = true
		}
	}
	return slices.SortedFunc(maps.Values(set), func(a, b account) int { return cmp.Compare(a.String(), b.String()) }), early
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// settle brings the lunch of a locked student in line with her absences, then the lines to the facts, and reports whether a line changed.
func (s *Service) settle(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string, waived time.Time) (bool, error) {
	if _, err := s.absences.follow(ctx, tx, now, studentID, r, actor); err != nil {
		return false, err
	}
	return settle(ctx, tx, now, studentID, r, actor, waived)
}

// settle brings the lines of a locked student to the facts as they are now and reports whether a line changed. The caller has written the
// facts; waived is the day a waiver was just written for. Lines are read with their rows held, in the order in which an export takes them:
// either the export waits for this transaction, or its lines are fixed here.
func settle(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, r rules, actor string, waived time.Time) (bool, error) {
	st, err := readState(ctx, tx, studentID, r, dayOf(now))
	if err != nil {
		return false, err
	}
	if st.lines, err = readLines(ctx, tx, studentID, " FOR UPDATE"); err != nil {
		return false, err
	}
	return st.settle(ctx, tx, now, actor, waived)
}

// settle writes the lines that are due; the lines of the state are held.
func (st *state) settle(ctx context.Context, tx pgx.Tx, now time.Time, actor string, waived time.Time) (bool, error) {
	changed := false
	list, early := st.accounts()
	if on, ok := st.accountOf(waived); ok && !slices.Contains(list, on) {
		// A waiver after the year change credits a meal of the year before.
		list = append(list, on)
	}
	for _, a := range list {
		span, _ := st.calendar.span(a)
		b := st.balance(a)
		day := time.Time{}
		if on, ok := st.accountOf(waived); ok && on == a {
			day = waived
		}
		if a.Kind == accountFlat && day.IsZero() && st.rules.mode(span.From).Name == modeFlat && (b.waived || b.fixed && b.open()) {
			// A month that has left is never changed, only taken back as a whole, and one that was taken back stays so.
			continue
		}
		if (a.Kind == accountFlat || st.adult != nil) && !early[a] && day.IsZero() && !b.fixed && len(b.ids) > 0 && len(st.due(a, span, b, day)) > 0 {
			// Until it leaves, a month at the flat rate or of the staff is written anew, not corrected.
			if _, err := tx.Exec(ctx, `DELETE FROM billable_lines WHERE line_id = ANY($1::uuid[]) AND consumed_at IS NULL`, b.ids); err != nil {
				return false, err
			}
			b, changed = st.balance(account{}), true
		}
		if len(b.ids) > 0 && !b.fixed && day.IsZero() && (early[a] || len(st.target(a, span, day)) == 0) {
			// Nothing of it was exported, invoiced or waived, and nothing is left, or its turn comes later: the booking was taken back, and the
			// bill does not mention it.
			if _, err := tx.Exec(ctx, `DELETE FROM billable_lines WHERE line_id = ANY($1::uuid[]) AND consumed_at IS NULL`, b.ids); err != nil {
				return false, err
			}
			changed = true
			continue
		}
		for _, n := range st.due(a, span, b, day) {
			n.actor, n.studentID = actor, st.id
			if st.adult != nil {
				// Whoever has a login pays her lunch herself; without one it goes to the cost centre, and the line names her.
				n.studentID, n.debtor = "", st.id
				if !st.adult.Login() {
					n.debtor, n.costCentre, n.SourceID = "", st.adult.costCentre, st.id
				}
			}
			if _, err := insertLine(ctx, tx, now, n); err != nil {
				return false, err
			}
			changed = true
		}
	}
	return changed, nil
}

// accountOf is where the meal of the day is billed, of a subscription or a single one.
func (st *state) accountOf(d time.Time) (account, bool) {
	if d.IsZero() {
		return account{}, false
	}
	if a, ok := st.billedMonth(d); ok {
		return a, true
	}
	if s, ok := st.on(d); ok {
		if st.rules.mode(d).Name != modePerMeal {
			return account{}, false
		}
		return st.calendar.account(s.Kind, d)
	}
	if o := st.overrides[iso(d)]; o.Extra && st.lunch(o.Site, d) {
		if _, billed := st.single(d); billed {
			return account{Kind: accountDay, Start: iso(d)}, true
		}
	}
	return account{}, false
}

// credit is what a waiver of the day would credit; ok is false when the day is not billed yet, or only with its month.
func (st *state) credit(d time.Time) (int64, bool) {
	a, ok := st.accountOf(d)
	// A single meal that was cancelled in time leaves the bill by itself: a waiver would credit it a second time.
	if v := st.dayFor(d); !ok || (a.Kind == accountFlat) || (a.Kind == accountDay && v.CancelledAt != nil && !v.Late) {
		return 0, false
	}
	b := st.balance(a)
	span, known := st.calendar.span(a)
	if len(b.ids) == 0 || !known {
		return 0, false
	}
	due := st.due(a, span, b, d)
	return -due[len(due)-1].Amount, true
}

// quote is what a subscription costs in the period in which it starts, alone.
func (st *state) quote(s subscription) []line {
	alone := st.alone(s)
	var out []line
	list, _ := alone.accounts()
	for _, a := range list {
		span, _ := alone.calendar.span(a)
		for _, n := range alone.due(a, span, balance{}, time.Time{}) {
			out = append(out, n.line)
		}
	}
	return out
}

// alone is the state of somebody who has this subscription and nothing else, on its first day.
func (st *state) alone(s subscription) *state {
	return &state{id: st.id, today: s.First, child: st.child, rules: st.rules, adult: st.adult, subscriptions: []subscription{s}, overrides: map[string]override{}}
}
