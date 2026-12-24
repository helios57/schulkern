package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every instant of a school day lies in one part, with a midday and without one (REQ-CUST-GOV-054).
func TestParts_at(t *testing.T) {
	with := settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}
	without := settings.Parts{Noon: "12:00"}
	for clock, want := range map[string][2]settings.Part{
		"07:00": {settings.Morning, settings.Morning}, "11:44": {settings.Morning, settings.Morning}, "11:45": {settings.Midday, settings.Morning},
		"11:59": {settings.Midday, settings.Morning}, "12:00": {settings.Midday, settings.Afternoon}, "13:29": {settings.Midday, settings.Afternoon},
		"13:30": {settings.Afternoon, settings.Afternoon}, "23:59": {settings.Afternoon, settings.Afternoon},
	} {
		if with.At(clock) != want[0] || without.At(clock) != want[1] {
			t.Errorf("%s: %d with a midday, %d without", clock, with.At(clock), without.At(clock))
		}
	}
}

func TestCleanParts(t *testing.T) {
	for _, c := range []struct {
		in   settings.Parts
		want string // the refusal
	}{
		{settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}, ""},
		{settings.Parts{Noon: "12:00", From: "12:00", Until: "13:30"}, ""},
		{settings.Parts{Noon: "12:00", From: "11:00", Until: "12:00"}, ""},
		{settings.Parts{Noon: "12:00"}, ""},
		{settings.Parts{Noon: "20:00"}, "noon"},
		{settings.Parts{Noon: "12:00", From: "11:45"}, "midday"},
		{settings.Parts{Noon: "12:00", Until: "13:30"}, "midday"},
		{settings.Parts{Noon: "12:00", From: "13:00", Until: "12:00"}, "midday"},
		{settings.Parts{Noon: "12:00", From: "12:00", Until: "12:00"}, "midday"},
		{settings.Parts{Noon: "12:00", From: "12:01", Until: "13:30"}, "midday_without_noon"},
		{settings.Parts{Noon: "12:00", From: "11:00", Until: "11:59"}, "midday_without_noon"},
	} {
		got, err := settings.CleanParts(c.in)
		if c.want == "" && (err != nil || got != c.in) || c.want != "" && !invalidAs(err, c.want) {
			t.Errorf("%+v: %+v, %v, want %q", c.in, got, err, c.want)
		}
	}
}

// Whoever moves noon alone widens the midday when it has to, and never gives one to a school that has none.
func TestParts_withNoon(t *testing.T) {
	p := settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}
	for at, want := range map[string][2]string{"12:15": {"11:45", "13:30"}, "11:35": {"11:35", "13:30"}, "14:00": {"11:45", "14:00"}} {
		if got := p.WithNoon(at); got != (settings.Parts{Noon: at, From: want[0], Until: want[1]}) {
			t.Errorf("noon at %s: %+v", at, got)
		} else if _, err := settings.CleanParts(got); err != nil {
			t.Errorf("noon at %s: %v", at, err)
		}
	}
	if got := (settings.Parts{Noon: "12:00"}).WithNoon("11:35"); got != (settings.Parts{Noon: "11:35"}) {
		t.Errorf("without a midday: %+v", got)
	}
}

func TestReadAndSaveParts(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if p, err := settings.ReadParts(ctx, pool); err != nil || p != (settings.Parts{Noon: "12:00", From: "12:00", Until: "13:30"}) {
		t.Errorf("at first: %+v, %v", p, err)
	}
	for _, p := range []settings.Parts{{Noon: "11:50", From: "11:45", Until: "13:15"}, {Noon: "12:10"}} {
		if err := settings.SaveParts(ctx, pool, time.Time{}, p); err != nil {
			t.Fatal(err)
		}
		if got, err := settings.ReadParts(ctx, pool); err != nil || got != p {
			t.Errorf("saved %+v, read %+v, %v", p, got, err)
		}
	}
	if err := settings.SaveParts(ctx, pool, time.Time{}, settings.Parts{Noon: "12:00", From: "13:00", Until: "12:00"}); err == nil {
		t.Error("the table takes a midday that ends before it begins")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := settings.ReadParts(gone, pool); err == nil {
		t.Error("the parts without a database")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if p, err := settings.ReadParts(ctx, pool); err != nil || p.Noon != "12:00" || !p.HasMidday() {
		t.Errorf("before the school exists: %+v, %v", p, err)
	}
}
