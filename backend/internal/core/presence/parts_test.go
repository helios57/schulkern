package presence_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Who is expected at midday (REQ-CUST-GOV-054, REQ-CUST-SAFE-013): every week a child can have on a day, with every absence of it.
func TestPartsOn_theMidday(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo := student(t, pool, "Leo", "Keller")
	monday, told, later := date(2027, 1, 11), at(2027, 1, 11, 7, 15), at(2027, 1, 11, 9, 0)
	am, pm := presence.Halves{Morning: true}, presence.Halves{Afternoon: true}
	absent := func(h presence.Halves, since time.Time) presence.Span {
		return presence.Span{StudentID: leo, Halves: h, Why: presence.Absent, Since: since}
	}
	for _, c := range []struct {
		name   string
		attend presence.Halves
		midday bool
		away   []presence.Span
		want   presence.Why
		since  time.Time
	}{
		{"the whole day", presence.Whole, true, nil, presence.Expected, time.Time{}},
		{"the whole day, away in the morning", presence.Whole, true, []presence.Span{absent(am, told)}, presence.Expected, time.Time{}},
		{"the whole day, away in the afternoon", presence.Whole, true, []presence.Span{absent(pm, told)}, presence.Expected, time.Time{}},
		{"the whole day, away for it", presence.Whole, true, []presence.Span{absent(presence.Whole, told)}, presence.Absent, told},
		{"both half-days reported one after the other", presence.Whole, true, []presence.Span{absent(am, told), absent(pm, later)}, presence.Absent, later},
		{"the morning with the midday", am, true, nil, presence.Expected, time.Time{}},
		{"the morning with the midday, away", am, true, []presence.Span{absent(am, told)}, presence.Absent, told},
		{"the morning with the midday, away in the afternoon", am, true, []presence.Span{absent(pm, told)}, presence.Expected, time.Time{}},
		{"the afternoon with the midday, away", pm, true, []presence.Span{absent(presence.Whole, told)}, presence.Absent, told},
		{"the whole day, at the dentist over the midday", presence.Whole, true, []presence.Span{{StudentID: leo, From: "11:30", Until: "14:00", Why: presence.Absent, Since: told}}, presence.Absent, told},
		{"the morning alone", am, false, nil, presence.NotHerHalfDay, time.Time{}},
		{"free", presence.None, false, nil, presence.NotHerHalfDay, time.Time{}},
		{"on an excursion", presence.Whole, true, []presence.Span{{StudentID: leo, Halves: presence.Whole, Why: presence.OutWithSchool, Since: told}}, presence.OutWithSchool, told},
	} {
		h := &presence.Hooks{}
		h.AddSource(spans{monday: c.away})
		h.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
			return func(string, time.Time) presence.Halves { return c.attend }, nil
		})
		h.SetMiddays(func(context.Context, presence.Querier, time.Time, []string) (func(string) (bool, bool), error) {
			return func(string) (bool, bool) { return c.midday, true }, nil
		})
		got, err := h.PartsOn(ctx, pool, monday, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		if p := got[leo].Midday; p.Why != c.want || !p.Since.Equal(c.since) {
			t.Errorf("%s: %+v, want %d since %v", c.name, p, c.want, c.since)
		}
		on, err := h.On(ctx, pool, monday, []string{leo})
		if err != nil || on[leo].Morning != got[leo].Morning || on[leo].Afternoon != got[leo].Afternoon {
			t.Errorf("%s: the half-days are %+v, not %+v, %v", c.name, got[leo], on[leo], err)
		}
	}
}

