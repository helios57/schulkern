package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The school day has a beginning and an end around its parts, and a time around each border (REQ-CUST-GOV-054, slice 7B.3).
func TestCleanDay(t *testing.T) {
	parts, without := settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}, settings.Parts{Noon: "12:00"}
	for _, c := range []struct {
		in   settings.SchoolDay
		want string
	}{
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "16:00", Overlap: 30}, ""},
		{settings.SchoolDay{Parts: without, Begins: "07:30", Ends: "12:05"}, ""},
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "16:00", Overlap: 60}, ""},
		{settings.SchoolDay{Parts: parts, Begins: "11:45", Ends: "16:00"}, "school_day"},
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "13:30"}, "school_day"},
		{settings.SchoolDay{Parts: without, Begins: "07:30", Ends: "12:00"}, "school_day"},
		{settings.SchoolDay{Parts: parts, Ends: "16:00"}, "school_day"},
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "25:00"}, "school_day"},
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "16:00", Overlap: 61}, "overlap"},
		{settings.SchoolDay{Parts: parts, Begins: "07:30", Ends: "16:00", Overlap: -1}, "overlap"},
		{settings.SchoolDay{Parts: settings.Parts{Noon: "12:00", From: "13:00", Until: "12:00"}, Begins: "07:30", Ends: "16:00"}, "midday"},
	} {
		got, err := settings.CleanDay(c.in)
		if c.want == "" && (err != nil || got != c.in) || c.want != "" && !invalidAs(err, c.want) {
			t.Errorf("%+v: %+v, %v, want %q", c.in, got, err, c.want)
		}
	}
}

func TestSchoolDay_window(t *testing.T) {
	d := settings.SchoolDay{Parts: settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}, Begins: "07:30", Ends: "16:00"}
	without := settings.SchoolDay{Parts: settings.Parts{Noon: "12:00"}, Begins: "07:30", Ends: "16:00"}
	for part, want := range map[settings.Part][2]string{settings.Morning: {"07:30-11:45", "07:30-12:00"}, settings.Midday: {"11:45-13:30", "12:00-12:00"},
		settings.Afternoon: {"13:30-16:00", "12:00-16:00"}, 0: {"-", "-"}} {
		for i, day := range []settings.SchoolDay{d, without} {
			if from, until := day.Window(part); from+"-"+until != want[i] {
				t.Errorf("part %d: %s-%s, want %s", part, from, until, want[i])
			}
		}
	}
}

func TestReadAndSaveDay(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if d, err := settings.ReadDay(ctx, pool); err != nil || d.Begins != "07:30" || d.Ends != "16:00" || d.Overlap != 30 {
		t.Errorf("at first: %+v, %v", d, err)
	}
	want := settings.SchoolDay{Parts: settings.Parts{Noon: "11:50"}, Begins: "08:00", Ends: "15:30", Overlap: 0}
	if err := settings.SaveDay(ctx, pool, time.Time{}, want); err != nil {
		t.Fatal(err)
	}
	if d, err := settings.ReadDay(ctx, pool); err != nil || d != want {
		t.Errorf("saved %+v, read %+v, %v", want, d, err)
	}
	if err := settings.SaveDay(ctx, pool, time.Time{}, settings.SchoolDay{Parts: want.Parts, Begins: "16:00", Ends: "08:00"}); err == nil {
		t.Error("the table takes a day that ends before it begins")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := settings.ReadDay(gone, pool); err == nil {
		t.Error("the day without a database")
	}
	if err := settings.SaveDay(gone, pool, time.Time{}, want); err == nil {
		t.Error("saved without a database")
	}
}
