package meals_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// REQ-CUST-COMM-008: the days with lunch in the calendar, never the menu.
func TestCalendarSource_theLunch(t *testing.T) {
	l := newLunch(t)
	list := func(d int) string {
		t.Helper()
		got, err := meals.CalendarSource{}.StudentEvents(context.Background(), l.pool, ical.Asked{From: time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)}, l.leo)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range got {
			if !e.AllDay || e.Kind != "meal" || e.Title != i18n.CalendarMeal || e.Summary != "" || e.Location != "" || !e.Start.Equal(e.End) {
				t.Errorf("%+v", e)
			}
			out = append(out, e.Start.Format("2.1."))
		}
		return strings.Join(out, " ")
	}
	if got := list(2); got != "" {
		t.Errorf("without a subscription: %s", got)
	}
	if _, err := l.svc.SubscribeMeals(l.as(mirjam), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: tueThu(day(2026, 11, 3))}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.end(thomas, l.leo, 2026, 12, 18); err != nil {
		t.Fatal(err)
	}
	const all = "3.11. 5.11. 10.11. 12.11. 17.11. 19.11. 24.11. 26.11. 1.12. 3.12. 8.12. 10.12. 15.12. 17.12."
	if got := list(2); got != all {
		t.Errorf("Tuesdays and Thursdays until the end: %s", got)
	}
	if got := list(16); got != all[strings.Index(all, "17.11."):] {
		t.Errorf("from a day on: %s", got)
	}
	if _, err := l.svc.CancelMeal(l.as(mirjam), &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2026, 11, 5)}); err != nil {
		t.Fatal(err)
	}
	if got := list(2); got != strings.Replace(all, " 5.11.", "", 1) {
		t.Errorf("one is cancelled: %s", got)
	}
	if got, err := (meals.CalendarSource{}).TeacherEvents(context.Background(), l.pool, ical.Asked{}, l.leo); err != nil || len(got) != 0 {
		t.Errorf("a teacher: %v %v", got, err)
	}
}
