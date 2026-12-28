package presence_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The one source of "expected here on this day and half-day, or not, since when", against a clone of the fixtures.

func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func at(y, m, d, h, min int) time.Time {
	return time.Date(y, time.Month(m), d, h, min, 0, 0, clock.Zurich)
}

// spans is a feature that takes children away, with the spans of each day.
type spans map[time.Time][]presence.Span

func (s spans) Away(_ context.Context, _ presence.Querier, first, last time.Time, students []string) ([]presence.Span, error) {
	var out []presence.Span
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		for _, x := range s[day] {
			for _, id := range students {
				if x.Day = day; x.StudentID == id {
					out = append(out, x)
				}
			}
		}
	}
	return out, nil
}

func student(t *testing.T, pool *pgxpool.Pool, first, last string) (id string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// While the school has not said otherwise the half-days part at noon: a morning absence ends there to the minute, and each half-day knows since
// when.
func TestHalfDays_partAtNoon(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, mael := student(t, pool, "Leo", "Keller"), student(t, pool, "Mael", "Wyss")
	monday, told := date(2027, 1, 11), at(2027, 1, 11, 7, 15)
	morning := presence.Span{StudentID: leo, Halves: presence.Halves{Morning: true}, Why: presence.Absent, Since: told}
	h := &presence.Hooks{}
	h.AddSource(spans{monday: {morning}})
	windows(t, pool)

	days, err := h.On(ctx, pool, monday, []string{leo, mael})
	if err != nil {
		t.Fatal(err)
	}
	if d := days[leo]; d.Morning.Why != presence.Absent || !d.Morning.Since.Equal(told) || !d.Afternoon.Expected() || d.AwayOn(presence.Absent) != (presence.Halves{Morning: true}) {
		t.Errorf("Leo: %+v", d)
	}
	if d := days[mael]; !d.Morning.Expected() || !d.Afternoon.Expected() {
		t.Errorf("Mael: %+v", d)
	}
	for _, c := range []struct {
		h, min int
		want   presence.Why
	}{{7, 0, presence.Absent}, {11, 59, presence.Absent}, {12, 0, presence.Expected}, {15, 0, presence.Expected}} {
		now, err := h.Now(ctx, pool, at(2027, 1, 11, c.h, c.min), []string{leo})
		if err != nil || now[leo].Why != c.want {
			t.Errorf("at %02d:%02d: %+v, %v", c.h, c.min, now[leo], err)
		}
	}
	// Just before midnight in UTC it is Tuesday in Zurich.
	if now, err := h.Now(ctx, pool, time.Date(2027, 1, 11, 23, 30, 0, 0, time.UTC), []string{leo}); err != nil || !now[leo].Expected() {
		t.Errorf("after midnight in Zurich: %+v, %v", now[leo], err)
	}
}

// windows replaces the time windows of the default grid, "1 08:30 11:40" each.
func windows(t *testing.T, pool *pgxpool.Pool, list ...string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `DELETE FROM time_windows`); err != nil {
		t.Fatal(err)
	}
	for i, w := range list {
		f := strings.Fields(w)
		if _, err := pool.Exec(context.Background(), `INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind) VALUES ($1::int, $2, $3::text::time, $4::text::time, 'MODULE')`, f[0], i+1, f[1], f[2]); err != nil {
			t.Fatal(err)
		}
	}
}

