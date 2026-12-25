package meals_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const wholeYear = mealsv1.MealPeriod_MEAL_PERIOD_YEAR

// schoolYear is the running school year whose days a test changes, as the settings do it.
type schoolYear struct {
	*lunch
	id, karin string
	was       people.Days
}

func date(text string) time.Time { d, _ := time.Parse(time.DateOnly, text); return d }

func newSchoolYear(t *testing.T) *schoolYear {
	t.Helper()
	l := newLunch(t)
	// Holidays after the old last day go in the same save as the day.
	l.exec(`DELETE FROM school_holidays WHERE first_day > '2027-07-02'`)
	return &schoolYear{lunch: l, id: l.one(`SELECT academic_year_id::text FROM academic_years`), karin: l.one(`SELECT user_id::text FROM users WHERE first_name = 'Karin'`),
		was: people.Days{From: date("2026-08-17"), To: date("2027-07-03")}}
}

// move changes the first and the last school day.
func (y *schoolYear) move(first, last string, on bool) error {
	ctx := context.Background()
	m := people.YearMove{YearID: y.id, Was: y.was, Is: people.Days{From: date(first), To: date(last).AddDate(0, 0, 1)}, At: y.clock.Now(), ActorID: y.karin}
	err := pgx.BeginFunc(ctx, y.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE academic_years SET period = daterange($1::date, $2::date) WHERE academic_year_id = $3::uuid`, m.Is.From, m.Is.To, y.id); err != nil {
			return err
		}
		if err := people.MoveYear(ctx, tx, m); err != nil {
			return err
		}
		return meals.Feature().YearMoved(ctx, tx, m, on)
	})
	if err == nil {
		y.was = m.Is
	}
	return err
}

// owes are the accounts of every child with what they bill, meals and Rappen.
const owes = `SELECT coalesce(string_agg(x, ', ' ORDER BY x), '') FROM (
	SELECT s.first_name || ' ' || account_key || ' ' || sum(sign(unit_rappen) * quantity) || ' ' || sum(amount_rappen) AS x
	FROM billable_lines JOIN students s USING (student_id) WHERE kind LIKE 'meals.%' GROUP BY s.first_name, account_key
	HAVING sum(amount_rappen) <> 0 OR sum(sign(unit_rappen) * quantity) <> 0) a`

func (y *schoolYear) billed() string { return y.one(owes) }

// scratch is what billed would be had nothing ever been billed: the days as they are now, from the beginning.
func (y *schoolYear) scratch() (out string) {
	y.t.Helper()
	ctx := context.Background()
	back := errors.New("back")
	err := pgx.BeginFunc(ctx, y.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM billable_lines WHERE kind LIKE 'meals.%'`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT student_id::text FROM meal_subscriptions UNION SELECT student_id::text FROM meal_day_overrides WHERE extra`)
		if err != nil {
			return err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range students {
			if err := meals.SettleAgain(ctx, tx, y.clock.Now(), id); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, owes).Scan(&out); err != nil {
			return err
		}
		return back
	})
	if !errors.Is(err, back) {
		y.t.Fatal(err)
	}
	return out
}

func (y *schoolYear) days() string {
	return y.one(`SELECT string_agg(s.first_name || ' ' || to_char(first_day, 'MM-DD') || '/' || coalesce(to_char(last_day, 'MM-DD'), 'open') || coalesce(' (' || to_char(ended_on, 'MM-DD') || ')', ''), ', ' ORDER BY s.first_name, first_day)
		FROM meal_subscriptions JOIN students s USING (student_id)`)
}

// notices are the days the families were told since the last call: "Leo until 2027-07-09".
func (y *schoolYear) notices() string {
	y.t.Helper()
	rows, err := y.pool.Query(context.Background(), `SELECT DISTINCT s.first_name, n.kind = $1 AS first, n.payload FROM notifications n JOIN students s ON s.student_id = n.subject_id
		WHERE n.kind IN ($1, $2) ORDER BY 1, 2 DESC`, meals.KindYearFirst, meals.KindYear)
	if err != nil {
		y.t.Fatal(err)
	}
	var list []string
	var name string
	var first bool
	var payload []byte
	if _, err := pgx.ForEachRow(rows, []any{&name, &first, &payload}, func() error {
		p, err := notify.ParseParams(payload)
		list = append(list, name+map[bool]string{true: " from ", false: " until "}[first]+p.After)
		return err
	}); err != nil {
		y.t.Fatal(err)
	}
	y.exec(`DELETE FROM notifications`)
	return strings.Join(list, ", ")
}

// The lunch follows the first and the last day of its school year (UJ-17.S127), as often as they change, also by mistake: Leo has it for the year, Lea too
// from a day of her own, Mael until somebody ended it, Lara until Christmas, Anna by the month. Whatever was billed or exported before, what every child owes is what it would be
// had it been computed from the beginning, and as before once the days are.
func TestFeature_followsTheSchoolYear(t *testing.T) {
	const asBefore = "Anna 08-17/open, Lara 08-17/12-18, Lea 08-20/07-02, Leo 08-17/07-02, Mael 08-17/05-28 (05-28)"
	type step struct{ first, last, days, told string }
	back := step{first: "2026-08-17", last: "2027-07-02", days: asBefore}
	cases := []struct {
		what  string
		steps []step
	}{
		{"the first day later", []step{
			{"2026-08-24", "2027-07-02", "Anna 08-24/open, Lara 08-24/12-18, Lea 08-20/07-02, Leo 08-24/07-02, Mael 08-24/05-28 (05-28)", "Anna from 2026-08-24, Lara from 2026-08-24, Lea from 2026-08-24, Leo from 2026-08-24, Mael from 2026-08-24"},
			{back.first, back.last, asBefore, "Anna from 2026-08-17, Lara from 2026-08-17, Lea from 2026-08-20, Leo from 2026-08-17, Mael from 2026-08-17"},
		}},
		{"the first day earlier", []step{
			{"2026-08-10", "2027-07-02", "Anna 08-10/open, Lara 08-10/12-18, Lea 08-20/07-02, Leo 08-10/07-02, Mael 08-10/05-28 (05-28)", "Anna from 2026-08-10, Lara from 2026-08-10, Leo from 2026-08-10, Mael from 2026-08-10"},
			{back.first, back.last, asBefore, "Anna from 2026-08-17, Lara from 2026-08-17, Leo from 2026-08-17, Mael from 2026-08-17"},
		}},
		{"the last day later", []step{
			{"2026-08-17", "2027-07-09", "Anna 08-17/open, Lara 08-17/12-18, Lea 08-20/07-09, Leo 08-17/07-09, Mael 08-17/05-28 (05-28)", "Lea until 2027-07-09, Leo until 2027-07-09"},
			{back.first, back.last, asBefore, "Lea until 2027-07-02, Leo until 2027-07-02"},
		}},
		{"the last day before the end that somebody set, by mistake", []step{
			{"2026-08-17", "2027-05-21", "Anna 08-17/open, Lara 08-17/12-18, Lea 08-20/05-21, Leo 08-17/05-21, Mael 08-17/05-28 (05-28)", "Lea until 2027-05-21, Leo until 2027-05-21, Mael until 2027-05-21"},
			{back.first, back.last, asBefore, "Lea until 2027-07-02, Leo until 2027-07-02, Mael until 2027-05-28"},
		}},
		{"the last day before Christmas, by mistake", []step{
			{"2026-08-17", "2026-12-11", "Anna 08-17/open, Lara 08-17/12-18, Lea 08-20/12-11, Leo 08-17/12-11, Mael 08-17/05-28 (05-28)", "Lara until 2026-12-11, Lea until 2026-12-11, Leo until 2026-12-11, Mael until 2026-12-11"},
			{back.first, back.last, asBefore, "Lara until 2026-12-18, Lea until 2027-07-02, Leo until 2027-07-02, Mael until 2027-05-28"},
		}},
		{"both days", []step{
			{"2026-08-24", "2027-07-09", "Anna 08-24/open, Lara 08-24/12-18, Lea 08-20/07-09, Leo 08-24/07-09, Mael 08-24/05-28 (05-28)", "Anna from 2026-08-24, Lara from 2026-08-24, Lea from 2026-08-24, Lea until 2027-07-09, Leo from 2026-08-24, Leo until 2027-07-09, Mael from 2026-08-24"},
			{"2026-08-10", "2027-06-25", "Anna 08-10/open, Lara 08-10/12-18, Lea 08-20/06-25, Leo 08-10/06-25, Mael 08-10/05-28 (05-28)", "Anna from 2026-08-10, Lara from 2026-08-10, Lea from 2026-08-20, Lea until 2027-06-25, Leo from 2026-08-10, Leo until 2027-06-25, Mael from 2026-08-10"},
			{back.first, back.last, asBefore, "Anna from 2026-08-17, Lara from 2026-08-17, Lea until 2027-07-02, Leo from 2026-08-17, Leo until 2027-07-02, Mael from 2026-08-17"},
		}},
	}
	for _, c := range cases {
		for _, how := range []string{"billed", "exported", "off"} {
			t.Run(c.what+", "+how, func(t *testing.T) {
				t.Parallel()
				y := newSchoolYear(t)
				staff := y.as(thomas)
				mael := y.student("Mael", "Wyss")
				y.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'MONTH']`)
				y.subscribe(staff, y.student("Anna", "Nussbaum"), tueThu(month, day(2026, 8, 17)))
				y.subscribe(staff, y.leo, tueThu(wholeYear, day(2026, 8, 17)))
				y.subscribe(staff, y.student("Lea", "Pfister"), tueThu(wholeYear, day(2026, 8, 20)))
				y.subscribe(staff, mael, tueThu(wholeYear, day(2026, 8, 17)))
				y.subscribe(staff, y.student("Lara", "Wenger"), tueThu(christmas, day(2026, 8, 17)))
				if _, err := y.end(thomas, mael, 2027, 5, 28); err != nil {
					t.Fatal(err)
				}
				if how == "exported" {
					y.exec(`UPDATE billable_lines SET consumed_at = '2026-11-02 09:00+01'`)
				}
				y.notices()
				before, taken := y.billed(), y.taken()
				if y.days() != asBefore || before != y.scratch() {
					t.Fatalf("%s, billed %s", y.days(), before)
				}
				for _, s := range c.steps {
					if err := y.move(s.first, s.last, how != "off"); err != nil {
						t.Fatalf("%s to %s: %v", s.first, s.last, err)
					}
					told := y.notices()
					if how == "off" {
						if y.billed() != before || told != "" {
							t.Errorf("%s to %s: switched off, told %q, billed %s", s.first, s.last, told, y.billed())
						}
					} else if told != s.told {
						t.Errorf("%s to %s: told\n     %s\nwant %s", s.first, s.last, told, s.told)
					}
					if got := y.days(); got != s.days {
						t.Errorf("%s to %s:\n got %s\nwant %s", s.first, s.last, got, s.days)
					}
					if how == "off" {
						continue
					}
					want := y.scratch()
					if got := y.billed(); got != want {
						t.Errorf("%s to %s: billed\n     %s\nwant %s", s.first, s.last, got, want)
					}
					// The night finds nothing to do.
					y.settle()
					if got := y.billed(); got != want {
						t.Errorf("%s to %s: billed after the night\n     %s\nwant %s", s.first, s.last, got, want)
					}
				}
				// Switched on again, the night bills what the days are.
				y.settle()
				if got := y.billed(); got != before || y.taken() != taken {
					t.Errorf("as before: billed\n     %s\nwant %s", got, before)
				}
			})
		}
	}
}

