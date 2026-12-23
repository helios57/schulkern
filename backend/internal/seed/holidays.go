package seed

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Holidays are the holidays and days off of the school year from–to (to exclusive), as the board
// SettingsSchool shows them for 2026/27 (seed v3, slice 1B.1). They are the school's own settings
// (ADR-22), not a canton's law: the seed derives them from the year so the demo stays plausible.
func Holidays(from, to time.Time) []settings.Holiday {
	y := from.Year()
	easter := Easter(y + 1)
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	on := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}
	span := func(name string, first time.Time, days int) settings.Holiday {
		return settings.Holiday{Name: name, First: day(first), Last: day(first.AddDate(0, 0, days-1))}
	}
	nextFrom, _, _ := SchoolYear(on(y+1, time.September, 1))
	summer := mondayFrom(to)
	return []settings.Holiday{
		span("Herbstferien", mondayFrom(on(y, time.October, 12)), 12),
		{Name: "Weihnachtsferien", First: on(y, time.December, 21), Last: on(y+1, time.January, 1)},
		span("Sportferien", mondayFrom(on(y+1, time.February, 22)), 5),
		span("Karfreitag bis Ostermontag", easter.AddDate(0, 0, -2), 4),
		span("Frühlingsferien", mondayFrom(on(y+1, time.April, 26)), 5),
		span("Auffahrt und Brückentag", easter.AddDate(0, 0, 39), 2),
		span("Pfingstmontag", easter.AddDate(0, 0, 50), 1),
		{Name: "Sommerferien", First: summer, Last: nextFrom.AddDate(0, 0, -4)},
	}
}

// mondayFrom is the first Monday on or after the day.
func mondayFrom(t time.Time) time.Time {
	return t.AddDate(0, 0, (int(time.Monday)-int(t.Weekday())+7)%7)
}

// Easter is Easter Sunday of the year (the anonymous Gregorian algorithm).
func Easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	return time.Date(year, time.Month(month), (h+l-7*m+114)%31+1, 0, 0, 0, 0, time.UTC)
}

// writeCalendar stores the days and holidays of the school year yearID through the settings, as on
// its first day (a demo reset in the summer writes the year that has just ended).
func writeCalendar(ctx context.Context, db settings.Querier, yearID string, from, to time.Time) error {
	return settings.SaveCalendar(ctx, db, from, settings.Calendar{YearID: yearID, First: from, Last: to.AddDate(0, 0, -1), Holidays: Holidays(from, to)})
}
