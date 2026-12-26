package presence_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The times of a day at which a child is there, away or not hers (REQ-CUST-SAFE-013, slice 7B.3).
func TestStays(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, monday := student(t, pool, "Leo", "Keller"), date(2027, 1, 11)
	day := settings.SchoolDay{Parts: settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}, Begins: "07:30", Ends: "16:00"}
	am := presence.Halves{Morning: true}
	hooks := func(attend presence.Halves, midday, eats bool, away ...presence.Span) *presence.Hooks {
		h := &presence.Hooks{}
		h.AddSource(spans{monday: away})
		h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
			return func(string, time.Time) presence.Halves { return attend }, nil
		})
		h.SetMiddays(func(context.Context, presence.Querier, time.Time, []string) (func(string) (bool, bool), error) {
			return func(string) (bool, bool) { return midday, true }, nil
		})
		h.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
			return map[string]bool{leo: eats}, nil
		})
		return h
	}
	timed := func(from, until string, why presence.Why) presence.Span {
		return presence.Span{StudentID: leo, From: from, Until: until, Why: why}
	}
	for _, c := range []struct {
		name string
		h    *presence.Hooks
		want string
	}{
		{"the whole day", hooks(presence.Whole, true, false), "07:30-16:00"},
		{"the morning", hooks(am, false, false), "07:30-11:45"},
		{"the morning, and she eats", hooks(am, false, true), "07:30-13:30"},
		{"eats and is ill", hooks(am, false, true, presence.Span{StudentID: leo, Halves: am, Why: presence.Absent}), "07:30-13:30 away"},
		{"no half-day, and she eats", hooks(presence.Halves{}, false, true), "11:45-13:30"},
		{"no half-day, and she eats until one", hooks(presence.Halves{}, false, true, timed("13:00", "24:00", presence.Absent)), "11:45-13:00, 13:00-13:30 away"},
		{"no half-day", hooks(presence.Halves{}, true, false), ""},
		{"away in the morning", hooks(presence.Whole, true, false, presence.Span{StudentID: leo, Halves: am, Why: presence.Absent}), "07:30-11:45 away, 11:45-16:00"},
		{"the dentist", hooks(presence.Whole, true, false, timed("09:00", "10:00", presence.Absent)), "07:30-09:00, 09:00-10:00 away, 10:00-16:00"},
		{"late", hooks(presence.Whole, true, false, timed("00:00", "10:00", presence.Absent)), "07:30-10:00 away, 10:00-16:00"},
		{"away over the midday into the afternoon", hooks(presence.Whole, true, false, timed("11:00", "14:00", presence.Absent)), "07:30-11:00, 11:00-14:00 away, 14:00-16:00"},
		{"on an excursion", hooks(presence.Whole, true, false, presence.Span{StudentID: leo, Halves: presence.Whole, Why: presence.OutWithSchool}), "07:30-16:00 out"},
	} {
		got, err := c.h.Stays(ctx, pool, monday, day, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range got[leo] {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%s-%s %s", s.From, s.Until, map[presence.Why]string{presence.Absent: "away", presence.OutWithSchool: "out"}[s.Why])))
		}
		if text := strings.Join(out, ", "); text != c.want {
			t.Errorf("%s: %s, want %s", c.name, text, c.want)
		}
		// The week alone knows no absence, no lunch and no holiday.
		planned, err := c.h.Planned(ctx, pool, date(2027, 2, 22), day, []string{leo})
		if err != nil || planned[leo].Morning.Expected() == strings.HasPrefix(c.name, "no half-day") || planned[leo].Midday.Why == presence.OutWithSchool {
			t.Errorf("%s: planned %+v, %v", c.name, planned[leo], err)
		}
	}
	if got, err := hooks(presence.Whole, true, false).Stays(ctx, pool, date(2027, 1, 16), day, []string{leo}); err != nil || len(got[leo]) != 0 {
		t.Errorf("on a Saturday: %v, %v", got, err)
	}
	if got, err := hooks(presence.Whole, true, false).Stays(ctx, pool, monday, day, nil); err != nil || got != nil {
		t.Errorf("nobody asked for: %v, %v", got, err)
	}

	// What a feature or the database cannot say is an error, never an empty list.
	broken := errors.New("broken")
	h := hooks(presence.Whole, true, false)
	h.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
		return nil, broken
	})
	if _, err := h.Stays(ctx, pool, monday, day, []string{leo}); !errors.Is(err, broken) {
		t.Errorf("without the lunch: %v", err)
	}
	h = hooks(presence.Whole, true, false)
	h.SetMiddays(func(context.Context, presence.Querier, time.Time, []string) (func(string) (bool, bool), error) {
		return nil, broken
	})
	if _, err := h.Stays(ctx, pool, monday, day, []string{leo}); !errors.Is(err, broken) {
		t.Errorf("without the middays: %v", err)
	}
	h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return nil, broken
	})
	if _, err := h.Planned(ctx, pool, monday, day, []string{leo}); !errors.Is(err, broken) {
		t.Errorf("without the weeks: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.Stays(gone, pool, monday, day, []string{leo}); err == nil {
		t.Error("the times without a database")
	}
	if _, err := h.Planned(gone, pool, monday, day, []string{leo}); err == nil {
		t.Error("the week without a database")
	}
}