// Switched off, the lunch refuses nothing, and switched on again it is billed for the days as they are then, although the year ended meanwhile before one of
// the subscriptions begins.
func TestFeature_followsTheSchoolYearSwitchedOff(t *testing.T) {
	y := newSchoolYear(t)
	staff := y.as(thomas)
	st := y.subscribe(staff, y.leo, tueThu(wholeYear, day(2026, 11, 10)))
	plan := tueThu(wholeYear, day(2027, 5, 4))
	plan.Weekdays = []int32{1, 2}
	if _, err := y.change(thomas, y.leo, abo(st, 0).SubscriptionId, plan); err != nil {
		t.Fatal(err)
	}
	const both = "Leo 11-10/05-03, Leo 05-04/07-02"
	before := y.billed()
	if y.days() != both {
		t.Fatal(y.days())
	}
	for _, s := range []struct{ last, days string }{
		{"2027-04-23", both},
		{"2027-05-28", "Leo 11-10/05-03, Leo 05-04/05-28"},
		{"2027-04-23", both[:len(both)-5] + "05-28"},
		{"2027-07-09", "Leo 11-10/05-03, Leo 05-04/07-09"},
		{"2027-07-02", both},
	} {
		if err := y.move("2026-08-17", s.last, false); err != nil {
			t.Fatalf("to %s: %v", s.last, err)
		}
		if got := y.days(); got != s.days {
			t.Errorf("to %s: %s, want %s", s.last, got, s.days)
		}
		if y.billed() != before {
			t.Errorf("to %s: billed %s", s.last, y.billed())
		}
	}
	if err := y.move("2026-08-17", "2027-04-23", false); err != nil {
		t.Fatal(err)
	}
	y.settle()
	if got, want := y.billed(), y.scratch(); got != want || got == before {
		t.Errorf("on again: %s, want %s", got, want)
	}
	// Outside already, it does not hold up the next change.
	for _, last := range []string{"2027-04-16", "2027-07-02"} {
		if err := y.move("2026-08-17", last, true); err != nil || y.billed() != y.scratch() {
			t.Errorf("to %s: %v, billed %s, want %s", last, err, y.billed(), y.scratch())
		}
	}
	if y.billed() != before || y.days() != both {
		t.Errorf("as before: %s, billed %s, want %s", y.days(), y.billed(), before)
	}
}