// The school says when its morning ends: a half-day of absence begins and ends there, on every weekday, whatever the time windows are.
func TestHalfDays_partWhereTheSchoolSays(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo := student(t, pool, "Leo", "Keller")
	h := &presence.Hooks{}
	afternoon := presence.Span{StudentID: leo, Halves: presence.Halves{Afternoon: true}, Why: presence.Absent, Since: at(2027, 1, 11, 7, 0)}
	h.AddSource(spans{date(2027, 1, 11): {afternoon}, date(2027, 1, 13): {afternoon}})
	why := func(day, hour, min int) presence.Why {
		t.Helper()
		now, err := h.Now(ctx, pool, at(2027, 1, day, hour, min), []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		return now[leo].Why
	}
	windows(t, pool, "1 08:15 09:45", "1 10:05 14:00", "3 08:15 09:45")
	if why(11, 11, 59) != presence.Expected || why(11, 12, 0) != presence.Absent {
		t.Error("without a setting the half-days do not part at twelve")
	}
	if _, err := pool.Exec(ctx, `UPDATE school_settings SET noon = '11:35'`); err != nil {
		t.Fatal(err)
	}
	if why(11, 11, 34) != presence.Expected || why(11, 11, 35) != presence.Absent || why(13, 11, 35) != presence.Absent {
		t.Error("the half-days do not part at 11:35")
	}
}

// The first day a report can be about: today until the last lesson is over, else the next school day on which she attends a half-day.
func TestNextDay(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo := student(t, pool, "Leo", "Keller")
	windows(t, pool, "1 08:15 11:35", "1 13:20 15:00", "5 08:15 11:35")
	h := &presence.Hooks{}
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(_ string, d time.Time) presence.Halves {
			if d.Weekday() == time.Tuesday {
				return presence.None
			}
			return presence.Whole
		}, nil
	})
	for _, c := range []struct{ now, want time.Time }{
		{at(2027, 1, 11, 14, 59), date(2027, 1, 11)}, {at(2027, 1, 11, 15, 0), date(2027, 1, 13)}, // not her Tuesday
		{at(2027, 1, 15, 12, 0), date(2027, 1, 18)}, {at(2027, 1, 16, 8, 0), date(2027, 1, 18)}, // over the weekend
	} {
		if got, ok, err := h.NextDay(ctx, pool, leo, c.now); err != nil || !ok || !got.Equal(c.want) {
			t.Errorf("%s: %v, %v, %v, want %v", c.now, got, ok, err, c.want)
		}
	}
	if _, ok, err := h.NextDay(ctx, pool, leo, at(2031, 1, 1, 8, 0)); ok || err != nil {
		t.Errorf("after her last year: %v, %v", ok, err)
	}
	slots, err := h.SlotsOf(ctx, pool, leo, date(2027, 1, 11), date(2027, 1, 13))
	if err != nil || len(slots) != 2 || !slots[1].Day.Equal(date(2027, 1, 13)) {
		t.Errorf("without her Tuesday: %v, %v", slots, err)
	}
}

