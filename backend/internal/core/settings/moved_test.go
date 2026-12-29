package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A date that moves says for which days it was announced: always the first ones, and none any more once it is back on them.
func TestMovedFrom(t *testing.T) {
	none, first, second, third := time.Time{}, day(2027, 3, 1), day(2027, 3, 8), day(2027, 3, 15)
	for _, x := range []struct {
		what          string
		from, was, is time.Time
		want          time.Time
	}{
		{"it stays", none, first, first, none},
		{"it moves", none, first, second, first},
		{"it moves again", first, second, third, first},
		{"another change after it moved", first, second, second, first},
		{"it is back", first, second, first, none},
	} {
		if from, last := settings.MovedFrom(x.from, x.from, x.was, x.was, x.is, x.is); !from.Equal(x.want) || !last.Equal(x.want) {
			t.Errorf("%s: %v to %v, want %v", x.what, from, last, x.want)
		}
	}
	if settings.Day(none) != nil || *settings.Day(first) != "2027-03-01" {
		t.Error("a day for a query")
	}
}

// The absences are counted from the first day of the school year that runs, in the summer of the one that ended last.
func TestYearBegins(t *testing.T) {
	pool := testfx.NewPool(t)
	for today, want := range map[time.Time]time.Time{day(2027, 1, 11): day(2026, 8, 17), day(2027, 7, 20): day(2026, 8, 17), day(2020, 1, 1): day(2020, 1, 1)} {
		if got, err := settings.YearBegins(context.Background(), pool, today); err != nil || !got.Equal(want) {
			t.Errorf("on %v: %v %v, want %v", today, got, err, want)
		}
	}
}

func TestSaveCoDecideGrade(t *testing.T) {
	pool := testfx.NewPool(t)
	save := func(grade int) error {
		return in(t, pool, func(tx pgx.Tx) error {
			return settings.SaveCoDecideGrade(context.Background(), tx, testfx.FixtureStart(), grade)
		})
	}
	for _, grade := range []int{0, 13} {
		if err := save(grade); !invalidAs(err, "co_decide_grade") {
			t.Errorf("grade %d: %v", grade, err)
		}
	}
	if err := save(8); err != nil {
		t.Fatal(err)
	}
	if a := read(t, pool); a.CoDecideGrade != 8 {
		t.Errorf("saved 8, read %d", a.CoDecideGrade)
	}
}