// A lunch that is booked and would begin only after the new last day refuses the day by name, and so does a year that would begin in another calendar
// year; nothing is changed then. An end that was set for the lunch of the next year stands on the row of this one too, which still follows.
func TestFeature_followsTheSchoolYearOrRefuses(t *testing.T) {
	y := newSchoolYear(t)
	staff := y.as(thomas)
	y.subscribe(staff, y.leo, tueThu(wholeYear, day(2027, 5, 4)))
	mael := y.student("Mael", "Wyss")
	y.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'MONTH']`)
	y.subscribe(staff, mael, tueThu(month, day(2027, 6, 1)))
	before, days := y.billed(), y.one(`SELECT string_agg(first_day::text, ' ' ORDER BY first_day) FROM meal_subscriptions`)
	for _, c := range [][2]string{{"2026-08-17", "2027-04-30"}, {"2027-01-11", "2027-07-02"}} {
		var held *people.YearHeldError
		if err := y.move(c[0], c[1], true); !errors.As(err, &held) || !slices.Equal(held.Names, []string{"Leo Keller"}) {
			t.Errorf("%s to %s: %v", c[0], c[1], err)
		}
	}
	if y.billed() != before || y.one(`SELECT string_agg(first_day::text, ' ' ORDER BY first_day) FROM meal_subscriptions`) != days {
		t.Error("a refused day changed the lunch")
	}
	y.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2026-08-17')`)
	y.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), NULL) WHERE student_id = $1::uuid`, y.leo)
	y.subscribe(staff, y.leo, tueThu(wholeYear, day(2027, 8, 17)))
	if _, err := y.end(thomas, y.leo, 2027, 10, 29); err != nil {
		t.Fatal(err)
	}
	if err := y.move("2026-08-17", "2027-07-09", true); err != nil {
		t.Fatal(err)
	}
	if got := y.one(`SELECT string_agg(first_day || '/' || last_day || '/' || ended_on, ' ' ORDER BY first_day) FROM meal_subscriptions WHERE student_id = $1::uuid`, y.leo); got !=
		"2027-05-04/2027-07-09/2027-10-29 2027-08-17/2027-10-29/2027-10-29" {
		t.Error(got)
	}
	if got, want := y.billed(), y.scratch(); got != want {
		t.Errorf("billed %s, want %s", got, want)
	}
	y.exec(`ALTER TABLE meal_subscriptions RENAME TO gone`)
	if err := y.move("2026-08-17", "2027-07-02", true); err == nil {
		t.Error("followed without its table")
	}
}

// A single meal on a day that a mistyped last day cuts off costs nothing meanwhile, and is a meal again once the day is corrected, whether a night passed
// between or its line was exported.
func TestFeature_theSchoolYearKeepsASingleMeal(t *testing.T) {
	for _, c := range []struct{ exported, night, on bool }{{false, false, true}, {false, true, true}, {true, false, true}, {true, true, true}, {false, true, false}, {true, true, false}} {
		y := newSchoolYear(t)
		if _, err := y.svc.AddMeal(y.as(thomas), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: y.student("Lara", "Wenger"), Day: day(2027, 6, 24), Menu: veg}); err != nil {
			t.Fatal(err)
		}
		if c.exported {
			y.exec(`UPDATE billable_lines SET consumed_at = '2026-11-02 09:00+01'`)
		}
		y.exec(`DELETE FROM notifications`)
		const meal = "Lara DAY:2027-06-24 1 950"
		if y.billed() != meal || y.count(day(2027, 6, 24)) != 1 {
			t.Fatalf("booked: %s", y.billed())
		}
		if err := y.move("2026-08-17", "2027-06-18", c.on); err != nil {
			t.Fatal(err)
		}
		if got := y.told(meals.KindCancelled); (got != "") != c.on {
			t.Errorf("%+v: cut off, told %q", c, got)
		}
		if c.night {
			y.settle()
		}
		if y.billed() != "" || y.count(day(2027, 6, 24)) > 0 {
			t.Errorf("%+v: cut off, still billed: %s", c, y.billed())
		}
		if err := y.move("2026-08-17", "2027-07-02", c.on); err != nil {
			t.Fatal(err)
		}
		if got := y.told(meals.KindAdded); (got != "") != c.on {
			t.Errorf("%+v: corrected, told %q", c, got)
		}
		if c.night {
			y.settle()
		}
		if y.billed() != meal || y.count(day(2027, 6, 24)) != 1 {
			t.Errorf("%+v: corrected, billed %q", c, y.billed())
		}
	}
}

// The first day moved by a month, or past the month in which the lunch began, and back: a monthly lunch and a single meal are billed for the days as they are,
// also in a month that ends before the year begins now, whether a night passed, the lines were exported or the lunch was switched off.
func TestFeature_theFirstDayMovesPastAMonth(t *testing.T) {
	const before = "Anna MONTH:2026-08 4 3800, Anna MONTH:2026-09 9 8550, Anna MONTH:2026-10 5 4750, Lara DAY:2026-08-18 1 950, Leo MONTH:2026-09 8 7600"
	for _, how := range []string{"billed", "exported", "off"} {
		for _, c := range []struct{ first, billed, finished string }{
			{"2026-07-17", strings.Replace(before, "Anna MONTH:2026-08 4 3800", "Anna MONTH:2026-07 4 3800, Anna MONTH:2026-08 8 7600", 1), "2026-06-30"},
			{"2026-09-01", "Anna MONTH:2026-09 9 8550, Anna MONTH:2026-10 5 4750, Leo MONTH:2026-09 8 7600", "2026-07-02"},
		} {
			t.Run(c.first+", "+how, func(t *testing.T) {
				t.Parallel()
				y := newSchoolYear(t)
				y.exec(`INSERT INTO academic_years (name, period) VALUES ('2025/26', '[2025-08-18,2026-07-04)')`)
				y.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'MONTH']`)
				y.clock.Set(at(2026, 8, 10, 10, 0))
				staff := y.as(thomas)
				anna := y.student("Anna", "Nussbaum")
				y.subscribe(staff, anna, tueThu(month, day(2026, 8, 17)))
				y.subscribe(staff, y.leo, tueThu(month, day(2026, 9, 2)))
				if _, err := y.end(thomas, y.leo, 2026, 9, 30); err != nil {
					t.Fatal(err)
				}
				if _, err := y.svc.AddMeal(staff, &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: y.student("Lara", "Wenger"), Day: day(2026, 8, 18), Menu: veg}); err != nil {
					t.Fatal(err)
				}
				y.clock.Set(at(2026, 10, 30, 10, 0))
				y.settle()
				// A bill of the finished year, which nothing changes any more.
				y.exec(`INSERT INTO billable_lines (kind, student_id, period_from, period_to, service_from, service_to, quantity, unit_rappen, amount_rappen, text, calculation, created_at, account_key, service_days)
					VALUES ('meals.subscription', $1::uuid, $2::date, $2::date, $2::date, $2::date, 1, 950, 950, 'x', '1', '2026-07-01', 'MONTH:' || left($2::text, 7), ARRAY[$2::date])`, y.leo, c.finished)
				if how == "exported" {
					y.exec(`UPDATE billable_lines SET consumed_at = '2026-10-30 09:00+01'`)
				}
				taken := y.taken()
				with := func(billed string) string {
					return strings.Replace(billed, "Leo ", "Leo MONTH:"+c.finished[:7]+" 1 950, Leo ", 1)
				}
				if got := y.billed(); got != with(before) {
					t.Fatalf("billed %s", got)
				}
				for _, s := range []struct{ first, billed string }{{c.first, c.billed}, {"2026-08-17", before}, {c.first, c.billed}, {"2026-08-17", before}} {
					if err := y.move(s.first, "2027-07-02", how != "off"); err != nil {
						t.Fatal(err)
					}
					for _, night := range []bool{false, true} {
						if night {
							y.settle()
						} else if how == "off" {
							continue
						}
						if got := y.billed(); got != with(s.billed) {
							t.Errorf("from %s, night %t: billed\n     %s\nwant %s", s.first, night, got, with(s.billed))
						}
						if got := y.scratch(); got != s.billed {
							t.Errorf("from %s: from the beginning\n     %s\nwant %s", s.first, got, s.billed)
						}
					}
				}
				if y.taken() != taken {
					t.Error("an exported line changed")
				}
			})
		}
	}
}