// A late arrival, an early pickup and a gap in the middle leave her expected; together they can cover the half-day.
func TestSpans_ofAPartOfTheDay(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	windows(t, pool)
	leo, monday := student(t, pool, "Leo", "Keller"), date(2027, 1, 11)
	early, late := at(2027, 1, 10, 18, 0), at(2027, 1, 11, 7, 0)
	span := func(from, until string, since time.Time, why presence.Why) presence.Span {
		return presence.Span{StudentID: leo, From: from, Until: until, Why: why, Since: since}
	}
	const absent, trip = presence.Absent, presence.OutWithSchool
	for _, c := range []struct {
		name               string
		list               []presence.Span
		morning, afternoon presence.Half
	}{
		{"comes at nine", []presence.Span{span("00:00", "09:00", late, absent)}, presence.Half{From: "09:00"}, presence.Half{}},
		{"is collected at eleven", []presence.Span{span("11:00", "24:00", late, absent)}, presence.Half{Until: "11:00"}, presence.Half{Why: absent, Since: late}},
		{"is at the dentist from nine to ten", []presence.Span{span("09:00", "10:00", late, absent)}, presence.Half{}, presence.Half{}},
		{"two reports that meet", []presence.Span{span("00:00", "09:00", early, absent), span("09:00", "12:00", late, absent)}, presence.Half{Why: absent, Since: late}, presence.Half{}},
		{"two reports of the same day", []presence.Span{span("00:00", "24:00", late, absent), span("00:00", "24:00", early, absent)}, presence.Half{Why: absent, Since: early}, presence.Half{Why: absent, Since: early}},
		// Ill this morning beats the trip that was entered weeks ago, for the whole half-day and for a part of it.
		{"ill on the day of a trip", []presence.Span{span("00:00", "24:00", early, trip), span("00:00", "24:00", late, absent)}, presence.Half{Why: absent, Since: late}, presence.Half{Why: absent, Since: late}},
		{"ill in the morning of a trip", []presence.Span{span("00:00", "24:00", early, trip), span("00:00", "12:00", late, absent)}, presence.Half{Why: absent, Since: late}, presence.Half{Why: trip, Since: early}},
		{"a trip and an absence that only together cover the morning", []presence.Span{span("08:00", "24:00", late, trip), span("00:00", "08:00", early, absent)}, presence.Half{Why: absent, Since: late}, presence.Half{Why: trip, Since: late}},
		{"on an excursion until three", []presence.Span{span("08:00", "15:00", early, trip)}, presence.Half{Until: "08:00"}, presence.Half{From: "15:00"}},
		{"on an excursion all day", []presence.Span{span("00:00", "24:00", early, trip)}, presence.Half{Why: trip, Since: early}, presence.Half{Why: trip, Since: early}},
	} {
		h := &presence.Hooks{}
		h.AddSource(spans{monday: c.list})
		days, err := h.On(ctx, pool, monday, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		if got := days[leo]; got.Morning != c.morning || got.Afternoon != c.afternoon {
			t.Errorf("%s: %+v, want %+v and %+v", c.name, got, c.morning, c.afternoon)
		}
	}
	// At the instant itself the gap counts.
	h := &presence.Hooks{}
	h.AddSource(spans{monday: {span("09:00", "10:00", late, absent)}})
	for hour, want := range map[int]presence.Why{8: presence.Expected, 9: absent, 10: presence.Expected} {
		if now, err := h.Now(ctx, pool, at(2027, 1, 11, hour, 0), []string{leo}); err != nil || now[leo].Why != want {
			t.Errorf("at %d: %+v, %v", hour, now[leo], err)
		}
	}
}

// Whoever has left, a weekend, a holiday and the summer say more than an absence, and a half-day she does not attend is none.
func TestDays_withoutSchool(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, mael := student(t, pool, "Leo", "Keller"), student(t, pool, "Mael", "Wyss")
	if _, err := pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-13') WHERE student_id = $1::uuid`, mael); err != nil {
		t.Fatal(err)
	}
	away := presence.Span{StudentID: mael, Halves: presence.Whole, Why: presence.Absent, Since: at(2027, 1, 11, 7, 0)}
	h := &presence.Hooks{}
	h.AddSource(spans{date(2027, 1, 12): {away}, date(2027, 1, 13): {away}})
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(_ string, day time.Time) presence.Halves {
			return presence.Halves{Morning: true, Afternoon: day.Weekday() != time.Wednesday}
		}, nil
	})
	for _, c := range []struct {
		day       time.Time
		id        string
		morning   presence.Why
		afternoon presence.Why
	}{
		{date(2027, 1, 12), mael, presence.Absent, presence.Absent}, // her last day
		{date(2027, 1, 13), mael, presence.NotEnrolled, presence.NotEnrolled},
		{date(2027, 1, 13), leo, presence.Expected, presence.NotHerHalfDay}, // Wednesday
		{date(2027, 1, 14), leo, presence.Expected, presence.Expected},
		{date(2027, 1, 16), leo, presence.NoSchool, presence.NoSchool},       // Saturday
		{date(2027, 2, 24), leo, presence.NoSchool, presence.NoSchool},       // the winter holidays
		{date(2027, 7, 14), leo, presence.NotEnrolled, presence.NotEnrolled}, // the enrolment ends with the school year
	} {
		days, err := h.On(ctx, pool, c.day, []string{c.id})
		if err != nil {
			t.Fatal(err)
		}
		if d := days[c.id]; d.Morning.Why != c.morning || d.Afternoon.Why != c.afternoon {
			t.Errorf("%s: %+v", c.day.Format(time.DateOnly), d)
		}
	}
	if now, err := h.Now(ctx, pool, at(2027, 1, 13, 9, 0), []string{mael}); err != nil || now[mael].Why != presence.NotEnrolled {
		t.Errorf("the day after her last: %+v, %v", now[mael], err)
	}
	// Whit Monday and the weekend do not count (UJ-03.E6).
	slots, err := h.SlotsOf(ctx, pool, leo, date(2027, 5, 14), date(2027, 5, 18))
	if err != nil || len(slots) != 2 || !slots[0].Day.Equal(date(2027, 5, 14)) || !slots[1].Day.Equal(date(2027, 5, 18)) {
		t.Errorf("Friday to Tuesday over Whit Monday: %v, %v", slots, err)
	}
	if slots, err = h.SlotsOf(ctx, pool, mael, date(2027, 1, 11), date(2027, 1, 15)); err != nil || len(slots) != 2 {
		t.Errorf("the days of a child who leaves: %v, %v", slots, err)
	}
	// Also a day on which the school is closed, for whoever compares what was with what is.
	if slots, err = h.SlotsOn(ctx, pool, leo, []time.Time{date(2027, 5, 17), date(2027, 5, 12)}); err != nil || len(slots) != 2 || slots[0].Halves != (presence.Halves{Morning: true}) {
		t.Errorf("the days asked for: %v, %v", slots, err)
	}
	if days, err := h.On(ctx, pool, date(2027, 1, 11), nil); err != nil || len(days) != 0 {
		t.Errorf("nobody asked: %v, %v", days, err)
	}
	var none *presence.Hooks
	if days, err := none.On(ctx, pool, date(2027, 1, 11), []string{leo}); err != nil || !days[leo].Morning.Expected() {
		t.Errorf("without a feature: %v, %v", days, err)
	}
}

