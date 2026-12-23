package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Step UJ-17.E141 (Go): the official class follows from the day of birth, the cut-off day and the age of the settings alone.
//
// @UJ-17.E141
func TestSchoolStart(t *testing.T) {
	harmos := settings.SchoolStart{Month: 7, Day: 31, Age: 4}
	on := func(text string) time.Time {
		d, err := time.Parse(time.DateOnly, text)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		rule         settings.SchoolStart
		birth, today string
		grade, entry int
	}{
		// The three examples of the wish, at both ends.
		{harmos, "2021-08-01", "2026-08-17", 1, 2026}, {harmos, "2022-07-31", "2026-08-17", 1, 2026},
		{harmos, "2022-08-01", "2026-08-17", 0, 2027}, {harmos, "2023-07-31", "2027-01-11", 0, 2027},
		{harmos, "2023-08-01", "2027-08-16", 0, 2028}, {harmos, "2022-03-15", "2027-01-11", 1, 2026},
		// The class changes in August, not in January and not with the first school day.
		{harmos, "2017-03-11", "2026-07-31", 5, 2021}, {harmos, "2017-03-11", "2026-08-01", 6, 2021}, {harmos, "2017-03-11", "2027-07-31", 6, 2021},
		// The last grade, and after it.
		{harmos, "2011-08-01", "2027-01-11", 11, 2016}, {harmos, "2011-07-31", "2027-01-11", 12, 2015}, {harmos, "1990-01-01", "2027-01-11", 12, 1994},
		// Another canton: 5 years on 30 April.
		{settings.SchoolStart{Month: 4, Day: 30, Age: 5}, "2021-04-30", "2027-01-11", 1, 2026}, {settings.SchoolStart{Month: 4, Day: 30, Age: 5}, "2021-05-01", "2027-01-11", 0, 2027},
		// Born on 29 February.
		{settings.SchoolStart{Month: 2, Day: 28, Age: 4}, "2020-02-29", "2027-01-11", 2, 2025},
	} {
		birth := on(c.birth)
		if g, e := c.rule.Grade(birth, settings.YearOf(on(c.today))), c.rule.EntryYear(birth); g != c.grade || e != c.entry {
			t.Errorf("born %s, on %s by %s: %d since %d, want %d since %d", c.birth, c.today, c.rule, g, e, c.grade, c.entry)
		}
	}
	for _, bad := range []settings.SchoolStart{{Month: 2, Day: 29, Age: 4}, {Month: 4, Day: 31, Age: 4}, {Month: 0, Day: 1, Age: 4}, {Month: 13, Day: 1, Age: 4}, {Month: 7, Day: 0, Age: 4}, {Month: 7, Day: 31, Age: 2}, {Month: 7, Day: 31, Age: 8}} {
		if bad.Valid() {
			t.Errorf("%v is a rule", bad)
		}
	}
}

func TestSchoolStart_stored(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	got, err := settings.ReadSchoolStart(ctx, pool)
	if err != nil || got != (settings.SchoolStart{Month: 7, Day: 31, Age: 4}) {
		t.Fatalf("the default is HarmoS: %v %v", got, err)
	}
	want := settings.SchoolStart{Month: 4, Day: 30, Age: 5}
	if err := settings.SaveSchoolStart(ctx, pool, testfx.FixtureStart(), want); err != nil {
		t.Fatal(err)
	}
	if got, err := settings.ReadSchoolStart(ctx, pool); err != nil || got != want {
		t.Fatal(got, err)
	}
	if settings.SaveSchoolStart(ctx, pool, testfx.FixtureStart(), settings.SchoolStart{}) == nil {
		t.Error("no rule at all is saved")
	}
	pool.Close()
	if _, err := settings.ReadSchoolStart(ctx, pool); err == nil {
		t.Error("read without a database")
	}
	if settings.SaveSchoolStart(ctx, pool, testfx.FixtureStart(), want) == nil {
		t.Error("saved without a database")
	}
}