// A lunch that lies wholly before a later first day is called off, not "begins on"; the family of a child who left is told nothing.
func TestFeature_theSchoolYearTellsWhomItConcerns(t *testing.T) {
	y := newSchoolYear(t)
	staff := y.as(thomas)
	mael := y.student("Mael", "Wyss")
	y.subscribe(staff, y.leo, tueThu(wholeYear, day(2026, 8, 17)))
	y.subscribe(staff, mael, tueThu(wholeYear, day(2026, 8, 17)))
	if _, err := y.end(thomas, y.leo, 2026, 8, 20); err != nil {
		t.Fatal(err)
	}
	y.exec(`UPDATE student_enrollments SET active_period = '[2026-08-17,2026-10-17)' WHERE student_id = $1::uuid`, mael)
	y.settle()
	y.exec(`DELETE FROM notifications`)
	if err := y.move("2026-08-24", "2027-07-02", true); err != nil {
		t.Fatal(err)
	}
	if got := y.told(meals.KindWithdrawn); got != "Mirjam" {
		t.Errorf("called off: %q", got)
	}
	if got := y.notices(); got != "" {
		t.Errorf("told %q", got)
	}
	if err := y.move("2026-08-17", "2027-07-02", true); err != nil {
		t.Fatal(err)
	}
	if got := y.notices(); got != "Leo from 2026-08-17, Leo until 2026-08-20" || y.billed() != y.scratch() {
		t.Errorf("told %q, billed %s, want %s", got, y.billed(), y.scratch())
	}
}

