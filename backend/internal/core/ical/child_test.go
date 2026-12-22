package ical_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/ical"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The calendar of a child (slice 8A.7; REQ-CUST-COMM-008): the entries of every source, those for one reader alone, the holidays.

// parents is a source that has something for each reader.
type parents struct{ stub }

func (p *parents) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	out, err := p.stub.StudentEvents(ctx, db, q, studentID)
	if q.Reader != "" {
		out = append(out, ical.Event{UID: "p-" + q.Reader + studentID, Title: i18n.CalendarConference, Kind: ical.KindConference, Start: day(9), End: day(10)})
	}
	return out, err
}

func date(d int, m time.Month) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func TestChild_everySourceForThisReader(t *testing.T) {
	s := newSite(t, false)
	ctx := context.Background()
	sources := &ical.Sources{}
	sources.Add(ical.Holidays{})
	sources.Add(&parents{})
	titles := func(reader string, l i18n.Locale) string {
		got, err := sources.Child(ctx, s.pool, ical.Asked{From: date(20, time.October), Today: date(20, time.October), Reader: reader}, "kid", l)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range got[:min(3, len(got))] {
			out = append(out, e.Summary)
		}
		return strings.Join(out, ", ")
	}
	// The holidays run since 12 October; the conference at nine stands before the module at ten.
	if got := titles("her", i18n.DeCH); got != "Herbstferien, Elterngespräch, Modul" {
		t.Error(got)
	}
	if got := titles("her", i18n.En); got != "Herbstferien, Parent-teacher conference, Modul" {
		t.Error(got)
	}
	if got := titles("", i18n.DeCH); strings.Contains(got, "Elterngespräch") {
		t.Errorf("nobody in particular reads %s", got)
	}
	if got, err := (*ical.Sources)(nil).Child(ctx, s.pool, ical.Asked{From: date(20, time.October), Reader: "her"}, "kid", i18n.DeCH); err != nil || len(got) != 0 {
		t.Errorf("without a source: %v %v", got, err)
	}
}

func TestHolidays_areWholeDaysOnceForAFamily(t *testing.T) {
	s := newSite(t, false)
	sources := &ical.Sources{}
	sources.Add(ical.Holidays{})
	sources.Add(s.src)
	svc := ical.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), sources)
	user, children := s.guardian()
	file, err := svc.ExportCalendar(s.as(user), &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY})
	if err != nil {
		t.Fatal(err)
	}
	text := string(file.Data)
	if len(children) < 2 || strings.Count(text, "SUMMARY:Herbstferien\r\n") != 1 || strings.Count(text, ": Modul\r\n") != len(children) {
		t.Errorf("%v:\n%s", children, text)
	}
	// Twelve days from Monday 12 October: the end of an entry without a time is the day after.
	if !strings.Contains(text, "DTSTART;VALUE=DATE:20261012\r\nDTEND;VALUE=DATE:20261024\r\nSUMMARY:Herbstferien\r\nTRANSP:TRANSPARENT\r\n") {
		t.Errorf("the autumn holidays:\n%s", text)
	}
	got, err := ical.Holidays{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: date(24, time.October)}, "kid")
	if err != nil || len(got) == 0 || slices.ContainsFunc(got, func(e ical.Event) bool { return e.Summary == "Herbstferien" }) {
		t.Errorf("after the holidays: %v %v", got, err)
	}
}

// A page asks for some days: what a source returns beside them is left out, and what reaches into them is not.
func TestChild_onlyTheDaysAskedFor(t *testing.T) {
	s := newSite(t, false)
	sources := &ical.Sources{}
	sources.Add(ical.Holidays{})
	sources.Add(s.src)
	for _, c := range []struct {
		from, until time.Time
		want        string
	}{
		{date(20, time.October), date(21, time.October), "Herbstferien"},
		{date(20, time.October), date(27, time.October), "Herbstferien, Modul"},
		{date(27, time.October), date(27, time.October), "Modul"},
		{date(28, time.October), date(30, time.October), ""},
	} {
		got, err := sources.Child(context.Background(), s.pool, ical.Asked{From: c.from, Until: c.until, Today: c.from}, "kid", i18n.DeCH)
		var titles []string
		for _, e := range got {
			titles = append(titles, e.Summary)
		}
		if err != nil || strings.Join(titles, ", ") != c.want {
			t.Errorf("%s to %s: %v %v, want %s", c.from.Format(time.DateOnly), c.until.Format(time.DateOnly), titles, err, c.want)
		}
	}
	if live := sources.Live(); !slices.Equal(live, []string{"schulkern.core.v1.SchoolSettingsChanged", "stub.Changed"}) {
		t.Errorf("the live events: %v", live)
	}
}

// REQ-CUST-SAFE-012: whom a pickup restriction of a child names has no calendar with her, no file and no link, also one that exists already.
func TestFamily_aRestrictionGivesNothing(t *testing.T) {
	s := newSite(t, true)
	user, children := s.guardian()
	made, err := s.svc.CreateCalendarFeed(s.as(user), &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY})
	if err != nil || len(children) < 2 {
		t.Fatal(err, children)
	}
	name := func(child string) {
		s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT sg.student_id, sg.guardian_id, 'KESB 1', '[2026-10-01,)', $3
			FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN students st USING (student_id) WHERE g.user_id = $1::uuid AND st.first_name = $2`, user, child, s.clk.Now())
	}
	name(children[0])
	body, found, err := s.svc.Fetch(context.Background(), fileOf(made.Path))
	if err != nil || !found || strings.Contains(string(body), children[0]+": ") || !strings.Contains(string(body), children[1]+": ") {
		t.Errorf("the other child stays: %v %v\n%s", found, err, body)
	}
	if feeds := s.feeds(s.as(user)); len(feeds) != 1 || !slices.Equal(feeds[0].Children, children[1:]) {
		t.Errorf("the names of the calendar: %v", feeds)
	}
	for _, child := range children[1:] {
		name(child)
	}
	if _, found, err := s.svc.Fetch(context.Background(), fileOf(made.Path)); err != nil || found {
		t.Errorf("every child: %v %v", found, err)
	}
	if feeds := s.feeds(s.as(user)); len(feeds) != 0 {
		t.Errorf("the account still offers %v", feeds)
	}
}