// Whoever comes during the midday, or leaves in it, is expected for a part of it.
func TestPartsOn_aPartOfTheMidday(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, monday := student(t, pool, "Leo", "Keller"), date(2027, 1, 11)
	for _, c := range []struct{ from, until, wantFrom, wantUntil string }{
		{"00:00", "12:45", "12:45", ""}, {"12:45", "24:00", "", "12:45"}, {"08:00", "09:00", "", ""}, {"12:30", "12:45", "", ""},
	} {
		h := &presence.Hooks{}
		h.AddSource(spans{monday: {{StudentID: leo, From: c.from, Until: c.until, Why: presence.Absent}}})
		got, err := h.PartsOn(ctx, pool, monday, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		if m := got[leo].Midday; !m.Expected() || m.From != c.wantFrom || m.Until != c.wantUntil {
			t.Errorf("away %s to %s: %+v", c.from, c.until, m)
		}
	}
}

// Without a feature that keeps the weeks everybody is there all day; on a day without school, after she has left and in a school without a midday
// nobody is there at midday.
func TestPartsOn_nobody(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo := student(t, pool, "Leo", "Keller")
	h := &presence.Hooks{}
	midday := func(day time.Time) presence.Why {
		t.Helper()
		got, err := h.PartsOn(ctx, pool, day, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		return got[leo].Midday.Why
	}
	if w := midday(date(2027, 1, 11)); w != presence.Expected {
		t.Errorf("nothing is known: %d", w)
	}
	if w := midday(date(2027, 1, 16)); w != presence.NoSchool {
		t.Errorf("a Saturday: %d", w)
	}
	if w := midday(date(2030, 1, 14)); w != presence.NotEnrolled {
		t.Errorf("after she left: %d", w)
	}
	if got, err := h.PartsOn(ctx, pool, date(2027, 1, 11), nil); err != nil || len(got) != 0 {
		t.Errorf("nobody asked for: %v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE school_settings SET midday_from = NULL, midday_until = NULL`); err != nil {
		t.Fatal(err)
	}
	if w := midday(date(2027, 1, 11)); w != presence.NotHerHalfDay {
		t.Errorf("a school without a midday: %d", w)
	}
}

// added is a feature with one week: mornings, and the middays that were added to them.
type added struct{ err error }

func (a added) Attended(_ context.Context, _ halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	mornings, _ := halfdays.Parse("1111100000")
	monday, _ := halfdays.ParseMiddays("10000")
	return map[string][]halfdays.Period{students[0]: {{From: from, To: to, Attends: mornings, Added: monday}}}, a.err
}

func TestMiddaysByWeek(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	leo, mael := student(t, pool, "Leo", "Keller"), student(t, pool, "Mael", "Wyss")
	weeks := &halfdays.Hooks{}
	weeks.SetPresence(added{})
	h := &presence.Hooks{}
	h.SetAttends(presence.ByWeek(weeks))
	h.SetMiddays(presence.MiddaysByWeek(weeks))
	for day, want := range map[time.Time]presence.Why{date(2027, 1, 11): presence.Expected, date(2027, 1, 12): presence.NotHerHalfDay} {
		got, err := h.PartsOn(ctx, pool, day, []string{leo, mael})
		if err != nil || got[leo].Midday.Why != want || got[mael].Midday.Why != presence.Expected {
			t.Errorf("%s: %+v, %v", day.Format(time.DateOnly), got, err)
		}
	}
	// Whoever has no week is there, but nothing says that she stays over noon.
	monday := date(2027, 1, 11)
	if got, err := h.KnownAtNoon(ctx, pool, monday, []string{leo, mael}); err != nil || !got[leo] || got[mael] {
		t.Errorf("who stays over noon: %v, %v", got, err)
	}
	h.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
		return map[string]bool{mael: true}, nil
	})
	if got, err := h.KnownAtNoon(ctx, pool, date(2027, 1, 12), []string{leo, mael}); err != nil || got[leo] || !got[mael] {
		t.Errorf("who eats at the school: %v, %v", got, err)
	}
	broken := &halfdays.Hooks{}
	broken.SetPresence(added{errors.New("no database")})
	h.SetMiddays(presence.MiddaysByWeek(broken))
	if _, err := h.PartsOn(ctx, pool, date(2027, 1, 11), []string{leo}); err == nil {
		t.Error("the middays cannot be read, and nobody says so")
	}
	if _, err := h.KnownAtNoon(ctx, pool, monday, []string{leo}); err == nil {
		t.Error("nobody says that the noon cannot be read")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.PartsOn(gone, pool, date(2027, 1, 11), []string{leo}); err == nil {
		t.Error("the parts without a database")
	}
}