// blocked waits until so many transactions wait for a lock.
func (y *schoolYear) blocked(n int) {
	y.t.Helper()
	testfx.Eventually(y.t, "the transactions wait for each other", func() bool {
		var waiting int
		if err := y.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			y.t.Fatal(err)
		}
		return waiting >= n
	})
}

// A booking that is on its way when the last day changes ends with the new one: the change waits for it.
func TestFeature_theSchoolYearMovesDuringABooking(t *testing.T) {
	y := newSchoolYear(t)
	ctx := context.Background()
	staff := y.as(thomas)
	// The booking has read the year and written its subscription; it cannot write its lines yet.
	stop, err := y.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stop.Rollback(ctx) }()
	if _, err := stop.Exec(ctx, `LOCK TABLE billable_lines IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	booked, moved := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := y.svc.SubscribeMeals(staff, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: y.leo, Plan: tueThu(wholeYear, day(2026, 11, 10))})
		booked <- err
	}()
	y.blocked(1)
	go func() { moved <- y.move("2026-08-17", "2027-07-09", true) }()
	y.blocked(2)
	if err := stop.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(<-booked, <-moved); err != nil {
		t.Fatal(err)
	}
	if y.days() != "Leo 11-10/07-09" || y.billed() != y.scratch() {
		t.Errorf("%s, billed %s, want %s", y.days(), y.billed(), y.scratch())
	}
}

// An export that takes the lines while the absences of several children follow the calendar: the lines are held in the order of the export before the
// first child follows, so neither waits for the other for ever.
func TestAbsencesFollow_duringAnExport(t *testing.T) {
	y := newSchoolYear(t)
	ctx := context.Background()
	staff := y.as(thomas)
	students := []string{y.leo, y.student("Mael", "Wyss"), y.student("Lea", "Pfister")}
	slices.SortFunc(students, func(a, b string) int { return strings.Compare(b, a) })
	for _, id := range students {
		y.subscribe(staff, id, tueThu(wholeYear, day(2026, 11, 10)))
	}
	hold, err := y.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM billable_lines WHERE student_id = $1::uuid FOR UPDATE`, students[1]); err != nil {
		t.Fatal(err)
	}
	slices.Sort(students)
	exported, followed := make(chan error, 1), make(chan error, 1)
	go func() {
		exported <- pgx.BeginFunc(ctx, y.pool, func(tx pgx.Tx) error {
			_, err := billing.Take(ctx, tx, y.clock.Now(), billing.Selection{Feature: "meals"}, date("2026-11-02"))
			return err
		})
	}()
	y.blocked(1)
	go func() {
		followed <- pgx.BeginFunc(ctx, y.pool, func(tx pgx.Tx) error {
			if err := y.svc.AbsencesFollow(ctx, tx, presence.AbsencesFollow{StudentIDs: students}); err != nil {
				return err
			}
			// What the change of one child after the other does to her lines.
			for _, id := range students {
				if _, err := tx.Exec(ctx, `SELECT 1 FROM billable_lines WHERE student_id = $1::uuid ORDER BY line_id FOR UPDATE`, id); err != nil {
					return err
				}
			}
			return nil
		})
	}()
	y.blocked(2)
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(<-exported, <-followed); err != nil {
		t.Fatal(err)
	}
}