type broken struct{}

var errBroken = errors.New("broken")

func (broken) Away(context.Context, presence.Querier, time.Time, time.Time, []string) ([]presence.Span, error) {
	return nil, errBroken
}

func (broken) AbsenceEffects(context.Context, presence.Querier, time.Time, presence.AbsencePlan) ([]presence.Effect, error) {
	return nil, errBroken
}

type line string

func (l line) AbsenceEffects(context.Context, presence.Querier, time.Time, presence.AbsencePlan) ([]presence.Effect, error) {
	return []presence.Effect{{Title: string(l)}}, nil
}

// A feature that cannot answer is an error, never "expected".
func TestHooks_errorsAndEffects(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, monday := student(t, pool, "Leo", "Keller"), date(2027, 1, 11)
	h := &presence.Hooks{}
	h.AddSource(broken{})
	if _, err := h.On(ctx, pool, monday, []string{leo}); !errors.Is(err, errBroken) {
		t.Errorf("a broken source: %v", err)
	}
	if _, err := h.Now(ctx, pool, at(2027, 1, 11, 8, 0), []string{leo}); !errors.Is(err, errBroken) {
		t.Errorf("a broken source now: %v", err)
	}
	if _, err := h.AbsentOn(ctx, pool, leo, []time.Time{monday}); !errors.Is(err, errBroken) {
		t.Errorf("a broken source for a list of days: %v", err)
	}
	h = &presence.Hooks{}
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return nil, errBroken
	})
	if _, err := h.SlotsOf(ctx, pool, leo, monday, monday); !errors.Is(err, errBroken) {
		t.Errorf("the days with broken half-days: %v", err)
	}
	if _, err := h.On(ctx, pool, monday, []string{leo}); !errors.Is(err, errBroken) {
		t.Errorf("broken half-days: %v", err)
	}
	h.AddEffects(line("meals"))
	h.AddEffects(line("bus"))
	mael := student(t, pool, "Mael", "Wyss")
	var reto, sandra string
	if err := pool.QueryRow(ctx, `SELECT (SELECT user_id::text FROM users WHERE email = 'reto@example.ch'), (SELECT user_id::text FROM users WHERE email = 'sandra@example.ch')`).Scan(&reto, &sandra); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.guardian_id, 'Entscheid', '[2027-01-12,)', '2027-01-11' FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'reto@example.ch'`, mael); err != nil {
		t.Fatal(err)
	}
	plan := presence.AbsencePlan{StudentID: mael, Reader: sandra, Days: []presence.DayChange{{Day: monday, After: presence.Whole}, {Day: date(2027, 1, 12), After: presence.Whole}}}
	if got, err := h.AbsenceEffects(ctx, pool, monday, plan); err != nil || len(got) != 2 || got[0].Title+got[1].Title != "mealsbus" {
		t.Errorf("the effects: %v, %v", got, err)
	}
	// Whom a pickup restriction names on one of the days or from a later one on reads no line of any feature; about days after its end she does.
	plan.Reader = reto
	if got, err := h.AbsenceEffects(ctx, pool, monday, plan); err != nil || len(got) != 0 {
		t.Errorf("a restricted guardian reads %v, %v", got, err)
	}
	plan.Days = plan.Days[:1]
	if got, err := h.AbsenceEffects(ctx, pool, monday, plan); err != nil || len(got) != 0 {
		t.Errorf("before a restriction that begins later: %v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE pickup_restrictions SET valid_period = '[2027-01-04,2027-01-11)'`); err != nil {
		t.Fatal(err)
	}
	if got, err := h.AbsenceEffects(ctx, pool, monday, plan); err != nil || len(got) != 2 {
		t.Errorf("after the restriction: %v, %v", got, err)
	}
	if got, err := h.AbsenceEffects(ctx, pool, monday, presence.AbsencePlan{Reader: reto}); err != nil || got != nil {
		t.Errorf("no days: %v, %v", got, err)
	}
	if _, err := h.AbsenceEffects(ctx, pool, monday, presence.AbsencePlan{Days: plan.Days}); err == nil {
		t.Error("a preview for nobody")
	}
	h.AddEffects(broken{})
	if _, err := h.AbsenceEffects(ctx, pool, monday, plan); !errors.Is(err, errBroken) {
		t.Errorf("a broken effect: %v", err)
	}
	var none *presence.Hooks
	if got, err := none.AbsenceEffects(ctx, pool, monday, presence.AbsencePlan{}); err != nil || got != nil {
		t.Errorf("no feature: %v, %v", got, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.On(gone, pool, monday, []string{leo}); err == nil {
		t.Error("without a database")
	}
	if _, err := h.SlotsOf(gone, pool, leo, monday, monday); err == nil || !strings.Contains(err.Error(), "school days") {
		t.Errorf("the days without a database: %v", err)
	}
	if (presence.AbsenceChanged{}).FactName() != "StudentAbsenceChanged" {
		t.Error("the name of the fact")
	}
	if _, _, err := h.NextDay(gone, pool, leo, monday); err == nil {
		t.Error("the next day without a database")
	}
	a, b := presence.Halves{Morning: true}, presence.Whole
	if b.Without(a) != (presence.Halves{Afternoon: true}) || a.Or(b.Without(a)) != presence.Whole || a.And(b.Without(a)) != presence.None {
		t.Error("the sets of half-days")
	}
}

// weeks is a feature that keeps the half-days: Leo attends the mornings alone until Wednesday, from Thursday on nothing is known.
type weeks struct{ err error }

func (w weeks) Attended(_ context.Context, _ halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	mornings, _ := halfdays.Parse("1111100000")
	return map[string][]halfdays.Period{students[0]: {{From: from, To: time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), Attends: mornings}}}, w.err
}

