package meals_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A change of the half-days (REQ-CUST-ACAD-005; UJ-03.E19): the preview names the weekdays with lunch that lose a half-day, an approved change
// tells the family and the office, and the subscription stays as it is.
func TestHalfDays(t *testing.T) {
	l := newLunch(t)
	ctx := context.Background()
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	mask := func(days ...halfdays.HalfDay) (m halfdays.Mask) {
		for _, d := range days {
			m |= d.Mask()
		}
		return m
	}
	thursdayPM, wednesdayAM := mask(halfdays.HalfDay{Weekday: 4, Afternoon: true}), mask(halfdays.HalfDay{Weekday: 3})
	change := func(from, to time.Time, lost halfdays.Mask) halfdays.Change {
		return halfdays.Change{StudentID: l.leo, Locale: i18n.DeCH, Weeks: []halfdays.Week{
			{From: from, To: from.AddDate(0, 0, 7), Before: halfdays.All, After: halfdays.All},
			{From: from.AddDate(0, 0, 7), To: to, Before: halfdays.All, After: halfdays.All &^ lost},
		}}
	}
	line := func(c halfdays.Change) string {
		t.Helper()
		got, err := meals.HalfDays{}.HalfDayEffects(ctx, l.pool, l.clock.Now(), c)
		if err != nil || len(got) > 1 {
			t.Fatalf("%v, %v", got, err)
		}
		if len(got) == 0 {
			return ""
		}
		return got[0].Kind + ": " + got[0].Title + ": " + got[0].Text
	}
	approve := func(c halfdays.Change) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
			return meals.HalfDays{}.HalfDaysChanged(ctx, tx, l.clock.Now(), l.one(`SELECT user_id::text FROM users WHERE email = $1`, karin), c)
		}); err != nil {
			t.Fatal(err)
		}
	}
	summer := date(8, 1).AddDate(1, 0, 0)
	if got := line(change(date(11, 9), summer, thursdayPM)); got != "" {
		t.Errorf("without lunch: %q", got)
	}
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
	before := l.one(`SELECT string_agg(subscription_id || ' ' || weekdays || ' ' || last_day, ',') FROM meal_subscriptions`)
	if got := line(change(date(11, 9), summer, wednesdayAM)); got != "meals: Mittagstisch: Das Abo bleibt, wie es ist: Dienstag, Donnerstag." {
		t.Errorf("Wednesday, a day without lunch: %q", got)
	}
	const hit = "meals: Mittagstisch: An diesen Tagen fällt ein Halbtag weg, und das Mittagessen ist angemeldet: Donnerstag. Das Abo ändert sich nicht von selbst."
	if got := line(change(date(11, 9), summer, thursdayPM|wednesdayAM)); got != hit {
		t.Errorf("Thursday: %q", got)
	}
	// After the last meal, and for days that have passed, there is nothing to decide.
	if got := line(change(date(12, 21), summer, thursdayPM)); got != "" {
		t.Errorf("after the subscription: %q", got)
	}
	approve(change(date(11, 9), summer, wednesdayAM))
	if got := l.told(meals.KindHalfDays); got != "" {
		t.Errorf("told of Wednesday: %q", got)
	}
	approve(change(date(11, 9), summer, thursdayPM))
	if got := l.told(meals.KindHalfDays); !strings.Contains(got, "Mirjam") || !strings.Contains(got, "Andrea") || strings.Contains(got, "Karin") {
		t.Errorf("told: %q, want the family and the office without who decided", got)
	}
	// Whom a pickup restriction names is not told where the child will be.
	l.exec(`DELETE FROM notifications`)
	l.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.guardian_id, 'Entscheid', '[2027-01-11,)', '2026-11-02' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, l.leo, mirjam)
	approve(change(date(11, 9), summer, thursdayPM))
	if got := l.told(meals.KindHalfDays); strings.Contains(got, "Mirjam") || !strings.Contains(got, "Andrea") {
		t.Errorf("told with a pickup restriction: %q", got)
	}
	if after := l.one(`SELECT string_agg(subscription_id || ' ' || weekdays || ' ' || last_day, ',') FROM meal_subscriptions`); after != before {
		t.Errorf("the subscription changed: %s", after)
	}
	text := meals.Renderers()[meals.KindHalfDays].Render(i18n.DeCH, notify.View{Kind: meals.KindHalfDays, Student: &notify.Student{FirstName: "Leo", Keeps: true},
		Params: notify.Params{After: "4", Subject: "2026-11-09"}})
	if text.What != "Die Halbtage von Leo ändern ab Mo 09.11.2026. An diesen Tagen fällt ein Halbtag weg, und das Mittagessen ist angemeldet: Donnerstag. Bitte entscheiden, ob das Abo so bleibt; es ändert sich nicht von selbst." || text.Link != meals.ChildrenPath {
		t.Errorf("the notice: %+v", text)
	}
	// A broken connection is an error, never a preview without the line.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := (meals.HalfDays{}).HalfDayEffects(stopped, l.pool, l.clock.Now(), change(date(11, 9), summer, thursdayPM)); err == nil {
		t.Error("an effect without the database")
	}
}