// An export that takes the lines while the last day changes holds them in the same order: both come through, and what was exported is corrected by lines of its own.
func TestFeature_theSchoolYearMovesDuringAnExport(t *testing.T) {
	y := newSchoolYear(t)
	ctx := context.Background()
	staff := y.as(thomas)
	students := []string{y.leo, y.student("Mael", "Wyss"), y.student("Lea", "Pfister")}
	slices.SortFunc(students, func(a, b string) int { return strings.Compare(b, a) })
	// The lines lie the other way round than the children.
	for _, id := range students {
		y.subscribe(staff, id, tueThu(wholeYear, day(2026, 11, 10)))
	}
	hold, err := y.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM billable_lines WHERE student_id = $1::uuid FOR UPDATE`, students[1]); err != nil {
		t.Fatal(err)
	}
	exported, moved := make(chan error, 1), make(chan error, 1)
	go func() {
		exported <- pgx.BeginFunc(ctx, y.pool, func(tx pgx.Tx) error {
			_, err := billing.Take(ctx, tx, y.clock.Now(), billing.Selection{Feature: "meals"}, date("2026-11-02"))
			return err
		})
	}()
	y.blocked(1)
	go func() { moved <- y.move("2026-08-17", "2027-07-09", true) }()
	y.blocked(2)
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(<-exported, <-moved); err != nil {
		t.Fatal(err)
	}
	if got, want := y.billed(), y.scratch(); got != want || y.taken() == "" {
		t.Errorf("billed %s, want %s", got, want)
	}
}

// Before the classes of the new school year are entered (REQ-CUST-GOV-072) its children stand in the list of the lunch, and their families hear when its
// days move; who left within the year does not.
func TestFeature_beforeTheNewClassesAreEntered(t *testing.T) {
	y := newSchoolYear(t)
	mael := y.student("Mael", "Wyss")
	y.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid`, mael)
	y.id = y.one(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17') RETURNING academic_year_id::text`)
	y.was = people.Days{From: date("2027-08-16"), To: date("2028-07-08")}
	y.exec(`INSERT INTO meal_subscriptions (student_id, weekdays, menu, period_kind, first_day, last_day, created_at)
		VALUES ($1::uuid, 10, 'STANDARD', 'YEAR', '2027-08-16', '2028-07-07', '2027-06-01')`, y.leo)
	y.clock.Set(at(2027, 8, 9, 8, 0))
	list, err := y.svc.ListMealStudents(y.as(thomas), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, m := range list.Students {
		seen[m.StudentId] = m.ClassName
	}
	if _, gone := seen[mael]; seen[y.leo] == "" || gone {
		t.Errorf("the list: %v", seen)
	}
	y.exec(`DELETE FROM notifications`)
	if err := y.move("2027-08-23", "2028-07-07", true); err != nil {
		t.Fatal(err)
	}
	if got := y.notices(); got != "Leo from 2027-08-23" {
		t.Errorf("told %q", got)
	}
}