// The half-days of the timetable and what an absence, the bus and the lists ask are one source.
func TestByWeek(t *testing.T) {
	hooks := &halfdays.Hooks{}
	monday := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	read := func(day time.Time) presence.Halves {
		t.Helper()
		of, err := presence.ByWeek(hooks)(context.Background(), nil, []string{"leo"}, monday, monday.AddDate(0, 0, 4))
		if err != nil {
			t.Fatal(err)
		}
		return of("leo", day)
	}
	if got := read(monday); got != presence.Whole {
		t.Errorf("without a feature: %v", got)
	}
	hooks.SetPresence(weeks{})
	for i, want := range []presence.Halves{{Morning: true}, {Morning: true}, {Morning: true}, presence.Whole, presence.Whole} {
		if got := read(monday.AddDate(0, 0, i)); got != want {
			t.Errorf("day %d: %v, want %v", i, got, want)
		}
	}
	hooks.SetPresence(weeks{err: errors.New("broken")})
	if _, err := presence.ByWeek(hooks)(context.Background(), nil, []string{"leo"}, monday, monday); err == nil {
		t.Error("half-days that cannot be read count as whole days")
	}
}

// AbsentOn: away for all that she attends, whatever the parts it is made of; an excursion is no absence, and without a source nobody is absent.
func TestHooks_absentOn(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo := student(t, pool, "Leo", "Keller")
	mon, tue, wed, thu, fri := date(2027, 1, 11), date(2027, 1, 12), date(2027, 1, 13), date(2027, 1, 14), date(2027, 1, 15)
	am, pm := presence.Halves{Morning: true}, presence.Halves{Afternoon: true}
	h := &presence.Hooks{}
	if got, err := h.AbsentOn(ctx, pool, leo, []time.Time{mon}); err != nil || len(got) != 0 {
		t.Errorf("without a source: %v, %v", got, err)
	}
	h.AddSource(spans{
		mon: {{StudentID: leo, Halves: presence.Whole, Why: presence.Absent}},
		tue: {{StudentID: leo, Halves: am, Why: presence.Absent}},
		wed: {{StudentID: leo, Halves: am, Why: presence.Absent}, {StudentID: leo, Halves: pm, Why: presence.Absent}},
		thu: {{StudentID: leo, Halves: presence.Whole, Why: presence.OutWithSchool}},
	})
	got, err := h.AbsentOn(ctx, pool, leo, []time.Time{mon, tue, wed, thu, fri})
	if err != nil || !got[mon] || got[tue] || !got[wed] || got[thu] || got[fri] {
		t.Errorf("%v, %v", got, err)
	}
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(string, time.Time) presence.Halves { return am }, nil
	})
	if got, err := h.AbsentOn(ctx, pool, leo, []time.Time{tue}); err != nil || !got[tue] {
		t.Errorf("who comes only in the morning: %v, %v", got, err)
	}
}

// Over is On for every day of a time: the enrolments, the school days, the week and who is away.
func TestOver(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, mael := student(t, pool, "Leo", "Keller"), student(t, pool, "Mael", "Wyss")
	windows(t, pool)
	if _, err := pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-14') WHERE student_id = $1::uuid`, mael); err != nil {
		t.Fatal(err)
	}
	h := &presence.Hooks{}
	h.AddSource(spans{date(2027, 1, 12): {{StudentID: leo, Halves: presence.Halves{Morning: true}, Why: presence.Absent}}})
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(id string, d time.Time) presence.Halves {
			return presence.Halves{Morning: true, Afternoon: id != leo || d.Weekday() != time.Wednesday}
		}, nil
	})
	first, last := date(2027, 1, 10), date(2027, 1, 15)
	of, err := h.Over(ctx, pool, first, last, []string{leo, mael})
	if err != nil {
		t.Fatal(err)
	}
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		on, err := h.On(ctx, pool, day, []string{leo, mael})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{leo, mael} {
			if got := of(id, day); got.Morning.Why != on[id].Morning.Why || got.Afternoon.Why != on[id].Afternoon.Why {
				t.Errorf("%s of %s: %+v, On says %+v", day.Format(time.DateOnly), id, got, on[id])
			}
		}
	}
	if of(leo, date(2027, 1, 12)).Morning.Why != presence.Absent || of(mael, date(2027, 1, 14)).Morning.Why != presence.NotEnrolled || of(leo, first).Morning.Why != presence.NoSchool {
		t.Error("the days of Leo and Mael")
	}
	if of, err := (&presence.Hooks{}).Over(ctx, pool, first, last, nil); err != nil || of(leo, last).Morning.Why != presence.NotEnrolled {
		t.Errorf("nobody asked for: %v", err)
	}
	for _, broken := range []func(*presence.Hooks){
		func(h *presence.Hooks) { h.AddSource(brokenAway{}) },
		func(h *presence.Hooks) {
			h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
				return nil, errors.New("broken")
			})
		},
	} {
		h := &presence.Hooks{}
		broken(h)
		if _, err := h.Over(ctx, pool, first, last, []string{leo}); err == nil {
			t.Error("a source that cannot be read")
		}
	}
	for at := 1; at <= 3; at++ {
		if _, err := h.Over(ctx, &losing{Querier: pool, at: at}, first, last, []string{leo}); err == nil {
			t.Errorf("without statement %d", at)
		}
	}
}

type brokenAway struct{}

func (brokenAway) Away(context.Context, presence.Querier, time.Time, time.Time, []string) ([]presence.Span, error) {
	return nil, errors.New("broken")
}

// losing is a database that loses one statement.
type losing struct {
	presence.Querier
	at, asked int
}

func (l *losing) ctx(ctx context.Context) context.Context {
	if l.asked++; l.asked != l.at {
		return ctx
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	return gone
}

func (l *losing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return l.Querier.Query(l.ctx(ctx), sql, args...)
}

func (l *losing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return l.Querier.QueryRow(l.ctx(ctx), sql, args...)
}
